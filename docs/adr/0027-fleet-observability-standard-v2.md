# 27. Fleet observability standard v2

## Status

Accepted (2026-12-25). Extends [ADR 0008](./0008-fleet-observability-standard.md).

## Context

ADR 0008 gave every binary OTLP traces and metrics, trace-correlated JSON logs and consumer spans. It left gaps: queries were
invisible in traces, a published message had no span of its own, MCP tool calls had none, `/readyz` was traced, each router
carried its own copy of the middleware chain, and error texts that quote a message payload (the CloudEvents SDK's `DataAs`
error prints all of `data`) reached log lines, span status and the `x-dlq-error` header.

## Decision

1. **One HTTP chain**, `internal/adapters/httpobs.UseObservability`, on the REST, reports, MCP, A2A and projector admin routers:
   RequestID, otelchi, request duration, active requests, request log, Recoverer. `/healthz` and `/readyz` are excluded from
   spans, metrics and logs.
2. **Postgres.** Every pool has the `otelpgx` tracer (statement text, never bound values) and pool statistics.
3. **Producer spans.** `internal/adapters/kafka/producespan` gives every published message (outbox relay and dead-letter
   publishes) a `<topic> publish` span and writes its context into the message headers. The relay's span is a child of the trace
   stored with the outbox row; a dead letter's is a child of the failed consumer span.
4. **MCP and A2A.** One span per tool call and per skill run. A tool or skill name the server does not offer is `unknown`; the
   status is a fixed text or problem title, never error text or arguments.
5. **Payload hygiene.** A decode failure is rebuilt as field, JSON kind or offset, and never wraps the SDK error, so it is safe
   in logs, spans and `x-dlq-error`. Validation and Postgres errors are described by class (or SQLSTATE) in logs and spans;
   `x-dlq-error` keeps their full cause, next to the message that already holds the same values.
6. **Chart.** `mcp.environment` and `a2a.environment` default to empty and fall back to `environment`.

There are no outbound HTTP clients, so no `otelhttp` transport is wired.

## Consequences

- A request, its queries, the publish and the consumer are one trace.
- A decode dead letter's `x-dlq-error` no longer shows the offending value: read the message itself.
- A new tool or skill must be added to the span-name list; a test fails for a tool that is missing.
- The relay writes its own `traceparent` on the wire instead of the stored one (same trace id, new span id).
