# Mutation testing: per-package scores and residual mutants

Gate: `.gremlins.yaml` (`efficacy: 88`, `mutant-coverage: 95`, plain numbers), measured per package with
`gremlins unleash ./internal/domain/<pkg>/`. The `mutation-fast` CI job runs `make mutation`, which loops over every
package under `internal/domain` (`MUTATION_FAST_PKGS` in the Makefile, one package at a time, so a weak package cannot
hide behind a strong one). That covers every class-A aggregate of PBT.md "Model-based coverage" (seller,
demandcalendar, placementplan, fastassortment, inboundplan, inboundshipment) and the pure policies next to them. The
fleet standard is 99/99; it is not reachable here without production changes (see the capacity rows).

## Wave 2 (model-based tests), measured 2026-12-19

`go clean -testcache` before every package, private GOCACHE, gremlins v0.6.0 with this repo's `.gremlins.yaml`.
"Before" is origin/develop at 3a5850a; "after" is this branch.

| Package | Class | Before: killed / lived / not covered, efficacy, mutator coverage | After | Gate |
|---|---|---|---|---|
| capacity | B | 55 / 6 / 0, 90.16%, 100.00% | 55 / 6 / 0, 90.16%, 100.00% | pass |
| cover | B | 28 / 1 / 0, 96.55%, 100.00% | 29 / 0 / 0, 100.00%, 100.00% | pass |
| demandcalendar | A | 21 / 0 / 0, 100.00%, 100.00% | 21 / 0 / 0, 100.00%, 100.00% | pass |
| fastassortment | A + B | 97 / 6 / 0, 94.17%, 100.00% | 101 / 2 / 0, 98.06%, 100.00% | pass |
| forecast | B | 42 / 4 / 0, 91.30%, 100.00% | 43 / 3 / 0, 93.48%, 100.00% | pass |
| inboundplan | A | 64 / 0 / 0, 100.00%, 100.00% | 64 / 0 / 0, 100.00%, 100.00% | pass |
| inboundshipment | A | 166 / 3 / 2, 98.22%, 98.83% | 166 / 3 / 2, 98.22%, 98.83% | pass |
| network | C | 47 / 0 / 2, 100.00%, 95.92% | 47 / 0 / 2, 100.00%, 95.92% | pass |
| placementoption | B + D | 25 / 0 / 0, 100.00%, 100.00% | 25 / 0 / 0, 100.00%, 100.00% | pass |
| placementplan | A | 28 / 0 / 0, 100.00%, 100.00% | 28 / 0 / 0, 100.00%, 100.00% | pass |
| scorecard | B | 31 / 0 / 0, 100.00%, 100.00% | 31 / 0 / 0, 100.00%, 100.00% | pass |
| seller | A | 13 / 0 / 0, 100.00%, 100.00% | 13 / 0 / 0, 100.00%, 100.00% | pass |
| shared (incl. gs1) | B + D | 216 / 0 / 0, 100.00%, 100.00% | 216 / 0 / 0, 100.00%, 100.00% | pass |

Every domain package already passed the gate on develop, so no package is left out of the loop. The class-A packages
that did not move were already at 100% (or at their equivalent-mutant ceiling, inboundshipment); the new model tests
add the state-machine specification (illegal commands, event postconditions, generator coverage), which gremlins'
operator set does not measure. The 2026-11-15 measurement below predates the cover, demandcalendar, fastassortment,
forecast and placementoption packages and some growth of inboundshipment.

A loop that appends must not have a counter a mutant can turn around. `forecast.Project` counted its horizon with
`i++`: the INCREMENT_DECREMENT mutant appended rows until the test timeout, which could use up the runner's memory and
lose the CI job. It is now `for i := range HorizonWeeks`. With that change forecast measures 42 / 3 / 0, 93.33%,
100.00% (2026-12-27); the two remaining TIMED OUT mutants are counter loops that allocate nothing per turn.

`internal/analytics/report/` (not a domain package): 82 / 4 / 12, efficacy 95.35%, mutator coverage 87.76% on both
trees. Its mutator coverage is under the gate (95), so it is not in the blocking loop; `make mutation-analytics` runs
it on demand (before this change `make mutation` ran it and failed on it locally, while CI never ran it).

## Earlier measurement (2026-11-15)

