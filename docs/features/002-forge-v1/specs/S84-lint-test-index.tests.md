# S84 test manifest (feature-tdd)

All Go tests live in package `services` and are red the same way: the package does not compile because
production code is missing. Missing names (from `go test -gcflags=-e`): `buildLintTestIndex`, `isBuildDone`,
`isVerifyPassed`, `lintEvalSetPath`, `lintNodeHasVerifyBlock`, `lintNodeTestFilePath`, `lintTestEvidence`,
`LintBuildStateReader`, `NewTestIndexedSpecLintService`, `withTestIndex`.
Status for every row: `red: compile (undefined: <names the row uses>)`.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R05 | TestIsBuildDoneNeedsAPassedBuildPhaseAndAnApprovedNewestGate | internal/services/lint_test_index_test.go | red: compile (undefined: isBuildDone) |
| T02 | R07, R08 | TestBuildLintTestIndexListsRealTestFilesPerCriterion, TestBuildLintTestIndexKeepsAnEmptyListForACriterionWithoutATest | internal/services/lint_test_index_test.go | red: compile (undefined: buildLintTestIndex, lintTestEvidence, lintNodeTestFilePath) |
| T03 | R07 | TestBuildLintTestIndexIgnoresNodesWithoutAVerifyBlockAndUnknownKinds | internal/services/lint_test_index_test.go | red: compile (undefined: buildLintTestIndex) |
| T03a | R07b | TestBuildLintTestIndexCountsAnLLMNodeWithEvalCases | internal/services/lint_test_index_test.go | red: compile (undefined: buildLintTestIndex) |
| T03b | R07b, R09 | TestBuildLintTestIndexRejectsABadEvalSetPathAndACorruptEvalSet | internal/services/lint_test_index_test.go | red: compile (undefined: buildLintTestIndex) |
| T03c | R07c, R09 | TestBuildLintTestIndexCountsAnAgentNodeWithATrajectory | internal/services/lint_test_index_test.go | red: compile (undefined: buildLintTestIndex) |
| T03d | R07d | TestBuildLintTestIndexCountsABranchNodeOnlyWhenEveryEdgeHasATestFile | internal/services/lint_test_index_test.go | red: compile (undefined: buildLintTestIndex) |
| T03e | R07e | TestBuildLintTestIndexChecksLayerTwoArtifactsOnlyAfterVerifyPassed | internal/services/lint_test_index_test.go | red: compile (undefined: buildLintTestIndex, isVerifyPassed) |
| T04 | R09 | TestBuildLintTestIndexReturnsLoadingErrorWhenAFileCheckFails | internal/services/lint_test_index_test.go | red: compile (undefined: buildLintTestIndex) |
| T05 | R07, D05 | TestLintNodeTestFilePathMatchesTheFilesTheTestGeneratorWrites, TestLintNodeHasVerifyBlockSeesEverySupportedField | internal/services/lint_test_index_test.go | red: compile (undefined: lintNodeTestFilePath, lintNodeHasVerifyBlock) |
| T06 | R10 | TestWithTestIndexWrapsRulesAndFillsOnlyAnEmptyIndex | internal/services/spec_lint_service_inputs_testindex_test.go | red: compile (undefined: withTestIndex) |
| T07 | R10 | TestWithTestIndexDoesNotShareTheMapWithTheRule | internal/services/spec_lint_service_inputs_testindex_test.go | red: compile (undefined: withTestIndex) |
| T08 | R02, R03 | TestTestIndexedLintDelegatesInvalidInputToThePlainService, TestTestIndexedLintWithANilDependencyIsMisconfigured | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService, LintBuildStateReader) |
| T09 | R04 | TestTestIndexedLintFailsClosedWhenTheStateCannotBeRead | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |
| T10 | R05 | TestTestIndexedLintBeforeABuildLintsLikeThePlainService | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |
| T11 | R06 | TestTestIndexedLintClassifiesSpecLoadFailuresAfterABuild | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |
| T12 | R10, R12 | TestTestIndexedLintAfterABuildReportsACriterionWithoutATestFile | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService, lintNodeTestFilePath) |
| T13 | R10 | TestTestIndexedLintAfterABuildWithAllTestFilesPasses | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |
| T14 | R11 | TestTestIndexedLintWithNoCoveringNodesUsesThePlainRules | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |
| T15 | R13 | TestTestIndexedLintLogsTheIndexCountsAndWritesNothing | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |
| T16 | R14 | TestTestIndexedLintTwiceGivesIdenticalReports | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |
| T17 | R01 | TestTestIndexedLintOnTheXPostingExamplesKeepsTheM0Results | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |
| T18 | R04, R07e, R12 | (handed to wire-wave-12: tests/e2e/wave_12_e2e_test.go) | tests/e2e/wave_12_e2e_test.go | not written here: e2e rows belong to the wiring spec (testing.md) |
| T19 (new) | R04 | TestTestIndexedLintFailsClosedWhenTheStateReaderReturnsNothing | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |
| T20 (new) | R05, R07e | TestIsBuildDoneFailsClosedOnUnknownGateDecisions, TestIsVerifyPassedNeedsThePassedStatus | internal/services/lint_test_index_test.go | red: compile (undefined: isBuildDone, isVerifyPassed) |
| T21 (new) | R03 | TestTestIndexedLintWithANilDependencyIsMisconfigured (second path "../x.yaml") | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |
| T23 (new) | R07e, R07b | TestBuildLintTestIndexDoesNotCheckTheEvalSetPathBeforeVerifyPassed | internal/services/lint_test_index_test.go | red: compile (undefined: buildLintTestIndex) |
| T24 (new) | R07b | TestLintEvalSetPathUsesTheDefaultAndRejectsBadPaths | internal/services/lint_test_index_test.go | red: compile (undefined: lintEvalSetPath) |
| T25 (new) | R09 | TestBuildLintTestIndexReturnsNoPartialIndexWhenALaterNodeFails | internal/services/lint_test_index_test.go | red: compile (undefined: buildLintTestIndex) |
| T26 (new) | R05, R07e | TestTestIndexedLintBeforeABuildLintsLikeThePlainService (case "verify passed but build not done") | internal/services/lint_test_index_service_test.go | red: compile (undefined: NewTestIndexedSpecLintService) |

