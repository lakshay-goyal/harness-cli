# S11 · Wire wave 1 (built)

Wave 1 services and commands are now reachable from the real `forge` binary.

- **Commands now runnable:** `forge intent show|validate`, `forge spec show|validate|schema`.
- **Errors:** `internal/apperrors/wire_wave_1_errors.go` adds `ErrBuildingApplication` (exit 1, `application_build_failed`).
- **Wiring:** `internal/app/app.go` builds seven repositories once (`repositorySet`), then the services in
  dependency order through `addProjectServices`, `addContractServices`, `addEventLogService`, `addAgentServices`.
  `NewApp` and `NewAppWithDependencies` now return `(*App, error)`. The tool gate gets absolute project and forge folders.
- **CLI:** `internal/cli/root_command.go` registers `intent` and `spec`; `execute.go` prints a build error once and exits 1.
- **Not built here:** core and judge adapters (D06), research repository (D07).
- **Tests:** `tests/e2e/wave_01_e2e_test.go` (real-binary tests and helpers), `internal/cli/cli_test.go`, `wire_wave_1_errors_test.go`.
- **Try it:** `make build && cd $(mktemp -d) && /path/to/bin/forge init demo && /path/to/bin/forge spec schema`.
