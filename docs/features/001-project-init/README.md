# 001 · Project init & status

> Status: **done** · Reference example for every new feature · PRD milestone: M0 skeleton

## What it does

| Command | Result |
|---|---|
| `forge init <name> [--goal "…"]` | Creates `.forge/state.json` with the project in the `intake` phase. Since 004 (S04) it first runs `git init` in the project folder (unless it is already inside a repository; a git problem is a warning) and writes FORGE.md, and it prints three lines: the project, git, FORGE.md |
| `forge status [--json]` | Prints name, goal, phase, creation date, build cost and a phase table (status, attempts, gate, latest decision). Since 002 (S03) |
| `forge version` | Prints version, commit and build date |

## Files, by layer

| Layer | File |
|---|---|
| command | `internal/cli/sharedcommands/init_command.go`, `status_command.go`, `version_command.go` |
| request | `internal/requests/init_project_request.go` |
| service | `internal/services/shared/project_service.go`, `project_service_guards.go` |
| repository | `internal/repositories/sharedrepositories/project_repository.go` |
| storage | `internal/storage/local_file_store.go`, `memory_file_store.go` |
| model | `internal/models/sharedmodels/project_state.go`, `internal/models/sharedmodels/project_init_outcome.go` |
| DTO / mapper | `internal/dtos/shareddtos/project_status_dto.go`, `internal/dtos/shareddtos/project_init_dto.go`, `internal/mappers/sharedmappers/project_mapper.go` |
| errors | `internal/apperrors/sharederrors/project_errors.go`, `validation_errors.go` |
| wiring | `internal/app/app.go` |

## Rules it enforces

| Rule | Where | Error | Exit |
|---|---|---|---|
| name is required, ≤ 60 chars, `[a-z0-9-]` | `InitProjectRequest.Validate` | `ErrInvalidInput` | 2 |
| goal ≤ 500 chars | `InitProjectRequest.Validate` | `ErrInvalidInput` | 2 |
| can't init twice | `guardProjectDoesNotExist` | `ErrProjectAlreadyInitialized` | 4 |
| status needs a project | `guardProjectExists` | `ErrProjectNotFound` | 3 |
| disk failure | `InitProject` | `ErrSavingProject` (wraps the cause) | 1 |
| git missing or failing is only a warning line (since 004) | `InitProject` | — | 0 |
| Ctrl-C after the git step, nothing written (since 004) | `guardInitNotCancelled` | `ErrProjectInitCancelled` | 10 |
| FORGE.md can't be written, no state saved (since 004) | `InitProject` | `ErrWritingForgeIndex` | 1 |

The FORGE.md and git rules are in [`../004-forge-md-index/README.md`](../004-forge-md-index/README.md).

## Data

`.forge/state.json` is schema version 3. Feature 002 (S03) added the phases map, the gate records and the build cost
(version 2). Feature 012 added `legacy_build_cost_usd`, the cost an older Forge recorded, and `unknown_cost_tokens`, the
tokens without a known price (version 3; both are always written, 0 when there is none). `unknown_cost_runs`, the count
of runs with an unknown cost, is written only when above 0. An older file is upgraded on load by `internal/repositories/sharedrepositories/project_state_migrations.go`. The full
format is in [`../002-forge-v1/06-contracts.md`](../002-forge-v1/06-contracts.md) section 2. A new project
(shortened; the real file lists all eight phases):

```json
{
  "schema_version": 3,
  "name": "demo",
  "goal": "post to X",
  "phase": "intake",
  "phases": {
    "intake": { "status": "pending", "attempts": 0 },
    "research": { "status": "pending", "attempts": 0 }
  },
  "gates": [],
  "build_cost_usd": 0,
  "legacy_build_cost_usd": 0,
  "unknown_cost_tokens": 0,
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
