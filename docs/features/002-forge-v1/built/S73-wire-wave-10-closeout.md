# S73 · Wire wave 10 and close out: what was built

## Wired
- `internal/app/app.go`: `App.ExecService` and `addWaveTenServices(application)` (called after wave nine); builds `services.NewExecService` with the pipeline, phase, event log, input opener, `scannerEventRedactor`, `rand.Reader`, logger and clock.
- `internal/cli/root_command.go`: registers `newExecCommand(application.ExecService)`.
- Docs: `docs/features/002-forge-v1/README.md` (final state) and `docs/features/README.md` (002 marked built).

## How to try it
`FORGE_CORE=scripted ... forge exec --json --answers answers.json --stop-after research -- "<goal>"`; JSONL on stdout, logs on stderr.

## Result
Green: T01, T02 (unit), T08 (skip text), T09 (docs). Red, left red (disputes, see the report): T03 (the result is nested under `result`, the test reads `status` at the top), T04 to T06 and T10 (a persona's neutral free-text answer is rejected by the intake `budget` and `owner_timezone` checks, so every persona run exits 2), T07 (`forge runs start` exits 9 `connector_not_configured`, manifest J1).

## Did not run
`make lint` (golangci-lint missing); journey Node-less skip check (T08) was not run on this Node host.
