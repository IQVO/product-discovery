package productview_test

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/IQVO/product-discovery/internal/domain/productview"
	"github.com/IQVO/product-discovery/internal/domain/shared"
)

// The model-based test of one ProductView row (STANDARD section 2). The model below is written from the fold rules in
// ADR 0003 and the method comments (per-source guards: listing asOf, content revision, price version; a stub until
// the item master announces the title), not from the fold code: plain fields, one map of listings, the state enums.

const mbItemID = "item-1"

var mbEpoch = time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

// mbListing is the model of one listing.
type mbListing struct {
	node  string
	live  bool
	known bool // a state fact (or a snapshot) said whether it is LIVE or SUPPRESSED
	qty   int64
	asOf  time.Time
}

// mbModel is the model of the row.
type mbModel struct {
	title           string
	hazmat, fragile bool
	item            productview.ItemState
	content         productview.ContentState
	rev             int64
	desc            string
	bullets         []string
	attrs           []productview.Attribute
	media           []productview.Media
	category        string
	price           productview.PriceState
	pver            int64
	currency        string
	list, eff       int64
	listings        map[string]mbListing
}

func mbCopy[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return append([]T(nil), s...)
}

// view is the row the model predicts.
func (m *mbModel) view() productview.View {
	v := productview.View{
		CatalogItemID: mbItemID, Title: m.title, Hazmat: m.hazmat, Fragile: m.fragile, Item: m.item,
		Content: m.content, ContentRevision: m.rev, Description: m.desc, Bullets: mbCopy(m.bullets),
		Attributes: mbCopy(m.attrs), Media: mbCopy(m.media), CategoryID: m.category,
		Price: m.price, PriceVersion: m.pver, Currency: m.currency, ListPriceMinor: m.list, EffectivePriceMinor: m.eff,
	}
	ids := make([]string, 0, len(m.listings))
	for id := range m.listings {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		l := m.listings[id]
		state := productview.ListingSuppressed
		if l.live {
			state = productview.ListingLive
		}
		v.Listings = append(v.Listings, productview.Listing{ListingID: id, NodeID: l.node, State: state, AvailableQty: l.qty, AsOf: l.asOf, StateKnown: l.known})
	}
	return v
}

func (m *mbModel) inStock() bool {
	for _, l := range m.listings {
		if l.live && l.qty > 0 {
			return true
		}
	}
	return false
}

func (m *mbModel) searchable() bool {
	return m.item == productview.ItemActive && m.content == productview.ContentPublished
}

func (m *mbModel) purchasable() bool {
	return m.searchable() && m.price == productview.PriceActive && m.inStock()
}

// mbChoice is a drawn input value and whether the documented field rules accept it.
type mbChoice struct {
	value string
	ok    bool
}

var (
	mbGoodListings = []string{"l1", "l2", "l3", "L" + strings.Repeat("x", shared.MaxID-1)}
	mbBadListings  = []string{"", "bad id", "-l1", "L" + strings.Repeat("x", shared.MaxID)}
	mbGoodNodes    = []string{"n1", "n2"}
	mbBadNodes     = []string{"", "bad node", ".n"}
)

// mbDraw picks from good three times in four, else from bad.
func mbDraw(t *rapid.T, label string, good, bad []string) mbChoice {
	if len(bad) > 0 && rapid.IntRange(0, 3).Draw(t, label+"Bad") == 0 {
		return mbChoice{rapid.SampledFrom(bad).Draw(t, label), false}
	}
	return mbChoice{rapid.SampledFrom(good).Draw(t, label), true}
}

func mbAsOf(t *rapid.T) time.Time {
	if rapid.IntRange(0, 7).Draw(t, "zeroAsOf") == 0 {
		return time.Time{}
	}
	return mbEpoch.Add(time.Duration(rapid.IntRange(0, 5).Draw(t, "asOf")) * time.Second)
}

func mbQty(t *rapid.T) int64 {
	return rapid.SampledFrom([]int64{-1, 0, 1, 1, 5, math.MaxInt64}).Draw(t, "qty")
}

// mbHarness drives the real row and the model side by side.
type mbHarness struct {
	cov *modelCoverage
	v   productview.View
	m   mbModel
}

