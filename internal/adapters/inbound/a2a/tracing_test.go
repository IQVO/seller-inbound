package a2a

import (
	"fmt"
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// A refused or malformed request is one failed span that repeats neither the
// client's skill id nor its arguments.
func TestSkillSpansCarryNoClientText(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	const secret = "client-text-that-must-not-leak"
	w, _ := seededWire(t)
	w.skill(t, secret, map[string]any{})
	w.skill(t, skillInboundStatus, map[string]any{"planId": secret})
	w.call(t, a2a.NewTextPart(secret))

	spans := recorder.Ended()
	if len(spans) != 3 {
		t.Fatalf("spans = %d, want 3", len(spans))
	}
	for i, want := range []string{"a2a.skill unknown", "a2a.skill " + skillInboundStatus, "a2a.skill unknown"} {
		s := spans[i]
		if s.Name() != want || s.Status().Code != codes.Error {
			t.Errorf("span = %q %v, want failed %q", s.Name(), s.Status(), want)
		}
		if dump := fmt.Sprint(s.Status(), s.Events(), s.Attributes()); strings.Contains(dump, secret) {
			t.Errorf("span %q carries client text: %s", s.Name(), dump)
		}
	}
}
