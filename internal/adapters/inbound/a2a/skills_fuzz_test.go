package a2a

import (
	"encoding/json"
	"net/http"
	"testing"
)

// FuzzSkillArgs: ANY argument bytes for the two read skills (and any unknown skill name's lookup) never panic and always
// get an answer: a result that only ever holds the two visible kettles (never the stub), or a 400/404/422 problem. A
// 500 would mean a client-controlled value reached a failing dependency (the in-memory store never fails).
func FuzzSkillArgs(f *testing.F) {
	for _, s := range []string{``, `{}`, `{"catalogItemId":"I-1"}`, `{"catalogItemId":"S-1"}`, `{"catalogItemId":"a\u0000b"}`, `{"catalogItemId":1}`,
		`{"q":"kettle","sort":"price-asc","limit":1}`, `{"q":"ketle"}`, `{"limit":0}`, `{"limit":501}`, `{"inStock":"yes"}`, `{"priceMin":5,"priceMax":1}`,
		`{"after":"e30"}`, `{"q":"a\u0000b"}`, `{"x":1}`, `{}}`, `null`, `[]`, `{"limit":1.5}`, `{"priceMin":1e30}`} {
		f.Add(uint8(0), []byte(s))
		f.Add(uint8(1), []byte(s))
	}
	f.Fuzz(func(t *testing.T, which uint8, args []byte) {
		fx := newFixture(t)
		name := []string{skillSearchProducts, skillGetProduct}[int(which)%2]
		res, prob := skills[name](t.Context(), fx.deps().Queries, json.RawMessage(args))
		if prob != nil {
			if prob.Status != http.StatusBadRequest && prob.Status != http.StatusNotFound && prob.Status != http.StatusUnprocessableEntity {
				t.Fatalf("skill %s with %q: problem %+v, want 400, 404 or 422", name, args, prob)
			}
			return
		}
		fzCheckResult(t, name, args, res)
	})
}

func fzCheckResult(t *testing.T, name string, args []byte, res skillResult) {
	t.Helper()
	if res.summary == "" || (res.data.Product == nil) == (res.data.Search == nil) {
		t.Fatalf("skill %s answered a malformed result for %q: %+v", name, args, res)
	}
	if p := res.data.Product; p != nil && p.CatalogItemID != "I-1" && p.CatalogItemID != "I-2" {
		t.Fatalf("get_product answered the invisible or unknown item %q for %q", p.CatalogItemID, args)
	}
	if s := res.data.Search; s != nil {
		for _, it := range s.Hits {
			if it.CatalogItemID != "I-1" && it.CatalogItemID != "I-2" {
				t.Fatalf("search_products listed %q for %q", it.CatalogItemID, args)
			}
		}
	}
}