// run folds one fact. refused says the model expects ErrInvalidFact (outcome Stale, row and receiver unchanged);
// otherwise apply updates the model and reports whether the fact is Applied, and the row must equal the model's.
func (h *mbHarness) run(t *rapid.T, name string, fold func(productview.View) (productview.View, productview.Outcome, error), refused bool, apply func() bool) {
	before := h.v.Snapshot()
	next, out, err := fold(h.v)
	if !reflect.DeepEqual(h.v, before) {
		t.Fatalf("%s mutated its receiver:\nbefore %+v\nafter  %+v", name, before, h.v)
	}
	if refused {
		if !errors.Is(err, shared.ErrInvalidFact) || out != productview.Stale || !reflect.DeepEqual(next, before) {
			t.Fatalf("%s: want a refusal that changes nothing, got outcome %v err %v\nbefore %+v\nafter  %+v", name, out, err, before, next)
		}
		h.cov.hit("refused:" + name)
		return
	}
	if err != nil {
		t.Fatalf("%s: unexpected error %v", name, err)
	}
	want, tag := productview.Stale, "stale:"
	if apply() {
		want, tag = productview.Applied, "ok:"
	}
	if out != want {
		t.Fatalf("%s: outcome %v, model %v", name, out, want)
	}
	if exp := h.m.view(); !reflect.DeepEqual(next, exp) {
		t.Fatalf("%s: row differs from the model\ngot   %+v\nmodel %+v", name, next, exp)
	}
	h.cov.hit(tag + name)
	h.v = next
}

func (h *mbHarness) itemCreated(t *rapid.T) {
	type title struct{ raw, trimmed string }
	valid := []title{{"Kettle", "Kettle"}, {"  Mug \t", "Mug"}, {strings.Repeat("é", 500), strings.Repeat("é", 500)}, {"Pan", "Pan"}}
	invalid := []title{{"", ""}, {"   ", ""}, {strings.Repeat("é", 501), ""}, {"\t\n", ""}}
	pick, ok := rapid.SampledFrom(valid).Draw(t, "title"), true
	if rapid.IntRange(0, 3).Draw(t, "titleBad") == 0 {
		pick, ok = rapid.SampledFrom(invalid).Draw(t, "badTitle"), false
	}
	in := productview.ItemCreated{Title: pick.raw, Hazmat: rapid.Bool().Draw(t, "hazmat"), Fragile: rapid.Bool().Draw(t, "fragile")}
	h.run(t, "itemCreated", func(v productview.View) (productview.View, productview.Outcome, error) { return v.ApplyItemCreated(in) }, !ok, func() bool {
		if h.m.title != "" {
			return false // the title is immutable once announced
		}
		h.m.title, h.m.hazmat, h.m.fragile = pick.trimmed, in.Hazmat, in.Fragile
		if h.m.item == productview.ItemStub {
			h.m.item = productview.ItemActive
		}
		return true
	})
}

func (h *mbHarness) itemDiscontinued(t *rapid.T) {
	// DISCONTINUED is absorbing: gated (one draw in five once announced, one in two on a stub) so the other states stay
	// reachable at the default depth
	gate := 4
	if h.m.title == "" {
		gate = 1
	}
	if rapid.IntRange(0, gate).Draw(t, "discontinue") != 0 {
		return
	}
	h.run(t, "itemDiscontinued", func(v productview.View) (productview.View, productview.Outcome, error) {
		next, out := v.ApplyItemDiscontinued()
		return next, out, nil
	}, false, func() bool {
		if h.m.item == productview.ItemDiscontinued {
			return false
		}
		h.m.item = productview.ItemDiscontinued
		return true
	})
}

func (h *mbHarness) listingCreated(t *rapid.T) {
	id, node := mbDraw(t, "listing", mbGoodListings, mbBadListings), mbDraw(t, "node", mbGoodNodes, mbBadNodes)
	in := productview.ListingCreated{ListingID: id.value, NodeID: node.value}
	h.run(t, "listingCreated", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyListingCreated(in)
	}, !id.ok || !node.ok, func() bool {
		l, exists := h.m.listings[id.value]
		if exists && l.known {
			return false
		}
		if !exists {
			l = mbListing{node: node.value, live: true}
		}
		l.known = true // a listing an availability fact created first keeps its node and quantity
		h.m.listings[id.value] = l
		return true
	})
}

func (h *mbHarness) availability(t *rapid.T) {
	id, node := mbDraw(t, "listing", mbGoodListings, mbBadListings), mbDraw(t, "node", mbGoodNodes, mbBadNodes)
	in := productview.AvailabilityChanged{ListingID: id.value, NodeID: node.value, AvailableQty: mbQty(t), AsOf: mbAsOf(t)}
	bad := !id.ok || !node.ok || in.AvailableQty < 0 || in.AsOf.IsZero()
	h.run(t, "availability", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyAvailability(in)
	}, bad, func() bool {
		l, exists := h.m.listings[id.value]
		if !exists {
			l = mbListing{node: node.value, live: true}
		} else if !in.AsOf.After(l.asOf) {
			return false
		}
		l.qty, l.asOf = in.AvailableQty, in.AsOf
		h.m.listings[id.value] = l
		return true
	})
}

