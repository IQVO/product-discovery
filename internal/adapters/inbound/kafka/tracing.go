package kafka

import (
	"context"
	"errors"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/IQVO/product-discovery/internal/application/errdesc"
)

// consumerTracerName is the instrumentation scope of the consumer spans.
const consumerTracerName = "product-discovery/inbound/kafka"

// headerCarrier adapts a kafka-go header slice to propagation.TextMapCarrier
// for READING the W3C traceparent/tracestate the producer's outbox relay
// published, so the consumer span becomes a child of the span that enqueued the
// event. kafka-go has no OTel instrumentation of its own. It is read-only: Set
// is a no-op because a consumer never re-injects into the message it read.
type headerCarrier struct {
	headers []kafkago.Header
}

var _ propagation.TextMapCarrier = headerCarrier{}

// Get returns the value of the first header with the given key, or "".
func (c headerCarrier) Get(key string) string {
	for _, h := range c.headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

// Set is a no-op: see the type comment.
func (c headerCarrier) Set(string, string) {}

// Keys lists every header key present.
func (c headerCarrier) Keys() []string {
	keys := make([]string, 0, len(c.headers))
	for _, h := range c.headers {
		keys = append(keys, h.Key)
	}
	return keys
}

// handleTraced runs one handling attempt of msg inside a consumer span named
// "<topic> process", parented to the trace carried in the message headers (a
// message without them starts a new trace). The ctx the handlers receive
// carries that span, so the use case's logs get its trace_id and any event the
// handler enqueues continues the same trace. A returned error marks the span.
func (c *Consumer) handleTraced(ctx context.Context, msg kafkago.Message) error {
	topic := msg.Topic
	if topic == "" {
		topic = c.Topic
	}
	ctx = otel.GetTextMapPropagator().Extract(ctx, headerCarrier{headers: msg.Headers})
	ctx, span := otel.Tracer(consumerTracerName).Start(ctx, topic+" process",
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			semconv.MessagingSystemKafka,
			semconv.MessagingDestinationName(topic),
			semconv.MessagingOperationName("process"),
		),
	)
	defer span.End()

	err := c.HandleMessage(ctx, msg.Value)
	if err != nil {
		span.RecordError(errors.New(errdesc.Safe(err)))
		span.SetStatus(codes.Error, errdesc.Safe(err))
		return &spanError{err: err, span: span.SpanContext()}
	}
	return nil
}

// spanError carries the consumer span of a failed attempt to the run loop, which
// logs and dead-letters outside that span.
type spanError struct {
	err  error
	span trace.SpanContext
}

func (e *spanError) Error() string { return e.err.Error() }
func (e *spanError) Unwrap() error { return e.err }

// errorContext is ctx carrying the consumer span err came from, so the failure's
// log line has its trace_id and the dead letter continues its trace.
func errorContext(ctx context.Context, err error) context.Context {
	var se *spanError
	if errors.As(err, &se) {
		return trace.ContextWithSpanContext(ctx, se.span)
	}
	return ctx
}

// startPublishSpan starts the producer span of one published message and returns
// headers with the W3C context set to that span (replacing any copied from the
// consumed message).
func startPublishSpan(ctx context.Context, topic string, headers []kafkago.Header) (context.Context, trace.Span, []kafkago.Header) {
	ctx, span := otel.Tracer(consumerTracerName).Start(ctx, topic+" publish",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			semconv.MessagingSystemKafka,
			semconv.MessagingDestinationName(topic),
			semconv.MessagingOperationName("publish"),
		),
	)
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	out := make([]kafkago.Header, 0, len(headers)+len(carrier))
	for _, h := range headers {
		if _, replaced := carrier[h.Key]; !replaced {
			out = append(out, h)
		}
	}
	for _, key := range carrier.Keys() {
		out = append(out, kafkago.Header{Key: key, Value: []byte(carrier[key])})
	}
	return ctx, span, out
}
