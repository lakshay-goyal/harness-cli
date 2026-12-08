# S09 built: Sidecar protocol and Go client

No command was added and nothing is wired in `internal/app/app.go` (S17's factory calls
`config.LoadSidecarConfig` and `sidecar.Start`).

## What was built

### Protocol (`sidecars/protocol/`, language-neutral)
- `README.md`: the transport, envelope, order, params, capability, gate and shutdown rules; the method table; the
  error-code table with the Go error and exit code of each; the transcript format, including what `fake_core` means
  (`events`, `tool_calls`, `wait_for_abort`, `result` / `error`).
- `schemas/`: `envelope.schema.json` and one params schema (and one result schema) for `sidecar.hello`, `agent.run`,
  `agent.fork`, `agent.abort`, `text.extract`, `sidecar.shutdown`, `agent.event` (params only) and
  `gate.decide_tool_call`. All draft 2020-12; result schemas say `"additionalProperties": false`.
- `error_codes.json`: the nine codes (-32700 … -32603, -32001 … -32004).
- `conformance/01…08_*.json`: hello, agent run with events, gate deny, gate error denies, agent abort,
  capability not supported (`test.not_a_capability`), malformed line, shutdown.

### Go, by layer
| layer | file | what |
|---|---|---|
| errors | `internal/apperrors/sidecar_errors.go` | the 13 sidecar errors of spec §4.8 plus `ErrSidecarHomeUnknown` (exit 1, the working directory lookup failed), each with `ExitCode`, `ErrorCode`, `NewErr…`; `Unwrap` on the five with a cause; `ErrorData()` on the four remote errors |
| config | `internal/config/sidecar_config.go` | `SidecarConfig`, `LoadSidecarConfig` (`FORGE_SIDECAR_HOME`, `FORGE_SIDECAR_TIMEOUT` via S02's shared readers; a failed working directory lookup is `ErrSidecarHomeUnknown`, never a relative Home) |
| sidecar | `internal/sidecar/client.go` | `Client`, `Handlers`, `ProcessSpec`, `HelloParams`, `HelloResult`, `Start` (the story: validate → start → hello → check), `Call`, `Capabilities`, `Hello`, `Close` |
| sidecar | `internal/sidecar/messages.go` | `wireMessage`, `wireError`, the error-code constants, `remoteError` |
| sidecar | `internal/sidecar/framing.go` | `encodeLine` (compact JSON + `\n`, inclusive size limit), `newLineScanner` |
| sidecar | `internal/sidecar/process_spec.go` | `validateProcessSpec`, `withDefaults` |
| sidecar | `internal/sidecar/process_unix.go`, `process_other.go` | own process group and group kill on Unix; plain kill elsewhere |
| sidecar | `internal/sidecar/pending_calls.go` | id counter, pending-call map, fail-all, closing state |
| sidecar | `internal/sidecar/reader.go` | the reader goroutine: classify each stdout line, run the handlers, `cmd.Wait`, fail pending calls |
| sidecar | `internal/sidecar/stderr_writer.go` | stderr lines logged at debug, cut to 4 KiB |

## Rules worth knowing
- One reader goroutine per sidecar, one write mutex, one pending-call mutex, one buffered channel per call, plus one
  `readerDone` channel that the reader closes once it has waited for the process. ADR 0005 does not list this
  channel yet; see the `readerDone` channel decision recorded for S09 in `decisions.md` and review finding F02
  (open, needs a human).
- The handlers run on the reader goroutine: they must be quick and must never call the `Client`.
- Ids start at 1 per process. `sidecar.hello` and `sidecar.shutdown` are always allowed. Other methods must be in the
  hello capabilities, otherwise `ErrCapabilityNotSupported` is returned and nothing is sent.
- The Start context owns the process: when it ends, os/exec kills the process group, and pending calls get
  `ErrSidecarCallCancelled` (or `ErrSidecarCallTimedOut` for a deadline).
- `Close` sends `sidecar.shutdown` and closes stdin, waits `ShutdownGrace`, then kills the group. It always returns nil.
- Logs never contain params, results or stdout lines, only their size.

## Data on disk
None. The client reads and writes process pipes only.

## How to try it
```bash
go test -race ./internal/sidecar/... ./internal/config/... ./internal/apperrors/...
GOOS=windows go vet ./internal/sidecar/
make verify
```
How hosts use the transcripts: S15 (`node --test`) and S16 (`pytest`) read `sidecars/protocol/conformance/*.json`, turn
`fake_core` into a stubbed SDK, send the `forge` steps and check the `sidecar` steps. A host skips (and names) a transcript
whose `requires_capabilities` it does not announce. The Go replay is `internal/sidecar/conformance_test.go`.

## Results
43/43 manifest rows green (T43 is the `GOOS=windows go vet` command). `make verify`: exit 0; fmt-check, vet, build, test,
test-race, test-e2e and cover (87.2%) passed; test-sidecars and test-runtime NOT RUN (no tests in those folders yet);
lint NOT RUN (golangci-lint is not installed).
