---
id: index
title: Architecture decision records
sidebar_label: ADR index
slug: /
sidebar_position: 0
---

# Architecture decision records

The decisions of `seller-inbound`, in the order they were taken. The ADR bodies
are immutable; a changed decision gets a new ADR that supersedes the old one.
The *Status* column is copied from each ADR's own `## Status` section.

| ADR | Title | Status |
| --- | --- | --- |
| [0001](./0001-seller-inbound-bounded-context.md) | Seller Inbound is a bounded context of the retail network | Accepted (bootstrap) |
| [0002](./0002-aggregates-and-invariants.md) | SellerAccount, InboundPlan and InboundShipment: aggregates, invariants and the assumptions the model left open | Accepted (2026-10-24) |
| [0003](./0003-consumed-contracts-and-local-read-models.md) | Consumed contracts and local read models | Accepted (2026-10-24); amended by ADR 0016 and 0028 |
| [0004](./0004-cloudevents-envelope-and-type-catalogue.md) | CloudEvents envelope and type catalogue | Accepted (2026-10-24) |
| [0005](./0005-seller-compliance-scorecard.md) | Seller compliance scorecard (informational) | Accepted (2026-10-24) |
| [0006](./0006-read-only-mcp-server.md) | A read-only MCP server | Accepted (2026-10-25) |
| [0007](./0007-console-web-remote.md) | A web console remote | Accepted (2026-10-25) |
| [0008](./0008-fleet-observability-standard.md) | Adopt the fleet observability standard (logs, metrics, traces) | Accepted (2026-10-26) |
| [0009](./0009-a2a-inbound-adapter.md) | A2A inbound adapter | Accepted (2026-10-30) |
| [0010](./0010-fleet-rest-api-guideline.md) | Adopt the fleet REST API guideline | Accepted (2026-11-01) |
| [0011](./0011-agent-authority-levels-and-complete-mcp-surface.md) | Agent authority levels and complete MCP surface | Accepted (2026-11-02) |
| [0012](./0012-the-placement-advisory.md) | the placement advisory (PlacementPlan, DemandHeatView) | Accepted (2026-11-06); amended by ADR 0016 |
| [0013](./0013-seller-status-is-an-integration-fact.md) | Seller status is an integration fact | Accepted (2026-11-08) |
| [0014](./0014-received-stock-is-published-per-item.md) | Received stock is published per item | Accepted (2026-11-09) |
| [0015](./0015-inbound-capacity-allocation.md) | Inbound capacity allocation and placement options | Accepted (2026-11-14) |
| [0016](./0016-start-the-order-sourcing-consumer.md) | Start the order-sourcing consumer | Accepted (2026-11-14) |
| [0017](./0017-analytics-read-side.md) | Analytics read side (projector and reports) | Accepted (2026-11-17) |
| [0018](./0018-every-problem-type-has-a-replay-class.md) | Every problem type has a replay class; a retryable refusal is not stored | Accepted (2026-11-20) |
| [0019](./0019-demand-forecast-and-the-event-calendar.md) | Demand forecast and the event calendar | Accepted (2026-12-04); amends 0012 and 0017 |
| [0020](./0020-fast-node-assortment-advisory.md) | Fast-node assortment advisory | Accepted (2026-12-04); builds on 0012 and 0019 |
| [0021](./0021-capacity-outlook-and-days-of-supply.md) | Capacity outlook and days of supply | Accepted (2026-12-04); amends 0005 and 0015 |
| [0022](./0022-placement-availability-is-per-owner.md) | Placement availability is per owner | Accepted (2026-12-04); amends 0012 |
| [0023](./0023-placement-options-on-an-inbound-plan.md) | Placement options on an inbound plan | Accepted (2026-12-04); amends 0015, supersedes the manual linkage of 0012 for plans |
| [0024](./0024-reserve-nodes-are-not-placement-targets.md) | Reserve nodes are not placement targets | Accepted (2026-12-04); amends 0012, 0015 and 0023 candidate rules |
| [0025](./0025-an-overdue-in-transit-shipment-is-flagged.md) | An overdue in-transit shipment is flagged | Accepted (2026-12-13); amends 0002 and 0004; amended by 0026 |
| [0026](./0026-a-stalled-partial-receipt-is-flagged.md) | A stalled partial receipt is flagged | Accepted (2026-12-17); amends 0002, 0004 and 0025 |
| [0027](./0027-fleet-observability-standard-v2.md) | Fleet observability standard v2 | Accepted (2026-12-25); extends 0008 |
| [0028](./0028-an-approved-partner-application-onboards-the-seller.md) | An approved partner application onboards the seller | Accepted (2026-12-27); amends 0003 |
| [0029](./0029-a-plan-names-known-items-in-whole-cases.md) | An inbound plan names known items in whole cases | Accepted (2027-01-02); amends 0002 and 0003 |
