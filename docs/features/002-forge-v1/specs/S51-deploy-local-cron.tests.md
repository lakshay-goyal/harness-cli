# S51 test manifest · Deploy to the local scheduler, canary approvals, runs and logs

The Go rows are unit and command tests in `internal/adapters`, `internal/config`, `internal/repositories`,
`internal/services`, `internal/mappers` and `internal/cli`. In Go a missing type stops the whole test package from
compiling, so every row is "red: compile". The first undefined name the compiler reports for each file is listed
below. Every test was also type-checked against throwaway stubs with the §4 signatures, in a scratch copy outside the
repo (deleted afterwards), and `go vet` was clean. So the only reason a row is red is the missing production code.

No test runs a real `crontab`, `launchctl` or `node`, and none touches the real crontab or `~/Library/LaunchAgents`.
Adapter tests use a scripted `ProcessRunner` (`internal/adapters/deployer_fakes_test.go`) and `t.TempDir()` folders.
Service tests use a real S03 `PhaseService` on a memory store, walked through intake … simulate. S04 and S05 are fakes
that embed the real services, so `IntentHash` and `SpecHash` are the real hashes. The fakes for the deployer, node,
process runner, run lock and secret scanner are in `internal/services/deploy_service_fakes_test.go`. The command tests
use the fake services of `internal/cli/deploy_command_fakes_test.go`, as spec §5 file 25 says.

