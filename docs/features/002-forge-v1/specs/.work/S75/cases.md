# S75 cases

## Design in one paragraph
Closed list in models/ablation.go (no-research, l1-only). Flows: `forge bench ab --ablation X` → BenchABRequest.Ablation →
candidate arm only → new BenchRunnerService.RunAblatedTasks(ctx, options, X, tasks) → argv gets `--ablation X` after `exec` →
`forge exec --ablation X` → ExecRequest.Ablation → ExecDependencies.AblatedPipelineServices[X] (one PipelineService per
ablation, built by NewAblatedPipelineServices from the normal PipelineDependencies with one dependency wrapped) →
no-research: RunFacets does nothing; l1-only: VerifyUntilGreen/RunFixLoop get TopLayer L1. Pipeline code is unchanged
(PipelineRequest and pipeline_service.go are not in Owns; decorator precedent D28/S65). Record: exec emits
`ablation_applied`; runner label `ab-candidate-X`; A/B verdict `ablated` + first reason; exit 6.

## EARS (draft → spec R01–R20)
request rules, A/B guard before preflight, candidate-only, label, runner argv, runner guard, exec pick pipeline,
exec not wired → 1, exec event, decorators, deps copy keeps every other field, verdict rules, logging, commands, json.

## Edge cases → spec E01–E20 (checklist: empty, bad shape, case, whitespace, older binary, cancel, save fail,
fast path, stop-after before step, nil map, json output, A/A, gates untouched, concurrency (workers>1 — label per arm, no shared state)).

## Open questions (no source) → spec §9 Q01–Q07 with safe defaults (see spec).

## Revision 2 design
Wiring-time ablated service graph (no context values): no-research = facets wrapper + NewAblatedGapService + design/verify/fix-loop built
with a lint service whose L0-06 is NewAblatedRateLimitClaimRule and an ablated traceability service; l1-only = fix-loop wrapper that runs
S54's partial run to L1 (mandatory L0,L1 by S54's own function) and decides the verify gate itself with an ablated note + audit.
Scorecard reads ablation_applied from events.jsonl, cross-checks ScoreRunRequest.Ablation (S70 passes it), verified for l1-only vs own
mandatory set. Remaining gaps: report does not list L2–L4 skipped (verify_service.go not owned); S66 DTO not owned; S07 test count file not owned.
