# S63 · Update flow: test manifest

Written by `feature-tdd` on 2026-12-09. Run:
`go test ./internal/services/ -run 'Update|Shadow|Reinstall|CheckUpdate|AbortUpdate|RollbackAndAbort' -count=1`,
`go test ./internal/repositories/ -run UpdateWorkspaceRepository -count=1`, `go test ./internal/cli/ -run UpdateCommand -count=1`.

Red proof: `go test` on `internal/services`, `internal/repositories` and `internal/cli` fails to build. Every compile error
is an undefined S63 contract symbol (`models.Update*`, `models.Shadow*`, `models.CurrentUpdateRecordSchemaVersion`,
`apperrors.ErrUpdate*`/`ErrShadow*`/`ErrNoUpdateInProgress`/`ErrLoadingUpdate`/`ErrSavingUpdate`/
`ErrUnsupportedUpdateRecordVersion` and their `NewErr…`, `repositories.NewUpdateWorkspaceRepository`, `UpdateService`,
`UpdateDependencies`, `UpdateRequest`, `ValidateUpdateRequest`, `NewUpdateService`, `UpdateIDPattern`, `CandidateServices`,
`ShadowRunRequest`, `ShadowSide`, `NewShadowRunService`, `CompareShadowLedgers`, `connectorOfUses`, `newUpdateCommand`).
`go test -gcflags=-e` shows no other kind of error. `go build ./...` still passes (no production file changed).
A second check ran in a throwaway copy under the session scratchpad, not in the worktree. It used a do-nothing stub of the
§4 contract, written exactly as §4.1, §4.3, §4.4, §4.6 and §4.7 define it. All test files compiled and `go vet` passed. Each
test function was then run on its own. Every one failed (an assertion, or a nil-pointer panic on the stub's nil service or
repository), except T39, which only checks that valid shapes are accepted. T01 is the row that catches a validator that
accepts everything.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R02, R03 | TestValidateUpdateRequestRejectsBadShapes | internal/services/update_service_guards_test.go | red: compile (undefined: ValidateUpdateRequest, UpdateRequest) |
| T02 | R39 | TestUpdateWorkspaceRepositoryFindCurrentUpdateRejectsCorruptAndNewerRecords | internal/repositories/update_workspace_repository_test.go | red: compile (undefined: NewUpdateWorkspaceRepository, models.UpdateRecord) |
| T03 | R07, R08 | TestUpdateWorkspaceRepositoryCopyLiveCopiesListedFilesAndSkipsMissing | internal/repositories/update_workspace_repository_test.go | red: compile (undefined: models.UpdateWorkspace, apperrors.ErrUpdateSourceMissing) |
| T04 | R27, R28 | TestUpdateWorkspaceRepositoryInstallIntoLiveMirrorsDirectoriesAndKeepsResearch | internal/repositories/update_workspace_repository_test.go | red: compile (undefined: NewUpdateWorkspaceRepository) |
| T05 | R30 | TestUpdateWorkspaceRepositoryArchiveMovesRecordToHistory | internal/repositories/update_workspace_repository_test.go | red: compile (undefined: models.UpdateStatusPromoted) |
| T06 | R22 | TestCompareShadowLedgersMarksExpectedAndUnexpectedDifferences | internal/services/shadow_run_test.go | red: compile (undefined: CompareShadowLedgers, models.ShadowDifference) |
| T07 | R21, R23, R24 | TestRunShadowMapsSimulationOutcomes | internal/services/shadow_run_test.go | red: compile (undefined: NewShadowRunService, ShadowRunRequest, apperrors.ErrShadowRunInfrastructure) |
| T08 | R42 | TestNewUpdateServiceWithNilDependencyReturnsMisconfigured | internal/services/update_service_test.go | red: compile (undefined: NewUpdateService, UpdateDependencies, apperrors.ErrUpdateMisconfigured) |
| T09 | R04, R05, R06 | TestUpdateGuardsRefuseWhenNotSafeToStart | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateInProgress, apperrors.ErrUpdateLiveMismatch) |
| T10 | R07, R09 | TestUpdateCreatesIDAndBothWorkspaces | internal/services/update_service_test.go | red: compile (undefined: UpdateIDPattern, CandidateServices) |
| T11 | R10, R13 | TestUpdateRunsArchitectInNewSessionWithDataBlocks | internal/services/update_service_test.go | red: compile (undefined: UpdateRequest, UpdateService) |
| T12 | R11, R12 | TestUpdateRepairsProposalOnceThenFails | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateProposalInvalid) |
| T13 | R14 | TestUpdatePlanSetsChangedClaimsAndRefusesEmptyPlans | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateNoChange, apperrors.ErrUpdatePlanInvalid) |
| T14 | R15 | TestUpdateBuildErrorFailsUpdateUnchanged | internal/services/update_service_test.go | red: compile (undefined: UpdateRequest) |
| T15 | R16 | TestUpdateAddsLockConnectorFindings | internal/services/update_service_test.go | red: compile (undefined: connectorOfUses) |
| T16 | R17, R18 | TestUpdateScopesVerifyToPlanAndRegressionNodes | internal/services/update_service_test.go | red: compile (undefined: UpdateRequest) |
| T17 | R18 | TestUpdateVerifyErrorIsReturnedUnchanged | internal/services/update_service_test.go | red: compile (undefined: UpdateRequest) |
| T18 | R19 | TestUpdateCountsRegressionFixtures | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateRegressionsFailed) |
| T19 | R20 | TestUpdatePassesExpectedNodesToShadow | internal/services/update_service_test.go | red: compile (undefined: ShadowRunRequest, CandidateServices) |
| T20 | R25, R26 | TestUpdateAsksForReacceptanceByPlan | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateNotAccepted) |
| T21 | R01, R27 | TestUpdateInstallsCandidateAndStartsCanary | internal/services/update_service_test.go | red: compile (undefined: models.UpdateStatusCanary, models.UpdateResult) |
| T22 | R28, R29 | TestUpdateInstallFailureRestoresBaseline | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateInstallFailed, apperrors.ErrUpdateRecoveryFailed) |
| T23 | R30, R31 | TestUpdateCancelledBeforeInstallLeavesLiveUntouched | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateCancelled) |
| T24 | R32, R34, R38 | TestCheckUpdateWaitsDuringCanary | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateDeploymentChanged, apperrors.ErrNoUpdateInProgress, apperrors.ErrUpdateNotInCanary) |
| T25 | R33, R36 | TestCheckUpdateRollsBackWhenMonitorTrips | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateRolledBack) |
| T26 | R35 | TestCheckUpdatePromotesOrRollsBack | internal/services/update_service_test.go | red: compile (undefined: models.UpdateCausePromotionRefused) |
| T27 | R37 | TestAbortUpdateByStatus | internal/services/update_service_test.go | red: compile (undefined: models.UpdateStatusAborted, models.UpdateCauseUser) |
| T28 | R39 | TestUpdateRecordSaveFailureReturnsSavingError | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrSavingUpdate) |
| T29 | R43 | TestUpdateLogsStagesWithoutChangeText | internal/services/update_service_test.go | red: compile (undefined: UpdateRequest) |
| T30 | R40 | TestUpdateCommandRejectsBadArgumentCombinations | internal/cli/update_command_test.go | red: compile (undefined: newUpdateCommand, services.UpdateRequest) |
| T31 | R01, R41 | TestUpdateCommandPrintsCanarySummaryAndJSON | internal/cli/update_command_test.go | red: compile (undefined: newUpdateCommand, models.UpdateResult) |
| T32 | R33, R41 | TestUpdateCommandPrintsRollbackBeforeError | internal/cli/update_command_test.go | red: compile (undefined: apperrors.NewErrUpdateRolledBack) |
| T33 | R01, R33, R35 | TestUpdateFlowOnRealBinary | tests/e2e/wave_08_e2e_test.go | not written here: e2e handed to wire-wave-8 (S68) per testing.md |
| T34 | R44, R45 | TestReinstallLiveVersionRefusesOrDoesNothing | internal/services/update_service_test.go | red: compile (undefined: models.UpdateStatusUpToDate) |
| T35 | R46, R47 | TestReinstallLiveVersionRestoresStoredFilesAndRebuilds | internal/services/update_service_test.go | red: compile (undefined: models.UpdateStatusReinstalled, models.UpdateModeReinstall) |
| T36 | R46, R47 | TestReinstallLiveVersionFailuresLeaveLiveUntouched | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateLiveMismatch) |
| T37 | R46 | TestUpdateWorkspaceRepositoryRestoreVersionFilesReplacesPrompts | internal/repositories/update_workspace_repository_test.go | red: compile (undefined: NewUpdateWorkspaceRepository) |
| T38 | R06, R40, R45 | TestUpdateCommandReinstallPrintsResult | internal/cli/update_command_test.go | red: compile (undefined: newUpdateCommand, apperrors.NewErrUpdateLiveMismatch) |
| T39 | R02, R03 | TestValidateUpdateRequestAcceptsBoundaryShapes | internal/services/update_service_guards_test.go | red: compile (undefined: ValidateUpdateRequest); passes against a do-nothing stub (acceptance only; T01 guards rejection) |
| T40 | R07, §4.4 | TestUpdateDefaultTriggerDetailIsOneLineCutTo500Runes | internal/services/update_service_test.go | red: compile (undefined: UpdateRequest) |
| T41 | R39 | TestUpdateRecordLoadFailureReturnsLoadingError | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrLoadingUpdate) |
| T42 | R06 | TestUpdateLiveVersionMetaMissingChangesNothing | internal/services/update_service_test.go | red: compile (undefined: UpdateRequest) |
| T43 | R46 | TestUpdateWorkspaceRepositoryRestoreVersionFilesRefusesUnsafePaths | internal/repositories/update_workspace_repository_test.go | red: compile (undefined: NewUpdateWorkspaceRepository, models.UpdateWorkspace) |
| T44 | R07 | TestUpdateIDIsUTCAndNeedsThreeRandomBytes | internal/services/update_service_test.go | red: compile (undefined: UpdateRequest) |
| T45 | R08, R30 | TestUpdateMissingLiveSourceFailsAndCleansUp | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateSourceMissing) |
| T46 | R30, D03 | TestUpdateCopyFailureLeavesNoWorkspaceFiles | internal/services/update_service_test.go | red: compile (undefined: UpdateRequest) |
| T47 | R10, R30 | TestUpdateArchitectRunErrorIsReturnedUnchanged | internal/services/update_service_test.go | red: compile (undefined: UpdateRequest) |
| T48 | R36, R37, D11 | TestRollbackAndAbortIgnoreCancellation | internal/services/update_service_test.go | red: compile (undefined: apperrors.ErrUpdateRolledBack) |
| T49 | §4.7 | TestUpdateErrorsHaveExitAndErrorCodes | internal/services/update_service_test.go | red: compile (undefined: apperrors.NewErrUpdateInProgress and the other §4.7 constructors) |