// listingState draws valid ids only: ApplyListingState validates nothing and its callers check the id first
// (precondition, PBT.md Observation O1).
func (h *mbHarness) listingState(t *rapid.T) {
	id := rapid.SampledFrom(mbGoodListings).Draw(t, "stateListing")
	live := rapid.Bool().Draw(t, "live")
	state := productview.ListingSuppressed
	if live {
		state = productview.ListingLive
	}
	h.run(t, "listingState", func(v productview.View) (productview.View, productview.Outcome, error) {
		next, out := v.ApplyListingState(id, state)
		return next, out, nil
	}, false, func() bool {
		l, exists := h.m.listings[id]
		if exists && l.known && l.live == live {
			return false
		}
		l.live, l.known = live, true
		h.m.listings[id] = l
		return true
	})
}

func (h *mbHarness) listingSnapshot(t *rapid.T) {
	id, node := mbDraw(t, "listing", mbGoodListings, mbBadListings), mbDraw(t, "node", mbGoodNodes, mbBadNodes)
	in := productview.ListingSnapshot{ListingID: id.value, NodeID: node.value, Suppressed: rapid.Bool().Draw(t, "suppressed"), AvailableQty: mbQty(t), AsOf: mbAsOf(t)}
	// a zero asOf means "never fed": the quantity is not read, so only a fed snapshot can carry a bad quantity
	bad := !id.ok || !node.ok || (!in.AsOf.IsZero() && in.AvailableQty < 0)
	h.run(t, "listingSnapshot", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyListingSnapshot(in)
	}, bad, func() bool {
		l, exists := h.m.listings[id.value]
		applied := false
		if !exists || !l.known { // a snapshot never rewinds a state a state fact set (ADR 0002 A16)
			l.live, l.known, l.node, applied = !in.Suppressed, true, node.value, true
		}
		if !in.AsOf.IsZero() && in.AsOf.After(l.asOf) {
			l.qty, l.asOf, applied = in.AvailableQty, in.AsOf, true
		}
		h.m.listings[id.value] = l
		return applied
	})
}

func (h *mbHarness) contentPublished(t *rapid.T) {
	cat := mbDraw(t, "category", []string{"", "c1", "c2"}, []string{"bad cat", "-c"})
	in := productview.PublishedContent{
		Revision:    rapid.Int64Range(-1, 5).Draw(t, "rev"),
		Description: rapid.SampledFrom([]string{"", "d1", "d2"}).Draw(t, "desc"),
		CategoryID:  cat.value,
	}
	for i := range rapid.IntRange(0, 2).Draw(t, "parts") {
		in.Bullets = append(in.Bullets, rapid.StringMatching(`[a-z]{1,3}`).Draw(t, "bullet"))
		in.Attributes = append(in.Attributes, productview.Attribute{Name: "a", Value: rapid.StringMatching(`[a-z]{1,3}`).Draw(t, "attr"), Unit: "cm"})
		in.Media = append(in.Media, productview.Media{MediaID: "m" + string(rune('0'+i)), URL: "https://x/m.png", Role: "PRIMARY"})
	}
	h.run(t, "contentPublished", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyContentPublished(in)
	}, in.Revision < 1 || !cat.ok, func() bool {
		if in.Revision <= h.m.rev {
			return false
		}
		h.m.content, h.m.rev, h.m.desc, h.m.category = productview.ContentPublished, in.Revision, in.Description, in.CategoryID
		h.m.bullets, h.m.attrs, h.m.media = mbCopy(in.Bullets), mbCopy(in.Attributes), mbCopy(in.Media)
		return true
	})
}

// contentRetired: revision 0 does not name a revision and is always applied (unless already retired); a named
// revision older than the one folded is stale; a newer retire is recorded even over a retired row.
func (h *mbHarness) contentRetired(t *rapid.T) {
	rev := rapid.Int64Range(-1, 5).Draw(t, "retireRev")
	h.run(t, "contentRetired", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyContentRetired(rev)
	}, rev < 0, func() bool {
		if h.m.content == productview.ContentRetired && rev <= h.m.rev {
			return false
		}
		if rev > 0 && rev < h.m.rev {
			return false
		}
		h.m.content = productview.ContentRetired
		if rev > h.m.rev {
			h.m.rev = rev
		}
		return true
	})
}

