# ADR 0025: An overdue in-transit shipment is flagged

## Status

Accepted (2026-12-13). Amends [ADR 0002](./0002-aggregates-and-invariants.md) (a new instant on the InboundShipment
aggregate) and [ADR 0004](./0004-cloudevents-envelope-and-type-catalogue.md) (one new published type). Amended by
[ADR 0026](./0026-a-stalled-partial-receipt-is-flagged.md): a `RECEIVING` shipment whose receiving stalls is flagged by
the same sweep, and the event gained `phase`, `lastReceiptAt` and `outstanding` additively. Implemented on `develop` (status updated 2026-12-18 from Proposed; see commit 45107b1).

## Context

A shipment moves `LABELLED` -> `SHIPPED` when the seller ships it, and leaves `SHIPPED` only when the vendor's receipt
arrives (`RecordReceipt`, policy `ReceiveOnVendorReceipt`). Nothing watched a `SHIPPED` shipment whose receipt never
came: it stayed in transit forever, silently. The model carries no estimated arrival for a shipment.

## Decision

1. **The fact.** `Shipment.MarkArrivalOverdue(grace, now)` is legal only on a `SHIPPED` shipment that is not flagged yet,
   and only strictly after `expectedBy = shippedAt + grace` (at the exact instant it is not overdue yet). It records
   `arrivalOverdueAt = now`, bumps the version and raises `InboundShipmentArrivalOverdue`
   `{shipmentId, planId, sellerId, nodeId, shippedAt, expectedBy, detectedAt}`. A second call is an illegal transition,
   so the fact is raised once per shipment.
2. **The state stays `SHIPPED`.** Overdue is a flag, not a state: goods may still arrive. A later receipt is accepted
   exactly as before (`RECEIVING`/`CLOSED`/`CLOSED_WITH_DISCREPANCY`) and `InboundShipmentReceived` carries nothing new;
   `arrivalOverdueAt` stays as the record. Nothing is ever cancelled automatically. A `RECEIVING` shipment is not in
   transit (part of it is at the dock) and is never flagged by this rule; ADR 0026 flags it when its receiving stalls.
3. **Expected arrival.** `shippedAt + SHIPMENT_ARRIVAL_GRACE` (Go duration > 0, code default `120h`), because the model
   has no per-shipment estimate. When one is added, it wins over the grace.
4. **The sweep.** `FlagOverdueShipments` runs every `SHIPMENT_OVERDUE_SWEEP_INTERVAL` (Go duration, default `15m`, `0`
   turns it off) in the api process's background loops. One pass reads a bounded keyset page (100) of `SHIPPED`,
   never-flagged shipments with `shipped_at < now - grace`, ordered by `(shipped_at, shipment_id)` (partial index,
   migration 0011), and flags each in its own unit of work with its event in the outbox. After a full page the next pass
   resumes after its last row, after a short page it starts again from the beginning, so a candidate that keeps failing
   never holds the page. A candidate that moved on between the list and the load (a receipt, another replica, a
   concurrent update) is skipped at INFO; a flagged shipment is never listed again, so a re-run raises nothing. Two
   replicas racing on one row lose to optimistic concurrency: one event.
5. **The contract.** `InboundShipmentArrivalOverdue` goes to `retailnetwork.seller-inbound.events` (an exception fact the
   network may act on), dataschema `urn:retailnetwork:seller-inbound:events:InboundShipmentArrivalOverdue:v1`. No context
   consumes it yet: the AsyncAPI message carries `x-no-consumer-reason` (candidate readers: exception-management,
   node-performance). This context's analytics projector acknowledges it silently (no report needs it yet).

## Consequences

- Published types: fifteen (held by `published_count_test.go`). `GET /inbound-shipments/{shipmentId}` carries the optional `arrivalOverdueAt`.
- Two new environment variables, both boot-validated (an error names the variable) and rendered by the chart at the
  binary defaults.
- A consumer that wants to chase a late seller subscribes to the new type without a breaking change.
