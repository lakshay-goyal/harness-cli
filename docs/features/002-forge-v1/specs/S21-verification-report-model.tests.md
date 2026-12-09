# S21 · Verification report model, fail-closed verdict and report repository: test manifest

Written by `feature-tdd` on 2026-12-09. Do not hand-edit this file; re-run the skill if the spec changes.

Red run: `go test ./internal/services/ ./internal/repositories/`, run on branch
`feature/002-S21-verification-report-model` before any production code existed. Both packages fail to build.
The first failure is in `internal/testutil/report_fakes.go` (spec §4.6), where `models.VerifyReport`,
`models.LayerResult`, `models.NodeResult`, `models.CheckStatus`, `models.TraceabilityMatrix`,
`models.CurrentVerifyReportSchemaVersion`, `models.VerdictPassWithWarnings`, `models.LayerL0`… are undefined.
After the models, the test files also need `services.NormalizeCheckStatus`, `CombineCheckStatuses`,
`EffectiveLayerStatus`, `AggregateCriterionStatus` and `AggregateVerdict`, `repositories.NewReportRepository`,
and `apperrors.ErrUnsupportedReportVersion`, `NewErrReportNotFound`, `NewErrSavingReport`, `NewErrLoadingReport`
and `NewErrUnsupportedReportVersion`.

Collateral: until `internal/models/verify_report.go` and `traceability.go` exist, every package whose tests import
`testutil` fails to build: `internal/adapters`, `internal/cli`, `internal/mappers`, `internal/services/lintrules` and
`internal/storage`, as well as the two owned packages. The same thing happened in S04 and S06. `internal/testutil/**` is a test path, and the
production-only guard of feature-execute would refuse it, so the fixture file has to be written in this stage.

