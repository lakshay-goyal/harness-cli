# Slice 22 implementation notes — Agent SDK inside the Node engine

- Direct Agent SDK build: `agentSDKBuildStrategy` replaces the legacy TypeScript-first strategy for `agent-sdk`
  and follows the Node strategy order. A non-simple spec compiles with `compile-target/agent-sdk` on the shared Node
  engine target plus the `internal/assets/agentsdk/engine/project` overlay (`package.json`, `package-lock.json`,
  `src/forge/blocks.ts`, `agent_proof.ts`, `agent_sdk_proof.ts`) and the old helper files copied from
  `agentsdk/project/src/forge` (`run_agent.ts`, `agent_options.ts`, `agent_types.ts`, `agent_records.ts`,
  `tool_guard.ts`, `sdk_loader.ts`). The engine and `src/runtime/` are copied into `exports/agent-sdk/`.
- Pins stay `@anthropic-ai/claude-agent-sdk` 0.3.332 on Node `>=22.18.0`; the product `package.json` and
  `package-lock.json` carry them. `package-lock.json` has the direct pinned entries npm ci needs.
- `ProductEnvironmentService` installs the Agent SDK export with `npm ci` in `exports/agent-sdk` after one recorded
  yes (`python_environment.agent-sdk` in `.forge/config.json`). Without a yes it returns not-allowed and the build
  ends with `built, not run` (exit 7, no gate, D71/D77); `AskBeforeBuild` records only the yes because package files
  do not exist before compile. The compile load check runs `node src/main.ts --check` and marks `BuiltNotRun` while
  `node_modules/@anthropic-ai/claude-agent-sdk/package.json` is missing.
- Step runner: `run_agent.ts` exports `runAgentStep`; the Agent SDK product's `src/forge/blocks.ts` calls it for
  `text.write` (no tools) and `agent.task` (listed tools), with the tool guard allowlist, WebFetch egress, step cap,
  max turns = step cap + 1 and timeout kept per step. Agent task tools map friendly names (`web_search` → `WebSearch`)
  and the target refuses/agent filters write, send and shell tools: no agent gets a send or write tool.
- Engine integration: approvals, checks, branch, retries, idempotency/send-once and failure routes come from the shared
  Node engine; block nodes are generated already and skip the builder/L1 body path. SDK token usage is reported into
  the engine counting client so spans record `cost_source: "unknown"`, tokens and `model_calls` (D73).
- `framework_steps` counts Agent SDK step runs in `--proof`. The product proof mode replaces only the recorded model
  answer after the real SDK package query runs; a missing package prints `not_done: Agent SDK is not installed`.
  The proof sheet adds `agent_sdk_tools` ("The agent used only its allowed tools and stopped at its limit") for
  `agent-sdk`; the demo sheet passes every row except the real-email row.
- `CheckSpecForFramework` treats `agent-sdk` as a direct framework (no TypeScript intermediate). The D117 route
  warning is removed for `agent-sdk`; `stop`/`route(<id>)` are validated by the shared engine checks. The old
  single-agent spec shape still compiles as the simple raw project; every other shape uses the Node engine, so the
  single-agent-only refusals are gone. The detector accepts both layouts.
- Goldens were regenerated with `go test ./tests/internal/services/build -run Golden -update`: the agent-sdk
  `run_agent.ts` and `sdk_loader.ts` files changed (step runner and exported package name), and the TypeScript
  `src/main.ts` and `src/forge/node_context.ts` changed (proof hook and optional `data_egress`).
- S02-053 model tool-support bench: **not run** (no live bench/model network call in this slice). Action for the
  coordinator: run the bench once per candidate cheap model to check `agent.task` tool support and record the result;
  until then the Agent SDK framework page tells design that a cheap model must support tools for `agent.task`.
- Real Agent SDK package proof: the repository environment has no installed `@anthropic-ai/claude-agent-sdk` package,
  so the real-package proof run is not done here; the product proof wiring is tested with a scripted package in
  `node_modules` and reports `not_done` when the package is absent. Do not count a scripted package as the real one.

## Checks run
- Ran `go test ./...` (all Go unit/command tests, including the new T1–T5 tests and all updated old expectations): passed.
- Ran `go test ./tests/internal/services/build -run 'Golden' -update` and then the golden tests are covered by `go test ./...`: passed.
- Ran the Node runtime suite (`./scripts/run_or_not_run.sh typescript-runtime internal/assets/typescript node 22.18 node --test "**/*.test.ts"`): 1068 passed, 0 failed, 0 skipped.
- Ran targeted e2e `go test -tags e2e ./tests/e2e -run 'TestCompileAgentSDKTarget' -v`: passed.
- Ran `go build ./...`, `go vet ./...`, `go vet -tags e2e ./...`, `go test ./... -run '^$'`: passed.
- Not run (as instructed): `make verify` and `golangci-lint`. Python runtime/sidecar tests were not changed and were not run. Full e2e suite was not run. Real Agent SDK package proof could not run here because `@anthropic-ai/claude-agent-sdk` is not installed in this checkout; tests use a scripted package stand-in and the missing-package `not_done` path is tested.
