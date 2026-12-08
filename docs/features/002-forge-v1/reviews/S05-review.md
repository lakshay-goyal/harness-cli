# S05 review (workflow-spec)

## Findings

Round 1 (F01-F08) and round 2 (R2-F01..R2-F06). Round 2 re-listed the two open round 1 items as R2-F01 and R2-F02.

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/apperrors/spec_errors.go:69 | ErrSpecMalformed message leaked raw control characters (R24) | fixed (29beee7) |
| F02 / R2-F01 | major | human | internal/cli/spec_command.go:88 | `forge spec validate` calls ValidateSpec then DescribeSpec: file read twice, hash may not match validated content; breaks D11 and go-layers.md | open (needs a section 4.5 contract decision, for example ValidateAndDescribeSpec) |
| F03 | minor | fixer | internal/services/spec_service.go:67 | Path guard ran twice per call | fixed |
| F04 / R2-F02 | minor | human | internal/services/spec_service_guards.go:36 | `--file ""` silently reads spec.yaml; R22 says blank gives ErrInvalidInput | open (product decision) |
| F05 | minor | fixer | internal/apperrors/spec_errors.go:46 | ErrSavingSpec and ErrSpecUnhashable untested | fixed |
| F06 | nit | fixer | spec_service_guards.go:559 | W29 and W33 messages did not use %q | fixed |
| F07 | nit | fixer | several test files | Read errors ignored in assertions | fixed |
| F08 | nit | fixer | spec_service_guards.go:16 | tzdata import decision not recorded | fixed |
| R2-F03 | nit | fixer | internal/apperrors/spec_errors.go:93 | Duplicate control-character loop in apperrors and mappers | fixed (38a86fa: both copies now name each other; mappers cannot import apperrors) |
| R2-F04 | nit | fixer | internal/apperrors/spec_errors.go:97 | Decoder reason read "errors:; line 1" | fixed (38a86fa: new constants, tests updated and extended) |
| R2-F05 | nit | human | internal/services/spec_service_guards.go:35 | --file with control characters reaches stderr unchanged (outside R24 letter) | open (product choice, nit) |
| R2-F06 | nit | fixer | docs/features/002-forge-v1/built/S05-workflow-spec.md:74 | Built doc coverage number and review tests out of date | fixed (38a86fa: 84.4%, tests named) |

No finding is disputed.

## Checks

From the lead's own run of `make verify` in the worktree:

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 84.4%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar, python-sidecar and typescript-runtime suites not run (no tests exist)

## Verdict

not ready. F02 / R2-F01 is a major finding that is still open. It needs a section 4.5 contract decision and is not disputed with spec text. R2-F02 (minor) and R2-F05 (nit) also need human decisions. All checks that ran passed.
