# 001 · Project init & status

> Status: **done** · Reference example for every new feature · PRD milestone: M0 skeleton

## What it does

| Command | Result |
|---|---|
| `forge init <name> [--goal "…"]` | Creates `.forge/state.json` with the project in the `intake` phase |
| `forge status` | Prints name, goal, phase and creation date |
| `forge version` | Prints version, commit and build date |

## Files, by layer

| Layer | File |
|---|---|
| command | `internal/cli/init_command.go`, `internal/cli/status_command.go`, `internal/cli/version_command.go` |
| request | `internal/requests/init_project_request.go` |
| service | `internal/services/project_service.go`, `project_service_guards.go` |
| repository | `internal/repositories/project_repository.go` |
| storage | `internal/storage/local_file_store.go`, `memory_file_store.go` |
| model | `internal/models/project_state.go` |
| DTO / mapper | `internal/dtos/project_status_dto.go`, `internal/mappers/project_mapper.go` |
| errors | `internal/apperrors/project_errors.go`, `validation_errors.go` |
| wiring | `internal/app/app.go` |

## Rules it enforces

| Rule | Where | Error | Exit |
|---|---|---|---|
| name is required, ≤ 60 chars, `[a-z0-9-]` | `InitProjectRequest.Validate` | `ErrInvalidInput` | 2 |
| goal ≤ 500 chars | `InitProjectRequest.Validate` | `ErrInvalidInput` | 2 |
| can't init twice | `guardProjectDoesNotExist` | `ErrProjectAlreadyInitialized` | 4 |
| status needs a project | `guardProjectExists` | `ErrProjectNotFound` | 3 |
| disk failure | `InitProject` | `ErrSavingProject` (wraps the cause) | 1 |

## Data

`.forge/state.json` (schema version 1):

```json
{
  "schema_version": 1,
  "name": "demo",
  "goal": "post to X",
  "phase": "intake",
  "created_at": "2026-11-28T09:00:00Z",
  "updated_at": "2026-11-28T09:00:00Z"
}
```

The file is written atomically (a temp file, then a rename). Change its format with the `migration` skill.

## Tests

| Behaviour | Test |
|---|---|
| init creates the project in the intake phase | `TestInitProjectCreatesAProjectInTheIntakePhase` |
| init twice → conflict | `TestInitProjectTwiceReturnsAlreadyInitialized`, e2e `TestInitTwiceFailsWithConflictExitCode` |
| storage failure → saving error that keeps the cause | `TestInitProjectReturnsSavingErrorWhenStorageFails` |
| status without project → not found (exit 3) | `TestGetProjectStatusWithoutProjectReturnsNotFound`, `TestStatusWithoutProjectExitsWithNotFound` |
| bad name → exit 2 + message | `TestInitWithInvalidNameExitsWithInvalidInput` |
| real binary: init → status → file on disk | e2e `TestUserCanInitAndSeeStatus` |
