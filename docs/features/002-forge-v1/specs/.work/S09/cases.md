# S09 cases (condensed; the spec §2/§6/§7 is the full form)

## EARS groups
- Protocol files: schemas for every 06 §6 method, error_codes.json, transcript format + 7 transcripts, README rules.
- Start: validate spec → spawn (own process group on Unix) → reader goroutine → hello within HandshakeTimeout → version check → language check.
- Framing: one compact JSON object + "\n"; max line (8 MiB default); tolerate "\r\n" and blank lines; stray stdout lines logged, ignored.
- Calls: integer ids from 1; response by id; remote error codes → typed errors; ctx cancel/deadline → typed errors; late response dropped.
- Notifications: delivered in arrival order on the reader goroutine.
- Sidecar→Forge requests: handler goroutine; RequestTimeout (5 s) → OnRequestTimeout result or -32005; handler error → -32603; no handler → -32001.
- stderr → logger debug, line-split, 4 KiB cap per line.
- Crash: stdout EOF while open → ErrSidecarCrashed (exit 9) to all pending and later calls.
- Close: idempotent; sidecar.shutdown → close stdin → wait grace → kill group → close stdout reader; pending calls → ErrSidecarClosed.
- Start ctx cancelled → process killed, pending calls → ErrSidecarCallCancelled.
- Config: FORGE_SIDECAR_HOME resolution; FORGE_SIDECAR_TIMEOUT parse (>0) else exit 2.

## Edge cases (edge-case-finder checklist)
empty/blank Command, unknown language, missing executable, missing working dir, exit before hello, hello never answered, hello error,
version 2, wrong language, malformed hello result, stray stdout line, line over max (from sidecar / from Forge), "\r\n", blank line,
unknown response id, response with both result and error, id null error response, batch array, notification without handler,
request without handler, handler error, handler slow, handler result not marshalable, concurrent Calls (race), crash mid-call,
Call after crash, Call after Close, Close twice, sidecar ignores shutdown, ctx cancel mid-call, ctx deadline, Start ctx cancel,
stderr partial line at exit, very long stderr line, unicode in params, env override, FORGE_SIDECAR_TIMEOUT "abc"/"0s"/"-1s",
FORGE_SIDECAR_HOME relative path / with spaces, binary dir has no sidecars → ./sidecars.

## Open questions → safe defaults
Q01 max line size → 8 MiB both directions. Q02 shutdown grace → 2 s. Q03 sidecar stops reading stdin → Call blocks in write until Close kills
the process (no write deadline). Q04 no generic cancel notification; S17 sends agent.abort on ctx cancel. Q05 -race in make verify → handed to
the next wire spec / S73. Q06 Windows → no process-group kill (plain Kill). Q07 event data shapes are wire shapes owned here; S17 maps them.
