# S03 · Phase state machine: test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S03-phase-state-machine` (base `feature/002-forge-v1`).
Rows T01–T46 come from spec §7. T47 is an e2e row handed to S11 (wire-wave-1) and is not written here.
Rows T48–T77 are new; they come from the edge-case-finder list (step 2, below).
"red: compile" means the package does not build, so every test in it fails. The first missing names are given in brackets.

Proof run: `go test ./internal/repositories/ ./internal/mappers/ ./internal/services/ ./internal/cli/` → all four packages
`[build failed]`. Untouched packages (`apperrors`, `storage`, `config`, `requests`, `validators`, `tests/scripts`) stay green.
As an extra check, the tests were also compiled against throwaway no-op stubs of the §4 contract in a scratch copy, outside
the repo. `go vet` was clean there, so the only compile errors in the real tree are the missing S03 names.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R03 | TestUpgradeProjectStateFromVersionOneMarksEarlierPhasesPassed | `internal/repositories/project_state_migrations_test.go` | red: compile (undefined: UpgradeProjectState, apperrors.ErrProjectStateCorrupt) |
| T02 | R04 | TestUpgradeProjectStateLeavesVersionTwoUnchanged | `internal/repositories/project_state_migrations_test.go` | red: compile (undefined: UpgradeProjectState). An identity upgrade would pass it; T01/T04 force the real one |
| T03 | R05 | TestUpgradeProjectStateRejectsANewerVersion | `internal/repositories/project_state_migrations_test.go` | red: compile (undefined: apperrors.ErrUnsupportedProjectStateVersion) |
| T04 | R06 | TestUpgradeProjectStateRejectsCorruptFiles | `internal/repositories/project_state_migrations_test.go` | red: compile (undefined: apperrors.ErrProjectStateCorrupt) |
| T05 | R01 | TestProjectRepositorySavesAndFindsTheSameState | `internal/repositories/project_repository_test.go` | red: compile (ProjectState has no Phases/Gates/BuildCostUSD; undefined: models.PhaseRecord, GateRecord) |
| T06 | R03, R04 | TestProjectRepositoryUpgradesAVersionOneFileOnLoad | `internal/repositories/project_repository_test.go` | red: compile (package). Assertion once built: v1 file is not upgraded on load |
| T07 | R05 | TestProjectRepositoryFindReturnsUnsupportedVersionError | `internal/repositories/project_repository_test.go` | red: compile (undefined: apperrors.ErrUnsupportedProjectStateVersion) |
| T08 | R20 | TestAuditRepositoryAppendsOneLinePerEntry | `internal/repositories/audit_repository_test.go` | red: compile (undefined: NewAuditRepository, models.AuditEntry) |
| T09 | R22 | TestAuditRepositoryFindReturnsEmptyListWithoutFile | `internal/repositories/audit_repository_test.go` | red: compile (undefined: NewAuditRepository) |
| T10 | R22 | TestAuditRepositoryFindSkipsBlankLinesAndReportsCorruptLine | `internal/repositories/audit_repository_test.go` | red: compile (undefined: NewAuditRepository, apperrors.ErrAuditCorrupt) |
| T11 | R02 | TestToNewProjectStateStartsInTheIntakePhase | `internal/mappers/project_mapper_test.go` | red: compile (ProjectState has no Phases; undefined: models.PipelinePhases, PhaseStatusPending) |
| T12 | R25 | TestToProjectStatusDTOListsEveryPhaseInPipelineOrder | `internal/mappers/project_mapper_test.go` | red: compile (undefined: models.PhaseRecord, GateRecord; ProjectStatusDTO has no Phases/Gates) |
| T13 | R25 | TestToProjectStatusDTOFormatsTheDate | `internal/mappers/project_mapper_test.go` | red: compile (ProjectStatusDTO has no UpdatedAt/Phases/Gates) |
| T14 | R07 | TestStartPhaseIntakeOnANewProjectSetsItRunning | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService, NewPhaseService, repositories.NewAuditRepository) |
| T15 | R08 | TestStartPhaseBeforePreviousPhasePassedReturnsPhaseOutOfOrder | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrPhaseOutOfOrder) |
| T16 | R07, R09 | TestStartPhaseAgainMarksLaterPhasesStaleAndAuditsIt | `internal/services/phase_service_test.go` | red: compile (undefined: models.AuditKindPhasesMarkedStale, PhaseService) |
| T17 | R09 | TestStartPhaseWithNothingLaterStartedWritesNoAuditEntry | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T18 | R10 | TestStartPhaseOnARunningPhaseResumesAndKeepsTheApproval | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService, models.GateRecord) |
| T19 | R10, R26 | TestCurrentStateReportsAPhaseLeftRunningAfterACrash | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T20 | R11 | TestRecordGateWhilePhaseRunningSavesTheDecisionAndAuditsIt | `internal/services/phase_service_test.go` | red: compile (undefined: models.AuditKindGateDecision, PhaseService) |
| T21 | R12 | TestRecordGateRejectsInvalidInput | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T22 | R13 | TestRecordGateWhenItsPhaseIsNotRunningReturnsPhaseNotRunning | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrPhaseNotRunning) |
| T23 | R14 | TestCompletePhaseWithApprovedGateMarksItPassed | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T24 | R15 | TestCompletePhaseWithoutApprovalForThisRunReturnsGateNotApproved | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrGateNotApproved) |
| T25 | R14 | TestCompletePhaseMonitorNeedsNoGate | `internal/services/phase_service_test.go` | red: compile (undefined: models.PhaseMonitor, PhaseService) |
| T26 | R16 | TestCompleteOrBlockPhaseWhenNotRunningReturnsPhaseNotRunning | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrPhaseNotRunning) |
| T27 | R17 | TestBlockPhaseRecordsTheReasonAndAuditsIt | `internal/services/phase_service_test.go` | red: compile (undefined: models.AuditKindPhaseBlocked) |
| T28 | R18 | TestBlockPhaseWithBlankReasonReturnsInvalidInput | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T29 | R07 | TestStartPhaseAfterBlockClearsTheReason | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T30 | R19 | TestAddBuildCostAddsUp | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService; ProjectState has no BuildCostUSD) |
| T31 | R19 | TestAddBuildCostRejectsInvalidAmounts | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T32 | R20 | TestAppendAuditStampsTimeAndSchemaVersion | `internal/services/phase_service_test.go` | red: compile (undefined: models.AuditEntry) |
| T33 | R20 | TestAppendAuditRejectsBlankKindOrBy | `internal/services/phase_service_test.go` | red: compile (undefined: models.AuditEntry) |
| T34 | R21 | TestRecordGateWhenAuditAppendFailsLeavesStateUnchanged | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrSavingAudit) |
| T35 | R24 | TestPhaseServiceReturnsSavingErrorWhenStateWriteFails | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T36 | R24 | TestPhaseServiceWrapsCorruptStateInLoadingError | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrProjectStateCorrupt) |
| T37 | R22 | TestListAuditReturnsEntriesInOrderOrLoadingError | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrLoadingAudit, ErrAuditCorrupt) |
| T38 | R23 | TestPhaseServiceWithoutProjectReturnsProjectNotFound | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T39 | R23 | TestPhaseServiceRejectsUnknownPhase | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T40 | R02 | TestInitProjectCreatesAVersionTwoStateWithEveryPhasePending | `internal/services/project_service_test.go` | red: compile (package; undefined: models.PhaseRecord, GateRecord) |
| T41 | R03, R04 | TestGetProjectStatusUpgradesAVersionOneFileWithoutRewritingIt | `internal/services/project_service_test.go` | red: compile (ProjectState has no Phases) |
| T42 | R05, R24 | TestGetProjectStatusWithNewerSchemaReturnsLoadingError | `internal/services/project_service_test.go` | red: compile (undefined: apperrors.ErrUnsupportedProjectStateVersion) |
| T43 | R25 | TestStatusPrintsPhaseTableGatesAndBuildCost | `internal/cli/status_command_test.go` | red: compile (undefined: services.PhaseService, NewPhaseService, models.GateRecord) |
| T44 | R26, R28 | TestStatusShowsBlockedReasonAndResumeHint | `internal/cli/status_command_test.go` | red: compile (undefined: models.PhaseRecord, PhaseStatusRunning) |
| T45 | R27 | TestStatusJSONPrintsOnlyTheStatusDTO | `internal/cli/status_command_test.go` | red: compile (ProjectStatusDTO has no Phases). Once built, red because `--json` is an unknown flag |
| T46 | R23, R24 | TestStatusExitCodesForMissingAndUnreadableState | `internal/cli/status_command_test.go` | red: compile (package). Once built: "no project" guards existing behaviour (exit 3 today); "newer schema" is red on the message |
| T47 | R03, R25, R27 | TestStatusShowsPhaseTableAndUpgradesOldStateFile | `tests/e2e/wave_01_e2e_test.go` (S11) | not written here: e2e row handed to wire-wave-1 (S11) |
| T48 | R06 | TestUpgradeProjectStateRejectsEmptyBlankAndBOMPrefixedFiles | `internal/repositories/project_state_migrations_test.go` | red: compile (undefined: UpgradeProjectState) |
| T49 | R06 | TestUpgradeProjectStateRejectsVersionsThatAreNotWholeNumbers | `internal/repositories/project_state_migrations_test.go` | red: compile (undefined: UpgradeProjectState) |
| T50 | R03, R06 | TestUpgradeProjectStateHandlesOddVersionOneShapes | `internal/repositories/project_state_migrations_test.go` | red: compile (undefined: UpgradeProjectState) |
| T51 | R06 | TestProjectRepositoryFindReportsWrongFieldTypesAsCorrupt | `internal/repositories/project_repository_test.go` | red: compile (undefined: apperrors.ErrProjectStateCorrupt). Once built, red because the raw unmarshal error is returned |
| T52 | R22 | TestAuditRepositoryFindReadsVeryLongLines | `internal/repositories/audit_repository_test.go` | red: compile (undefined: NewAuditRepository) |
| T53 | R22 | TestAuditRepositoryFindRejectsJSONThatIsNotAnEntry | `internal/repositories/audit_repository_test.go` | red: compile (undefined: NewAuditRepository) |
| T54 | R22 | TestAuditRepositoryFindAcceptsWindowsLineEndings | `internal/repositories/audit_repository_test.go` | red: compile (undefined: NewAuditRepository) |
| T55 | R07, §4.2 | TestStartPhaseWorksWithNullPhasesOrAnUnknownPhaseKey | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T56 | R24 | TestPhaseServiceWrapsStateReadFailureInLoadingError | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T57 | R22 | TestListAuditWrapsReadFailureInLoadingAuditError | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrLoadingAudit) |
| T58 | R23 | TestPhaseServiceMatchesPhaseNamesExactly | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T59 | R12 | TestRecordGateMatchesNamesExactly | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T60 | R11, §4.2 | TestRecordGateAuditDetailHandlesBlankAndMultiLineNotes | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T61 | R20 | TestAppendAuditOverwritesCallerSchemaVersionAndAcceptsNewKinds | `internal/services/phase_service_test.go` | red: compile (undefined: models.AuditEntry) |
| T62 | R19 | TestAddBuildCostAcceptsZeroAndRejectsAnOverflowingTotal | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T63 | R17, R18 | TestBlockPhaseTreatsUnicodeSpaceAsBlankAndKeepsInnerNewlines | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T64 | R16 | TestBlockPhaseTwiceReturnsPhaseNotRunning | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrPhaseNotRunning) |
| T65 | R11 | TestRecordGateTwiceKeepsBothDecisions | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T66 | R10 | TestStartPhaseResumedTwiceCountsEveryAttempt | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T67 | R08 | TestStartPhaseResumeStillNeedsThePreviousPhasePassed | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrPhaseOutOfOrder) |
| T68 | R09, R10 | TestStartPhaseResumeMarksLaterRunningPhasesStale | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T69 | R14 | TestCompletePhaseComparesApprovalAndStartAsInstants | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrGateNotApproved) |
| T70 | R15 | TestCompletePhaseUsesTheLastRecordedDecisionWhenTimesAreEqual | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T71 | R16 | TestCompletePhaseMonitorWhenNotRunningReturnsPhaseNotRunning | `internal/services/phase_service_test.go` | red: compile (undefined: models.PhaseMonitor) |
| T72 | R08 | TestStartPhaseWithMissingPreviousRecordReportsItPending | `internal/services/phase_service_test.go` | red: compile (undefined: apperrors.ErrPhaseOutOfOrder) |
| T73 | R24, D13 | TestStateSaveFailureAfterAuditAppendLeavesStateUnchanged | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T74 | R03, D04 | TestFirstSaveAfterLoadingAVersionOneFileWritesVersionTwo | `internal/services/phase_service_test.go` | red: compile (undefined: PhaseService) |
| T75 | R28 | TestStatusCleansControlCharactersFromEveryStoredField | `internal/cli/status_command_test.go` | red: compile (package). Once built, red because name/phase print raw |
| T76 | §4.6 | TestStatusRejectsExtraArgumentsAndBadJSONFlagValues | `internal/cli/status_command_test.go` | red: compile (package). Once built: the "extra argument", "--json=yes" and "unknown flag" subtests guard existing Cobra behaviour (green-before); the "json=false" subtest is red (no `--json` flag) |
| T77 | R27 | TestStatusJSONWithLoadFailurePrintsOnlyTheError | `internal/cli/status_command_test.go` | red: compile (package). Once built, red because `--json` is unknown (exit 1 instead of 3) |

