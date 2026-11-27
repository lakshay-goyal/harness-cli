# Naming

Rule of thumb: **a name alone should tell you what something does.** Long and clear beats short and clever.

## Files

| Kind | Shape | Example |
|---|---|---|
| Command | `<action>_command.go` | `init_command.go` |
| Request | `<action>_<domain>_request.go` | `init_project_request.go` |
| Service | `<domain>_service.go` | `project_service.go` |
| Service guards | `<domain>_service_guards.go` | `project_service_guards.go` |
| Large-domain split | `<domain>_<what>_service.go` | `spec_lint_service.go` |
| Repository | `<domain>_repository.go` | `project_repository.go` |
| Model | `<thing>.go` | `project_state.go` |
| DTO | `<domain>_<view>_dto.go` | `project_status_dto.go` |
| Mapper | `<domain>_mapper.go` | `project_mapper.go` |
| Errors | `<domain>_errors.go` | `project_errors.go` |
| Test | `<file>_test.go` beside the file | `project_service_test.go` |
| E2E test | `tests/e2e/<area>_e2e_test.go` | `forge_e2e_test.go` |

## Code

| Kind | Rule | Good | Bad |
|---|---|---|---|
| Interface | the domain + role | `ProjectService` | `IProjectSvc` |
| Implementation | unexported, same name | `projectService` | `projectServiceImpl` |
| Constructor | `New` + type | `NewProjectService` | `MakeSvc` |
| Error type | `Err` + what happened | `ErrProjectNotFound` | `NotFoundErr2` |
| Error constructor | `NewErr` + what | `NewErrProjectNotFound` | — |
| Guard | `guard` + the rule | `guardProjectDoesNotExist` | `check1` |
| Mapper | `To` + target | `ToProjectStatusDTO` | `convert` |
| Validator | `Require` + rule | `RequireNotBlank` | `validate` |
| Variables | full words | `projectRepository`, `statusDTO` | `pr`, `d`, `x` |
| Receivers | full word | `(service *projectService)` | `(s *projectService)` |
| Booleans | read as a question | `exists`, `isAllowedLogLevel` | `flag` |
| Tests | the behaviour | `TestInitProjectTwiceReturnsAlreadyInitialized` | `TestInit2` |

Short names are fine only for loop indexes in tiny loops.
