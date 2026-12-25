package mcp_test

import (
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestToolCalls_OneSpanEachWithErrorsRecorded(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	h := newHarness(t)
	h.call("search_products", map[string]any{})
	h.call("get_product", map[string]any{"catalogItemId": "client-chosen-text"})

	spans := recorder.Ended()
	if len(spans) != 2 || spans[0].Name() != "mcp.tool search_products" || spans[1].Name() != "mcp.tool get_product" {
		t.Fatalf("spans = %v", spans)
	}
	if spans[0].Status().Code == codes.Error {
		t.Errorf("success marked as error: %v", spans[0].Status())
	}
	// The slug only: the detail echoes the client's identifier.
	status := spans[1].Status()
	if status.Code != codes.Error || status.Description != "not-found" || len(spans[1].Events()) != 1 {
		t.Errorf("status = %v, events = %v", status, spans[1].Events())
	}
}
