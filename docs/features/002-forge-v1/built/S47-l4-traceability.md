# S47 built: L4 traceability matrix and gap re-check

L4 now has the service that answers "does it meet the user's expectation?" (PRD §10.4). `BuildMatrix` maps every
intent success criterion to the spec nodes, node tests, simulation and holistic judge that cover it, before any
evidence exists. `ScoreMatrix` rebuilds that map from the current intent and spec, scores it from the L1, L3 and
judge evidence, re-checks every adopted research gap, saves `.forge/traceability.json` and returns the L4
traceability layer part. Missing or skipped evidence is `unknown`, never a pass. The service is **not wired** yet:
wire-wave-6 (S53) builds it in `internal/app/app.go`, and wire-wave-7 (S61) hands it to `forge verify` (S54) and adds
the e2e row T20.

## Command
None. `forge verify` (S54) calls `BuildMatrix` after the build and `ScoreMatrix` in L4.

## Files, by layer
| layer | file | what |
|---|---|---|
| errors | `internal/apperrors/traceability_errors.go` | `ErrTraceabilityFileCorrupt`, `ErrUnsupportedTraceabilityVersion`, `ErrSavingTraceability` (all exit 1) |
| repository | `internal/repositories/traceability_repository.go` | `TraceabilityFile`, `TraceabilityRepository` (`SaveMatrix`, `FindMatrix`) |
| service | `internal/services/traceability_service.go` | cover ids, `TraceabilityService`, `TraceabilityEvidence`, `GapCheck`, `TraceabilityOutcome`, `NewTraceabilityService`; the two feature functions `BuildMatrix` and `ScoreMatrix`, with their load, save, cover-building and scoring helpers below them |
| service | `internal/services/traceability_service_guards.go` | the rules: which criteria the simulation checks, what a verify block is, the criterion status and its one note (§4.4), the adopted/pending gap checks and claim matching |

The models (`TraceabilityMatrix`, `TracedCriterion`, `CoverRef`) and the aggregation helpers
(`NormalizeCheckStatus`, `CombineCheckStatuses`, `EffectiveLayerStatus`, `AggregateCriterionStatus`) come from S21
unchanged. Spec §5 lists `traceability_service_covers.go` and `traceability_service_gaps.go`; they are merged into
the two files above (beginner-first rule, D39). Every §4 name is kept.

## Rules worth knowing
- Covers of a criterion, in order: one `node` cover per spec node that covers it (always `pass`: the node exists),
  one `L1:<node>` test cover per such node with a non-empty verify block (fixtures, assert, eval_set, rubric,
  contract_tests or mutants), `L3:simulation` when the check is exactly `deterministic` or `simulated-clock`, and
  `L4:holistic_judge` for every criterion.
- Scoring: `L1:` from the first L1 result with the node id, `L3:simulation` from `EffectiveLayerStatus` of L3 (a
  failed child fails it), the judge from the first judge entry with the criterion id. A nil layer, a missing entry,
  `skipped` or an unknown status text is `unknown`.
- A criterion with no `L1:` cover is at best `unknown`. A criterion that did not pass gets exactly one note, from the
  first matching §4.4 rule (judge note, no node, no node test, failed, could not run, no evidence, warnings).
- An adopted gap is implemented by the nodes whose `rate_limit` equals `research://claims/<id>`, or whose rules
  cite it with no letter or digit after the id (so `C12` is not `C1`). It fails with no claim, no implementing node,
  or no implementing node with a verify block; otherwise it takes the combined L1 status of the tested nodes. A
  pending gap is `unknown`; rejected, deferred and other decisions are left out.
- A missing `research/gaps.json` and a node covering an undefined criterion are `warn` notes. A corrupt or newer gap
  list is returned unchanged; any other read error becomes `ErrLoadingResearch`. Nothing is saved then.
- Layer status: the combined status of every criterion, every gap check and one `warn` per warning note. With no
  success criteria the layer is at least `unknown` and the first note says nothing can be traced.
- A done context stops both methods before any read or write. A failed save is logged at error level and returns
  `ErrSavingTraceability`; the previous file stays (atomic `WriteFile`). Each success logs one info line
  `traceability matrix saved` with `criteria`, `status` and `gap_checks`.

## Data on disk (under `.forge/`)
| path | writer | reader |
|---|---|---|
| `traceability.json` (schema_version 1, two-space JSON, `covers: []` never null) | `BuildMatrix`, `ScoreMatrix` | `FindMatrix` (S50 report, later specs) |
| `research/gaps.json` | S06/S07 | `ScoreMatrix` (read only) |

## How to try it (after S53/S61 wire it)
```bash
forge verify            # L4 builds and scores the matrix, then writes .forge/traceability.json
cat .forge/traceability.json
```
Until then, the unit tests show it end to end:
`go test -run 'Traceability|Matrix' ./internal/repositories/... ./internal/services/...`.

## Tests
24 of 25 manifest rows are green (4 repository tests, 20 service tests). T20 is an e2e row handed to wire-wave-7
(S61, `tests/e2e/wave_07_e2e_test.go`); it was not written here.
