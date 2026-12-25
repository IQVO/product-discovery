package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// Every upstream read is a client span and carries the W3C context, with and
// without an injected client.
func TestClient_TracesUpstreamReads(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previousTP, previousProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTracerProvider(previousTP); otel.SetTextMapPropagator(previousProp) })

	var traceparent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceparent = r.Header.Get("Traceparent")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	for name, injected := range map[string]*http.Client{"default": nil, "injected": {}} {
		before := len(recorder.Ended())
		traceparent = ""
		var out struct{}
		if err := (Client{BaseURL: srv.URL, HTTP: injected}).get(context.Background(), "/x", nil, &out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(recorder.Ended()) != before+1 || traceparent == "" {
			t.Errorf("%s: spans = %d, traceparent = %q", name, len(recorder.Ended())-before, traceparent)
		}
		if injected != nil && injected.Transport != nil {
			t.Error("the injected client was mutated")
		}
	}
}
