package search_test

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"unicode"

	"pgregory.net/rapid"

	"github.com/IQVO/product-discovery/internal/domain/search"
)

var (
	propSorts = []search.Sort{search.SortRelevance, search.SortPriceAsc, search.SortPriceDesc, search.SortTitle}
	propModes = []search.Mode{search.ModeBrowse, search.ModeFTS, search.ModeTrgm}
)

func propCursor() *rapid.Generator[search.Cursor] {
	return rapid.Custom(func(t *rapid.T) search.Cursor {
		return search.Cursor{
			Sort:  rapid.SampledFrom(propSorts).Draw(t, "sort"),
			Mode:  rapid.SampledFrom(propModes).Draw(t, "mode"),
			Rank:  rapid.Float64Range(-1e6, 1e6).Draw(t, "rank"),
			Price: rapid.Int64().Draw(t, "price"),
			Title: rapid.String().Draw(t, "title"),
			ID:    rapid.StringN(1, -1, -1).Draw(t, "id"),
		}
	})
}

// TestCursorRoundTripProp: Decode(Encode(c)) == c for every cursor with a non-empty id, a known mode and a finite rank.
func TestCursorRoundTripProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := propCursor().Draw(t, "cursor")
		got, err := search.DecodeCursor(c.Encode())
		if err != nil {
			t.Fatalf("DecodeCursor(Encode(%+v)): %v", c, err)
		}
		if got != c {
			t.Fatalf("round trip: got %+v, want %+v", got, c)
		}
	})
}

// TestDecodeCursorRefusesWhatWasNeverIssuedProp: a cursor without an id, or with a mode other than browse, fts or trgm,
// is ErrBadCursor even though it is well-formed base64 JSON.
func TestDecodeCursorRefusesWhatWasNeverIssuedProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := propCursor().Draw(t, "cursor")
		if rapid.Bool().Draw(t, "noID") {
			c.ID = ""
		} else {
			c.Mode = search.Mode(rapid.SampledFrom([]string{"", "FTS", "other", "browse "}).Draw(t, "mode"))
		}
		if _, err := search.DecodeCursor(c.Encode()); !errors.Is(err, search.ErrBadCursor) {
			t.Fatalf("DecodeCursor(%+v) err = %v, want ErrBadCursor", c, err)
		}
	})
}

// FuzzDecodeCursor: any string is either rejected with ErrBadCursor or decodes to a cursor with a non-empty id and a
// known mode that re-encodes to a cursor decoding to the same value.
func FuzzDecodeCursor(f *testing.F) {
	for _, s := range []string{"", "!!", "e30", "bnVsbA", search.Cursor{Sort: search.SortTitle, Mode: search.ModeFTS, ID: "i"}.Encode(),
		search.Cursor{Mode: "other", ID: "i"}.Encode(), "eyJpIjoiIiwibSI6ImZ0cyJ9"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, err := search.DecodeCursor(s)
		if err != nil {
			if !errors.Is(err, search.ErrBadCursor) {
				t.Fatalf("DecodeCursor(%q) = %v, want ErrBadCursor", s, err)
			}
			return
		}
		if c.ID == "" || !slices.Contains(propModes, c.Mode) {
			t.Fatalf("DecodeCursor(%q) accepted %+v", s, c)
		}
		again, err := search.DecodeCursor(c.Encode())
		if err != nil || again != c {
			t.Fatalf("re-encode of %+v: got %+v, %v", c, again, err)
		}
	})
}

// propExpectedField is the oracle of NewQuery: the first rule, in the documented order (text, sort, limit, prices,
// cursor), that the input breaks; "" when the input is valid. It is written from the contract, not from the code.
func propExpectedField(in search.Input, cur *search.Cursor) string {
	if f := propValueField(in); f != "" {
		return f
	}
	return propCursorField(in, cur)
}

