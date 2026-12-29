# Forge TypeScript sidecar host

This folder is the program Forge starts when `FORGE_CORE=sidecar-ts`. It runs the Claude Agent SDK
(`@anthropic-ai/claude-agent-sdk`) for Forge's agent phases and speaks the protocol in
[`../protocol/README.md`](../protocol/README.md): JSON-RPC 2.0, one JSON object per line, Forge → host on stdin,
host → Forge on stdout, logs on stderr.

## Run it

Node 22.18.0 or later is required (it runs `.ts` files directly; there is no build step).

```bash
cd sidecars/typescript
npm ci                       # installs the pinned SDK; without it the host runs but announces no agent capabilities
node bin/forge-sidecar.mjs   # what Forge runs; type lines such as the one below, then close stdin
```

```json
{"jsonrpc":"2.0","id":1,"method":"sidecar.hello","params":{"forge_version":"dev","protocol_version":1}}
```

`FORGE_LOG_LEVEL` (`debug`, `info`, `warn`, `error`; default `warn`) sets the stderr log level. The host reads no
other environment variable; the SDK reads its own credentials.

## Test it

```bash
cd sidecars/typescript
node --test "test/**/*.test.ts"   # the SDK is a fake; three custom tool tests are skipped without `npm ci` (zod)
npm run typecheck                 # needs `npm ci` (TypeScript 5.9.3)
make test-sidecars                # from the repo root
```

The conformance test replays every transcript in `../protocol/conformance/` against the host with a fake SDK.

## How it is built

| file | job |
|---|---|
| `bin/forge-sidecar.mjs` | the launcher: checks the Node version, then runs `src/main.ts` |
| `bin/node_version_check.mjs` | `isSupportedNodeVersion` (plain JavaScript, so an old Node gets a clear message) |
| `src/main.ts` | wires stdin, stdout, stderr, signals and the exit code to the host |
| `src/sidecar_host.ts` | `SidecarHost`: one handler per method, the running runs, shutdown and stdin end |
| `src/agent_runner.ts` | `runAgent`: one SDK run, start to answer |
| `src/tool_gate.ts` | `ToolGate`: asks Forge `gate.decide_tool_call` before every tool call; denies on any doubt |
| `src/request_validation.ts` | checks the params of hello, run, fork and abort (-32602) |
| `src/options_mapper.ts`, `src/event_mapper.ts`, `src/result_mapper.ts` | request → SDK options, SDK messages → events, result message → `AgentRunResult` |
| `src/usage_tracker.ts` | counts tokens per message id against `token_budget` |
| `src/json_rpc.ts`, `src/line_transport.ts` | frames, error codes, line reading (8 MiB cap) and frame writing (backpressure) |
| `src/stdio_guard.ts`, `src/logger.ts` | stdout carries frames only; logs go to stderr |
| `src/sdk_loader.ts`, `src/sdk_types.ts` | the only SDK import, and the SDK shapes the host reads |

Safety rules: the SDK never gets `allowedTools`, always gets `permissionMode: "default"` and `settingSources: []`,
and `Bash` and `Agent` are refused before the SDK is called. Logs never contain prompts, tool data or SDK error text.
The spec is `docs/features/002-forge-v1/specs/S15-agent-sidecar-typescript.md`.
