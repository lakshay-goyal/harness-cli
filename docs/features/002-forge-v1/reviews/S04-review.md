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

| F02 (r2) | minor | internal/repositories/intent_repository.go:155 | Text-key check ran on list values, wrong message | fixed (check moved into mapping branches; new T03 case) |
| F03 (r2) | minor | internal/cli/intent_command.go:135 | Untested cron trigger and `(none)` outputs branches of `show` | fixed (new subtest) |
| F04 (r2) | nit | internal/services/intent_service_hash_test.go:250 | Error checked after hash compare; log test discarded results | fixed |

| F02 (r3) | major | internal/repositories/intent_repository.go:204 | Source with a Value and an empty Settings map was written as `name: {}`, losing the Value | fixed (check now `len(source.Settings) > 0`; new test TestSaveIntentKeepsTheValueOfASourceWithEmptySettings) |
| F03 (r3) | minor | internal/repositories/intent_repository.go:33 | Control characters from intent.yaml reached stderr through the decode error | fixed (printableDecodeReason replaces Cc runes except `\n` with `?`; T03 case added) |
| F04 (r3) | nit | internal/repositories/intent_repository.go:33 | A newline inside an intent.yaml key still reaches stderr (decoder's own newlines are kept) | open (nit; cannot clear the screen; not blocking) |

Numbering: round 1 F01 (open major) is carried unchanged; round 2 and round 3 findings are tagged (r2) and (r3).

Round 1: 9 findings, 6 fixed, 2 disputed with spec text, 1 open major (F01).

## Checks

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed |
| cover | passed (total 90.2%, minimum 60%) |
| lint | not run (golangci-lint is not installed) |
| extra (node/pytest suites) | not run (sidecar and runtime test folders have no tests); test-race passed |

`make verify` exited 0.

## Verdict

not ready: F01 (major, owner human) is still open. It needs a spec decision on how `forge intent validate` gets its hash from one service call (option a: result model from a single load; option b: a D?? accepting the second call). Round 3 fixed F02 (major) and F03 (minor); F04 (r3, nit) is open but not blocking. All required checks passed.
