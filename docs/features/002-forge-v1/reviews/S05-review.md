# S05 review (workflow-spec)

## Findings

Round 1.

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/apperrors/spec_errors.go:69 | ErrSpecMalformed message leaked raw control characters from spec.yaml (R24) | fixed (29beee7: cleaned reason, new CLI test) |
| F02 | major | human | internal/cli/spec_command.go:88 | `forge spec validate` calls ValidateSpec then DescribeSpec: file read twice, hash may not match validated content; breaks D11 and go-layers.md | open (needs a section 4.5 contract decision, for example ValidateAndDescribeSpec) |
| F03 | minor | fixer | internal/services/spec_service.go:67 | Path guard ran twice per call | fixed (loadExistingSpec helper) |
| F04 | minor | human | internal/services/spec_service_guards.go:36 | `--file ""` silently reads spec.yaml, while R22 says blank gives ErrInvalidInput | open (product decision) |
| F05 | minor | fixer | internal/apperrors/spec_errors.go:46 | ErrSavingSpec and ErrSpecUnhashable untested | fixed (TestSpecErrorsHaveTheirExitCodesCodesAndMessages) |
| F06 | nit | fixer | internal/services/spec_service_guards.go:559 | W29 and W33 messages did not use %q | fixed |
| F07 | nit | fixer | several test files | Read errors ignored in assertions | fixed |
| F08 | nit | fixer | internal/services/spec_service_guards.go:16 | time/tzdata import decision not recorded | fixed (decision recorded in result) |

No finding is disputed. Left alone by the fixer: an unasserted `_, _ = service.ValidateSpec(...)` in one log test, and raw map keys in problem paths for callers that skip the mapper.

## Checks

From the lead's own run of `make verify` in the worktree:

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 84.5%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: test-race passed; typescript-sidecar, python-sidecar and typescript-runtime suites not run (no tests exist)

## Verdict

not ready. F02 is a major finding that is still open. It needs a contract decision, and it is not disputed with spec text. F04 (minor) is also open and needs a product decision. All checks that ran passed.
