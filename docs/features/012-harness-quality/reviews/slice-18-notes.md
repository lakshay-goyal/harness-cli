# Slice 18 implementation notes

- Part 3 preflight: after compile and before any builder call, `build` writes one shared proof case with schema
  examples for every step and block `example_out` for known blocks. The product `--proof` driver stubs every
  non-trigger, non-human step from `stub_nodes`/`stub_outputs` (no model or network calls) so bindings, edges,
  routes and approvals are tested. Both Node and Python strategies now run the whole workflow after every finished
  step with only that step (and earlier ones) real and the rest stubbed. A failed preflight names the failed step in
  `build_preflight_failed` and runs zero builders.
- Part 5 proof service: `internal/services/simulate/proof_service.go` holds the one shared scenario list
  (`ProofScenarios`), `ProductRunner`, `ProofOutcome`, Node/Python product runners (`--proof <case>` with per-run
  JSON outcomes), and the proof-sheet judge. Products run with injected clock, fixture news feed, recorded model
  answers, simulated send gate and approval decision; no real email or network is used. A missing framework package
  results in `not done: <Framework> is not installed`; the real-email row is always not done and names the explicit
  user-only headless rule.
- Proof sheet: `verifymodels.ProofSheet` is saved on the simulation run and L3 result, mapped into
  `simulatedtos.ProofSheetDTO`, printed by `forge simulate`, and rendered in the HTML report. A failed proof row
  fails the L3 layer; a not-run scenario keeps the layer from passing. Proof runs are wired in the app for
  block-based workflows.
- Tests: `tests/internal/services/build/whole_workflow_preflight_test.go`,
  `tests/internal/services/simulate/{proof_service_test,proof_demo_test,proof_simulation_test}.go`, mapper/CLI/report
  proof tests, and updated slice 17 order tests and TypeScript golden project files.

## Review fix round and decisions

- S06-087 decision (for the coordinator's main decision row): if nothing is new, send no email — suggested answer
  "yes, send nothing". The proof scenarios treat a second run with the same news as passing only when the second
  run sends nothing (or, when the workflow agrees to send a "nothing new" message, that message alone).
- Agent SDK `--proof` mode in `internal/assets/agentsdk/project/src/main.ts` accepts the shared case and reports
  `not_done` with the real framework name and zero framework steps; slice 22 replaces it with the direct Agent SDK
  runner. The Node product runner already uses `node src/main.ts --proof <case>` for agent-sdk.
- Proof runner checks `intake.CheckFrameworkRunProof` for every scenario outcome (wrong/empty framework fails,
  missing or zero framework steps for CrewAI/LangGraph/Agent SDK fails). Runner infrastructure errors are recorded
  as not done with the reason, never failed as a product failure or passed.
