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
)

type propSeed struct {
	id, title string
	price     int64
	qty       int64
	priced    bool
}

// propSeedCatalogue publishes up to 14 purchasable-or-not items with few distinct titles and prices, so ties on every
// sort key are common and the id tiebreak of the keyset is exercised.
func propSeedCatalogue(t *rapid.T, e *env) []propSeed {
	must := func(err error) {
		if err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	must(e.consumer.ApplyCategoryTreePublished(bg(), e.meta(), usecases.CategoryTreePublished{Version: 1, Categories: []categoryview.Category{
		{ID: "home", Name: "Home", Path: "Home"}, {ID: "kettles", ParentID: "home", Name: "Kettles", Path: "Home/Kettles"},
	}}))
	n := rapid.IntRange(0, 14).Draw(t, "items")
	seeds := make([]propSeed, n)
	for i := range seeds {
		s := propSeed{
			id:     fmt.Sprintf("it-%02d", i),
			title:  rapid.SampledFrom([]string{"Steel Kettle", "Glass Kettle", "Red Mug", "kettle", "Teapot"}).Draw(t, "title"),
			price:  int64(rapid.SampledFrom([]int{100, 2500, 2500, 7000}).Draw(t, "price")),
			qty:    int64(rapid.IntRange(0, 2).Draw(t, "qty")),
			priced: rapid.IntRange(0, 4).Draw(t, "priced") > 0,
		}
		seeds[i] = s
		must(e.consumer.ApplyCatalogItemCreated(bg(), e.meta(), usecases.CatalogItemCreated{CatalogItemID: s.id, Title: s.title}))
		must(e.consumer.ApplyListingAvailabilityChanged(bg(), e.meta(), usecases.ListingAvailabilityChanged{
			ListingID: "l-" + s.id, CatalogItemID: s.id, NodeID: "n", AvailableQty: s.qty, AsOf: t0,
		}))
		must(e.consumer.ApplyProductContentPublished(bg(), e.meta(), usecases.ProductContentPublished{CatalogItemID: s.id, Content: productview.PublishedContent{
			Revision: 1, Description: "d", CategoryID: "kettles",
		}}))
		if s.priced {
			must(e.consumer.ApplyItemPriceChanged(bg(), e.meta(), usecases.ItemPriceChanged{CatalogItemID: s.id, Price: productview.PriceChanged{
				Currency: "USD", ListPriceMinor: s.price, EffectivePriceMinor: s.price, Version: 1,
			}}))
		}
	}
	return seeds
}

func propPriceOf(seeds []propSeed, id string) int64 {
	return seeds[slices.IndexFunc(seeds, func(s propSeed) bool { return s.id == id })].price
}

func propTitleOf(seeds []propSeed, id string) string {
	return strings.ToLower(seeds[slices.IndexFunc(seeds, func(s propSeed) bool { return s.id == id })].title)
}

// propOrdered reports whether ids follow the sort order of the contract: by the sort key, ties by id ascending.
func propOrdered(seeds []propSeed, sort search.Sort, ids []string) bool {
	for i := 1; i < len(ids); i++ {
		a, b := ids[i-1], ids[i]
		var cmp int
		switch sort {
		case search.SortPriceAsc:
			cmp = int(propPriceOf(seeds, a) - propPriceOf(seeds, b))
		case search.SortPriceDesc:
			cmp = int(propPriceOf(seeds, b) - propPriceOf(seeds, a))
		case search.SortTitle:
			cmp = strings.Compare(propTitleOf(seeds, a), propTitleOf(seeds, b))
		}
		if cmp > 0 || (cmp == 0 && a >= b) {
			return false
		}
	}
	return true
}

// TestSearchPagesWalkTheWholeResultProp: for any catalogue, text, filter, sort and page size, following the cursors yields
// exactly the rows of the unpaged answer, in the same order, each once, never more than the page size per page, ending on
// a page without a cursor, with the same facets on every page; and the order obeys the sort key with the id tiebreak.
func TestSearchPagesWalkTheWholeResultProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		e := newEnv()
		seeds := propSeedCatalogue(t, e)
		in := search.Input{
			Text: rapid.SampledFrom([]string{"", "", "kettle", "kettles", "ketle", "mug", "zzz"}).Draw(t, "text"),
			Sort: rapid.SampledFrom([]string{"", "price-asc", "price-desc", "title"}).Draw(t, "sort"),
		}
		if rapid.Bool().Draw(t, "stockFilter") {
			v := rapid.Bool().Draw(t, "inStock")
			in.InStock = &v
		}
		whole, err := e.queries.SearchProducts(bg(), withLimit(in, search.MaxLimit))
		if err != nil || whole.Next != "" {
			t.Fatalf("unpaged search: %v, next %q", err, whole.Next)
		}
		size := rapid.IntRange(1, 5).Draw(t, "pageSize")
		got := propWalkPages(t, e, in, size, len(seeds), whole.Facets)
		if want := hitIDs(whole); !slices.Equal(got, want) {
			t.Fatalf("paged %v, unpaged %v (%+v, size %d)", got, want, in, size)
		}
		if in.Text == "" && !propOrdered(seeds, search.Sort(in.Sort), got) {
			t.Fatalf("%v is not in %q order", got, in.Sort)
		}
	})
}

