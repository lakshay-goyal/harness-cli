# S75 brief (bench-ablations)

## Task row (08-workflow.md:102)
| S75 | bench-ablations | REQ-C16 | depends S54, S67, S69, S70, S72 | wave 12 | deep |
Owns: `internal/models/ablation.go`, `internal/services/{ablation_plan,pipeline_steps,exec_service,bench_ab_service,bench_runner_service}*`,
`internal/requests/{exec_request,bench_ab_request}*`, `internal/cli/{exec_command,bench_ab_command}*`
(+ D16 implicit: `internal/apperrors/bench_ablations_errors.go`). Wiring by S85 (wave 13).

## Card REQ-C16 (02-requirements.md:76)
§11.3 ablations · Ablations show whether research and verification pay for themselves (ForgeBench without research, or with L1 only) ·
build: a named ablation applied to one arm of the paired A/B run, passed down to `forge exec` and the pipeline ·
keep working: each ablation changes only what it names; unknown ablation refused; A/B report names the ablation.

## PRD
00-prd.md:705 "Ablations answer whether research and verification pay for themselves. For example, run ForgeBench
without the research phase, or with L1 only, and compare." (§11.3, the paired A/B section :690-704)

## GAP-BRIEF S75 + top rules
- closed list (at least no-research, l1-only); candidate arm of `forge bench ab` (S70) → runner (S67) → child `forge exec` (S72)
  → pipeline (S69 pipeline_steps) and S54 VerifyRequest (via the pipeline only).
- ablation recorded in A/B result and every scorecard; ablated run never shipped as a normal candidate (refuse or label; source or §9).
- unknown ablation → exit 2 before any run. Gates, use policy, tool gate, L0 never ablated.
- D28: may change earlier-spec files only when Owns lists them; extend, never rename; earlier tests change only where the value changes.
- Wiring is S85's; e2e rows → `e2e (handed to wire-wave-12)`.

## Decisions
- decisions.md D27 (coverage follow-ups), D28 (Owns of earlier files; decorator precedent S65 `NewClaimCheckedDeployService`).
- 05-architecture.md §8.1 fail closed (line 123).
- 06-contracts.md §3: 2 bad input, 6 check failed incl. A/B ship rule, 9 dependency.

## Contracts depended on
- S70 §4: BenchABRequest (+Validate table rows 1-5), BenchABService.RunAB, BenchABDependencies, ABResult (Verdict string, Reasons),
  verdict constants, ErrCandidateMustNotShip etc. Owned here: bench_ab_request*, bench_ab_service*, bench_ab_command*. NOT owned: models/ab_result.go, DTO, mapper.
- S67 §4: BenchRunnerService{LoadBenchTasks, RunBench, RunTasks}, BenchRunOptions (models/bench_run.go NOT owned), Label regex,
  BuildBenchExecCommand (bench_isolation.go NOT owned), runOneBenchTask in bench_runner_service.go (owned).
- S72 §4: ExecRequest (+Validate rows 1-6), ExecService.Exec, ExecDependencies{PipelineService,…}, R03 RunPipeline once.
- S69 §4: PipelineService, PipelineDependencies{ResearchFacetService, FixLoopService,…}, NewPipelineService(deps, settings);
  models/pipeline.go and pipeline_service.go NOT owned; research step R10; verify step R12 `VerifyUntilGreen(ctx, VerifyRequest{})`.
- S54 §4.1 VerifyRequest{TopLayer, NodeID, K, Full, ScopedNodeIDs}; R05 partial run touches no phase; D04 partial never approves gate.
- S30 ResearchFacetService{RunFacets(ctx, intent) ([]Claim, error); ResetFacets() error}.
- S62 FixLoopService{VerifyUntilGreen(ctx, VerifyRequest) (*VerifyReport, *BlockedReport, error); RunFixLoop(ctx, FixLoopRequest) (FixLoopOutcome, error)}.
- S37 R03: no verified claims → research blocked, ErrNoVerifiedClaims exit 7.
- S66 R11 verified needs L4 pass; S66 D13 scoring writes no file; Scorecard model has no label field (not owned).
- S07 Event{At, RunID, Type, Data json.RawMessage, SchemaVersion}.

## Revision 2 (2026-12-09, coordinator request after decisions.md D30)
- Owns extended (08-workflow.md:102): gap_service* (S37), design_service_inputs* (S38), verify_thresholds*/verify_ladder* (S54),
  bench_scorecard_service*/scorecard_metrics* + models/scorecard.go (S66), models/ab_result.go + dtos/ab_result_dto.go + mappers/ab_result_mapper* (S70),
  traceability_service* (S47), lintrules/rate_limit_claim_rule* (S23), adapters/events.go (S07). Not: design_service_pick* (S80).
- D30 rule: safety checks never change (use policy, tool gate, effect gate, L0-01…05, L0-08, L0-09, autonomy); only research-binding checks
  (L0-06, L4 adopted-gap re-check) and removed layers relax, each recorded as ablated / skipped(ablation), never pass.
- Asks: no-research runs to the end (empty valid research, zero gaps recorded as ablated, design accepts empty brief, L0-06 ablated warning);
  l1-only mandatory L0+L1, gate decides on them, scorecard verified vs own mandatory set; structured ablation fields; event type; keep `ablated` verdict.
