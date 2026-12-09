# S42 test manifest

All Go rows share one package, so the whole `internal/services` test build fails to compile until the production types exist.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R16 | TestParseNodeTestReportReadsCasesSuitesSkipsAndFailures | internal/services/node_test_report_parser_test.go | red: compile (undefined: ParseNodeTestReport, NodeTestCase) |
| T02 | R16 | TestParseNodeTestReportJoinsNestedSuiteNames | internal/services/node_test_report_parser_test.go | red: compile (undefined: ParseNodeTestReport) |
| T03 | R17 | TestParseNodeTestReportRejectsMalformedReports | internal/services/node_test_report_parser_test.go | red: compile (undefined: NodeTestReportError) |
| T04 | R18 | TestClassifyNodeTestCaseMapsEachOutcome | internal/services/node_test_report_parser_test.go | red: compile (undefined: ClassifyNodeTestCase) |
| T05 | R11 | TestRunTestFileStartsNodeWithTheJUnitReporterInTheProjectRoot | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NewNodeTestFileRunner, NodeTestArguments) |
| T06 | R12 | TestRunTestFileWithoutTheFileReturnsUnknownAndStartsNothing | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NodeTestFileRunner) |
| T07 | R12 | TestRunTestFileReturnsErrorInfraWhenFileCheckFails | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NodeTestFileRunner) |
| T08 | R13 | TestRunTestFileReturnsErrorInfraWhenNodeDoesNotFinish | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NodeTestFileRunner) |
| T09 | R13, R10 | TestRunTestFileReturnsTheContextErrorWhenCancelled | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NodeTestFileRunner) |
| T10 | R14 | TestRunTestFileRefusesAnOversizedReport | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NodeTestFileRunnerSettings) |
| T11 | R15 | TestRunTestFileReturnsErrorInfraForAnUnreadableReport | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NodeTestFileRunner) |
| T12 | R19 | TestRunTestFileTreatsAFileLevelCaseAsCrashOrNoTests | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NodeTestFileRunner) |
| T13 | R20 | TestRunTestFileCombinesCasesIntoStatusFailuresAndMetrics | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NodeTestFileRunner) |
| T14 | R21 | TestRunTestFileChecksTheExitCodeAgainstTheReport | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NodeTestFileRunner) |
| T15 | R22 | TestRunTestFileCutsLongFailureMessagesOnARuneBoundary | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: MaxFailureMessageRunes) |
| T16 | R01, R08 | TestRunNodeTestsRunsEveryNodeInSpecOrder | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService, NewL1RunnerService) |
| T17 | R02 | TestRunNodeTestsRunsOnlyTheChosenNodesOnce | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T18 | R03, R04 | TestRunNodeTestsRejectsBlankAndUnknownNodeIDs | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T19 | R05 | TestRunNodeTestsReturnsTheSpecErrorUnchanged | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T20 | R06 | TestRunNodeTestsMarksEveryNodeErrorInfraWhenNodeIsMissing | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T21 | R07, R09 | TestRunNodeTestsCombinesNodeStatusesIntoTheLayer | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T22 | R09 | TestRunNodeTestsOnASpecWithoutNodesReturnsUnknown | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T23 | R07 | TestRunNodeTestsRunsNodesInParallelWithTheWorkerLimit | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T24 | R10 | TestRunNodeTestsReturnsTheContextErrorWhenCancelled | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T25 | R23, R22 | TestRunNodeTestsLogsStatusesButNotTestOutput | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T27 (new) | R03, R04 (E05) | TestRunNodeTestsReportsABlankIDBeforeAnUnknownOne | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T28 (new) | R04 (E09) | TestRunNodeTestsRejectsChosenIDsWhenTheSpecHasNoNodes | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T29 (new) | R12 (E11) | TestRunNodeTestsWithNoTestFilesAtAllIsUnknown | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T30 (new) | R06, R10 (E14) | TestRunNodeTestsReturnsTheContextErrorWhenTheVersionCheckIsCancelled | internal/services/l1_runner_service_test.go | red: compile (undefined: L1RunnerService) |
| T31 (new) | R10 (E18) | TestRunTestFileReturnsTheContextErrorWhenCancelledDuringASuccessfulRun | internal/services/l1_runner_service_test_file_runner_test.go | red: compile (undefined: NodeTestFileRunner) |
| T26 | R01, R20 | TestVerifyLayerL1ReportsEachNodeOfACompiledProject | tests/e2e/wave_05_e2e_test.go | not written here: handed to wire-wave-5 (S45), which owns that file and the wiring |

## Edge-case decisions (step 2)

- E01, E02: covered by T17. E04, E06, E07(spec NotFound), E08, E13, E16, E17(partly), E19, E21-E24, E26, E27, E33-E36, E39, E40: covered by the T-row named in the edge-case table (T18, T22, T20, T06, T12, T24, T08, T10, T15, T07, T13, T25).
- E03 Unicode whitespace: added as an NBSP case inside T18.
- E04 long or Unicode unknown id: added to T18 (the message embeds the raw id).
- E05 blank and unknown together: new row T27 (blank check runs over all ids first, then unknown).
- E07 malformed spec: added to T19 (ErrSpecMalformed passes through).
- E09: new row T28.
- E10 duplicate or path-like node ids: out of scope, spec lint owns node id rules; NodeTestFilePath is a plain join.
- E11 all test files missing: new row T29.
- E12 test path is a directory or dangling symlink: out of scope, FileExists semantics belong to S01 storage.
- E14 CheckVersion fails because ctx is done: new row T30.
- E15 old node without junit reporter: covered by T11 (garbage stdout becomes error_infra); the version rule is S34's.
- E18 ctx cancelled after Run returned: new row T31 (step order puts the ctx check before R13).
- E19 parent deadline vs per-file timeout: covered by T08/T09; no separate row.
- E20 task panic or nil task: out of scope, S?? parallel runner owns it (ErrNilTask already tested there).
- E25 relative FORGE_DIR or spaces: out of scope, Directory is passed through as is; T05 proves it equals RootDirectory().
- E28 suite depth 32 vs 33: boundary added to T03 (32 accepted, 33 rejected).
- E29 trailing content and DOCTYPE: out of scope, the spec does not define it (parser reads the first root); text before the root is covered by T03.
- E30 invalid UTF-8: added to T03.
- E31 exact size boundary: added to T10 (exactly MaxReportBytes is parsed). MaxReportBytes <= 0 default: out of scope (16 MiB test is too big).
- E32 rune-safe stderr cut: added to T11 (400 multi-byte runes cut to 300).
- E35 skipped root case: covered by T13 (only skipped gives unknown either way).
- E37 marker case variants: out of scope (unspecified); empty failure message added to T04 as a fail.
- E38 negative exit code: added to T14 (exit -1 with a clean report is error_infra).
