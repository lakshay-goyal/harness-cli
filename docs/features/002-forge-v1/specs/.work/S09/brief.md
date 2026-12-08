# S09 brief

Task row (08-workflow.md:32): S09 · sidecar-protocol-go-client · REQ-C03 · depends on S02 · wave 1 · deep ·
Owns `sidecars/protocol/**`, `internal/sidecar/**`, `internal/config/sidecar_config*`, `internal/apperrors/sidecar_errors.go`
(+ `docs/features/002-forge-v1/built/S09-sidecar-protocol-go-client.md`).

REQ-C03 (02-requirements.md:59): Polyglot: Go talks to in-repo TypeScript and Python sidecars over one protocol.
Specs: S09 (protocol + Go client), S15 (TS host), S16 (Python host), S17 (sidecar core adapter).

Answers/decisions: 03-answers Q02 (polyglot, Go talks directly to in-repo TS/Python); decisions D02 (JSON-RPC 2.0 stdio,
FORGE_CORE), D06 (goroutines only in internal/sidecar, adapters, RunBounded; ADR 0005), D11 (research), D12 (SDK names cited).

Architecture: 05 §2 row `internal/sidecar/` (generic JSON-RPC client, no domain knowledge), `sidecars/protocol/` (schemas +
conformance, no code); §4 framing (one JSON object per line, stderr logs only, forwarded at debug), direction, no answer = deny,
conformance transcripts replayed by each host with SDK stubbed; Go tests never need Node/Python; §6 concurrency (one reader
goroutine per sidecar, one writer mutex, ctx-cancellable); §8 fail closed.

Contracts: 06 §3 exit 9 `ExitCodeDependencyUnavailable` (ErrSidecarUnavailable), 10 `ExitCodeCancelled`; §4 env
`FORGE_SIDECAR_HOME` (`<dir of forge binary>/../sidecars`, else `./sidecars`), `FORGE_SIDECAR_TIMEOUT` (30s handshake);
§5 S09 Client/Handlers/Start/ProcessSpec; §6 method table + error codes -32001..-32004; §5 S07 AgentRunRequest/Result/Usage/Event;
§5 S08 ToolCallRequest/Decision. Later users: S15, S16 (wave 2, implement hosts), S17 (wave 2, adapter + factory), S31 (Python text.extract;
package `forge_sidecar`, 08-workflow.md:54).
