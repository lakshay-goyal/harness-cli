# Slice 1b, code review round 1 (c0bcaad8)

By a fresh code-reviewer, read only. Verdict: 0 blockers, 1 major, 6 minors. No leak of a key, of the content of a
generation or of a settings file was found, and no old expectation was loosened.

| id | severity | path:line | what happens | smallest fix |
|---|---|---|---|---|
| F01 | major | `internal/services/shared/run_usage_pricer.go:75`, `internal/adapters/coreadapters/sidecar_core_adapter.go:227` | No Go test checks that Ctrl-C reaches the cost lookup: `context.WithoutCancel` on either line leaves all tests green | The two fakes keep the context; one test each |
| F02 | minor | `internal/services/shared/run_usage_pricer.go:70-74` | After Ctrl-C Forge still says that it waits up to 15 seconds, and uses up the one notice | Return no costs when the context has ended, and a test |
| F03 | minor | `internal/adapters/openrouteradapters/generation_cost_reader.go:119-120` | An answer that stalls in the body counts as bad JSON and is not asked for again | Status 0 for an unreadable body, 422 only for a complete body that is not JSON, and a test |
| F04 | minor | `sidecars/python/forge_sidecar/telemetry_settings.py:154` | Python accepts `NaN` and `Infinity` in a settings file and starts a receiver, TypeScript does not | `parse_constant` that raises `ValueError`; the same test row in both hosts |
| F05 | minor | `helperCallOf` in `telemetry_receiver.ts`, `helper_call_of` in `telemetry_receiver.py` | A helper call without a usable id or model is dropped silently; the run could be called exact | Report it and treat it as a missing cost |
| F06 | minor | `docs/decisions/0005-bounded-concurrency.md:51` | The author amended the ADR; the mutex is needed and correct, but nobody else approved it | The coordinator ratifies it |
| F07 | minor | `internal/services/intake/framework_change_service.go:481` | `intake.EmitNotice` only calls `shared.EmitNotice` | Delete it, call the shared one |

Small test gap: removing the `waitLimit/2` cap on one request (`generation_cost_reader.go:73`) fails no test.

Not checked: `make verify`, lint and the full suites, live calls, Linux, Windows, real managed settings, and which settings
reach the child process (taken from the author's measurement).

## Round 2 (08284582)

0 blockers, 0 majors, 1 new minor. F01 to F07 are closed, R1 to R3 are right under D98 and D100, the new field agrees in
the schema, both hosts and Go, and 40 shutdowns per host under constant signals all ended with exit 0 and their answer.

| id | severity | path:line | what happens | smallest fix |
|---|---|---|---|---|
| F08 | minor | `sidecars/python/forge_sidecar/telemetry_receiver.py:106` | An export that is reset or stalls for 5 s halfway does not mark the run; if the SDK does not send it again, a Python run is called exact without its helper cost. TypeScript marks the reset case | Catch `OSError` around `read_body()`, set the flag, raise again; test rows for reset and stall |

Older than this slice: the Node host exits 1 with an uncaught `EPIPE` when its stdout reader leaves while the pipe is full.
Not checked: `make verify`, lint, e2e, full sidecar suites, live calls, Linux, Windows.
