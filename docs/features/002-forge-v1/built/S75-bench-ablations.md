# S75 · Bench ablations: what was built

S75 adds the two named ablations that PRD §11.3 asks for, `no-research` and `l1-only`. It carries the chosen one from
`forge bench ab` through the bench runner (S67) to the child `forge exec` (S72), and from there to its own pipeline
(S69). The ablated arm still runs to the end of the bench pipeline (simulate). Only the checks that tie the design to
research (L0-06, the L4 adopted-gap re-check) and the verify layers the ablation removes are relaxed. Each relaxed
check is recorded as `ablated` (a warning, an audit entry, a gate note) and never as `pass`. Safety checks never
change: use policy, tool gate, effect gate, autonomy, L0-01…L0-05, L0-07…L0-09.

An ablated A/B candidate is never shipped. A `ship` or `must_not_ship` verdict becomes `ablated` with exit 6, and the
ablation reason is always the first reason.

**Not wired yet.** `internal/app/app.go` and `internal/cli/root_command.go` are unchanged (S75 is a feature spec).
S85 (wire-wave-12) builds the no-research lint, traceability, verify, fix-loop, design and gap services, then
`NewAblatedPipelineServices`, `NewAblatedBenchRunnerService` and the deploy guard (S51 → S75 guard → S65 → S81 → S77).
It also sets `ExecDependencies.ProjectDirectory` and writes e2e rows T40–T42 (spec §8).

## Commands
| command | new flag | output | new exit codes |
|---|---|---|---|
| `forge exec` | `--ablation <name>` (default `""`): `switch off one part of Forge for this run: no-research, l1-only` | S72 JSONL; with an ablation the first event line is `ablation_applied` | 2 unknown ablation, or an ablation outside a ForgeBench task workspace · 1 ablation not wired |
| `forge bench ab` | `--ablation <name>` (default `""`, candidate arm only) | S70 summary plus `ablation:  <name> (candidate arm only)` after `candidate:`; `--json` carries `"ablation"` | 2 unknown ablation · 1 ablated runner not wired · 6 ablated candidate |

The ablated summary looks like this:
```
candidate: /work/bin/forge (forge 0.10.0-dev)
ablation:  l1-only (candidate arm only)
…
Verdict: ablated
Reasons:
- candidate ran with ablation "l1-only"; an ablated candidate is never shipped
```
A run without an ablation prints exactly as S70 does.

## Files by layer
| layer | files |
|---|---|
| errors | `internal/apperrors/bench_ablations_errors.go`: `ErrAblatedCandidateNotShippable` (6), `ErrAblationNotAvailable` (1), `ErrAblatedResearchHasGaps` (4), `ErrAblatedGateNotDeployable` (5) |
| model | `internal/models/ablation.go` (closed list `Ablations`, notes and labels); `scorecard.go` (`Ablation`, `VerifiedBasis`); `ab_result.go` (`Ablation`, `ABVerdictAblated`) |
| adapter contract | `internal/adapters/events.go`: `EventTypeAblationApplied` (13th type), `AblationAppliedData` |
| request | `exec_request.go` (rule 7, `requireKnownAblation`), `bench_ab_request.go` (rule 6) |
| lint rule | `lintrules/rate_limit_claim_rule.go`: `NewAblatedRateLimitClaimRule` |
| service | `ablation_plan.go` (name helpers, `CapVerifyTopLayer`, `AblatedPipelineDependencies`, `NewAblatedPipelineServices`, the no-research facet wrapper, the l1-only fix-loop wrapper); `ablation_plan_deploy_guard.go` (`NewAblationGuardedDeployService`); `gap_service_ablation.go` (`NewAblatedGapService`) + `gap_service_guards.go`; `traceability_service.go` (`NewAblatedTraceabilityService`); `scorecard_metrics.go` (`TaskAblationFromEvents`, `IsForgeVerifiedForAblation`, `CommonAblation`) + `bench_scorecard_service*.go`; `bench_runner_service.go` (`AblatedBenchRunnerService`, `RunAblatedTasks`); `exec_service.go` (+ guards: workspace check, ablated pipeline pick, `ablation_applied` event, `BenchWorkspaceMarkerExists`); `bench_ab_service.go` (+ guards: ablation check, candidate-only runner, `applyAblationToResult`) |
| dto / mapper | `ab_result_dto.go`, `ab_result_mapper.go` (`Ablation` on the result and on each arm headline) |
| cli | `exec_command.go`, `bench_ab_command.go` (`--ablation`, summary line) |

