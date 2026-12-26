// Package producespan wraps one Kafka publish in a producer span and carries
// that span to the consumer in the message's W3C headers.
package producespan

import (
	"context"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "seller-inbound/kafka/producer"

// Start begins the "<topic> publish" span of msg under ctx and writes the span's
// context into msg's headers, replacing any trace headers already there. msg
// gets its own header slice, so the caller's is never modified. The returned
// func ends the span, marking it failed when the publish returned an error.
func Start(ctx context.Context, msg *kafkago.Message) func(error) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, msg.Topic+" publish",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			semconv.MessagingSystemKafka,
			semconv.MessagingDestinationName(msg.Topic),
			semconv.MessagingOperationName("publish"),
		),
	)
	msg.Headers = append([]kafkago.Header(nil), msg.Headers...)
	otel.GetTextMapPropagator().Inject(ctx, carrier{msg})
	return func(err error) {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "publish failed")
		}
		span.End()
	}
}

// Parent returns ctx carrying the trace context stored in msg's headers, or ctx
// unchanged when the headers hold none.
func Parent(ctx context.Context, msg kafkago.Message) context.Context {
	return otel.GetTextMapPropagator().Extract(ctx, carrier{&msg})
}

type carrier struct{ msg *kafkago.Message }

var _ propagation.TextMapCarrier = carrier{}

func (c carrier) Get(key string) string {
	for _, h := range c.msg.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

func (c carrier) Set(key, value string) {
	for i, h := range c.msg.Headers {
		if h.Key == key {
			c.msg.Headers[i].Value = []byte(value)
			return
		}
	}
	c.msg.Headers = append(c.msg.Headers, kafkago.Header{Key: key, Value: []byte(value)})
}

func (c carrier) Keys() []string {
	keys := make([]string, 0, len(c.msg.Headers))
	for _, h := range c.msg.Headers {
		keys = append(keys, h.Key)
	}
	return keys
}