Changed existing test outside the Owns cell: `internal/cli/cli_test.go` T33 (S02's
`TestStatusCommandBuiltFromAServiceShowsTheProject`) compared the whole `forge status` output with `==`. R25/D16 add lines
below the four old lines, so it now checks that the output *starts with* the same four lines, word for word. The new
lines are pinned by T43. The check stays exactly as strict about the four lines, so it is not weakened. It is red now
with its package (compile).

## Edge cases → plan (step 2)

| edge case | decision | where |
|---|---|---|
| E01 empty / whitespace / BOM `state.json` | new row | T48 |
| E02 `schema_version` null, true, negative, `1e0`, `2.0` | new row: all corrupt (see decision D?? "version literal") | T49 |
| E03 v2 with wrong field types | new row: `FindProjectState` returns `ErrProjectStateCorrupt` | T51 |
| E04 `phases: null`, unknown key in `phases` | new row: StartPhase(intake) works; survival of the unknown key is not asserted | T55 |
| E05 v1 extra fields, no `created_at`, `phase: ""`, non-text phase | new row | T50 |
| E06 v2 unknown top-level `phase` | new row (with E32): not checked on load, printed through `statusPrintableText` | T75 |
| E07 `state.json` unreadable, or removed between the exists check and the read | new row: `ErrLoadingProject`, exit 1, cause kept | T56 |
| E08 `forge status` twice on a v1 file | covered | T06, T41 (bytes unchanged after load) |
| E09 `forge init` over a v1 or corrupt file | out of scope: init is unchanged by S03, and "already initialized" is the right answer either way (existing `TestInitProjectTwiceReturnsAlreadyInitialized`) | — |
| E10 phase name `""`, `Intake`, `" intake"` | new row | T58 |
| E11 RecordGate empty or wrong-case gate, decision, decided_by | new row | T59 |
| E12 caller `DecidedAt` ignored | covered | T20 (caller time year 2000 ignored) |
| E13 blank / multi-line note | new row: whitespace-only counts as blank | T60 |
| E14 audit line > 64 KB | new row (200 KB detail) | T52 |
| E15 valid JSON but not an entry | new row: `null`, `[]`, `{}`, missing kind, version ≠ 1 → `ErrAuditCorrupt` | T53 |
| E16 CRLF, unreadable audit file | new rows | T54 (CRLF), T57 (read failure → `ErrLoadingAudit`) |
| E17 AppendAudit caller schema_version, new kind, blank subject/detail | new row | T61 |
| E18 cost 0, -0, overflow to +Inf | new row: overflow rejected as `cost_usd` | T62 |
| E19 `$%.2f` rounding | covered: R25 fixes the format and T43 pins `$0.75`; the exact value is in JSON (T45). Binary rounding of values like 0.005 is `fmt` behaviour, not ours | T43, T45 |
| E20 NBSP-only / long / multi-line reason | new row | T63 |
| E21 BlockPhase / RecordGate / AddBuildCost twice | new rows; AddBuildCost twice is already T30 | T64, T65, T30 |
| E22 StartPhase on running phase repeatedly | new row | T66 |
| E23 resume when earlier phase not passed | new row: the order guard wins | T67 |
| E24 resume while a later phase is running | new row | T68 |
| E25 approval at exactly `started_at`, other time zone | new row | T69 |
| E26 rejection and approval at the same instant | new row: the last appended record wins | T70 |
| E27 CompletePhase(monitor) when not running | new row | T71 |
| E28 earlier phase record missing | new row; blocked/stale/unknown are already T15 | T72, T15 |
| E29 audit ok, state save fails for BlockPhase / stale StartPhase | new row | T73 |
| E30 `AppendFile` fails part-way | covered by S02 at the storage layer: `TestAppendThatFailsPartWayTruncatesBackToTheOldSize` (`internal/storage/local_file_store_test.go`); the service side is T34 | S02 T05, T34 |
| E31 AppendAudit / ListAudit before init | covered; deliberate per R23 ("any phase service method") | T38 |
| E32 control characters in name / phase / status | new row (with E06) | T75 |
| E33 invalid UTF-8, U+2028, bidi controls | out of scope: `encoding/json` turns invalid UTF-8 into U+FFFD on load, so it never reaches the printer; U+2028/U+202E are not control characters under the exact §4.6 rule and cannot start an escape sequence | — |
| E34 `status extra`, `--json=false`, `--json=yes`, unknown flag | new row | T76 |
| E35 `status --json` with a load failure | new row | T77 |
| E36 relative / spaced / missing `FORGE_DIR` | out of scope: the FileStore root comes from config (S02) and is exercised end to end by S11 (T47); S03 only uses relative file names | — |
| E37 time zones and the fixed clock | covered | T13, T44 (display format), T69 (instants) |
| E38 two callers at once | out of scope by contract (D23, Q01); documented in a comment at the top of `phase_service_test.go`, no test | — |
| E39 v1 loaded then saved | new row | T74 |
| E40 huge / float-looking version | new row (with E02): corrupt, never a panic | T49 |
