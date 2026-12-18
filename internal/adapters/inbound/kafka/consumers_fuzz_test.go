package kafka_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	kafkaconsumer "github.com/IQVO/product-discovery/internal/adapters/inbound/kafka"
)

// fuzzedTypes are every type the three consumers handle plus one nobody handles.
var fuzzedTypes = []string{
	kafkaconsumer.TypeCatalogItemCreated, kafkaconsumer.TypeCatalogItemDiscontinued,
	kafkaconsumer.TypeListingCreated, kafkaconsumer.TypeListingAvailabilityChanged,
	kafkaconsumer.TypeListingSuppressed, kafkaconsumer.TypeListingRestored,
	kafkaconsumer.TypeProductContentPublished, kafkaconsumer.TypeProductContentRetired,
	kafkaconsumer.TypeCategoryTreePublished,
	kafkaconsumer.TypeItemPriceChanged, kafkaconsumer.TypeItemPriceWithdrawn,
	"com.retailnetwork.somebody.else.Unrelated",
}

// FuzzConsumersHandleEventData drives the three real consumers over the real use cases (in-memory store,
// never-failing fakes) with a well-formed CloudEvents 1.0 envelope around ANY data payload: nothing panics and the
// outcome of every consumer is either handled (nil) or classified as poison (dead-lettered at once). No other error is
// allowed (the run loop would retry a message that can never succeed), and a poison message stores nothing
// (the unit of work rolls back the inbox claim and the fold together).
func FuzzConsumersHandleEventData(f *testing.F) {
	f.Add(uint8(0), []byte(`{"catalogItemId":"sku-1","title":"Kettle"}`))
	f.Add(uint8(0), []byte(`{"catalogItemId":"bad id!","title":"Kettle"}`))
	f.Add(uint8(0), []byte(`{"catalogItemId":"sku-1","title":"   "}`))
	f.Add(uint8(3), []byte(`{"listingId":"l-1","catalogItemId":"sku-1","nodeId":"n-1","availableQty":-3,"asOf":"2026-10-25T10:00:00Z"}`))
	f.Add(uint8(3), []byte(`{"listingId":"l-1","catalogItemId":"sku-1","nodeId":"n-1","availableQty":3}`))
	f.Add(uint8(4), []byte(`{"listingId":"unknown-listing"}`))
	f.Add(uint8(6), []byte(`{"catalogItemId":"sku-1","revision":1,"primaryCategoryId":"bad cat"}`))
	f.Add(uint8(8), []byte(`{"version":1,"categories":[{"categoryId":"a","parentId":"b","name":"A"},{"categoryId":"b","parentId":"a","name":"B"}]}`))
	f.Add(uint8(9), []byte(`{"catalogItemId":"sku-1","currency":"usd","listPriceMinor":1,"effectivePriceMinor":1,"version":1}`))
	f.Add(uint8(10), []byte(`{"catalogItemId":"sku-1","version":0}`))
	f.Add(uint8(7), []byte(`[1]`))
	f.Add(uint8(11), []byte(`null`))
	f.Fuzz(func(t *testing.T, typeIdx uint8, data []byte) {
		r := newRig(t)
		typ := fuzzedTypes[int(typeIdx)%len(fuzzedTypes)]
		env := map[string]any{
			"specversion": "1.0", "id": "ev-1", "source": "/fuzz", "type": typ, "subject": "subject-1",
			"time": "2026-10-25T10:00:00Z", "datacontenttype": "application/json",
		}
		if json.Valid(data) {
			env["data"] = json.RawMessage(data)
		} else {
			env["data"] = string(data)
		}
		raw, err := json.Marshal(env)
		if err != nil {
			t.Skip()
		}
		for _, c := range r.consumers {
			before := r.store.Counts()
			err := c.HandleMessage(context.Background(), raw)
			if err == nil {
				continue
			}
			if !errors.Is(err, kafkaconsumer.ErrPoison) {
				t.Fatalf("%s returned a retryable error %v for %s data %q", c.Name, err, typ, data)
			}
			if after := r.store.Counts(); after != before {
				t.Fatalf("%s dead-lettered %s data %q but left rows behind: %+v -> %+v", c.Name, typ, data, before, after)
			}
		}
	})
}

// FuzzConsumersHandleRawMessage: any bytes on the topic never panic a consumer; the outcome is nil (skipped or
// applied) or, only for bytes that happen to be a CloudEvent of a handled type with unusable data, poison.
func FuzzConsumersHandleRawMessage(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`not json`))
	f.Add([]byte{0x00, 0xff, '{'})
	f.Add([]byte(`{"specversion":"0.3","id":"1","source":"/s","type":"t"}`))
	f.Add([]byte(`{"specversion":"1.0","id":"","source":"/s","type":"t"}`))
	f.Add([]byte(`{"id":"1","type":"` + kafkaconsumer.TypeCatalogItemCreated + `","data":{"catalogItemId":"x","title":"t"}}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		r := newRig(t)
		for _, c := range r.consumers {
			if err := c.HandleMessage(context.Background(), raw); err != nil && !errors.Is(err, kafkaconsumer.ErrPoison) {
				t.Fatalf("%s returned %v for raw %q", c.Name, err, raw)
			}
		}
	})
}
