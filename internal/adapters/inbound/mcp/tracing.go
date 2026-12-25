package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// tracerName is the instrumentation scope of the tool spans.
const tracerName = "github.com/claudioed/seller-inbound/internal/adapters/inbound/mcp"

// toolSpanName is name when this server offers that tool, else "unknown": the
// client chooses the name, so an unoffered one never reaches a span.
func toolSpanName(name string) string {
	switch name {
	case "get_seller_scorecard", "get_inbound_plan", "get_shipment_labels",
		"get_inbound_shipment", "get_placement_plan", "list_placement_plans":
		return name
	default:
		return "unknown"
	}
}

// traceToolCalls runs every tools/call in one span, including the calls the SDK
// refuses before a handler runs. A failed call marks the span with a fixed
// text: an error's own text quotes the caller's arguments.
func traceToolCalls(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		call, ok := req.(*mcp.CallToolRequest)
		if !ok || call.Params == nil {
			return next(ctx, method, req)
		}
		name := toolSpanName(call.Params.Name)
		ctx, span := otel.Tracer(tracerName).Start(ctx, "mcp.tool "+name,
			trace.WithAttributes(attribute.String("mcp.tool.name", name)))
		defer span.End()

		res, err := next(ctx, method, req)
		if result, ok := res.(*mcp.CallToolResult); err != nil || (ok && result != nil && result.IsError) {
			span.SetStatus(codes.Error, "tool call failed")
		}
		return res, err
	}
}
