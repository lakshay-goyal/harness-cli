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

## Review fixes
Two tests had off-by-one step index expectations (segment 2 starts at step 41, its context is steps 37 and 39). They were corrected; the production code was right. Added `ErrTrajectoryVerdictInvalid` (exit 1, `trajectory_verdict_invalid`) for bad verdicts. A cancel after the last run is now reported. Calls and results with an empty tool_use_id are never matched. Review finding F04 (threshold failures dropped by the 20-failure cap) is disputed: T14/E23 pin "first 20 failures in order".

## Checks
`make verify`: fmt-check, vet, build, test, test-race, e2e, sidecars, typescript runtime, cover (91.9%) passed; lint NOT RUN (golangci-lint is not installed).
