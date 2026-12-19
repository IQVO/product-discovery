package usecases_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/IQVO/product-discovery/internal/application/ports"
	"github.com/IQVO/product-discovery/internal/application/usecases"
	"github.com/IQVO/product-discovery/internal/domain/categoryview"
	"github.com/IQVO/product-discovery/internal/domain/productview"
	"github.com/IQVO/product-discovery/internal/domain/search"
	"github.com/IQVO/product-discovery/internal/domain/shared"
)

var (
	propItems = []string{"i1", "i2", "i3"}
	propEpoch = time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
)

// propListingM is the model of one listing: live unless suppressed, quantity guarded by asOf.
type propListingM struct {
	qty  int64
	asOf time.Time
	live bool
}

// propItemM is the model of one ProductView row, written from the ADR 0003 guard rules and nothing else.
type propItemM struct {
	title        string
	discontinued bool
	listings     map[string]*propListingM
	content      string // "", "PUBLISHED" or "RETIRED"
	rev          int64
	desc         string
	category     string
	price        string // "", "ACTIVE" or "WITHDRAWN"
	pver         int64
	eff          int64
}

func (m *propItemM) listing(id string) *propListingM {
	l, ok := m.listings[id]
	if !ok {
		l = &propListingM{live: true}
		m.listings[id] = l
	}
	return l
}

func (m *propItemM) inStock() bool {
	for _, l := range m.listings {
		if l.live && l.qty > 0 {
			return true
		}
	}
	return false
}

func (m *propItemM) visible() bool { return m.title != "" }
func (m *propItemM) searchable() bool {
	return m.visible() && !m.discontinued && m.content == "PUBLISHED"
}
func (m *propItemM) purchasable() bool {
	return m.searchable() && m.price == "ACTIVE" && m.inStock()
}

// retire follows the documented rule: revision 0 is always applied; a retire of an older revision is stale, and so is a
// repeat of an already retired revision.
func (m *propItemM) retire(rev int64) {
	if (m.content == "RETIRED" && rev <= m.rev) || (rev != 0 && rev < m.rev) {
		return
	}
	m.content, m.rev = "RETIRED", max(m.rev, rev)
}

func (m *propItemM) withdraw(version int64) {
	if version < m.pver || (m.price == "WITHDRAWN" && version == m.pver) {
		return
	}
	m.price, m.pver, m.eff = "WITHDRAWN", version, 0
}

// propProjection is the harness: the real consumers and queries over the in-memory store, and the model beside them.
type propProjection struct {
	cov     *modelCoverage
	t       *rapid.T
	env     *env
	items   map[string]*propItemM
	owner   map[string]string // known listing id -> item id (the listing map)
	treeVer int64
	sent    []usecases.Meta // events whose claim was committed (a refused fact rolls its claim back)
	last    usecases.Meta
}

func newPropProjection(t *rapid.T, cov *modelCoverage) *propProjection {
	h := &propProjection{cov: cov, t: t, env: newEnv(), items: map[string]*propItemM{}, owner: map[string]string{}}
	for _, id := range propItems {
		h.items[id] = &propItemM{listings: map[string]*propListingM{}}
	}
	return h
}

func (h *propProjection) meta() usecases.Meta {
	h.last = h.env.meta()
	return h.last
}

func (h *propProjection) item() (string, *propItemM) {
	id := rapid.SampledFrom(propItems).Draw(h.t, "item")
	return id, h.items[id]
}

func (h *propProjection) listingID(item string) string {
	return "l-" + item + "-" + rapid.SampledFrom([]string{"a", "b"}).Draw(h.t, "slot")
}

func (h *propProjection) asOf() time.Time {
	if rapid.IntRange(0, 7).Draw(h.t, "zeroAsOf") == 0 {
		return time.Time{}
	}
	return propEpoch.Add(time.Duration(rapid.IntRange(0, 5).Draw(h.t, "asOf")) * time.Second)
}

// settle checks the outcome of one consumed fact: the model says whether it is refused as an invalid fact (nothing
// may be stored then) or accepted.
func (h *propProjection) settle(what string, err error, invalid bool) bool {
	h.t.Helper()
	if invalid {
		if !errors.Is(err, shared.ErrInvalidFact) {
			h.t.Fatalf("%s: err = %v, want ErrInvalidFact", what, err)
		}
		h.cov.hit("refused:" + what)
		return false
	}
	if err != nil {
		h.t.Fatalf("%s: unexpected error %v", what, err)
	}
	h.cov.hit("ok:" + what)
	h.sent = append(h.sent, h.last)
	return true
}

