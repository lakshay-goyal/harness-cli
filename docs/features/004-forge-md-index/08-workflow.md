# Workflow · forge init: git init and the FORGE.md index

Built from `02-requirements.md`, `05-architecture.md`, `06-context.md` and `06-contracts.md`.
ADR 0006 hot-spot rule: only S04 (a seam change, the sole editor of hot spots in wave 3) and S06 (wire) edit
`internal/app/app.go` or `internal/cli/cli_test.go`; S06 is the only spec adding an e2e file.

## Tasks
| id | slug | requirements | depends on | wave | tier | files (from 05-architecture) |
|---|---|---|---|---|---|---|
| S01 | git-runner | R01, R02, R03 | — | 1 | standard | `internal/adapters/processadapters/git_runner{,_test}.go`, `internal/apperrors/sharederrors/git_errors{,_test}.go`, `internal/testutil/git_fakes.go` |
| S02 | forge-index-store | R04, R06, R12 | — | 1 | deep | `internal/models/sharedmodels/forge_index.go`, `internal/apperrors/sharederrors/forge_index_errors{,_test}.go`, `internal/repositories/sharedrepositories/forge_index_repository{,_test}.go`, `internal/assets/forgeindex/forge_md_header.md`, `internal/assets/forge_index_assets{,_test}.go`, `internal/storage/link_check{,_test}.go`, `internal/storage/local_file_store{,_test}.go` (one link-check method, D28; `WriteFile` temp-file creation, D29/D46–D48) |
| S03 | forge-index-service | R04, R05, R06, R07, R11, R12 | S02 | 2 | standard | `internal/services/shared/forge_index_service{,_test}.go` (service, phase → index point table, `ForgeFolderPathFromProjectRoot`), `internal/mappers/sharedmappers/forge_index_mapper{,_test}.go` (`ToNewForgeIndex`, moved out of `project_mapper.go` so wave 2 does not touch S04's file) |
| S04 | init-git-and-index | R01, R02, R03, R04, R05, R10 | S01, S03 | 3 | deep | `internal/services/shared/project_service{,_test}.go`, `internal/models/sharedmodels/project_init_outcome.go`, `internal/dtos/shareddtos/project_init_dto.go`, `internal/mappers/sharedmappers/project_mapper.go`, `internal/cli/sharedcommands/init_command{,_test}.go`, `internal/services/pipeline/pipeline_service.go`, `internal/app/app.go` (ProjectService constructor only), `internal/cli/cli_test.go` (T32, T34, `newTestApp` per D26), every `InitProject` / `newTestProjectService` test call site listed in `06-context.md`; widened by D66: `internal/apperrors/sharederrors/project_errors{,_test}.go`, `project_service_guards.go`, `project_mapper_test.go`, `pipeline_service_test.go`, `tests/e2e/wave_01_e2e_test.go` (T07), docs showing init output (`docs/architecture/overview.md`, `design-patterns.md`, `docs/features/001-project-init/README.md`, `forge-explained.html`) |
| S05 | forge-index-decorators | R07, R08, R09, R12 | S03 | 3 | deep | `internal/services/shared/forge_index_phase_service{,_test}.go`, `internal/services/shared/forge_index_profile_service{,_test}.go` |
| S06 | wire-wave-3 | R01, R04, R08, R12 | S04, S05 | 4 | light | `internal/app/app.go` (wrap PhaseService and ProfileService; live FORGE.md for update candidates, D91/D94/D95), `internal/app/app_forge_index_test.go` (D95), `tests/e2e/forge_md_e2e_test.go` |

## Waves
wave 1: S01, S02 · wave 2: S03 · wave 3: S04, S05 · wave 4: S06

File overlap check: wave 1 (S01 adapters/git, S02 index store) share no file; wave 3 S04 owns
`project_service*`, `app.go`, `cli_test.go` and the call-site tests, S05 only adds four new files.

## Longest chain
S02 → S03 → S04 → S06

## Coverage
| requirement | spec(s) |
|---|---|
| R01 Init makes the project a git repository | S01, S04, S06 |
| R02 Init leaves an existing repository alone | S01, S04 |
| R03 Git missing or failing | S01, S04 |
| R04 FORGE.md at the project root | S02, S03, S04, S06 |
| R05 Goal in FORGE.md | S03, S04 |
| R06 Index: where to look, where to change | S02, S03 |
| R07 ≤ 100 lines (guidance, D07) | S03, S05 |
| R08 Builder-side agents get FORGE.md | S05, S06 |
| R09 Missing FORGE.md breaks nothing | S05 |
| R10 Init output | S04 |
| R11 10–15 lines at init | S03 |
| R12 Forge grows the index | S02, S03, S05, S06 |
