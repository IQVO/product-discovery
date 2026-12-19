package http_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	httpadapter "github.com/IQVO/product-discovery/internal/adapters/inbound/http"
	"github.com/IQVO/product-discovery/internal/adapters/outbound/memory"
	"github.com/IQVO/product-discovery/internal/application/usecases"
	"github.com/IQVO/product-discovery/internal/domain/categoryview"
	"github.com/IQVO/product-discovery/internal/domain/productview"
)

var (
	fzOnce   sync.Once
	fzRouter http.Handler
)

// fzHandler is the real router over a seeded in-memory read model (two purchasable kettles I-1 and I-2, a stub S-1 that
// must stay invisible). It is read only, so the fuzz workers share it; the requests go straight to the handler through
// httptest.NewRecorder (no listener, so no ephemeral ports are used up).
func fzHandler(tb testing.TB) http.Handler {
	tb.Helper()
	fzOnce.Do(func() {
		s := memory.NewStore()
		deps := usecases.Deps{
			Products: s.Products(), Categories: s.Categories(), Listings: s.Listings(), Inbox: s.Inbox(),
			UoW: s.UnitOfWork(), Search: s.Search(),
		}
		c, n, bg := usecases.Consumer{Deps: deps}, 0, context.Background()
		meta := func() usecases.Meta { n++; return usecases.Meta{EventID: "fz-" + string(rune('A'+n)), Type: "test"} }
		must := func(err error) {
			if err != nil {
				tb.Fatal(err)
			}
		}
		must(c.ApplyCategoryTreePublished(bg, meta(), usecases.CategoryTreePublished{Version: 2, Categories: []categoryview.Category{
			{ID: "home", Name: "Home", Path: "Home"}, {ID: "kettles", ParentID: "home", Name: "Kettles", Path: "Home/Kettles"},
		}}))
		for i, id := range []string{"I-1", "I-2"} {
			must(c.ApplyCatalogItemCreated(bg, meta(), usecases.CatalogItemCreated{CatalogItemID: id, Title: "Steel Kettle"}))
			must(c.ApplyListingAvailabilityChanged(bg, meta(), usecases.ListingAvailabilityChanged{
				ListingID: "L-" + id, CatalogItemID: id, NodeID: "N", AvailableQty: 2, AsOf: t0,
			}))
			must(c.ApplyProductContentPublished(bg, meta(), usecases.ProductContentPublished{CatalogItemID: id, Content: productview.PublishedContent{
				Revision: 1, Description: "Boils water", CategoryID: "kettles",
			}}))
			must(c.ApplyItemPriceChanged(bg, meta(), usecases.ItemPriceChanged{CatalogItemID: id, Price: productview.PriceChanged{
				Currency: "USD", ListPriceMinor: 4000, EffectivePriceMinor: int64(3000 + 1000*i), Version: 1,
			}}))
		}
		must(c.ApplyItemPriceChanged(bg, meta(), usecases.ItemPriceChanged{CatalogItemID: "S-1", Price: productview.PriceChanged{
			Currency: "USD", ListPriceMinor: 900, EffectivePriceMinor: 900, Version: 1,
		}}))
		fzRouter = httpadapter.NewRouter(&httpadapter.Server{Queries: usecases.Queries{Deps: deps}}, slog.New(slog.DiscardHandler), "")
	})
	return fzRouter
}

// fzServe sends one GET to the router; ok is false when the target is not a URL net/http can send at all.
func fzServe(tb testing.TB, target string) (rec *httptest.ResponseRecorder, ok bool) {
	tb.Helper()
	u, err := url.ParseRequestURI(target)
	if err != nil {
		return nil, false
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, false
	}
	rec = httptest.NewRecorder()
	fzHandler(tb).ServeHTTP(rec, req)
	return rec, true
}

// fzCheckAnswer is the contract of every answer of the read routes: a 200 with a JSON body whose items (when it is a
// search) are only the two visible kettles, or a 4xx RFC 9457 problem. The in-memory store never fails, so a 5xx would
// mean a client value broke a dependency.
func fzCheckAnswer(t *testing.T, target string, rec *httptest.ResponseRecorder) {
	t.Helper()
	switch rec.Code {
	case http.StatusOK:
		var body struct {
			Items []struct {
				CatalogItemID string `json:"catalogItemId"`
			} `json:"items"`
			CatalogItemID string `json:"catalogItemId"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("GET %q: 200 with a body that is not JSON: %v", target, err)
		}
		for _, id := range append([]string{body.CatalogItemID}, fzIDs(body.Items)...) {
			if id != "" && id != "I-1" && id != "I-2" {
				t.Fatalf("GET %q: answered the invisible or unknown item %q", target, id)
			}
		}
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
			t.Fatalf("GET %q: %d with content type %q, want application/problem+json", target, rec.Code, ct)
		}
	default:
		t.Fatalf("GET %q: status %d, want 200, 400, 404 or 422", target, rec.Code)
	}
}

func fzIDs(items []struct {
	CatalogItemID string `json:"catalogItemId"`
}) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.CatalogItemID
	}
	return out
}

// FuzzSearchProductsQuery: ANY raw query string on GET /products gets an answer from the contract (200, or a 400/404/422
// problem) and never lists a stub.
func FuzzSearchProductsQuery(f *testing.F) {
	for _, q := range []string{"", "q=kettle", "q=ketle&sort=price-asc", "limit=0", "limit=501", "limit=1&limit=2", "cursor=%00", "cursor=e30",
		"inStock=maybe", "priceMin=abc", "priceMax=1.5", "priceMin=5&priceMax=1", "priceMin=-1", "sort=cheapest", "bogus=1", "categoryId=home&limit=1", "q=%FF%FE", "q=" + strings.Repeat("x", 201)} {
		f.Add(q)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		target := "/products?" + raw
		rec, ok := fzServe(t, target)
		if !ok {
			t.Skip()
		}
		fzCheckAnswer(t, target, rec)
	})
}

// FuzzGetProductPath: ANY path segment after /products/ gets an answer from the contract; the seeded item answers only
// to its exact id and the stub never does.
func FuzzGetProductPath(f *testing.F) {
	for _, id := range []string{"I-1", "I-2", "S-1", "i-1", "%00", "a%2Fb", strings.Repeat("x", 129), "%FF", "../categories", "I-1%20"} {
		f.Add(id)
	}
	f.Fuzz(func(t *testing.T, id string) {
		if id == "" {
			t.Skip() // "/products/" matches no route: chi's own text/plain 404 (PBT.md Observation O2)
		}
		target := "/products/" + url.PathEscape(id)
		rec, ok := fzServe(t, target)
		if !ok {
			t.Skip()
		}
		fzCheckAnswer(t, target, rec)
		if rec.Code == http.StatusOK && id != "I-1" && id != "I-2" {
			t.Fatalf("GET %q: answered 200 for the id %q", target, id)
		}
	})
}