func (h *propProjection) itemCreated(t *rapid.T) {
	id, m := h.item()
	title := rapid.SampledFrom([]string{"Kettle", " Mug ", "   ", "Pan kettle"}).Draw(t, "title")
	err := h.env.consumer.ApplyCatalogItemCreated(bg(), h.meta(), usecases.CatalogItemCreated{CatalogItemID: id, Title: title, Hazmat: true})
	if h.settle("ItemCreated", err, strings.TrimSpace(title) == "") && m.title == "" {
		m.title = strings.TrimSpace(title)
	}
}

func (h *propProjection) itemDiscontinued(*rapid.T) {
	id, m := h.item()
	if h.settle("ItemDiscontinued", h.env.consumer.ApplyCatalogItemDiscontinued(bg(), h.meta(), usecases.CatalogItemDiscontinued{CatalogItemID: id}), false) {
		m.discontinued = true
	}
}

func (h *propProjection) listingCreated(*rapid.T) {
	id, m := h.item()
	l := h.listingID(id)
	err := h.env.consumer.ApplyListingCreated(bg(), h.meta(), usecases.ListingCreated{ListingID: l, CatalogItemID: id, NodeID: "n1"})
	if h.settle("ListingCreated", err, false) {
		h.owner[l] = id
		m.listing(l)
	}
}

func (h *propProjection) availability(t *rapid.T) {
	id, m := h.item()
	l := h.listingID(id)
	qty := int64(rapid.IntRange(-1, 4).Draw(t, "qty"))
	asOf := h.asOf()
	err := h.env.consumer.ApplyListingAvailabilityChanged(bg(), h.meta(), usecases.ListingAvailabilityChanged{
		ListingID: l, CatalogItemID: id, NodeID: "n1", AvailableQty: qty, AsOf: asOf,
	})
	if !h.settle("Availability", err, qty < 0 || asOf.IsZero()) {
		return
	}
	h.owner[l] = id
	if cur := m.listing(l); asOf.After(cur.asOf) {
		cur.qty, cur.asOf = qty, asOf
	}
}

func (h *propProjection) listingState(t *rapid.T) {
	id, m := h.item()
	l := h.listingID(id)
	suppress := rapid.Bool().Draw(t, "suppress")
	err := h.env.consumer.ApplyListingStateChanged(bg(), h.meta(), usecases.ListingStateChanged{ListingID: l, Suppressed: suppress})
	if !h.settle("ListingState", err, false) {
		return
	}
	if _, known := h.owner[l]; known {
		m.listing(l).live = !suppress
	}
}

func (h *propProjection) contentPublished(t *rapid.T) {
	id, m := h.item()
	rev := int64(rapid.IntRange(0, 4).Draw(t, "rev"))
	cat := rapid.SampledFrom([]string{"", "k1", "k2", "k0", "bad cat"}).Draw(t, "category")
	desc := fmt.Sprintf("description %d", rapid.IntRange(0, 99).Draw(t, "desc"))
	err := h.env.consumer.ApplyProductContentPublished(bg(), h.meta(), usecases.ProductContentPublished{
		CatalogItemID: id, Content: productview.PublishedContent{Revision: rev, Description: desc, CategoryID: cat},
	})
	if h.settle("ContentPublished", err, rev < 1 || cat == "bad cat") && rev > m.rev {
		m.content, m.rev, m.desc, m.category = "PUBLISHED", rev, desc, cat
	}
}

func (h *propProjection) contentRetired(t *rapid.T) {
	id, m := h.item()
	rev := int64(rapid.IntRange(0, 4).Draw(t, "rev"))
	err := h.env.consumer.ApplyProductContentRetired(bg(), h.meta(), usecases.ProductContentRetired{CatalogItemID: id, Revision: rev})
	if h.settle("ContentRetired", err, false) {
		m.retire(rev)
	}
}

func (h *propProjection) priceChanged(t *rapid.T) {
	id, m := h.item()
	version := int64(rapid.IntRange(0, 4).Draw(t, "version"))
	eff := int64(rapid.IntRange(0, 30000).Draw(t, "eff"))
	err := h.env.consumer.ApplyItemPriceChanged(bg(), h.meta(), usecases.ItemPriceChanged{
		CatalogItemID: id, Price: productview.PriceChanged{Currency: "USD", ListPriceMinor: eff + 10, EffectivePriceMinor: eff, Version: version},
	})
	if h.settle("PriceChanged", err, version < 1) && version > m.pver {
		m.price, m.pver, m.eff = "ACTIVE", version, eff
	}
}

