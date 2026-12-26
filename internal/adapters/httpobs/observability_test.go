package httpobs_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/claudioed/seller-inbound/internal/adapters/httpobs"
)

// The chain traces and logs a request and leaves both probes out.
func TestUseObservabilityExcludesProbes(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	var logs bytes.Buffer
	r := chi.NewRouter()
	httpobs.UseObservability(r, r, "test", slog.New(slog.NewJSONHandler(&logs, nil)))
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	for _, p := range []string{"/healthz", "/readyz", "/things/{id}"} {
		r.Get(p, ok)
	}
	for _, p := range []string{"/healthz", "/readyz", "/things/1"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))
	}

	if spans := recorder.Ended(); len(spans) != 1 || !strings.Contains(spans[0].Name(), "/things/{id}") {
		t.Fatalf("spans = %v, want only the route's", spans)
	}
	if lines := strings.Count(logs.String(), "\n"); lines != 1 {
		t.Fatalf("log lines = %d, want 1: %s", lines, logs.String())
	}
}