func propValueField(in search.Input) string {
	switch {
	case len([]rune(strings.Join(strings.Fields(in.Text), " "))) > search.MaxTextLength:
		return "q"
	case in.Sort != "" && !slices.Contains(propSorts, search.Sort(in.Sort)):
		return "sort"
	case in.Limit < 0 || in.Limit > search.MaxLimit:
		return "limit"
	case in.PriceMin != nil && *in.PriceMin < 0:
		return "priceMin"
	case in.PriceMax != nil && *in.PriceMax < 0:
		return "priceMax"
	case in.PriceMin != nil && in.PriceMax != nil && *in.PriceMin > *in.PriceMax:
		return "priceMin"
	}
	return ""
}

// propCursorField: cur is what the cursor in.After decodes to (nil when it does not decode).
func propCursorField(in search.Input, cur *search.Cursor) string {
	if in.After == "" {
		return ""
	}
	if cur == nil {
		return "after"
	}
	sort := search.SortRelevance
	if in.Sort != "" {
		sort = search.Sort(in.Sort)
	}
	if cur.Sort != sort || (cur.Mode == search.ModeBrowse) != (strings.Join(strings.Fields(in.Text), " ") == "") {
		return "after"
	}
	return ""
}

func propOptInt(t *rapid.T, label string) *int64 {
	if rapid.Bool().Draw(t, label+"Set") {
		v := rapid.Int64Range(-5, 100).Draw(t, label)
		return &v
	}
	return nil
}

// TestNewQueryAcceptsExactlyTheDocumentedInputsProp: NewQuery rejects an input for exactly the first rule it breaks (a
// ValidationError naming that field; a bad cursor also matches ErrInvalidCursor) and otherwise returns the normalised
// query: collapsed text, default sort and limit, the cursor decoded.
func TestNewQueryAcceptsExactlyTheDocumentedInputsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in, cur := propDrawInput(t)
		want := propExpectedField(in, cur)
		q, err := search.NewQuery(in)
		if want != "" {
			var ve *search.ValidationError
			if !errors.As(err, &ve) || ve.Field != want || !errors.Is(err, search.ErrValidation) ||
				errors.Is(err, search.ErrInvalidCursor) != (want == "after") {
				t.Fatalf("NewQuery(%+v) err = %v, want a validation error on %q", in, err, want)
			}
			return
		}
		if err != nil {
			t.Fatalf("NewQuery(%+v): unexpected %v", in, err)
		}
		propCheckNormalised(t, in, q, cur)
	})
}

// propDrawInput draws an input around every rule's boundary, with no cursor, a cursor NewQuery issued (maybe of another
// sort) or garbage; cur is what in.After decodes to.
func propDrawInput(t *rapid.T) (in search.Input, cur *search.Cursor) {
	in = search.Input{
		Text:       rapid.OneOf(rapid.String(), rapid.StringMatching(`[ a-z\t]{0,40}`), rapid.StringMatching(`[a-z ]{190,215}`)).Draw(t, "text"),
		CategoryID: rapid.StringMatching(`[ a-z]{0,6}`).Draw(t, "category"),
		Sort:       rapid.SampledFrom([]string{"", "relevance", "price-asc", "price-desc", "title", "Title", "cheapest"}).Draw(t, "sort"),
		Limit:      rapid.OneOf(rapid.IntRange(-2, 3), rapid.IntRange(498, 503)).Draw(t, "limit"),
		PriceMin:   propOptInt(t, "min"),
		PriceMax:   propOptInt(t, "max"),
	}
	switch rapid.IntRange(0, 2).Draw(t, "after") {
	case 1:
		c := propCursor().Draw(t, "cursor")
		if rapid.Bool().Draw(t, "sameSort") && slices.Contains(propSorts, search.Sort(in.Sort)) {
			c.Sort = search.Sort(in.Sort)
		}
		in.After, cur = c.Encode(), &c
	case 2:
		in.After = rapid.StringN(1, 12, -1).Draw(t, "garbage")
		if c, err := search.DecodeCursor(in.After); err == nil {
			cur = &c
		}
	}
	return in, cur
}

