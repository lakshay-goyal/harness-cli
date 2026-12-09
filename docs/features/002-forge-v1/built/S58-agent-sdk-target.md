# S58 built: Agent SDK compile target

## What was built
A second `forge compile` target, `agent-sdk`, plus an eval runner for agent nodes. Neither is registered yet:
wire-wave-7 (S61) adds `services.NewAgentSDKTarget(assets.AgentSDKTemplateFiles, specService.SpecHash)` to the
targets of `NewCompileService`, builds `NewAgentSDKEvalRunner(...)`, and adds T37 and T38 to the wave 7 e2e file.

- **Target** (`agent-sdk`): a spec whose work is one `agent` node (plus at most one `trigger` node, edge
  `[trigger, agent]`) becomes a small TypeScript project on `@anthropic-ai/claude-agent-sdk`. The agent runs once
  with only its listed tools, a hard step cap, an optional structured output, `permissionMode: "dontAsk"`, a
  `PreToolUse` guard hook (allowlist, step cap, `data_egress` hosts), a run record and an S07-shaped event log.
- **Eval runner** (`AgentSDKEvalRunner.RunAgentEval`): runs one agent node of any spec on one eval case in a sandbox
  (fixture MCP servers, `workspace/` as the only writable folder), then appends the events in S54 §4.4's order and
  one `outcome_check` per provable final-state check (`output_schema`, `effects`).

## Files by layer
- assets: `internal/assets/agentsdk_assets.go`; `internal/assets/agentsdk/project/**` (templates `package.json.tmpl`,
  `connectors.example.json.tmpl`, `prompts/NODE_ID.md.stub.tmpl`, `src/agent.ts.tmpl`; verbatim `tsconfig.json`,
  `src/main.ts`, `src/forge/*.ts`; the `*.test.ts` files are never copied).
- errors: `internal/apperrors/agent_eval_errors.go` (`ErrAgentEvalInvalid` exit 2, `ErrAgentEvalRunFailed` exit 9,
  `ErrAgentEvalMisconfigured` exit 1). The target reuses S34's compile errors.
- services: `agent_sdk_target.go` (target, definition, render, write), `agent_sdk_target_guards.go` (every refusal of §4.4),
  `agent_sdk_eval_runner.go`, `agent_sdk_eval_runner_guards.go`.
- test data: `internal/services/testdata/golden/agentsdk/{job_search_agent,minimal_agent}/` (made with `-update`).

## Rules worth knowing
- Fail closed: any shape the target cannot compile is `ErrCompileSpecUnsupported` (exit 2) and nothing is written.
- The prompt stub (`prompts/<id>.md`) is LLM-owned: written once, kept on recompile. Spec text reaches TypeScript only as JSON.
- Positive timeouts under 1 ms round up to 1 ms. A denied tool call never uses a step.
- The eval runner reads no judge or expectation text and appends nothing for a broken run.

## Data on disk
- Compiled project: 16 files (15 templated, 1 LLM-owned). Runs write `<FORGE_DIR>/runs/<run-id>/agent_events.jsonl` and `agent_run.json`.
- Eval sandbox: `<SandboxDirectory>/<run id>/` (kept for inspection), with `eval_case.json`, `workspace/`, `node_modules` link.

## How to try it
- `go test ./internal/services/ -run 'AgentSDK|AgentDefinition|AgentOutput|AgentTimeout|AgentTrigger|MapAgent|CompiledAgent|AgentEval'`
- `node --test "internal/assets/agentsdk/project/src/forge/*.test.ts"` (Node >= 22.18; NOT RUN without it).
- After S61: `forge compile --target agent-sdk --out agent`, then `cd agent && node src/main.ts --check`.

## Known issue (test dispute)
The TypeScript test "the eval guard keeps file tools inside the workspace" (T46, `tool_guard.test.ts`) expects `Edit`
to be allowed, but its own definition does not list `Edit` in `allowed_tools`. R21 says a tool outside the allowlist is
denied (T26 proves it for `Bash`), so the code follows the spec and that one assertion stays red. Because
`TestAgentSDKHelperTestsPassWithRealNode` (T24) runs every TypeScript test, it is red too, and so is `make test`.
Fix: add `Edit` to `allowed_tools` in that test (feature-tdd owns it).
