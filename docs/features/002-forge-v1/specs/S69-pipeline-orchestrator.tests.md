# S69 · Pipeline orchestrator: test manifest

Written by `feature-tdd` (steps 2–7) on 2026-12-09, branch `feature/002-S69-pipeline-orchestrator`. Do not hand-edit; re-run the skill if the spec changes.

Status was taken with `go test -gcflags=-e -count=1 ./internal/services/ ./internal/cli/ ./internal/apperrors/`.
All three packages fail to compile, and every compile error is `undefined:` on an S69 name (0 other errors), so every row written in them is red.
- `internal/services`: undefined `PipelineService`, `PipelineDependencies`, `PipelineSettings`, `NewPipelineService`, `PipelineProjectName`, `NextPipelinePhase`, `PipelineResumeHint`, `PipelineSignQuestionID`, `models.PipelineRequest`, `models.PipelineStepData`, the `models.PipelineMode*`, `PipelineEventType*`, `PipelineStepStatus*` and `PipelineStatus*` constants, and `apperrors.ErrPipelineAlreadyStarted`, `ErrPipelinePaused`, `ErrPipelinePhaseBlocked`, `ErrPipelineCancelled`, `ErrPreparingPipeline`.
- `internal/cli`: undefined `newNewCommand`, `newResumeCommand`, `newResearchCommand`, `newPipelineProgressPrinter`, `models.PipelineRequest`, `models.PipelineResult`, `models.PipelineStepData`, the pipeline constants, `apperrors.NewErrPipelinePaused`, `apperrors.NewErrPipelinePhaseBlocked`.
- `internal/apperrors`: undefined `NewErrPipelineAlreadyStarted`, `NewErrPipelinePaused`, `NewErrPipelinePhaseBlocked`, `NewErrPipelineCancelled`, `NewErrPreparingPipeline`.

