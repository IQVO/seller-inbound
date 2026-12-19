# ADR 0021: Capacity outlook and days of supply

## Status

Accepted (2026-12-04). Amends [ADR 0005](./0005-seller-compliance-scorecard.md) (A3: the scorecard gains a cover
measure; A4 stays: informational, never acts) and [ADR 0015](./0015-inbound-capacity-allocation.md) (the allocation read
gains an outlook). Builds on [ADR 0019](./0019-demand-forecast-and-the-event-calendar.md) (the forecast) and
[ADR 0017](./0017-analytics-read-side.md) (the projector). Design: campaign row F31, `design-n1.md`. The design named
ADR 0022; 0021 was the next free number on develop `2821481`. Implemented on `develop` (status updated 2026-12-18 from Proposed; see commit 9727791).

## Context

A seller can read its reservations of ONE month (`GET /sellers/{sellerId}/capacity-allocations`) and its compliance
scorecard. It cannot see how much room the node leaves next month, nor how many days its stock at the nodes will last.

Facts (seller-inbound at develop `2821481`):

- node-topology declares ONE `monthlyVolumeDm3` per node (a revisioned declaration), not a capacity plan per month. A
  forward estimate from "the node's capacity plan" does not exist.
- A reservation lives in the calendar month of the plan's `createdAt` (ADR 0015): no reservation exists for a future month.
- `ListingAvailabilityChanged` carries an optional `ownerRef` (the seller). This context decodes it nowhere, and its
  `listing_availability` table is keyed by (item, node): two owners of one item at one node overwrite each other (a
  separate fix, see "Not in this change").
- `FulfillmentReleasedToNode.lines[].ownerRef` names the seller whose stock a line takes; `demand_heat_lines` has no owner.
- F28's `demand_forecast_view` holds forecast units per item, region and week.
- Receipts carry eaches, not volume: capacity "adherence" against arrivals is not measurable; the reservation against the
  limit is.

## Decision

### 1. The capacity outlook (additive, opt-in by query)

`GET /sellers/{sellerId}/capacity-allocations?outlook=true` adds `outlook.months[]` for the current month and the next two:
`month`, `kind` (`CURRENT` | `ESTIMATE`) and `nodes[]` with `nodeId`, `limitDm3`, `reservedDm3`, `expectedDm3`,
`headroomDm3`, `basis`. Without the query the response is byte-identical to today's.

- Nodes are those where the seller has a reservation in the current or the previous month.
- `limitDm3` = the node's declared monthly volume x the seller's CURRENT tier factor (ADR 0015); omitted when the node
  declares none.
- `reservedDm3` is the real reservation for the current month and 0 for an estimate month (no reservation can exist yet).
- `expectedDm3` = round-half-up mean of the seller's reserved dm3 at the node over the three calendar months before the
  current one that HAVE a row (a gap month is not a zero); omitted without history. `headroomDm3` = `limitDm3 -
  expectedDm3` (omitted if either is; negative when the history exceeds the limit).
- `basis` is `DECLARED_FLAT` today: both forward months carry the single declared figure. A node capacity plan, if node-topology
  ever publishes one, adds a value. The response says so; nothing pretends to be a plan.
- Adherence is read here, not trended: the capacity gate publishes no event (ADR 0017 section 3). Trending needs an
  `InboundCapacityDecided` event, a separate decision.

### 2. Days of supply: rule `cover-v1`

Per (seller, item) with demand. `dBack` = the seller's released units of the item over the last 28 days / 28 (lines whose
`ownerRef` is the seller). `S` = the seller's available units across nodes (`seller_stock_view`, fed by
`ListingAvailabilityChanged` when `ownerRef` is a known seller). `coverBackDays = S / dBack`.
`dFwd = dBack x F4 / A4`, `F4` = F28 forecast units of the item over the next four weeks (all regions), `A4` = released
units of the item over the last four weeks (all owners). `coverFwdDays = S / dFwd`. With no forecast row, `F4 = 0` or
`A4 = 0`, `forwardBasis` is `TRAILING_ONLY` and `dFwd = dBack` (a forecast of zero units is treated as no forecast: it
would make the cover infinite); otherwise `FORECAST`.

