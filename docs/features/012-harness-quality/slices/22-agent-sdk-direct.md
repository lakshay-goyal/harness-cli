# Slice 22: Agent SDK inside the Node engine

Ledger: S01-018, 093, 108; S02-050 to 053, 098, 124; S05-105, 115; S06-073, 103.
Spec: S01 step 5 Agent SDK row; S02 step 4 Agent SDK; S06 part 5 Agent SDK row; decisions D08, D09, D11, D22, D70, D73 (Agent SDK products write spans), D77, D109, D117 (route warning until wired here). Depends on slice 14a Node runtime, slice 16 blocks, slice 17 Node strategy/productProgram, slice 18 proof service.

## Facts
- Agent SDK product today: `internal/assets/agentsdk/project/package.json.tmpl:12-16` pins `@anthropic-ai/claude-agent-sdk` 0.3.332 (+ @anthropic-ai/sdk 1.14.0, MCP SDK 1.32.2, zod 4.6.7), engines node >=22.18.0, scripts check/start; `src/main.ts:1-3,30-44` raw one-agent modes `--check|--run-once|--eval-case`, no workflow engine/`--proof`; `src/forge/run_agent.ts:86-123` `runAgentOnce` calls `sdk.query` directly, tool guard, timeout timer `:105`, step cap via guard, writes events/run summary (raw agent, not engine step); `tool_guard.ts:18-51` allowlist, WebFetch egress, eval sandbox, `step_cap`/onStepCapReached `:55-66`; `agent_options.ts:25-55` permissionMode dontAsk, PreToolUse hook, maxTurns=step_cap+1 (compile-target/agent-sdk/guards.go:30), model via toOpenRouterModel; `sdk_loader.ts:15-24,77-97` OpenRouter base URL/key/model; `agent_types.ts:8-11` AgentDefinition single agent; `eval_mode.ts` + verify `agent_sdk_eval_runner.go:52-70,140-185`.
- Target/guards: `compile-target/agent-sdk/guards.go:53-86` CheckSpec single-agent: findUnsupportedRootParts/checkExactlyOneAgent, findAgentRoot `:119`, only edge [trigger,agent] `:143`, refuses uses/retry/idempotency_key/replay/human/rules/on_fail `:160-183`, tools `:190-220`, trigger-only inputs `:274-293`, timeout ms `:297-311`; `target.go:25-30,60-104` renders `assets.AgentSDKProjectTemplateDirectory` only (no shared runtime copy); `doc.go:1-3` small single-agent project.
- Node engine shared: `internal/assets/typescript/target.go:25-34,103` copies `internal/assets/typescript/runtime` via CopyRuntimeFiles; agent-sdk does NOT copy `src/runtime/`; engine `typescript/project/src/forge/run_workflow.ts:53-117` runWorkflowOnce order/edges/routes/approval stop/spans modelCostOf `:145-152`; `run_node.ts:27-117` node wrapper retry/approvals/effect gate/connector/idempotency; `typescript/project/src/main.ts:1-5,33-55` modes `--check|--run-once|--simulate|--eval-node`, no `--proof` yet (slice 18).
- Assets/limits: `internal/assets/agentsdk_assets.go:6-10`, `typescript_runtime_assets.go:5-11`; `sidecars/typescript/package.json:13-18` own 0.3.332 dependency+lock; product dependency separate node_modules (`deploy_service.go:108-109`), fake SDK e2e `tests/e2e/testdata/fake_agent_sdk/package.json`; deploy guard says Forge never runs npm install `deploy_service_guards.go:154-174`; install ADR `docs/decisions/0010-install-packages-in-the-project.md` (from slice 6, covers npm ci/Agent SDK); no version file yet in this checkout (slice 6).
- Lint: D117 route warning for agent-sdk until wired here (no dedicated rule code found except L0-17 `can_be_built_rule.go`).
- Tests/goldens: `tests/internal/services/build/agent_sdk_target_test.go`, `agent_sdk_target_definition_test.go`, `agent_sdk_target_golden_test.go:105,138`, `agent_sdk_target_node_test.go:31-157`; goldens `testdata/golden/agentsdk/{minimal_agent,job_search_agent}/files.txt` single-agent; node engine tests `internal/assets/typescript/**/*.test.ts`.

## Behaviour
1. Direct Agent SDK build uses the Node runtime family/BuildStrategy and copies the shared Node engine into `exports/agent-sdk/` (`src/runtime/`, engine files); keep pinned `@anthropic-ai/claude-agent-sdk` 0.3.332 and Node >=22.18.0; npm ci in product after yes via slice 6 env/install ADR; load check "built, not run" if package missing (D77/D71 rule), real package runs in proof.
2. Move `run_agent.ts` into a step runner called by the Node engine for `text.write` (agent run without tools) and `agent.task` (agent with listed tools); `code.custom` = model writes TypeScript; the whole flow (trigger, transform, check, branch, approval, email send, log write) runs in the shared Node engine; approvals/retries/send-only-once/failure routes come from engine; agent task is a step whose result flows onward. Approval blocks work in Agent SDK with Forge approval file; agents never get send/write tools (engine sends after checks/approval); remove single-agent-only CheckSpec refusals now the engine is used.
3. Keep tool guard/allowlist, WebFetch egress, step cap, timeout/step limit per agent step; agent SDK products write spans/model calls with cost_source unknown (D73); framework_steps counted where SDK runs (>0).
4. Route/on_fail: wire stop/route in Agent SDK via engine; remove n8n/agent-sdk D117 warning once wired; lint/CheckSpec agrees with builder.
5. Proof: Node runner runs `node src/main.ts --proof <case>`; real Agent SDK package must run (replace only news, model answer, send); extra row: agent used only its allowed tools and stopped at its limit; demo workflow passes every proof sheet row except real email in Agent SDK; demo design valid + every CheckSpec accepted spec compiles; bench tests cheap model tool support once per model and says so during design if unsupported (S02 row).

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Direct Agent SDK build copies shared Node engine; pinned SDK version/Node range; npm ci after yes; missing package built-not-run not passed; real SDK in proof |
| T2 | Engine step runner invokes SDK for text.write/agent.task with allowed tools/limits; code.custom TS; approval/retry/check/branch/send-once/failure routes via engine; no send/write tool for agent |
| T3 | Tool guard allowlist/egress/step cap/timeout still enforced; agent stops at limit; spans/model_call written cost unknown; framework_steps >0 |
| T4 | stop/route wired in Agent SDK engine; lint/CheckSpec no warning and accept/reject consistently; old single-agent specs still compile as simple case |
| T5 | Proof runner real SDK, allowed tools + stopped at limit row, demo proof sheet Agent SDK all rows except real email; design/CheckSpec compile Agent SDK; model tool-support bench note |
| T6 | Goldens/docs/glossary updated; D117 warning removed for agent-sdk |

## Out of scope
Other frameworks (19-21), templates/SETUP (23), real email, bench live model checks (record action if not run).
