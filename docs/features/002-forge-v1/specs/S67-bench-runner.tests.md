# S67 · Bench runner: test manifest

Written by `feature-tdd` (steps 2–7) on 2026-12-09, branch `feature/002-S67-bench-runner`. Do not hand-edit; re-run the skill if the spec changes.

Status was taken with `go test -gcflags=-e -count=1 ./internal/services/ ./internal/repositories/ ./internal/cli/`.
All three packages fail to compile, and every compile error is `undefined:` on an S67 name (0 other errors), so every row in them is red.
- `internal/services`: undefined `models.BenchRunOptions`, `models.BenchRun`, `models.BenchTaskRun`, the `BenchTaskStatus*`, `BenchRunStatus*` and `BenchInfraReason*` constants, `BenchWorkspace`, `PlanBenchWorkspace`, `BuildBenchEnvironment`, `BuildBenchExecCommand`, `RedactBenchOutput`, `CountBenchEventLines`, `ClassifyBenchTaskOutcome`, `BenchInfraBlockedTasks`, `BenchStopAfterPhase`, `BenchRunnerService`, `BenchRunnerDependencies`, `BenchRunnerSettings`, `NewBenchRunnerService`, `repositories.NewBenchRunRepository`, and 10 of the 11 `apperrors` bench errors.
- `internal/repositories`: undefined `NewBenchRunRepository`, `BenchRunFolder`, `BenchTaskFolder`, `models.BenchRun`, `models.BenchTaskRun`, `models.CurrentBenchRunSchemaVersion`, `apperrors.ErrUnsupportedBenchRunVersion` …
- `internal/cli`: undefined `newBenchCommand`, `services.NewBenchRunnerService`, `services.BenchRunnerService`, `models.BenchRun`, `models.BenchRunOptions`, `apperrors.ErrBenchTasksInfraFailed`, `apperrors.ErrBenchRunCancelled`, `apperrors.ErrNoBenchTasks` …

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R13 | TestPlanBenchWorkspacePutsPersonaOutsideTheWorkspace | internal/services/bench_isolation_test.go | red: compile (undefined: PlanBenchWorkspace, BenchWorkspace) |
| T02 | R15 | TestBuildBenchEnvironmentKeepsOnlyAllowlistedVariables | internal/services/bench_isolation_test.go | red: compile (undefined: BuildBenchEnvironment) |
| T03 | R14 | TestBuildBenchExecCommandPassesTheGoalAfterDoubleDash | internal/services/bench_isolation_test.go | red: compile (undefined: BuildBenchExecCommand, BenchStopAfterPhase) |
| T04 | R19 | TestRedactBenchOutputScrubsSecretValues | internal/services/bench_isolation_test.go | red: compile (undefined: RedactBenchOutput) |
| T05 | R18 | TestCountBenchEventLinesAcceptsOnlyJSONObjects | internal/services/bench_isolation_test.go | red: compile (undefined: CountBenchEventLines) |
| T06 | R17, R18 | TestClassifyBenchTaskOutcomeFollowsTheTable | internal/services/bench_isolation_test.go | red: compile (undefined: ClassifyBenchTaskOutcome, models.BenchTaskStatus*) |
| T07 | R11, R12, R23 | TestBenchRunRepositorySavesAndFindsRunFile | internal/repositories/bench_run_repository_test.go | red: compile (undefined: NewBenchRunRepository, models.BenchRun) |
| T08 | R23 | TestFindBenchRunWithUnknownSchemaVersionReturnsUnsupported | internal/repositories/bench_run_repository_test.go | red: compile (undefined: apperrors.ErrUnsupportedBenchRunVersion) |
| T09 | R13 | TestSaveBenchPersonaWritesYAMLThatS59CanRead | internal/repositories/bench_run_repository_test.go | red: compile (undefined: NewBenchRunRepository) |
| T10 | R13 | TestSaveBenchTaskMarkersWritesOnlyMarkerAndKeep | internal/repositories/bench_run_repository_test.go | red: compile (undefined: NewBenchRunRepository) |
| T11 | R01 | TestRunBenchWithBadOptionsReturnsInvalidInput | internal/services/bench_runner_service_test.go | red: compile (undefined: models.BenchRunOptions, NewBenchRunnerService) |
| T12 | R02, R03 | TestRunBenchWithMissingBinaryReturnsForgeBinaryUnavailable | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrForgeBinaryUnavailable) |
| T13 | R04, R05 | TestLoadBenchTasksMapsRepositoryErrors | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrBenchTasksNotFound, ErrLoadingBenchTasks) |
| T14 | R06, R07 | TestLoadBenchTasksFiltersByIDOrCategory | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrNoBenchTasks) |
| T15 | R08 | TestLoadBenchTasksRejectsBadEnumsAndPersonas | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrInvalidBenchTask) |
| T16 | R09, R07 | TestRunTasksWithDuplicateIDsReturnsInvalidBenchTask | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrInvalidBenchTask) |
| T17 | R10, R12, R13, R14, R15, R19, R20, R23, R24 | TestRunBenchRunsEveryTaskInItsOwnFolder | internal/services/bench_runner_service_test.go | red: compile (undefined: NewBenchRunnerService, models.BenchRunStatusCompleted) |
| T18 | R12 | TestRunBenchSavesRunningRunFileBeforeTheFirstTask | internal/services/bench_runner_service_test.go | red: compile (undefined: models.BenchRunStatusRunning, BenchTaskStatusPending) |
| T19 | R17, R18, R19, R24 | TestRunBenchWithInfraFailureReturnsInfraFailedWithTheRun | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrBenchTasksInfraFailed) |
| T20 | R18 | TestRunBenchCountsPolicyRefusalAsCompleted | internal/services/bench_runner_service_test.go | red: compile (undefined: models.BenchTaskStatusCompleted) |
| T21 | R16, R23, R24 | TestRunBenchCancelledMidRunMarksRemainingTasksCancelled | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrBenchRunCancelled) |
| T22 | R22 | TestRunBenchNeverRunsMoreTasksThanParallelism | internal/services/bench_runner_service_test.go | red: compile (undefined: NewBenchRunnerService) |
| T23 | R21, R25 | TestRunBenchWithFailingStorageReturnsSavingError | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrSavingBenchRun, models.BenchInfraReasonWorkspaceFailed) |
| T24 | R11 | TestRunBenchWithExistingRunIDReturnsBenchRunExists | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrBenchRunExists) |
| T25 | R20 | TestRunBenchRecordsWallTimeFromTheClock | internal/services/bench_runner_service_test.go | red: compile (undefined: NewBenchRunnerService) |
| T26 | R26 | TestBenchRunCommandPrintsSummaryAndPassesFlags | internal/cli/bench_command_test.go | red: compile (undefined: newBenchCommand, models.BenchRun) |
| T27 | R24, R26 | TestBenchRunCommandPrintsSummaryBeforeInfraError | internal/cli/bench_command_test.go | red: compile (undefined: newBenchCommand, apperrors.ErrBenchTasksInfraFailed) |
| T28 | R01, R26 | TestBenchRunCommandWithBadFlagsExits | internal/cli/bench_command_test.go | red: compile (undefined: newBenchCommand, services.NewBenchRunnerService) |
| T29 | R27 | TestBenchCommandWithoutSubCommandPrintsHelp | internal/cli/bench_command_test.go | red: compile (undefined: newBenchCommand) |
| T30 | R28 | TestBenchInfraBlockedTasksListsEveryTaskNotCompleted | internal/services/bench_isolation_test.go | red: compile (undefined: BenchInfraBlockedTasks) |
| T31 | R14, R19, R23 | TestBenchRunWithFakeForgeBinaryWritesRunFolder | tests/e2e/wave_08_e2e_test.go | not written here: e2e handed to wire-wave-8 (S68), per testing.md. Note for S68: the printed `FORGE_DIR` must be `<run-dir>/job-search-agent/workspace/.forge` (D02/D18), not the older `…/forge` in §7 |
| T32 | R17, R24 | TestBenchRunWithDependencyFailureExitsNine | tests/e2e/wave_08_e2e_test.go | not written here: e2e handed to wire-wave-8 (S68) |
| T33 | R23 (new; finder E28) | TestFindBenchRunWithCorruptFileReturnsAnError | internal/repositories/bench_run_repository_test.go | red: compile (undefined: NewBenchRunRepository, apperrors.ErrUnsupportedBenchRunVersion) |
| T34 | R08, §4.6 (new; finder E20, E21) | TestRunTasksWithUnsafeTasksReturnsInvalidBenchTask | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrInvalidBenchTask) |
| T35 | R01 (new; finder E06, E07, E08, E10, E11) | TestRunTasksAcceptsOptionsAtTheirLimits | internal/services/bench_runner_service_test.go | red: compile (undefined: models.BenchRunOptions) |
| T36 | R27 (new; finder E44) | TestBenchCommandWithUnknownSubCommandOrHelpFlagDoesNotRun | internal/cli/bench_command_test.go | red: compile (undefined: newBenchCommand) |
| T37 | R10, R11 (new; finder E24, E26) | TestRunBenchWithBrokenRunIDSourcesReturnsPreparingBenchRun | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrPreparingBenchRun) |
| T38 | R11 (new; finder E26, E29) | TestFindBenchRunWithUnreadableFileKeepsTheReadError | internal/repositories/bench_run_repository_test.go | red: compile (undefined: NewBenchRunRepository) |
| T39 | R04, R05, R07 (new; finder E17, E18) | TestLoadBenchTasksFromRealFolders | internal/services/bench_runner_service_test.go | red: compile (undefined: apperrors.ErrNoBenchTasks, NewBenchRunnerService) |
| T40 | R10, R11 (new; finder E25, E46; spec E33) | TestRunBenchTwiceWritesTwoRunFolders | internal/services/bench_runner_service_test.go | red: compile (undefined: NewBenchRunnerService) |

