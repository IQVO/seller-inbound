# ADR 0024: Reserve nodes are not placement targets

## Status

Accepted (2026-12-04). Amends [ADR 0012](./0012-the-placement-advisory.md) (the candidate rule),
[ADR 0015](./0015-inbound-capacity-allocation.md) (the `capacity-split-v1` recipients) and
[ADR 0023](./0023-placement-options-on-an-inbound-plan.md) (`BEST_SINGLE` candidates), which inherit the rule. Design:
campaign row F29a (seller-inbound exclusion), `design-n1.md` section "F29 Reserve node role and promise against reserve
stock". The design named no ADR number for this repo: 0024 is the next free one on develop `803ba91` (F30 took 0023). Implemented on `develop` (status updated 2026-12-18 from Proposed; see commit a68ec40).

## Context

node-topology ADR 0022 (merged, `299fcd0`) adds the subtype `RESERVE` to the FULFILLMENT_CENTER subtypes, fixed at
registration and carried by `NodeRegistered.subtype`. A reserve building holds stock behind the forward nodes; it is not
where a seller's forward inbound belongs. Design evidence 10: seller-inbound counts every ACTIVE vendor FC as a
placement target (`Node.IsPlacementCandidate`) and as a NETWORK_SPLIT recipient (`RegionFulfillmentCenters`), and its node
view stores no subtype, so a RESERVE FC would receive forward-placement advice.

## Decision

1. **Store the subtype.** `NodeInboundView` gains `subtype` (`TEXT NOT NULL DEFAULT ''`, OLTP migration 0010). The
   `NodeRegistered` consumer decodes the optional `subtype` tolerantly: the value is kept as sent, an absent one is `''`,
   an unknown one is carried and ignored; only `RESERVE` is acted on. A re-registration without a subtype keeps the one
   held (the subtype is fixed at registration).
2. **Exclude RESERVE.** `IsPlacementCandidate` and `RegionFulfillmentCenters` exclude a node whose subtype is exactly
   `RESERVE` (the design: "`IsPlacementCandidate` and `RegionFulfillmentCenters` exclude RESERVE (F6, F27, F30 inherit).
   '' is not RESERVE."). Consequences, all through those two reads: the F6 placement advisory and the F27 fast-assortment
   advisory (`IsPlacementCandidate`), the F30 `BEST_SINGLE` option and the placement advice it is judged against
   (`VendorFulfillmentCenters`), and the `capacity-split-v1` recipients of a NETWORK_SPLIT plan and its
   `OPTIMIZED_SPLIT` option (`RegionFulfillmentCenters`).
3. **What does not change.** The design says nothing about making a reserve node an invalid explicit destination, nor
   a valid "first-mile" one: `CanReceive` is untouched, so a seller that names a RESERVE FC as the destination of a plan
   still gets the plan checked as for any FC (capacity and limits). The exclusion is a candidate-list rule, as written.
   A network-split to an INBOUND_CROSS_DOCK in a region whose only FC is RESERVE is `network-split-unavailable` (the
   existing 409).
4. **No switch.** The behaviour removes a node from a candidate list for a subtype that no node has registered yet, so
   with no RESERVE node every read returns what it returned before (legacy-unchanged tests: the placement golden, the
   20/60 redistribution golden and the option list are asserted with a RESERVE node added and, as before, without it). A
   switch would only keep a reserve building in forward advice, which is never wanted.
5. **Spec.** `apis/asyncapi.yaml` `NodeRegisteredIn` lists the optional `subtype` this context reads. seller-inbound keeps
   no copy of node-topology's spec files: its pin of node-topology is that consumed-schema subset (the repo has no
   `pinned_commit`), refreshed here against node-topology `299fcd0`.

## Consequences

- A RESERVE node registered before this ships in an environment would be counted as a placement target. Roll this out
  before any RESERVE registration (the campaign ledger says so).
- Nodes registered before migration 0010 read `subtype = ''` until a `NodeRegistered` is replayed; none of them is RESERVE.
- Follow-ups outside this repo: delivery-promise, order-sourcing and vendor-connectivity (F29b).
