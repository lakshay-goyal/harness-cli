# S05 review (workflow-spec)

## Findings

Rounds 1 to 4. Round 3 findings are R3-F01..R3-F05; R3-F01, R3-F02 and R3-F03 repeat F02, F04 and R2-F05.
Round 4 fixed the three open findings by orchestrator decision 2026-12-09 (code commit d37adb8).

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/apperrors/spec_errors.go:69 | ErrSpecMalformed message leaked raw control characters (R24) | fixed (29beee7) |
| F02 / R2-F01 | major | human | internal/cli/spec_command.go:88 | `forge spec validate` calls ValidateSpec then DescribeSpec: file read twice, hash may not match validated content; breaks D11 and go-layers.md | fixed (d37adb8, orchestrator decision 2026-12-09: new `SpecService.ValidateSpecFile(path) (models.SpecCheck, error)` at internal/services/spec_service.go:110 reads once, checks, hashes the same spec; command calls only it, internal/cli/spec_command.go:80) |
| F03 | minor | fixer | internal/services/spec_service.go:67 | Path guard ran twice per call | fixed |
| F04 / R2-F02 | minor | human | internal/services/spec_service_guards.go:36 | `--file ""` silently reads spec.yaml; R22 says blank gives ErrInvalidInput | fixed (d37adb8, orchestrator decision 2026-12-09: an explicit empty `--file ""` means models.DefaultSpecPath, as spec §4.5 says; behaviour kept and pinned by TestSpecCommandsTreatAnEmptyFileFlagAsTheDefaultPath and TestValidateSpecFileUsesTheDefaultPathAndReturnsLoadErrors) |
| F05 | minor | fixer | internal/apperrors/spec_errors.go:46 | ErrSavingSpec and ErrSpecUnhashable untested | fixed |
| F06 | nit | fixer | spec_service_guards.go:559 | W29 and W33 messages did not use %q | fixed |
| F07 | nit | fixer | several test files | Read errors ignored in assertions | fixed |
| F08 | nit | fixer | spec_service_guards.go:16 | tzdata import decision not recorded | fixed |
| R2-F03 | nit | fixer | internal/apperrors/spec_errors.go:93 | Duplicate control-character loop in apperrors and mappers | fixed (38a86fa: both copies now name each other; mappers cannot import apperrors) |
| R2-F04 | nit | fixer | internal/apperrors/spec_errors.go:97 | Decoder reason read "errors:; line 1" | fixed (38a86fa: new constants, tests updated and extended) |
| R2-F05 | nit | human | internal/services/spec_service_guards.go:35 | --file with control characters reaches stderr unchanged (outside R24 letter) | fixed (d37adb8, orchestrator decision 2026-12-09: guardSpecPath refuses it with ErrInvalidInput field `file`, exit 2, reason `the path must not contain control characters`, never echoing the path; internal/services/spec_service_guards.go:44) |
| R2-F06 | nit | fixer | docs/features/002-forge-v1/built/S05-workflow-spec.md:74 | Built doc coverage number and review tests out of date | fixed (38a86fa: 84.4%, tests named) |

| R3-F01 | major | human | internal/cli/spec_command.go:88 | Same as F02 / R2-F01 (double read in validate) | fixed (d37adb8, orchestrator decision 2026-12-09; see F02) |
| R3-F02 | minor | human | internal/services/spec_service_guards.go:36 | Same as F04 / R2-F02 (empty --file) | fixed (d37adb8, orchestrator decision 2026-12-09; see F04) |
| R3-F03 | nit | human | internal/services/spec_service_guards.go:35 | Same as R2-F05 (control characters in --file) | fixed (d37adb8, orchestrator decision 2026-12-09; see R2-F05) |
| R3-F04 | nit | fixer | docs/features/002-forge-v1/built/S05-workflow-spec.md:51 | Built doc described decoder line breaks wrongly | fixed (3c72a7b) |
| R3-F05 | nit | fixer | internal/services/spec_service_test.go:401 | T44 ignored ValidateSpec result | fixed (3c72a7b) |

No finding is disputed.


## Checks

From the round 4 fixer's own run of `make verify` in the worktree, after commit d37adb8 (exit 0):

- fmt_check: passed
- vet: passed (including `-tags e2e`)
- build: passed
- test: passed
- test_race: passed
- test_e2e: passed
- cover: passed (total 84.3%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar, python-sidecar and typescript-runtime suites not run (no tests exist)

Round 4 tests added (each failed or would fail without its change, apart from the empty `--file` pins, which lock in the existing behaviour):
TestValidateSpecFileReadsTheSpecOnceAndHashesTheCheckedContent, TestValidateSpecFileReturnsProblemsWithInvalidError,
TestValidateSpecFileUsesTheDefaultPathAndReturnsLoadErrors, TestSpecServiceRejectsControlCharactersInFilePaths,
TestSpecValidatePrintsTheHashOfTheContentItChecked (failed before the fix: 2 reads, wrong hash),
TestSpecCommandsTreatAnEmptyFileFlagAsTheDefaultPath, TestSpecCommandsRejectControlCharactersInTheFileFlag (failed before the fix:
raw escape on stderr, exit 3), TestToSpecCheckDTOCopiesThePathHashAndProblems. New fake: `testutil.ChangingSpecFileStore`.

## Verdict

ready. 0 blockers and 0 majors are open; every finding is fixed. fmt-check, vet, build, test, test-race, test-e2e and cover passed.
lint did not run. Note: the ErrSpecUnhashable branch in ValidateSpecFile cannot be reached from a file today (W31 rejects NaN
and ±Inf thresholds, the only float field, before hashing), so it has no test. The branch stays because SpecHash returns an error.
