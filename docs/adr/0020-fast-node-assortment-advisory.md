# ADR 0020: Fast-node assortment advisory

## Status

Accepted (2026-12-04). Builds on [ADR 0012](./0012-the-placement-advisory.md) (the demand view and the advisory
stance) and [ADR 0019](./0019-demand-forecast-and-the-event-calendar.md) (the forecast basis). Design: campaign row
F27, `design-n1.md`. Implemented on `develop` (status updated 2026-12-18 from Proposed; see commit 0513e85).

## Context

The placement advisory (ADR 0012) answers "how many units of ONE item of ONE seller belong in a region". It says
nothing about the other half of a fast node's problem: a node that promises same-day or next-day delivery holds a small,
curated slice of the catalogue, and somebody has to decide WHICH items fill it. Two things make the answer more than a
sort by demand: items have different sizes (the node's fast area is a volume, in dm3), and customers order items
together, so an item that completes whole orders from the same node is worth more than its own units say.

Facts (seller-inbound at develop `4083a02`, node-topology at `03d6c6c`):

- `PlacementPlan` is keyed by (sellerId, catalogItemId), a new plan supersedes the previous one of that pair, and every
  suggestion must carry at least one unit and one unit of regional demand. A ranked list per node does not fit that
  identity or those invariants: it is a new aggregate.
- node-topology declares no fast-tier or assortment field. The only volume figure is the monthly INBOUND volume. A
  `fastAssortmentVolumeDm3` on the operational profile does not exist yet.
- The only volume per item this context knows is the seller-declared `unitVolumeDm3` of an inbound plan line (ADR 0015).
- Co-occurrence is already published: order-sourcing's `FulfillmentReleasedToNode` carries `orderId` (and, on a merged
  release, `members[assignmentId, orderId]` with a per-line `assignmentId`). This context consumes the event and drops
  the order id today. The other source, `CustomerOrderPlaced`, carries a shopper id and a postal prefix and is not used
  (no PII outside customer-ordering and shipping-and-tracking).
- An order released as several groups to different nodes appears as several events: the full item set of an order is the
  union over its groups.

## Decision

1. **A new aggregate, `FastAssortmentPlan`** (`internal/domain/fastassortment`): `planId`, `nodeId`, `regionId` (the
   node's region at compute time), `method` = `fast-assortment-v1`, `volumeDm3` (the volume used), `coverDays` (default
   7, 1..28), `items[]` (`rank`, `catalogItemId`, `coverUnits`, `footprintDm3`, `completedOrders`, `score`),
   `unknownVolumeItems`, `spreadOrders`, `basis` (`demand-heat-v1` | `demand-forecast-v1`), `state`
   `SUGGESTED|SUPERSEDED`, `createdAt`, `version`. A new plan of the same node supersedes the previous one. An empty
   plan is legal. The plan is advice: nothing moves because of it.
2. **Method `fast-assortment-v1`**, a pure deterministic function (a changed formula is a new method string).
   - Candidates: the region's items with demand over the 28-day window, the top `MaxCandidateItems` = 200 by units
     (ties by item id) among those with a KNOWN unit volume; an item with no known volume is counted in
     `unknownVolumeItems` and left out. `coverUnits = ceil(units x coverDays / windowDays)` and
     `footprint = coverUnits x unitVolumeDm3`.
   - Orders: the region's orders of the window, built from `demand_heat_lines.order_id`, with at most 8 DISTINCT items,
     every released line of which sits at a node of the plan's region. An order with a line outside the region (or at a
     node whose region is not known yet) is skipped and counted in `spreadOrders`; an order with more than 8 distinct
     items is left out without counting.
   - Greedy fill: repeat: for every remaining candidate that still fits, `score = coverUnits + 3 x
     ordersCompletedByThePick` (`WholeOrderWeight` = 3; an order is completed when every distinct item of it is in the
     assortment once the candidate joins; an order holding an item that is not a candidate never completes), pick the
     highest `score / footprint` (compared exactly on 128-bit products), ties by higher `coverUnits` then lower item id.
     An item whose footprint exceeds the volume left is dropped for good and the loop goes on with smaller ones. Rank is
     the pick order.
   - Basis `demand-forecast-v1` (ADR 0019): the unit figure of an item is its forecast over the cover horizon (and the
     window days are the cover days); only items with a forecast row take part. A region with no forecast row falls
     back to `demand-heat-v1` and the plan records the basis it used.
