# S17 built: Sidecar core adapter

No command was added and nothing is wired in `internal/app/app.go`. Wiring belongs to wire-wave-2 (S20, spec §8):
load `config.LoadCoreConfig()` and `config.LoadSidecarConfig()`, build the S08 tool gate, call
`adapters.NewCoreAdapterFromConfig(coreConfig, sidecarConfig, toolGateService, logger)`, keep it on `App` as
`CoreAdapter adapters.ClosableCoreAdapter`, and call `Close(ctx)` once when `cli.Execute` finishes. S20 also adds the
e2e row T37 (`tests/e2e/wave_02_e2e_test.go`).

## What was built

### Go, by layer (all in `internal/adapters`)
| file | what |
|---|---|
| `sidecar_core_adapter.go` | `ToolCallDecider`, `SidecarStarter`, `ClosableCoreAdapter`, `NewSidecarCoreAdapter`, the codes `SidecarEventRejectedCode` and `AbortFailedCode`, and the §4.3 wire structs. The story functions `Run`, `Fork` and `Close`, and below them, in call order: `ensureClient` (lazy start, capability check), `registerRun`, `toAgentRunParams`, `unregisterRun`, `decideOutcome` (the §4.5 table) with `toAgentRunResult` and `partialResultFrom` (reads `error.data` through `ErrorData()`), `sendAbort`, `emitClosingEvents`. Last, what the host sends on its own: `handleNotification` (`agent.event`, R10–R13) and `handleRequest` / `handleGateRequest` (`gate.decide_tool_call`, R14–R16) |
| `sidecar_core_adapter_guards.go` | every check: `guardRunRequest` (R04), `phaseForProfile` (§4.4), `guardRunIsNotActive` (R06), `guardRequiredCapabilities` (R03), the session-id guards of `Fork` (R21), `agentRunResultProblem` / `partialResultProblem` (R09, R18), `hostEventProblem` (R12), `gateRequestProblem` (R14) |
| `core_adapter_factory.go` | `NewCoreAdapterFromConfig`, `SidecarProcessSpecFor`, `SidecarEntryPathFor`, `NewProcessSidecarStarter`, the scripted wrapper whose `Close` returns nil |

Section 5 listed five adapter files; `_runs.go`, `_outcome.go`, `_handlers.go` and `_wire.go` were merged into
`sidecar_core_adapter.go` and the guards file (beginner-first, D39; `_handlers.go` and `_wire.go` after review F04).
Every §4 name and signature is unchanged.

## Outcome table (`decideOutcome`, first matching row wins)
| # | what happened | stop reason | error returned | abort sent | `error` event |
|---|---|---|---|---|---|
| 1 | a handler's sink emit failed | `error` | that sink error | yes | no (no further events at all) |
| 2 | `agent.run` returned a valid result | the result's | nil | no | no |
| 3 | the result breaks R09 | `error` | `ErrSidecarProtocolViolation` | no | yes |
| 4 | the caller's context is done (cancel or deadline) | `aborted` | `ctx.Err()` | yes | no |
| 5 | `ErrSidecarBudgetExceeded` (-32004) | `budget` | nil | no | no |
| 6 | `ErrSidecarRunAborted` (-32002) | `aborted` | that error (exit 10) | no | yes |
| 7 | `ErrSidecarUpstream` (-32003) | `error` | `ErrCoreUpstream` (exit 9) | no | yes |
| 8 | anything else (crash, timeout, closed, call failed, too large) | `error` | unchanged | no | yes |

Rows 3–8 still emit `usage` and `run_finished`. Their session id, usage and text come from the partial result in
`error.data` when its session id and usage are valid; otherwise usage is zero (model = request model) and
`run_finished` records `ResumeSessionID`, or `sidecar-failed-<run id>`. The stop reason is always the row's. A failed
`agent.abort` adds one `error` event with code `abort_failed` before `usage`.

## Rules worth knowing
- The sidecar starts on the first `Run` or `Fork`, never in the constructor, so `forge status` does not need Node.
  A failed start keeps nothing; the next call tries again. A host without `agent.run` and `agent.abort` is closed
  and refused (`ErrCapabilityNotSupported`, exit 9).
- The process is started with `context.WithoutCancel` of the first caller's context: it serves every later run, so
  it must not die when that one caller's context ends. `Close` stops it. Tested by
  `TestRunStartsTheSidecarWithAContextThatOutlivesTheCaller`.
- The phase sent on the wire and given to the gate comes from the profile (§4.4), never from the caller or the host.
  No profile maps to `deploy`.
- The host is untrusted. A gate request is denied (`invalid_request`) when it cannot be read, names an inactive
  run, lacks `tool_name` or `input_json`, or claims another phase or profile; `tool_not_allowed` when the tool is not
  in the run's `AllowedTools` (exact, case-sensitive); `gate_misconfigured` with no decider. A capture never allows.
  Every answer for an active run is recorded as one `gate_decision` event (without the tool input) before answering.
- Forge forwards only `assistant_text`, `tool_call`, `tool_result` and `error` from the host (missing or null data
  becomes `{}`). Host `gate_decision` events are dropped silently. Anything else becomes one `error` event with code
  `sidecar_event_rejected`; the host's type is cut to 40 runes and quoted.
- Concurrency (ADR 0005): `startMutex` guards start and close; `stateMutex` guards the active runs and every sink call
  made from a handler. `run_started` is emitted while `stateMutex` is held by the run's registration. `Run` and `Fork`
  hold no mutex while `Client.Call` is pending; handlers never take `startMutex`. No goroutine is added.

## What the S15 and S16 hosts must send
- Never `run_started`, `usage` or `run_finished` events (they are rejected).
- The partial `AgentRunResult` in `error.data` for -32002, -32003 and -32004.
- The entry files: `typescript/bin/forge-sidecar.mjs`, and `python/forge_sidecar/__main__.py`.

## Data on disk
None. The adapter reads only the entry file and `.venv/bin/python` (with `os.Stat`) before starting a host.

## How to try it
```bash
go test -race ./internal/adapters/...
go test -run 'Sidecar|Gate|Fork|Close|CoreAdapterFromConfig|ProcessStarter' -v ./internal/adapters/
```
No Node or Python is needed: the tests use a fake client that calls the adapter's handlers from inside `Call`.

## Change outside the Owns cell
`internal/sidecar/fake_sidecar_test.go` now builds its discard logger with `slog.New(slog.DiscardHandler)` instead of
`testutil.DiscardLogger()`. The adapters package must import `internal/sidecar` (spec §4), and `testutil` imports
`adapters`, so the sidecar package's internal tests would otherwise not compile (import cycle). The logger is the
same; no test was weakened.