(T22 is unused; the numbering skips it.)

## Edge-case decisions (step 2)

| edge | decision |
|---|---|
| E01, E02, E06, E08, E09, E10, E12, E16, E17, E20-E23, E26, E29-E35, E38, E39 | covered by the existing rows named in the finder's table (T03*, T04, T08-T13, T15, T16, R-rows) |
| E03 | covered by T01 (newest gate rejected) and T10 |
| E04 | covered by T01 (nil Phases) and new T19 (nil state) |
| E05 | new row T19 |
| E07 | new row T20 |
| E11 | new row T26 (a case in T10's table) |
| E13 | covered by T08 |
| E14 | plain nil covered by T08; typed-nil interface values out of scope: the spec says nil, and a typed nil is a wiring bug of S85 |
| E15 | new row T21: a nil dependency wins over a bad path (spec section 4 step 2 order; R03 "never report a pass") |
| E18 | out of scope: the double read of the spec is accepted (R06); the S12 service re-reads it, a race between the reads gives a typed error or a stale-by-milliseconds lint, never a pass without checks |
| E19 | covered by T02 (a duplicate node id and a duplicate cover) |
| E24 | out of scope: ids are only map keys; sorting is byte order via sort.Strings |
| E25 | out of scope: S05 rejects such node ids earlier; the real store refuses escapes (spec E15) |
| E27 | out of scope: D10 says "not empty" but `FileStore.FileExists` cannot see size; R07a says existence only. Existence wins (decision) |
| E28 | out of scope: `FileStore` has no directory concept for `FileExists` |
| E31 | absolute and no-suffix paths: new row T24; blank/whitespace is S40's `EvalSetPath` concern (only "" falls back) |
| E32 | new row T23: no path check before verify passed (R07e: no artifact work) |
| E36 | covered by T03d (duplicate edges case) |
| E37 | new row T25 |
| E40 | out of scope: no clock or path logic in S84 beyond passing paths through |