Shared fakes live in `internal/services/update_service_fakes_test.go` (prefix `update…`) and `shadow_run_test.go` (prefix
`shadow…`); repository helpers use the prefix `updateWorkspace…`, command helpers `updateCommand…`. The command tests use a
fake `services.UpdateService`, the same way `rollback_command_test.go` does for S56, because the real service needs about 19
collaborators. The service itself is covered against the real repositories in the service tests.

## Edge cases from edge-case-finder (step 2)

| finder id | decision | where |
|---|---|---|
| E01 | Covered and extended: blank, 2001 ASCII or accented runes, NUL and ESC are rejected; exactly 2000 ASCII, accented, emoji and CJK runes and newline/tab changes are accepted (rune count, not bytes). | T01, T39 |
| E02 | New row: the default detail is one line, at most 500 whole runes, valid UTF-8. Bad `--detail` shapes (501, bell, newline) are in T01. | T40, T01 |
| E03 | Covered: `USER_REQUEST` is rejected and a blank trigger is accepted. | T01, T39 |
| E04 | Covered: `X1`, `c7`, an empty element, ` C12`, `C` and `C7a` are rejected; `C0`, `C7`, `C12` are accepted. Duplicates: out of scope (R03 defines only the `^C[0-9]+$` shape; a duplicate is not a shape error). | T01, T39 |
| E05 | Covered by extending T30's table with the full flag matrix, including no arguments and `--json` alone. | T30 |
| E06 | Covered: a newline-and-tab-only change is blank after trimming (T01); a long change with newlines gives a one-line detail (T40). | T01, T40 |
| E07 | Covered: an update in canary refuses a new update. | T09 |
| E08 | Covered: zero bytes, `null`, a missing, zero or text `schema_version` are ErrUpdateRecordCorrupt. An unknown status is not a format error; `--abort` discards it. | T02, T27 |
| E09 | Covered and new row: the repository returns the raw store error, never fs.ErrNotExist (T02); the service returns ErrLoadingUpdate for update, check, abort and reinstall. | T02, T41 |
| E10 | Covered: a corrupt deployment.json returns S51's ErrDeployFileCorrupt unchanged. | T09 |
| E11 | Covered: undeployed and canary for update (T09), for reinstall (T34) and for `--check` (T24). | T09, T24, T34 |
| E12 | New row: a missing or damaged live meta.json returns the repository error unchanged, and nothing is written. | T42 |
| E13 | Covered: all three hashes differ, so spec.yaml vs deployment is named. | T09 |
| E14 | Covered: a second abort gives exit 3 (T27), `--check` after a promotion gives exit 3 (T26), a second reinstall is `up_to_date` (T35). | T26, T27, T35 |
| E15 | Out of scope: an id collision needs the same second and the same 24 random bits. The spec defines no behaviour for it. | — |
| E16 | New row: a non-UTC clock gives a UTC id and `Z` times. A random source that cannot give three bytes is an error, and nothing is written. | T44 |
| E17 | Covered: a stepping clock proves the shadow reads the clock once (both shadow opens get the same fixed time). | T19 |
| E18 | Covered: a non-UTC clock (T44) and the same start minute for both sides (T19). | T19, T44 |
| E19 | New row: missing state.json or intent.yaml gives ErrUpdateSourceMissing, history `failed`, workspaces deleted. | T45 |
| E20 | Out of scope: absolute paths and paths with spaces belong to the S68 factory. Node ids are checked by S05 spec rules before any copy. | — |
| E21 | New row: a copy that fails halfway leaves no workspace file. | T46 |
| E22 | Covered: a save failure at `preparing` and at the second save (`proposing`). | T28 |
| E23 | Out of scope: the spec defines no behaviour when the archive delete fails. The leftover record is handled by R04 and `--abort` (T27 discards `failed` and `promoted`). | — |
| E24 | Covered (T12: nil output, exactly 1 MiB passes, 1 MiB + 1, trailing data, `null` spec, text and `2` schema_version) and new row (T47: a Run error is returned unchanged, with no repair). | T12, T47 |
| E25 | Covered: 600 runes pass; 601 runes and a blank summary are problems. | T12 |
| E26 | Covered: a first run without a session id is not repaired (decision below). Both runs' costs are added (T12 "E09 cost"). A repair cancelled by context is in T23. | T12, T23 |
| E27 | Covered: 25 CheckSpec problems give exactly 20 in the error. | T12 |
| E28 | Out of scope: §4.5 defines the exact, case-sensitive replacement. The boundary is the empty write allowlist plus strict decoding (D04), not the tags. T11 proves that exactly one real closing tag is left per block. | T11 |
| E29 | Covered: bump `none`, `""` and `huge` give ErrUpdatePlanInvalid. S52's Diff and Impact cannot return errors (their signatures have none). | T13 |
| E30 | Covered: a `connectorOfUses` table for `""`, `mcp:`, `mcp:linkedin`, `a:b:c/d`, uppercase and no colon. | T15 |
| E31 | Covered in T15: a corrupt live forge.lock fails the update and is never read as "no connectors". A missing lock counts as no connectors. | T15 |
| E32 | Covered: a hash-only change gives `x 1.0 → 1.0` and lifts `patch` to `minor`; `major` stays `major`; the class appears once. | T15 |
| E33 | Covered: duplicate failed nodes are scoped once (T16); a listing error and a corrupt fixture are returned unchanged (T18). | T16, T18 |
| E34 | Covered: a node with no L1 result counts as not passed. | T18 |
| E35 | Covered: candidate `warn`, baseline `warn`, baseline `skipped`, both ledgers empty. | T07 |
| E36 | Covered: the same instant in another zone gives no difference; count 2 against 1. | T06 |
| E37 | Covered: `y` and an empty answer are not accepted (T20); with `--json` the question goes to stderr and the answer comes from stdin (T31). | T20, T31 |
| E38 | Covered: a cancellation returned by the architect or the shadow passes through unwrapped. Cancellation between stages gives ErrUpdateCancelled. | T23 |
| E39 | New row: rollback from `--check` and `--abort` on an already cancelled context still finish. | T48 |
| E40 | Covered: `--abort` on `installing` restores the baseline with cause `user`. | T27 |
| E41 | Covered: `--abort` on `recovery_failed` where the restore fails again stays `recovery_failed`, exit 1, workspaces kept. | T27 |
| E42 | Covered: `--abort` on `preparing`, `promoted`, `failed`, `rolled_back` and an unknown status discards without touching the deployment. | T27 |
| E43 | Covered: zero checks and all-unknown monitors wait (T24). Below-required canary runs on a live deployment are S56's to decide (T26 promote attempted). | T24, T26 |
| E44 | Covered: `Allowed false` without an error rolls back (T26); a failing restore inside `--check` gives `recovery_failed` (T25). | T25, T26 |
| E45 | Out of scope: R45 defines "up to date" by spec hash; runs read the folder pinned by that hash (S51 D19). | — |
| E46 | New row (repository: `..`, absolute and non-listed paths refused with nothing written). Service: a ReadVersionFile error is kept (T36). | T43, T36 |
| E47 | Covered: Deploy fails during reinstall and the v1.2.0 baseline is restored and deployed again. | T36 |
| E48 | Covered: rollback text and JSON print before the error; other errors print nothing on stdout, also with `--json`. | T32 |
| E49 | Covered for nil fields, including "first nil wins". A typed-nil interface is out of scope: detecting it needs reflection, which simple-code.md forbids, and wiring passes real values. | T08 |
| E50 | Covered: success, proposal-refused (spec text marker) and rollback/recovery paths never log the change, prompt or spec text. | T29 |
| E51 | New row: every §4.7 error's exit code, error code, Unwrap and the key message parts. It lives in `update_service_test.go` because the Owns cell has no apperrors test file. | T49 |
| E52 | Covered for zero-byte and binary files, and for `reports/` copying only `verify-*.json` (T03). Symlinks are out of scope: FileStore has no symlink concept. | T03 |
| E53 | Covered: a removed node's files and live-only files in a listed folder are deleted; files outside the lists stay (the §4.3 mirror rule). | T04 |
| E54 | Out of scope: the race is accepted by Q09. | — |

