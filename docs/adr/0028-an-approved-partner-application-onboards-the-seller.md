# ADR 0028: An approved partner application onboards the seller

## Status

Accepted (2026-12-27). Amends [ADR 0003](./0003-consumed-contracts-and-local-read-models.md) (a fifth consumer and
consumer group variable).

## Context

A seller account could only be created by the manager-only `onboardSeller` endpoint. The retail network now has a
`partner-onboarding` context in which a company applies and a network partner manager approves. The approval must
result in a seller account without any synchronous call between the two contexts.

## Decision

1. `cmd/api` starts a fifth consumer on `retailnetwork.partner-onboarding.events` (group from the mandatory variable
   `APPLICATION_CONSUMER_GROUP`; chart value `config.applicationConsumerGroup`, default
   `seller-inbound-application` so existing deployment values keep rendering).
2. It acts on `com.retailnetwork.partner.partner-onboarding.partnerapplication.PartnerApplicationApproved` only; the
   topic's other types are ignored. Fields relied on: `partnerId`, `legalName`, `lanes` (restated in
   `apis/asyncapi.yaml`).
3. Policy `OnboardSellerOnApproval`: when `lanes` has `SELLER`, onboard the seller with `sellerId` = `partnerId` and
   `name` = `legalName`, publishing `SellerOnboarded` exactly as the REST command does. Without that lane nothing
   happens.
4. An account that already exists (created by hand, or by an earlier approval) is left unchanged, whatever its name
   or state; a WARN is logged and the event counts as processed. It is not dead-lettered.
5. The inbox claim, the account and the outbox row commit in one transaction. Two writers racing for one new account
   are settled by the primary key: the loser's unit re-runs, finds the account and takes rule 4.
6. Invalid data (empty `lanes`, a `partnerId` or `legalName` the seller aggregate refuses) is dead-lettered at once
   to `retailnetwork.partner-onboarding.events.dlq`, like the other consumers.
7. The producer may be deployed later than this service, and a `kafka-go` group that joins before its topic exists is
   never handed a partition. This consumer therefore joins only once the topic has a leader, polling the broker
   metadata with a capped backoff and no upper bound. The service serves REST and stays ready meanwhile.
8. `onboardSeller` stays as it is.

## Consequences

- A seller can appear without an `onboardSeller` call; `SellerOnboarded` does not say which path created it.
- A deployment that does not set `APPLICATION_CONSUMER_GROUP` does not boot; the chart always sets it.
- The other four consumers still join at boot (fleet gap row 45 stays open for them).
- A producer change that drops one of the three fields fails in the dead-letter topic, not silently.
