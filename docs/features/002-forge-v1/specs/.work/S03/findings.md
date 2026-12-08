# S03 findings (read at commit d8d6c6d, 2026-11-28)

## Model
- F01 `internal/models/project_state.go:10` `CurrentProjectStateSchemaVersion = 1`, comment at :8-9 says "Bump it (and add a migration)".
- F02 `internal/models/project_state.go:13` `type ProjectPhase string`; :16-24 seven phases intake…deploy, no `monitor`.
- F03 `internal/models/project_state.go:27-34` `ProjectState{SchemaVersion, Name, Goal, Phase, CreatedAt, UpdatedAt}` with snake_case json tags.

## Repository
- F04 `internal/repositories/project_repository.go:15` `projectStateFileName = "state.json"`.
- F05 `internal/repositories/project_repository.go:18-24` interface `SaveProjectState`, `FindProjectState`, `ProjectStateExists`, `StorageLocation`. Keep it unchanged: `internal/app/app.go:37` builds it with `NewProjectRepository(fileStore)` and app.go is not ours.
- F06 `internal/repositories/project_repository.go:36-42` saves with `json.MarshalIndent(state, "", "  ")` then `fileStore.WriteFile`.
- F07 `internal/repositories/project_repository.go:46-57` find = ReadFile + `json.Unmarshal`; no version check today. This is where `UpgradeProjectState` is called.
- F08 `internal/repositories/project_repository_test.go:11-35` round-trip test builds a state with `SchemaVersion: 1`; it must be updated to version 2 (file is ours).
- F09 `internal/repositories/project_repository_test.go:41` saves `&models.ProjectState{Name: "demo"}` (schema 0) but never loads it, so the strict version check does not break it.

## Service
- F10 `internal/services/project_service.go:24-29` `ProjectService{InitProject, GetProjectStatus}`; :39-49 `NewProjectService(projectRepository, logger, currentTime)`. Signature must not change (app.go:40 not ours).
- F11 `internal/services/project_service.go:57` `mappers.ToNewProjectState(request, service.currentTime())` — new projects get their shape from the mapper.
- F12 `internal/services/project_service.go:74-78` load failure → `apperrors.NewErrLoadingProject(err)` with `logger.Error`.
- F13 `internal/services/project_service_guards.go:19-29` `guardProjectExists` (on `*projectService`) → `ErrProjectNotFound` (exit 3) or `ErrLoadingProject`. Not ours; the phase service needs its own guard method on `*phaseService`.
- F14 `internal/services/project_service_test.go:16-19` `newTestProjectService(fileStore)`; five tests :21-86.

## Errors
- F15 `internal/apperrors/project_errors.go:23-37` `ErrProjectNotFound` exit 3; :40-55 `ErrSavingProject` (Unwrap, exit 1); :58-73 `ErrLoadingProject` (Unwrap, exit 1). Reused, not edited.
- F16 `internal/apperrors/validation_errors.go:6-21` `ErrInvalidInput{Field, Reason}` exit 2, `NewErrInvalidInput(field, reason)`.
- F17 `internal/apperrors/exit_codes.go:6-12` codes 0–4 today; S02 adds 5–10 (06-contracts.md §3), including `ExitCodeGateNotPassed = 5`.
- F18 `internal/apperrors/exit_codes.go:16-27` `ExitCodeFor` uses `errors.As(err, &exitCoder)`: the outermost error with `ExitCode()` wins.

## Mapper / DTO / command
- F19 `internal/mappers/project_mapper.go:16` `displayTimeFormat = "2006-01-02 15:04 MST"`.
- F20 `internal/mappers/project_mapper.go:19-28` `ToNewProjectState` sets version, name, goal, `PhaseIntake`, created/updated.
- F21 `internal/mappers/project_mapper.go:31-38` `ToProjectStatusDTO` → `{Name, Goal, Phase, CreatedAt}`; `internal/cli/init_command.go:39-40` prints `statusDTO.Name` and `statusDTO.Phase`, so both fields stay.
- F22 `internal/mappers/project_mapper_test.go:28-43` expects `CreatedAt == "2026-11-28 09:30 UTC"`.
- F23 `internal/dtos/project_status_dto.go:9-14` DTO with json tags name, goal, phase, created_at.
- F24 `internal/cli/status_command.go:13-33` prints `Project: `, `Goal:    `, `Phase:   `, `Created: ` lines.
- F25 `internal/cli/cli_test.go:42-46` asserts status output contains `Project: demo` and `Phase:   intake`; `:61-67` status without project exits 3. cli_test.go is not ours, so these lines must keep their exact text.

## Storage / test helpers
- F26 `internal/storage/file_store.go:15-21` FileStore today; S02 adds `AppendFile`, `ListFiles`, `DeleteFile` (06-contracts.md §5 S02).
- F27 `internal/storage/local_file_store.go:39` atomic WriteFile (temp + rename).
- F28 `internal/storage/memory_file_store.go:16` `NewMemoryFileStore()` returns `*MemoryFileStore` (embeddable in a test fake).
- F29 `internal/testutil/testutil.go:14` `FixedTime` 2026-11-28 09:00 UTC; :17 `FixedClock()`; :22 `DiscardLogger()`; :31 `FailingFileStore` (all reads and writes fail, `FileExists` false).
- F30 06-contracts.md §5 S02: `runCommandForTest(t, command, standardInput, arguments...) commandTestResult {Stdout, Stderr, ExitCode}` in `internal/cli/command_test_helpers_test.go`.
