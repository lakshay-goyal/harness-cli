# S74 test manifest: North-star metric

All rows are red now. Every package fails to compile because the production code does not exist yet, so the
reason for each row is "red: compile (undefined: ...)". Files: `internal/requests/north_star_request_test.go`,
`internal/services/north_star_service_{opener,runs,checks,}_test.go`, `internal/mappers/north_star_mapper_test.go`,
`internal/cli/metrics_command_test.go`. Rows T28 and T29 are e2e rows handed to wire-wave-12 (not written here).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R02 | TestNorthStarRequestRejectsBlankAndDuplicateFolders, TestNorthStarRequestAcceptsDifferentFolders | internal/requests/north_star_request_test.go | red: compile (undefined: NorthStarRequest) |
| T02 | R04 | TestReadOnlyFileStoreRefusesWriteAppendAndDelete, TestReadOnlyFileStorePassesReadsThrough | internal/services/north_star_service_opener_test.go | red: compile (undefined: NewReadOnlyFileStore, apperrors.ErrNorthStarReadOnly) |
| T03 | R04, R03 | TestLocalOpenerReadsTheForgeFolderOfAProjectWithoutChangingIt | internal/services/north_star_service_opener_test.go | red: compile (undefined: NewLocalNorthStarProjectOpener) |
| T04 | R03 | TestMeasureNorthStarWithMissingProjectReturnsNotFound | internal/services/north_star_service_test.go | red: compile (undefined: NewNorthStarService, apperrors.ErrNorthStarProjectNotFound) |
| T05 | R03 | TestMeasureNorthStarWithStorageFailureReturnsReadingError | internal/services/north_star_service_test.go | red: compile (undefined: apperrors.ErrReadingNorthStarProject) |
| T06 | R05 | TestMeasureNorthStarWithoutDeploymentIsNotDeployedAndNotCounted | internal/services/north_star_service_test.go | red: compile (undefined: models.NorthStarStatusNotDeployed) |
| T07 | R06 | TestMeasureNorthStarAgeWindowIsFourteenDaysByTheClock | internal/services/north_star_service_test.go | red: compile (undefined: models.NorthStarStatusTooYoung) |
| T08 | R08 | TestVerifiedCheckByVerdict | internal/services/north_star_service_checks_test.go | red: compile (undefined: models.NorthStarCheckVerified) |
| T09 | R13 | TestVerifiedCheckWithCorruptReportIsUnknown | internal/services/north_star_service_checks_test.go | red: compile (undefined: models.NorthStarCheckUnknown) |
| T10 | R09 | TestDeployedSpecMatchesComparesReportAndDeploymentHashes | internal/services/north_star_service_checks_test.go | red: compile (undefined: models.NorthStarCheckDeployedSpecMatches) |
| T11 | R10 | TestDeploymentLiveOnlyForLiveStatus | internal/services/north_star_service_checks_test.go | red: compile (undefined: models.NorthStarCheckDeploymentLive) |
| T12 | R11 | TestStillRunningRequiresRecentSuccessLatestSuccessAndHealthyRate | internal/services/north_star_service_checks_test.go | red: compile (undefined: models.NorthStarCheckStillRunning) |
| T13 | R11 | TestRunIndexHelpersKeepLastLinePerRunAndOrderFinishedRuns, TestRunIndexHelpersOrderFinishedRunsByStartThenID, TestRunIndexHelpersHandleAHundredThousandLines | internal/services/north_star_service_runs_test.go | red: compile (undefined: latestRunPerID, finishedRunsInOrder) |
| T14 | R12 | TestOutputsAcceptedUsesLatestUserGateAndLatestLabelSession | internal/services/north_star_service_checks_test.go | red: compile (undefined: models.NorthStarCheckOutputsAccepted) |
| T15 | R13 | TestOutputsAcceptedWithCorruptLabelsOrStateIsUnknown | internal/services/north_star_service_checks_test.go | red: compile (undefined: models.NorthStarCheckUnknown) |
| T16 | R13 | TestMeasureNorthStarWithCorruptDeploymentIsEligibleAndNotKept | internal/services/north_star_service_test.go | red: compile (undefined: models.NorthStarStatusNotKept) |
| T17 | R07, R14 | TestWorkflowIsKeptOnlyWhenAllFiveChecksPass, TestWorkflowWithAllChecksPassingIsKept | internal/services/north_star_service_test.go | red: compile (undefined: models.NorthStarStatusKept) |
| T18 | R15 | TestMeasureNorthStarRateIsKeptOverEligible | internal/services/north_star_service_test.go | red: compile (undefined: models.NorthStarResult) |
| T19 | R15 | TestMeasureNorthStarWithNoEligibleWorkflowHasNoRate | internal/services/north_star_service_test.go | red: compile (undefined: models.NorthStarResult) |
| T20 | R01, R18 | TestMeasureNorthStarKeepsArgumentOrderAndIsRepeatable | internal/services/north_star_service_test.go | red: compile (undefined: NorthStarProjectOpener) |
| T21 | R04 | TestMeasureNorthStarNeverWritesToAnyProjectStore | internal/services/north_star_service_test.go | red: compile (undefined: NorthStarProject) |
| T22 | R19 | TestMeasureNorthStarLogsCountsAndUnknownChecks | internal/services/north_star_service_test.go | red: compile (undefined: NewNorthStarService) |
| T23 | R16, R17 | TestToNorthStarDTOFormatsRateAndTimes, TestToNorthStarDTOWithNoRateSaysNoEligibleWorkflowsYet | internal/mappers/north_star_mapper_test.go | red: compile (undefined: ToNorthStarDTO) |
| T24 | R01, R16 | TestMetricsNorthStarPrintsTextReport, TestMetricsNorthStarPrintsFolderNamesWithSpacesAndLettersAsTheyAre, TestMetricsWithoutSubcommandPrintsHelp | internal/cli/metrics_command_test.go | red: compile (undefined: newMetricsCommand) |
| T25 | R17 | TestMetricsNorthStarJsonPrintsTheDTO, TestMetricsNorthStarJsonWithNoEligibleWorkflowPrintsNullRate, TestMetricsNorthStarJsonKeepsFolderNamesWithQuotesAndLetters | internal/cli/metrics_command_test.go | red: compile (undefined: dtos.NorthStarDTO) |
| T26 | R01 | TestMetricsNorthStarUsesDefaultFolderWhenNoArgument | internal/cli/metrics_command_test.go | red: compile (undefined: newMetricsCommand) |
| T27 | R02, R03, R18 | TestMetricsNorthStarMapsErrorsToExitCodes, TestMetricsNorthStarWithZeroPercentRateExitsZero | internal/cli/metrics_command_test.go | red: compile (undefined: apperrors.NewErrNorthStarProjectNotFound) |
| T28 | R01, R04, R14 | handed to wire-wave-12 (tests/e2e/wave_12_e2e_test.go) | - | not written here |
| T29 | R03 | handed to wire-wave-12 (tests/e2e/wave_12_e2e_test.go) | - | not written here |
| T30 | R02 (new, E06) | TestMeasureNorthStarChecksInputBeforeReadingAnything | internal/services/north_star_service_test.go | red: compile (undefined: NewNorthStarService) |
| T31 | R03 (new, E08) | TestMeasureNorthStarWithAFileOrMissingPathInsteadOfAFolderFailsCleanly | internal/services/north_star_service_test.go | red: compile (undefined: NewLocalNorthStarProjectOpener) |
| T32 | R13 (new, E11) | TestMeasureNorthStarWithUnreadableStateKeepsTheWorkflowAndMarksTheGateUnknown | internal/services/north_star_service_test.go | red: compile (undefined: NorthStarProject) |
| T33 | R13, R06 (new, E16) | TestMeasureNorthStarWithZeroDeployedAtIsNeverKept | internal/services/north_star_service_test.go | red: compile (undefined: models.NorthStarStatusKept) |
| T34 | R06 (new, E18) | TestMeasureNorthStarAgeWindowIgnoresTheTimeZoneOfDeployedAt | internal/services/north_star_service_test.go | red: compile (undefined: models.NorthStarStatusTooYoung) |
| T35 | R09 (new, E23) | TestDeployedSpecMatchesWithShortOrEmptyHashesDoesNotPanicOrMatchEmpty | internal/services/north_star_service_test.go | red: compile (undefined: models.NorthStarCheckDeployedSpecMatches) |
| T36 | R11 (new, E31) | TestStillRunningWithSeveralFailingPartsGivesTheLatestRunReasonOnly | internal/services/north_star_service_test.go | red: compile (undefined: models.NorthStarCheckStillRunning) |
| T37 | R15 (new, E38) | TestFormatNorthStarRateRoundsToWholePercent | internal/mappers/north_star_mapper_test.go | red: compile (undefined: FormatNorthStarRate) |
| T38 | R17 (new, E18) | TestToNorthStarDTOPrintsEveryTimeInUTC | internal/mappers/north_star_mapper_test.go | red: compile (undefined: ToNorthStarDTO) |
| T39 | R04 (new, E40) | TestLocalOpenerCreatesNothingInAFolderWithoutAForgeFolder | internal/services/north_star_service_opener_test.go | red: compile (undefined: NewLocalNorthStarProjectOpener) |
| T40 | R02 (new, E02) | TestNorthStarRequestRejectsAnEmptyFolderListAndABlankDefault | internal/requests/north_star_request_test.go | red: compile (undefined: NorthStarRequest) |

