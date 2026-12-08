# S04 review (intent-contract)

## Findings

| ID | Severity | File | Summary | Status |
|---|---|---|---|---|
| F01 | major | internal/cli/intent_command.go:82 | `intent validate` calls ValidateIntent then DescribeIntent (two reads, hash from a model field); breaks D06 | open (owner: human; needs a spec decision, option (a) or (b); fixer did not address it) |
| F02 | major | internal/services/intent_service.go:158 | Content-hash recipe had no pinned value | fixed (golden hash test; mutation-checked) |
| F03 | minor | internal/services/intent_service_guards.go:455 | No test for signed contract that cannot be hashed | fixed |
| F04 | minor | internal/services/intent_service.go:94 | Untested log line, vanished-file branch, map[any]any branch | fixed |
| F05 | minor | internal/apperrors/intent_errors.go:20 | Error codes and exit codes not pinned | fixed (new intent_errors_test.go) |
| F06 | minor | internal/mappers/intent_mapper.go:37 | R26 sanitising only partly tested | fixed |
| F07 | minor | internal/repositories/intent_repository.go:160 | Non-text keys handled differently by depth | fixed (recursive check) |
| F08 | nit | internal/repositories/intent_repository.go:34 | Noisy malformed-file messages | disputed (spec 4.2 fixes the `intent.yaml: ` prefix and T03 asserts it; E02/E05 wording comes from S02 yaml_codec.go, outside Owns) |
| F09 | nit | internal/repositories/intent_repository.go:44 | inputs/outputs written after signature | disputed (spec 4.2 prescribes the inline embed `intentFileDocument`; order documented in built/S04) |

Round 1: 9 findings, 6 fixed, 2 disputed with spec text, 1 open major (F01).

## Checks

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed |
| cover | passed (total 89.8%, minimum 60%) |
| lint | not run (golangci-lint is not installed) |
| extra (node/pytest suites) | not run (sidecar and runtime test folders have no tests) |

`make verify` exited 0.

## Verdict

not ready: F01 (major) is still open. It needs a human spec decision on how `forge intent validate` gets its hash from one service call. All required checks passed.
