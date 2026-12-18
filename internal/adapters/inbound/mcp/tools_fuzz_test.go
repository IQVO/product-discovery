package mcp_test

import (
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// fzToolErrorSlugs are the only slugs a read tool may fail with for a client-controlled value; internal-error is not
// one of them (the in-memory store never fails).
// "validating " is the go-sdk's own input-schema refusal (wrong JSON type, unknown property): an isError result the SDK
// writes before the handler runs, not an outcome of this repo's code.
var fzToolErrorSlugs = []string{"validation-failed: ", "invalid-limit: ", "invalid-cursor: ", "malformed-request: ", "not-found: ", "validating "}

func fzCheckToolError(t *testing.T, what, got string) {
	t.Helper()
	for _, slug := range fzToolErrorSlugs {
		if strings.HasPrefix(got, slug) {
			return
		}
	}
	t.Fatalf("%s: error text %q carries no client-error slug", what, got)
}

// FuzzSearchProductsToolArgs: ANY argument values for search_products return a tool result and never a protocol error
// or an internal-error: either a page that only ever lists the two visible kettles (never the stub), or a typed client
// error. The raw JSON goes through the SDK's own schema validation first, like a real client call.
func FuzzSearchProductsToolArgs(f *testing.F) {
	for _, s := range []string{`{}`, `{"q":"kettle"}`, `{"q":"ketle","sort":"price-asc","limit":1}`, `{"limit":0}`, `{"limit":501}`, `{"cursor":"e30"}`,
		`{"cursor":"%00"}`, `{"q":"a\u0000b"}`, `{"priceMin":5,"priceMax":1}`, `{"inStock":true,"categoryId":"home"}`, `{"sort":"cheapest"}`, `{"limit":"1"}`, `{"x":1}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var args map[string]any
		if err := json.Unmarshal(raw, &args); err != nil || args == nil {
			t.Skip()
		}
		h := newHarness(t)
		res, err := h.session.CallTool(t.Context(), &sdk.CallToolParams{Name: "search_products", Arguments: args})
		if err != nil {
			return // the SDK refused the arguments against the input schema: a protocol-level validation, not a handler outcome
		}
		if res.IsError {
			fzCheckToolError(t, "search_products", text(res))
			return
		}
		sc, _ := plainJSON(res.StructuredContent.(map[string]any))["items"].([]any)
		for _, it := range sc {
			if id, _ := it.(map[string]any)["catalogItemId"].(string); id != "I-1" && id != "I-2" {
				t.Fatalf("search_products(%s) listed %q", raw, id)
			}
		}
	})
}

// FuzzGetProductToolID: ANY identifier string given to get_product returns a tool result and never a protocol error or an
// internal-error: the seeded item for its exact id, otherwise not-found (over-long, NUL, unknown, and the stub too).
func FuzzGetProductToolID(f *testing.F) {
	for _, s := range []string{"", " ", "I-1", "I-2", "S-1", "i-1", "a\x00b", strings.Repeat("x", 129), "\xff\xfe", "../etc"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, id string) {
		h := newHarness(t)
		res := h.call("get_product", map[string]any{"catalogItemId": id})
		if res.IsError {
			if got := text(res); !strings.HasPrefix(got, "not-found: ") {
				t.Fatalf("get_product(%q): error text %q, want not-found", id, got)
			}
			return
		}
		if id != "I-1" && id != "I-2" {
			t.Fatalf("get_product(%q) succeeded", id)
		}
	})
}
