package productview_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/IQVO/product-discovery/internal/domain/productview"
	"github.com/IQVO/product-discovery/internal/domain/shared"
)

var propBase = time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

type propFold func(productview.View) (productview.View, productview.Outcome, error)

// propFact is one consumed fact: a name for failure messages and the fold rule it runs.
type propFact struct {
	name  string
	apply propFold
}

func propListing(t *rapid.T) string {
	return rapid.SampledFrom([]string{"l1", "l2", "l3", "l1", "l2", "bad id"}).Draw(t, "listing")
}

func propNode(t *rapid.T) string {
	return rapid.SampledFrom([]string{"n1", "n2", "n1", "bad node"}).Draw(t, "node")
}

func propAt(t *rapid.T) time.Time {
	if rapid.IntRange(0, 9).Draw(t, "zeroAsOf") == 0 {
		return time.Time{}
	}
	return propBase.Add(time.Duration(rapid.IntRange(0, 5).Draw(t, "asOf")) * time.Second)
}

func propTitle(t *rapid.T) string {
	return rapid.SampledFrom([]string{"Kettle", "  Mug  ", "", "   ", strings.Repeat("é", 500), strings.Repeat("é", 501), "Pan"}).Draw(t, "title")
}

func propPublished(t *rapid.T) productview.PublishedContent {
	n := rapid.IntRange(0, 2).Draw(t, "n")
	c := productview.PublishedContent{
		Revision:    int64(rapid.IntRange(0, 4).Draw(t, "rev")),
		Description: rapid.SampledFrom([]string{"", "d1", "d2"}).Draw(t, "desc"),
		CategoryID:  rapid.SampledFrom([]string{"", "c1", "c2", "bad cat"}).Draw(t, "cat"),
	}
	for i := 0; i < n; i++ {
		c.Bullets = append(c.Bullets, rapid.StringMatching(`[a-z]{1,3}`).Draw(t, "bullet"))
		c.Attributes = append(c.Attributes, productview.Attribute{Name: "n", Value: rapid.StringMatching(`[a-z]{1,3}`).Draw(t, "attr")})
		c.Media = append(c.Media, productview.Media{MediaID: "m", Role: "PRIMARY"})
	}
	return c
}

func propPrice(t *rapid.T) productview.PriceChanged {
	return productview.PriceChanged{
		Currency:            rapid.SampledFrom([]string{"USD", "EUR", "usd", "EU", "USDX", ""}).Draw(t, "currency"),
		ListPriceMinor:      int64(rapid.IntRange(-1, 9).Draw(t, "list")),
		EffectivePriceMinor: int64(rapid.IntRange(-1, 9).Draw(t, "effective")),
		Version:             int64(rapid.IntRange(0, 4).Draw(t, "version")),
	}
}

func propItemFact(t *rapid.T) propFact {
	in := productview.ItemCreated{Title: propTitle(t), Hazmat: rapid.Bool().Draw(t, "hazmat"), Fragile: rapid.Bool().Draw(t, "fragile")}
	return propFact{"ItemCreated", func(v productview.View) (productview.View, productview.Outcome, error) { return v.ApplyItemCreated(in) }}
}

func propListingFact(t *rapid.T) propFact {
	id, node := propListing(t), propNode(t)
	switch rapid.IntRange(0, 3).Draw(t, "kind") {
	case 0:
		return propFact{"ListingCreated", func(v productview.View) (productview.View, productview.Outcome, error) {
			return v.ApplyListingCreated(productview.ListingCreated{ListingID: id, NodeID: node})
		}}
	case 1:
		in := productview.AvailabilityChanged{ListingID: id, NodeID: node, AvailableQty: int64(rapid.IntRange(-1, 5).Draw(t, "qty")), AsOf: propAt(t)}
		return propFact{"Availability", func(v productview.View) (productview.View, productview.Outcome, error) {
			return v.ApplyAvailability(in)
		}}
	case 2:
		// ApplyListingState validates nothing itself: the use case checks the id before the fold (precondition, see
		// PBT.md Observation O1), so only valid ids are generated for it.
		id = rapid.SampledFrom([]string{"l1", "l2", "l3"}).Draw(t, "stateListing")
		state := rapid.SampledFrom([]productview.ListingState{productview.ListingLive, productview.ListingSuppressed}).Draw(t, "state")
		return propFact{"ListingState", func(v productview.View) (productview.View, productview.Outcome, error) {
			next, out := v.ApplyListingState(id, state)
			return next, out, nil
		}}
	}
	in := productview.ListingSnapshot{ListingID: id, NodeID: node, Suppressed: rapid.Bool().Draw(t, "suppressed"), AvailableQty: int64(rapid.IntRange(0, 5).Draw(t, "qty")), AsOf: propAt(t)}
	return propFact{"ListingSnapshot", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyListingSnapshot(in)
	}}
}

