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
- `VerifyDependencies` also needs `EvalRepository` and `EventRepository` (the merged S54 shape; spec section 4.1 omitted them).

## How to try it
`make build && ./bin/forge compile --target nope` (exit 2, lists `agent-sdk, n8n, typescript`); `./bin/forge verify` in a built project.

## Disputes (tests that contradict the spec or other specs; left red)
See the S61 result report: T05, T08, T09 to T14, T16, T20.
