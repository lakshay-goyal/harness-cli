# S81 review (post-run-monitors)

## Findings

Round 1.

| ID | Severity | Owner | Where | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | human | internal/services/secret_scanner_test.go:423 | `make verify` stops at `test-race`: S13 timing test `TestRedactTextHandlesLargeTexts` exceeds its 30s limit under machine load (about 56s in the lead's run, load average about 17). Not S81 code. | fixed in round 2 (load noise; `make verify` exited 0 on re-run, limit untouched, decision recorded) |
| F02 | minor | fixer | failure_notification_service_guards.go:141 | Streak notification used the outcome's run id, not the newest run of the streak. | fixed (89d892a, T15 case added, decision recorded) |
| F03 | minor | fixer | failure_notification_service_guards.go:168 | `fmt.Errorf` used for a domain reason. | fixed (named constant + `errors.New`) |
| F04 | minor | human | internal/cli/runs_command.go:156 | "(20 new, more to come)" shown for exactly 20 notices. | fixed (settled by recorded decision: keep as built) |
| F05 | nit | fixer | internal/cli/runs_command.go:138 | Shared notification helpers lived in runs_command.go. | fixed (moved to runs_command_notifications.go) |
| F06 | nit | fixer | failure_notification_query_service.go:16 | Exported alias of the limit constant had no explanation. | fixed (doc comment + decision) |
| F07 | nit | fixer | failure_notification_service_guards.go:28 | Generic package-level names in package services. | fixed (renamed with `failureNotification` prefix) |
| F08 | nit | human | failure_notification_query_service.go:79 | Any `FindSeenCount` error treated as a corrupt marker. | open (nit, owner human; round-2 F07; no decision recorded; does not block) |

Round 2.

| ID | Severity | Owner | Where | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | human | internal/services/secret_scanner_test.go:423 | Same S13 timing failure under load as round 1. | fixed (no code change; `make verify` exit 0 in the lead's run; decision recorded) |
| F02 | minor | fixer | failure_notification_service_guards.go:131 | Unused `outcome` parameter in `consecutiveFailureNotification`. | fixed (28d65f1) |
| F03 | minor | fixer | failure_notification_service_guards.go:171 | `errors.New(fmt.Sprintf)` untyped cause. | fixed (typed `ErrUnsupportedIntentVersion`, decision recorded) |
| F04 | minor | fixer | failure_notification_service_guards.go:138 | No test for the report spec hash on the streak notification. | fixed (two T15 subtests) |
| F05 | nit | fixer | failure_notification_query_service.go:16 | `D??` placeholder in doc comment. | fixed |
| F06 | nit | fixer | failure_notification_service_guards.go:167 | Generic name `guardIntentVersionIsKnown`. | fixed (renamed `guardFailureNotificationIntentVersion`) |
| F07 | nit | human | failure_notification_query_service.go:80 | Any `FindSeenCount` error treated as corrupt marker (same as round-1 F08). | open (nit; does not block) |

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 92.3%, minimum 60%)
- lint: not run (golangci-lint not installed)
- extra: passed (test-race, TypeScript sidecar and runtime suites, Python 243 passed 1 skipped); `make verify` exit 0

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed in the lead's run (`make verify` exit 0). One nit (F07) remains open and does not block. Lint did not run.
