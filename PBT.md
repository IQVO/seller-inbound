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
| `TestParseIDInvertsIDProp` | `internal/domain/placementoption` | TestParseIDInvertsIDProp: ParseID(ID(k, node)) is (k, node) for the node-carrying kinds with a non-empty node, and CURRENT carries no node. Any other string parses only when it is CURRENT or "<kind>:<node>" of a known kind. |
| `TestParseIDAcceptsOnlyWhatIDProducesProp` | `internal/domain/placementoption` | see the test's doc |
| `TestMonthKeyProp` | `internal/domain/shared` | TestMonthKeyProp: the key of any instant is a valid month key, is UTC, and ValidMonth agrees with an independent parse of "YYYY-MM" for every string. |
| `TestComputeRatesProp` | `internal/domain/scorecard` | TestComputeRatesProp: rates follow the counts (accuracy within [0,1] when no more cartons were received than reported), the window spans exactly its days, and the card never shares its kind map with the input. |
| `TestTierIsTheWorstSignalProp` | `internal/domain/scorecard` | TestTierIsTheWorstSignalProp: the tier matches the declared thresholds, edges included, and never improves when accuracy falls, the discrepancy rate rises or violations grow. |
| `TestParseWindowProp` | `internal/domain/scorecard` | TestParseWindowProp: empty is the default, "7d" and "30d" are themselves, any other string is ErrInvalidWindow. |
| `TestSellerAccountModelProp` (+`Coverage`) | `internal/domain/seller` | Model-based: Suspend / Reinstate / EnsureActive with invalid reasons and repeated commands; refusals are ErrValidation, a command in effect is a silent no-op, each accepted command raises one event (version, UTC instant, subject), Restore(Snapshot) round-trips. |
| `TestDemandCalendarEntryModelProp` (+`Coverage`) | `internal/domain/demandcalendar` | Model-based: an entry from any valid input (1 or 31 days, lift 1 or 100000) reads back as declared, Retire once (second is ErrIllegalTransition, unchanged), each bound broken by one is ErrValidation, Restore round-trips. |
| `TestPlacementPlanModelProp` (+`Coverage`) | `internal/domain/placementplan` | Model-based: Compute raises one PlacementPlanSuggested equal to the model; Accept only from SUGGESTED, Supersede from SUGGESTED or ACCEPTED (keeps acceptedAt), every other command ErrIllegalTransition and unchanged; Compute past any bound is ErrValidation. |
| `TestFastAssortmentPlanModelProp` (+`Coverage`) | `internal/domain/fastassortment` | Model-based: Compute (no picks, or picks filling the volume exactly) raises one FastAssortmentSuggested equal to the model; Supersede once; 15 single-bound violations are ErrValidation. |
| `TestInboundPlanModelProp` (+`Coverage`) | `internal/domain/inboundplan` | Model-based: ChoosePlacement (seller split, network split, or one of 14 ADR 0015 rules broken), Confirm, Cancel, EnsureConfirmed; refusals answer ErrValidation / ErrIllegalTransition and change nothing, the caller's slices are copied, Confirm's event carries exactly the chosen placement, Restore round-trips. |
| `TestShipmentLifecycleProp` (+`Coverage`, upgraded) | `internal/domain/inboundshipment` | Wave-1 test upgraded: every refusal now asserts its documented sentinel (`errors.Is`: ErrInvalidSscc, ErrSsccNotUnique, ErrCartonOverweight, ErrCartonContentsMismatchPlan, ErrShipmentNotLabelled, ErrArrivalNotOverdue, ErrReceiptNotStalled, ErrValidation, ErrIllegalTransition), every event's version / UTC instant / subject / entity is checked, Label and Ship events are checked field by field, and the run is an explicit 5-80 step loop (see below). |
| `TestServiceModelProp` (+`Coverage`) | `internal/application/usecases` | Model-based over the in-memory adapters: seller / plan / shipment / receipt commands keep every plan and shipment equal to the model and the outbox equal to the model's event log; refusals (unknown id, suspended seller, illegal transition, plan quantity) publish nothing; the inbox skips an already-consumed CloudEvents id even with another payload, and an id whose first delivery was refused applies on retry; every outbox event, encoded by the real Kafka encoder, is a CloudEvents 1.0 message with the model's type, subject and key. |
| `TestSplitConservesEveryLineProp` | `internal/domain/capacity` | Split hands out every each of every line exactly once, only to candidates, never a zero share, to at most 3 nodes, in line then node-id order, never to a full node while another has room; limitKnown as documented. |
| `TestSplitIgnoresCandidateOrderProp` | `internal/domain/capacity` | Metamorphic: shuffling the candidates changes nothing. |
| `TestCheckIsMonotoneProp`, `TestLimitScalesWithTheTierProp` | `internal/domain/capacity` | Check is monotone in reserved, the edge fits, unknown limit or volume never refuses; the tier limit is the volume at GOOD, monotone in tier and volume. |
| `TestAssessFollowsTheCoverRuleProp`, `TestAssessIsMonotoneProp`, `TestShareIsAFractionProp` | `internal/domain/cover` | cover-v1: no demand = no assessment, back cover S x 28 / B to 2 decimals, FORECAST basis exactly when both 4-week figures exist, LOW agrees with the published covers; more stock never turns LOW, a higher threshold never clears it; the low share is a fraction or nil (plus the example `TestAssessForwardCoverExactlyAtTheThresholdIsNotLow` for the exact-T edge the rounded days cannot show). |
| `TestWeekStartIsTheMondayOnOrBeforeProp`, `TestProjectWithoutLiftsIsTheMeanProp`, `TestNeutralLiftChangesNothingProp`, `TestEventWeeksLeaveTheBaseProp`, `TestHasRowMeetsTheHorizonProp`, `TestScoreIgnoresOrderProp`, `TestHorizonUnitsOfAFlatForecastProp` | `internal/domain/forecast` | Week start; the projection is the rounded 8-week mean on 13 consecutive Mondays; a neutral lift is the identity, an uplift never lowers a week, an event week leaves the base; accuracy is order-independent with WAPE iff actual > 0; a flat forecast gives ceil(d x c / 7); HasRow agrees with a day-by-day oracle at any time of day. |
| `TestSelectFillsTheVolumeGreedilyProp`, `TestSelectIgnoresInputOrderProp` | `internal/domain/fastassortment` | Reference oracle of the ADR 0020 greedy step (no fitting candidate beats a pick on score/dm3, cover, id), the fill is maximal and fits, the selection is a legal plan; input order (candidates, orders, items in an order) does not matter. |
| `TestNodeReplicaReplayProp`, `TestPackLevelReplayProp` | `internal/domain/network` | Replay: folding network events gives the model replica (last status wins, RETIRED terminal, newest profile revision wins); a redelivered event changes nothing; profile arrival order does not matter; a retired pack level stays retired and carries the last declared units. |

