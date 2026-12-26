package sources

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/IQVO/product-discovery/internal/application/errdesc"
)

// The rebuild job logs this error, so it must not carry the query string.
func TestRedaction_SourceErrorHasNoQuery(t *testing.T) {
	err := Client{BaseURL: "http://127.0.0.1:1"}.get(context.Background(), "/x", url.Values{"cursor": {"secret-value"}}, &struct{}{})
	if err == nil {
		t.Fatal("want a transport error")
	}
	if got := errdesc.Safe(err); strings.Contains(got, "secret-value") {
		t.Fatalf("query string leaked: %q", got)
	}
}
