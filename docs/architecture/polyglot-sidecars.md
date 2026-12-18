# Polyglot sidecars

How Forge talks to the TypeScript and Python programs that run the agent core. The decision is in
[ADR 0004](../decisions/0004-polyglot-sidecars-json-rpc-stdio.md). The normative protocol (JSON Schemas and
conformance transcripts) lives in `sidecars/protocol/` and is owned by S09. This page is a summary only.

## 1. Why sidecars
The official agent SDKs exist in TypeScript and Python, not in Go. Go keeps the rules, files and gates
(PRD section 5.1) and never imports an SDK type. A sidecar is a child process that runs the agent core and
reports back in a small, language-neutral protocol.

## 2. Picture

```
Go (internal/sidecar client)                 sidecar host (Node or Python)
   writes requests  ── stdin  ─────────────▶  reads one JSON line at a time
   reads messages   ◀─ stdout ─────────────   writes one JSON line per message
   shows logs       ◀─ stderr ─────────────   logs only, never messages
```

## 3. Framing
JSON-RPC 2.0, UTF-8, one message per line, no newline inside a message. stdout carries messages only.
stderr carries logs. Shutdown order: `sidecar.shutdown`, then close stdin, then kill the process.

## 4. Directions
- Forge sends requests; the sidecar answers each one.
- The sidecar sends `agent.event` as a notification: no `id`, never answered.
- The sidecar sends the request `gate.decide_tool_call` to ask Go if a tool call is allowed. If Go does not
  answer within 5 seconds, or errors, the answer is deny.

## 5. Methods (protocol_version 1)

| direction | method | params → result |
|---|---|---|
| Forge → sidecar | `sidecar.hello` | `{forge_version, protocol_version}` → `{protocol_version, language, sdk_version, capabilities}` |
| Forge → sidecar | `agent.run` | `AgentRunRequest` → `AgentRunResult` |
| Forge → sidecar | `agent.fork` | `{session_id, working_directory?}` → `{session_id}` |
| Forge → sidecar | `agent.abort` | `{run_id}` → `{aborted: bool}` |
| Forge → sidecar | `text.extract` (Python only) | `{html, url}` → `{text, title}` |
| Forge → sidecar | `sidecar.shutdown` | `{}` → `{}`, then the process exits |
| sidecar → Forge (notification) | `agent.event` | `{run_id, event}` |
| sidecar → Forge (request) | `gate.decide_tool_call` | `ToolCallRequest` → `ToolCallDecision` |
| sidecar → Forge (request) | `tool.call` | `{run_id, tool_name, input_json}` → `{text, is_error?}` (runs Forge's `read_page` / `search_web` for an active run) |

`AgentRunResult` has an optional `num_turns`: how many turns the agent took. The host sends 0 when the SDK gives no usable
number, and leaves the field out when the run ended without an SDK result. Forge treats both as "not known" and saves no
number. An event in `agent.event` has `schema_version` 2. The host does not send `seq`, `phase` or `elapsed_ms`: Forge's
event log adds them. A thinking block gives no event.

Forge's own research tools `read_page` and `search_web` are offered as in-process SDK MCP tools when the pinned SDK exposes
custom tools (`tool` + `createSdkMcpServer`; both pinned TypeScript 0.3.332 and Python 0.2.189 do). Calls reach Forge as
`tool.call`, still pass the gate and tool budget, and the SDK's `mcp__forge__read_page` name is normalized to `read_page`.
When a host's SDK lacks custom tools, research falls back to `WebSearch`/`WebFetch` and records `sdk_web_fallback`.

## 6. Error codes

| code | meaning |
|---|---|
| -32001 | capability not supported |
| -32002 | run aborted |
| -32003 | upstream SDK error |
| -32004 | budget exceeded |
| -32700 | parse error (the answer has `id: null`) |
| -32600 to -32603 | standard JSON-RPC errors (invalid request, method not found, invalid params, internal error) |

## 7. Capability routing
`FORGE_CORE` picks the host: `sidecar-ts` (default), `sidecar-py` or `scripted`. Each host lists what it can do
in `sidecar.hello`. A capability only one host has, such as `text.extract`, is routed to that host.

## 8. Toolchains
TypeScript needs Node ≥ 22.18. Python needs Python ≥ 3.11. When a toolchain is missing, its test suite prints
`NOT RUN (<reason>)`. That is never reported as passed. Go tests never need either.

## 9. Conformance transcripts
`sidecars/protocol/conformance/` holds request and answer transcripts that both hosts must pass. S09 is the
normative owner. A host that differs from a transcript is wrong.

## 10. How to add a capability
1. Add the JSON Schema in `sidecars/protocol/`.
2. Add conformance transcripts for it.
3. Implement it in one or both hosts.
4. Add the Go caller through `internal/sidecar` and an adapter in `internal/adapters`.
5. Add tests: transcripts, host suites (`make test-sidecars`) and a service test with the scripted adapter.

See also the [architecture overview](overview.md).
