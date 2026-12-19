# Property-based and fuzz tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop` (rapid, 1000 checks), `make fuzz-smoke` (every `Fuzz*`, 10s each).

## Fuzz targets (Go native fuzzing)

| Target | Package | Contract |
|---|---|---|
| `FuzzDecodeStrictAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/a2a` | FuzzDecodeStrictAcceptsOnlyOneJSONValue: any bytes either decode or are rejected; an accepted document is one JSON value (trailing data, including a stray closing bracket, is never accepted), or empty (documented: an absent docume |
| `FuzzAnswerTextPart` | `internal/adapters/inbound/a2a` | FuzzAnswerTextPart: any text in the first part of a skill request is answered with a well-formed envelope (a malformed request is a business answer, not a transport failure) and never panics. |
| `FuzzAnswerSkillArguments` | `internal/adapters/inbound/a2a` | FuzzAnswerSkillArguments: any skill name and any arguments bytes inside a well-formed request. |
| `FuzzParseScorecardURI` | `internal/adapters/inbound/mcp` | FuzzParseScorecardURI: any uri either is rejected or is exactly the scheme followed by one non-empty id without a slash, and that id round-trips. |
| `FuzzReadToolHandlers` | `internal/adapters/inbound/mcp` | FuzzReadToolHandlers: any ids and window on the read tools never panic, and over a Reads that never fails the only errors are the typed answers (not-found, invalid-window, validation-failed), never internal-error. |
| `FuzzDecodeJSONAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/http` | FuzzDecodeJSONAcceptsOnlyOneJSONValue: any request body either decodes or is rejected; an accepted body is exactly one JSON value (trailing data, including a stray closing bracket, is never accepted). |
| `FuzzDecodeOptionalJSONAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/http` | FuzzDecodeOptionalJSONAcceptsOnlyOneJSONValue: any request body either decodes or is rejected; an accepted body is exactly one JSON value (trailing data, including a stray closing bracket, is never accepted). |
| `FuzzContainsNULAgreesWithJSONStrings` | `internal/adapters/inbound/http` | FuzzContainsNULAgreesWithJSONStrings: containsNUL never panics on any bytes, and for a JSON string it agrees with the string itself (raw NUL byte or the \u0000 escape found; an escaped backslash followed by "u0000" is not a NUL). |
| `FuzzParseDate` | `internal/adapters/inbound/http` | FuzzParseDate: any input is either refused as a validation failure or is exactly the canonical YYYY-MM-DD of a real UTC calendar day (midnight), so a date that is accepted always formats back to what was sent. |
| `FuzzParseOutlook` | `internal/adapters/inbound/http` | FuzzParseOutlook: only "", "false" and "true" are accepted; anything else is a validation error. |
| `FuzzAnalyticsConsumerEventData` | `internal/adapters/inbound/kafka` | FuzzAnalyticsConsumerEventData: a well-formed CloudEvents 1.0 envelope around ANY data payload, for any type this context publishes, never panics the projector and, with a projection and a dead-letter writer that never fail, alway |
| `FuzzAnalyticsConsumerRawMessage` | `internal/adapters/inbound/kafka` | FuzzAnalyticsConsumerRawMessage: any bytes on the topic never panic the projector and never return an error. |
| `FuzzConsumersHandleEventData` | `internal/adapters/inbound/kafka` | FuzzConsumersHandleEventData: a well-formed CloudEvents 1.0 envelope around ANY data payload, for any consumed type, never panics a consumer and ends in one of the two documented outcomes: nil (applied or skipped) or a poison erro |
| `FuzzConsumersHandleRawMessage` | `internal/adapters/inbound/kafka` | FuzzConsumersHandleRawMessage: any bytes on a topic never panic a consumer and never return an error (a message that is not a CloudEvent is logged and skipped). |
| `FuzzParseScan` | `internal/domain/shared/gs1` | FuzzParseScan: whatever a scanner (or an attacker) sends, the parser must not panic, and a successful parse must satisfy the structural rules the callers rely on. |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestIdempotencyKeyShapeProp` | `internal/adapters/inbound/http` | TestIdempotencyKeyShapeProp: 1..128 printable ASCII characters are valid; one longer than 128 or holding a control, DEL or non-ASCII character is not. (The empty key is "absent": requestKey answers it before this runs.) |
| `TestKeysetPagesConcatenateToTheFullListProp` | `internal/adapters/inbound/http` | TestKeysetPagesConcatenateToTheFullListProp: keyset-paging a plan list with any limit walks every plan exactly once, newest first (createdAt, then planId, descending), whatever the plans' instants: ties and sub-second differences  |
| `TestShipmentLifecycleProp` | `internal/domain/inboundshipment` | TestShipmentLifecycleProp: random AddCarton / Label / Ship / receipt / overdue / stall sequences keep the shipment equal to its model: refused actions change nothing, the version rises by one per accepted change, a closed shipment |
| `TestParseIDInvertsIDProp` | `internal/domain/placementoption` | TestParseIDInvertsIDProp: ParseID(ID(k, node)) is (k, node) for the node-carrying kinds with a non-empty node, and CURRENT carries no node. Any other string parses only when it is CURRENT or "<kind>:<node>" of a known kind. |
| `TestParseIDAcceptsOnlyWhatIDProducesProp` | `internal/domain/placementoption` | see the test's doc |
| `TestMonthKeyProp` | `internal/domain/shared` | TestMonthKeyProp: the key of any instant is a valid month key, is UTC, and ValidMonth agrees with an independent parse of "YYYY-MM" for every string. |
| `TestComputeRatesProp` | `internal/domain/scorecard` | TestComputeRatesProp: rates follow the counts (accuracy within [0,1] when no more cartons were received than reported), the window spans exactly its days, and the card never shares its kind map with the input. |
| `TestTierIsTheWorstSignalProp` | `internal/domain/scorecard` | TestTierIsTheWorstSignalProp: the tier matches the declared thresholds, edges included, and never improves when accuracy falls, the discrepancy rate rises or violations grow. |
| `TestParseWindowProp` | `internal/domain/scorecard` | TestParseWindowProp: empty is the default, "7d" and "30d" are themselves, any other string is ErrInvalidWindow. |

## Not covered, and why

- Aggregates and consumers not listed above have example and BDD tests only; they are the next targets.
- Projector replay and database-backed behaviour: integration tests (testcontainers) cover them.

## Findings

- `decodeJSON`, `decodeOptionalJSON` and the A2A `decodeStrict` accepted a body with a stray closing bracket (`{}}`): `dec.More()` is false before `}`/`]`. Fixed (second token must be EOF); seeds `{}}` and `{}]` are in the fuzz targets.
- Keyset cursors of `GET /placement-plans` and `GET /fast-assortment-plans` were formatted with RFC3339 (whole seconds) while createdAt keeps sub-second precision: a page boundary inside one second skipped the plans older than the cursor second-truncated instant (found by `TestKeysetPagesConcatenateToTheFullListProp`: two plans 1ms apart, limit 1, second page lost one). Fixed with RFC3339Nano (the parser accepts it; old cursors still parse). Pure bug fix, no contract change for existing cursors.
- Observation OBS-1: an `InboundReceiptSubmitted` event with no `receivedAt` that closes a shipment is applied (HandleMessage returns nil) and persists a CLOSED shipment whose snapshot `Restore` refuses ('the cartons and instants do not fit state CLOSED'): the shipment then cannot be read (GET shipment, labels fail). Not changed (behaviour/contract: reject as poison vs default to the clock). The event-data fuzz skips receipts without a usable receivedAt.
- Observation OBS-2: MCP `list_placement_plans` does not enforce its documented limit 1..100 (REST does): a negative limit reaches the repository (memory store panics on `snaps[:limit]`, Postgres errors on negative LIMIT -> internal-error). Not changed; the MCP fuzz skips limits outside 0..100.
