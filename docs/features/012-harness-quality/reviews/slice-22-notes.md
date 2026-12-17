# Slice 22 implementation notes — Agent SDK inside the Node engine

- Direct Agent SDK build: `agentSDKBuildStrategy` replaces the legacy TypeScript-first strategy for `agent-sdk`
  and follows the Node strategy order. A non-simple spec compiles with `compile-target/agent-sdk` on the shared Node
  engine target plus the `internal/assets/agentsdk/engine/project` overlay (`package.json`, `package-lock.json`,
  `src/forge/blocks.ts`, `agent_proof.ts`, `agent_sdk_proof.ts`, plus their Node unit tests) and the old helper files
  copied from `agentsdk/project/src/forge` (`run_agent.ts`, `agent_options.ts`, `agent_types.ts`, `agent_records.ts`,
  `tool_guard.ts`, `sdk_loader.ts`). The engine and `src/runtime/` are copied into `exports/agent-sdk/`.
- Pins stay `@anthropic-ai/claude-agent-sdk` 0.3.332 on Node `>=22.18.0`; both the simple single-agent project and
  the Node-engine project ship a complete npm lock (`package-lock.json.tmpl`: all transitive entries, integrity
  hashes and optional native CLI packages), so `npm ci` installs the runnable real SDK for either project. Golden
  projects include the rendered lock.
- Build tests/fixtures for `agent-sdk` are generated into an export-scoped store (`exports/agent-sdk`) and the real
  L1 runner starts node in `exports/agent-sdk`; root `tests/nodes` files are never overwritten. The real build test
  `TestAgentSDKDirectBuildGeneratesAndRunsTestsInTheExport` covers a fresh trigger/action/check spec and a root
  `tests/nodes/guard.test.ts` sentinel.
- `ProductEnvironmentService` installs the Agent SDK export with `npm ci` in `exports/agent-sdk` after one recorded
  yes (`python_environment.agent-sdk` in `.forge/config.json`). It uses the shared link guard (refuses a linked
  export), install lock (`ErrPythonInstallRunning`), writes `forge-made.txt` and `forge-ready.txt`, and checks both
  the pinned 0.3.332 version and a real `node -e` import of `@anthropic-ai/claude-agent-sdk` before reporting ready.
  Without a yes it returns not-allowed and the build ends with `built, not run` (exit 7, no gate, D71/D77);
  `AskBeforeBuild` records only the yes because package files do not exist before compile. The engine compile load
  check runs `node src/main.ts --check` and marks `BuiltNotRun` while the package manifest is missing; the simple
  single-agent project has no compile node check and its run readiness comes from `ProductEnvironmentService`.
- Step runner: `run_agent.ts` exports `runAgentStep`; the Agent SDK product's `src/forge/blocks.ts` calls it for
  `text.write` (no tools) and `agent.task` (listed tools), with the tool guard allowlist, WebFetch egress, step cap,
  max turns = step cap + 1, timeout and the node's JSON output schema (`outputFormat`) kept per step. The engine
  block wraps `runAgentStep` in `withRetry`/`retryPolicyFor` (a timeout is a retryable `TimeoutError`; retries follow
  the node's policy) and wraps all block errors, including the early agent path, in typed `WorkflowError`s; the
  `WorkflowErrorCode` union carries `llm_failed`, `step_cap`, `timeout` and `retry_exhausted`, so failures route and
  simulations report a workflow failure instead of an uncaught error. The guard allows the SDK's internal
  `StructuredOutput` answer tool only when a schema exists and never counts it as a tool step. Agent task tools map
  friendly names (`web_search` → `WebSearch`); the target `CheckSpec`/`Compile` refuses write/send/shell tools for
  both engine `agent.task` settings and simple `node.Tools`, in camel, snake and all-caps spellings and `mcp:` forms,
  and the runtime step normalizer refuses them too: no agent gets a send or write tool.
- Old single-agent specs with any `on_fail: route(...)` are forced onto the shared Node engine, where failure routing
  runs; the simple raw project remains only for routed-free single-agent shapes.
- Engine integration: approvals, checks, branch, retries, idempotency/send-once and failure routes come from the
  shared Node engine; block nodes are generated already and skip the builder/L1 body path. SDK token usage is reported
  into the engine counting client so spans record `cost_source: "unknown"`, tokens and `model_calls` (D73).
- `framework_steps` counts Agent SDK step runs in `--proof`. In proof mode the real SDK package runs against a local
  `127.0.0.1` Anthropic Messages API fixture server that serves the case's recorded model answer (text, or the
  `StructuredOutput` tool call for a schema), so only the model answer, news fixtures and send are faked. A missing
  package prints `not_done: Agent SDK is not installed`. Guard facts (`agent_proof_checked`, `agent_tools_only_allowed`,
  `agent_stopped_at_limit`, `agent_tool_calls`) come from actual tool calls, allowlist decisions and step-cap stops:
  a zero-tool step does not count as checked, a failed step marks the run failed, a failed probe summary is not
  recorded, and the engine probe is gated on a successful run (with no failed run) like the simple path; a failing
  product reports `agent_proof_checked: false`. A real-SDK guard probe (one allowed `Read` call, then a denied call at
  `step_cap` 1) proves the Agent SDK extra row. The simple single-agent project answers only the `proof-full_run`
  scenario and honestly reports `nodes_run` for its one agent step (trigger nodes are not run and are counted as
  skipped); every other `proof-*` scenario prints `status: "not_done", unsupported: true`, which the proof sheet
  shows as not done on that row instead of passing a row it did not run.
