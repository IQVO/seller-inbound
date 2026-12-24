# ADR 0023: Placement options on an inbound plan

## Status

Accepted (2026-12-04). Amends [ADR 0015](./0015-inbound-capacity-allocation.md) (the destination of a DRAFT plan may
change through the placement confirmation) and supersedes, for the inbound-plan flow only, the "linkage is manual" row of
[ADR 0012](./0012-the-placement-advisory.md). Builds on [ADR 0019](./0019-demand-forecast-and-the-event-calendar.md) (the
basis) and [ADR 0017](./0017-analytics-read-side.md) (the projector). Design: campaign row F30, `design-n1.md`. The design
named ADR 0020; 0023 was the next free number on develop `2e7d80c` (0019 to 0022 are taken). Implemented on `develop` (status updated 2026-12-18 from Proposed; see commit efbf810).

## Context

A plan has ONE seller-chosen destination and an option, `SELLER_SPLIT` (default) or `NETWORK_SPLIT` (ADR 0015). The
split already exists: `capacity-split-v1` redistributes the lines of an INBOUND_CROSS_DOCK plan over at most three
fulfilment centres of its region. What is missing is the OFFER: nothing shows the seller, before it confirms, what the other
placements would be worth, and `PlacementPlan.ACCEPTED` drives nothing (ADR 0012).

Facts (seller-inbound at develop `2e7d80c`):

- The plan row already holds `destination_node_id`, `placement_option`, `redistribution`, `split_limit_known`,
  `placement_fee_basis` (a recorded dm3 basis, not a charge) and `capacity_enforced`. No OLTP migration is needed. The
  repository's UPDATE carries only the lifecycle columns ("immutable after create"): this ADR widens it.
- Capacity bookkeeping is transactional, not an aggregate: create reserves at the destination in the plan's creation month,
  cancel releases the same, confirm keeps it.
- The advice an option is judged against is `buildSuggestions` per item (ADR 0012), on `demand-heat-v1` or, with F28,
  `demand-forecast-v1`.
- No money is published: no new field, route or text of this change uses the word "fee".

## Decision

### 1. Generate

`GET /inbound-plans/{planId}/placement-options` (DRAFT only; any other state is 409 `illegal-transition`) answers 1 to 3
options ordered by `forecastCoverageBps` descending (an option without coverage last), then `optionId`:

| kind | what it is | `optionId` |
| --- | --- | --- |
| `CURRENT` | the plan as created (`current: true`) | `CURRENT` |
| `BEST_SINGLE` | one ACTIVE vendor FC that can receive and passes the capacity check for the plan's volume; the highest coverage, then the lowest node id. Omitted unless its coverage is STRICTLY higher than `CURRENT`'s | `BEST_SINGLE:<nodeId>` |
| `OPTIMIZED_SPLIT` | `NETWORK_SPLIT` (`capacity-split-v1`) at the ACTIVE INBOUND_CROSS_DOCK that can receive, has an ACTIVE FC in its region and passes the capacity check, with the highest coverage, then the lowest node id. Omitted when none qualifies or it is the plan's own current split | `OPTIMIZED_SPLIT:<crossDockNodeId>` |

Each option carries `kind`, `placementOption`, `destinationNodeId`, `recipientNodeIds[]`, `effortBand`,
`forecastCoverageBps` (omitted when no item has a suggestion), `coveredRegions[]`, `capacityEnforced`, `current`.

Effort band (ordinal labels, no money): `LOW` = one receiving node, `MEDIUM` = two or three, `HIGH` = four or more. HIGH is
RESERVED: `NetworkSplitMaxNodes = 3` makes it unreachable and no option uses it now (a seller multi-destination option
would need several plans per confirmation: not built). The seller prepares ONE shipment in every option; the band is how many
buildings handle it.

`forecastCoverageBps` (0..10000, integer, rounded down) = sum over the plan's items and nodes of `min(allocatedUnits,
suggestedUnits)` / sum of `suggestedUnits`, `suggestedUnits` from `buildSuggestions` for `coverDays` 14 under the basis
(`demand-forecast-v1` when F28's default says so and the item has a forecast, else `demand-heat-v1`; `basis` in the response
is the forecast one when any item used it). `allocatedUnits` is the line quantity at the node: the whole line at the
destination of a single option, the `redistribution` shares of a split. An item with no suggestion counts in neither term.
With no suggestion at all the coverage is omitted and the options differ only by band (BEST_SINGLE is then never offered:
it needs a strictly higher coverage). A region is covered when some suggestion of it has allocated units at its node.

### 2. Confirm the choice

`POST /inbound-plans/{planId}/placement-confirmation` `{ "optionId" }` (Idempotency-Key). The route name is the plan row's
singular, a one-shot choice and not a collection; the plan family's other routes use plural nouns (`confirmations`,
`cancellations`): the inconsistency is accepted. It recomputes the options and refuses an id no longer offered
(409 `placement-option-stale`, RETRYABLE: the options move with capacity and the forecast). For an option other than the
plan's current one it RE-HOMES the DRAFT plan in ONE transaction: `Plan.ChoosePlacement(destination, placementOption,
redistribution, splitLimitKnown, feeBasis, capacityEnforced)` (DRAFT only, version +1, the ADR 0015 invariants re-checked by
`checkValues`), release of the old reservation and reserve at the new destination, both in the creation month, the capacity
re-checked (422 `inbound-capacity-exceeded` leaves the old reservation untouched: the unit of work rolls back). Choosing the
current option is a recorded no-op (200). It does NOT confirm the plan: `POST .../confirmations` stays the only door to
`CONFIRMED` and to `InboundPlanConfirmed`.

### 3. The event

`InboundPlacementConfirmed` (analytics only), type `com.retailnetwork.partner.seller-inbound.inboundplan.InboundPlacementConfirmed`,
topic `retailnetwork.seller-inbound.analytics`, subject and key `planId`. Data: `planId, sellerId, optionId, kind,
effortBand, forecastCoverageBps?, offeredKinds[], basis, rehomed, confirmedAt`. No PII, no money. It keeps an
`x-no-consumer-reason` (the in-service projector reads it, like the other analytics-topic events).

### 4. Report

The analytics projector stores it in `placement_choices` (analytics migration `0004_placement_choices`). Days of
`GET /reports/seller-inbound-performance` gain `placement_choices`, `optimized_split_choices`, `optimized_split_share`
(null without choices) and `mean_forecast_coverage_bps` (null without coverage), snake_case, additive.

### 5. Opt-in

`PLACEMENT_OPTIONS_ENABLED` (default `false`): both routes answer 404 `not-found`, nothing else changes: a plan flows as
today and a plan whose seller never calls the routes confirms identically.

## Consequences

- No OLTP migration; the plan repository UPDATE also writes destination, option, redistribution, split flag, basis and
  capacity flag. A re-homed plan keeps its `createdAt`, hence its reservation month.
- A new port method `NodeViewRepository.ActiveCrossDocks` (both twins) lists the candidates of the optimized split.
- The nothing-downstream rule stays: the choice records where the seller will send the shipment; freight and stock moves
  stay with the fleet (ADR 0015).
- MCP and A2A are unchanged (read-only plan DTOs); options as an L1 read are a later decision.
- Pins that go stale: the asyncapi description of the analytics channel; warehouse-docs and ecosystem copies of the specs.

## Not in this change

- HIGH effort (a seller multi-destination option), acting on options for confirmed plans, a node-topology signal.