First compile error per file:
- `internal/adapters/deployer_fakes_test.go`: undefined: adapters.SchedulerEntry
- `internal/adapters/deployer_test.go`: undefined: adapters.SchedulerEntry
- `internal/adapters/crontab_deployer_test.go`: undefined: adapters.SchedulerEntry
- `internal/adapters/launchd_deployer_test.go`: undefined: adapters.SchedulerEntry
- `internal/adapters/fake_deployer_test.go`: undefined: adapters.SchedulerEntry
- `internal/adapters/deployer_run_lock_test.go`: undefined: adapters.NewFileRunLock
- `internal/config/deploy_config_test.go`: undefined: LoadDeployConfig
- `internal/repositories/deployment_repository_test.go`: undefined: models.Deployment
- `internal/repositories/run_repository_test.go`: undefined: models.RunIndexEntry
- `internal/repositories/approval_repository_test.go`: undefined: NewApprovalRepository
- `internal/services/deploy_service_fakes_test.go`: undefined: adapters.SchedulerEntry
- `internal/services/deploy_service_schedule_test.go`: undefined: adapters.CalendarInterval
- `internal/services/deploy_service_test.go`: undefined: models.DeployTargetLocalCron
- `internal/services/deploy_service_run_test.go`: undefined: models.RunIndexEntry
- `internal/services/approval_service_test.go`: undefined: repositories.NewApprovalRepository
- `internal/services/run_query_service_test.go`: undefined: repositories.NewRunRepository
- `internal/mappers/deploy_mapper_test.go`: undefined: models.Deployment
- `internal/cli/deploy_command_fakes_test.go`: undefined: models.Deployment
- `internal/cli/deploy_command_test.go`: undefined: newDeployCommand
- `internal/cli/runs_command_test.go`: undefined: models.RunIndexEntry
- `internal/cli/logs_command_test.go`: undefined: models.RunLog
- `internal/cli/approvals_command_test.go`: undefined: models.PendingApproval

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R37 | TestLoadDeployConfigReadsDefaultsAndOverrides | internal/config/deploy_config_test.go | red: compile (undefined: LoadDeployConfig) |
| T02 | R34, R35 | TestDeploymentRepositoryRoundTripsAndRejectsBadFiles | internal/repositories/deployment_repository_test.go | red: compile (undefined: models.Deployment) |
| T03 | R22, R32, R34 | TestRunRepositoryAppendsAndReadsIndexTraceAndOutput | internal/repositories/run_repository_test.go | red: compile (undefined: models.RunIndexEntry) |
| T04 | R27, R28, R34 | TestApprovalRepositoryReadsS27FilesAndSavesSorted | internal/repositories/approval_repository_test.go | red: compile (undefined: NewApprovalRepository) |
| T05 | R12 | TestCheckSchedulerEntryRejectsControlCharacters | internal/adapters/deployer_test.go | red: compile (undefined: adapters.SchedulerEntry, adapters.CheckSchedulerEntry) |
| T06 | R12, R08 | TestRenderCrontabBlockQuotesPathsAndEscapesPercent | internal/adapters/crontab_deployer_test.go | red: compile (undefined: adapters.RenderCrontabBlock) |
| T07 | R10, R11 | TestReplaceManagedBlockKeepsOtherLinesAndRefusesBrokenBlocks | internal/adapters/crontab_deployer_test.go | red: compile (undefined: adapters.ReplaceManagedBlock, adapters.ErrManagedBlockBroken) |
| T08 | R10 | TestCrontabDeployerInstallBacksUpAndWritesThroughStdin | internal/adapters/crontab_deployer_test.go | red: compile (undefined: adapters.NewCrontabDeployer) |
| T09 | R14 | TestCrontabDeployerReturnsProgramErrors | internal/adapters/crontab_deployer_test.go | red: compile (undefined: adapters.SchedulerProgramError) |
| T10 | R16 | TestCrontabDeployerUninstallRemovesOnlyOurBlock | internal/adapters/crontab_deployer_test.go | red: compile (undefined: adapters.NewCrontabDeployer) |
| T11 | R13 | TestRenderLaunchdPlistMatchesTheContract | internal/adapters/launchd_deployer_test.go | red: compile (undefined: adapters.RenderLaunchdPlist, adapters.CalendarInterval) |
| T12 | R13, R14 | TestLaunchdDeployerBootsOutThenBootstraps | internal/adapters/launchd_deployer_test.go | red: compile (undefined: adapters.NewLaunchdDeployer) |
| T13 | R38 | TestFakeDeployerKeepsEntriesInTheForgeStore | internal/adapters/fake_deployer_test.go | red: compile (undefined: adapters.NewFakeDeployer, adapters.FakeSchedulerFile) |
| T14 | R18, R19 | TestFileRunLockIsExclusive | internal/adapters/deployer_run_lock_test.go | red: compile (undefined: adapters.NewFileRunLock) |
| T14b | R19 | TestFileRunLockReplaceStaleIsCompareAndSwap | internal/adapters/deployer_run_lock_test.go | red: compile (undefined: adapters.NewFileRunLock) |
| T15 | R09, R13 | TestPlanScheduleChoosesCalendarOrMinuteTick | internal/services/deploy_service_schedule_test.go | red: compile (undefined: PlanSchedule, adapters.CalendarInterval) |
| T16 | R17 | TestDueFireTimeUsesCatchUpWindowAndLastFire | internal/services/deploy_service_schedule_test.go | red: compile (undefined: DeployService, models.Deployment) |
| T17 | R01, R08 | TestDeployInstallsEntryAndSavesCanaryDeployment | internal/services/deploy_service_test.go | red: compile (undefined: DeployEntryID, models.DeployTargetLocalCron) |
| T18 | R02, R05 | TestDeployRejectsBadTargetAndUnsupportedTriggers | internal/services/deploy_service_test.go | red: compile (undefined: apperrors.ErrDeployTriggerUnsupported) |
| T19 | R03 | TestDeployRequiresVerifyAndSimulationGates | internal/services/deploy_service_test.go | red: compile (undefined: NewDeployService) |
| T20 | R04 | TestDeployRefusesL3ForFinancialOrUnansweredIrreversibleActions | internal/services/deploy_service_test.go | red: compile (undefined: apperrors.ErrDeployAutonomyRefused) |
| T21 | R06 | TestDeployChecksNodeAndCompiledProject | internal/services/deploy_service_test.go | red: compile (undefined: apperrors.ErrDeployDependencyUnavailable, apperrors.ErrCompiledWorkflowNotFound) |
| T22 | R07 | TestDeployRefusesWhenAlreadyDeployedAndReplacesUndeployed | internal/services/deploy_service_test.go | red: compile (undefined: apperrors.ErrAlreadyDeployed) |
| T23 | R12 | TestDeployRejectsPathsWithControlCharacters | internal/services/deploy_service_test.go | red: compile (undefined: DeploySettings) |
| T24 | R14, R11 | TestDeployMapsSchedulerFailuresAndBlocksThePhase | internal/services/deploy_service_test.go | red: compile (undefined: apperrors.ErrSchedulerFailed) |
| T25 | R15 | TestDeployUninstallsWhenSavingFails | internal/services/deploy_service_test.go | red: compile (undefined: apperrors.ErrSavingDeployment) |
| T26 | R16, R35 | TestUndeployRemovesEntryAndMarksUndeployed | internal/services/deploy_service_test.go | red: compile (undefined: apperrors.ErrDeploySchedulerMismatch, apperrors.ErrLoadingDeployment) |
| T27 | R17, R18 | TestStartRunScheduledSkipsWhenNotDueWithoutTouchingFiles | internal/services/deploy_service_run_test.go | red: compile (undefined: models.RunIndexEntry) |
| T28 | R18, R21, R22 | TestStartRunRunsNodeAndRecordsTheOutcome | internal/services/deploy_service_run_test.go | red: compile (undefined: models.RunStatusSucceeded) |
| T29 | R22 | TestStartRunMapsExitCodesWhenSummaryIsMissing | internal/services/deploy_service_run_test.go | red: compile (undefined: models.RunStatusFailed) |
| T30 | R22 | TestStartRunRedactsNodeOutputBeforeSaving | internal/services/deploy_service_run_test.go | red: compile (undefined: DeployService) |
| T31 | R19 | TestStartRunHonoursAndTakesOverTheRunLock | internal/services/deploy_service_run_test.go | red: compile (undefined: apperrors.ErrRunInProgress, models.RunStatusSkipped) |
| T31b | R39, R40 | TestStartRunRefusesWhenRequiredSecretsAreMissing | internal/services/deploy_service_run_test.go | red: compile (undefined: apperrors.ErrRunSecretMissing) |
| T32 | R20 | TestStartRunRefusesWhenNotDeployedOrSpecChanged | internal/services/deploy_service_run_test.go | red: compile (undefined: apperrors.ErrDeployedSpecChanged, apperrors.ErrDeploymentNotFound) |
| T33 | R23 | TestStartRunReportsMissingNodeAsDependencyUnavailable | internal/services/deploy_service_run_test.go | red: compile (undefined: apperrors.ErrDeployDependencyUnavailable) |
| T34 | R24, R25 | TestCanaryRunsCountAndPassTheCanaryGate | internal/services/deploy_service_run_test.go | red: compile (undefined: models.RunOutcome, models.DeploymentStatusLive) |
| T35 | R25 | TestCanaryGateFailureKeepsCanaryStatus | internal/services/deploy_service_run_test.go | red: compile (undefined: models.DeploymentStatusCanary) |
| T36 | R26 | TestAutoApprovalOnlyAfterCanaryForL2AndL3 | internal/services/deploy_service_run_test.go | red: compile (undefined: models.ApprovalDeciderAutonomy) |
| T37 | R27 | TestListPendingApprovalsSortsAndMarksExpired | internal/services/approval_service_test.go | red: compile (undefined: NewApprovalService, models.ApprovalFile) |
| T38 | R28, R30 | TestDecideApprovalChangesOnlyPendingEntries | internal/services/approval_service_test.go | red: compile (undefined: apperrors.ErrApprovalAlreadyDecided, apperrors.ErrApprovalExpired) |
| T39 | R29 | TestDecisionInputsAreValidated | internal/services/approval_service_test.go | red: compile (undefined: models.ApprovalDecision) |
| T40 | R28, R31, R20 | TestDecideRunHoldsTheLockAndResumesTheRun | internal/services/deploy_service_run_test.go | red: compile (undefined: models.RunTriggerResume) |
| T41 | R32, R33 | TestRunQueryServiceListsLatestEntriesAndBuildsLogs | internal/services/run_query_service_test.go | red: compile (undefined: NewRunQueryService, apperrors.ErrRunNotFound) |
| T42 | R36 | TestDeployMapperBuildsDTOs | internal/mappers/deploy_mapper_test.go | red: compile (undefined: ToDeploymentDTO, dtos.DeploymentDTO) |
| T43 | R01, R02, R36 | TestDeployCommandPrintsSummaryAndJSON | internal/cli/deploy_command_test.go | red: compile (undefined: newDeployCommand) |
| T44 | R16 | TestUndeployCommandPrintsResult | internal/cli/deploy_command_test.go | red: compile (undefined: newUndeployCommand) |
| T45 | R17, R32, R36 | TestRunsCommandListsRunsAndStartsOne | internal/cli/runs_command_test.go | red: compile (undefined: newRunsCommand) |
| T46 | R33 | TestLogsCommandNeedsOneRunIDAndPrintsLog | internal/cli/logs_command_test.go | red: compile (undefined: newLogsCommand) |
| T47 | R27, R28, R29 | TestApprovalCommandsListApproveAndReject | internal/cli/approvals_command_test.go | red: compile (undefined: newApprovalsCommand, newApproveCommand, newRejectCommand) |
| T48 | R01, R10, R17, R21 | (e2e) deploy with FORGE_DEPLOYER=crontab and a script as FORGE_CRONTAB_COMMAND | tests/e2e/wave_06_e2e_test.go | not written here: e2e handed to wire-wave-6 (S53), as `.claude/rules/testing.md` says |
| T49 | R21, R22, R28, R32, R33 | (e2e) FORGE_DEPLOYER=fake, compiled fixture with a human node | tests/e2e/wave_06_e2e_test.go | not written here: e2e handed to wire-wave-6 (S53) |
| T50 | R10, §4.3 | TestManagedBlockMarkersMatchWholeLinesOnly | internal/adapters/crontab_deployer_test.go | red: compile (undefined: adapters.ReplaceManagedBlock, adapters.RemoveManagedBlock) |
| T51 | R16, §4.3 | TestCrontabDeployerUninstallOfTheOnlyBlockWritesAnEmptyCrontab | internal/adapters/crontab_deployer_test.go | red: compile (undefined: adapters.NewCrontabDeployer) |
| T52 | R10, D21 | TestCrontabDeployerInstallStopsWhenTheBackupCannotBeWritten | internal/adapters/crontab_deployer_test.go | red: compile (undefined: adapters.NewCrontabDeployer) |
| T53 | R13, R14, R01 | TestDeployAgainAfterASchedulerFailureRecovers | internal/services/deploy_service_test.go | red: compile (undefined: adapters.SchedulerProgramError) |
| T54 | R37 | TestLoadDeployConfigNeedsAHomeForTheLaunchdDefault | internal/config/deploy_config_test.go | red: compile (undefined: LoadDeployConfig, DeployerCrontab) |
| T55 | R18, R35 | TestStartRunFailsClosedWhenLastFireCannotBeSaved | internal/services/deploy_service_run_test.go | red: compile (undefined: apperrors.ErrSavingDeployment) |
| T56 | R19, §4.3 | TestStartRunRetriesWhenTheLockVanishesWhileChecked | internal/services/deploy_service_run_test.go | red: compile (undefined: DeployService) |
| T57 | R21 | TestNewLiveRunIDUsesUTCAndFailsOnBadRandomSource | internal/services/deploy_service_run_test.go | red: compile (undefined: NewLiveRunID, LiveRunIDPattern) |
| T58 | R18, R22 | TestStartRunReleasesTheLockWhenCancelled | internal/services/deploy_service_run_test.go | red: compile (undefined: models.RunStatusFailed) |
| T59 | R21, R35 | TestStartRunStopsWhenTheIndexCannotBeWritten | internal/services/deploy_service_run_test.go | red: compile (undefined: apperrors.ErrSavingDeployment) |
| T60 | R28, R39 | TestDecideRunChecksRequiredSecretsBeforeDeciding | internal/services/deploy_service_run_test.go | red: compile (undefined: apperrors.ErrRunSecretMissing) |
| T61 | R26, §4.4 | TestAutoApprovalStopsAfterTenRounds | internal/services/deploy_service_run_test.go | red: compile (undefined: models.RunStatusWaitingApproval) |
| T62 | R27, R30, R34 | TestApprovalRepositoryRejectsInconsistentApprovalFiles | internal/repositories/approval_repository_test.go | red: compile (undefined: NewApprovalRepository, apperrors.ErrDeployFileCorrupt) |
| T63 | D05, Q01 | TestCanaryRunsRequiredUsesTheIntentValueOrOne | internal/services/deploy_service_test.go | red: compile (undefined: CanaryRunsRequired) |

