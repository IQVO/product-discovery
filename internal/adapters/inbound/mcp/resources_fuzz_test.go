package mcp

import (
	"net/url"
	"strings"
	"testing"
)

// FuzzParseProductURI: ANY resource URI never panics the parser; an accepted one carries the prefix and exactly one
// non-empty path segment, and its id re-escapes to a URI that parses back to the same id (Parse(String(x)) == x).
func FuzzParseProductURI(f *testing.F) {
	for _, s := range []string{productURIPrefix + "I-1", productURIPrefix, productURIPrefix + "a/b", productURIPrefix + "%zz", productURIPrefix + "a%2Fb",
		productURIPrefix + "%00", "warehouse://other/products/I-1", "", productURIPrefix + "é"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, uri string) {
		id, err := parseProductURI(uri)
		if err != nil {
			return
		}
		rest, ok := strings.CutPrefix(uri, productURIPrefix)
		if !ok || rest == "" || strings.Contains(rest, "/") {
			t.Fatalf("parseProductURI(%q) accepted a URI outside the product shape", uri)
		}
		if back, err := parseProductURI(productURIPrefix + url.PathEscape(id)); err != nil || back != id {
			t.Fatalf("round trip of id %q: got %q, %v", id, back, err)
		}
	})
}
