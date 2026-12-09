# S17 review: sidecar-core-adapter

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/adapters/sidecar_core_adapter.go | Sidecar started with context.WithoutCancel; no test proved it | fixed (TestRunStartsTheSidecarWithAContextThatOutlivesTheCaller; decision recorded) |
| F02 | minor | fixer | internal/adapters/sidecar_core_adapter.go | Gate request after sink failure untested | fixed (T19 extended) |
| F03 | minor | fixer | internal/adapters/sidecar_core_adapter.go | sidecar_error fallback and negative cache tokens untested | fixed (T21, T10 rows) |
| F04 | minor | fixer | internal/adapters/sidecar_core_adapter_handlers.go | Adapter split across handlers/wire files | fixed (merged into sidecar_core_adapter.go) |
| F05 | nit | fixer | internal/adapters/sidecar_core_adapter.go | No-op if after emitForRun | fixed |
| F06 | nit | fixer | internal/adapters/core_adapter_factory.go | Entry path looked up twice | fixed (processSpecWithEntryPath) |
| F07 | nit | fixer | internal/sidecar/fake_sidecar_test.go | Out-of-Owns import-cycle fix | fixed (noted; no code change needed) |

Round 1: 7 findings, 7 fixed, 0 disputed, 0 open.

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 89.5%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar, python-sidecar and typescript-runtime suites not run (no tests in those folders)

`make verify` exited 0 in the lead's run.

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint not run.
