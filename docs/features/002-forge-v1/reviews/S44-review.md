# S44 review (round 1)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/services/simulation_service.go | plannedFires ignored trigger.Every | fixed (uses cron, else every; T12 case added) |
| F02 | major | fixer | internal/services/simulation_service.go | harness error text not cleaned of control characters | fixed (cleanSimulationNoteText; T44 test) |
| F03 | minor | fixer | docs/features/002-forge-v1/built/S44-l3-simulation-service.md | doc said forge compile, no NOT RUN lines | fixed |
| F04 | minor | fixer | internal/repositories/simulation_repository.go | schema_version not checked in FindRun/FindLatestRun | fixed (T08/T09 test) |
| F05 | nit | fixer | internal/services/simulation_service.go | dead constant simulationStateFolderName | fixed (now used) |
| F06 | nit | fixer | internal/services/simulation_service.go | runSimulation about 55 lines | fixed (decision recorded) |
| F07 | nit | fixer | internal/cli/simulate_command.go | flag error Field always "flags" | fixed (seed/window; test added) |

Open blockers: 0. Open majors: 0.

## Checks

Lead's own run of `make verify` (exit 0), with the Python venv on PATH:

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed (existing suite only; S44 rows T32-T34 are not run, handed to S45)
- cover: passed (internal/services 97.6%, cli 95.9%, repositories 92.8%; total above the 60% minimum)
- lint: NOT RUN (golangci-lint is not installed)
- extra: typescript-sidecar passed, python-sidecar passed (243 passed, 1 skipped), typescript-runtime passed

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint and S44 e2e rows T32-T34 did not run.
