# S42 review (l1-test-runner)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | fixer | internal/services/l1_runner_service_test_file_runner_test.go | go vet "suspect or" breaks make vet and the services test build | fixed |
| F02 | blocker | fixer | internal/services/l1_runner_service_test_file_runner_test.go | fake runner records calls without a lock; data race in T23 | fixed (recordRuns flag) |
| F03 | major | fixer | docs/features/002-forge-v1/built/S42-l1-test-runner.md | Checks section misreported checks; -vet=off in how-to | fixed |
| F04 | major | fixer | internal/services/l1_runner_service.go | no tests for custom SpecPath and the two default constructors | fixed |
| F05 | minor | fixer | l1_runner_service_test_file_runner_test.go | T09 allowed one Run call on a cancelled context | fixed |
| F06 | minor | fixer | l1_runner_service_test.go | worker limit and T17 selection not observed | fixed |
| F07 | minor | fixer | l1_runner_service_test_file_runner.go | R22 cut not applied on early-return messages | fixed |
| F08 | minor | fixer | l1_runner_service.go | no "l1 tests finished" log on the no-nodes path | fixed |
| F09 | minor | fixer | l1_runner_service.go | buildNodeTask returned a closure | fixed (l1NodeTask struct) |
| F10 | minor | fixer | node_test_report_parser_test.go | table tests without t.Run | fixed |
| F11 | nit | fixer | node_test_report_parser.go | magic 32 in depth error; nested append one-liners | fixed |
| F12 | nit | human | node_test_report_parser.go | typed error lives in services, not apperrors | open (nit, spec section 4.3 / D08 puts it there on purpose; no code change) |

Open blockers: 0. Open majors: 0.

## Checks

My own `make verify` run on commit e1b9770 exited 0.

- fmt-check: passed
- vet: passed
- build: passed
- test: passed
- test-race: passed (extra)
- test-e2e: passed
- test-sidecars: passed (typescript, python 243 passed, 1 skipped) (extra)
- test-runtime: passed (615 node tests) (extra)
- cover: passed, 91.8% (minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint did not run. F12 is an open nit backed by the spec.