func (h *propProjection) priceWithdrawn(t *rapid.T) {
	id, m := h.item()
	version := int64(rapid.IntRange(0, 4).Draw(t, "version"))
	err := h.env.consumer.ApplyItemPriceWithdrawn(bg(), h.meta(), usecases.ItemPriceWithdrawn{CatalogItemID: id, Version: version})
	if h.settle("PriceWithdrawn", err, version < 1) {
		m.withdraw(version)
	}
}

// propTree is the tree a version publishes: k1 sits under k0 for odd versions and is a root for even ones.
func propTree(version int64) []categoryview.Category {
	k1 := categoryview.Category{ID: "k1", Name: "Kettles", Path: "Kettles"}
	if version%2 == 1 {
		k1.ParentID, k1.Path = "k0", "Home/Kettles"
	}
	return []categoryview.Category{
		{ID: "k0", Name: "Home", Path: "Home"}, k1,
		{ID: "k2", ParentID: "k0", Name: "Mugs", Path: "Home/Mugs"},
	}
}

func (h *propProjection) treePublished(t *rapid.T) {
	version := int64(rapid.IntRange(0, 6).Draw(t, "version"))
	err := h.env.consumer.ApplyCategoryTreePublished(bg(), h.meta(), usecases.CategoryTreePublished{Version: version, Categories: propTree(version)})
	if h.settle("TreePublished", err, version < 1) && version > h.treeVer {
		h.treeVer = version
	}
}

// replay redelivers an event id already consumed (a consumer's idempotency key is the CloudEvents id), carrying
// another fact: the inbox must swallow it whatever it says. The answer is the first delivery's (nil: acknowledged), no
// inbox or projection row is added, and the check action then proves that no row changed.
func (h *propProjection) replay(t *rapid.T) {
	if len(h.sent) == 0 {
		return
	}
	m := rapid.SampledFrom(h.sent).Draw(t, "replayed")
	id := rapid.SampledFrom(propItems).Draw(t, "target")
	before := h.env.store.Counts()
	if err := h.env.consumer.ApplyCatalogItemDiscontinued(bg(), m, usecases.CatalogItemDiscontinued{CatalogItemID: id}); err != nil {
		t.Fatalf("replayed event %s: %v", m.EventID, err)
	}
	if after := h.env.store.Counts(); after != before {
		t.Fatalf("replayed event %s stored something: %+v -> %+v", m.EventID, before, after)
	}
	h.cov.hit("ok:replay")
}

// poison feeds facts that can never be folded: each is refused as ErrInvalidFact and the store is exactly as before.
func (h *propProjection) poison(t *rapid.T) {
	c, bad := h.env.consumer, rapid.SampledFrom([]string{"", "bad id", "-x", strings.Repeat("a", 65)}).Draw(t, "badID")
	before := h.env.store.Counts()
	errs := []error{
		c.ApplyCatalogItemCreated(bg(), h.env.meta(), usecases.CatalogItemCreated{CatalogItemID: bad, Title: "T"}),
		c.ApplyListingAvailabilityChanged(bg(), h.env.meta(), usecases.ListingAvailabilityChanged{ListingID: bad, CatalogItemID: "i1", NodeID: "n", AvailableQty: 1, AsOf: propEpoch}),
		c.ApplyListingCreated(bg(), h.env.meta(), usecases.ListingCreated{ListingID: "l-x", CatalogItemID: bad, NodeID: "n"}),
		c.ApplyListingStateChanged(bg(), h.env.meta(), usecases.ListingStateChanged{ListingID: bad}),
		c.ApplyItemPriceWithdrawn(bg(), h.env.meta(), usecases.ItemPriceWithdrawn{CatalogItemID: bad, Version: 1}),
	}
	for i, err := range errs {
		if !errors.Is(err, shared.ErrInvalidFact) {
			t.Fatalf("poison fact %d with id %q: err = %v, want ErrInvalidFact", i, bad, err)
		}
	}
	if after := h.env.store.Counts(); after != before {
		t.Fatalf("poison facts left rows behind: %+v -> %+v", before, after)
	}
	h.cov.hit("refused:poison")
}

// check compares every read of the projection with the model.
func (h *propProjection) check(t *rapid.T) {
	h.checkProducts(t)
	h.checkCategories(t)
	h.checkSearch(t)
}

func (h *propProjection) treeNames(id string) []string {
	if h.treeVer == 0 {
		return nil
	}
	var names []string
	for cur := id; cur != ""; {
		i := slices.IndexFunc(propTree(h.treeVer), func(c categoryview.Category) bool { return c.ID == cur })
		if i < 0 {
			return nil
		}
		c := propTree(h.treeVer)[i]
		names, cur = append([]string{c.Name}, names...), c.ParentID
	}
	return names
}