func propCheckNormalised(t *rapid.T, in search.Input, q search.Query, cur *search.Cursor) {
	t.Helper()
	if q.Text != strings.Join(strings.Fields(in.Text), " ") || q.CategoryID != strings.TrimSpace(in.CategoryID) {
		t.Fatalf("not normalised: %+v from %+v", q, in)
	}
	if q.Sort == "" || (in.Sort == "" && q.Sort != search.SortRelevance) || (in.Sort != "" && string(q.Sort) != in.Sort) {
		t.Fatalf("sort wrong: %+v from %+v", q, in)
	}
	if (in.Limit == 0 && q.Limit != search.DefaultLimit) || (in.Limit != 0 && q.Limit != in.Limit) {
		t.Fatalf("limit wrong: %+v from %+v", q, in)
	}
	if (in.After == "") != (q.After == nil) || (q.After != nil && *q.After != *cur) {
		t.Fatalf("cursor wrong: %+v from %+v (decoded %v)", q, in, cur)
	}
}

// FuzzNewQuery: NewQuery never panics, and an accepted query holds every invariant of the contract (bounded text and
// limit, known sort, non-negative ordered price range, cursor of this very search).
func FuzzNewQuery(f *testing.F) {
	f.Add("kettle  steel", "cat", "price-asc", "", 10, int64(1), int64(5), true, true)
	f.Add("", "", "", "e30", 0, int64(-1), int64(0), true, false)
	f.Add(strings.Repeat("x ", 150), "", "title", "", 501, int64(9), int64(3), false, true)
	f.Fuzz(fuzzNewQuery)
}

func fuzzNewQuery(t *testing.T, text, cat, sort, after string, limit int, lo, hi int64, hasLo, hasHi bool) {
	in := search.Input{Text: text, CategoryID: cat, Sort: sort, After: after, Limit: limit}
	if hasLo {
		in.PriceMin = &lo
	}
	if hasHi {
		in.PriceMax = &hi
	}
	q, err := search.NewQuery(in)
	if err != nil {
		if !errors.Is(err, search.ErrValidation) {
			t.Fatalf("NewQuery error %v is not a validation error", err)
		}
		return
	}
	propCheckAccepted(t, q)
}

func propCheckAccepted(t *testing.T, q search.Query) {
	t.Helper()
	if len([]rune(q.Text)) > search.MaxTextLength || q.Text != strings.Join(strings.Fields(q.Text), " ") {
		t.Fatalf("text %q not normalised or too long", q.Text)
	}
	if q.Limit < 1 || q.Limit > search.MaxLimit || !slices.Contains(propSorts, q.Sort) {
		t.Fatalf("limit %d / sort %q out of contract", q.Limit, q.Sort)
	}
	propCheckRange(t, q.PriceMin, q.PriceMax)
	if q.After != nil && (q.After.Sort != q.Sort || (q.After.Mode == search.ModeBrowse) != q.Browse()) {
		t.Fatalf("cursor %+v accepted for a %s query %q", *q.After, q.Sort, q.Text)
	}
}

// TestBandsPartitionTheNonNegativePricesProp: Bands keeps the strictly ascending positive prefix of the edges and
// covers [0, inf) with contiguous half-open bands; BandOf puts every price in the band that contains it (a negative
// price in the first band) and the labels of the bands are distinct.
func TestBandsPartitionTheNonNegativePricesProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		edges := rapid.OneOf(
			rapid.SliceOfN(rapid.Int64Range(-3, 50), 0, 8),
			rapid.Map(rapid.SliceOfN(rapid.Int64Range(1, 1000), 0, 8), func(s []int64) []int64 { slices.Sort(s); return s }),
		).Draw(t, "edges")
		bands := search.Bands(edges)
		propCheckBands(t, edges, bands)

		price := rapid.OneOf(rapid.Int64Range(-5, 1200), rapid.Int64()).Draw(t, "price")
		b := search.BandOf(bands, price)
		inside := price >= b.Lower && (b.Upper == 0 || price < b.Upper)
		if !inside && (price >= 0 || b != bands[0]) {
			t.Fatalf("BandOf(%d) = %+v, which does not contain it", price, b)
		}
	})
}

