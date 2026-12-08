# S15 cases

## Code facts relied on (the findings stage; a separate findings file was refused by the harness)
- No `sidecars/` folder yet; S09 (wave 1) creates `sidecars/protocol/`.
- `Makefile:14,45-49`: no `test-sidecars` yet (S02 owns the Makefile); NOT RUN wording pattern at `:45-47`.
- `.gitignore:1-17` has no `node_modules/` entry → S15 adds `sidecars/typescript/.gitignore`.
- `internal/testutil/testutil.go:14` FixedTime 2026-11-28 09:00 UTC → TS fake clock uses the same instant.
- `internal/config/config.go:16,22,26` FORGE_LOG_LEVEL default warn, values debug|info|warn|error.
- 06-context.md: Node v24.22.0 local; CI must not assume it.
- S09 spec not on disk at writing time → transcript format is an open question.

## EARS (become spec R01–R24)
framing/stdout: one JSON object per line in and out; stdout only frames; console.* and stray process.stdout.write go to stderr; writes honour backpressure; exit waits for flush.
hello: answers protocol_version 1, language typescript, sdk_version, capabilities (agent.* only when the SDK loads).
dispatch: unknown method -32601; known but not offered -32001; bad JSON -32700 (id null); non-object/array/no jsonrpc -32600; handler crash -32603; notifications from Forge ignored; responses matched by id, unknown id dropped.
agent.run: params validated (-32602 naming the field); duplicate running run_id -32602; options mapping; events streamed before the response; result mapping; stop reasons; usage dedupe; token budget; trailing throw after result.
gate: PreToolUse hook on every tool + canUseTool → gate.decide_tool_call; deny on error, timeout 5 s, malformed answer, abort, stdin closed; capture ⇒ deny with captured reason; gate_decision event.
fork/abort/shutdown/EOF/signals.
launcher: Node < 22.18 → stderr message, exit 1, nothing on stdout.
oversized line > 16 MiB → -32700 then exit 1.

## Edge cases (checklist)
empty prompt / blank run_id; unicode prompt (UTF-8 round trip, U+2028); very long line; corrupt JSON; array batch;
same run_id twice; abort unknown run; abort twice; fork bad id (SDK throws); SDK missing (no node_modules);
SDK throws before any message; SDK throws after error result; result success+is_error (refusal); structured output retries exhausted;
gate answers late (after timeout); gate answers error; gate answer not boolean; abort while gate pending;
stdin EOF mid-run; SIGTERM mid-run; stdout EPIPE; event text very long (truncate); tool_result with image blocks; subagent tool call (agent_id);
time: events use injected clock (fixed in tests).

## Test plan order
json_rpc parse/classify → line transport (framing, backpressure, flush) → stdio guard → host dispatch (hello/unknown/-32001/-32700/-32600/-32603) →
options mapping → events mapping → result mapping → tool gate → agent.run with fake SDK (happy, max_turns, error, budget, abort, trailing throw, duplicate) →
fork/abort → shutdown/EOF/signal → conformance replay → process tests (launcher, stdout purity, EOF exit).

## Open questions (safe defaults)
Q01 abort/budget/error → JSON-RPC error with data=AgentRunResult (default) vs result.
Q02 wire names snake_case of Go fields; []byte fields as embedded JSON (default).
Q03 transcript format (default shape in spec §4; S09 wins).
Q04 launch command for S17/wiring (default `node <home>/typescript/bin/forge-sidecar.mjs`).
Q05 how `make test-sidecars` calls the suite (default `sidecars/typescript/scripts/test.sh`).
Q06 token budget counts deduped input + output tokens (default).
Q07 event text cap 8192 characters (default).
Q08 max line 16 MiB, shutdown grace 5 s, hook timeout 10 s (defaults).
Q09 gate params: phase "" and effect_class "unknown", target_path "" — Go classifies (default).
