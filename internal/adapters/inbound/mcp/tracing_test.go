package mcp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// Every tool call is one span; a failed one is marked; neither the arguments
// nor a tool name the client invented reach it.
func TestToolCallsAreTraced(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	h := newHarness(t)
	const secret = "argument-that-must-not-leak"
	call(t, h.session, "get_inbound_plan", map[string]any{"planId": secret})
	// An unoffered tool is refused by the SDK before any handler runs.
	_, _ = h.session.CallTool(context.Background(), &sdk.CallToolParams{Name: secret})

	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("spans = %d, want 2", len(spans))
	}
	for i, want := range []string{"mcp.tool get_inbound_plan", "mcp.tool unknown"} {
		s := spans[i]
		if s.Name() != want || s.Status().Code != codes.Error {
			t.Errorf("span = %q %v, want failed %q", s.Name(), s.Status(), want)
		}
		if dump := fmt.Sprint(s.Status(), s.Events(), s.Attributes()); strings.Contains(dump, secret) {
			t.Errorf("span %q carries client text: %s", s.Name(), dump)
		}
	}
}

// Every offered tool keeps its own span name.
func TestEveryOfferedToolHasItsOwnSpanName(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	h := newHarness(t)
	tools, err := h.session.ListTools(context.Background(), nil)
	must(t, err)
	for _, tool := range tools.Tools {
		_, _ = h.session.CallTool(context.Background(), &sdk.CallToolParams{Name: tool.Name, Arguments: map[string]any{}})
	}
	spans := recorder.Ended()
	if len(spans) != len(tools.Tools) {
		t.Fatalf("spans = %d, want %d", len(spans), len(tools.Tools))
	}
	for i, tool := range tools.Tools {
		if spans[i].Name() != "mcp.tool "+tool.Name {
			t.Errorf("span = %q, want the tool %q", spans[i].Name(), tool.Name)
		}
	}
}
