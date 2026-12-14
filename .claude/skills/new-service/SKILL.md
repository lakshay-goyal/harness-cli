---
name: new-service
description: Scaffolds a whole new domain across every layer — model, errors, repository, request, service + guards, DTO, mapper, command, wiring, tests, docs — copying the project reference domain. Use when a spec or plan introduces a new domain (e.g. intent, spec, recipe).
argument-hint: "<domain name, e.g. intent> <short purpose>"
---

# new-service: scaffold a domain

**Reference domain:** `project`. Open each reference file **before** writing its copy.

## Steps
1. Read `AGENTS.md`, `.claude/rules/go-layers.md` and `.claude/rules/simple-code.md`.
2. Search for reuse: is there already a validator, error, mapper or helper that fits? Use it.
3. Create the files **in this order**. Each one copies the matching `project` file:
   | # | new file | copy |
   |---|---|---|
   | 1 | `internal/models/<phase>models/<thing>.go` | `models/sharedmodels/project_state.go` |
   | 2 | `internal/apperrors/<phase>errors/<domain>_errors.go` | `apperrors/sharederrors/project_errors.go` |
   | 3 | `internal/repositories/<phase>repositories/<domain>_repository.go` (+ `tests/internal/repositories/<phase>repositories/<domain>_repository_test.go`) | `repositories/sharedrepositories/project_repository.go` |
   | 4 | `internal/requests/<action>_<domain>_request.go` (+ `tests/internal/requests/<action>_<domain>_request_test.go`) | `requests/init_project_request.go` |
   | 5 | `internal/services/<phase>/<domain>_service.go` + `<domain>_service_guards.go` (+ `tests/internal/services/<phase>/<domain>_service_test.go`); pick the phase folder by the rule in AGENTS.md §3 | `services/shared/project_service*.go` |
   | 6 | `internal/dtos/<phase>dtos/<domain>_<view>_dto.go` | `dtos/shareddtos/project_status_dto.go` |
   | 7 | `internal/mappers/<phase>mappers/<domain>_mapper.go` (+ `tests/internal/mappers/<phase>mappers/<domain>_mapper_test.go`) | `mappers/sharedmappers/project_mapper.go` |
   | 8 | `internal/cli/<phase>commands/<action>_command.go` (the latest service phase it calls) | `cli/sharedcommands/init_command.go` (use the `add-command` skill) |
4. **Wire it**: add the repository and service to `internal/app/app.go` (a new field on `App`, built in
   `NewAppWithDependencies`) and the command to `internal/cli/root_command.go`.
5. Add command tests in `tests/internal/cli/<phase>commands/<name>_command_test.go` (via `clitest.RunCommand` from `internal/cli/clitest`) and an e2e test (the `e2e-test` skill).
6. Add or update `docs/features/<NNN>-<slug>/README.md` with a "files by layer" table, like `001-project-init`.

## Checks
```bash
go build ./... && go vet ./...
go test ./tests/internal/...
grep -n "<Domain>Service" internal/app/app.go      # must print the wiring line
make verify
```