Self-check: the tests were compiled and run against a throwaway implementation in a scratch copy outside the
repository, and the copy was deleted afterwards. All 32 test functions passed there. Two deliberate mutations were caught: a
free-name probe that ignores store errors (T26 fails), and a lexical sort of the `-N` numbers (T17 fails). No production
file was written to the worktree.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02 | TestCanonicalVerifyReportRoundTripsByteForByte | internal/repositories/report_repository_test.go | red: compile (testutil: undefined models.VerifyReport; undefined models.CurrentVerifyReportSchemaVersion) |
| T02 | R03 | TestPRDVerifyReportExampleDecodes | internal/repositories/report_repository_test.go | red: compile (undefined: models.VerifyReport, models.NodeResult, models.CriterionResult) |
| T03 | R04 | TestTraceabilityMatrixRoundTrips | internal/repositories/report_repository_test.go | red: compile (undefined: models.TraceabilityMatrix, models.CoverKindTest, testutil.NewTestTraceabilityMatrix in a non-building package) |
| T04 | R05 | TestNormalizeCheckStatusTurnsUnknownTextIntoUnknown | internal/services/verdict_aggregation_test.go | red: compile (undefined: NormalizeCheckStatus, models.CheckStatus) |
| T05 | R06 | TestCombineCheckStatusesPicksTheStrongestStatus | internal/services/verdict_aggregation_test.go | red: compile (undefined: CombineCheckStatuses) |
| T06 | R07 | TestEffectiveLayerStatusIncludesNodesEdgesAndCriteria | internal/services/verdict_aggregation_test.go | red: compile (undefined: EffectiveLayerStatus, models.LayerResult, models.EdgeResult) |
| T07 | R08 | TestAggregateCriterionStatusNeedsTestOrJudgeEvidence | internal/services/verdict_aggregation_test.go | red: compile (undefined: AggregateCriterionStatus, models.TracedCriterion, models.CoverRef) |
| T08 | R09 | TestAggregateVerdictWithoutMandatoryLayersIsBlocked | internal/services/verdict_aggregation_test.go | red: compile (undefined: AggregateVerdict, models.VerdictBlocked) |
| T09 | R10 | TestAggregateVerdictFailsWhenAnyLayerFails | internal/services/verdict_aggregation_test.go | red: compile (undefined: AggregateVerdict, models.VerdictFail) |
| T10 | R11 | TestAggregateVerdictWithMandatoryInfraErrorIsError | internal/services/verdict_aggregation_test.go | red: compile (undefined: AggregateVerdict, models.VerdictError) |
| T11 | R12 | TestAggregateVerdictWithMandatoryUnknownIsBlocked | internal/services/verdict_aggregation_test.go | red: compile (undefined: AggregateVerdict, testutil.NewTestVerifyReport in a non-building package) |
| T12 | R13 | TestAggregateVerdictPassesOnlyWhenEveryMandatoryLayerPasses | internal/services/verdict_aggregation_test.go | red: compile (undefined: AggregateVerdict, models.VerdictPass, models.VerdictPassWithWarnings) |
| T13 | R14 | TestAggregateVerdictIsPureAndOrderIndependent | internal/services/verdict_aggregation_test.go | red: compile (undefined: AggregateVerdict, EffectiveLayerStatus) |
| T14 | R15 | TestSaveReportWritesTheCanonicalFileUnderAUTCName | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository) |
| T15 | R16 | TestSaveReportInTheSameMinuteUsesTheNextFreeName | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository) |
| T16 | R17 | TestSaveReportRejectsNilAndReturnsStoreErrors | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository) |
| T17 | R18 | TestFindLatestReportPicksTheNewestReportName | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository) |
| T18 | R19 | TestFindLatestReportWithoutReportsReturnsNotExist | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository) |
| T19 | R19 | TestFindLatestReportWithCorruptNewestReportReturnsDecodeError | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository) |
| T20 | R20 | TestFindReportReadsOneReportByPath | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository) |
| T21 | R21 | TestLoadingAReportWithUnsupportedSchemaVersionFails | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository, apperrors.ErrUnsupportedReportVersion) |
| T22 | R22 | TestReportErrorsReportTheirExitAndErrorCodes | internal/repositories/report_repository_test.go | red: compile (undefined: apperrors.NewErrReportNotFound, NewErrSavingReport, NewErrLoadingReport, NewErrUnsupportedReportVersion) |
| T23 | R23 | TestReportFixturesMatchTheCanonicalText | internal/repositories/report_repository_test.go | red: compile (testutil/report_fakes.go: undefined models.VerifyReport, models.LayerResult) |
| T24 | R15, R18 | TestVerifyWritesAReportThatDecodes | tests/e2e/wave_07_e2e_test.go | handed to wire-wave-7 (S61); not written here (testing.md: feature specs write no e2e tests) |
| T25 | R15 (§6 E15, §9 Q03) | TestSaveReportWithZeroCreatedAtUsesTheZeroStamp | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository) |
| T26 | R16, R17, D11 (edge case E24) | TestSaveReportReturnsTheFreeNameCheckErrorAndWritesNothing | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository) |
| T27 | R19 (edge cases E26, E27) | TestFindLatestReportReturnsStoreErrorsUnchanged | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository) |
| T28 | R20, R21, D10 (edge cases E28, E29) | TestFindReportHandlesOddJSONShapes | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository, apperrors.ErrUnsupportedReportVersion) |
| T29 | R15, R17 (edge case E38, NaN/Inf) | TestSaveReportWithANonFiniteCostReturnsTheEncodeErrorAndWritesNothing | internal/repositories/report_repository_test.go | red: compile (undefined: NewReportRepository, models.ReportCost) |
| T30 | R01 (§4.1 `omitempty` on `*float64`; edge case E38) | TestJudgeHumanAgreementKeepsZeroAndOmitsAbsent | internal/repositories/report_repository_test.go | red: compile (undefined: models.LayerResult) |

Test helper (test path, Owns cell, spec §4.6 and §5 row 4): `internal/testutil/report_fakes.go` defines
`CanonicalVerifyReportJSON`, `PRDVerifyReportExampleJSON` (PRD §10.6, `architecture.html` lines 1314–1326, as printed),
`NewTestVerifyReport`, `NewTestLayers` and `NewTestTraceabilityMatrix`. It is red: compile (undefined models.*).