func mbCurrencyOK(c string) bool {
	if len(c) != 3 {
		return false
	}
	for _, r := range c {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func (h *mbHarness) priceChanged(t *rapid.T) {
	amount := rapid.SampledFrom([]int64{-1, 0, 1, 2500, math.MaxInt64})
	in := productview.PriceChanged{
		Currency:            mbDraw(t, "currency", []string{"USD", "EUR", "AAA", "ZZZ"}, []string{"usd", "EU", "USDX", "", "US1", "@AA", "[ZZ"}).value,
		ListPriceMinor:      amount.Draw(t, "list"),
		EffectivePriceMinor: amount.Draw(t, "effective"),
		Version:             rapid.Int64Range(-1, 5).Draw(t, "version"),
	}
	bad := in.Version < 1 || !mbCurrencyOK(in.Currency) || in.ListPriceMinor < 0 || in.EffectivePriceMinor < 0
	h.run(t, "priceChanged", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyPriceChanged(in)
	}, bad, func() bool {
		if in.Version <= h.m.pver {
			return false
		}
		h.m.price, h.m.pver = productview.PriceActive, in.Version
		h.m.currency, h.m.list, h.m.eff = in.Currency, in.ListPriceMinor, in.EffectivePriceMinor
		return true
	})
}

// priceWithdrawn: a withdrawal at the version folded so far applies (the snapshot case) unless the price is already
// withdrawn at it; an older one is stale; a newer one is recorded even over a withdrawn price.
func (h *mbHarness) priceWithdrawn(t *rapid.T) {
	version := rapid.Int64Range(-1, 5).Draw(t, "withdrawVersion")
	h.run(t, "priceWithdrawn", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyPriceWithdrawn(version)
	}, version < 1, func() bool {
		if version < h.m.pver || (h.m.price == productview.PriceWithdrawn && version == h.m.pver) {
			return false
		}
		h.m.price, h.m.pver, h.m.list, h.m.eff = productview.PriceWithdrawn, version, 0, 0
		return true
	})
}

// advance runs the next legal happy-path fact towards a purchasable row (announce, publish, price, list, stock), with
// the same postconditions as the random commands; without it the random mix (withdrawals, retirements, suppressions)
// reaches a purchasable row too rarely at rapid's default 100 checks.
func (h *mbHarness) advance(t *rapid.T) {
	m := &h.m
	switch {
	case m.title == "":
		h.run(t, "itemCreated", func(v productview.View) (productview.View, productview.Outcome, error) {
			return v.ApplyItemCreated(productview.ItemCreated{Title: "Kettle"})
		}, false, func() bool {
			m.title = "Kettle"
			if m.item == productview.ItemStub {
				m.item = productview.ItemActive
			}
			return true
		})
	case m.content != productview.ContentPublished:
		in := productview.PublishedContent{Revision: m.rev + 1, Description: "d1", CategoryID: "c1"}
		h.run(t, "contentPublished", func(v productview.View) (productview.View, productview.Outcome, error) {
			return v.ApplyContentPublished(in)
		}, false, func() bool {
			m.content, m.rev, m.desc, m.category, m.bullets, m.attrs, m.media = productview.ContentPublished, in.Revision, "d1", "c1", nil, nil, nil
			return true
		})
	case m.price != productview.PriceActive:
		in := productview.PriceChanged{Currency: "USD", ListPriceMinor: 3000, EffectivePriceMinor: 2500, Version: m.pver + 1}
		h.run(t, "priceChanged", func(v productview.View) (productview.View, productview.Outcome, error) {
			return v.ApplyPriceChanged(in)
		}, false, func() bool {
			m.price, m.pver, m.currency, m.list, m.eff = productview.PriceActive, in.Version, "USD", 3000, 2500
			return true
		})
	case !m.inStock():
		h.stock(t)
	}
}

