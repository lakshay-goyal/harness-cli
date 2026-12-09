# S47 test manifest · L4 traceability matrix and gap re-check

All Go rows are unit tests in `internal/repositories` and `internal/services`. In Go a missing type stops the whole
test package from compiling, so every row is "red: compile". The first undefined names the compiler reports for each
file are given below. The tests were also checked in a scratch copy outside the repo. First, `go vet` was clean
against throwaway stubs with the §4 signatures. Then a throwaway implementation of §4 made all 24 rows pass. It was
deleted and never committed. So each row is red only because the production code is missing, and the expectations
agree with each other.

Fixtures and fakes are in `internal/services/traceability_service_test.go`: `newTraceabilityTestIntent`,
`newTraceabilityTestSpec`, `newTraceabilityTestService`, `traceabilityPassingEvidence`, `traceabilityWriteFailingFileStore`
and `traceabilityCountingFileStore`. `traceabilityGapsUnreadableFileStore` is in `traceability_service_gaps_test.go`.
Every new package-level name starts with `traceability`, so it cannot clash with other wave-6 specs. The spec's
`passingEvidence()` and `writeFailingFileStore` carry that prefix for the same reason.

First compile errors per file:
- `internal/repositories/traceability_repository_test.go`: undefined: NewTraceabilityRepository, TraceabilityFile, apperrors.ErrSavingTraceability
- `internal/services/traceability_service_test.go`: undefined: TraceabilityService, TraceabilityEvidence, TraceabilityOutcome
- `internal/services/traceability_service_gaps_test.go`: undefined: TraceabilityEvidence, TraceabilityOutcome, GapCheck

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R19 | TestSaveMatrixThenFindMatrixReturnsTheSameMatrix | internal/repositories/traceability_repository_test.go | red: compile (undefined: NewTraceabilityRepository, TraceabilityFile) |
| T02 | R19 | TestSaveMatrixRejectsNilAndReturnsRawWriteErrors | internal/repositories/traceability_repository_test.go | red: compile (undefined: NewTraceabilityRepository, apperrors.ErrSavingTraceability) |
| T03 | R20 | TestFindMatrixRejectsCorruptFiles | internal/repositories/traceability_repository_test.go | red: compile (undefined: apperrors.ErrTraceabilityFileCorrupt) |
| T04 | R20 | TestFindMatrixRejectsNewerSchemaVersions | internal/repositories/traceability_repository_test.go | red: compile (undefined: apperrors.ErrUnsupportedTraceabilityVersion) |
| T05 | R01, R02, R03, R21 | TestBuildMatrixMapsEveryCriterionToItsNodesTestsAndJudgeAsUnknown | internal/services/traceability_service_test.go | red: compile (undefined: NewTraceabilityService, NodeTestCoverPrefix, SimulationCoverID, HolisticJudgeCoverID) |
| T06 | R04, R06 | TestScoreMatrixPassesACriterionOnlyWithPassingTestAndJudgeEvidence | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityEvidence) |
| T07 | R05 | TestScoreMatrixTreatsMissingOrSkippedEvidenceAsUnknown | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityEvidence, TraceabilityOutcome) |
| T08 | R06, R07 | TestScoreMatrixNeverPassesACriterionWithoutANodeTest | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityOutcome) |
| T09 | R07 | TestScoreMatrixChoosesOneNotePerCriterion | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityEvidence) |
| T10 | R13 | TestScoreMatrixReportsCoversOfUndefinedCriteriaAsWarnings | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityService) |
| T11 | R14 | TestScoreMatrixWithoutCriteriaIsUnknownNeverPass | internal/services/traceability_service_test.go | red: compile (undefined: repositories.TraceabilityFile) |
| T12 | R08, R09, R10 | TestScoreMatrixFailsL4ForAnAdoptedGapWithoutAnImplementingTestedNode | internal/services/traceability_service_gaps_test.go | red: compile (undefined: GapCheck) |
| T13 | R08, R11 | TestScoreMatrixSkipsDecidedGapsAndHoldsPendingGapsAsUnknown | internal/services/traceability_service_gaps_test.go | red: compile (undefined: TraceabilityOutcome) |
| T14 | R12, R16 | TestScoreMatrixHandlesMissingAndUnreadableGapLists | internal/services/traceability_service_gaps_test.go | red: compile (undefined: TraceabilityService, repositories.TraceabilityFile) |
| T15 | R15 | TestBuildAndScoreMatrixReturnIntentAndSpecErrorsUnchanged | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityService) |
| T16 | R17 | TestScoreMatrixReturnsSavingErrorAndKeepsThePreviousFile | internal/services/traceability_service_test.go | red: compile (undefined: apperrors.ErrSavingTraceability) |
| T17 | R18 | TestBuildAndScoreMatrixStopWhenTheContextIsDone | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityService) |
| T18 | R14, R21 | TestScoreMatrixIsRepeatableAndSavesWhatItReturns | internal/services/traceability_service_test.go | red: compile (undefined: repositories.NewTraceabilityRepository) |
| T19 | R01, R04 | TestScoreMatrixRebuildsCoversFromTheCurrentSpec | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityService) |
| T20 | R04, R14 | forge verify writes traceability.json with an L4 criteria list | tests/e2e/wave_07_e2e_test.go | not written here: e2e, handed to wire-wave-7 (S61) per spec §7 and testing.md |
| T21 | R02 (D04) | TestBuildMatrixAddsANodeTestCoverOnlyForANonEmptyVerifyBlock | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityService) |
| T22 | R02 | TestBuildMatrixAddsTheSimulationCoverOnlyForDeterministicAndSimulatedClockChecks | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityService) |
| T23 | R01 | TestBuildAndScoreMatrixTraceDuplicateAndBlankCriteriaAsGiven | internal/services/traceability_service_test.go | red: compile (undefined: TraceabilityService) |
| T24 | R09 | TestScoreMatrixMatchesClaimReferencesOnlyAtTheEndOfTheClaimID | internal/services/traceability_service_gaps_test.go | red: compile (undefined: TraceabilityOutcome, GapCheck) |
| T25 | R05, R10 | TestScoreMatrixHoldsAnAdoptedGapToItsNodeTestStatus | internal/services/traceability_service_gaps_test.go | red: compile (undefined: TraceabilityEvidence, GapCheck) |

