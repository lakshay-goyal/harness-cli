# S81 review (post-run-monitors)

## Findings

Round 1.

| ID | Severity | Owner | Where | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | human | internal/services/secret_scanner_test.go:423 | `make verify` stops at `test-race`: S13 timing test `TestRedactTextHandlesLargeTexts` exceeds its 30s limit under machine load (about 56s in the lead's run, load average about 17). Not S81 code. | open |
| F02 | minor | fixer | failure_notification_service_guards.go:141 | Streak notification used the outcome's run id, not the newest run of the streak. | fixed (89d892a, T15 case added, decision recorded) |
| F03 | minor | fixer | failure_notification_service_guards.go:168 | `fmt.Errorf` used for a domain reason. | fixed (named constant + `errors.New`) |
| F04 | minor | human | internal/cli/runs_command.go:156 | "(20 new, more to come)" shown for exactly 20 notices. | fixed (settled by recorded decision: keep as built) |
| F05 | nit | fixer | internal/cli/runs_command.go:138 | Shared notification helpers lived in runs_command.go. | fixed (moved to runs_command_notifications.go) |
| F06 | nit | fixer | failure_notification_query_service.go:16 | Exported alias of the limit constant had no explanation. | fixed (doc comment + decision) |
| F07 | nit | fixer | failure_notification_service_guards.go:28 | Generic package-level names in package services. | fixed (renamed with `failureNotification` prefix) |
| F08 | nit | human | failure_notification_query_service.go:79 | Any `FindSeenCount` error treated as a corrupt marker. | open (nit, no decision recorded by the fixer; does not block) |

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: failed (`make verify` exit 2 at `test-race`; only S13 `TestRedactTextHandlesLargeTexts` failed, 56.41s vs 30s limit; S81 tests passed)
- test_e2e: passed (run alone via `make test-e2e`)
- cover: passed (run alone; total 92.3%, minimum 60%)
- lint: not run (golangci-lint not installed)
- extra: test-sidecars passed and test-runtime passed (each run alone, after verify stopped)

## Verdict

not ready. F01 is an open blocker: `make verify` does not exit 0 because the S13 timing test fails under heavy machine load (load average about 17 from parallel wave builds). No S81 code is involved and the limit was not loosened. Re-run `make verify` on an idle machine; if it still fails when idle, raise it with the S13 owner. All S81 findings with a fixer owner are fixed.