No row is green-before. 63 Go rows are red. T48 and T49 are e2e rows handed to S53 and are not written by this spec.

## New rows (not in spec section 7)

| row | source | proves |
|---|---|---|
| T50 | finder E05 | markers match whole lines: a block whose id starts with ours (`forge-1a2b3c4d5e6f0`) and a marker quoted inside a user comment are never replaced, removed or counted as broken |
| T51 | finder E07 | uninstalling the only block runs `crontab -` with empty stdin; never `crontab -r` |
| T52 | finder E08 | a backup that cannot be written stops install before `crontab -` runs |
| T53 | finder E10, E40 | after a scheduler failure blocked phase deploy (no deployment.json), a second deploy installs again, starts the phase and saves the canary deployment |
| T54 | finder E16 | HOME blank + launchd + no FORGE_LAUNCH_AGENTS_DIR → ErrInvalidInput naming FORGE_LAUNCH_AGENTS_DIR; crontab and an explicit folder work |
| T55 | finder E23 | a failed `last_fire_at` save after the lock is taken fails closed: ErrSavingDeployment, no node run, lock released |
| T56 | finder E26 | a lock that vanishes between a refused TryAcquire and ReadHolder is tried once more; node runs once |
| T57 | finder E27, E46 | `NewLiveRunID` uses UTC for a non-UTC clock, matches `LiveRunIDPattern`, fails on a failing or short random source; StartRun then runs nothing and leaves no lock |
| T58 | finder E29 | a cancelled run returns the context error, releases the lock and writes a final `failed` entry with error code `cancelled` |
| T59 | finder E30 | a failed index append stops the run before node with ErrSavingDeployment (cause kept), lock released |
| T60 | finder E34 | approve with a required secret missing fails with ErrRunSecretMissing before the decision is written; the approval stays pending |
| T61 | finder E36 | after 10 auto-approval rounds the run ends `waiting_approval` with 10 auto-approvals and a warning |
| T62 | finder E37 | an approval file with run_id ≠ file name, two entries for one node, an unknown status or an unparseable time is ErrDeployFileCorrupt; an empty payload saves as valid JSON |
| T63 | finder E39 | `CanaryRunsRequired`: 0 and negative → 1, nil intent → 1, other values unchanged (no upper clamp) |

