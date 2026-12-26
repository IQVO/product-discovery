package kafka

import (
	"context"
	"errors"
	"testing"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

type capturingWriter struct {
	msgs []kafkago.Message
	err  error
}

func (w *capturingWriter) WriteMessages(_ context.Context, msgs ...kafkago.Message) error {
	w.msgs = append(w.msgs, msgs...)
	return w.err
}
func (w *capturingWriter) Close() error { return nil }

// A dead letter is one producer span, child of the failed consume span, and its
// traceparent header replaces the publisher's.
func TestPublishDeadLetter_ProducerSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previousTP, previousProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTracerProvider(previousTP); otel.SetTextMapPropagator(previousProp) })

	_, consume := otel.Tracer("test").Start(context.Background(), "t process")
	consume.End()
	cause := &spanError{err: errors.New("boom"), span: consume.SpanContext()}
	writer := &capturingWriter{err: errors.New("broker down")}
	msg := kafkago.Message{Topic: "t", Headers: []kafkago.Header{{Key: "traceparent", Value: []byte(publisherTraceparent)}}}

	logCtx := errorContext(context.Background(), cause)
	if got := trace.SpanContextFromContext(logCtx).TraceID(); got != consume.SpanContext().TraceID() {
		t.Fatalf("log context trace = %s", got)
	}
	if err := publishDeadLetter(logCtx, writer, "t.dlq", msg, cause); err == nil {
		t.Fatal("want the write error")
	}

	span := recorder.Ended()[1]
	if span.Name() != "t.dlq publish" || span.SpanKind() != trace.SpanKindProducer ||
		span.Parent().SpanID() != consume.SpanContext().SpanID() || span.Status().Code != codes.Error {
		t.Fatalf("span = %s %v %v", span.Name(), span.SpanKind(), span.Status())
	}
	var traceparents []string
	for _, h := range writer.msgs[0].Headers {
		if h.Key == "traceparent" {
			traceparents = append(traceparents, string(h.Value))
		}
	}
	want := "00-" + span.SpanContext().TraceID().String() + "-" + span.SpanContext().SpanID().String() + "-01"
	if len(traceparents) != 1 || traceparents[0] != want {
		t.Fatalf("traceparent = %v, want %s", traceparents, want)
	}
}
