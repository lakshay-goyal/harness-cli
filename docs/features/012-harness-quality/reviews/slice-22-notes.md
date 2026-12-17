# Slice 22 implementation notes — Agent SDK inside the Node engine

- Direct Agent SDK build: `agentSDKBuildStrategy` replaces the legacy TypeScript-first strategy for `agent-sdk`
  and follows the Node strategy order. A non-simple spec compiles with `compile-target/agent-sdk` on the shared Node
  engine target plus the `internal/assets/agentsdk/engine/project` overlay (`package.json`, `package-lock.json`,
  `src/forge/blocks.ts`, `agent_proof.ts`, `agent_sdk_proof.ts`, plus their Node unit tests) and the old helper files
  copied from `agentsdk/project/src/forge` (`run_agent.ts`, `agent_options.ts`, `agent_types.ts`, `agent_records.ts`,
  `tool_guard.ts`, `sdk_loader.ts`). The engine and `src/runtime/` are copied into `exports/agent-sdk/`.
- Pins stay `@anthropic-ai/claude-agent-sdk` 0.3.332 on Node `>=22.18.0`; the product `package.json` and
  `package-lock.json` carry them. `package-lock.json` is the complete npm lock (all transitive entries, integrity
  hashes and the optional native CLI packages), so `npm ci` installs the runnable real SDK on each platform.
- `ProductEnvironmentService` installs the Agent SDK export with `npm ci` in `exports/agent-sdk` after one recorded
  yes (`python_environment.agent-sdk` in `.forge/config.json`). Without a yes it returns not-allowed and the build
  ends with `built, not run` (exit 7, no gate, D71/D77); `AskBeforeBuild` records only the yes because package files
  do not exist before compile. The compile load check runs `node src/main.ts --check` and marks `BuiltNotRun` while
  `node_modules/@anthropic-ai/claude-agent-sdk/package.json` is missing.
- Step runner: `run_agent.ts` exports `runAgentStep`; the Agent SDK product's `src/forge/blocks.ts` calls it for
  `text.write` (no tools) and `agent.task` (listed tools), with the tool guard allowlist, WebFetch egress, step cap,
  max turns = step cap + 1, timeout and the node's JSON output schema (`outputFormat`) kept per step. The guard allows
  the SDK's internal `StructuredOutput` answer tool only when a schema exists and never counts it as a tool step.
  Agent task tools map friendly names (`web_search` → `WebSearch`); the target, CheckSpec/Compile and the runtime
  allowlist refuse write/send/shell names (camel-case, snake_case and `mcp:`/`mcp__` spellings alike): no agent gets
  a send or write tool.
- Engine integration: approvals, checks, branch, retries, idempotency/send-once and failure routes come from the
  shared Node engine; block nodes are generated already and skip the builder/L1 body path. SDK token usage is reported
  into the engine counting client so spans record `cost_source: "unknown"`, tokens and `model_calls` (D73).
- `framework_steps` counts Agent SDK step runs in `--proof`. In proof mode the real SDK package runs against a local
  `127.0.0.1` Anthropic Messages API fixture server that serves the case's recorded model answer (text, or the
  `StructuredOutput` tool call for a schema), so only the model answer, news fixtures and send are faked. A missing
  package prints `not_done: Agent SDK is not installed`. Guard facts (`agent_proof_checked`, `agent_tools_only_allowed`,
  `agent_stopped_at_limit`, `agent_tool_calls`) come from actual tool calls, allowlist decisions and step-cap stops;
  a zero-tool run or a failed step never claims a passed check. A real-SDK guard probe (one allowed `Read` call, then
  a denied call at `step_cap` 1) proves the Agent SDK extra row, and simple single-agent projects answer `--proof` too.
- `CheckSpecForFramework` treats `agent-sdk` as a direct framework (no TypeScript intermediate). The D117 route
  warning is removed for `agent-sdk`; `stop`/`route(<id>)` are validated by the shared engine checks. The old
  single-agent spec shape still compiles as the simple raw project; every other shape uses the Node engine, so the
  single-agent-only refusals are gone. The detector accepts both layouts.
- Goldens were regenerated with `go test ./tests/internal/services/build -run Golden -update`: changed files are the
  agent-sdk `run_agent.ts`, `tool_guard.ts` and `main.ts`, plus the shared TypeScript `src/main.ts` proof hook.
- Agent SDK Node unit tests live in `internal/assets/agentsdk/engine/project/src/forge/{agent_proof,blocks}.test.ts`
  and run through `TestAgentSDKEngineNodeUnitTestsPass`; simple project Node tests run through the existing helper test.
- S02-053 model tool-support bench: **not run** (no live bench/model network call in this slice). Action for the
  coordinator: run the bench once per candidate cheap model to check `agent.task` tool support and record the result;
  until then the Agent SDK framework page tells design that a cheap model must support tools for `agent.task`.

## Checks run
- Ran `go test ./tests/internal/services/build ./tests/internal/services/simulate ./tests/internal/services/design ./tests/internal/app ./tests/internal/blocks` after the final changes: all passed.
- Ran `go test -tags e2e ./tests/e2e -run 'TestCompileAgentSDKTarget|TestForgeSimulateRunsTheProofSheetOnABlockWorkflow'`: passed.
- Ran the Node runtime suite (`./scripts/run_or_not_run.sh typescript-runtime internal/assets/typescript node 22.18 node --test "**/*.test.ts"`): 1068 passed, 0 failed, 0 skipped.
- Real package check in scratch: generated the product lock with `npm install --package-lock-only`; `npm ci --ignore-scripts` in a scratch product installed `@anthropic-ai/claude-agent-sdk` 0.3.332 and its `claude-agent-sdk-darwin-arm64` binary. Ran `FORGE_REAL_AGENT_SDK_NODE_MODULES=<scratch node_modules> go test ./tests/internal/services/simulate -run TestDemoProofSheetAgentSDKWithRealPackage -v`: passed (demo proof sheet passes every row except the real-email row, using the real SDK, the local Messages API fixture server and the guard probe). Also ran a scratch simple single-agent project `--proof` with a `JobShortlist` schema against the real package: succeeded with structured output and guard facts.
- Ran `go build ./...`, `go vet ./...`, `go vet -tags e2e ./...`: passed.
- Not run (as instructed): `make verify` and `golangci-lint`. Python runtime/sidecar tests were not changed and were not run. Full e2e suite was not run.
