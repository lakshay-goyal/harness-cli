# S61 · Wire wave 7: what was built

## Commands now available
`forge verify`, `forge monitor`, `forge history`, `forge rollback`, `forge recipes promote`. `forge compile --target` now accepts `typescript`, `n8n` and `agent-sdk`.

## Files by layer
- Wiring: `internal/app/app.go` (`addWaveSevenServices`, `addVerifyService`, `newAgentEvalRunner`, `addMonitorService`, `monitorRunTimeout`, `newCompileTargets`, the `reportPageWriter` adapter, five new repositories in `repositorySet`, four new `App` fields).
- CLI: `internal/cli/root_command.go` registers the four commands and adds `promote` under one `recipes` variable.
- Docs: feature README wiring status, features index.

## Rules
- The HTML writer calls `RenderReportFile(ReportRenderOptions{})`, so the page goes to `.forge/reports/` next to the JSON report.
- The trajectory eval gets `NewEventLogTrajectorySource` instead of the no-source value.
- A bad `FORGE_DEPLOY_RUN_TIMEOUT` gives the monitor 30 minutes; a bad sidecar setting gives a nil agent eval runner (agent nodes stay `unknown`). Neither stops start-up.
- Accepted exception to R10: `NewApp` builds one extra `services.NewSecretScanner()` for the redacting logger, because the logger must exist before the App. Both use the default rules.
- `VerifyDependencies` also needs `EvalRepository` and `EventRepository` (the merged S54 shape; spec section 4.1 omitted them).

## How to try it
`make build && ./bin/forge compile --target nope` (exit 2, lists `agent-sdk, n8n, typescript`); `./bin/forge verify` in a built project.

## Disputes (tests that contradict the spec or other specs; left red)
After review round 2, T05, T08, T16 and T20 pass. T09, T10, T13 and T14 stay red: the real x-posting full ladder stops at L2, because eval runs have no connectors (S40 `createMissingConnectorRegistry`), so the edge next_post to draft cannot run.

## Open items
These four e2e rows are **not passing**, so `make test-e2e` (and `make verify`) stays red until they are settled:
- T09 `TestVerifyWritesTraceabilityWithL4Criteria`
- T10 `TestVerifyRunsTheHolisticJudgeAndMarksAFallback`
- T13 `TestBuildVerifySimulateRunWithoutSeededPhases`
- T14 `TestMonitorTripsAndCapturesARegressionFixtureAfterAFailedRun`

Cause (an open product gap outside the S61 Owns cell): `forge verify` exits 6 at L2. The S40 eval runner (`eval_runner.ts.tmpl`, `createMissingConnectorRegistry`) refuses every connector in an eval run, so the edge next_post to draft fails with `connector_not_configured` and the edge publish to record fails with `missing_input`. The fix needs an orchestrator decision: give eval runs fixture connectors (S40/S43), or change the e2e fixture spec so the L2 data edges use no connector node. The test assertions stay as written.