## Edge cases from edge-case-finder: where each one went

"Covered" means the case is part of the named row's test (a table case or an assertion). New rows T21–T25 come from
the sources given.

| edge | decision |
|---|---|
| E01 zero criteria | covered: T11 (`criteria: []` after build and after score; layer unknown; first note) |
| E02 no node | covered: T08, T09 rule 2 |
| E03 empty verify / which fields count | covered: T08 (notify); **new T21** (source: D04, R02). Only fixtures, assert, eval_set, rubric, contract_tests and mutants make a test. Thresholds or k alone do not. |
| E04 `covers: [SC1, SC1]` | covered: T05 |
| E05 orphan, and listed twice on one node | covered: T10 (publish lists SC9 twice and gets one note; notify gets its own note) |
| E06 nil NodeTests | covered: T07 |
| E07 skipped L1 | covered: T07 |
| E08 duplicate L1 node id | covered: T07 (the first entry `fail` wins over a later `pass`) |
| E09 unknown status text | covered: T07 |
| E10 judge has no entry | covered: T07 |
| E11 judge note copied exactly (unicode, newline, trailing spaces) | covered: T09 |
| E12 judge `pass` with a note gives no note; judge `fail` with no note | covered: T09 (two cases) |
| E13 L1 `error_infra` | covered: T09 rule 5 |
| E14 nil Simulation, skipped Simulation | covered: T07 (two cases) |
| E15 L3 pass with a failed child | covered: T09 |
| E16 nil Judge | covered: T07 |
| E17 unknown or empty `check` value | **new T22** (source: R02, exact strings `deterministic` and `simulated-clock`) |
| E18 simulated-clock with no L3 evidence | covered: T07 (nil Simulation: SC3 stays unknown) |
| E19 rule order: node and L1 present, no evidence | covered: T07 E06 (rule 6 note) |
| E20 no node and a failing judge | covered: T09 (rule 1 beats rule 2) |
| E21 first warn cover in order | covered: T09 rule 7 |
| E22 duplicate criterion ids | **new T23** (source: R01 "one TracedCriterion per intent success criterion"). Traced as given, no crash. |
| E23 ids containing `:` or unicode | out of scope: node id format is S05 spec validation. A cover id is only `L1:` + node id, and S47 never parses it back. |
| E24 very long text | covered: T01 (a text of about 10 KB round-trips) |
| E25 blank id or empty text | covered: **T23** (a blank criterion is traced as given and never passes) |
| E26 `C1` vs `C12` | covered: T12, T24 |
| E27 boundary: end of string, punctuation, `-`, `_` | **new T24** (source: R09 "not followed by a letter or digit") |
| E28 claim id case | covered: **T24**. Matching is case-sensitive (`c1` is not `C1`). |
| E29 several claims, several nodes | covered: T12 (the first claim in the note; a node citing two claims is listed once, in spec order; the node list in the L1 note) |
| E30 `rate_limit` must equal exactly | covered: **T24** (a trailing space or a longer id does not match) |
| E31 `claim_ids: []` | covered: T12 |
| E32 cited only by a node with an empty verify | covered: T12 |
| E33 implementing node L1 nil, skipped, missing, unknown, error_infra or warn | **new T25** (source: R10, R05, §4.4 gap note row 4) |
| E34 empty or unknown decision | covered: T13 (`""` and `maybe` give no gap check; R08 includes only adopted and pending) |
| E35 rejected or deferred | covered: T13 |
| E36 pending gap makes the layer unknown | covered: T13 |
| E37 missing gaps.json | covered: T14 (the note comes before the orphan notes, per R14) |
| E38 corrupt or v2 gaps.json, previous file survives | covered: T14 (error unchanged, nothing written) |
| E39 raw read error | covered: T14 |
| E40 cancel in the middle of a run | out of scope: R18 checks the context only at the start. A cancel after loading still saves. This is not a requirement, so no test pins it. |
| write atomicity (R17, E23) | covered: T16 for the service contract. Atomicity itself belongs to `LocalFileStore.WriteFile` and is tested in `internal/storage`. |
| BuildMatrix after ScoreMatrix overwrites | out of scope: R01 says BuildMatrix always saves. The order of calls belongs to S54. |
| `SaveMatrix(nil)`, nil Covers | covered: T01, T02 |
| extra corrupt files (`"1"`, `1e0`, a huge integer, an empty file, `criteria` not an array) | covered: T03. All of them are `ErrTraceabilityFileCorrupt`. |
| wrong project phase | out of scope: no phase guard in the spec. S54 guards the phase. |
| no info line on a failed load or save | covered: T15, T16 |