The spec's `exec_service_ablation.go` and `bench_ab_service_ablation.go` are merged into `exec_service.go` and
`bench_ab_service.go` and their guard files, as the beginner-first rule (D39) requires. `design_service_inputs.go`
needed no change: `loadDesignInputs` already accepts empty research (T20 guards it).

## Rules
- Names match exactly (case-sensitive, not trimmed). They are checked at the request, at `RunAB` start (before
  preflight), in the runner and in the builders. Unknown → exit 2. A missing ablated service is a wiring bug → exit 1.
- `forge exec --ablation` runs only when `<FORGE_PROJECT_DIR>/.forge-bench-workspace` is a regular file in an absolute
  folder. Otherwise it is exit 2, so ablated gate approvals never exist in a deployable project.
- The child argv gets `--ablation <name>` right after `exec`, before `--json` and before `--` and the goal.
- `no-research`: no facets, no agent; `reference.json` (zero steps), `brief.md` (fixed text) and `gaps.json` (zero
  gaps) are saved in that order. `DecideGaps` asks nothing, then writes the audit entry, the gate
  `gaps_acknowledged` approved by `verifier` with note `ablated (no-research): research skipped, zero gaps`, and
  completes research. It refuses analysed gaps (exit 4), a passed research phase (exit 4) and a missing `gaps.json`
  (exit 3). L0-06 errors become `ablated (no-research): …` warnings. L4 gets an `ablated (no-research)` note counted as
  `warn`.
- `l1-only`: verify is capped at L1. A `pass`/`pass_with_warnings` report writes the audit entry, the gate
  `verify_thresholds` with note `ablated (l1-only): verdict <v> on mandatory layers <layers>; L2, L3, L4 skipped
  (ablation)` and completes verify. Anything else blocks verify with `<verdict or error code> (ablation l1-only): see
  the latest verify report`. A cancellation changes no phase.
- Scorecard: the task's ablation comes from its `ablation_applied` events. A mismatch with the A/B request, an unknown
  name, undecodable data or conflicting events make the task `infra_blocked`. An `l1-only` task is verified on its own
  mandatory layers (`verified_basis: ablated_mandatory_layers`). This makes the false-pass rate against the oracle the
  measured cost.
- Deploy guard: while the latest `verify_thresholds` or `gaps_acknowledged` record has a note starting `ablated (`,
  `Deploy` returns exit 5 and the wrapped service is never called.

## Data on disk
- `.forge/events.jsonl` and `forge exec` stdout: `{"type":"ablation_applied","data":{"ablation":"…","description":"…"}}`.
- `.forge/state.json` gates and `.forge/audit.jsonl`: ablated gate notes and `ablation_applied` audit entries.
- `scorecard.json`: `ablation`, per-task `ablation` and `verified_basis` (all `omitempty`).
- `ab_result.json`: `ablation`, verdict `ablated`, the arm headline `ablation`.

## How to try it
Not reachable from the real binary until S85 wires it. Run the unit and command tests:
```bash
go test ./internal/apperrors/... ./internal/adapters/... ./internal/requests/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
go test ./internal/services/ -run 'Ablat|L1Only|NoResearch'
```

## Checks
See the feature-execute result for S75 (make verify per check). All 48 written manifest rows are green. T40–T42 are e2e
rows handed to S85.