func propContentFact(t *rapid.T) propFact {
	if rapid.Bool().Draw(t, "publish") {
		in := propPublished(t)
		return propFact{"ContentPublished", func(v productview.View) (productview.View, productview.Outcome, error) {
			return v.ApplyContentPublished(in)
		}}
	}
	rev := int64(rapid.IntRange(-1, 4).Draw(t, "retireRev"))
	return propFact{"ContentRetired", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyContentRetired(rev)
	}}
}

func propPriceFact(t *rapid.T) propFact {
	if rapid.Bool().Draw(t, "change") {
		in := propPrice(t)
		return propFact{"PriceChanged", func(v productview.View) (productview.View, productview.Outcome, error) {
			return v.ApplyPriceChanged(in)
		}}
	}
	version := int64(rapid.IntRange(0, 4).Draw(t, "withdrawVersion"))
	return propFact{"PriceWithdrawn", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyPriceWithdrawn(version)
	}}
}

func propFactGen() *rapid.Generator[propFact] {
	return rapid.Custom(func(t *rapid.T) propFact {
		switch rapid.IntRange(0, 5).Draw(t, "family") {
		case 0:
			return propItemFact(t)
		case 1:
			return propFact{"ItemDiscontinued", func(v productview.View) (productview.View, productview.Outcome, error) {
				next, out := v.ApplyItemDiscontinued()
				return next, out, nil
			}}
		case 2:
			return propContentFact(t)
		case 3:
			return propPriceFact(t)
		}
		return propListingFact(t)
	})
}

// propCheckStep checks what one fold of one fact promises: a refused fact is ErrInvalidFact, Stale and changes
// nothing; Stale never changes the row; Applied always does; replaying the same fact is a no-op.
func propCheckStep(t *rapid.T, f propFact, before productview.View) productview.View {
	next, out, err := f.apply(before)
	if err != nil && !errors.Is(err, shared.ErrInvalidFact) {
		t.Fatalf("%s: error %v is not ErrInvalidFact", f.name, err)
	}
	if err != nil && out != productview.Stale {
		t.Fatalf("%s: refused with outcome %v, want Stale", f.name, out)
	}
	changed := !reflect.DeepEqual(before, next)
	if (out == productview.Applied) != changed {
		t.Fatalf("%s: outcome %v but changed = %v\nbefore %+v\nafter  %+v", f.name, out, changed, before, next)
	}
	again, out2, _ := f.apply(next)
	if out2 != productview.Stale || !reflect.DeepEqual(again, next) {
		t.Fatalf("%s: replay is not a no-op (outcome %v)\nfirst  %+v\nsecond %+v", f.name, out2, next, again)
	}
	return next
}

// propCheckRow checks the invariants every reachable row holds, given the row before the last fact.
func propCheckRow(t *rapid.T, before, v productview.View) {
	propCheckListings(t, before, v)
	propCheckMonotone(t, before, v)
	switch {
	case v.Purchasable() && (!v.Searchable() || !v.HasPrice() || !v.InStock()):
		t.Fatalf("purchasable without being searchable, priced and in stock: %+v", v)
	case v.Price == productview.PriceWithdrawn && (v.ListPriceMinor != 0 || v.EffectivePriceMinor != 0):
		t.Fatalf("a withdrawn price still carries amounts: %+v", v)
	case v.IsStub() != (v.Title == ""):
		t.Fatalf("IsStub disagrees with the title: %+v", v)
	}
	restored, err := productview.Restore(v.Snapshot())
	if err != nil || !reflect.DeepEqual(restored, v) {
		t.Fatalf("Restore(Snapshot(v)) = %+v, %v; want the row itself %+v", restored, err, v)
	}
}

