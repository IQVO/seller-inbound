# ADR 0026: A stalled partial receipt is flagged

## Status

Accepted (2026-12-17). Amends [ADR 0025](./0025-an-overdue-in-transit-shipment-is-flagged.md) (a second page of the
same sweep, three additive fields on its event), [ADR 0002](./0002-aggregates-and-invariants.md) (two new instants on
the InboundShipment aggregate) and [ADR 0004](./0004-cloudevents-envelope-and-type-catalogue.md) (no new type). Implemented on `develop` (status updated 2026-12-18 from Proposed; see commit 8deb9f0).

## Context

ADR 0025 flags a `SHIPPED` shipment whose receipt never comes, and states that a `RECEIVING` shipment is never flagged.
A shipment is `RECEIVING` after a partial vendor receipt (some manifest cartons answered, the rest not) and leaves it only
when every manifest carton has an answer. When the rest never arrives, the shipment stays `RECEIVING` forever, silently.
In inbound operations an advance shipping notice that stops receiving short is a discrepancy the seller and the receiving
desk must chase; silence hides lost freight. The aggregate did not record when receiving last moved.

## Decision

1. **Receiving progress.** The aggregate records `lastReceiptAt`: the instant (this context's clock, as for every
   recorded fact) of the last receipt that made progress, i.e. answered a manifest carton for the first time. A carton the
   manifest does not list is no progress: it reduces nothing outstanding, and counting it would let a dock that keeps
   scanning stray cartons reset the clock while the manifest cartons stay open, hiding lost freight. A receipt that only
   repeats answers is no progress either. The first
   receipt always sets it; a shipment not yet receiving has none. `Restore` checks that it is not before `shippedAt`, and
   accepts a `RECEIVING` shipment without one: during a rolling update the image before this ADR keeps writing after
   migration 0012 ran, and its UPDATE sets neither new column. Such a shipment is never stalled until its clock starts
   (its next receipt starts it, progress or not, and so does the sweep, point 5).
2. **The stall.** `Shipment.MarkReceiptStalled(grace, now)` is legal only on a `RECEIVING` shipment that is not flagged
   stalled, and only strictly after `lastReceiptAt + grace`. It records `receiptStalledAt = now`, bumps the version and
   raises `InboundShipmentArrivalOverdue` in phase `RECEIVING`. The state stays `RECEIVING`; nothing is cancelled or
   closed automatically.
3. **Once per stall.** A receipt that makes progress moves `lastReceiptAt` and clears `receiptStalledAt`; closing the
   shipment (the last answer is progress) clears it too, and a closed shipment is never stalled: `Restore` drops a
   `receiptStalledAt` it finds on a closed shipment (the older image closes a stalled row without clearing it) instead of
   refusing the row. A new stall after a cleared one is flagged again, with a new event. `arrivalOverdueAt` (ADR 0025)
   is history and is kept.
4. **The grace.** `SHIPMENT_RECEIPT_STALL_GRACE` (Go duration > 0, code default `48h`), separate from the arrival grace:
   the arrival grace covers a road trip, the stall grace covers a dock that started unloading.
5. **The sweep.** The same `FlagOverdueShipments` pass, after its in-transit page, reads a second bounded keyset page
   (`OverdueSweepPage`, 100) of `RECEIVING`, unflagged shipments with `last_receipt_at < now - grace`, ordered by
   `(last_receipt_at, shipment_id)` (partial index, migration 0012), with its own rotating cursor and the same skip rules
   (a candidate that moved on is skipped at INFO; optimistic concurrency settles two replicas). `Flagged` and `Skipped`
   count both pages. Migration 0012 sets `last_receipt_at` to the migration time on rows already `RECEIVING` (the best
   instant available), so they get a full grace from the upgrade. Before the stalled page, each pass gives at most one
   page of `RECEIVING` rows still without `last_receipt_at` (written by the older image during the rollout) the pass
   instant, the same full grace (`StartReceiptClocks`: a bounded batch, partial index of migration 0013, no version
   bump, a row locked by a concurrent write is left for the next pass). A failure there is reported with the pass and the
   page still runs.
6. **Same event, additive fields (not a distinct type).** Both facts say the same thing to the network: goods this
   shipment announced were not received by when they were expected. `InboundShipmentArrivalOverdue` has no consumer yet
   (`x-no-consumer-reason`), so it is extended additively in v1 rather than adding a sixteenth type:
   - `phase`: `IN_TRANSIT` (ADR 0025) or `RECEIVING` (this ADR); an event without it is `IN_TRANSIT`.
   - `lastReceiptAt`: phase `RECEIVING` only; `expectedBy` is then `lastReceiptAt + SHIPMENT_RECEIPT_STALL_GRACE`.
   - `outstanding`: `{openCartons, lines[]}`, the manifest cartons without an answer and every manifest line
     `(catalogItemId, gtin)` not received in full with `expectedQtyEaches` and `receivedQtyEaches` (only cartons answered
     `RECEIVED` count, from the vendor's count where it counted, else the manifest), sorted by gtin then item. Sent in
     both phases (in transit, everything is outstanding).
7. **Reads.** `GET /inbound-shipments/{shipmentId}`, the MCP `get_inbound_shipment` tool and the A2A `inbound_status`
   skill carry the optional `lastReceiptAt` and `receiptStalledAt`.

## Consequences

- Still fifteen published types. A consumer that subscribes to `InboundShipmentArrivalOverdue` routes on `phase`.
- One new environment variable, boot-validated (the error names it) and rendered by the chart at the binary default.
- A shipment whose remaining cartons truly never come stays `RECEIVING` and flagged until a person acts; closing it short
  by hand is a separate decision this ADR does not take.
- Only manifest answers count as progress: a receipt that brings nothing but unmanifested cartons leaves a stall
  standing and the clock where it was, so the desk keeps chasing the missing manifest cartons. The first receipt of a
  shipment starts the clock whatever it answers (the shipment is `RECEIVING` from then on).
- Rolling updates across migration 0012 are safe: rows the older image writes stay loadable and are swept (points 1, 3
  and 5).
