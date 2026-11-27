# SOLID and design patterns, as used here

Each idea below points to real code. If a pattern has no example yet, it isn't used yet.
Don't add it "just in case".

## SOLID

| Principle | Rule in this repo | Where to see it |
|---|---|---|
| **S**ingle responsibility | Each layer does one job. Big domains split into `<domain>_<what>_service.go` | `project_service.go` vs `project_service_guards.go` |
| **O**pen/closed | New domain = new files, not edits to a central switch. Errors carry their own exit code | `apperrors/exit_codes.go` asks the error with `ExitCoder` |
| **L**iskov substitution | Any `FileStore` works anywhere a `FileStore` is expected | `storage/file_store_test.go` runs the same tests on both stores |
| **I**nterface segregation | Tiny interfaces: `ExitCoder`, `ErrorCoder`, `FileStore` (4 methods) | `apperrors/error_interfaces.go` |
| **D**ependency inversion | Services depend on repository *interfaces*, given in the constructor | `NewProjectService(projectRepository repositories.ProjectRepository, …)` |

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

### Planned (add when the PRD feature arrives, not before)

| Pattern | For | PRD section |
|---|---|---|
| Adapter | `CoreAdapter` over Claude Agent SDK / pi / codex | §5.1 |
| State machine | phase orchestrator intake → … → deploy | §6 |
| Chain of responsibility | L0 lint rules, one rule per file | §10.1 |
| Template method | the verifier ladder (common run → per-layer checks) | §10 |
| Decorator | tool-call gate that records side effects in simulation | §5.2 |
