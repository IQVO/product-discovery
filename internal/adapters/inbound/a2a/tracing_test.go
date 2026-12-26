package a2a

import (
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// A failed skill is one span carrying the problem title, never the detail
// (which echoes client input).
func TestSkillSpan_RecordsTheTitleNotTheDetail(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	f := newFixture(t)
	env, _ := newWire(t, f.deps()).skill(t, "get_product", map[string]any{"catalogItemId": "client-chosen-text"})

	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Name() != "a2a.skill get_product" || env.Problem == nil {
		t.Fatalf("spans = %v", spans)
	}
	status := spans[0].Status()
	if status.Code != codes.Error || status.Description != env.Problem.Title || len(spans[0].Events()) != 1 {
		t.Errorf("status = %v, events = %v", status, spans[0].Events())
	}
}