func propCheckBands(t *rapid.T, edges []int64, bands []search.Band) {
	t.Helper()
	var prefix []int64
	for _, e := range edges {
		if e <= 0 || (len(prefix) > 0 && e <= prefix[len(prefix)-1]) {
			break
		}
		prefix = append(prefix, e)
	}
	if len(bands) != len(prefix)+1 || bands[0].Lower != 0 || bands[len(bands)-1].Upper != 0 {
		t.Fatalf("Bands(%v) = %+v, want %d bands from 0 to open", edges, bands, len(prefix)+1)
	}
	labels := map[string]bool{}
	for i, b := range bands {
		if (i > 0 && b.Lower != bands[i-1].Upper) || (i < len(prefix) && b.Upper != prefix[i]) {
			t.Fatalf("band %d %+v does not follow the edges %v", i, b, prefix)
		}
		if labels[b.Label()] {
			t.Fatalf("duplicate label %q in %+v", b.Label(), bands)
		}
		labels[b.Label()] = true
	}
}

// TestSimilarityProp: the trigram similarity is symmetric, within [0,1], 1 for a text with itself (when it has a
// word), 0 when either side has no word; BestSimilarity never falls below the whole-title similarity and a title is
// Similar to itself.
func TestSimilarityProp(t *testing.T) {
	text := rapid.OneOf(rapid.String(), rapid.StringMatching(`[a-c ]{0,12}`))
	rapid.Check(t, func(t *rapid.T) {
		a, b := text.Draw(t, "a"), text.Draw(t, "b")
		s := search.Similarity(a, b)
		if s != search.Similarity(b, a) || s < 0 || s > 1 || math.IsNaN(s) {
			t.Fatalf("Similarity(%q,%q) = %v (reverse %v)", a, b, s, search.Similarity(b, a))
		}
		hasWord := len(search.Tokens(a)) > 0
		if self := search.Similarity(a, a); (hasWord && self != 1) || (!hasWord && self != 0) {
			t.Fatalf("Similarity(%q,%q) = %v", a, a, self)
		}
		if len(search.Tokens(b)) == 0 && s != 0 {
			t.Fatalf("Similarity(%q,%q) = %v with a word-less side", a, b, s)
		}
		if best := search.BestSimilarity(a, b); best < s || best > 1 {
			t.Fatalf("BestSimilarity(%q,%q) = %v below Similarity %v", a, b, best, s)
		}
		if hasWord && !search.Similar(a, a) {
			t.Fatalf("%q is not Similar to itself", a)
		}
	})
}

// TestTokensAreLowerCaseWordsOfLettersAndDigitsProp: every token is non-empty and holds only letters and digits.
func TestTokensAreLowerCaseWordsOfLettersAndDigitsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		for _, tok := range search.Tokens(s) {
			if tok == "" {
				t.Fatalf("empty token in %q", s)
			}
			for _, r := range tok {
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
					t.Fatalf("token %q of %q holds %q", tok, s, r)
				}
			}
		}
	})
}

// TestCoversAllProp: a query is covered by the name it equals (when it has a word), an empty or word-less query is
// covered by nothing, and covering survives adding more words to the name.
func TestCoversAllProp(t *testing.T) {
	word := rapid.StringMatching(`[a-z]{1,8}`)
	rapid.Check(t, func(t *rapid.T) {
		words := rapid.SliceOfN(word, 1, 4).Draw(t, "words")
		extra := rapid.SliceOfN(word, 0, 3).Draw(t, "extra")
		name := strings.Join(words, " ")
		if !search.CoversAll(name, name) {
			t.Fatalf("%q does not cover itself", name)
		}
		if search.CoversAll(name, "") || search.CoversAll(name, " -- ") {
			t.Fatalf("%q covers a word-less query", name)
		}
		if bigger := name + " " + strings.Join(extra, " "); !search.CoversAll(bigger, name) {
			t.Fatalf("%q lost the coverage of %q", bigger, name)
		}
	})
}

