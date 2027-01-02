# 29. An inbound plan names known items in whole cases

## Status

Accepted (2027-01-02). Amends [ADR 0002](./0002-aggregates-and-invariants.md) and [ADR 0003](./0003-consumed-contracts-and-local-read-models.md).

## Context

`createInboundPlan` accepted a catalogue item nobody had created and a `CASE_PACKED` quantity that was not a whole
number of cases. The seller found out only when a carton was refused, after the plan was confirmed. The REST
description already promised whole cases.

## Decision

1. `createInboundPlan` refuses a line whose `catalogItemId` is not in the local catalogue copy:
   `422 unknown-catalog-item`.
2. For `CASE_PACKED`, each line's `gtin` must be an ACTIVE `CASE` level of its item in `CatalogPackagingView` and
   `qtyEaches` a multiple of its `unitsPerPack`: `422 case-qty-mismatches-gtin`.
3. The copy is `catalog_item_view`, fed by offer-availability's `CatalogItemCreated` (catalog consumer, same topic and
   group) and by `CatalogItemPackagingDeclared`, `CatalogItemPackLevelRetired` and `ListingAvailabilityChanged`, which
   also prove an item exists. Migration `0014` seeds it from the pack-level and listing-availability copies.
4. No call to offer-availability. Both refusals are RETRYABLE (ADR 0018): never stored under the `Idempotency-Key`.

## Consequences

- An item or case level that exists but has not been replicated yet is refused the same way. The caller retries; the
  same `Idempotency-Key` executes again once the event has arrived.
- An item created before this change, with no pack level and no listing availability seen here, is unknown: its
  `CatalogItemCreated` was already committed past. Recovery: stop the api, reset the `CATALOG_CONSUMER_GROUP` offsets
  of `retailnetwork.offer-availability.events` to earliest, start it (the inbox skips events already applied). Only
  events the topic still retains can be recovered this way.
- A discontinued item stays known: `CatalogItemDiscontinued` is not consumed.
- Plans that already exist are not re-checked, and confirmation does not check again.
