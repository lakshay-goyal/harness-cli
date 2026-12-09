# S69 · Pipeline orchestrator: what was built

`forge new "<goal>"` runs the whole pipeline (intake, research, design, build, verify, simulate) and pauses at each user
gate. `forge resume` continues from the first of those six phases that has not passed, and `forge research` re-runs
research from scratch. The pipeline never deploys. It ends with the hint `forge deploy --target local-cron`.

## Commands
| command | args | flags | prints |
|---|---|---|---|
| `forge new` | `"<goal>"` (exactly 1) | `--answers file`, `--use-defaults` | one progress line per step |
| `forge resume` | none | `--answers file` | same |
| `forge research` | none | `--answers file` | same |

Lines (costs with 2 decimals; control characters become `?`):
```
[1/6] intake started · total $0.00
[1/6] intake passed · phase $0.42 · total $0.42
[3/6] design paused · phase $0.31 · total $1.13 · pick a variant with "forge design pick <a|b|c>", then run "forge resume"
[4/6] build stopped · phase $0.10 · total $1.23 · build_node_failed
Stopped after research · total $0.82
Done: workflow verified and simulated · total $2.95 · next: forge deploy --target local-cron
```
`--answers` uses `adapters.NewAnswerFilePrompter`, so a missing, blank or folder path fails before any service call.
Without the flag, the terminal prompter is used. The commands are not registered in `root_command.go` yet. The
wire-wave-9 spec (S71) does that, and it also builds `NewPipelineService` in `app.go` (spec section 8).

## Files by layer
- model: `internal/models/pipeline.go` (modes, statuses, `PipelineRequest`, `PipelineStepData`, `PipelineResult`,
  `PipelineStepPhases()`)
- errors: `internal/apperrors/pipeline_errors.go` (`ErrPipelineAlreadyStarted` 4, `ErrPipelinePaused` 5,
  `ErrPipelinePhaseBlocked` 7, `ErrPipelineCancelled` 10, `ErrPreparingPipeline` 1)
- service: `internal/services/pipeline_service.go` holds the feature function `RunPipeline`, which `RunNew`, `Resume`
  and `RunResearch` call. Below it are the six step methods, the sign question, the events and
  `PipelineProjectName`. `pipeline_service_guards.go` holds the request checks, the "already started" check,
  `NextPipelinePhase`, `checkPhaseAfterStep` and `PipelineResumeHint`. Spec section 5's `pipeline_steps.go` was merged
  into these two files (D39).
- cli: `internal/cli/new_command.go` (also the progress printer and the prompter choice), `resume_command.go`,
  `research_command.go`

## Rules
- Request checks run before anything is written: mode, then goal (`new` only: not blank, 500 runes at most), then
  `stop_after` (blank or one of the six phases, exact match), then prompter, then sink. A failure is exit 2.
- `forge new`: when there is no project, it is created with `PipelineProjectName(FORGE_PROJECT_DIR)`. Any of the six
  phases not `pending` gives exit 4.
- Resume starts at the first phase that is not `passed`. A missing or unknown status counts as not passed.
- Steps: intake (interview once, then ask the confirm "sign?" question with default `no`, then `SignIntent`); research
  (`StartPhase`, `ResetFacets` for `forge research` only, facets, quote checks for blank or `unverified` claims, gaps,
  then `DecideGaps` unless research already passed); design (`RunDesign(ctx, 3, prompter)`); build; verify
  (`VerifyUntilGreen`); simulate (`SimulatePhase` 7d with faults and seed 1, then `CollectAcceptance` for that run).
- After each step, the pipeline reads `state.json`. A step error passes through unchanged. If the phase is `passed`, the
  run goes on. If it is `running` or `pending`, the run pauses with exit 5. Any other status stops it with exit 7.
- Ctrl-C before a step gives exit 10. For `forge new` the check runs before the project is created.
- Events (`pipeline_step`, `pipeline_finished` and S07 `phase_changed` when a step changed its phase's status) go to
  the caller's sink and to the event log. A failing receiver logs a warning and the run goes on. A nil event log is
  skipped.
- Cost: total = `state.BuildCostUSD`. Phase cost = total after the step minus total before it, never below 0.

## Data on disk
The pipeline adds no file of its own. It reads `.forge/state.json`, the phase services write their own files, and its
events go to the S07 event log the wiring passes in.

## How to try it
`go test ./internal/services/... ./internal/cli/... ./internal/apperrors/... -run 'Pipeline|RunNew|Resume|RunResearch|ResearchStep|NewCommand|ResearchCommand'`

## Tests
- `internal/services/pipeline_steps_test.go`, `pipeline_service_test.go`, `pipeline_service_fakes_test.go`
- `internal/cli/new_command_test.go`, `resume_command_test.go`, `research_command_test.go`
- `internal/apperrors/pipeline_errors_test.go`
- T24 to T28 (end-to-end through the real binary) are handed to wire-wave-9 (S71).

## Deviations
- The six-phase list is `models.PipelineStepPhases()`, a function, not `var PipelinePhases`. `models.PipelinePhases()`
  already exists as the eight-phase gate table, and a package variable would be global mutable state.
- `forge research` calls `StartPhase(research)` once, at the start of the research step, before `ResetFacets`. That
  matches R11's order without starting the phase twice.
- `IntakeRequest.AnswersFlagGiven` is set when `AnswersPath` is not blank.
- `forge research` ends with `pipeline_finished` status `stopped_after` (phase research).
- A stopped event carries the error text in `message`. A paused event carries the hint.
