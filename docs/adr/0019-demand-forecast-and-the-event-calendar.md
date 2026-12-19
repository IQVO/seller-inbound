# ADR 0019: Demand forecast and the event calendar

## Status

Accepted (2026-12-04). Amends [ADR 0012](./0012-the-placement-advisory.md) (the basis of a placement plan is now a
parameter, not a constant) and [ADR 0017](./0017-analytics-read-side.md) (a fourth projected event type, and two
extra facts the projector keeps for the hit rate). Design: campaign row F28, `design-n1.md`. Implemented on `develop` (status updated 2026-12-18 from Proposed; see commit 3d6b1b6).

## Context

The placement advisory (ADR 0012) looks backwards: `demand-heat-v1` sizes a region's target from the units released in
the last 28 days. Nothing in the network looks forward, and nothing measures how good a number is. Holidays and deal
events make the past a bad guide to the next weeks, and the planner knows when they are.

Facts (seller-inbound at develop `b561b78`): `demand_heat_lines` keeps `released_at` and is never pruned (the only
retention loop purges Idempotency-Key rows), so weekly history exists from migration 0004 on. The region of a demand
line is resolved through `node_inbound_views.region_id`. The demand fact carries no PII (ids, items, nodes,
quantities). The analytics projector reads ONLY this context's own two topics (ADR 0017), so the accuracy of a
forecast needs its own analytics-only fact.

## Decision

1. **A forecast read model, not an aggregate.** `demand_forecast_view(method, catalog_item_id, region_id, week_start,
   forecast_units, calendar_revision, computed_at)`, one row per (method, item, region, ISO week). The planner's
   input is one small aggregate, `DemandCalendarEntry` (`demand_calendar_entries`): kind `HOLIDAY|DEAL_EVENT|OTHER`,
   optional `regionId` (empty = every region), `startDate`..`endDate` (UTC dates, at most 31 days), `liftBps`
   1..100000 (10000 = no effect), state `ACTIVE|RETIRED`, `revision`. Entries are retired, never deleted. No calendar
   event is published: it is the planner's own input, read in the same database.
2. **Method `seasonal-calendar-v1`** (a changed formula is a new method string; old rows are kept).
   - Weeks are ISO weeks, Monday 00:00 UTC. `base(item, region)` is the mean weekly released units over the last
     8 COMPLETE weeks (a complete week without a release counts as 0), leaving out every week that overlaps an ACTIVE
     entry whose `liftBps` is not 10000 for that region. At least 4 weeks must remain, otherwise NO row is written (no
     forecast is a fact, as in ADR 0012).
   - `forecast(w) = round(base x P)`, `P` = the product of `liftBps/10000` of the ACTIVE entries overlapping week `w`
     for the region, capped at 10x. Integer arithmetic only: the running product is kept in basis points (each step
     rounded half up), the final quotient is rounded half up. An entry overlaps a week when `startDate <= week_start+6d`
     and `endDate >= week_start`.
   - Horizon 13 weeks (covers `coverDays` 90). Lifts are DECLARED in v1; learning them from past occurrences is v2.
     Weather is not a covariate in v1.
   - `calendar_revision` on a row is the sum of the revisions of every calendar entry when the row was computed (it
     only grows).
3. **Frozen rows, lead of one week.** A refresh writes only weeks AFTER the current week and never rewrites a row whose
   `week_start` is at or before the current week. The row scored for week `w` is therefore the forecast made in week
   `w-1`. This lead is stated on the report.
4. **Accuracy is a fact.** A weekly pass scores every complete week that has forecast rows and no score yet:
   `demand_forecast_scores(method, region_id, week_start, forecast_units, actual_units, abs_error_units, item_count,
   scored_at)`; WAPE = `sum|forecast - actual| / sum(actual)` per (method, region, week), an item with actual demand
   and no forecast counts forecast 0, null when `sum(actual) = 0`. The score and its event are written in ONE
   transaction; the score id `<method>:<regionId>:<weekStart>` is deterministic, so scoring twice yields one row and
   one event.
5. **Event `DemandForecastScored`**, analytics only: type
   `com.retailnetwork.partner.seller-inbound.demandforecast.DemandForecastScored`, topic
   `retailnetwork.seller-inbound.analytics`, dataschema `urn:retailnetwork:seller-inbound:analytics:DemandForecastScored:v1`,
   subject and key `scoreId`, data `method, regionId, weekStart, forecastUnits, actualUnits, absErrorUnits, itemCount,
   scoredAt`. No PII, no money. The subject is a score id, not an aggregate id: ADR 0017 dead-letters only a subject
   that is not the aggregate id of the projected types, and a score is its own aggregate-less fact whose id is the
   subject by construction (inferred acceptable). Like `InboundPlanConfirmed` it keeps an `x-no-consumer-reason`: the
   own projector does not count as a consumer.
6. **Placement basis is a parameter.** `POST /placement-plans` takes an optional `basis` (`demand-heat-v1` default |
   `demand-forecast-v1`); `PLACEMENT_BASIS_DEFAULT` sets the default. `demand-forecast-v1` is the ADR 0012 formula with
   `regionDemandUnits` replaced by the forecast over the cover horizon (each week's units by the days of the horizon in
   that week, over 7, rounded up; a week with no row after the last one carries the last known value). The plan's
   `windowDays` is then the cover horizon. An item with no forecast row falls back to `demand-heat-v1`, and the plan
   records the basis it really used.
7. **Projector.** The existing analytics group projects `DemandForecastScored` into `forecast_scores`, stores the
   receiving `node_id` on `shipment_receipts` and the nodes of each advisory in `placement_advisory_nodes` (from the
   `suggestions` array it already receives). A new group replays from earliest, so history rebuilds.
   `GET /reports/forecast-accuracy?from=&to=` on `si-reports` answers per UTC week and region `forecast_units,
   actual_units, wape, items`, and per week `placement_advisories_with_suggestions, placement_hits, placement_hit_rate`
   (a hit: within 28 days after a non-empty advisory, an `InboundShipmentReceived` of the same seller with a received
   line of the same item at a node the advisory named).
8. **Routes (additive).** `POST /demand-calendar-entries`, `GET /demand-calendar-entries?regionId=&state=`,
   `POST /demand-calendar-entries/{entryId}/retirements`, `GET /demand-forecasts?catalogItemId=&regionId=&from=&to=`
   (`catalogItemId` is required; at most 26 weeks per query, so bounded by 26 weeks x regions). Writes sit behind Idempotency-Key. No new problem type: validation is
   `validation-failed`, a missing entry `not-found`, a second retirement `illegal-transition`.

## Opt-in

`FORECAST_ENABLED` (default `false`): no refresh/scoring loop; routes exist and answer empty.
`PLACEMENT_BASIS_DEFAULT` (default `demand-heat-v1`). A plan computed with neither switch is byte-identical to
today's (the golden of ADR 0012: 140 units over 28 days, cover 14, availability 40 and 0 gives 30 and 0).

## Consequences

- Two migrations: OLTP `0006_demand_forecast`, analytics `0002_forecast_scores`.
- The refresh is one pass per UTC day (idempotent), run by `cmd/api` behind `FORECAST_ENABLED`. It adds no pod.
- Nothing consumes the forecast but the placement basis in this change; F27 and F30 read `demand_forecast_view`
  (same database, no event hop).
- Pins that go stale: warehouse-docs pinned openapi and `network/model/model.yaml`; ecosystem copy of the asyncapi and
  the operation folders. Followed up outside this repository.