func propCheckListings(t *rapid.T, before, v productview.View) {
	t.Helper()
	for i, l := range v.Listings {
		if i > 0 && v.Listings[i-1].ListingID >= l.ListingID {
			t.Fatalf("listings not strictly ordered by id: %+v", v.Listings)
		}
		if l.AvailableQty < 0 || !shared.ValidID(l.ListingID) {
			t.Fatalf("listing %+v cannot be held", l)
		}
		j := slices.IndexFunc(before.Listings, func(b productview.Listing) bool { return b.ListingID == l.ListingID })
		if j >= 0 && l.AsOf.Before(before.Listings[j].AsOf) {
			t.Fatalf("listing %s asOf moved back: %v -> %v", l.ListingID, before.Listings[j].AsOf, l.AsOf)
		}
	}
}

func propCheckMonotone(t *rapid.T, before, v productview.View) {
	t.Helper()
	switch {
	case v.PriceVersion < before.PriceVersion || v.ContentRevision < before.ContentRevision:
		t.Fatalf("a version went backwards: %+v -> %+v", before, v)
	case before.Item == productview.ItemDiscontinued && v.Item != productview.ItemDiscontinued:
		t.Fatalf("a discontinued item came back: %+v", v)
	case before.Title != "" && v.Title != before.Title:
		t.Fatalf("the title changed: %q -> %q", before.Title, v.Title)
	}
}

// TestFoldsKeepTheRowInsideItsContractProp: any sequence of any facts (valid, invalid, stale, replayed) on one row: every
// refusal is ErrInvalidFact and changes nothing, Stale is exactly "unchanged", Applied is exactly "changed", a replay
// is a no-op, listings stay ordered and non-negative, asOf/price version/content revision never go backwards, a
// discontinued item never returns, the title is immutable, and the row always survives Snapshot/Restore.
func TestFoldsKeepTheRowInsideItsContractProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v, err := productview.Stub("item-1")
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range rapid.SliceOfN(propFactGen(), 0, 40).Draw(t, "facts") {
			next := propCheckStep(t, f, v)
			propCheckRow(t, v, next)
			v = next
		}
	})
}

type propAvail struct {
	listing string
	qty     int64
	asOf    time.Time
}

// TestAvailabilityFactsConvergeInAnyOrderProp: availability facts with distinct asOf per listing leave every listing at
// the quantity of its newest fact whatever the delivery order (the per-listing monotonic guard).
func TestAvailabilityFactsConvergeInAnyOrderProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var facts []propAvail
		for _, id := range []string{"l1", "l2", "l3"} {
			secs := rapid.SliceOfNDistinct(rapid.IntRange(1, 9), 0, 5, func(n int) int { return n }).Draw(t, "secs-"+id)
			for _, s := range secs {
				facts = append(facts, propAvail{id, int64(rapid.IntRange(0, 9).Draw(t, "qty")), propBase.Add(time.Duration(s) * time.Second)})
			}
		}
		order := rapid.Permutation(facts).Draw(t, "order")
		v, _ := productview.Stub("item-1")
		for _, f := range order {
			next, _, err := v.ApplyAvailability(productview.AvailabilityChanged{ListingID: f.listing, NodeID: "n1", AvailableQty: f.qty, AsOf: f.asOf})
			if err != nil {
				t.Fatal(err)
			}
			v = next
		}
		propExpectNewest(t, v, facts, order)
	})
}

func propExpectNewest(t *rapid.T, v productview.View, facts, order []propAvail) {
	t.Helper()
	newest := map[string]propAvail{}
	for _, f := range facts {
		if cur, ok := newest[f.listing]; !ok || f.asOf.After(cur.asOf) {
			newest[f.listing] = f
		}
	}
	if len(v.Listings) != len(newest) {
		t.Fatalf("%d listings, want %d", len(v.Listings), len(newest))
	}
	for _, l := range v.Listings {
		if w := newest[l.ListingID]; l.AvailableQty != w.qty || !l.AsOf.Equal(w.asOf) {
			t.Fatalf("listing %s = %d at %v, want %d at %v (order %+v)", l.ListingID, l.AvailableQty, l.AsOf, w.qty, w.asOf, order)
		}
	}
}