Before committing, the test-writer checked the tests in a throwaway copy outside the worktree. That copy had a reference implementation of §4, and none of that code was committed. All 44 test functions passed against it, and 11 single-defect mutations each turned at least one test red. Two examples: phase cost no longer clamped, and StopAfter ignored. So the rows are red because the production code is missing, not because of test bugs.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R02 (E03, E04, EC27, EC28) | TestPipelineProjectNameMakesASimpleName | internal/services/pipeline_steps_test.go | red: compile (undefined: PipelineProjectName) |
| T02 | R05, R06 | TestNextPipelinePhaseReturnsFirstPhaseNotPassed | internal/services/pipeline_steps_test.go | red: compile (undefined: NextPipelinePhase) |
| T03 | R15 | TestPipelineResumeHintNamesTheCommandForEachPhase | internal/services/pipeline_steps_test.go | red: compile (undefined: PipelineResumeHint) |
| T04 | R01 (E01, E02, E25, EC22) | TestRunPipelineWithBadRequestReturnsInvalidInput | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineRequest, NewPipelineService) |
| T05 | R02, R03 (E05, E06) | TestRunNewInitsProjectOnlyWhenNoneExists | internal/services/pipeline_service_test.go | red: compile (undefined: apperrors.ErrPipelineAlreadyStarted, NewPipelineService) |
| T06 | R04, R07, R09, R10, R12, R19 (E31) | TestRunNewRunsEveryPhaseInOrderAndNeverDeploys | internal/services/pipeline_service_test.go | red: compile (undefined: PipelineSignQuestionID, models.PipelineStatusFinished) |
| T07 | R08 (E12, E13) | TestRunPipelineIntakeStepSkipsInterviewWhenIntentExists | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineModeResume) |
| T08 | R09, R15 (E14) | TestRunNewWithSignAnsweredNoPausesAtIntake | internal/services/pipeline_service_test.go | red: compile (undefined: apperrors.ErrPipelinePaused) |
| T09 | R13 (E15, E16, E18, E19, E21, E23, EC14, EC20, EC39, EC42) | TestRunNewPassesStepErrorsThroughUnchanged | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineStepStatusStopped) |
| T10 | R14, R15, R16 (E17, E20) | TestRunNewChecksThePhaseAfterEveryStep | internal/services/pipeline_service_test.go | red: compile (undefined: apperrors.ErrPipelinePaused, apperrors.ErrPipelinePhaseBlocked) |
| T11 | R17 (E22) | TestRunNewCancelledBetweenStepsReturnsCancelled | internal/services/pipeline_service_test.go | red: compile (undefined: apperrors.ErrPipelineCancelled) |
| T12 | R18 (E24) | TestRunPipelineStopsAfterTheRequestedPhase | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineStatusStoppedAfter) |
| T13 | R05, R06 (E07, E08, E09, EC11, EC12, EC38) | TestResumeStartsAtTheFirstPhaseNotPassed | internal/services/pipeline_service_test.go | red: compile (undefined: NewPipelineService) |
| T14 | R10, R11 (E10, E11, E27, EC23) | TestRunResearchResetsFacetsAndRefreshesGaps | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineModeResearch) |
| T15 | R10 (D11) | TestResearchStepVerifiesEveryUnverifiedClaim | internal/services/pipeline_service_test.go | red: compile (undefined: NewPipelineService) |
| T15b | R10 (E33) | TestResearchStepSkipsDecideWhenResearchAlreadyPassed | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineStatusStoppedAfter) |
| T15c | R27 (E34) | TestRunNewEmitsPhaseChangedWhenAStepMovesItsPhase | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineStepStatusStarted, models.PipelineStepStatusPassed) |
| T16 | R20, R22 (E32, EC29) | TestRunNewEmitsCostPerPhase | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineStepData) |
| T17 | R21 (E26, EC36) | TestRunNewContinuesWhenTheSinkFails | internal/services/pipeline_service_test.go | red: compile (undefined: PipelineSettings, NewPipelineService) |
| T18 | R01 (E30, EC30) | TestRunNewWithFailingRandomSourceReturnsPrepareError | internal/services/pipeline_service_test.go | red: compile (undefined: apperrors.ErrPreparingPipeline) |
| T19 | R23, R26 (E28, EC26) | TestNewCommandPrintsProgressLines | internal/cli/new_command_test.go | red: compile (undefined: newNewCommand, models.PipelineStepData) |
| T20 | R23, R13 (EC47) | TestNewCommandExitsWithTheStepErrorCode | internal/cli/new_command_test.go | red: compile (undefined: apperrors.NewErrPipelinePaused, newNewCommand) |
| T21 | R25 (E29) | TestNewCommandWithMissingAnswersFileCallsNoService | internal/cli/new_command_test.go | red: compile (undefined: newNewCommand) |
| T22 | R24 | TestResumeCommandCallsResume | internal/cli/resume_command_test.go | red: compile (undefined: newResumeCommand) |
| T23 | R24 | TestResearchCommandCallsRunResearch | internal/cli/research_command_test.go | red: compile (undefined: newResearchCommand) |
| T24 | R04, R19 | TestNewRunsTheFullPipelineWithScriptedCore | tests/e2e/wave_09_e2e_test.go | not written here: e2e handed to wire-wave-9 (S71), per `.claude/rules/testing.md` |
| T25 | R05, R13 | TestResumeAfterPauseContinuesFromDesign | tests/e2e/wave_09_e2e_test.go | not written here: e2e handed to wire-wave-9 (S71) |
| T26 | R11 | TestResearchMarksLaterPhasesStale | tests/e2e/wave_09_e2e_test.go | not written here: e2e handed to wire-wave-9 (S71) |
| T27 | R10, R11 | TestResearchVerifiesQuotesWithThePythonExtractor | tests/e2e/wave_09_e2e_test.go | not written here: e2e handed to wire-wave-9 (S71; S31 T34) |
| T28 | R10, R11 | TestResearchVerifiesQuotesWithoutPython | tests/e2e/wave_09_e2e_test.go | not written here: e2e handed to wire-wave-9 (S71; S31 T35) |
| T29 | R05, R14, D03 (EC02, EC03) | TestNextPipelinePhaseTreatsMissingOrUnknownStatusAsNotPassed | internal/services/pipeline_steps_test.go | red: compile (undefined: NextPipelinePhase) |
| T30 | R14, R16, D03 (EC03) | TestRunNewTreatsAnUnknownPhaseStatusAfterAStepAsBlocked | internal/services/pipeline_service_test.go | red: compile (undefined: apperrors.ErrPipelinePhaseBlocked) |
| T31 | R02, R05, R14 (EC04, EC05, EC06, EC37) | TestRunPipelinePassesProjectAndStateErrorsThroughUnchanged | internal/services/pipeline_service_test.go | red: compile (undefined: NewPipelineService) |
| T32 | R03 (EC08, EC09) | TestRunNewOnAStartedProjectReturnsAlreadyStartedForAnyNonPendingPhase | internal/services/pipeline_service_test.go | red: compile (undefined: apperrors.ErrPipelineAlreadyStarted) |
| T33 | R07 (EC10) | TestResumeWithoutIntentInterviewsWithTheStateGoal | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineRequest) |
| T34 | §4.4 (EC13) | TestResumeAtResearchWithoutIntentReturnsIntentNotFound | internal/services/pipeline_service_test.go | red: compile (undefined: NewPipelineService) |
| T35 | R09, §4.5 (EC15) | TestRunNewSignQuestionAcceptsOnlyExactlyYes | internal/services/pipeline_service_test.go | red: compile (undefined: apperrors.ErrPipelinePaused) |
| T36 | R09 (EC16, EC45) | TestRunNewSignQuestionErrorPassesThrough | internal/services/pipeline_service_test.go | red: compile (undefined: PipelineSignQuestionID) |
| T37 | §4.5, D05, Q04 (EC17) | TestRunNewSignQuestionIsAConfirmWithDefaultNo | internal/services/pipeline_service_test.go | red: compile (undefined: PipelineSignQuestionID) |
| T38 | R17, R01 (EC18) | TestRunNewWithCancelledContextCreatesNoProject | internal/services/pipeline_service_test.go | red: compile (undefined: apperrors.ErrPipelineCancelled) |
| T39 | R17, R19 (EC19) | TestRunNewCancelledDuringTheLastStepStillFinishes | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineStatusFinished) |
| T40 | R18 (EC21) | TestRunPipelineStopAfterAPhaseThatAlreadyPassedRunsNoStep | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineStatusStoppedAfter) |
| T41 | R20 (EC31) | TestRunNewNeverReportsANegativePhaseCost | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineStepStatusPassed) |
| T42 | R13, R20 (EC33) | TestRunNewStoppedEventCarriesThePhaseCostSoFar | internal/services/pipeline_service_test.go | red: compile (undefined: models.PipelineStepStatusStopped) |
| T43 | R21 (EC35) | TestRunNewWithoutAnEventLogStillRuns | internal/services/pipeline_service_test.go | red: compile (undefined: PipelineSettings, NewPipelineService) |
| T44 | §4.7 (EC43) | TestNewCommandRefusesBadArgumentsAndAnswerPaths | internal/cli/new_command_test.go | red: compile (undefined: newNewCommand) |
| T45 | Q07, §4.7 (EC44) | TestResumeCommandRefusesArgumentsAndUseDefaults | internal/cli/resume_command_test.go | red: compile (undefined: newResumeCommand) |
| T46 | §4.7 (EC48) | TestPipelineProgressPrinterIgnoresOtherEventsAndBadData | internal/cli/new_command_test.go | red: compile (undefined: newPipelineProgressPrinter) |
| T47 | §4.6, D16 | TestPipelineErrorsHaveTheirExitCodesAndMessages | internal/apperrors/pipeline_errors_test.go | red: compile (undefined: NewErrPipelineAlreadyStarted, NewErrPipelinePaused, NewErrPipelinePhaseBlocked, NewErrPipelineCancelled, NewErrPreparingPipeline) |