Test-file fakes (all with the `report` prefix, so parallel specs in the wave cannot clash): `reportBareNameListFileStore`,
`reportProbeFailingFileStore`, `reportReadFailingFileStore`, `reportProbeError`, `reportReadError`, and the helpers
`reportTestJSON`, `reportTestWriteFile`, `reportTestStoreWith`, `reportTestNumberedPath`, `reportExpectMissing`,
`reportExpectNoReports`, `reportExpectNodes`, `reportExpectUnsupportedVersion`, `reportCanonicalPath`. The services
test file adds `verdictTestCase`, `verdictStatuses`, `runVerdictTestCases` and `verdictEncodeForTest`.

## Edge cases from step 1 that are not in spec §7: verdicts

| edge case | verdict | where |
|---|---|---|
| E01–E07, E09, E10, E12–E14, E18, E20–E23 | already in spec §6 and covered by §7 | T04–T16, T19, T01, T13 as the spec says |
| E08 edge and criterion children | covered by an existing row | T06 has separate cases for a failed node, a failed edge, a failed criterion, a warn criterion and an infra-error node; T09 and T10 also check a failed or infra child at the verdict level |
| E11 negative version | covered by an existing row | T21 "negative version" (-1), through both FindReport and FindLatestReport |
| E15 zero CreatedAt | new row | T25 (source: spec §6 E15, §9 Q03) |
| E16 `-1`, `-0`, `-100`, `-x` | covered by an existing row | T17 (names that look newer are ignored) and T18 (only these names → fs.ErrNotExist) |
| E17 both list shapes | covered by an existing row | T17 runs every case against the real MemoryFileStore, which returns root-relative `reports/verify-…` paths, and against `reportBareNameListFileStore`, which returns bare names. The spec's `prefixedListFileStore` fake is inverted because the real store already gives prefixed paths (see decisions) |
| E19 empty-list mechanism | covered by an existing row | T18 "reports folder missing" uses MemoryFileStore, whose ListFiles returns an empty list, not an error, for a missing folder |
| E24 failing free-name probe | new row | T26: a store whose FileExists, ReadFile and ListFiles all fail. SaveReport must return that error and write nothing (source: R17 "store error unchanged", D11 "never overwritten") |
| E25 atomic write halfway | covered by an existing row, the rest out of scope | T16 "disk full" covers a failed write. Atomicity and `.tmp` hiding belong to `LocalFileStore` and are tested in `internal/storage` (S02). T18 checks that a `.tmp` name is never recognised |
| E26 `reports` is a file | new row | T27 "reports is a file" → `storage.ErrNotDirectory`, not fs.ErrNotExist (source: R19) |
| E27 read failure on the latest report | new row | T27 "reading the latest report fails" (source: R19 "IF … reading fails THEN … the store's error unchanged") |
| E28 `null`, `{}`, `[]`, empty, truncated | new row | T28: `null` and `{}` → ErrUnsupportedReportVersion (found 0); `[]`, empty and truncated → decode error, never fs.ErrNotExist (source: R20, R21) |
| E29 extra fields | new row (with E28) | T28 "unknown extra fields are tolerated" (source: D10) |
| E30 PRD layer without status | covered by an existing row | T02 (L1, L3 and L4 read as an empty status) and T06 ("no status is unknown") |
| E31 stamp validity | covered by an existing row | T17: `2026-13-40`, `2027-02-30`, `T24-00` and `T23-60` are ignored, and the leap day `2028-02-29` is recognised |
| E32 numeric sort | covered by an existing row | T17: `-10` beats `-9`, `-99` beats `-10`, a later minute beats `-99`, and stamps across days |
| E33 case and nested path | covered by an existing row | T18: `VERIFY-….json`, `reports/sub/verify-….json` and a `verify-….json` in the root are not recognised |
| E34 FindReport with `../x` or an absolute path | out of scope | R20 has the repository pass the path to the store unchanged. Path-escape handling belongs to `LocalFileStore` (S02) and is tested in `internal/storage` |
| E35 version error names the path given | covered by an existing row | T21 checks `Path` for both FindReport and FindLatestReport |
| E36 relative path returned | covered by an existing row | T14 and T15 compare the exact `reports/verify-….json` string. A root path with spaces is a `LocalFileStore` concern (S02), and the repository never sees the root |
| E37 non-UTC CreatedAt | covered by an existing row | T14: Berlin 10:00 → `T09-00`, seconds dropped, and the bytes equal `json.MarshalIndent` of the report as given |
| E38 agreement 0 vs nil; NaN/Inf | new rows | T30 (pointer 0 is kept, nil is omitted) and T29 (NaN and +Inf → `*json.UnsupportedValueError`, nothing written; source: R15 "write json.MarshalIndent", R17) |
| E39 Unicode and HTML characters | out of scope | R15 fixes the encoder as `json.MarshalIndent`, so escaping is encoding/json's documented default. T14 already compares bytes with `MarshalIndent`, and T15 (E13) checks that the 99-name probe is bounded |
| E40 optional unknown key `L9` | covered by an existing row | T12: an optional `L9` with pass → pass, and with an unrecognised status → pass_with_warnings. T11 covers a mandatory `L9` |
| E41 reads repeatable | covered by an existing row | T17 and T20 call FindLatestReport and FindReport twice. T15 covers saving twice |
| E42 two processes in one minute | out of scope (documented limit) | FileStore has no create-exclusive call (S02). The race is a known single-writer limit (CROSS-SPEC lines 76, 90 and 100). See decisions |
| E43 before `forge init` | out of scope | spec §8: S54 and S50 own phase checks |
| E44 exit codes and messages | covered by an existing row | T22 and T21 (exit 1 of ErrUnsupportedReportVersion) |
| E45 fixture drift | covered by an existing row | T01, T12 (canonical → stored verdict), T23, and T07 (matrix fixture statuses agree with AggregateCriterionStatus) |
| E46 parallel name clashes | process | every new package-level test name has the `report` or `verdict` prefix |

