# ADR 0022: Placement availability is per owner

## Status

Accepted (2026-12-04). Amends [ADR 0012](./0012-the-placement-advisory.md) (the availability half of the demand view).
Follows [ADR 0021](./0021-capacity-outlook-and-days-of-supply.md), whose design (F31, evidence 5) named the defect and
recommended this separate fix (open question Q3). Implemented on `develop` (status updated 2026-12-18 from Proposed; see commit eefb07c).

## Context

`listing_availability` keeps the latest `ListingAvailabilityChanged` per (item, node) and the placement advisory
(`demand-heat-v1` and `demand-forecast-v1`) credits a node with that row's `availableQty`. offer-availability keys its
listings by (item, node, ownerRef): an operator-owned listing and one listing per owning seller can sit on one (item,
node). Here the second owner's event overwrote the first one's, so the advisory read the LAST writer's number instead of
the node's stock: an undercount (and a different number depending on event order).

Reproduced on develop `3f0e6d0` before the fix (`placement_owner_test.go`): fc-a declares 30 (operator) and a seller adds
10; the node's availability evidence is 10, not 40, and the region target stays 20 instead of 10.

## Decision

- The row is keyed by (item, node, owner), owner `''` being operator stock (migration `0009_listing_availability_owner`:
  `owner_ref TEXT NOT NULL DEFAULT ''`, primary key widened; existing rows become the operator's).
- `ApplyListingAvailabilityChanged` stores the event's `ownerRef` on the row (an owner that is not a valid owner reference is
  refused as invalid, like any other bad value of the event).
- `ListingView.Availability(item)` returns one row per node and owner; the advisory sums the rows of a node.
- Nothing else changes: the formula, the evidence fields, the REST and event contracts. For an item whose nodes carry one
  owner each, the numbers are the same as before; the numbers move only where two owners share a node, which is the point.

## Consequences

- Advisory numbers (`NodeAvailabilityUnits`, the region target) change for items with two or more owners on one node: they
  go up in availability and down in suggested units, toward the truth.
- Pre-migration rows keep the owner `''` and are replaced by the next event of their listing under its real owner; until
  then a node may count a stale operator row next to the owner's fresh one (at most one event cycle).
- The `seller_stock_view` of ADR 0021 is unchanged: it stays the seller's own, known-seller stock for days of supply.
