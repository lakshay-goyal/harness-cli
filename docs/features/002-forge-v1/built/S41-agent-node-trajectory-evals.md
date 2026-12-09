# S41 built: Agent node trajectory evals

No command. `TrajectoryEvalService.EvaluateAgentNode(ctx, nodeID)` is called by the verify ladder (S54).

## What was built
- `internal/apperrors/trajectory_eval_errors.go`: six typed errors (not found, kind unsupported, input missing, load failed, malformed, cancelled).
- `internal/assets/rubrics/subgoal_attribution.md`, `schemas/trajectory_verdict.schema.json`, `trajectory_assets.go`: embedded rubric and strict verdict schema.
- `internal/services/trajectory_checks.go`: pure checks (allowlist, step cap, repeated calls, outcome), `SubgoalsFor`, `SegmentToolCallIndexes`, `TrajectoryFromEvents`.
- `internal/services/trajectory_eval_service.go` (feature function `EvaluateAgentNode` and plumbing) and `trajectory_eval_service_guards.go` (guards, verdict check, threshold decisions).
- The trajectory types and the `AgentTrajectorySource` port live in `services` (D11). `NewNoTrajectorySource()` returns nothing, so an unwired source gives `unknown`.

## Rules
Deterministic checks run first; only clean trajectories reach the judge, one call per 20 tool calls with 2 context calls. A bad verdict is retried once, then attribution is `error_infra`. Infra runs stay out of every rate. `allowlist_ok` and `step_cap_ok` are fixed at 1.0. The agent's own final text never decides the outcome.

## Data on disk
None. S41 owns no repository (D12).

## Disputes
Two tests contradict the spec and stay red (see the result): `TestSegmentToolCallIndexesSplitsIntoTwenties` (expects the second segment to start at step index 39) and `TestEvaluateAgentNodeJudgesEachSegmentWithContextAndRubric` (expects segment 2 context to start at step 35). With 20 calls per segment and call n at step index 2n-1, segment 2 starts at 41 and its context is steps 37 and 39.

## Checks
fmt-check, vet, build, e2e passed; `go test ./internal/services` fails only on the two disputed tests; everything else passes; cover not reached (make stops at test); lint NOT RUN.
