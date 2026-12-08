# 06 · Context: what exists today (checked 2026-11-28 at commit d8d6c6d)

Every fact is `path:line`. Specs cite these; writers re-check any line they depend on.

## Entry and wiring
- `cmd/forge/main.go` calls `cli.Execute(os.Args[1:])` and exits with its code.
- `internal/cli/execute.go:23` `Execute` loads config, builds `app.NewApp`, calls `RunWithApp`.
- `internal/cli/execute.go:35` `RunWithApp(application, arguments, stdout, stderr) int`. Tests call it directly.
- `internal/cli/execute.go:48` `printErrorAndGetExitCode` is the single place errors are printed (`Error: %v`).
- `internal/cli/root_command.go:11` `NewRootCommand(application *app.App)`; sub-commands registered in one `AddCommand` list at `:20-24`.
- `internal/app/app.go:20-24` `App{Config, Logger, ProjectService}`; `:35` `NewAppWithDependencies(config, fileStore, logger)`; `:37` repository, `:40` service built with `time.Now`.

## Reference domain (copy its shape)
- Command: `internal/cli/init_command.go:16` `newInitCommand(application *app.App)`; steps 1–4 at `:24-41`; flag at `:45`.
- Status command: `internal/cli/status_command.go:13`; prints Project/Goal/Phase/Created at `:26-29`.
- Request: `internal/requests/init_project_request.go:18` + `Validate()` at `:24`; limits as named constants `:12-15`.
- Validators: `internal/validators/string_validators.go:19` `RequireNotBlank`, `:27` `RequireMaxLength`, `:35` `RequireSimpleName`.
- Service: `internal/services/project_service.go:24` interface, `:39` constructor with injected clock, `:52` `InitProject` (guard → map → save → log).
- Guards: `internal/services/project_service_guards.go:6` `guardProjectDoesNotExist`, `:19` `guardProjectExists`.
- Repository: `internal/repositories/project_repository.go:15` file name const, `:18` interface, `:36` JSON MarshalIndent save, `:46` find.
- Model: `internal/models/project_state.go:10` `CurrentProjectStateSchemaVersion = 1`; phases `:16-24` (no `monitor` yet); struct `:27-34`.
- Mapper/DTO: `internal/mappers/project_mapper.go:19` `ToNewProjectState`, `:31` `ToProjectStatusDTO`; `internal/dtos/project_status_dto.go:9`.

## Errors and exit codes
- `internal/apperrors/exit_codes.go:6-12` codes 0–4 only; `:16` `ExitCodeFor` uses `errors.As` on `ExitCoder`.
- `internal/apperrors/error_interfaces.go:10` `ExitCoder`, `:16` `ErrorCoder`.
- `internal/apperrors/project_errors.go` four errors; wrapping ones implement `Unwrap` (`:53`, `:71`).
- `internal/apperrors/validation_errors.go:6` `ErrInvalidInput{Field, Reason}` → exit 2.
- `docs/architecture/errors-and-validation.md` holds the exit-code table (codes 0–4).

## Storage
- `internal/storage/file_store.go:15-21` `FileStore{ReadFile, WriteFile, FileExists, RootDirectory}`: no append, list or delete yet.
- `internal/storage/local_file_store.go:39` atomic write (temp file + rename); `:12-13` permissions 0755/0644.
- `internal/storage/memory_file_store.go:16` in-memory store with a mutex (the one allowed `sync` use).
- `internal/storage/file_store_test.go:12` contract test runs every store through the same cases.
- `internal/testutil/testutil.go:14` `FixedTime` 2026-11-28 09:00 UTC; `:17` `FixedClock`; `:22` `DiscardLogger`; `:31` `FailingFileStore`.

## Config and logging
- `internal/config/config.go:14-17` defaults (`.forge`, `warn`); `:20-23` env names `FORGE_DIR`, `FORGE_LOG_LEVEL`; `:37` `Load()`.
- `internal/logger/logger.go:14` `New(level)` writes text logs to stderr; `:19` `NewWithWriter`.

## Tests
- `internal/cli/cli_test.go:23` `runForge(application, args...)` helper over `RunWithApp`; `:29` `newTestApp()` on a memory store.
- `internal/services/project_service_test.go:16` `newTestProjectService(fileStore)`.
- `tests/e2e/forge_e2e_test.go:1` build tag `e2e`; `:22` `TestMain` builds the binary once; `:41` `runForgeBinary(t, dir, args...) (stdout, stderr, exitCode)` sets `FORGE_DIR`.
- New e2e files in the same package reuse `runForgeBinary` and `forgeBinaryPath`.

## Build and checks
- `go.mod:3` Go 1.24; `:5` the only direct dependency is Cobra v1.10.2 (ADR 0002).
- `Makefile:49` `verify` = fmt-check, vet, build, test, test-e2e, cover (60%), lint (NOT RUN when golangci-lint is missing, `:45-47`).
- `.gitignore` ignores `/.forge/`, `/bin/`, `/.worktrees/`.
- Local toolchains seen on 2026-11-28: Node v24.22.0, Python 3.14.6, `codex` and `claude` on PATH. CI must not assume them (sidecar and runtime suites print NOT RUN when absent).

## Docs that later specs extend
- `docs/glossary.md` already defines Forge project, Phase, Intent Contract, Workflow Spec, Gate, Guard.
- `docs/architecture/overview.md` ("Where Forge's future pieces will go") suggests `services/phase_service.go`, `services/lintrules/`, `adapters/core_adapter.go`; this plan adopts them.
- ADRs: `docs/decisions/0001` (layer packages, hand-written factory), `0002` (Cobra + stdlib only; a new dependency needs an ADR).
