# SOLID and design patterns, as used here

Each idea below points to real code. If a pattern has no example yet, it isn't used yet.
Don't add it "just in case".

## SOLID

| Principle | Rule in this repo | Where to see it |
|---|---|---|
| **S**ingle responsibility | Each layer does one job. Big domains split into `<domain>_<what>_service.go` | `project_service.go` vs `project_service_guards.go` |
| **O**pen/closed | New domain = new files, not edits to a central switch. Errors carry their own exit code | `apperrors/sharederrors/exit_codes.go` asks the error with `ExitCoder` |
| **L**iskov substitution | Any `FileStore` works anywhere a `FileStore` is expected | `storage/file_store_test.go` runs the same tests on both stores |
| **I**nterface segregation | Tiny interfaces: `ExitCoder`, `ErrorCoder`, `FileStore` (4 methods) | `apperrors/sharederrors/error_interfaces.go` |
| **D**ependency inversion | Services depend on repository, service and adapter *interfaces*, given in the constructor | `NewProjectService(projectRepository sharedrepositories.ProjectRepository, forgeIndexService ForgeIndexService, gitRunner processadapters.GitRunner, …)` |

## Patterns

| Pattern | Where | What it solves |
|---|---|---|
| **Factory** | `app.NewApp`, every `NewXxx` constructor | Objects are created in one place, never by hand in commands |
| **Repository** | `internal/repositories/` | Hides how data is stored from the business logic |
| **Strategy** | `storage.FileStore` → `LocalFileStore` / `MemoryFileStore` | Swaps behaviour (disk or memory) without changing callers |
| **Data mapper** | `internal/mappers/` | Request → model → DTO without mixing the shapes |
| **Dependency injection** | constructors + `app.go` | Explicit wiring that tests can replace |
| **Command** | each Cobra command | One action = one object with its own flags |
| **Guard clause** | `project_service_guards.go` | Business rules are named and kept out of the happy path |
| **Adapter** | `adapters/coreadapters/core_adapter.go` (`CoreAdapter`) with `sidecar_core_adapter.go` and `adapters/scriptedadapters/scripted_core_adapter.go`; `adapters/judgeadapters/judge_adapter.go`; `adapters/deployadapters/deployer.go` with `crontab_deployer.go`, `launchd_deployer.go`, `fake_deployer.go`; `adapters/processadapters/git_runner.go` (`GitRunner`) | Services talk to one Go interface; the agent core, judge or scheduler behind it can change |
| **State machine** | `services/shared/phase_service.go` + `phase_service_guards.go`, states in `models/sharedmodels/project_state.go` | Phases move intake → … → monitor in order; a re-run marks later phases stale |
| **Rule list (chain of rules)** | `services/lintrules/rule.go` (`Rule` interface), one rule per file; `runLintRules` in `services/design/spec_lint_service.go` runs them in order | A new L0 check is a new file, not an edit to a big function. Every rule runs and adds its findings |
| **Decorator** | `NewDisclosingDesignService` (`services/design/data_handling_summary_design_service.go`); the deploy chain `NewVersionedDeployService`, `NewAblationGuardedDeployService`, `NewClaimCheckedDeployService`, `NewMonitoredDeployService` and the probe wrapper; `NewForgeIndexingPhaseService` (`services/shared/forge_index_phase_service.go`) and `NewForgeIndexProfileService` (`services/shared/forge_index_profile_service.go`), built in `app/app.go` | Adds one behaviour (disclosure, claim check, monitors, probe; FORGE.md grows after a phase; FORGE.md in builder-side prompts) around a service without changing it. Each wrapper takes the inner service and has the same interface |

Template method was planned for the verifier ladder (PRD §10). It is not used: the ladder is a plain
sequence of calls in `services/verify/verify_service.go`.