// TestNewFacetsProp: the three facets come out in the documented order; categories are sorted by count descending then
// id; no bucket is empty; every count appears under its bucket; bands follow the band order; stock is true then false.
func TestNewFacetsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		bands := search.Bands(search.DefaultBandEdges)
		c := search.Counts{
			Category: rapid.MapOf(rapid.StringMatching(`[a-d]{1,2}`), rapid.IntRange(0, 5)).Draw(t, "cat"),
			Band:     map[string]int{},
			InStock:  rapid.IntRange(0, 4).Draw(t, "in"), OutStock: rapid.IntRange(0, 4).Draw(t, "out"),
		}
		for _, b := range bands {
			c.Band[b.Label()] = rapid.IntRange(0, 3).Draw(t, "band")
		}
		fs := search.NewFacets(c, bands)
		if len(fs) != 3 || fs[0].Name != search.FacetCategory || fs[1].Name != search.FacetPriceBand || fs[2].Name != search.FacetInStock {
			t.Fatalf("facets %+v", fs)
		}
		propCheckCategoryFacet(t, c, fs[0])
		propCheckBandFacet(t, c, bands, fs[1])
		var stock []search.FacetValue
		if c.InStock > 0 {
			stock = append(stock, search.FacetValue{Value: "true", Count: c.InStock})
		}
		if c.OutStock > 0 {
			stock = append(stock, search.FacetValue{Value: "false", Count: c.OutStock})
		}
		if !slices.Equal(fs[2].Values, stock) {
			t.Fatalf("stock facet %+v, want %+v", fs[2].Values, stock)
		}
	})
}

func propCheckCategoryFacet(t *rapid.T, c search.Counts, f search.Facet) {
	t.Helper()
	total, want := 0, 0
	for i, v := range f.Values {
		if v.Count < 1 || v.Count != c.Category[v.Value] {
			t.Fatalf("category bucket %+v vs %v", v, c.Category)
		}
		if i > 0 && (f.Values[i-1].Count < v.Count || (f.Values[i-1].Count == v.Count && f.Values[i-1].Value >= v.Value)) {
			t.Fatalf("categories out of order: %+v", f.Values)
		}
		total += v.Count
	}
	for _, n := range c.Category {
		want += n
	}
	if total != want {
		t.Fatalf("category facet counts %d items, tallies hold %d", total, want)
	}
}

func propCheckBandFacet(t *rapid.T, c search.Counts, bands []search.Band, f search.Facet) {
	t.Helper()
	last, nonEmpty := -1, 0
	for _, n := range c.Band {
		if n > 0 {
			nonEmpty++
		}
	}
	for _, v := range f.Values {
		idx := slices.IndexFunc(bands, func(b search.Band) bool { return b.Label() == v.Value })
		if idx <= last || v.Count != c.Band[v.Value] || v.Count < 1 {
			t.Fatalf("band bucket %+v out of order or wrong in %+v", v, f.Values)
		}
		last = idx
	}
	if len(f.Values) != nonEmpty {
		t.Fatalf("band facet has %d buckets, tallies have %d non-empty", len(f.Values), nonEmpty)
	}
}

func propCheckRange(t *testing.T, lo, hi *int64) {
	t.Helper()
	if (lo != nil && *lo < 0) || (hi != nil && *hi < 0) || (lo != nil && hi != nil && *lo > *hi) {
		t.Fatalf("price range %v..%v accepted", lo, hi)
	}
}