Totals: 49 rows. 44 are written and red, 5 e2e rows (T24–T28) are handed to wire-wave-9, and 0 are green-before.
Shared fakes: `internal/services/pipeline_service_fakes_test.go`. It has one fake per step service, and they log calls in order into one shared `calls` list. The fakes move phases on a real S03 `PhaseService` built on `storage.NewMemoryFileStore()`, as §5 asks. The CLI fake `pipelineCommandFakeService` is in `internal/cli/new_command_test.go`. Every new package-level test name starts with `pipeline`.

## Edge cases from edge-case-finder (step 2)
The finder's ids E01–E49 are written here as EC01–EC49 so they do not clash with the spec's §6 ids.

| finder id | decision | where |
|---|---|---|
| EC01 | Out of test scope: this is a compile-level name clash. `models.PipelinePhases()` already exists (internal/models/project_state.go:68). The tests never reference the new six-phase list, and the implementer must give it another name (decision D??-1). | decision |
| EC02 | New row: a nil state from `CurrentState` gives intake and never panics. | T29 |
| EC03 | New rows: a missing record or an unknown status is not passed (T29). An unknown status after a step fails closed as blocked (T30). | T29, T30 |
| EC04 | New row: a failing post-step `CurrentState` is returned unchanged and the next step never runs. | T31 |
| EC05 | Covered by the same rule (decision D??-4): a failing state read at the start of new or resume is returned unchanged (T31 cases). A read at step start uses the same path. | T31 |
| EC06 | New row: a non-NotFound state error at the start of `new` passes through, and `InitProject` is not called. | T31 |
| EC07 | Out of scope: both goal limits are 500 runes (internal/requests/init_project_request.go:13, internal/requests/intake_request.go:12). `PipelineProjectName` always gives a valid simple name (T01). | — |
| EC08 | New row: intake `running`, intake `blocked` and design `stale` all return `ErrPipelineAlreadyStarted` naming that phase. | T32 |
| EC09 | Covered in T32: the message holds the resume hint and never the new goal, and state.json is unchanged. | T32 |
| EC10 | New row: resume with no intent interviews with the state goal. A blank state goal is rejected by S29's own `IntakeRequest.Validate` and passes through R13 (out of scope for S69). | T33 |
| EC11 | Covered by T13 (E08). | T13 |
| EC12 | Covered by T13 (stale design) and T07 (unsigned draft). The combination needs no extra row because the intake step does not look at the phase status. | T13, T07 |
| EC13 | New row: resume at research with intent.yaml deleted returns `ErrIntentNotFound` (exit 3). | T34 |
| EC14 | Covered as a T09 case ("signing fails"). | T09 |
| EC15 | New row: only exactly `[yes]` signs (table of 7 answers). | T35 |
| EC16 | New row: a prompter error passes through and is never read as a pause. | T36 |
| EC17 | New row: the sign question's shape, and its `Why` for a job-search intent and for an empty contract (no panic). | T37 |
| EC18 | New row: a context already cancelled before the run returns `ErrPipelineCancelled` naming intake, and no project is created (decision D??-5). | T38 |
| EC19 | New row: a cancel during the last, passing step still finishes the run (decision D??-6). | T39 |
| EC20 | Covered as a T09 case (E23, Ctrl-C inside a step). | T09 |
| EC21 | New row: StopAfter naming a phase that passed before the resume start runs no step and reports stopped_after (decision D??-7). | T40 |
| EC22 | Covered as T04 cases (`deploy`, `monitor`, `INTAKE`, `" research "`, `launch`). | T04 |
| EC23 | Covered as a T14 case (StopAfter intake in research mode still runs research). | T14 |
| EC24 | Out of scope: a goal in resume or research mode is ignored (decision D??-13). | decision |
| EC25 | The 500-rune boundary and a unicode goal are T04 cases. Invalid UTF-8 and control characters are out of scope: S29 owns goal content, and printing is sanitised (R26, T19). | T04 |
| EC26 | Covered by T19 (E28). | T19 |
| EC27 | Covered as T01 cases. When the cut to 60 leaves a trailing "-", it is trimmed again (decision D??-10). | T01 |
| EC28 | Covered as T01 cases (`""`, `"."`, `".."`, relative path). Making `FORGE_PROJECT_DIR` absolute is S71 wiring. | T01 |
| EC29 | Covered in T16: the run id matches `run-<UTC>-<6 hex>`. `NewLiveRunID` formats in UTC (internal/services/deploy_service.go:432). | T16 |
| EC30 | Covered by T18 (no project, no call, no event). | T18 |
| EC31 | New row: phase cost is clamped at 0 (decision D??-8). | T41 |
| EC32 | Out of scope: two-decimal formatting is `%.2f`, and T19 uses exact values. Rounding edge cases are a property of fmt. | — |
| EC33 | New row: the stopped event carries the cost the failing step spent. | T42 |
| EC34 | Out of scope: a typed-nil sink is a caller bug. R01 only promises a nil check, and the low risk is noted. | — |
| EC35 | New row: a nil `EventLog` is skipped (decision D??-9). | T43 |
| EC36 | Covered in T17 (table: sink fails / event log fails). | T17 |
| EC37 | Covered as a T31 case (`InitProject` fails with `ErrSavingProject`). | T31 |
| EC38 | Covered by T13 (E09 build `running` → resumes at build). | T13 |
| EC39 | Covered as a T09 case (step error although the phase passed: the error wins). | T09 |
| EC40 | Out of scope: re-running research on a running, blocked or passed phase is S03 `StartPhase` behaviour (stale marking is tested in T14 E10). | — |
| EC41 | Out of scope: in research mode `StartPhase` resets the phase to running, and T15b covers the skip. | T15b |
| EC42 | `FindClaims` and `VerifyClaims` failures are T09 cases. A mixed-case status is out of scope: D11 sends only blank or exactly `unverified`. | T09 |
| EC43 | New row: no goal, two goals, an unknown flag, a blank `--answers` and a folder as `--answers` all fail without a service call. The `accept` precedent is internal/cli/accept_command.go:57. | T44 |
| EC44 | New row: `forge resume` refuses an argument, `--use-defaults` and a missing answer file without a service call. | T45 |
| EC45 | The nil prompter is a T04 case. EOF from the terminal prompter is a prompter error (T36). | T04, T36 |
| EC46 | No action: an unexpected exit code from a step passes through unchanged (T09). | — |
| EC47 | Covered by T20 (`Error:` once on stderr). | T20 |
| EC48 | New row: the printer ignores other event types and data it cannot read. | T46 |
| EC49 | Hygiene, not a row: every new package-level test name starts with `pipeline`. Before writing, the test-writer grepped the services and cli packages and found no clash. | — |

T47 was added without a finder id. It follows the repo's convention that every new `apperrors/<domain>_errors.go` has a test of its exit codes, error codes and messages (see internal/apperrors/gap_errors_test.go).