// propWalkPages follows the cursors of a search and returns every id in page order, checking each page on the way.
func propWalkPages(t *rapid.T, e *env, in search.Input, size, items int, facets []search.Facet) []string {
	t.Helper()
	var got []string
	page := withLimit(in, size)
	for pages := 0; ; pages++ {
		res, err := e.queries.SearchProducts(bg(), page)
		if err != nil {
			t.Fatalf("page %d of %+v: %v", pages, page, err)
		}
		if len(res.Hits) > size || (res.Next != "" && len(res.Hits) != size) || !slices.EqualFunc(res.Facets, facets, facetEqual) {
			t.Fatalf("page %d: %d hits for size %d (next %q), facets %+v vs %+v", pages, len(res.Hits), size, res.Next, res.Facets, facets)
		}
		got = append(got, hitIDs(res)...)
		if res.Next == "" {
			return got
		}
		if pages > items {
			t.Fatalf("%d pages for %d items: the cursor never ends", pages, items)
		}
		page.After = res.Next
	}
}

func withLimit(in search.Input, n int) search.Input {
	in.Limit = n
	return in
}

func facetEqual(a, b search.Facet) bool { return a.Name == b.Name && slices.Equal(a.Values, b.Values) }

// TestAStubRowIsInvisibleToEveryReadProp: whatever facts arrived for an item before CatalogItemCreated (any order), no read
// shows it; once the item master announces it, it is visible.
func TestAStubRowIsInvisibleToEveryReadProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		e := newEnv()
		for n, step := range rapid.SliceOfN(rapid.IntRange(0, 4), 0, 8).Draw(t, "facts") {
			if err := propStubFact(e, step, int64(n+1)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.queries.GetProduct(bg(), "i1"); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("GetProduct of a stub = %v, want ErrNotFound", err)
		}
		for _, in := range []search.Input{{}, {Text: "anything"}, {Sort: "price-asc"}, {InStock: new(bool)}} {
			if res, err := e.queries.SearchProducts(bg(), in); err != nil || len(res.Hits) != 0 {
				t.Fatalf("search %+v listed a stub: %v %v", in, res.Hits, err)
			}
		}
		if err := e.consumer.ApplyCatalogItemCreated(bg(), e.meta(), usecases.CatalogItemCreated{CatalogItemID: "i1", Title: "Kettle"}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.queries.GetProduct(bg(), "i1"); err != nil {
			t.Fatalf("GetProduct after CatalogItemCreated: %v", err)
		}
	})
}

// propStubFact applies one fact that is not CatalogItemCreated to item i1; n grows with every call so versions, revisions
// and asOf instants are strictly newer.
func propStubFact(e *env, kind int, n int64) error {
	c := e.consumer
	switch kind {
	case 0:
		return c.ApplyItemPriceChanged(bg(), e.meta(), usecases.ItemPriceChanged{CatalogItemID: "i1", Price: productview.PriceChanged{Currency: "USD", EffectivePriceMinor: 5, Version: n}})
	case 1:
		return c.ApplyProductContentPublished(bg(), e.meta(), usecases.ProductContentPublished{CatalogItemID: "i1", Content: productview.PublishedContent{Revision: n}})
	case 2:
		return c.ApplyListingAvailabilityChanged(bg(), e.meta(), usecases.ListingAvailabilityChanged{ListingID: "l1", CatalogItemID: "i1", NodeID: "n", AvailableQty: 3, AsOf: propEpoch.Add(time.Duration(n) * time.Second)})
	case 3:
		return c.ApplyCatalogItemDiscontinued(bg(), e.meta(), usecases.CatalogItemDiscontinued{CatalogItemID: "i1"})
	}
	return c.ApplyListingCreated(bg(), e.meta(), usecases.ListingCreated{ListingID: "l1", CatalogItemID: "i1", NodeID: "n"})
}