Fakes: `internal/services/bench_runner_service_fakes_test.go` holds a scripted process runner, a stepping clock, a memory store that can fail chosen writes or `FileExists`, a canned task repository, and the fixture builder. Every new package-level name uses the prefixes `benchRunner…`, `benchIsolation…`, `benchRunTest…` or `benchRunCommand…`; before adding them I grepped every package and none clashed.
T22 also runs under `-race` (spec §10, `make test-race`).

## Edge cases from edge-case-finder (step 2)

| finder id | decision |
|---|---|
| E01 | **Decision (see D??-1).** On a timeout `ProcessRunner.Run` returns no output, so the timed-out task saves empty `stdout.jsonl` and `stderr.log` files. T19 asserts that. Spec E25's "stdout so far saved" cannot hold without changing S18, which is outside S67's Owns cell. |
| E02 | Covered: T21 (tasks that never started are `cancelled` with exit -1; `RunBounded` leaves their slots empty, so the service needs a post-pass). |
| E03 | Covered: T06 ("a per-task cancel that is not the run's is a start failure"; cancelled run beats timeout) and T21 (Ctrl-C → `cancelled`, not `start_failed`). |
| E04 | Covered: T06 row "10 killed by a signal". |
| E05 | Covered: T06 row "1 cancelled run beats a timeout". |
| E06 | New row T35: the inclusive limits parallel 1 and 8, timeout 1m and 6h, a 100-byte filter and a 40-character label. T11 covers the outside values. |
| E07 | T11 (34 three-byte runes = 102 bytes, tab, newline, DEL, `\x01`, invalid UTF-8 → `filter`) and T35 (printable unicode passes). See D??-2. |
| E08 | T11 (upper case, leading `-`, 41 characters, unicode, spaces only → `label`) and T35 (40 characters, digits and dashes pass). See D??-2. |
| E09 | Covered: T11 "out empty". |
| E10 | T11 ("out/" and "./out" fail) and T35 (a space, unicode and a nested folder pass). |
| E11 | T11 ("out equal to the Forge folder", "inside") and T35 (sibling `.forge-x` passes; a Forge folder outside the project lets `.forge` pass). |
| E12 | Covered: T23 "start run.json save fails" (`ErrSavingBenchRun`, no child). A symlink escaping the project is out of scope: LocalFileStore's root confinement is S01's job, not S67's. |
| E13 | Out of scope: settings are built by wiring (S68, spec §8 says `abs()`). The service's contract says the settings paths are absolute. |
| E14 | Covered: T01, T03, T17 (project folder `/work/bench project`). |
| E15 | Covered: T12 "both blank" (exit 9, no panic). |
| E16 | Covered: T12 "bare name is relative to the project, not PATH" and "relative binary that exists is run by its absolute path". |
| E17 | New row T39 on real folders: a missing folder is exit 3, an empty folder is `ErrNoBenchTasks` (exit 3), and a file given as the folder is `ErrLoadingBenchTasks` (exit 1). |
| E18 | T39 "empty folder": `ErrNoBenchTasks` with a blank `Filter` and the absolute folder as `Source`. The message wording is the implementer's choice. |
| E19 | Covered: T13 "invalid task skipped by the filter still fails". |
| E20 | New row T34: `RunTasks` rejects an id that is not S59's id shape `^[a-z0-9][a-z0-9-]*$` (`../escape`, `a/b`, empty, `.`, upper case) with `ErrInvalidBenchTask`. See D??-3. |
| E21 | New row T34: a nil persona and an unknown category passed straight to `RunTasks` give `ErrInvalidBenchTask`, with no panic. |
| E22 | Out of scope: a NUL byte or an over-long request makes `Start` fail, which is already `error_infra`/`start_failed` (T06 row 3). Real tasks come from S59 YAML. Adding a new guard is not in R08. |
| E23 | Covered: T15 "blank request" (whitespace and newlines only). |
| E24 | New row T37 "random source too short" → `ErrPreparingBenchRun`, nothing written. |
| E25 | New row T40: two runs with different random bytes in the same second get two run ids and two folders. The collision case is T24. |
| E26 | New rows T37 ("run exists check fails" → `ErrPreparingBenchRun` wrapping the store error) and T38 (the repository returns the raw exists error). See D??-4. |
| E27 | Out of scope (known gap): no resume or repair of a run left `running` after a crash. `FindBenchRun` returns such a file as it is (T07 round trip keeps any status). Recorded for S66 and S70. |
| E28 | New row T33: truncated, empty or non-object JSON is an error (never a zero run, never `fs.ErrNotExist`). A missing or 0 `schema_version` is `ErrUnsupportedBenchRunVersion`. |
| E29 | New row T38: an unreadable `run.json` keeps the raw read error and never matches `fs.ErrNotExist`. |
| E30 | Covered: T23 ("persona write fails", "persona and task.json writes fail"). The partial task folder is left on disk; `task.json` is the commit marker. |
| E31 | T23 "stdout.jsonl save fails": the task keeps its classified status, the final `run.json` is still saved, and `ErrSavingBenchRun` (exit 1) is returned. See D??-5. |
| E32 | Covered: T23 "task.json and the final run.json fail" (the error names the first failed save, `task.json`; counts are still right). |
| E33 | Covered: T23 "persona and task.json writes fail" (the run is `incomplete`, but the error is `ErrSavingBenchRun`, exit 1, which beats exit 9). See D??-5. |
| E34 | T04 "a secret holding another secret is replaced whole (longest first)". Out of scope: secrets that contain JSON-escaped characters (`"` or `\`). API keys are `[A-Za-z0-9_-]`, so their JSON form equals their raw bytes. |
| E35 | Covered: T04 (exactly 8 bytes is scrubbed, 7 is not, an empty value changes nothing). |
| E36 | Covered: T17 (the secret sits inside a JSONL event; the task is still `completed` with 3 event lines, and the saved files hold `[redacted]`). Lines are counted and classified on the raw stdout first, then redacted. |
| E37 | Covered: T05 (CRLF, no final newline, a line over 64 KiB, and a BOM line, which is not a JSON object → not well formed). |
| E38 | Covered: T05 (leading spaces, `null`, `1`, `"x"`, `{}`, two objects on one line). |
| E39 | Covered: T06 "5 exit 10 of the child itself" and T20 (exit 10 → `completed`, run completed, no error). |
| E40 | Covered: T25 (a clock in another time zone gives a UTC id and UTC times; a clock going back gives wall 0). See D??-6. |
| E41 | Covered: T22 under `-race` (the fake runner, the clock and the store share mutexes; each task has its own result slot). |
| E42 | Covered: T28 (`--parallel -1`, `--task-timeout 0` and `-5m` → exit 2 via the service guard; `2.5`, `two`, `abc` and `90` → Cobra parse error, exit 1) and T11 (timeout 0, -5m, parallel -1). |
| E43 | T27 "no run" (a nil run prints no summary) and T26 (the status column is aligned after the longest id). Display width of unicode ids is out of scope: S59 ids are ASCII. |
| E44 | New row T36 (unknown sub-command and `run -h`). See D??-7. |
| E45 | Covered: T17 (the fixture has no `.forge` / `state.json` and the run completes). See D??-8. |
| E46 | Covered: T40 and T24. |
| E47 | Out of scope: S18's process runner owns `WaitDelay` and grandchild pipes. Classification uses only the context error and the run error (T06). |
| E48 | Covered: T15 "persona" (`CheckPersona` is the only persona guard) and T09 (persona saved as is). |
| E49 | Covered: T02 "a set but empty path variable is passed as is and never becomes the project folder". See D??-9. |
| E50 | Covered: T02 "a malformed entry is dropped and the last duplicate wins". See D??-9. |
| E51 | Covered: T02 (the §4.3 example drops a parent `FORGE_DIR`, `FORGE_PROJECT_DIR`, `FORGE_DEPLOYER=live` and `TMPDIR`) and T17. |
| E52 | Out of scope: Windows; env names are case-sensitive on macOS and Linux. |
| CROSS-SPEC line 80 | Out of scope for tests: whether `RunTasks` is safe for concurrent calls (S70 `--workers`) is a documentation item for the build stage. The service keeps no per-call state in its struct. |