## Model-based coverage

Every package under `internal/domain` (and the use-case service) sorted into the classes of the fleet rule
(`.claude/rules/fleet/property-and-fuzz-testing.md` section 1). Class A gets a model-based test with illegal commands,
postconditions on every return / error / event, an invariant (Restore(Snapshot) round trip where Restore exists) and a
`...PropCoverage` twin asserting every action ran, every outcome was produced and every non-initial state was reached.

| Package | Class | Why | Test |
|---|---|---|---|
| `seller` | A | SellerAccount: Onboard / Suspend / Reinstate / EnsureActive, Restore | `TestSellerAccountModelProp` |
| `demandcalendar` | A | DemandCalendarEntry: Create / Retire, Restore | `TestDemandCalendarEntryModelProp` |
| `placementplan` | A | PlacementPlan: Compute / Accept / Supersede, Restore | `TestPlacementPlanModelProp` |
| `fastassortment` | A + B | FastAssortmentPlan: Compute / Supersede, Restore; plus the pure greedy method `Select` | `TestFastAssortmentPlanModelProp`; `TestSelect...Prop` |
| `inboundplan` | A | InboundPlan: Create / ChoosePlacement / Confirm / Cancel / EnsureConfirmed, Restore | `TestInboundPlanModelProp` |
| `inboundshipment` | A | InboundShipment: AddCarton / Label / Ship / RecordReceipt / MarkArrivalOverdue / MarkReceiptStalled, Restore | `TestShipmentLifecycleProp` (wave 1, upgraded) |
| `network` | C | Local replica of network-management facts (Node lifecycle, profile revisions, pack levels): a projection folded from events, no commands of its own | `TestNodeReplicaReplayProp`, `TestPackLevelReplayProp` |
| `capacity` | B | Pure capacity rules: tier factor, limit, Check, network Split, outlook | `TestSplit...Prop`, `TestCheckIsMonotoneProp`, `TestLimitScalesWithTheTierProp` |
| `cover` | B | Pure cover-v1 days-of-supply rule | `TestAssess...Prop`, `TestShareIsAFractionProp` |
| `forecast` | B | Pure seasonal-calendar-v1 forecast, horizon and accuracy | `TestWeekStart...`, `TestProject...`, `TestNeutralLift...`, `TestEventWeeks...`, `TestScore...`, `TestHorizonUnits...Prop` |
| `placementoption` | B + D | Pure option ranking and the option-id codec | wave 1: `TestParseID...Prop` |
| `scorecard` | B | Pure rates, tier and window parsing | wave 1: `TestComputeRatesProp`, `TestTierIsTheWorstSignalProp`, `TestParseWindowProp` |
| `shared` (+`gs1`) | B + D | Value checks and month keys; GS1 parsers | wave 1: `TestMonthKeyProp`, `FuzzParseScan` |
| `application/usecases` | A (service) | The main use-case service over the in-memory adapters | `TestServiceModelProp` |

