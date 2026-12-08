# S04 review (intent-contract)

## Findings

| ID | Severity | File | Summary | Status |
|---|---|---|---|---|
| F01 | major | internal/cli/intent_command.go:82 | `intent validate` calls ValidateIntent then DescribeIntent (two reads, hash from a model field); breaks D06 | fixed (orchestrator decision 2026-12-09: CheckIntent). New `CheckIntentFile() (models.IntentCheck, error)` at internal/services/intent_service.go:91 loads once, runs the same rules, hashes that same contract; `models.IntentCheck` at internal/models/intent_contract.go:121; the command calls only it (internal/cli/intent_command.go:70); `ValidateIntent` delegates (intent_service.go:85). Named `CheckIntentFile`, not `CheckIntent`: spec §4 already defines `CheckIntent(intent) []ValidationProblem` (specs/S04-intent-contract.md:296), which S29 and S64 call, and Go has no overloading. Tests: TestCheckIntentFileReadsTheFileOnceAndHashesWhatItChecked, TestCheckIntentFileReturnsProblemsWithInvalidError, TestCheckIntentFileLogsTheProblemCount, TestIntentValidateReadsTheFileOnce (failed before the fix: 2 reads, wrong hash) |
| F02 | major | internal/services/intent_service.go:158 | Content-hash recipe had no pinned value | fixed (golden hash test; mutation-checked) |
| F03 | minor | internal/services/intent_service_guards.go:455 | No test for signed contract that cannot be hashed | fixed |
| F04 | minor | internal/services/intent_service.go:94 | Untested log line, vanished-file branch, map[any]any branch | fixed |
| F05 | minor | internal/apperrors/intent_errors.go:20 | Error codes and exit codes not pinned | fixed (new intent_errors_test.go) |
| F06 | minor | internal/mappers/intent_mapper.go:37 | R26 sanitising only partly tested | fixed |
| F07 | minor | internal/repositories/intent_repository.go:160 | Non-text keys handled differently by depth | fixed (recursive check) |
| F08 | nit | internal/repositories/intent_repository.go:34 | Noisy malformed-file messages | disputed (spec 4.2 fixes the `intent.yaml: ` prefix and T03 asserts it; E02/E05 wording comes from S02 yaml_codec.go, outside Owns) |
| F09 | nit | internal/repositories/intent_repository.go:44 | inputs/outputs written after signature | disputed (spec 4.2 prescribes the inline embed `intentFileDocument`; order documented in built/S04) |

| F02 (r2) | minor | internal/repositories/intent_repository.go:155 | Text-key check ran on list values, wrong message | fixed (check moved into mapping branches; new T03 case) |
| F03 (r2) | minor | internal/cli/intent_command.go:135 | Untested cron trigger and `(none)` outputs branches of `show` | fixed (new subtest) |
| F04 (r2) | nit | internal/services/intent_service_hash_test.go:250 | Error checked after hash compare; log test discarded results | fixed |

| F02 (r3) | major | internal/repositories/intent_repository.go:204 | Source with a Value and an empty Settings map was written as `name: {}`, losing the Value | fixed (check now `len(source.Settings) > 0`; new test TestSaveIntentKeepsTheValueOfASourceWithEmptySettings) |
| F03 (r3) | minor | internal/repositories/intent_repository.go:33 | Control characters from intent.yaml reached stderr through the decode error | fixed (printableDecodeReason replaces Cc runes except `\n` with `?`; T03 case added) |
| F04 (r3) | nit | internal/repositories/intent_repository.go:33 | A newline inside an intent.yaml key still reaches stderr (decoder's own newlines are kept) | fixed (printableDecodeReason at intent_repository.go:48 cleans each `yaml.TypeError` reason on its own with replaceControlCharacters, newline included; T03 cases "a key with a newline" and "two unknown keys stay on two lines") |

Numbering: round 1 F01 is carried unchanged; round 2 and round 3 findings are tagged (r2) and (r3).

Round 1: 9 findings, 6 fixed, 2 disputed with spec text, 1 major (F01) fixed in round 4.

Round 4: F01 (major) fixed per orchestrator decision 2026-12-09: CheckIntent (method named `CheckIntentFile`, see F01); F04 (r3, nit) fixed. Open: 0 blockers, 0 majors, 0 minors, 0 nits.

## Checks

From the round 4 `make verify` run on commit cf34cea (exit 0).

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed (`go vet ./...` and `go vet -tags e2e ./...`) |
| build | passed |
| test | passed |
| test_race | passed |
| test_e2e | passed (also re-run uncached with `-count=1`) |
| cover | passed (total 89.4%, minimum 60%) |
| lint | not run (golangci-lint is not installed) |
| extra (node/pytest suites) | not run (typescript-sidecar, python-sidecar and typescript-runtime folders have no tests) |

## Verdict

ready: 0 blockers and 0 majors open. F01 is fixed per orchestrator decision 2026-12-09: CheckIntent. The method is named
`CheckIntentFile` because `CheckIntent` already exists with a spec §4 signature. F04 (r3) is fixed. fmt-check, vet,
build, test, test-race, test-e2e and cover passed. lint and the node/pytest suites did not run.
