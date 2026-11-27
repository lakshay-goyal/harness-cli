# Architecture overview

## The layers

```
┌────────────────────┐
│ cli (Cobra command)│  read args/flags → request → Validate() → call ONE service method → map → print
└─────────┬──────────┘
          ▼
┌────────────────────┐
│ services           │  guards (business rules) → repository calls → log → typed errors
└─────────┬──────────┘
          ▼
┌────────────────────┐
│ repositories       │  model ⇄ bytes. Nothing else.
└─────────┬──────────┘
          ▼
┌────────────────────┐
│ storage (FileStore)│  LocalFileStore (disk) | MemoryFileStore (tests)
└────────────────────┘

side packages:  requests · validators · models · dtos · mappers · apperrors · config · logger
wiring:         app.NewApp()   ← the only place objects are created
```

A layer only calls the layer directly below it. A command never touches a repository, and a
repository never logs.

## The flow of `forge init demo`

1. `main.go` calls `cli.Execute(os.Args[1:])`.
2. `Execute` loads `config`, builds the `App` with `app.NewApp` (the factory), and runs Cobra.
3. `init_command.go` builds `requests.InitProjectRequest{Name: "demo"}` and calls `Validate()`.
4. It then calls `application.ProjectService.InitProject(request)`.
5. The service runs `guardProjectDoesNotExist()`, builds the model with `mappers.ToNewProjectState`,
   and saves it through `ProjectRepository`.
6. The repository turns the model into JSON and calls `FileStore.WriteFile("state.json", …)`.
7. On success, the command maps the model to `dtos.ProjectStatusDTO` and prints it.
8. On failure, the typed error goes back up to `Execute`. `Execute` prints it once and exits with `err.ExitCode()`.

## Dependency injection, by hand

There is no DI framework. `internal/app/app.go` builds everything in order:

```go
projectRepository := repositories.NewProjectRepository(fileStore)
projectService    := services.NewProjectService(projectRepository, appLogger, time.Now)
```

Services receive **interfaces** (`repositories.ProjectRepository`), never concrete structs. Tests
can therefore pass an in-memory store and a fixed clock: see `internal/services/project_service_test.go`.

## Adding a new domain (for example `intent`)

Use the `new-service` skill. It creates these files, in this order:

1. `internal/models/intent_contract.go`
2. `internal/apperrors/intent_errors.go`
3. `internal/repositories/intent_repository.go` (+ test)
4. `internal/requests/<action>_intent_request.go` (+ test)
5. `internal/services/intent_service.go` + `intent_service_guards.go` (+ test)
6. `internal/dtos/intent_<view>_dto.go`, `internal/mappers/intent_mapper.go` (+ test)
7. `internal/cli/<action>_command.go`, registered in `root_command.go`
8. wiring in `internal/app/app.go`
9. command test in `internal/cli/cli_test.go` and e2e test in `tests/e2e/`
10. `docs/features/<NNN>-<slug>/README.md`

## Where Forge's future pieces will go (from the PRD)

| PRD component | Future package(s) |
|---|---|
| Phase orchestrator (state machine) | `services/phase_service.go`, `models/project_state.go` |
| Intent Contract / Workflow Spec | `models/intent_contract.go`, `models/workflow_spec.go` |
| L0 spec lint | `services/spec_lint_service.go`, one rule per file in `services/lintrules/` |
| CoreAdapter (Claude Agent SDK, pi …) | `adapters/core_adapter.go` (interface) + one file per backend |
| Verifier ladder L0–L4 | `services/verify_<layer>_service.go` |
| Recipes | `repositories/recipe_repository.go` |

These are suggestions, not code that exists today. The `plan` skill confirms them per feature.
