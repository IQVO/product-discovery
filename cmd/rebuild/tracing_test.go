package main

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestTraced_RunsTheJobUnderOneRootSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	var inJob trace.SpanContext
	code := traced(context.Background(), slog.New(slog.DiscardHandler), func(ctx context.Context) error {
		inJob = trace.SpanContextFromContext(ctx)
		return errors.New("boom")
	})

	spans := recorder.Ended()
	if code != 1 || len(spans) != 1 || spans[0].Name() != "rebuild run" || spans[0].Status().Code != codes.Error {
		t.Fatalf("code = %d, spans = %v", code, spans)
	}
	if inJob.SpanID() != spans[0].SpanContext().SpanID() {
		t.Error("the job did not run under the span")
	}
}