type propPriceEvent struct {
	withdraw bool
	version  int64
	list     int64
	eff      int64
}

// TestPriceFactsConvergeInAnyOrderProp: price changes (distinct versions) and withdrawals (any versions) leave the row at
// the highest version seen, withdrawn when a withdrawal carries that version (it wins a tie with a change), whatever the
// delivery order: an older replay can never revive a withdrawn price.
func TestPriceFactsConvergeInAnyOrderProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		versions := rapid.SliceOfNDistinct(rapid.IntRange(1, 8), 0, 6, func(n int) int { return n }).Draw(t, "versions")
		var events []propPriceEvent
		for _, ver := range versions {
			events = append(events, propPriceEvent{version: int64(ver), list: int64(rapid.IntRange(0, 9).Draw(t, "list")), eff: int64(rapid.IntRange(0, 9).Draw(t, "eff"))})
		}
		for _, ver := range rapid.SliceOfN(rapid.IntRange(1, 8), 0, 4).Draw(t, "withdrawn") {
			events = append(events, propPriceEvent{withdraw: true, version: int64(ver)})
		}
		order := rapid.Permutation(events).Draw(t, "order")
		v, _ := productview.Stub("item-1")
		for _, e := range order {
			var err error
			if e.withdraw {
				v, _, err = v.ApplyPriceWithdrawn(e.version)
			} else {
				v, _, err = v.ApplyPriceChanged(productview.PriceChanged{Currency: "USD", ListPriceMinor: e.list, EffectivePriceMinor: e.eff, Version: e.version})
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		propExpectPrice(t, v, events, order)
	})
}

func propExpectPrice(t *rapid.T, v productview.View, events, order []propPriceEvent) {
	var top int64
	for _, e := range events {
		top = max(top, e.version)
	}
	if top == 0 {
		if v.Price != productview.PriceNone || v.PriceVersion != 0 {
			t.Fatalf("no price fact but %+v", v)
		}
		return
	}
	if v.PriceVersion != top {
		t.Fatalf("price version %d, want the highest %d (order %+v)", v.PriceVersion, top, order)
	}
	withdrawn := slices.ContainsFunc(events, func(e propPriceEvent) bool { return e.withdraw && e.version == top })
	if withdrawn {
		if v.Price != productview.PriceWithdrawn || v.ListPriceMinor != 0 || v.EffectivePriceMinor != 0 {
			t.Fatalf("want withdrawn at %d, got %+v (order %+v)", top, v, order)
		}
		return
	}
	i := slices.IndexFunc(events, func(e propPriceEvent) bool { return !e.withdraw && e.version == top })
	if v.Price != productview.PriceActive || v.ListPriceMinor != events[i].list || v.EffectivePriceMinor != events[i].eff {
		t.Fatalf("want the change of version %d %+v, got %+v (order %+v)", top, events[i], v, order)
	}
}

type propContentEvent struct {
	retire bool
	rev    int64
	desc   string
}

// TestContentFactsConvergeInAnyOrderProp: publications (distinct revisions) and retirements of a named revision leave the
// row at the highest revision seen, RETIRED when a retirement names that revision (it wins a tie), carrying the
// description of the publication at that revision, whatever the delivery order. (A retirement without a revision,
// documented as always applied, is order dependent by design and is not generated here.)
func TestContentFactsConvergeInAnyOrderProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		revs := rapid.SliceOfNDistinct(rapid.IntRange(1, 8), 0, 6, func(n int) int { return n }).Draw(t, "revs")
		var events []propContentEvent
		for _, r := range revs {
			events = append(events, propContentEvent{rev: int64(r), desc: rapid.StringMatching(`[a-z]{1,5}`).Draw(t, "desc")})
		}
		for _, r := range rapid.SliceOfN(rapid.IntRange(1, 8), 0, 4).Draw(t, "retired") {
			events = append(events, propContentEvent{retire: true, rev: int64(r)})
		}
		order := rapid.Permutation(events).Draw(t, "order")
		v, _ := productview.Stub("item-1")
		for _, e := range order {
			var err error
			if e.retire {
				v, _, err = v.ApplyContentRetired(e.rev)
			} else {
				v, _, err = v.ApplyContentPublished(productview.PublishedContent{Revision: e.rev, Description: e.desc})
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		propExpectContent(t, v, events, order)
	})
}