3. **Where the volume of the node comes from.** The design adds `fastAssortmentVolumeDm3` (cubic decimetres,
   1..2147483647, top level of the node's operational profile, FULFILLMENT_CENTER only) to node-topology. That field
   is NOT built here. This context therefore (a) decodes `fastAssortmentVolumeDm3` tolerantly from
   `NodeOperationalProfileDeclared` into `node_inbound_views.fast_assortment_volume_dm3` (0 = none; a newer profile
   revision without the key resets it to 0, like the inbound limits), so the day node-topology publishes it nothing
   changes here, and (b) accepts a declared per-node setting, `FAST_ASSORTMENT_NODE_VOLUMES` (`nodeId=dm3,...`), as a
   stand-in. The node's own declaration wins over the setting.
4. **Read tables (migration `0007_fast_assortment`).** `demand_heat_lines.order_id TEXT NOT NULL DEFAULT ''` (decoded
   from `orderId`, and from `members` for the lines of a merged release; legacy rows stay `''` and are never used for
   co-occurrence; an order id that is not a valid id is dropped, never a reason to dead-letter the demand);
   `item_volume_view(catalog_item_id, unit_volume_dm3, as_of)`, written by `CreateInboundPlan` for every line that
   declares a volume (the latest declaration wins); `node_inbound_views.fast_assortment_volume_dm3`;
   `fast_assortment_plans` (items as JSONB).
5. **Routes (additive).** `POST /fast-assortment-plans` {`nodeId`, `coverDays?`, `basis?`} (compute, behind
   Idempotency-Key; `409 node-not-fast` when the switch is off, the node declares no volume, or it is not an ACTIVE
   vendor FULFILLMENT_CENTER; `404 not-found` for an unknown node; `422 validation-failed` for a bad `coverDays` or
   `basis`), `GET /fast-assortment-plans?nodeId=&limit=&cursor=` (keyset, newest first),
   `GET /fast-assortment-plans/{planId}`, `GET /fast-assortment-plans/{planId}/coverage?from=&to=`. The design's
   `sellerId` filter is out of scope: item ownership is known only through the seller's plan lines, which this context
   does not index by item.
6. **The measure.** `coverage` reads the demand lines of the node's region over `from..to` (dates, `to` inclusive,
   at most 90 days, default the last 28): `hitRate` = units of advised items released to the node over units of advised
   items released to the region; `completedOrderShare` = orders of the window whose every item is advised and which were
   released whole to the node, over the orders whose every item is advised. A rate with a zero denominator is omitted.
   The whole-order single-node fill of the network stays with order-sourcing.
7. **Event `FastAssortmentSuggested`**, on the events topic `retailnetwork.seller-inbound.events`, type
   `com.retailnetwork.partner.seller-inbound.fastassortmentplan.FastAssortmentSuggested`, subject and key `planId`, data
   = the plan fields. No context consumes it in v1: it carries an `x-no-consumer-reason` (advisory in v1; the Vendor API
   surface for advice is a later wave), and the own analytics projector acknowledges it without a report line.
8. **Problem type `node-not-fast`** (409, RETRYABLE: the node's profile and the switch move; ADR 0018).

## Opt-in

`FAST_ASSORTMENT_ENABLED` (default `false`): every node answers `409 node-not-fast`, nothing is stored or published, the
list answers empty. The advisory is never computed by a job: explicit command only. Everything else is additive and
legacy-neutral: a profile declared without the field produces the same node view, `POST /placement-plans` is untouched
(the ADR 0012 golden stays green), and the order id column only adds a fact.

## Consequences

- One OLTP migration, `0007_fast_assortment`; no analytics migration. The chart renders both variables when set.
- Follow-ups outside this repository: node-topology `fastAssortmentVolumeDm3` (its own ADR and migration), the Vendor API
  surface for the advice, N0.3's assortment hit rate pointing at the coverage route, warehouse-docs and ecosystem sync.
- Pins that go stale: warehouse-docs pinned openapi and `network/model/model.yaml`; ecosystem copy of the asyncapi and
  the four operation folders.
- A forecast-basis plan only knows the items that have a forecast row; a heat-basis plan only the items released in
  the last 28 days. An item no seller declared a unit volume for is never placed: the plan says how many it left out.