An item is `low` when BOTH looks are under `T` days (`LOW_COVER_DAYS`, default 28; exactly `T` is not low). An item with
`dBack = 0` is not assessed. `S = 0` with demand is low (cover 0). The comparison is exact integer arithmetic; the stored
days are rounded to two decimals.

State lives in `seller_item_cover`. A daily job (`COVER_ENABLED`, default off; at most one pass per UTC day) reassesses
every (seller, item) with demand and, on the first assessment or any change of `low`, appends `SellerItemCoverChanged`
in the same transaction. An item whose demand stops keeps its last state until demand returns (no "unassessed" event
exists); the state is the last assessment, and `assessedAt` says how old it is.

### 3. The event

`SellerItemCoverChanged` (state-change fact, not `SellerItemCoverLow`: a "low" event would not say when an item recovers,
and a low-cover share needs both transitions and the denominator), type
`com.retailnetwork.partner.seller-inbound.seller.SellerItemCoverChanged`, topic `retailnetwork.seller-inbound.analytics`,
subject and key `sellerId`. Data: `sellerId, catalogItemId, low, coverBackDays, coverForwardDays, forwardBasis,
thresholdDays, assessedAt`. Analytics only: it keeps an `x-no-consumer-reason`. The in-service projector reads it.

### 4. Scorecard and report

`GET /sellers/{sellerId}/scorecard` gains `assessedItems`, `lowCoverItems` (always present, 0 when `COVER_ENABLED` is off or
nothing is assessed) and `lowCoverShare` (omitted when `assessedItems = 0`, four decimals: the ADR 0005 A3 omission rule).
They read the CURRENT state: the `window` parameter does not apply. They never enter `complianceTier`: the tier and the
ADR 0015 allocation factor are unchanged (ADR 0005 A4 stays).

`GET /reports/seller-inbound-performance` days gain `assessed_items`, `low_cover_items`, `low_cover_share` (snake_case,
null share when none is assessed), from `seller_cover_events`: per UTC day, the latest event per (seller, item) up to the
end of that day. A day appears when an event falls on it.

### 5. Storage

OLTP migration `0008_seller_cover`: `demand_heat_lines.owner_ref TEXT NOT NULL DEFAULT ''`, `seller_stock_view`,
`seller_item_cover`. Analytics migration `0003_seller_cover`: `seller_cover_events`. `listing_availability` is NOT changed.

## Consequences

- Off by default: no job, no event, scorecard cover fields 0, outlook only by query. The legacy scorecard and allocation
  responses (without the new fields / query) are proven unchanged.
- The estimate months are the declared figure carried flat; a seller reads headroom against its own history. The ADR
  says "estimate", not "plan".
- `owner_ref` is empty on lines recorded before this migration: they give no seller demand. Cover starts counting from the
  first owner-scoped release after the deploy.
- The MCP and A2A agents read the STORED cover state (they wire the read-only cover repository and carry no switch of their own): the api's `COVER_ENABLED` gates the job and the REST read, so after a switch is turned off again the agents keep showing the last assessment until the table is emptied. The three scorecard fields reach both DTOs and the MCP registry golden.
- The projector and the report need the analytics database migration `0003`.
- Pins that go stale: the asyncapi description of the analytics channel (types and projector list); warehouse-docs and
  ecosystem copies of the specs; the MCP and A2A scorecard DTOs gain the three fields (done here).

## Not in this change

- Acting on the grade (ADR 0005 A4 is deliberate); a node-topology per-month capacity plan; a capacity decision event.
- The multi-owner clobbering of `listing_availability` (F6 advisory): a separate fix PR with its own test.
