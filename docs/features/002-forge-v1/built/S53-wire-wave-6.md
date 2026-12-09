# S53 built: wire wave 6

## What it does
Makes the wave 6 services reachable: `forge build`, `accept`, `report`, `deploy`, `undeploy`, `runs` (with `runs start`),
`logs`, `approvals`, `approve` and `reject`. The traceability, holistic judge and spec diff services are on `App` for S61.

## Files by layer
- services: `internal/services/acceptance_human_label_source.go` (reads S49 labels for S48; keeps the run's newest session, in file order; empty non-nil list when none; repository error returned unchanged).
- wiring: `internal/app/app.go` (nine `App` fields, eight repositories, `addWaveSixServices` and helpers, `newDeployer`, `newDeploySettings`, `unavailableDeployService`), `internal/cli/root_command.go` (ten commands).
- docs: the two README status lines.

## Rules
- A bad `FORGE_DEPLOYER` does not stop start-up. `DeployService` becomes a stand-in that returns the settings error (exit 2); `approvals` and `runs` keep working.

## How to try it
`FORGE_DEPLOYER=fake forge deploy`, then `forge runs start`, `forge approvals`, `forge approve <id>`.

## Not green (disputes, see the result)
- x-posting build rows (T08-T13, T15, T16, T29, T30): `forge build` exits 6 on the S05 `x_posting_valid.yaml` spec because S39 turns `out.scheduled_for <= now()` and the fixture entry `tests/fixtures/calendar.csv` into plan problems that S42 reports as L1 failures. The spec (section 8) says to record a blocker for S39/S46 instead of editing them.
- T14: `testutil.PRDVerifyReportExampleJSON` has no `schema_version`, and the S21 report repository rejects it (exit 1, not 0).
