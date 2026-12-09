# S39 review (node-test-generation)

## Findings

| ID | Severity | Owner | Round | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | fixer | 1 | `retry.max: 0` error-path outcome wrong (real S26 throws RetryExhaustedError) | fixed (action_tests.ts; real-node test, decision recorded) |
| F02 | major | human | 1 | Blank trigger tz always a plan problem, but S34 falls back to owner_timezone | fixed (settled by fixer: tz read from compiled src/workflow.ts, decision recorded; spec Q06/R18 wording left for the spec owner) |
| F03 | major | fixer | 1 | No real-node test for `replay: safe`, E16, E18 | fixed (new real-node test) |
| F04 | minor | fixer | 1 | Missing template folders failed open | fixed (guardNodeTestTemplatesPresent, MapFS cases in T16) |
| F05 | nit | fixer | 1 | Invented "contract: passes its inputs on" test | fixed (now a failing test, with test) |
| F06 | nit | fixer | 1 | Stub JSON marshal error fallback | fixed (fallback kept, pinned by test) |

Open blockers: 0. Open majors: 0.

## Checks

Run by the lead with the pytest venv on PATH.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed (includes WithRealNode tests)
- test_e2e: passed
- cover: passed (total 91.8%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar passed, python-sidecar passed (243 passed, 1 skipped), typescript-runtime passed (615 tests, 0 failed)

`make verify` exit code 0.

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint did not run.
