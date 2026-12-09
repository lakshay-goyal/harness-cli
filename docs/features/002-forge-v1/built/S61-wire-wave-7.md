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

## Eval runs answer from recorded fixtures (review fix, F01)
Rows T09, T10, T13 and T14 used to fail at L2: the S40 eval runner refused every connector in an eval run, and a write
node's idempotency key could not bind a node that had not run. Following S43 Q06 ("a later spec should give
`--eval-node` S27's fixture connectors, as S35 does"), `eval_runner.ts.tmpl` now:
- answers every connector from `tests/fixtures/connector_responses.json` (S27's fixture connector, the file S35
  simulations read). Without that file it still throws `connector_not_configured` (error_infra, fail closed);
- gives each node named by an idempotency key part a stand-in output (`eval:<case>` in the bound field), so a write in
  an eval run gets a per-case key. The write only reaches the simulate ledger under `<FORGE_DIR>/evals/<node>/run/`;
- shapes a simulated write's result after the node's output schema (S35's `buildSimulatedResult`), so the next node
  can bind its fields.

Tests: `internal/services/llm_eval_runner_node_test.go` (real Node, skipped without Node 22.18 or newer) covers the fixture read, the
simulated write, and the no-fixture `connector_not_configured` path. Goldens were rewritten with `-update`.
T13 now ends with `forge accept` because S49 R24 passes the simulate phase on acceptance. T14's seeded runs start
after the deploy, because S55 only counts runs since `DeployedAt`.
