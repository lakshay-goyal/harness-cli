# S01 · Project init command (golden example: the depth a spec should have)

This is the existing `forge init` written up as a spec. Match this level of detail.

- **Feature:** 001-project-init · **Tier:** standard · **Wave:** 1 · **Depends on:** none
- **Requirements covered:** R01, R02, R03

## 1. Problem
Forge has nowhere to keep a project's state, so no phase can start. The user needs one command that
creates the project folder and records that the project is in the intake phase.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the user runs `forge init <name>` in a folder without a project THE SYSTEM SHALL create `.forge/state.json` with phase `intake` and print `Created forge project "<name>" (phase: intake)`. |
| R02 | IF a project already exists THEN THE SYSTEM SHALL not change it, print an error, and exit with code 4. |
| R03 | IF the name is blank, longer than 60 characters, or not `[a-z0-9-]` THEN THE SYSTEM SHALL exit with code 2 and name the field. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The state file is JSON, schema version 1 | ADR 0002 (stdlib only) |
| D02 | Writes are atomic (temp file + rename) | simple-code rule "production-ready" |

## 4. Contracts
```go
type ProjectService interface {
    InitProject(request requests.InitProjectRequest) (*sharedmodels.ProjectState, error)
}
type InitProjectRequest struct { Name string; Goal string }
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge init` | `<name>` | `--goal string` | `Created forge project "<name>" (phase: intake)` | 0, 2, 4, 1 |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/sharedmodels/project_state.go | new | model | ProjectState + phases | — |
| 2 | internal/apperrors/sharederrors/project_errors.go | new | errors | AlreadyInitialized, NotFound, Saving, Loading | validation_errors.go |
| 3 | internal/repositories/sharedrepositories/project_repository.go | new | repository | save/find/exists on FileStore | — |
| 4 | internal/requests/init_project_request.go | new | request | Validate() | — |
| 5 | internal/services/shared/project_service.go (+ guards) | new | service | InitProject | — |
| 6 | internal/cli/sharedcommands/init_command.go | new | cli | the command | version_command.go |
| 7 | internal/app/app.go | changed | wiring | build repo + service | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | run init twice | second run exits 4, file unchanged |
| E02 | disk write fails | ErrSavingProject, exit 1, cause kept |
| E03 | name "My Project" | exit 2, message names `name` |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R03 | unit | TestInitProjectRequestRejectsBadInput | tests/internal/requests/init_project_request_test.go | each bad name is rejected for the right field |
| T02 | R01 | unit | TestInitProjectCreatesAProjectInTheIntakePhase | tests/internal/services/shared/project_service_test.go | phase and time are set |
| T03 | R02 | unit | TestInitProjectTwiceReturnsAlreadyInitialized | tests/internal/services/shared/project_service_test.go | guard works |
| T04 | R01 | unit | TestInitProjectReturnsSavingErrorWhenStorageFails | tests/internal/services/shared/project_service_test.go | E02 |
| T05 | R03 | command | TestInitWithInvalidNameExitsWithInvalidInput | tests/internal/cli/cli_test.go | exit 2 + message |
| T06 | R01 | e2e | TestUserCanInitAndSeeStatus | tests/e2e/forge_e2e_test.go | the real binary writes the file |
| T07 | R02 | e2e | TestInitTwiceFailsWithConflictExitCode | tests/e2e/forge_e2e_test.go | exit 4 |

## 8. Out of scope
- Choosing a folder other than `FORGE_DIR`; interactive intake (a later feature).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| — | none | — |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./tests/internal/requests/... ./tests/internal/services/... ./tests/internal/cli/...
make verify
```
