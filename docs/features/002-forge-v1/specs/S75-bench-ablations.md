# S75 · Bench ablations (named ablations that run to the end of the bench pipeline)

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 12 · **Depends on:** S54, S67, S69, S70, S72
- **Requirements covered:** REQ-C16
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §11.3 (00-prd.md:705) says: "Ablations answer whether research and verification pay for themselves. For example,
run ForgeBench without the research phase, or with L1 only, and compare." The paired A/B runner (S70) can compare two
Forge builds. But it cannot run one arm with a part of Forge switched off. Nothing names an ablation, nothing passes one
from `forge bench ab` through the bench runner (S67) to the child `forge exec` (S72), and the pipeline (S69) cannot run
without research or with a ladder of L0 and L1 only. A coverage audit found this PRD statement uncovered (decisions.md D27).
Today the CLI has only `init`, `status` and `version` (`internal/cli/init_command.go:16`, 06-context.md "Entry and
wiring"), so everything here extends earlier specs.

Switching a part off is not enough: the ablated arm must still reach the end of the bench pipeline, or the comparison
means nothing (decisions.md D30). Today three rules would stop it early. With no verified claim, gap analysis blocks
research (S37 R03, `specs/S37-gap-analysis.md:22`). A `rate_limit` that is not bound to a verified claim fails lint rule
L0-06, so no design variant can be picked (S23 R12, S38 D08). And a ladder that stops at L1 is a partial run that never
approves the verify gate (S54 D04, `specs/S54-verify-ladder.md:59`).

An ablation is also a safety risk. An ablated candidate that scores well must never be read as "ship this build". An
ablation must never switch off a safety check (use policy, tool gate, effect gate, L0-01…L0-05, L0-08, L0-09, autonomy),
and a relaxed check must never look like a pass (05-architecture.md §8.1 fail closed, line 123; decisions.md D30).

This spec adds a closed list of two ablations and carries the chosen one down the chain to the pipeline. It relaxes only
the checks that tie the design to research, and only the layers that the ablation removes. It records the ablation in
the A/B result, the scorecards, the event log, the audit and the gate notes. And it makes the A/B ship rule refuse an
ablated candidate.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL define exactly two ablations in `models.Ablations`, in this order: `no-research` and `l1-only`, each with a one-line description (§4.1). |
| R02 | WHEN `ExecRequest.Validate()` or `BenchABRequest.Validate()` runs THE SYSTEM SHALL accept `Ablation` blank or exactly equal (case-sensitive, not trimmed) to a name in `models.Ablations`; IF it is anything else THEN it SHALL return `ErrInvalidInput` (exit 2) with field `ablation` and reason `must be one of no-research, l1-only`, as the last rule of the table (exec rule 7, A/B rule 6). The request files loop over `models.Ablations` themselves; `requests` never imports `services`. |
| R03 | WHEN `RunAB` starts with a non-blank `Ablation` THE SYSTEM SHALL check it with `CheckAblationName` before the arm preflight; IF it is unknown THEN it SHALL return `ErrInvalidInput` field `ablation` (exit 2), and IF `BenchABDependencies.AblatedBenchRunner` is nil THEN it SHALL return `ErrAblationNotAvailable` (exit 1); in both cases without running any process and without writing any file. |
| R04 | WHILE an A/B run has an ablation THE SYSTEM SHALL run the baseline arm exactly as S70 R05 says (`BenchRunner.RunTasks`, label `ab-baseline`) and run the candidate arm with `AblatedBenchRunner.RunAblatedTasks(ctx, <S70 R05 options>, <ablation>, [task])` and the label `ab-candidate-<ablation>`. WHEN the ablation is blank THE SYSTEM SHALL call `BenchRunner.RunTasks` for both arms with the S70 labels, unchanged, and SHALL never use `AblatedBenchRunner`. |
| R05 | WHEN `RunAblatedTasks` is called THE SYSTEM SHALL run the S67 option and task guards and also check the ablation with `CheckAblationName`; IF it is not blank and unknown THEN it SHALL return `ErrInvalidInput` field `ablation` (exit 2) and write nothing. A blank ablation SHALL behave exactly like `RunTasks`; both methods SHALL call one private `runTasksWithAblation`, `RunTasks` with `""`. The `BenchRunnerService` interface SHALL stay as S67 defines it. |
| R06 | WHEN `RunAblatedTasks` starts a task's program with a non-blank ablation THE SYSTEM SHALL use `WithAblationArgument(BuildBenchExecCommand(…), ablation)`, which inserts `--ablation`, `<name>` right after the `exec` element; every other argv element, the environment and the timeout SHALL stay as S67 R14–R15 say. |
| R07 | WHEN a task of an ablated bench run ends THE SYSTEM SHALL add the attribute `ablation` to the S67 per-task `Info` log line; a run without an ablation SHALL log no `ablation` key. |
| R08 | WHEN `Exec` starts with a non-blank `Ablation` THE SYSTEM SHALL pick the pipeline from `ExecDependencies.AblatedPipelineServices[<ablation>]` instead of `PipelineService`, in step (2) of S72 together with the other inputs; WHEN `Ablation` is blank THE SYSTEM SHALL use `PipelineService` as S72 R03 says. |
| R09 | IF `Ablation` is not blank and the map is nil or has no pipeline for it THEN `Exec` SHALL write one `result` line with status `failed` (S72 R02 shape), call no pipeline, and return `ErrAblationNotAvailable` (exit 1) naming the ablation. |
| R36 | IF `Exec` gets a non-blank `Ablation` and `ExecInputOpener.BenchWorkspaceMarkerExists(ExecDependencies.ProjectDirectory)` reports no `.forge-bench-workspace` marker (S67 R13) THEN it SHALL write one `failed` result line, call no pipeline, and return `ErrInvalidInput` field `ablation` reason `is only allowed inside a ForgeBench task workspace` (exit 2); IF the check fails THEN S72's `ErrReadingExecInput` (exit 1) naming `--ablation`. This runs before R08, so an ablated gate can never reach a real project's deploy (§9 Q13). |
| R10 | WHEN `Exec` runs with an ablation THE SYSTEM SHALL emit one S07 event of type `ablation_applied` with data `{"ablation":"<name>","description":"<§4.1 text>"}` and the exec run id, through the same tee as the other exec events (event log and JSONL stdout), after the inputs are ready and before `RunPipeline`. IF either `Emit` fails THEN it SHALL log a warning and continue (S69 D14; S72 R13 still decides a stdout failure). |
| R11 | THE SYSTEM SHALL add `EventTypeAblationApplied = "ablation_applied"` and the payload `AblationAppliedData` to `internal/adapters/events.go`, and append the type at the end of `EventTypes` (thirteen types), so the S07 event log accepts the event (S07 R16). |
| R12 | WHEN the `no-research` pipeline's research step calls `RunFacets` THE SYSTEM SHALL run no facet, call no agent, log one `Info` line `ablation applied` (`ablation=no-research`, `skipped=research_facets`), and return an empty, non-nil claim list and no error. `ResetFacets` SHALL pass through to the wrapped service unchanged. |
| R13 | WHEN the ablated gap service's `LoadOrAnalyzeGaps(ctx, refresh)` or `AnalyzeGaps(ctx)` runs and `gaps.json` is missing or `refresh` is true THE SYSTEM SHALL call no agent and save, in this order, `research/reference.json` with zero steps, `research/brief.md` with the fixed §4.4 text, and `research/gaps.json` with zero gaps (schema version as S06), then return them with `Claims` empty and `Analyzed` false. WHEN `gaps.json` exists and `refresh` is false THE SYSTEM SHALL load and return the saved files like S37 R13. IF a save fails THEN it SHALL return S06's `ErrSavingResearch` naming the file (exit 1). |
| R14 | WHEN the ablated gap service's `DecideGaps(prompter)` runs on a gap list with zero gaps THE SYSTEM SHALL ask the prompter nothing, then call `PhaseService.AppendAudit` (kind `ablation_applied`, subject `research`, detail `research skipped by ablation no-research: 0 claims, 0 gaps; gaps_acknowledged decided by forge, not acknowledged by the user`, by `forge`), `RecordGate` (`gaps_acknowledged`, `approved`, decided by `verifier`, note `ablated (no-research): research skipped, zero gaps`) and `CompletePhase(research)`, and return their errors unchanged. |
| R15 | IF the ablated `DecideGaps` finds `gaps.json` missing THEN it SHALL return S06's `ErrResearchArtifactNotFound` (exit 3); IF research has already passed THEN S37's `ErrGapsAlreadyDecided` (exit 4); IF the list holds one or more gaps THEN `ErrAblatedResearchHasGaps` (exit 4) naming the count; in each case it SHALL record no gate and change no phase. |
| R16 | WHEN `loadDesignInputs` reads a reference with zero steps or a gap list with zero gaps THE SYSTEM SHALL return them as valid inputs (the same as "none recorded" in S38 R03) and never an error for being empty. |
| R17 | WHEN the rule built by `NewAblatedRateLimitClaimRule(models.AblationNoResearch)` checks a spec THE SYSTEM SHALL run the S23 L0-06 check and turn every `error` finding into a `warning` whose message starts with `ablated (no-research): ` followed by the S23 message; warnings, rule id and title SHALL stay unchanged. For any other name the rule SHALL behave exactly like `NewRateLimitClaimRule()`. |
| R18 | WHEN a traceability service built by `NewAblatedTraceabilityService(…, models.AblationNoResearch)` runs `ScoreMatrix` THE SYSTEM SHALL build every gap check as S47 R08–R12 say and also add the note `ablated (no-research): adopted gaps were not re-checked against research`, counted as `warn` (like S47 R12), so L4 is never `pass` only because research was skipped. A blank ablation SHALL behave exactly like `NewTraceabilityService`. |
| R19 | WHEN the `l1-only` pipeline calls `VerifyUntilGreen(ctx, request)` THE SYSTEM SHALL call `PhaseService.StartPhase(verify)` (errors returned unchanged, e.g. exit 5) and then the wrapped service with `CapVerifyTopLayer(request)`: `TopLayer` `L1` when it was blank, `L2`, `L3` or `L4`, unchanged when `L0` or `L1`; every other field stays. It SHALL log one `Info` line `ablation applied` (`ablation=l1-only`, `top_layer=L1`). |
| R20 | WHEN the wrapped call returns no error and a report whose verdict is `pass` or `pass_with_warnings` THE SYSTEM SHALL call `AppendAudit` (kind `ablation_applied`, subject `verify`, detail `L2, L3, L4 skipped: ablation l1-only; verify_thresholds decided on mandatory layers L0, L1`, by `forge`), then `RecordGate` (`verify_thresholds`, `approved`, decided by `verifier`, note `ablated (l1-only): verdict <verdict> on mandatory layers <report.MandatoryLayers joined with ", ">; L2, L3, L4 skipped (ablation)`), then `CompletePhase(verify)`, and return the wrapped results with the first error of these calls. |
| R21 | WHEN the wrapped call returns an error that is not a cancellation, or a report whose verdict is not `pass` or `pass_with_warnings`, THE SYSTEM SHALL append the same audit entry when a report came back, call `BlockPhase(verify, "<verdict, or the error's ErrorCode() when there is no report> (ablation l1-only): see the latest verify report")`, and return the wrapped report, blocked report and error unchanged (a `BlockPhase` error is logged, never returned instead). WHEN the error is a cancellation (`context.Canceled`, `context.DeadlineExceeded` or exit 10) THE SYSTEM SHALL change no phase and return the wrapped results unchanged, like S54 R16. |
| R22 | WHEN the `l1-only` decorator's `RunFixLoop(ctx, fixLoopRequest)` is called THE SYSTEM SHALL pass a copy whose `Verify` is `CapVerifyTopLayer(fixLoopRequest.Verify)` (other fields kept) and return the wrapped outcome and error unchanged, with no phase call. |
| R23 | WHEN `AblatedPipelineDependencies(dependencies, name, noResearch)` is called THE SYSTEM SHALL return a copy of `dependencies` in which, for `no-research`, `ResearchFacetService` is the R12 wrapper and `GapService`, `DesignService` and `FixLoopService` are the three services of `noResearch`; for `l1-only`, only `FixLoopService` is the R19–R22 wrapper (using `dependencies.PhaseService` and `dependencies.Logger`). Every other field SHALL be the same value. IF the name is blank or unknown THEN it SHALL return `ErrInvalidInput` field `ablation` (exit 2); IF `no-research` is asked and a `noResearch` service is nil THEN `ErrAblationNotAvailable` (exit 1). |
| R24 | WHEN `NewAblatedPipelineServices(dependencies, settings, noResearch)` is called THE SYSTEM SHALL return a map with one `PipelineService` per name in `models.Ablations`, each built with `NewPipelineService(<AblatedPipelineDependencies(…)>, settings)`; IF `AblatedPipelineDependencies` returns an error THEN it SHALL return nil and that error. |
| R25 | WHEN `ScoreRun` scores a task THE SYSTEM SHALL find the task's ablation with `TaskAblationFromEvents(events)` (the data of the `ablation_applied` events in `events.jsonl`). IF the request's `Ablation` is not blank and differs from the found one (including none found) THEN the task SHALL be `infra_blocked` with reason `ablation_mismatch:<want>/<found>`; IF a found name is not in `models.Ablations`, the event data does not decode, or two events name different ablations THEN `infra_blocked` with reason `unknown_ablation:<text>`. These checks run right after the `no_events` check of S66 §4.3. |
| R26 | WHEN a task's ablation is `l1-only` THE SYSTEM SHALL count it verified WHEN the latest verify report's verdict is `pass` or `pass_with_warnings` and its `MandatoryLayers` are not empty and contain no layer above `L1`, and set `VerifiedBasis` `ablated_mandatory_layers`; OTHERWISE (blank or `no-research`) it SHALL use S66 R11 unchanged and set `VerifiedBasis` `full_ladder` when verified. S66 R13 (false pass = verified, oracle checks, oracle failed) SHALL use this result, so the false-pass rate against the oracle measures what the ablation costs. |
| R27 | THE SYSTEM SHALL set `ScorecardTask.Ablation` to the task's ablation, and `Scorecard.Ablation` and `ScorecardHeadline.Ablation` (in `BuildScorecardHeadline`) to the one ablation all scored tasks share, `mixed` when they differ, and blank when none has one. |
| R28 | WHEN an A/B run has an ablation THE SYSTEM SHALL set `ABResult.Ablation` to it, and call `ScoreRun` with `ScoreRunRequest.Ablation` set to it for each candidate arm run and blank for each baseline arm run. |
| R29 | WHEN an ablated A/B run reaches the verdict `ship` or `must_not_ship` THE SYSTEM SHALL set the verdict to `ablated`, put the reason `candidate ran with ablation "<name>"; an ablated candidate is never shipped` first in `Reasons` (the S70 regressed-metric reasons follow), keep the headline and comparisons, save the result, and return it together with `ErrAblatedCandidateNotShippable` (exit 6). |
| R30 | WHEN an ablated A/B run ends with `no_headline`, `cancelled` or a scoring failure THE SYSTEM SHALL keep the S70 verdict and S70 error (6, 10 or 1) and still put the ablation reason of R29 first in `Reasons` before saving. IF saving fails THEN S70 R15 applies unchanged (`ErrSavingABResult`, exit 1). |
| R31 | THE SYSTEM SHALL log the ablation (`ablation=<name>`) on the A/B run start line and on the verdict line, and SHALL log no `ablation` key when it is blank. |
| R32 | WHEN the user runs `forge exec --ablation <name> …` or `forge bench ab --ablation <name> …` THE SYSTEM SHALL put the flag value into `ExecRequest.Ablation` or `BenchABRequest.Ablation` before `Validate`; both flags default to `""`. IF validation fails THEN the command SHALL call no service and return the error (exit 2). |
| R33 | WHEN `forge bench ab` prints an ablated result THE SYSTEM SHALL print the line `ablation:  <name> (candidate arm only)` after the `candidate:` line, `Verdict: ablated`, and the ablation reason first under `Reasons:`; with `--json` the `ABResultDTO` SHALL carry `"ablation"` and `"verdict": "ablated"`. A result without an ablation SHALL print exactly as S70 §4.7. |
| R34 | WHEN an ablated candidate's binary does not know `--ablation` (an older Forge) THE SYSTEM SHALL change nothing in S67's classification: the child's exit makes the arm `error_infra`, the pair is blocked, and R30 gives `no_headline` (exit 6) with the ablation reason. |
| R35 | THE SYSTEM SHALL never change, under any ablation, the use policy, the tool gate, the effect gate, the autonomy rule or lint rules L0-01…L0-05, L0-07…L0-09: the builders of R23 replace only the services named there, and the only lint rule with an ablated form is L0-06. |
| R37 | WHEN the deploy service built by `NewAblationGuardedDeployService(inner, phaseService)` runs `Deploy` THE SYSTEM SHALL read `PhaseService.CurrentState()` and, IF the latest record of gate `verify_thresholds` or of gate `gaps_acknowledged` has a note that starts with `ablated (` THEN return `ErrAblatedGateNotDeployable` (exit 5) naming that gate (`verify_thresholds` checked first), without calling the wrapped `Deploy`; IF `CurrentState` fails THEN it SHALL return that error unchanged without calling the wrapped `Deploy`. `Undeploy`, `StartRun` and `DecideRun` SHALL call the wrapped service unchanged. A later full `forge verify` or `forge research` without an ablation records a new gate without the note and clears the refusal. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The closed list is exactly the two examples the PRD gives: `no-research` and `l1-only`. | 00-prd.md:705; GAP-BRIEF S75 ("at least `no-research` and `l1-only`") |
| D02 | The ablation is applied to the candidate arm only; the baseline is the unablated reference on the same tasks, budget and order. | GAP-BRIEF S75; REQ-C16 ("applied to one arm"); research.md #1 |
| D03 | The ablated arm must run to the end of the bench pipeline (simulate), as far as the persona's gates allow. Only checks whose sole job is to tie the design to research (L0-06 rate-limit binding, the L4 adopted-gap re-check) and the layers the ablation removes are relaxed; each relaxation is recorded as `ablated` (a warning, an audit entry, a gate note), never as `pass`. | decisions.md D30 ("must let the ablated arm run to the end of the bench pipeline"; "each one recorded as `ablated` and never as `pass`"); decisions.md D25 (bench seeds reach simulate) |
| D04 | Safety checks never change: use policy, tool gate, effect gate, L0-01…L0-05, L0-08, L0-09, autonomy. The same service instances are reused; only the services R23 names are replaced. | decisions.md D30; 05-architecture.md §8 |
| D05 | Ablations are built at wiring time as separate service instances, and `forge exec` picks a whole pipeline per ablation. The ablation is never passed through `context` or a global. `pipeline_service.go`, `models/pipeline.go`, `verify_service.go`, `design_service.go` and `spec_lint_service.go` stay unchanged. | decisions.md D28 (decorator precedent, Owns rule); S65-research-staleness.md:251; S69-pipeline-orchestrator.md:161-187; simple-code rule (no hidden state) |
| D06 | `no-research` = no facets, no claims, and empty but valid research artifacts. Gap analysis then passes with zero gaps, and the `gaps_acknowledged` gate is recorded as decided by Forge with an `ablated` note and an audit entry, never as the user's acknowledgement. | decisions.md D30 ("gap service (S37)" in Owns; "recorded as `ablated` and never as `pass`"); S37 R23 ("a gap list with zero gaps passes … note `no gaps`"); S03 §4 `GateRecord.DecidedBy` user/verifier |
| D07 | L0-06 is relaxed by a second rule constructor used only in the no-research lint service; errors become warnings with an `ablated (no-research): ` prefix. `LintInput` is not changed (S84 owns lint inputs this wave). | decisions.md D30; S23 §4.5; S12 §4 `LintInput`, `Rule`; S28 R02 (rules passed at wiring) |
| D08 | `l1-only` runs the ladder as S54's partial run up to L1, so S54's own `MandatoryVerifyLayers("L1", …)` gives the mandatory set L0, L1 (or L0 on the fast path). The ablated fix-loop wrapper then decides the verify gate on that report's verdict. `verify_service.go` is not owned, so the ladder code is not changed; L2, L3, L4 are recorded as skipped (ablation) in the gate note and the audit (§9 Q03). | decisions.md D30 ("the layers the ablation removes are relaxed"); §9 Q03; S54 §4.3 (`MandatoryVerifyLayers`), R05, R17, D04; S21 R12 (a skipped mandatory layer blocks) |
| D09 | The scorecard counts an `l1-only` task as verified against its own mandatory set and labels it `ablated_mandatory_layers`, so S66's false-pass rate against the oracle becomes the measured cost of skipping L2–L4. | decisions.md D30 (scorecard files in Owns; "comparison … meaningless" otherwise); §9 Q03; S66 R11, R13 |
| D10 | The ablation is stored in structured fields: `ABResult.Ablation`, `Scorecard.Ablation`, `ScorecardTask.Ablation`, `ScorecardHeadline.Ablation` (all `omitempty`, so runs without an ablation keep S66/S70 JSON byte for byte), and the `ablation_applied` event joins S07's closed list. | decisions.md D30 (A/B model, scorecard model and event list in Owns); research.md #2 (report the configuration) |
| D11 | The scorecard trusts the event log and cross-checks it with the A/B request; a mismatch or an unknown name blocks the task (fail closed). | 05-architecture.md §8.1; S66 R05 (blocked reasons) |
| D12 | An ablated A/B run is labelled and refused: verdict `ablated` (never `ship`), the ablation reason first, exit 6. | §9 Q05; 06-contracts.md §3 (6 = a check ran and the candidate may not ship; S70 D04); research.md #3 |
| D13 | The runner gets a second one-method interface `AblatedBenchRunnerService` with its own constructor over the same struct; `BenchRunnerService` stays as S67 wrote it, so S67's command fake (not owned) still compiles. | S67 §4.6 (S67-bench-runner.md:350-377), S67 T26; 08-workflow.md:102 Owns |
| D14 | The flag goes right after `exec` in the child argv, so it is never read as part of the goal text after `--`. | S67 R14 (S67-bench-runner.md:32) |
| D16 | `forge exec --ablation` is refused outside a ForgeBench task workspace (S67's `.forge-bench-workspace` marker), so ablated gate approvals never exist in a project that can be deployed. | 05-architecture.md §8.1 fail closed; S67 R13 (marker); §9 Q13 |
| D17 | Defence in depth for R36: a deploy decorator refuses a project whose latest `verify_thresholds` or `gaps_acknowledged` approval carries an `ablated (` note, so an ablated approval cannot reach deploy even when someone runs `forge deploy` inside a bench workspace or creates the marker by hand (S51 R03 checks only that the gates are approved). It is a decorator in an owned file, like S65's. | 05-architecture.md §8.1 fail closed; decisions.md D28 (decorators around DeployService), D30; S51 R03 (`specs/S51-deploy-local-cron.md:26`); S65 `NewClaimCheckedDeployService` (`specs/S65-research-staleness.md:252`) |
| D15 | Names match exactly (case-sensitive, not trimmed); anything else is exit 2 at the request, the A/B service start, the runner and the builders. A missing ablated service is a wiring bug, exit 1. | 05-architecture.md §8.1; GAP-BRIEF S75; 06-contracts.md §3 (1 = bug) |

## 4. Contracts

### 4.0 Names used from earlier specs
S70: `requests.BenchABRequest`, `BenchABService.RunAB`, `BenchABDependencies`, `models.ABResult`, `ABVerdictShip`/`MustNotShip`/`NoHeadline`/`Cancelled`,
`ErrCandidateMustNotShip.RegressedMetrics`. S67: `BenchRunnerService`, `BenchRunnerDependencies`, `BenchRunnerSettings`, `models.BenchRunOptions`,
`BuildBenchExecCommand`, `runOneBenchTask`, `guardBenchRunOptions`. S72: `requests.ExecRequest`, `ExecService.Exec`, `ExecDependencies`.
S69: `PipelineService`, `PipelineDependencies`, `PipelineSettings`, `NewPipelineService`. S30: `ResearchFacetService`. S37: `GapService`,
`GapAnalysis`, `GapDependencies`, `ErrGapsAlreadyDecided`. S06: `ErrSavingResearch`, `ErrResearchArtifactNotFound`. S38: `DesignService`,
`loadDesignInputs`, `designInputs`. S62: `FixLoopService`, `FixLoopRequest`, `FixLoopOutcome`. S54: `requests.VerifyRequest`, `VerifyService`.
S47: `TraceabilityService`, `NewTraceabilityService`. S23: `lintrules.NewRateLimitClaimRule`, `RateLimitClaimRuleID`. S66: `Scorecard`,
`ScorecardTask`, `ScorecardHeadline`, `ScoreRunRequest`, `IsForgeVerified`, `BuildScorecardHeadline`. S03: `PhaseService`, `GateRecord`,
`AuditEntry`, `PhaseService.CurrentState`, `models.ProjectState`. S51: `DeployService` (`Deploy`, `Undeploy`, `StartRun`, `DecideRun`). S07: `adapters.Event`, `EventTypes`. Existing: `apperrors.NewErrInvalidInput` (`internal/apperrors/validation_errors.go:12`).

### 4.1 Model — `internal/models/ablation.go` (new; plain data, no methods)
```go
// Ablation names (PRD §11.3).
const (
    AblationNoResearch = "no-research"
    AblationL1Only     = "l1-only"
)

// Ablation is one named part of Forge that a bench arm can switch off.
type Ablation struct {
    Name        string
    Description string
}

// Ablations is the closed list, in the order the PRD names them. Never changed at run time.
var Ablations = []Ablation{
    {Name: AblationNoResearch, Description: "no research facets or claims; research passes with zero gaps, recorded as ablated"},
    {Name: AblationL1Only, Description: "verify runs layers L0 and L1 only; the verify gate decides on L0 and L1, recorded as ablated"},
}

// AblationMixed labels a scorecard whose tasks ran with different ablations.
const AblationMixed = "mixed"

// ABCandidateLabelPrefix starts the S67 run label of an ablated candidate arm: "ab-candidate-<name>".
const ABCandidateLabelPrefix = "ab-candidate-"

// AuditKindAblationApplied is the audit.jsonl kind written when an ablation relaxes a gate.
const AuditKindAblationApplied = "ablation_applied"

// Notes and labels that mark a relaxed check (never "pass").
const (
    AblationNotePrefix              = "ablated ("          // + "<name>): …"
    VerifiedBasisFullLadder         = "full_ladder"
    VerifiedBasisAblatedMandatory   = "ablated_mandatory_layers"
)
```

### 4.2 Event type — `internal/adapters/events.go` (extended)
```go
const EventTypeAblationApplied = "ablation_applied" // appended after EventTypeOutcomeCheck

// EventTypes gains EventTypeAblationApplied as its last (13th) entry.

// AblationAppliedData is the Data of an ablation_applied event.
type AblationAppliedData struct {
    Ablation    string `json:"ablation"`
    Description string `json:"description"`
}
```
Event line as `forge exec --json` prints it (S72 envelope); the same event goes to `.forge/events.jsonl`:
```json
{"schema_version":1,"kind":"event","seq":1,"event":{"at":"2026-12-09T09:00:00Z","run_id":"run-20261209T090000-a1b2c3","type":"ablation_applied","data":{"ablation":"no-research","description":"no research facets or claims; research passes with zero gaps, recorded as ablated"},"schema_version":1}}
```

### 4.3 Plan helpers and pipeline builders — `internal/services/ablation_plan.go` (new)
```go
const ablationTopLayer = "L1"

// FindAblation returns the ablation with exactly this name, and false when there is none.
func FindAblation(name string) (models.Ablation, bool)
// AblationNameList returns "no-research, l1-only" for messages.
func AblationNameList() string
// CheckAblationName returns nil for "" or a known name, else ErrInvalidInput field "ablation".
func CheckAblationName(name string) error
// WithAblationArgument returns a new argv with "--ablation", name inserted after argv[1]; "" returns a copy. Never modifies argv.
func WithAblationArgument(argv []string, name string) []string
// ABCandidateLabel returns "ab-candidate" for "" and "ab-candidate-<name>" otherwise.
func ABCandidateLabel(name string) string
// CapVerifyTopLayer returns a copy of request with TopLayer "L1" when it was "", "L2", "L3" or "L4".
func CapVerifyTopLayer(request requests.VerifyRequest) requests.VerifyRequest

// NoResearchServices are the services wiring builds with the no-research lint and traceability services (§8).
type NoResearchServices struct {
    GapService     GapService     // NewAblatedGapService(…, AblationNoResearch, …)
    DesignService  DesignService  // S80 NewDisclosingDesignService around NewDesignService with SpecLintService = the no-research lint service
    FixLoopService FixLoopService // NewFixLoopService over a VerifyService built with the no-research lint and traceability services
}

// AblatedPipelineDependencies returns a copy of dependencies with only the services the ablation names replaced (R23).
func AblatedPipelineDependencies(dependencies PipelineDependencies, name string, noResearch NoResearchServices) (PipelineDependencies, error)
// NewAblatedPipelineServices builds one pipeline per name in models.Ablations (R24). S85 calls it once.
func NewAblatedPipelineServices(dependencies PipelineDependencies, settings PipelineSettings, noResearch NoResearchServices) (map[string]PipelineService, error)

// researchSkippingFacetService runs no research facet (R12).
type researchSkippingFacetService struct { inner ResearchFacetService; logger *slog.Logger }
// l1OnlyFixLoopService caps verify at L1 and decides the verify gate on that report (R19–R22).
type l1OnlyFixLoopService struct { inner FixLoopService; phaseService PhaseService; logger *slog.Logger }
```
`internal/services/ablation_plan_deploy_guard.go` (new, in the `ablation_plan*` Owns glob):
```go
// NewAblationGuardedDeployService returns a DeployService that refuses Deploy while an ablated gate approval is the latest (R37).
func NewAblationGuardedDeployService(inner DeployService, phaseService PhaseService) DeployService
// latestAblatedGate returns the first of verify_thresholds, gaps_acknowledged whose latest record's note starts with models.AblationNotePrefix.
func latestAblatedGate(state *models.ProjectState) (gate string, note string)
```
Every method is one helper of at most 40 lines; `AblatedPipelineDependencies` is a plain `switch name`.

### 4.4 Ablated research — `internal/services/gap_service_ablation.go` (new, beside S37's `gap_service.go`)
```go
// NewAblatedGapService returns a GapService that writes empty research artifacts and never calls an agent.
// Only models.AblationNoResearch is accepted; any other name returns ErrInvalidInput field "ablation".
func NewAblatedGapService(dependencies GapDependencies, ablation string, logger *slog.Logger, currentTime func() time.Time) (GapService, error)

const ablatedResearchBrief = "# Research brief\n\nResearch was skipped by the ablation no-research. There are no claims, no reference steps and no gaps.\n"
```
Files it writes (through `GapDependencies.ResearchRepository`, gaps last as S37 R11):
```json
// research/reference.json (S06 R11 format)
{
  "schema_version": 1,
  "steps": []
}
// research/gaps.json
{"schema_version": 1, "gaps": []}
```
Gate record and audit line it writes (state.json `gates[]`, `audit.jsonl`):
```json
{"gate":"gaps_acknowledged","decision":"approved","decided_by":"verifier","decided_at":"2026-12-09T09:06:00Z","note":"ablated (no-research): research skipped, zero gaps"}
{"at":"2026-12-09T09:06:00Z","kind":"ablation_applied","subject":"research","detail":"research skipped by ablation no-research: 0 claims, 0 gaps; gaps_acknowledged decided by forge, not acknowledged by the user","by":"forge","schema_version":1}
```

### 4.5 Design inputs, L0-06, L4 — extended files
```go
// internal/services/design_service_inputs.go — loadDesignInputs keeps its S38 signature; R16 only.

// internal/services/lintrules/rate_limit_claim_rule.go
// NewAblatedRateLimitClaimRule returns L0-06 with errors turned into "ablated (<name>): " warnings for no-research only (R17).
func NewAblatedRateLimitClaimRule(ablation string) Rule

// internal/services/traceability_service.go
// NewAblatedTraceabilityService is NewTraceabilityService plus the R18 note for no-research.
func NewAblatedTraceabilityService(intentService IntentService, specService SpecService,
    researchRepository repositories.ResearchRepository, traceabilityRepository repositories.TraceabilityRepository,
    logger *slog.Logger, ablation string) TraceabilityService
```
`NewTraceabilityService` keeps its signature and calls the same struct with a blank ablation.
Example L0-06 finding under no-research: `{"rule_id":"L0-06","severity":"warning","node_id":"publish","path":"nodes[4].rate_limit","message":"ablated (no-research): rate_limit of publish must look like research://claims/C7"}`.

### 4.6 Scorecard — `internal/models/scorecard.go`, `bench_scorecard_service.go`, `scorecard_metrics.go` (extended)
```go
// models.Scorecard gains:      Ablation string `json:"ablation,omitempty"` // shared by every scored task; "mixed" when they differ
// models.ScorecardTask gains:  Ablation string `json:"ablation,omitempty"`
//                              VerifiedBasis string `json:"verified_basis,omitempty"` // full_ladder | ablated_mandatory_layers; "" when not verified
// models.ScorecardHeadline gains: Ablation string `json:"ablation,omitempty"` // set by BuildScorecardHeadline (R27)

// services.ScoreRunRequest gains: Ablation string // the ablation the runner applied; "" = read it from events only (forge bench score)

const (
    ScorecardBlockedAblationMismatchPrefix = "ablation_mismatch:" // + "<want>/<found>", found "none" when no event
    ScorecardBlockedUnknownAblationPrefix  = "unknown_ablation:"  // + the name, or "undecodable", or "conflicting"
)

// TaskAblationFromEvents returns the ablation named by the ablation_applied events ("" when none) or an error text (R25).
func TaskAblationFromEvents(events []adapters.Event) (name string, problem string)
// IsForgeVerifiedForAblation applies R26 and returns the basis ("" when not verified).
func IsForgeVerifiedForAblation(report *models.VerifyReport, ablation string) (verified bool, basis string)
// CommonAblation returns the shared ablation of tasks, "mixed" when they differ, "" when none has one.
func CommonAblation(tasks []models.ScorecardTask) string
```
`IsForgeVerified` keeps its S66 signature and behaviour (`IsForgeVerifiedForAblation(report, "")` calls it).

### 4.7 A/B, runner and exec — extended files
```go
// internal/models/ab_result.go
const ABVerdictAblated = "ablated" // never a ship verdict
// ABResult gains, after Candidate: Ablation string `json:"ablation,omitempty"` // applied to the candidate arm only
// internal/dtos/ab_result_dto.go: ABResultDTO gains the same field and tag; internal/mappers/ab_result_mapper.go copies it.

// internal/requests/bench_ab_request.go
// BenchABRequest gains: Ablation string // "" = none; rule 6
// internal/requests/exec_request.go
// ExecRequest gains:    Ablation string // "" = none; rule 7
// requireKnownAblation(field, name string) error — private, written once in exec_request.go, used by both request files.

// internal/services/bench_ab_service.go
// BenchABDependencies gains: AblatedBenchRunner AblatedBenchRunnerService // nil = ablation not wired
// internal/services/bench_ab_service_ablation.go (new)
func applyAblationToResult(result *models.ABResult, ablation string, verdictError error) error // R29, R30
func ablationReason(name string) string // `candidate ran with ablation "<name>"; an ablated candidate is never shipped`

// internal/services/bench_runner_service.go
type AblatedBenchRunnerService interface {
    RunAblatedTasks(ctx context.Context, options models.BenchRunOptions, ablation string, tasks []models.BenchTask) (*models.BenchRun, error)
}
func NewAblatedBenchRunnerService(dependencies BenchRunnerDependencies, settings BenchRunnerSettings) AblatedBenchRunnerService

// internal/services/exec_service.go
// ExecDependencies gains: AblatedPipelineServices map[string]PipelineService // from NewAblatedPipelineServices; nil = none wired
//                         ProjectDirectory string // absolute FORGE_PROJECT_DIR (R36)
// ExecInputOpener gains:  BenchWorkspaceMarkerExists(projectDirectory string) (bool, error) // os.Stat of <dir>/<repositories.BenchWorkspaceMarkerFileName>
//                         (S67 §4.5 constant, reused, never redefined); implemented in exec_service_inputs.go (S72's real opener)
// internal/services/exec_service_ablation.go (new)
func (service *execService) checkAblationWorkspace(request requests.ExecRequest) error                  // R36
func (service *execService) pipelineForRequest(request requests.ExecRequest) (PipelineService, error) // R08, R09
func (service *execService) emitAblationApplied(sink adapters.EventSink, runID string, name string)  // R10
```
`RunAB` steps (S70 §4.4) with S75's additions: 0. check the ablation and the ablated runner (R03); 1–4 unchanged; 5. `runArm`
uses `AblatedBenchRunner` for an ablated candidate (R04); 6. scoring passes `ScoreRunRequest.Ablation` (R28); 6b.
`applyAblationToResult` (R29, R30); 7. unchanged (save, log, return).

Child argv for an ablated task:
```
/usr/local/bin/forge exec --ablation l1-only --json --persona /work/p/.forge-bench/runs/run-…/job-search-agent/persona.yaml --stop-after simulate -- "Find remote Go jobs every morning"
```
`ab_result.json` of an ablated run (S70 §4.2 shape, shortened):
```json
{
  "schema_version": 1,
  "run_id": "run-20261209T090000-a1b2c3",
  "baseline": {"binary_path": "/work/bin/forge", "version": "forge 0.10.0-dev"},
  "candidate": {"binary_path": "/work/bin/forge", "version": "forge 0.10.0-dev"},
  "ablation": "l1-only",
  "verdict": "ablated",
  "reasons": [
    "candidate ran with ablation \"l1-only\"; an ablated candidate is never shipped",
    "false_pass_rate regressed: 0.0000 -> 0.5000"
  ],
  "headline": {
    "baseline": {"tasks_scored": 2, "verified_rate": {"numerator": 1, "denominator": 2, "value": 0.5}},
    "candidate": {"tasks_scored": 2, "ablation": "l1-only", "verified_rate": {"numerator": 2, "denominator": 2, "value": 1}},
    "comparisons": [
      {"name": "false_pass_rate", "direction": "lower_is_better", "baseline_available": true, "baseline_value": 0,
       "candidate_available": true, "candidate_value": 0.5, "status": "regressed", "reason": "false_pass_rate regressed: 0.0000 -> 0.5000"}
    ]
  }
}
```

### 4.8 Errors — `internal/apperrors/bench_ablations_errors.go` (D16 implicit ownership)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrAblatedCandidateNotShippable` | `RunID, ResultPath, Ablation string; RegressedMetrics []string` | 6 | `ab_ablated_candidate` | `candidate ran with ablation "l1-only" and is never shipped; 1 metric regressed (false_pass_rate); result: <path>` (`no metric regressed` when empty, `2 metrics` plural) |
| `ErrAblationNotAvailable` | `Ablation, Missing string` | 1 | `ablation_not_available` | `ablation "no-research" is not wired into this forge binary (missing: design service)`; `(missing: …)` left out when `Missing` is blank |
| `ErrAblatedResearchHasGaps` | `GapCount int` | 4 | `ablated_research_has_gaps` | `ablation no-research cannot decide research: 2 gaps were already analysed; run without the ablation` (`1 gap was` singular) |
| `ErrAblatedGateNotDeployable` | `Gate, Note string` | 5 | `ablated_gate_not_deployable` | `gate verify_thresholds was approved under an ablation (ablated (l1-only): …) and cannot be deployed; run forge verify without --ablation first` (`forge research` for `gaps_acknowledged`) |
Each has `NewErr<What>(…) error`; shape copies `internal/apperrors/project_errors.go:5-20`.

### 4.9 Commands
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge exec` | `<goal>` (S72) | S72 flags + `--ablation <name>` (default `""`) | S72 JSONL; with an ablation the first event line is `ablation_applied` | S72 codes · 2 unknown ablation · 1 ablation not wired |
| `forge bench ab` | none (S70) | S70 flags + `--ablation <name>` (default `""`, candidate arm only) | S70 summary (+ `ablation:` line) or DTO JSON; verdict `ablated` | S70 codes · 2 unknown ablation · 1 ablation not wired · 6 ablated candidate |

Help text: `switch off one part of Forge for the candidate arm: no-research, l1-only` (A/B) and
`switch off one part of Forge for this run: no-research, l1-only` (exec). Constructors keep their names:
`newExecCommand(execService services.ExecService)`, `newBenchABCommand(benchABService services.BenchABService)`.

## 5. Changes in build order
Owns cell (08-workflow.md:102, extended by decisions.md D30) plus the D16 errors file. Earlier tests change only where an
ablation changes the expected value (D28); every blank-ablation test of S07, S23, S37, S38, S47, S54, S66, S67, S69, S70, S72 stays.

| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/apperrors/bench_ablations_errors.go` (+ `_test.go`) | new | errors | §4.8 | `internal/apperrors/project_errors.go` |
| 2 | `internal/models/ablation.go` | new | model | §4.1 | `internal/models/project_state.go` |
| 3 | `internal/adapters/events.go` | changed | adapter contract | §4.2 | itself (S07 §4.3) |
| 4 | `internal/models/scorecard.go`, `internal/models/ab_result.go` | changed | model | §4.6, §4.7 fields and verdict | themselves |
| 5 | `internal/dtos/ab_result_dto.go`, `internal/mappers/ab_result_mapper.go` (+ `_test.go`) | changed | dto/mapper | `Ablation` | themselves (S70 §4.7) |
| 6 | `internal/requests/exec_request.go`, `bench_ab_request.go` (+ tests) | changed | request | field, rule, `requireKnownAblation` | themselves |
| 7 | `internal/services/lintrules/rate_limit_claim_rule.go` (+ `_test.go`) | changed | lint rule | `NewAblatedRateLimitClaimRule` | itself (S23 §4) |
| 8 | `internal/services/ablation_plan.go` (+ `_test.go`) | new | service | §4.3 | S65 `NewClaimCheckedDeployService` (decorator shape) |
| 9 | `internal/services/gap_service_ablation.go` (+ `gap_service_ablation_test.go`) | new | service | §4.4 | `internal/services/gap_service.go` (S37) |
| 10 | `internal/services/design_service_inputs.go` (+ `design_service_inputs_test.go`) | changed | service | R16 | itself (S38) |
| 11 | `internal/services/traceability_service.go` (+ `_test.go`) | changed | service | `NewAblatedTraceabilityService`, R18 note | itself (S47) |
| 12 | `internal/services/scorecard_metrics.go`, `bench_scorecard_service.go` (+ tests) | changed | service | §4.6, R25–R27 | themselves (S66) |
| 13 | `internal/services/bench_runner_service.go` (+ `_test.go`) | changed | service | `AblatedBenchRunnerService`, argv, log | itself (S67 §4.6) |
| 14 | `internal/services/exec_service.go`, `exec_service_inputs.go` (+ `_test.go`, `BenchWorkspaceMarkerExists`), new `exec_service_ablation.go` (+ `exec_service_test.go`) | changed/new | service | §4.7 | itself (S72 §4.6) |
| 15 | `internal/services/bench_ab_service.go`, `bench_ab_service_pairs.go`, `bench_ab_service_scoring.go`, new `bench_ab_service_ablation.go` (+ `bench_ab_service_test.go`) | changed/new | service | §4.7; new `fakeAblatedBenchRunnerService` in the test file | itself (S70 §4.4) |
| 16 | `internal/cli/exec_command.go`, `bench_ab_command.go` (+ tests) | changed | command | `--ablation`, R33 summary line | themselves |
| 16a | `internal/services/ablation_plan_deploy_guard.go` (+ `_test.go`) | new | service | R37 decorator | S65 `NewClaimCheckedDeployService` |
| 16b | `internal/adapters/core_adapter_imports_test.go` | changed (D35) | test | only the expected count of `TestEventTypesListsTwelveUniqueTypes` (13, `ablation_applied` last) | itself (S07) |
| 17 | `docs/features/002-forge-v1/built/S75-bench-ablations.md` | new | docs | what was built, checks run | — |

Owned but unchanged: `pipeline_steps.go`, `verify_ladder.go`, `verify_thresholds.go` (D05, D08). Not touched: `verify_service.go`,
`design_service*.go` other than inputs, `design_service_pick*` (S80), `spec_lint_service.go`, `lintrules/rule.go`, `bench_isolation.go`,
`models/bench_run.go`, `models/pipeline.go`, the S66 DTO and mapper, `app.go`, `root_command.go`.
S07's `TestEventTypesListsTwelveUniqueTypes` (`internal/adapters/core_adapter_imports_test.go`, owned by D35) changes only its
expected value: thirteen types with `ablation_applied` last (row 16b, §9 Q08).

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `--ablation No-Research` or `" no-research"` | exit 2, `ablation: must be one of no-research, l1-only`; no service call, no file |
| E02 | `forge bench ab --ablation no-tests` | exit 2 before preflight, task load or any write |
| E03 | `--ablation ""` | same as no flag; S70 output unchanged byte for byte (no `ablation` key) |
| E04 | ablated A/B where no metric regresses | verdict `ablated`, exit 6, reasons = only the ablation reason |
| E05 | ablated A/B with a blocked pair | `no_headline`, exit 6, ablation reason first |
| E06 | ablated A/B cancelled / scoring fails / save fails | `cancelled` exit 10 / `no_headline` exit 1 / `ErrSavingABResult` exit 1; ablation reason first when saved |
| E07 | candidate binary is an older Forge | child exits 1 (unknown flag) → arm `error_infra`/`internal_error` → `no_headline` exit 6 (R34) |
| E08 | A/A run with `--ablation l1-only`, `--workers 4` | only candidate arms get the flag and label; no shared state between pair slots |
| E09 | `no-research` bench task | facets skipped; empty `reference.json`, `brief.md`, `gaps.json`; research passed with the ablated gate note and audit; design runs with empty research |
| E10 | `no-research`, designer writes `rate_limit: 100/day` | L0-06 warning `ablated (no-research): rate_limit of publish must look like research://claims/C7`; variant pickable if no other error; L0 status `warn` |
| E11 | `no-research`, spec has an external write without a human gate | L0-04 (autonomy) still an error; variant not pickable (safety never ablated) |
| E12 | `no-research` L4 | traceability adds the ablated note as `warn`; verdict at best `pass_with_warnings` |
| E13 | `no-research` with `gaps.json` already holding 2 gaps | ablated `DecideGaps` → exit 4 `ErrAblatedResearchHasGaps`; no gate, phase unchanged |
| E14 | `l1-only` bench task | verify runs L0, L1; pass → gate approved by verifier with the ablated note, audit entry, verify passed; simulate runs |
| E15 | `l1-only`, L1 fails after the fix loop | S62 stops with exit 7 (S62 R19; exit 6 only when tries are 0); audit entry, verify phase blocked with `fail (ablation l1-only): see the latest verify report` |
| E26 | `l1-only`, spec or intent cannot be loaded (no report, exit 3) or the report save fails (pass verdict, exit 1) | verify blocked with `<error code> (ablation l1-only): …`, no gate recorded, error returned (R21) |
| E27 | `forge exec --ablation no-research` in a normal project folder (no `.forge-bench-workspace`) | exit 2 `ablation: is only allowed inside a ForgeBench task workspace`; one `failed` result line; nothing else changes (R36) |
| E28 | someone runs `forge deploy` in an `l1-only` bench workspace (verify and simulate passed, gates approved) | exit 5 `ErrAblatedGateNotDeployable` naming `verify_thresholds`; nothing installed; after a full `forge verify` the refusal clears (R37) |
| E16 | `l1-only` cancelled during verify | exit 10; no gate; phase left as the wrapped service left it |
| E17 | `l1-only` on a fast-path-eligible spec | mandatory set `[L0]`; gate note names `L0`; scorecard verified when verdict passes |
| E18 | `l1-only`, build not passed | `StartPhase(verify)` exit 5 returned unchanged; wrapped service not called |
| E19 | scorecard: request says `l1-only`, events have no `ablation_applied` | task `infra_blocked` `ablation_mismatch:l1-only/none`; pair blocked |
| E20 | scorecard: event names `no-tests` or two events disagree | `infra_blocked` `unknown_ablation:no-tests` / `unknown_ablation:conflicting` |
| E21 | `forge bench score` on an ablated run (no request ablation) | ablation read from events; task and scorecard labelled; `l1-only` uses R26 |
| E22 | `forge exec --ablation l1-only` with `AblatedPipelineServices` nil or without the key | one `result` line `failed`, exit 1; no pipeline called |
| E23 | `ablation_applied` emit fails | warning logged; pipeline still runs; S72 R13 decides the final error |
| E24 | `forge resume` or `forge verify` later on an ablated project | normal services: full ladder, normal L0-06 (the ablation belongs to the exec run; §9 Q11) |
| E25 | `AblatedPipelineDependencies(deps, "", …)` / `no-research` with a nil design service | exit 2 / exit 1 `ErrAblationNotAvailable` missing `design service` |

## 7. Test plan (TDD order)
Fakes live in the test files (`fakeResearchFacetService`, `fakeFixLoopService`, `fakePhaseService` recording calls, `fakeResearchRepository`
with scripted errors, `fakeAblatedBenchRunnerService`); S70's and S72's existing fakes are reused unchanged. Stores
`storage.NewMemoryFileStore()` and `testutil.FailingFileStore`; clock `testutil.FixedClock()`; logger `testutil.DiscardLogger()` or a
`slog` text handler on a `bytes.Buffer` where a log line is asserted. Command tests use `runCommandForTest` (S02).

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestAblationsListIsClosedAndOrdered | internal/services/ablation_plan_test.go | exactly two names in order; `FindAblation` exact match only |
| T02 | R03, R09, R15, R29 | unit (table) | TestBenchAblationErrorsKnowTheirExitCodes | internal/apperrors/bench_ablations_errors_test.go | 6, 1, 4; codes; singular/plural/`no metric regressed`; `Missing` text |
| T03 | R02 | unit (table) | TestExecRequestValidateRejectsUnknownAblationLast | internal/requests/exec_request_test.go | rule 7 after rules 1–6; E01; known names pass |
| T04 | R02 | unit (table) | TestBenchABRequestValidateRejectsUnknownAblationLast | internal/requests/bench_ab_request_test.go | rule 6 after rules 1–5 |
| T05 | R11 | unit | TestAblationAppliedIsAValidEventType | internal/services/ablation_plan_test.go | `adapters.EventTypes` has 13 unique types, last `ablation_applied`; `AblationAppliedData` JSON keys |
| T06 | R06 | unit (table) | TestWithAblationArgumentInsertsAfterExec | internal/services/ablation_plan_test.go | flag at index 2–3; blank → equal copy; input unchanged |
| T07 | R04 | unit | TestABCandidateLabelNamesTheAblation | internal/services/ablation_plan_test.go | labels match S67's label rule |
| T08 | R19, R22 | unit (table) | TestCapVerifyTopLayerCapsAtL1 | internal/services/ablation_plan_test.go | "", L2–L4 → L1; L0, L1 kept; other fields kept |
| T09 | R12 | unit | TestNoResearchFacetServiceRunsNoFacet | internal/services/ablation_plan_test.go | inner `RunFacets` not called; empty non-nil list; `ResetFacets` passes through |
| T10 | R19, R20 | unit | TestL1OnlyFixLoopPassDecidesTheGateOnMandatoryLayers | internal/services/ablation_plan_test.go | call order StartPhase → inner (TopLayer L1) → AppendAudit → RecordGate → CompletePhase; note and detail texts exact; table: `AppendAudit`, `RecordGate`, `CompletePhase` each failing → that first error returned, later calls not made; inner returns pass with an error (save failed) → no gate, R21 |
| T11 | R21 | unit (table) | TestL1OnlyFixLoopFailureBlocksVerify | internal/services/ablation_plan_test.go | fail/blocked/error → audit + BlockPhase reason, inner error returned; E26 nil report with exit 3 → BlockPhase with the error code, no audit; `BlockPhase` failing → logged, inner error returned; cancel (E16) → no phase call |
| T12 | R19 | unit | TestL1OnlyFixLoopReturnsStartPhaseErrorsUnchanged | internal/services/ablation_plan_test.go | E18 exit 5; inner not called |
| T13 | R22 | unit | TestL1OnlyRunFixLoopCapsTheVerifyRequestOnly | internal/services/ablation_plan_test.go | `Verify.TopLayer` L1, `MaxTries` kept; no phase call |
| T14 | R23, R35 | unit (table) | TestAblatedPipelineDependenciesReplacesOnlyNamedServices | internal/services/ablation_plan_test.go | no-research: four fields replaced, every other field `==` input; l1-only: only `FixLoopService`; E25 blank → 2, nil design → 1 |
| T15 | R24 | unit | TestNewAblatedPipelineServicesBuildsOnePipelinePerAblation | internal/services/ablation_plan_test.go | two keys; through `RunPipeline` with recording fakes the `no-research` entry never calls the facet fake and the `l1-only` entry sends `TopLayer L1`; a nil `NoResearchServices.DesignService` → nil map and `ErrAblationNotAvailable` |
| T16a | R14, R20 | unit | TestAblatedGatesPassWithTheRealPhaseService | internal/services/ablation_plan_test.go | the real S03 `NewPhaseService` over `storage.NewMemoryFileStore()` with intake…build passed: ablated `DecideGaps` leaves research `passed`; the l1-only wrapper with a passing fake inner leaves verify `passed`; gate notes stored |
| T16 | R13 | unit | TestAblatedGapServiceWritesEmptyResearchWithoutAgent | internal/services/gap_service_ablation_test.go | three files in order, exact contents; no `CoreAdapter.Run`; existing `gaps.json` + no refresh → loaded; save failure → `ErrSavingResearch` naming the file |
| T17 | R14 | unit | TestAblatedDecideGapsRecordsAblatedGateAndAudit | internal/services/gap_service_ablation_test.go | prompter never asked; audit, gate (decided by verifier, note) and `CompletePhase(research)` in order; table: each of the three calls failing → its error returned, later calls not made |
| T18 | R15 | unit (table) | TestAblatedDecideGapsRefusesWhenItCannotDecide | internal/services/gap_service_ablation_test.go | missing file 3, passed 4, E13 gaps 4; no gate, no phase call |
| T19 | R13 | unit | TestNewAblatedGapServiceAcceptsOnlyNoResearch | internal/services/gap_service_ablation_test.go | `l1-only`, `""` → exit 2 |
| T20 | R16 | unit | TestLoadDesignInputsAcceptsEmptyResearch | internal/services/design_service_inputs_test.go | zero-step reference and zero gaps returned, no error |
| T21 | R17, R35 | unit (table) | TestAblatedRateLimitClaimRuleTurnsErrorsIntoAblatedWarnings | internal/services/lintrules/rate_limit_claim_rule_test.go | each S23 error case → warning with prefix; warning case unchanged; `l1-only` and `""` equal `NewRateLimitClaimRule`; ID L0-06 |
| T22 | R18 | unit | TestAblatedTraceabilityAddsTheAblatedNoteAsWarn | internal/services/traceability_service_test.go | note present, L4 at least `warn`; blank ablation equals `NewTraceabilityService` output |
| T23 | R25 | unit (table) | TestTaskAblationFromEventsReadsTheAblationAppliedEvent | internal/services/scorecard_metrics_test.go | none, one, two equal, two different (conflicting), undecodable |
| T24 | R26 | unit (table) | TestIsForgeVerifiedForAblationUsesTheOwnMandatorySet | internal/services/scorecard_metrics_test.go | l1-only pass on [L0 L1] → verified `ablated_mandatory_layers`; [L0 … L4] list with l1-only → not verified; blank/no-research → S66 R11 and `full_ladder` |
| T25 | R27 | unit | TestBuildScorecardHeadlineCarriesTheCommonAblation | internal/services/scorecard_metrics_test.go | shared, mixed, none |
| T26 | R25, R26, R27 | unit | TestScoreRunLabelsAblatedTasksAndCountsFalsePasses | internal/services/bench_scorecard_service_test.go | l1-only task verified, oracle fails → false pass; E19, E20 blocked reasons; E21; blank run keeps S66 JSON byte for byte |
| T27 | R05 | unit | TestRunAblatedTasksWithUnknownAblationWritesNothing | internal/services/bench_runner_service_test.go | exit 2; store empty; no process |
| T28 | R06, R07 | unit | TestRunAblatedTasksPassesTheAblationToEveryChild | internal/services/bench_runner_service_test.go | argv; log `ablation` key |
| T29 | R05, R07 | unit | TestRunTasksIsRunAblatedTasksWithoutAblation | internal/services/bench_runner_service_test.go | argv as S67; no `ablation` log key |
| T30 | R03 | unit (table) | TestRunABChecksTheAblationBeforePreflight | internal/services/bench_ab_service_test.go | unknown → 2, nil ablated runner → 1; nothing run or written |
| T31 | R04, R28 | unit | TestRunABAppliesTheAblationToTheCandidateArmOnly | internal/services/bench_ab_service_test.go | runners, labels, `ScoreRunRequest.Ablation` per arm; E08; blank → ablated runner never called |
| T32 | R29 | unit (table) | TestRunABWithAblationNeverShips | internal/services/bench_ab_service_test.go | ship (E04) and must_not_ship → `ablated`, reason first, headline kept, `ABResult.Ablation` saved, exit 6 |
| T33 | R30, R34 | unit (table) | TestRunABWithAblationKeepsBlockedCancelledAndScoringVerdicts | internal/services/bench_ab_service_test.go | E05, E06, E07 |
| T34 | R31 | unit | TestRunABLogsTheAblationOnStartAndVerdict | internal/services/bench_ab_service_test.go | key present / absent |
| T35 | R28, R33 | unit | TestToABResultDTOCopiesTheAblation | internal/mappers/ab_result_mapper_test.go | field copied; blank → JSON without `ablation` |
| T36 | R08, R09 | unit (table) | TestExecPicksTheAblatedPipeline | internal/services/exec_service_test.go | ablated fake called once; default not; E22 nil map and missing key → failed result, exit 1 |
| T36a | R36 | unit (table) | TestExecWithAblationOutsideABenchWorkspaceIsRefused | internal/services/exec_service_test.go | no marker → exit 2, failed result, no pipeline; marker → continues; opener error → exit 1 naming `--ablation`; blank ablation never calls the check |
| T37 | R10 | unit | TestExecWithAblationEmitsAblationAppliedFirst | internal/services/exec_service_test.go | first envelope and event-log event; E23 emit failure → run continues |
| T38 | R32 | command | TestExecCommandPassesTheAblationFlag | internal/cli/exec_command_test.go | value reaches request; `bogus` → exit 2, no call |
| T39 | R32, R33 | command | TestBenchABCommandPrintsAblatedResult | internal/cli/bench_ab_command_test.go | `ablation:` line, `Verdict: ablated`, reason; `--json`; exit 6; `bogus` → 2 |
| T39a | R37 | unit (table) | TestAblationGuardedDeployRefusesAblatedApprovals | internal/services/ablation_plan_deploy_guard_test.go | latest verify gate ablated → exit 5, inner `Deploy` not called; latest research gate ablated → exit 5 naming `gaps_acknowledged`; ablated record followed by a newer plain approval → inner called; no gates → inner called; `CurrentState` error returned unchanged, inner not called; `Undeploy`/`StartRun`/`DecideRun` pass through |
| T40 | R12, R13, R14, R17, R18 | e2e (handed to wire-wave-12) | TestExecNoResearchRunsToSimulate | tests/e2e/wave_12_e2e_test.go | scripted core, bench persona: `ablation_applied` first, no facet run, empty research files, research gate note `ablated (no-research)`, phases through simulate passed |
| T41 | R19, R20, R26 | e2e (handed to wire-wave-12) | TestExecL1OnlyRunsToSimulate | tests/e2e/wave_12_e2e_test.go | verify report layers L0/L1, verify gate note `ablated (l1-only)`, simulate passed |
| T42 | R03, R29, R33 | e2e (handed to wire-wave-12) | TestBenchABWithAblationIsNeverShipped | tests/e2e/wave_12_e2e_test.go | A/A one task `--ablation l1-only`: exit 6, `ab_result.json` `ablation` and `ablated`, candidate label; `bogus` → exit 2, no `.forge-bench/ab` |

## 8. Out of scope
- **Wiring (S85, wave 13) must build, once, and register nothing new** (`newExecCommand`, `newBenchABCommand` are already registered):
  1. `noResearchLint := services.NewTestIndexedSpecLintService(specRepository, intentRepository, researchRepository, <S28 R02 rule list with L0-06 replaced by lintrules.NewAblatedRateLimitClaimRule(models.AblationNoResearch)>, clock, logger, phaseService, projectFileStore, evalRepository, trajectorySource)`: the same S84 constructor and the same other arguments as the normal lint service (S84 §8), so the arms differ only in L0-06 (REQ-C16); every other rule is the same constructor call (R35).
  2. `noResearchTraceability := services.NewAblatedTraceabilityService(<S47 arguments>, models.AblationNoResearch)`.
  3. `noResearchVerify, err := services.NewVerifyService(<S54 deps with LintService: noResearchLint, TraceabilityService: noResearchTraceability>)`.
  4. `noResearchFixLoop, err := services.NewFixLoopService(<S62 deps with VerifyService: noResearchVerify>, <S62 settings>)`.
  5. `noResearchDesign := services.NewDisclosingDesignService(services.DisclosingDesignServiceDependencies{Inner: services.NewDesignService(<S38 deps with SpecLintService: noResearchLint>), DataHandling: <the shared S80 DataHandlingSummaryService>, Logger: logger})`: S80's data-handling disclosure and guard wrap the no-research design service exactly as they wrap the normal one, because that guard is a safety check and is never ablated (D30, R35).
  6. `noResearchGap, err := services.NewAblatedGapService(<S37 GapDependencies>, models.AblationNoResearch, logger, clock)`.
  7. `ablatedPipelines, err := services.NewAblatedPipelineServices(<S69's PipelineDependencies exactly as S71 R02 builds them for App.PipelineService (`specs/S71-wire-wave-9.md:21,76`), with the S80-wrapped design service S85 gives the normal pipeline>, <PipelineSettings>, services.NoResearchServices{GapService: noResearchGap, DesignService: noResearchDesign, FixLoopService: noResearchFixLoop})` → `ExecDependencies.AblatedPipelineServices` (S73-wire-wave-10-closeout.md:61); also set `ExecDependencies.ProjectDirectory` to the absolute `FORGE_PROJECT_DIR`.
  8. `services.NewAblatedBenchRunnerService(<S68's BenchRunnerDependencies and settings>)` → `BenchABDependencies.AblatedBenchRunner` (S71-wire-wave-9.md:66).
  9. Deploy chain: `NewAblationGuardedDeployService(<S51 DeployService>, phaseService)` directly around S51, inside S65, S81 and S77 (S51 → S75 guard → S65 → S81 → S77), so every outer layer sees the refusal (R37).
  Every error is returned from app building. All other services (intake and use policy, profiles and tool gate, build, effect gate, data-handling disclosure, simulation, acceptance) are the shared instances. S85 adds T40–T42.
- `forge bench run --ablation`, `forge new --ablation`, and resuming an ablated project with ablated services (§9 Q06, Q11).
- Printing the new scorecard fields in `forge bench score` (S66 DTO and mapper are not owned; §9 Q02).
- Any ablation beyond the two the PRD names; ablating a safety check: never.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Structured `ablation` field in `ab_result.json`. | Closed by D30: `ABResult.Ablation` (+ DTO, mapper). |
| Q02 | Ablation in every scorecard. | Closed in the model (`Scorecard`, `ScorecardTask`, `ScorecardHeadline`), so `ab_result.json` shows it. Still open: `forge bench score` text/JSON does not print it, because S66's DTO and mapper are not owned; default: not printed. |
| Q03 | `l1-only` gate. | Closed: the gate decides on L0, L1 (D08). Still open: L2–L4 are not listed in the report as `skipped`, because that needs `verify_service.go` (S54), which is not owned; default: their skip is recorded in the gate note and the audit. |
| Q04 | `no-research` blocked at gap analysis. | Closed by D30 (R13–R18). |
| Q05 | Exit code of an ablated A/B run. | 6 (D12, D30 item 4). |
| Q06 | `--ablation` on `forge bench run` and `forge new`? | Not added. |
| Q07 | More ablations? | Only the two the PRD names. |
| Q08 | `ablation_applied` in S07's closed list. | Closed in `events.go`; the S07 count test is owned by D35 and changes only its expected value (row 16b). |
| Q09 | `no-research` with claims already on disk. | Facets are skipped and existing claims are not hidden; bench workspaces are always fresh (S67 R13). The ablated `DecideGaps` refuses analysed gaps (R15). |
| Q10 | Who "decided" an ablated gate? S03 allows `user` or `verifier`. | `verifier`, with an `ablated (…)` note and an audit entry by `forge`. |
| Q11 | Later `forge resume`/`forge verify` on an ablated project use the normal services. | Yes; the ablation belongs to the `forge exec` run (E24), and R36 keeps ablated runs inside bench workspaces. |
| Q12 | A scorecard whose tasks have different ablations. | Labelled `mixed`; the headline is still built. |
| Q13 | An ablated run leaves `gaps_acknowledged`/`verify_thresholds` approved, and S51 lets `forge deploy` ship on those gates. Where is that stopped? | Fail closed twice: `forge exec --ablation` runs only inside a ForgeBench task workspace (R36), and the R37 deploy decorator refuses while an ablated approval is the latest (D17); S51 itself is not changed. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/apperrors/... ./internal/adapters/... ./internal/requests/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
make verify
```
e2e rows T40–T42 run in S85 with `make test-e2e`.

## 11. Research notes
- One change per ablation, everything else fixed; the baseline arm is the unablated reference (`.work/S75/research.md` #1).
- The configuration is written into every record the run leaves (`.work/S75/research.md` #2).
- One fixed treatment per run; an ablated arm is never promoted (`.work/S75/research.md` #3).