## Edge-case decisions (finder cases not fully in section 7)

- E01 `no crontab for`: covered by T08 (empty crontab, empty backup). Exit 1 with other stderr is covered by T09 ("list fails with other stderr"). A localized `no crontab for` message is out of scope: R10 names the English text, and a translated message fails closed as a SchedulerProgramError.
- E02 no trailing newline and other lines: covered by T07.
- E03 install twice: covered by T07 (every case also checks that a second replace changes nothing).
- E04 broken block: covered by T07, T10 (uninstall) and T24.
- E05 prefix ids, marker in a comment: new row T50. CRLF line endings are out of scope, because `crontab -l` prints LF lines on every supported system. A CR in our own entry is refused by T05.
- E06 backup overwritten on every install: out of scope by design. §4.2 defines `deploy/crontab.backup` as "the crontab text before the last change", so overwriting it is the contract.
- E07 uninstall of the only block: new row T51.
- E08 backup write fails: new row T52. The temp-file-and-rename rule is checked by T08 (only the backup is left in the folder).
- E09 `crontab -` fails after the backup: covered by T09 ("write fails" keeps the backup) and T24 (exit 9, phase blocked, no deployment.json).
- E10 bootstrap failed, then redeploy: new row T53.
- E11 `&` and `<`: covered by T11. Non-ASCII text is covered by T11 (a `/Users/jürgen/…` path stays as it is). XML-invalid C0 control characters other than LF, CR and NUL (for example `\x01`) are out of scope: §4.3 limits `CheckSchedulerEntry` to LF, CR and NUL. Such paths do not occur in practice. Follow-up: widen `CheckSchedulerEntry` in a later spec if needed.
- E12 spaces, `'`, `%`, `$` and backticks in paths and environment values: covered by T06 (three cases, including environment values).
- E13 control characters in the node path or PATH: covered by T05 and T23 (node path with NUL).
- E14 relative or differently spelled FORGE_DIR: out of scope for S51. `DeploySettings` holds absolute paths and `DeployEntryID` hashes the string it is given. S53 wiring must pass a cleaned absolute FORGE_DIR. Resolving symlinks would read the disk inside a pure function.
- E15 the forge executable moves after deploy: out of scope. Documentation note for the built doc: redeploy after moving or upgrading `forge`.
- E16 HOME unset: new row T54. UID 0 is out of scope: `os.Getuid` is passed through, and root's own `gui/0` domain is the user's choice.
- E17 Berlin vs New_York: covered by T15.
- E18 same offsets, other names: covered by T15 (`Atlantic/Reykjavik` vs `UTC`, `Europe/Paris` vs `Europe/Berlin`).
- E19 machine zone changes after deploy: out of scope. The mode is fixed at install (R09). Documentation note: redeploy after moving the machine to another zone.
- E20 DST spring-forward gap: covered by T16 (`30 2 * * *` in New_York on 2027-03-14 fires at 03:00 EDT, the S10 rule).
- E21 `last_fire_at` in the future: covered by T16. R17 applied literally means not due, which fails closed.
- E22 window boundaries: covered by T16 (a fire exactly at now − 5 m is not due, a fire exactly at now is due).
- E23 `last_fire_at` save fails: new row T55.
- E24 no schedule text, no zone: covered by T18 (two cases, both S10 errors, exit 2).
- E25 holder without `started_at` or in the future: covered by T31 (missing → stale and taken over; future → held, skipped).
- E26 lock vanishes: new row T56 (between TryAcquire and ReadHolder). Vanishing between ReadHolder and ReplaceStale is covered by T14b ("vanished holder" → false) and T31 (false → skipped).
- E27 random source errors: new row T57. An id collision in the same second is out of scope: 24 random bits plus the one-run lock.
- E28 process killed mid-run, phantom `running` row: out of scope. R19 defines only the lock takeover. Marking an abandoned run is a follow-up for S55 monitors. The stale lock itself is covered by T31.
- E29 cancel during the node run: new row T58.
- E30 index append failure: new row T59. A truncated line cannot happen, because FileStore's `AppendFile` keeps no part of failed data (S02). A corrupt index read by `forge runs` is covered by T41.
- E31 huge or non-UTF-8 output, a secret split across a boundary: out of scope. S18 caps each stream at 16 MiB, and redaction runs on the whole text at once, so there is no boundary inside one attempt.
- E32 run id: uppercase hex, trailing newline, empty, unicode digits, `../`: covered by T39 (cases added) and T41 (`../state`).
- E33 reason length in runes, `\r`, spaces only: covered by T39 (500 `é` accepted, 501 refused, `\r` refused, spaces refused).
- E34 decision written, then the resume fails: new row T60 for the secret check. A missing node after the decision is out of scope: node is found by `LookPath` at deploy (R06), and a later removal is rare. The run is then `failed` with `node_unavailable` (T33).
- E35 auto-approval of an expired entry: covered by T36 (case "entry expired": nothing decided, D12 wins over R26).
- E36 10 rounds exhausted: new row T61.
- E37 inconsistent approval files: new row T62.
- E38 canary run left waiting, then resumed: covered by T34 (waiting neither counts nor resets) and T40 (a resumed canary run counts).
- E39 `canary_runs` 0, negative, large: new row T63.
- E40 redeploy after live or after a blocked deploy phase: covered by T22 (undeployed after deploy passed → phase running again) and T53.
- E41 undeploy save fails, then retry: covered by T26 (case "save fails after the uninstall, retry works").
- E42 corrupt or old `schema_version` in every deploy file: covered by T02 (missing, 0), T03 (index and trace lines, version 2), T04 (version 2), T13 (`fake_scheduler.json` not JSON or without `schema_version`) and T62.
- E43 flags and arguments: covered by T18 (`--target ""`, `Local-Cron`), T41 (limit 0, -1, 1001), T43 (`--target ""`), T44 (extra argument, `--json` on undeploy), T45 (`--limit abc`, extra arguments to `runs` and `runs start`), T46 (0 or 2 run ids) and T47 (approve with 0 or 2 run ids, reject without `--reason`).
- E44 `not a fire time` every minute in `scheduler.log`: out of scope (no log rotation in v1). Documentation note for the built doc.
- E45 failed run → exit 0: covered by T29 and T40 (reject → failed, no error), as Q03 says.
- E46 non-UTC clock: covered by T57. The `.000Z` approval time format is covered by T36 and T38.
- E47 `--json` gives one object only: covered by T43, T45, T46 and T47 (`deployCommandRequireOneJSONObject`).
- E48 blank secret, values never shown: covered by T31b (blank value counts as missing; the value never reaches the index, the log or the error).

