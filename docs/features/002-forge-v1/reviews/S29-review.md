# S29 review (intake-interviewer)

## Findings

| ID | Severity | Owner | File | Summary | Status (round 1) |
|---|---|---|---|---|---|
| F01 | blocker | fixer | internal/services/intake_service_interview_test.go:163 | T13 and T50 assertions had decoded JSON escapes, so they failed on every run | fixed (expected text built with json.Marshal helper) |
| F02 | minor | fixer | internal/services/intake_service.go:575 | Unconfirmed prefills saved as answered; confirmed ones as assumed | fixed (decision recorded, new test T14b) |
| F03 | minor | fixer | internal/cli/intake_command.go:24 | newIntakeCommand over 40 lines | fixed (buildIntakeRequest helper, 39 lines) |
| F04 | nit | fixer | internal/services/intake_service.go:705 | Corrupted doc comment on buildIntakeDataBlock | fixed |
| F05 | nit | fixer | internal/requests/intake_request.go:23 | AnswersFlagGiven not recorded as a decision | fixed (decision recorded) |
| F06 | nit | fixer | internal/services/intake_service.go:544 | null / missing required keys accepted as usable | fixed (nil checks, tests T26b and T16 cases). JSON key case still case-insensitive: accepted as a known encoding/json limit, no severity |
| F07 | nit | fixer | internal/requests/intake_request.go:63 | Generic helper name risks merge clash | fixed (renamed requireIntakeNoControlCharacters) |

Open blockers: 0. Open majors: 0.

## Checks

From my own `make verify` run (exit 0) in the worktree:

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 90.7%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: passed (test-race, typescript-sidecar, python-sidecar via pyvenv, typescript-runtime)

## Verdict

ready. 0 blockers and 0 majors open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