Explicit loops instead of `t.Repeat`: the inbound-shipment model and the service model use an explicit 5-80 step loop
over a weighted menu whose `advance` action runs the REAL next legal command (add a valid carton, label, ship, answer an
open carton, check the transit / receipt clock). A uniform `t.Repeat` over the wave-1 menu never reached RECEIVING at
rapid's default 100 checks (the coverage twin showed RECEIVING and the overdue / stall successes missing: half the runs
were single-shipment plans stuck in DRAFT). Each coverage test passed 200-400 consecutive runs at the default 100 checks
(`go test -run PropCoverage -count=200`), which is what gremlins runs.

Application layer and idempotency: the Idempotency-Key middleware is Postgres-only (`RequireIdempotencyKey` takes a
`pgxpool.Pool`), so its replay behaviour stays with the existing testcontainers integration tests
(`idempotency_*_integration_test.go`). Over the in-memory adapters the service's idempotency is the consumers' inbox
(CloudEvents id), which `TestServiceModelProp` covers: a consumed id is skipped whatever it carries, a refused one is
rolled back with its unit and applies on retry.

Hand mutations: every new or upgraded property was run against hand mutations of the code it specifies (through
`go test -overlay`, the tree never touched): 53 mutations, 49 killed (the drop of the 3-node cap in `capacity.Split`
only at the 1000 checks of `make prop`; the forecast event-week skip only after `TestEventWeeksLeaveTheBaseProp` was
added for it). The four that lived are equivalent: `choose_placement.go` dropping `if len(pl.Redistribution) == 0 { next.Redistribution =
nil }` (`append(nil, empty...)` is already nil); `stall.go` "receipt clock has not started" (a RECEIVING shipment always
has a lastReceiptAt, only a corrupt snapshot could reach it); the `splitKnown` id tie-break and the `better` cover branch
in `fastassortment/method.go` (candidates are iterated already sorted by units then id, so a later candidate never has a
higher cover and ties resolve the same way; MaxCandidateItems = 200 is never exceeded by the generator).

## Not covered, and why

- Aggregates and consumers not listed above have example and BDD tests only.
- Projector replay and database-backed behaviour: integration tests (testcontainers) cover them.
- The Idempotency-Key middleware (Postgres-only): integration tests cover it, see "Model-based coverage".
- `forecast.HasRow` with a horizon of 0 days answers true for the current week (the window `[from, from)` is empty); every caller passes a cover horizon of at least one day, so the property draws 1..30.

## Findings

- `decodeJSON`, `decodeOptionalJSON` and the A2A `decodeStrict` accepted a body with a stray closing bracket (`{}}`): `dec.More()` is false before `}`/`]`. Fixed (second token must be EOF); seeds `{}}` and `{}]` are in the fuzz targets.
- Keyset cursors of `GET /placement-plans` and `GET /fast-assortment-plans` were formatted with RFC3339 (whole seconds) while createdAt keeps sub-second precision: a page boundary inside one second skipped the plans older than the cursor second-truncated instant (found by `TestKeysetPagesConcatenateToTheFullListProp`: two plans 1ms apart, limit 1, second page lost one). Fixed with RFC3339Nano (the parser accepts it; old cursors still parse). Pure bug fix, no contract change for existing cursors.
- Observation OBS-1: an `InboundReceiptSubmitted` event with no `receivedAt` that closes a shipment is applied (HandleMessage returns nil) and persists a CLOSED shipment whose snapshot `Restore` refuses ('the cartons and instants do not fit state CLOSED'): the shipment then cannot be read (GET shipment, labels fail). Not changed (behaviour/contract: reject as poison vs default to the clock). The event-data fuzz skips receipts without a usable receivedAt.
- Observation OBS-2: MCP `list_placement_plans` does not enforce its documented limit 1..100 (REST does): a negative limit reaches the repository (memory store panics on `snaps[:limit]`, Postgres errors on negative LIMIT -> internal-error). Not changed; the MCP fuzz skips limits outside 0..100.
- Observation OBS-3 (wave 2, found while writing `TestSelectFillsTheVolumeGreedilyProp`): `fastassortment.Select` picks a candidate whose cover units are 0 (WindowUnits 0, so footprint 0 and score 0: it always "fits"), and `fastassortment.Compute` then refuses the selection (`items[n]: coverUnits, footprintDm3 and score must be at least 1`). With the demand-forecast basis this is reachable: the forecast job stores 0-unit rows (`Project` rounds a small mean to 0) and `forecastUnits` passes `HorizonUnits` = 0 through as a candidate, so `POST` compute-fast-assortment-plan with `basis=demand-forecast-v1` for a region holding such an item answers validation-failed for a valid request. Repro: `Select(Input{Candidates: [{a, 0 units, 3 dm3}, {b, 5 units, 1 dm3}], VolumeDm3: 10, CoverDays: 7, WindowDays: 7})` = `[b, a(cover 0)]`, `Compute` refuses it. Not changed: skipping zero-demand candidates (in `Select` or in `forecastUnits`) changes the advisory output and the answer of a request, an owner decision. The property draws WindowUnits >= 1.

- cloudevents.Decode tolerates member order and numbers beyond float64 inside `data` (harness-template decision 0003): the SDK failed the envelope, dropped the members after `data` or cut `data` short, so a valid event was rejected as not-a-CloudEvent. `cloudevents_order_test.go` pins it.