## Decisions taken while writing the tests (D?? until merged)

- D?? · 2026-12-09 · S51: a scheduled tick that is not due returns a zero `RunOutcome` (empty `RunID`) and no error. `forge runs start` prints `not a fire time` when `RunID` is empty · source: default (spec R17 names no outcome field; T16, T27, T45) · by: feature-tdd
- D?? · 2026-12-09 · S51: the crontab line writes environment values in the entry's sorted order (`FORGE_DIR`, `FORGE_NODE_COMMAND`, `FORGE_PROJECT_DIR`, `PATH`). The unsorted order in the §4.2 crontab example is treated as a typo, because `SchedulerEntry.Environment` is "KEY=VALUE, sorted" and the plist example is sorted · source: spec §4.3 (T06) · by: feature-tdd
- D?? · 2026-12-09 · S51: plist interval dicts use the key order the §4.2 text gives (Month, Day, Weekday, Hour, Minute), not the Hour/Minute/Weekday order of the §4.2 example. The plist ends with `</plist>\n` · source: spec §4.2 text (T11) · by: feature-tdd
- D?? · 2026-12-09 · S51: the crontab deployer creates the backup folder when it is missing (the first deploy runs before `deploy/` exists), and it returns an error without running `crontab -` when the backup cannot be written · source: spec R10, D21 (T08, T52) · by: feature-tdd
- D?? · 2026-12-09 · S51: uninstalling the last block writes an empty crontab with `crontab -`; Forge never runs `crontab -r` · source: spec §4.3 program calls (finder E07; T51) · by: feature-tdd
- D?? · 2026-12-09 · S51: a block marker is a whole line, `# BEGIN <id>` alone or followed by a space, and `# END <id>`. A longer id, or a marker inside other text, is not a marker · source: default (finder E05; T50) · by: feature-tdd
- D?? · 2026-12-09 · S51: `LoadDeployConfig` returns `ErrInvalidInput` naming `FORGE_LAUNCH_AGENTS_DIR` when launchd is selected, that variable is empty and `HOME` is blank. With crontab or fake, a blank `HOME` is fine · source: default (finder E16; T54) · by: feature-tdd
- D?? · 2026-12-09 · S51: a run timeout shows up as `NodeRunner.Run` returning `context.DeadlineExceeded` while the caller's context is still alive. That is what S18's runner does, and it maps to error code `timeout`. Spec E23's "ExitCode -1" is a signal kill, which maps to `runtime_exit_-1` · source: S18 `whyRunStopped`, S34 compile precedent (T29) · by: feature-tdd
- D?? · 2026-12-09 · S51: a cancelled run (caller context cancelled) returns the context error unchanged, releases the lock and appends a final `failed` entry with error code `cancelled` · source: default (finder E29; T58) · by: feature-tdd
- D?? · 2026-12-09 · S51: when `ReadHolder` returns `fs.ErrNotExist` after a refused `TryAcquire`, the run tries `TryAcquire` once more · source: default (finder E26; T56) · by: feature-tdd
- D?? · 2026-12-09 · S51: a lock holder without `started_at` is stale (it is taken over like garbage). A holder whose `started_at` is in the future counts as fresh (held), which fails closed · source: default (finder E25; T31) · by: feature-tdd
- D?? · 2026-12-09 · S51: a failed save of `last_fire_at`, or a failed append of the `running` index entry, stops the run before node with `ErrSavingDeployment` and releases the lock (fail closed: no duplicate or untracked run) · source: spec R35 (finder E23, E30; T55, T59) · by: feature-tdd
- D?? · 2026-12-09 · S51: `DecideRun` checks the required secrets (R39) after the spec-hash check and before writing the decision, so a missing secret leaves the approval pending and a retry still works · source: default, same reason as E49 (finder E34; T60) · by: feature-tdd
- D?? · 2026-12-09 · S51: automatic approval (R26) never decides an entry whose `timeout_at` is not after now. D12 (fail closed) wins over R26's "every pending entry" · source: spec D12 (finder E35; T36) · by: feature-tdd
- D?? · 2026-12-09 · S51: the approval repository rejects as `ErrDeployFileCorrupt` an approval file whose `run_id` is not its file name, that has two entries for one node, has an unknown status, has an unparseable `requested_at` or `timeout_at`, or has no `schema_version`. An entry with an empty payload saves as valid JSON · source: default (finder E37; T62) · by: feature-tdd
- D?? · 2026-12-09 · S51: the reject reason is counted in runes (at most 500). `\r` counts as a line break, and spaces only count as blank. An unknown decision is `ErrInvalidInput` field `decision` · source: spec R29 (finder E33; T39) · by: feature-tdd
- D?? · 2026-12-09 · S51: `CanaryRunsRequired` has no upper clamp, and a nil intent gives 1 · source: spec D05 (finder E39; T63) · by: feature-tdd
- D?? · 2026-12-09 · S51: the lock content names the new run's id, so the run id is created before the lock is taken · source: spec R19 skip reason `run <id> is still running` (T28) · by: feature-tdd
- D?? · 2026-12-09 · S51: approval times in DTOs are reformatted to RFC 3339 seconds in UTC (`2026-12-02T18:00:03.000Z` → `2026-12-02T18:00:03Z`), following the §4.7 DTO rule; `forge approvals` prints that form · source: spec §4.7, §4.8 (T42, T47) · by: feature-tdd
- D?? · 2026-12-09 · S51: argument errors (`--limit abc`, extra arguments, 0 or 2 run ids, `reject` without `--reason`) exit 2 before any service call, as other commands do. Unknown flags are only required to fail before the service · source: spec R29, R32, §4.8 (finder E43; T45–T47) · by: feature-tdd
- D?? · 2026-12-09 · S51: service tests use a real S03 `PhaseService` and S04/S05 fakes that embed the real services, so the hashes are real. Command tests use fake services, as spec §5 file 25 says · source: spec §5, §7 (all service and command rows) · by: feature-tdd