| Package | Killed | Lived | Not covered | Efficacy | Mutator coverage |
|---|---|---|---|---|---|
| capacity | 45 | 6 | 0 | 88.24% | 100.00% |
| inboundplan | 60 | 0 | 0 | 100.00% | 100.00% |
| inboundshipment | 148 | 1 | 0 | 99.33% | 100.00% |
| network | 44 | 0 | 2 | 100.00% | 95.65% |
| placementplan | 27 | 0 | 0 | 100.00% | 100.00% |
| scorecard | 31 | 0 | 0 | 100.00% | 100.00% |
| seller | 13 | 0 | 0 | 100.00% | 100.00% |
| shared (incl. gs1) | 216 | 0 | 0 | 100.00% | 100.00% |

## Equivalent mutants (cannot be killed: no input changes the observable result)

| Package | File:line | Mutator | Why |
|---|---|---|---|
| capacity | capacity.go:81:22 | CONDITIONALS_BOUNDARY | `monthlyVolumeDm3 <= 0` to `< 0`: for 0 the next line computes `0 * factor / 10000 = 0`, the same value. |
| capacity | capacity.go:174:16 | CONDITIONALS_BOUNDARY | `len(known) > NetworkSplitMaxNodes` to `>=`: for exactly 3 entries `known[:3]` is the same slice. |
| capacity | capacity.go:200:14 | CONDITIONALS_BOUNDARY | Same guard on `ids` in `evenIDs`: `ids[:3]` of 3 ids is identical. |
| capacity | capacity.go:230:14 | CONDITIONALS_BOUNDARY | `assigned < qty` to `<=`: for equality the body adds `qty - assigned = 0`. |
| capacity | capacity.go:253:28 | CONDITIONALS_BOUNDARY | `out[i].remaining > out[j].remaining` sits inside `if out[i].remaining != out[j].remaining`, so the operands are never equal and `>` equals `>=`. |
| capacity | capacity.go:255:20 | CONDITIONALS_BOUNDARY | `out[i].id < out[j].id` to `<=`: only differs for equal ids AND equal remaining, i.e. two indistinguishable entries. |
| fastassortment | method.go:130:32 | CONDITIONALS_BOUNDARY | `known[i].WindowUnits > known[j].WindowUnits` inside `if ... != ...` in the `splitKnown` sort: the operands are never equal. |
| fastassortment | method.go:132:33 | CONDITIONALS_BOUNDARY | `CatalogItemID <` to `<=` in the same sort: candidate ids are unique, so equal ids never meet. |
| forecast | forecast.go:106:9 | CONDITIONALS_BOUNDARY | `p > MaxLiftBps` to `>=`: at equality the body sets p to MaxLiftBps, the value it already has. |
| forecast | forecast.go:132:32 | ARITHMETIC_BASE | `Truncate(24 * time.Hour)` to `24 / time.Hour` (= 0, no truncation) in `HorizonUnits`: every day is mapped through `WeekStart`, which truncates to the UTC date itself. |
| forecast | forecast.go:178:8 | CONDITIONALS_BOUNDARY | `d < 0` to `d <= 0` in `Score`: negating 0 gives 0. |
| inboundshipment | receipt.go:206:12 | CONDITIONALS_BOUNDARY | `actual > expected` to `>=` in `quantityEvent`: its two callers only call it when `got != ct.QtyEaches` or with `expected = 0, actual > 0`, never with equal quantities. |
| inboundshipment | stall.go:107:16 | CONDITIONALS_NEGATION | `answered()` counting unanswered cartons instead: its only callers compare it before and after a receipt (`noteReceipt`), and the unanswered count changes exactly when the answered count does. |
| inboundshipment | stall.go:108:5 | INCREMENT_DECREMENT | `n++` to `n--` in `answered()`: same reason, only the change of the count is read. |

The capacity guards are redundant code; deleting them (production change, out of scope for a
tests-only change) would remove these six survivors and let the gate return to 99.

## Not covered mutants (coverage-profile artefact)

| Package | File:line | Mutator | Why |
|---|---|---|---|
| network | demand.go:12:30 | ARITHMETIC_BASE | `const ObservationWindow = 28 * 24 * time.Hour` is a `const` declaration: the Go coverage profile has no executable statement for it. |
| network | demand.go:12:35 | ARITHMETIC_BASE | Same declaration, second `*` operator. |
| inboundshipment | overdue.go:15:33 | ARITHMETIC_BASE | `const DefaultArrivalGrace = 120 * time.Hour`: a `const` declaration. |
| inboundshipment | stall.go:16:37 | ARITHMETIC_BASE | `const DefaultReceiptStallGrace = 48 * time.Hour`: a `const` declaration. |

Two of 49 mutants make 95.92% the ceiling of mutator coverage for `network`; two of 171 make 98.83% the ceiling for
`inboundshipment`.