## Choices the tests pin (open in the spec; recorded as decisions)

- A first architect result with no session id is not repaired. The update fails with ErrUpdateProposalInvalid listing the
  first run's problems (T12), because resuming an empty id would start a fresh session.
- Change, detail and summary limits count runes, not bytes. The default detail is the change on one line (no newline, CR
  or tab), cut on a rune boundary (T39, T40).
- `--claims` elements are not trimmed: `C7,,C12` and `C7, C12` are exit 2 field `changed_claims` (T01).
- `forge update` with no arguments, or with only `--json`, is exit 2 field `arguments` (T30).
- A missing or damaged live `meta.json` returns the VersionRepository error unchanged and writes nothing (T42).
- A RandomSource that cannot give three bytes is an error before the record is saved (T44).
- When all three hashes differ, ErrUpdateLiveMismatch names spec.yaml and the deployment (T09).
- An error from `CoreAdapter.Run`, a regression listing or fixture error, and a corrupt forge.lock fail the update with the
  error unchanged; their record code is `internal_error` unless the error has its own code (T15, T18, T47).
- `ErrUpdateMisconfigured.Dependency` is the exact UpdateDependencies field name, for example `SpecDiffService` (T08).
- `--abort` with restore (cause `user`) appends audit `update_rolled_back`, like every R36 rollback (T27).
- The stage log line is "update stage" at Info, with the update id and `stage=<stage>`. The test accepts the verb
  (`prepare`) or the status (`preparing`) (T29).