func (h *propProjection) checkProducts(t *rapid.T) {
	for _, id := range propItems {
		m := h.items[id]
		p, err := h.env.queries.GetProduct(bg(), id)
		if !m.visible() {
			if !errors.Is(err, ports.ErrNotFound) {
				t.Fatalf("GetProduct(%s) = %v, want ErrNotFound for an item that was never announced", id, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("GetProduct(%s): %v", id, err)
		}
		if !propSameRow(p.View, m) {
			t.Fatalf("GetProduct(%s) = %+v\nmodel %+v", id, p.View, *m)
		}
		if !slices.Equal(p.CategoryPath, h.treeNames(m.category)) {
			t.Fatalf("GetProduct(%s) path %v, want %v", id, p.CategoryPath, h.treeNames(m.category))
		}
	}
}

// propSameRow compares what a reader sees of a row with the model.
func propSameRow(v productview.View, m *propItemM) bool {
	if v.Title != m.title || v.InStock() != m.inStock() || v.Purchasable() != m.purchasable() || (v.Item == productview.ItemDiscontinued) != m.discontinued {
		return false
	}
	if v.HasPrice() != (m.price == "ACTIVE") || (m.price == "ACTIVE" && v.EffectivePriceMinor != m.eff) {
		return false
	}
	return string(v.Content) == m.content && v.ContentRevision == m.rev && (m.content != "PUBLISHED" || v.Description == m.desc)
}

// subtree is the model of a category subtree under the current tree.
func (h *propProjection) subtree(root string) map[string]bool {
	in := map[string]bool{}
	if h.treeVer == 0 || !slices.ContainsFunc(propTree(h.treeVer), func(c categoryview.Category) bool { return c.ID == root }) {
		return in
	}
	in[root] = true
	for grew := true; grew; {
		grew = false
		for _, c := range propTree(h.treeVer) {
			if !in[c.ID] && in[c.ParentID] {
				in[c.ID], grew = true, true
			}
		}
	}
	return in
}

func (h *propProjection) checkCategories(t *rapid.T) {
	list, err := h.env.queries.ListCategories(bg())
	if err != nil {
		t.Fatalf("ListCategories: %v", err)
	}
	if list.Version != h.treeVer || (h.treeVer == 0) != (len(list.Categories) == 0) {
		t.Fatalf("tree version %d with %d categories, model %d", list.Version, len(list.Categories), h.treeVer)
	}
	for _, c := range list.Categories {
		want := 0
		for _, m := range h.items {
			if m.purchasable() && m.category != "" && h.subtree(c.ID)[m.category] {
				want++
			}
		}
		if c.PurchasableCount != want {
			t.Fatalf("category %s counts %d purchasable, model %d", c.ID, c.PurchasableCount, want)
		}
	}
}

// walk reads every page of a search with the given page size and returns the ids in order plus the first page's facets.
func (h *propProjection) walk(in search.Input, size int) ([]string, []search.Facet) {
	h.t.Helper()
	var ids []string
	var facets []search.Facet
	in.Limit = size
	for page := 0; page < len(propItems)+2; page++ {
		res, err := h.env.queries.SearchProducts(bg(), in)
		if err != nil {
			h.t.Fatalf("SearchProducts(%+v): %v", in, err)
		}
		if page == 0 {
			facets = res.Facets
		}
		for _, hit := range res.Hits {
			ids = append(ids, hit.CatalogItemID)
		}
		if res.Next == "" {
			return ids, facets
		}
		in.After = res.Next
	}
	h.t.Fatalf("search %+v never reached its last page", in)
	return nil, nil
}

func (h *propProjection) checkSearch(t *rapid.T) {
	size := rapid.IntRange(1, 3).Draw(t, "pageSize")
	var all, stocked, unstocked, priced, inRoot []string
	for _, id := range propItems {
		m := h.items[id]
		if !m.searchable() {
			continue
		}
		all = append(all, id)
		if m.inStock() {
			stocked = append(stocked, id)
		} else {
			unstocked = append(unstocked, id)
		}
		if m.price == "ACTIVE" {
			priced = append(priced, id)
		}
		if m.category != "" && h.subtree("k0")[m.category] {
			inRoot = append(inRoot, id)
		}
	}
	yes := true
	got, facets := h.walk(search.Input{}, size)
	h.expectIDs("browse", got, all)
	got, _ = h.walk(search.Input{InStock: &yes}, size)
	h.expectIDs("in-stock", got, stocked)
	no := false
	got, _ = h.walk(search.Input{InStock: &no}, size)
	h.expectIDs("out-of-stock", got, unstocked)
	got, _ = h.walk(search.Input{CategoryID: "k0"}, size)
	h.expectIDs("category k0", got, inRoot)
	slices.SortStableFunc(priced, func(a, b string) int { return int(h.items[a].eff - h.items[b].eff) })
	got, _ = h.walk(search.Input{Sort: "price-asc"}, size)
	h.expectIDs("price-asc", got, priced)
	if in, out := stockFacet(facets); in != len(stocked) || out != len(all)-len(stocked) {
		t.Fatalf("in-stock facet %d/%d, model %d/%d", in, out, len(stocked), len(all)-len(stocked))
	}
}

func stockFacet(fs []search.Facet) (in, out int) {
	for _, f := range fs {
		if f.Name != search.FacetInStock {
			continue
		}
		for _, v := range f.Values {
			if v.Value == "true" {
				in = v.Count
			} else {
				out = v.Count
			}
		}
	}
	return in, out
}

func (h *propProjection) expectIDs(what string, got, want []string) {
	h.t.Helper()
	if what != "price-asc" {
		slices.Sort(want) // relevance of a browse and the id tiebreak both order by id
	}
	if !slices.Equal(got, want) {
		h.t.Fatalf("%s listed %v, model %v", what, got, want)
	}
}

// TestProjectionFollowsItsModelProp runs random sequences of consumed facts (valid, stale, out of order, replayed under an
// event id already seen, and poison) through the real consumers over the in-memory store and compares every read (item
// page, category counts, browse, in-stock filter, category subtree filter and price order, each walked page by page
// with a random page size, plus the in-stock facet) with a model written from the per-source guard rules: strictly
// newer asOf / revision / price version / tree version win, a withdrawal or retire is recorded even over an older
// replay, a stub row stays invisible, and a refused fact stores nothing.
func TestProjectionFollowsItsModelProp(t *testing.T) {
	runProjectionModel(t, nil)
}

// states names the model states the coverage twin must see at least once.
func (h *propProjection) states() []string {
	var s []string
	if h.treeVer > 0 {
		s = append(s, "state:tree-published")
	}
	for _, m := range h.items {
		switch {
		case m.purchasable():
			s = append(s, "state:purchasable")
		case m.searchable():
			s = append(s, "state:searchable-unpurchasable")
		case m.discontinued && m.visible():
			s = append(s, "state:discontinued")
		case !m.visible():
			s = append(s, "state:stub")
		}
		s = append(s, h.sourceStates(m)...)
	}
	return s
}

func (h *propProjection) sourceStates(m *propItemM) []string {
	var s []string
	if m.price == "WITHDRAWN" {
		s = append(s, "state:price-withdrawn")
	}
	if m.content == "RETIRED" {
		s = append(s, "state:content-retired")
	}
	for _, l := range m.listings {
		if !l.live {
			s = append(s, "state:listing-suppressed")
		}
	}
	return s
}

// TestProjectionModelPropCoverage: at rapid's default depth every consumed fact is accepted and (where the contract
// has a refusal) refused, an event id is replayed, poison arrives, and the model reaches a purchasable item, a
// searchable but unpurchasable one, a discontinued one, a stub, a withdrawn price, retired content, a suppressed listing
// and a published tree. Three rapid.Check runs feed one counter (the deep states need several facts on one item).
func TestProjectionModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	for range 3 {
		runProjectionModel(t, cov)
	}
	tags := []string{"ok:replay", "refused:poison"}
	for _, f := range []string{"ItemCreated", "Availability", "ContentPublished", "PriceChanged", "PriceWithdrawn", "TreePublished"} {
		tags = append(tags, "ok:"+f, "refused:"+f)
	}
	tags = append(tags, "ok:ItemDiscontinued", "ok:ListingCreated", "ok:ListingState", "ok:ContentRetired",
		"state:tree-published", "state:purchasable", "state:searchable-unpurchasable", "state:discontinued", "state:stub",
		"state:price-withdrawn", "state:content-retired", "state:listing-suppressed")
	cov.require(t, tags...)
}

func runProjectionModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := newPropProjection(t, cov)
		cov.repeat(t, map[string]func(*rapid.T){
			"itemCreated":      h.itemCreated,
			"itemDiscontinued": h.itemDiscontinued,
			"listingCreated":   h.listingCreated,
			"availability":     h.availability,
			"listingState":     h.listingState,
			"contentPublished": h.contentPublished,
			"contentRetired":   h.contentRetired,
			"priceChanged":     h.priceChanged,
			"priceWithdrawn":   h.priceWithdrawn,
			"treePublished":    h.treePublished,
			"replay":           h.replay,
			"poison":           h.poison,
		}, h.check, h.states)
	})
}
