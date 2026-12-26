package kafka_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	kafkaconsumer "github.com/claudioed/seller-inbound/internal/adapters/inbound/kafka"
)

const payloadSecret = "payload-value-that-must-not-leak"

// recordSpans installs a recording provider and the W3C propagator.
func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})
	return recorder
}

func headerValue(msg kafkago.Message, key string) string {
	for _, h := range msg.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

// An undecodable payload is dead-lettered inside the publisher's trace, and no
// log line, span or header repeats any of its values.
func TestUndecodablePayloadNeverReachesLogsSpansOrHeaders(t *testing.T) {
	recorder := recordSpans(t)
	var logs bytes.Buffer
	dlq := &fakeDLQWriter{}
	consumer := &kafkaconsumer.Consumer{
		Name: "probe", Topic: "t", Retry: fastRetry, DLQ: dlq,
		Logger:   slog.New(slog.NewJSONHandler(&logs, nil)),
		Handlers: kafkaconsumer.NodeHandlers(nil),
	}
	reader := newFakeReader(event("e1", kafkaconsumer.TypeNodeActivated, "n-1",
		map[string]any{"nodeId": map[string]any{"name": payloadSecret}}))
	reader.msgs[0].Headers = []kafkago.Header{{Key: "traceparent", Value: []byte(publisherTraceparent)}}
	if err := runUntilCommits(t, consumer, reader, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run = %v", err)
	}

	published := dlq.published()
	if len(published) != 1 {
		t.Fatalf("dead letters = %d", len(published))
	}
	if reason := headerValue(published[0], "x-dlq-error"); !strings.Contains(reason, "nodeId") || strings.Contains(reason, payloadSecret) {
		t.Errorf("x-dlq-error = %q, want the field and no value", reason)
	}
	if strings.Contains(logs.String(), payloadSecret) {
		t.Errorf("a log line carries the payload: %s", logs.String())
	}

	spans := map[string]sdktrace.ReadOnlySpan{}
	for _, s := range recorder.Ended() {
		spans[s.Name()] = s
		if dump := fmt.Sprint(s.Status(), s.Events(), s.Attributes()); strings.Contains(dump, payloadSecret) {
			t.Errorf("span %q carries the payload: %s", s.Name(), dump)
		}
	}
	process, publish := spans["t process"], spans["t.dlq publish"]
	if process == nil || publish == nil {
		t.Fatalf("spans = %v", spans)
	}
	if publish.SpanKind() != trace.SpanKindProducer || publish.Parent().SpanID() != process.SpanContext().SpanID() {
		t.Error("the dead-letter span is not a producer child of the consumer span")
	}
	if got := headerValue(published[0], "traceparent"); !strings.Contains(got, publish.SpanContext().SpanID().String()) {
		t.Errorf("traceparent = %q, want the dead-letter span", got)
	}
}

// A handler's validation error quotes values: logs and spans get the class only.
func TestAnalyticsInvalidPayloadIsDescribedByClass(t *testing.T) {
	recorder := recordSpans(t)
	var logs bytes.Buffer
	dlq := &fakeDLQWriter{}
	reader := newFakeReader(event("e1", "com.retailnetwork.partner.seller-inbound.inboundplan.InboundPlanConfirmed",
		payloadSecret, map[string]any{"planId": "another-plan"}))
	consumer := &kafkaconsumer.AnalyticsConsumer{
		Reader: reader, DLQ: dlq, Topic: "t", DLQTopic: "t.dlq", Retry: fastRetry,
		Logger: slog.New(slog.NewJSONHandler(&logs, nil)),
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- consumer.Run(ctx) }()
	for i := 0; i < 5000 && reader.commits() == 0; i++ {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done

	if len(dlq.published()) != 1 {
		t.Fatalf("dead letters = %d", len(dlq.published()))
	}
	if reason := headerValue(dlq.published()[0], "x-dlq-error"); strings.Contains(reason, payloadSecret) {
		t.Errorf("x-dlq-error = %q, want no value", reason)
	}
	if strings.Contains(logs.String(), payloadSecret) || !strings.Contains(logs.String(), "the event payload is invalid") {
		t.Errorf("logs = %s", logs.String())
	}
	for _, s := range recorder.Ended() {
		if dump := fmt.Sprint(s.Status(), s.Events()); strings.Contains(dump, payloadSecret) {
			t.Errorf("span %q carries the payload: %s", s.Name(), dump)
		}
	}
}