- `CheckSpecForFramework` treats `agent-sdk` as a direct framework (no TypeScript intermediate). The D117 route
  warning is removed for `agent-sdk`; `stop`/`route(<id>)` are validated by the shared engine checks. The old
  single-agent spec shape still compiles as the simple raw project when it has no route; every other shape uses the
  Node engine, so the single-agent-only refusals are gone. The detector accepts both layouts.
- Goldens were regenerated with targeted `go test ./tests/internal/services/build -run ... -update`: changed simple
  `agentsdk/{job_search_agent,minimal_agent}` files are `src/main.ts` (proof honesty/checked fixes), `files.txt`, and
  the new rendered `package-lock.json`; changed shared TypeScript goldens are `x_posting` and `all_kinds`
  `src/main.ts` (proof `failRun` hook) and `src/forge/workflow_errors.ts` (extended `WorkflowErrorCode`).
- Agent SDK Node unit tests live in `internal/assets/agentsdk/engine/project/src/forge/{agent_proof,blocks}.test.ts`
  and run through `TestAgentSDKEngineNodeUnitTestsPass`; simple project Node tests run through the existing helper test.
- S02-053 model tool-support bench: **NOT_RUN** (no live bench/model network call in this slice). The design-time
  warning is present in `internal/assets/frameworks/agent-sdk.md` ("A cheap model must support tools for `agent.task`;
  test it once per model with the bench...") and covered by tests that the framework page and the Agent SDK design
  prompt contain it. Owner action for the coordinator: run the bench once per candidate cheap model to check
  `agent.task` tool support and record the result; until then keep the design warning and pick tool-capable models.

## Red-first evidence
- Added/changed failing tests before each fix: forbidden/all-caps tools and simple `node.Tools` refusal + route forcing
  (`TestAgentSDKTargetRefusesWriteAndSendToolsOnSimpleAgent`, `TestAgentSDKRouteOnFailForcesTheNodeEngine`,
  `TestMapAgentToolsMapsBuiltinAndMCPToolNames`), CLI node wording for agent-sdk, agent proof zero-tool/failed facts
  (`agent_proof.test.ts`), engine typed failure/routing/simulation and timeout retry
  (`TestAgentTaskFailureIsTypedForFailureRoutingAndSimulation`, `TestAgentTaskRetriesAfterTimeout`), simple proof
  sheet unsupported rows (`TestSimpleAgentSDKProofSheetMarksNonFullRunRowsNotDone`), failing/failed-probe simple
  proof checked false, Agent SDK environment pinned/load/link/lock/marks, simple real `npm ci`, and export-scoped
  build tests. Each was run failing before the matching production change.

## Checks run
- `go test ./tests/internal/services/build ./tests/internal/services/simulate ./tests/internal/services/design ./tests/internal/blocks ./tests/internal/app ./tests/internal/services/verify ./tests/internal/cli/buildcommands ./tests/internal/assets -count=1`: all passed (build includes the real `npm ci` simple-project test and real-node helper/golden tests).
- `go test -tags e2e ./tests/e2e -run 'TestCompileAgentSDKTarget|TestForgeSimulateRunsTheProofSheetOnABlockWorkflow' -count=1`: passed.
- Engine Node unit tests (`agent_proof.test.ts`, blocks engine tests) ran through `TestAgentSDKEngineNodeUnitTestsPass`; simple-project Node unit tests ran through `TestAgentSDKHelperTestsPassWithRealNode`; direct `node --test internal/assets/agentsdk/engine/project/src/forge/agent_proof.test.ts` and `run_agent.test.ts` passed.
- Real package proof in scratch: installed the golden product lock with `npm ci --ignore-scripts` into a scratch folder; ran `FORGE_REAL_AGENT_SDK_NODE_MODULES=<scratch node_modules> go test ./tests/internal/services/simulate -run 'TestDemoProofSheetAgentSDKWithRealPackage' -count=1 -v`: passed (demo proof sheet passes every row except the real-email row using the real pinned SDK, local Messages API fixture server and guard probe).
- After the final proof-checked gating tweak, reran `go test ./tests/internal/services/build -run 'TestAgentSDKSimpleProof|TestAgentSDKDirectBuildGenerates|TestAgentSDKStrategy|MapAgentTools|AgentSDKTarget'`, the `simulate` simple/demo proof tests, the compiled engine Node unit test (`TestAgentSDKEngineNodeUnitTestsPass`), simple helper/compiled project tests, and the targeted e2e command: all passed.
- Not run (as instructed): `make verify` and `golangci-lint`. Full e2e suite was not run. No live bench/model call was made (S02-053 remains NOT_RUN with owner action above).