// stock makes listing l1 live (a restore) or gives it a newer positive quantity.
func (h *mbHarness) stock(t *rapid.T) {
	l, exists := h.m.listings["l1"]
	if exists && !l.live {
		h.run(t, "listingState", func(v productview.View) (productview.View, productview.Outcome, error) {
			next, out := v.ApplyListingState("l1", productview.ListingLive)
			return next, out, nil
		}, false, func() bool {
			l.live, l.known = true, true
			h.m.listings["l1"] = l
			return true
		})
		return
	}
	at := mbEpoch
	if exists && !l.asOf.Before(at) {
		at = l.asOf.Add(time.Second)
	}
	in := productview.AvailabilityChanged{ListingID: "l1", NodeID: "n1", AvailableQty: 3, AsOf: at}
	h.run(t, "availability", func(v productview.View) (productview.View, productview.Outcome, error) {
		return v.ApplyAvailability(in)
	}, false, func() bool {
		if !exists {
			l = mbListing{node: "n1", live: true}
		}
		l.qty, l.asOf = 3, at
		h.m.listings["l1"] = l
		return true
	})
}

// check is the invariant action: the row equals the model, the derived reads agree with the model's rules, and the
// row survives a storage round trip.
func (h *mbHarness) check(t *rapid.T) {
	if exp := h.m.view(); !reflect.DeepEqual(h.v, exp) {
		t.Fatalf("row differs from the model\ngot   %+v\nmodel %+v", h.v, exp)
	}
	type reads struct{ stub, inStock, searchable, hasPrice, purchasable bool }
	got := reads{h.v.IsStub(), h.v.InStock(), h.v.Searchable(), h.v.HasPrice(), h.v.Purchasable()}
	want := reads{h.m.title == "", h.m.inStock(), h.m.searchable(), h.m.price == productview.PriceActive, h.m.purchasable()}
	if got != want {
		t.Fatalf("reads %+v, model %+v (row %+v)", got, want, h.v)
	}
	restored, err := productview.Restore(h.v.Snapshot())
	if err != nil || !reflect.DeepEqual(restored, h.v) {
		t.Fatalf("Restore(Snapshot(v)) = %+v, %v; want the row %+v", restored, err, h.v)
	}
}

func (h *mbHarness) states() []string {
	s := []string{"item:" + string(h.m.item), "content:" + string(h.m.content), "price:" + string(h.m.price)}
	if h.m.title == "" && h.m.item == productview.ItemDiscontinued {
		s = append(s, "state:discontinued-stub")
	}
	if h.m.purchasable() {
		s = append(s, "state:purchasable")
	}
	for _, l := range h.m.listings {
		if !l.live {
			s = append(s, "state:listing-suppressed")
		}
		if !l.known {
			s = append(s, "state:listing-state-unknown")
		}
	}
	return s
}

func runProductViewModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		v, err := productview.Stub(mbItemID)
		if err != nil {
			t.Fatal(err)
		}
		h := &mbHarness{cov: cov, v: v, m: mbModel{listings: map[string]mbListing{}}}
		cov.repeat(t, map[string]func(*rapid.T){
			"itemCreated":      h.itemCreated,
			"itemDiscontinued": h.itemDiscontinued,
			"listingCreated":   h.listingCreated,
			"availability":     h.availability,
			"listingState":     h.listingState,
			"listingSnapshot":  h.listingSnapshot,
			"contentPublished": h.contentPublished,
			"contentRetired":   h.contentRetired,
			"priceChanged":     h.priceChanged,
			"priceWithdrawn":   h.priceWithdrawn,
			"advance":          h.advance,
		}, h.check, h.states)
	})
}

// TestProductViewFollowsItsModelProp: any sequence of facts (valid, stale, replayed and invalid) folded into one row
// gives exactly the row, outcome and reads an independent model of the ADR 0003 guard rules predicts; an invalid fact
// is ErrInvalidFact and changes neither the row nor its receiver; every reachable row survives Restore(Snapshot(v)).
func TestProductViewFollowsItsModelProp(t *testing.T) {
	runProductViewModel(t, nil)
}

// TestProductViewModelPropCoverage: at rapid's default depth the generator reaches every command outcome (accepted,
// stale, refused where a refusal exists) and every non-initial state.
func TestProductViewModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runProductViewModel(t, cov)
	var tags []string
	for _, a := range []string{"itemCreated", "listingCreated", "availability", "listingSnapshot", "contentPublished", "contentRetired", "priceChanged", "priceWithdrawn"} {
		tags = append(tags, "ok:"+a, "stale:"+a, "refused:"+a)
	}
	tags = append(tags, "ok:itemDiscontinued", "stale:itemDiscontinued", "ok:listingState", "stale:listingState",
		"item:ACTIVE", "item:DISCONTINUED", "content:PUBLISHED", "content:RETIRED", "price:ACTIVE", "price:WITHDRAWN",
		"state:discontinued-stub", "state:purchasable", "state:listing-suppressed", "state:listing-state-unknown")
	cov.require(t, tags...)
}