func propExpectContent(t *rapid.T, v productview.View, events, order []propContentEvent) {
	var top int64
	for _, e := range events {
		top = max(top, e.rev)
	}
	if top == 0 {
		if v.Content != productview.ContentNone || v.ContentRevision != 0 {
			t.Fatalf("no content fact but %+v", v)
		}
		return
	}
	if v.ContentRevision != top {
		t.Fatalf("content revision %d, want the highest %d (order %+v)", v.ContentRevision, top, order)
	}
	if slices.ContainsFunc(events, func(e propContentEvent) bool { return e.retire && e.rev == top }) {
		if v.Content != productview.ContentRetired {
			t.Fatalf("want RETIRED at %d, got %+v (order %+v)", top, v, order)
		}
		return
	}
	i := slices.IndexFunc(events, func(e propContentEvent) bool { return !e.retire && e.rev == top })
	if i < 0 {
		// only retirements name the top revision, handled above; a top without any event cannot happen
		t.Fatalf("top revision %d has no event", top)
	}
	if v.Content != productview.ContentPublished || v.Description != events[i].desc {
		t.Fatalf("want PUBLISHED %q at %d, got %+v (order %+v)", events[i].desc, top, v, order)
	}
}

// TestFoldsRefuseExactlyTheInvalidFactsProp: each fold accepts a fact iff it meets the documented field rules (title of
// 1..500 characters after trimming, three upper-case letters of currency, amounts and versions in range, valid ids and
// non-negative quantity with an asOf) and refuses every other with ErrInvalidFact.
func TestFoldsRefuseExactlyTheInvalidFactsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v, _ := productview.Stub("item-1")

		title := rapid.OneOf(rapid.String(), rapid.StringMatching(`[ a-z]{0,6}`), rapid.StringMatching(`[a-z ]{498,503}`)).Draw(t, "title")
		_, _, err := v.ApplyItemCreated(productview.ItemCreated{Title: title})
		trimmed := strings.TrimSpace(title)
		propWant(t, "title", err, trimmed != "" && len([]rune(trimmed)) <= productview.MaxTitle)

		p := propPrice(t)
		_, _, err = v.ApplyPriceChanged(p)
		okCurrency := len(p.Currency) == 3 && strings.ToUpper(p.Currency) == p.Currency && strings.Trim(p.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
		propWant(t, "price", err, p.Version >= 1 && okCurrency && p.ListPriceMinor >= 0 && p.EffectivePriceMinor >= 0)

		a := productview.AvailabilityChanged{
			ListingID: propListing(t), NodeID: propNode(t), AvailableQty: int64(rapid.IntRange(-1, 3).Draw(t, "qty")), AsOf: propAt(t),
		}
		_, _, err = v.ApplyAvailability(a)
		propWant(t, "availability", err, shared.ValidID(a.ListingID) && shared.ValidID(a.NodeID) && a.AvailableQty >= 0 && !a.AsOf.IsZero())

		c := propPublished(t)
		_, _, err = v.ApplyContentPublished(c)
		propWant(t, "content", err, c.Revision >= 1 && (c.CategoryID == "" || shared.ValidID(c.CategoryID)))
	})
}

func propWant(t *rapid.T, what string, err error, valid bool) {
	t.Helper()
	if valid && err != nil {
		t.Fatalf("%s: valid fact refused: %v", what, err)
	}
	if !valid && !errors.Is(err, shared.ErrInvalidFact) {
		t.Fatalf("%s: invalid fact accepted or wrong error: %v", what, err)
	}
}