## Decisions made in this stage

- D?? · 2026-12-09 · `internal/testutil/report_fakes.go` (spec §4.6 and §5 row 4) is written in feature-tdd, not feature-execute, because it is a test path and the production-only guard refuses `internal/testutil/*`. Until the S21 models exist, every package whose tests import `testutil` fails to build (same as S04 and S06) · source: .claude/scripts/check_changed_paths.sh; spec §4.6 · by: feature-tdd
- D?? · 2026-12-09 · The E17 fake is `reportBareNameListFileStore` and returns *bare* names, because `MemoryFileStore.ListFiles` already returns root-relative `reports/verify-…` paths (`internal/storage/memory_file_store.go`, FileStore doc). With both shapes tested, the repository must match on `path.Base` and load `reports/<base>` (D13). This replaces the spec's `prefixedListFileStore` name, which also lacked the wave prefix · source: spec D13, T17; internal/storage/file_store.go · by: feature-tdd
- D?? · 2026-12-09 · The free-name check in SaveReport must treat any store error other than "not there" as an error and return it unchanged. It must never treat that error as a free name (T26). Whether the check uses FileExists, ReadFile or ListFiles is left to the implementation, and the fake fails all three · source: spec R17, D11; edge case E24 · by: feature-tdd
- D?? · 2026-12-09 · Two processes that save in the same minute can race on the free-name check, because FileStore has no create-exclusive call. This is accepted as a documented single-writer limit for S21 and is not tested. Closing it needs a new S02 FileStore method · source: CROSS-SPEC.md lines 76, 90, 100; edge case E42 · by: feature-tdd
- D?? · 2026-12-09 · A report whose cost is NaN or infinity is refused on save with the `*json.UnsupportedValueError` from `json.MarshalIndent`, returned so that `errors.As` finds it, and nothing is written (T29) · source: spec R15, R17; edge case E38 · by: feature-tdd
