# S10 review (cron-schedule)

## Findings

| ID | Severity | File | Summary | Status |
|---|---|---|---|---|
| F01 | blocker | internal/cron/wall_clock.go:6 | 12 h zone probe fails for offsets above +12 h (Auckland, Chatham): gap and repeat times resolved wrongly | fixed (probeDistance now 24 h; new decision widens D04) |
| F02 | major | internal/cron/wall_clock_test.go:40 | No test or conformance case for DST zones above +12 h | fixed (Auckland rows, auckland-gap and auckland-repeat conformance cases; failed before fix) |
| F03 | minor | internal/cron/zone.go:23 | LoadZone prefers host zoneinfo over embedded tzdata and accepts wrong-case names on macOS; R16 wording is inaccurate | open (needs a human product decision: change R16 wording or require canonical case; not fixed this round) |
| F04 | minor | internal/cron/parse_shorthand.go:109 | Huge N in "every N ..." reported as out_of_range instead of uneven_interval | fixed (sentinel tooLargeInterval, new test) |
| F05 | minor | internal/cron/parse_shorthand.go:68 | Magic numbers and duplicated limits | fixed (named constants, bounds reused) |
| F06 | nit | internal/cron/parse.go:31 | Input keywords compared with output Form constants | fixed (keyword constants) |
| F07 | nit | internal/cron/parse.go:14 | Newline-only input gave syntax instead of empty | fixed (white-space-only is empty) |
| F08 | nit | internal/cron/parse_fields.go:19 | Package-level slices without read-only note | fixed (comments added) |

Round 1: 8 findings, 7 fixed, 1 open minor (F03, human decision), 0 open blockers, 0 open majors.

## Checks

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed |
| cover | passed (total 86.8%, minimum 60%; cron 98.2%) |
| lint | not run (golangci-lint is not installed) |
| extra | not run (typescript-sidecar, python-sidecar and typescript-runtime have no tests) |

## Verdict

ready. 0 blockers and 0 majors are open, and fmt_check, vet, build, test, test_e2e and cover all passed in the lead's own run. F03 stays open as a minor that needs a human decision (R16 wording versus canonical-case check); it does not block.
