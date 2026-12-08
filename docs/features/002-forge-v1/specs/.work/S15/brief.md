# S15 brief · agent-sidecar-typescript

## Task row (08-workflow.md)
| S15 | agent-sidecar-typescript | REQ-C03 | S07, S09 | 2 | deep | `sidecars/typescript/**` |
Every feature spec also owns `docs/features/002-forge-v1/built/S15-agent-sidecar-typescript.md`.

## Requirement card (02-requirements.md)
REQ-C03 · Q02 answer · Polyglot: Go talks to in-repo TypeScript and Python sidecars over one protocol ·
builds: sidecar protocol, Go client, TS host, Python host, sidecar core adapter · specs S09, S15, S16, S17.

## Human ask (task prompt + 03-answers.json Q02)
"the same codebase should provide the Python or TS integration and Go talks to them directly".
Q02 interpretation: in-repo sidecars speak one JSON-RPC 2.0 protocol over stdio; Go starts them as child
processes; the agent core is the Claude Agent SDK in both sidecars, chosen by config.

## Decisions that bind this spec (decisions.md)
- D02 polyglot sidecars, one JSON-RPC 2.0 stdio protocol, FORGE_CORE chooses the host.
- D06 goroutines only in internal/sidecar etc. (Go only; not relevant to TS, but the TS host is the other end of S09's reader goroutine).
- D07 TS tests need zero npm packages: `node --test`, type stripping, Node >= 22.18; SDK-backed clients load lazily.
- D08 default models (builder claude-opus-5-5 …) are chosen by Go; the host passes `model` through.
- D11 research on the web; D12 SDK names from official docs, cited, never guessed.

## Architecture rows (05-architecture.md)
- §1: polyglot layer `sidecars/typescript (Claude Agent SDK, TS)`; Go never imports SDK types.
- §2: `sidecars/typescript/` = the TS sidecar host (Node >= 22.18), own package.json, own tests; must NOT contain Go.
- §4: framing one JSON object per line, UTF-8, `\n`; stderr logs only; Forge forwards stderr at debug;
  sidecar → Forge request `gate.decide_tool_call` and "no answer = deny"; conformance transcripts replayed with the SDK stubbed;
  `make test-sidecars` prints NOT RUN when the toolchain is missing.
- §8: fail closed; untrusted text is data; secrets are references.

## Contracts I implement or depend on (06-contracts.md)
- §6 protocol table: `sidecar.hello`, `agent.run`, `agent.fork`, `agent.abort`, `sidecar.shutdown`,
  notification `agent.event {run_id, event}`, request `gate.decide_tool_call` (5 s timeout or error ⇒ deny);
  error codes -32001 capability not supported · -32002 run aborted · -32003 upstream SDK error · -32004 budget exceeded · -32700…-32603.
- §5 S07: `AgentRunRequest{RunID, ProfileName, SystemPrompt, Prompt, Model, AllowedTools, WriteAllowlist, MaxTurns, TokenBudget, OutputSchemaJSON, ResumeSessionID, WorkingDirectory}`,
  `AgentRunResult{SessionID, FinalText, StructuredOutputJSON, Usage, StopReason completed|max_turns|budget|aborted|error}`,
  `Usage{Model, InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens, CostUSD}`,
  `Event{At, RunID, Type run_started|assistant_text|tool_call|tool_result|gate_decision|usage|run_finished|error|…, Data}`.
- §5 S08: `ToolCallRequest{Phase, ProfileName, ToolName, InputJSON, TargetPath, EffectClass}`, `ToolCallDecision{Allow, Capture, Reason}`.
- §5 S09: Go `sidecar.Start` spawns, runs `sidecar.hello`, checks `protocol_version`; `ProcessSpec{Language typescript|python, Command, WorkingDirectory, Env, HandshakeTimeout}`.
- §4 env: `FORGE_SIDECAR_HOME` (S09), `FORGE_LOG_LEVEL` (exists, default warn).

## What is not yet written
S09's spec (wave 1) is not on disk at writing time, so the conformance transcript file format and the
exact JSON field names are taken from 06-contracts.md §6 with safe defaults recorded as open questions.
