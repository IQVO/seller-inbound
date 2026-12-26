package kafka

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/claudioed/seller-inbound/internal/application/outbox"
)

// Each published message gets a producer span, child of the trace stored with
// its outbox row, and carries that span on the wire.
func TestRelaySink_OneProducerSpanPerMessage(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})

	const stored = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	msg := outbox.Message{Topic: "t", EventType: "e", Headers: []outbox.Header{{Key: "traceparent", Value: stored}}}
	w := &fakeWriter{}
	if err := NewRelaySinkWithWriter(w).Send(context.Background(), msg, outbox.Message{Topic: "t", EventType: "e"}); err != nil {
		t.Fatalf("Send: %v", err)
	}

	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("spans = %d, want 2", len(spans))
	}
	first := spans[0]
	if first.Name() != "t publish" || first.SpanKind() != trace.SpanKindProducer {
		t.Errorf("span = %s %s", first.SpanKind(), first.Name())
	}
	if first.Parent().SpanID().String() != "00f067aa0ba902b7" {
		t.Errorf("parent = %s, want the stored span", first.Parent().SpanID())
	}
	var wire string
	for _, h := range w.got[0].Headers {
		if h.Key == "traceparent" {
			wire = string(h.Value)
		}
	}
	if !strings.Contains(wire, first.SpanContext().SpanID().String()) {
		t.Errorf("traceparent = %q, want the producer span", wire)
	}
	if msg.Headers[0].Value != stored {
		t.Error("the outbox message was modified")
	}
}

func TestRelaySink_FailedPublishMarksTheSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	sink := NewRelaySinkWithWriter(&fakeWriter{err: errors.New("broker down")})
	if err := sink.Send(context.Background(), outbox.Message{Topic: "t"}); err == nil {
		t.Fatal("Send succeeded")
	}
	if spans := recorder.Ended(); len(spans) != 1 || spans[0].Status().Code != codes.Error {
		t.Fatalf("spans = %v, want one failed", spans)
	}
}