## Edge-case decisions (step 2)

| edge | decision |
|---|---|
| E01 | covered by T26 |
| E02 | args covered by T01; the blank or empty defaulted list is new row T40, and at command level T27 ("blank default folder") |
| E03 | covered by T01 |
| E04 | out of scope as a test. D-decision: duplicates are found with `filepath.Clean` only (as the spec says), no `Abs`, because `Validate` must not read the working folder. A relative and an absolute name of one folder are measured twice. |
| E05 | covered by T04 |
| E06 | new row T30 (exit 2 wins over exit 3, nothing opened) |
| E07 | covered by T05 |
| E08 | new row T31 (a file or missing path gives exit 3 or 1, no panic) |
| E09 | added to T24 and T25 (extra tests with spaces, accents and quotes) |
| E10 | added to T03 (`FORGE_DIR` set to an odd value, `<dir>/.forge` is still read) |
| E11 | new row T32 (read failure of state.json makes the gate check unknown, name falls back to the folder base name) |
| E12 | covered by T15 |
| E13 | out of scope: the fallback name is `filepath.Base(filepath.Clean(dir))`, whatever it gives for `/` or `.`; no behaviour to pin |
| E14 | covered by T06 |
| E15 | covered by T16 |
| E16 | new row T33 (zero `deployed_at` is eligible, never kept, `still_running` unknown, age 0) |
| E17 | covered by T07 |
| E18 | new rows T34 (service, other time zones) and T38 (DTO prints UTC) |
| E19 | added to T07 (AgeDays asserted) |
| E20 | covered by T20 |
| E21, E22 | covered by T08, T09 |
| E23 | new row T35 (empty or short hashes: no panic, two empty hashes do not match) |
| E24 | covered by T10 |
| E25 | unknown status string added to T11 ("paused", empty) |
| E26 | covered by T12 |
| E27 | added to T12 ("corrupt line" gives unknown) |
| E28, E29, E30 | covered by T12 |
| E31 | new row T36. Decision: one reason, the first failing part in the order no run, latest failed, no recent success, rate. |
| E32, E33, E34 | covered by T13 and T12 |
| E35 | covered by T14 |
| E36 | covered by T14 and T15; "latest session" is the highest `Session` number of `models.AcceptanceLabel` (T14 "two sessions use the latest") |
| E37 | covered by T18 (0 of 2 gives rate 0) and T19 (nil) |
| E38 | new row T37 (1/3, 2/3, 1/8, 0, 100) |
| E39 | covered by T02 (reads and `ListFiles` of a missing folder pass through) |
| E40 | new row T39 (no `.forge` folder or `.tmp` file is created) |

## Names the tests fix that the spec leaves open (the builder must follow)

- The check functions have no signature in the spec, so the check rows (T08-T12, T14, T15, T32, T33, T35, T36) go through `MeasureNorthStar`.
- Reasons of not-kept workflows are `"<check name>: <reason>"` (as in the JSON example).
- The info log line has the attributes `generated=`, `eligible=`, `kept=`; the warn line holds the folder and the check name.
- `Validate` rejects an empty list as well as blank and duplicate entries, and the command calls it before the service.
- `Reasons` and `Workflows` in the DTO are never nil.
