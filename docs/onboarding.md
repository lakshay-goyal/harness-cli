# Onboarding: your first hour

Follow these steps in order. Don't skip ahead.

1. **Read the contract.** [`AGENTS.md`](../AGENTS.md) covers the repo map, the rules and the definition of done.
2. **Run it.**
   ```bash
   make build
   ./bin/forge init my-first-project --goal "try forge"
   ./bin/forge status
   make verify
   ```
3. **Follow one command end to end.** Open these files in order and read each one fully:
   `cmd/forge/main.go` → `internal/cli/execute.go` → `internal/cli/sharedcommands/init_command.go` →
   `internal/requests/init_project_request.go` → `internal/services/shared/project_service.go` →
   `internal/services/shared/project_service_guards.go` →
   `internal/adapters/processadapters/git_runner.go` → `internal/services/shared/forge_index_service.go` →
   `internal/repositories/sharedrepositories/forge_index_repository.go` → `internal/repositories/sharedrepositories/project_repository.go` →
   `internal/storage/local_file_store.go` → `internal/mappers/sharedmappers/project_mapper.go` →
   `internal/apperrors/sharederrors/project_errors.go` → `internal/app/app.go`.
4. **Read the tests for that command.** `tests/internal/services/shared/project_service_test.go`,
   `tests/internal/cli/cli_test.go`, `tests/e2e/forge_e2e_test.go`.
5. **Read one feature folder.** [`features/001-project-init/`](features/001-project-init/).
6. **Before you build anything, search for it.** Look in services, repositories, mappers, validators
   and apperrors first. Reuse beats recreate.
7. **For feature work, read the state first.** Open `progress.md` and `decisions.md` in the feature folder,
   then `06-context.md`.

## The navigability test

You should be able to answer each of these from folder names alone:

| Question | Answer |
|---|---|
| Where does business logic live? | `internal/services/<phase>/`: one folder per pipeline phase (intake, research, design …); see AGENTS.md §3 |
| Where does file access live? | `internal/repositories/` → `internal/storage/` |
| Where does input validation live? | `internal/requests/` (shape) and `*_guards.go` in services (business) |
| Where do errors live? | `internal/apperrors/<phase>errors/<domain>_errors.go` |
| Where is everything wired together? | `internal/app/app.go` |
| Where do tests live? | beside the code (`*_test.go`) and `tests/e2e/` |
| Where do I look first for an example? | the `project` domain (see AGENTS.md §5) |
