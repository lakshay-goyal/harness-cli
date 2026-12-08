# S10 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | D07, §4, §5 row 1, R05, R16, E01, E19, T21, Q04 | Typed errors `cron.ScheduleError` / `cron.ZoneError` lived in `internal/cron`, outside `internal/apperrors`, and broke the `Err<What>` / `NewErr<What>` naming (AGENTS.md §6). D07's reason ("S10 does not own apperrors") is out of date: decisions.md D16 gives every spec `apperrors/<slug>_errors.go`. | Fixed: errors are now `apperrors.ErrInvalidSchedule{Expression, Field, Kind, Reason}` and `apperrors.ErrInvalidTimeZone{Name, Reason, Cause}` in `internal/apperrors/cron_errors.go` (exit 2; `ErrorCode()` values unchanged). Field/Kind constants moved to `internal/cron/schedule.go`. T21 file renamed `schedule_error_message_test.go`. Q04 resolved. |
| F02 | minor | §4 conformance format | The JSON keys were shown only by example; S26 R16 names the comparisons but not the keys. | Fixed: added an exact key list (`schema_version`, `rules`, `parse_cases[] {id, expression, expect_canonical | expect_error{field,kind}}`, `fire_cases[] {id, expression, timezone, from, until, expect_count, expect_fire_times?}`). S26's reader path `new URL("../../conformance/cron_cases.json", …)` from `internal/assets/typescript/runtime/` resolves to this file, and S26 checks `schema_version` 1. Format matches. |
| F03 | minor | §4 table | Checked the expected values by hand: NY/Berlin/Lord Howe gaps and repeats, Apia skipped day, PRD trigger 15/60, every-5-min 8640/8628, day-or rule (Dec 2026: 1, 4, 11, 15, 18, 25), leap-day-century (2096, 2104). All agree with R11–R14. | No change. |

Checks done: the four 06-contracts §5 S10 names are kept exactly, with `LoadZone` and the fields added; `assets` package comes from S02 R22/D21; pure package (no I/O, no logging, no goroutines); stdlib only (`time/tzdata`); §5 files inside S10 Owns plus the D16 implicit apperrors file (check_waves.py: no S10 problem); untrusted expressions are quoted with `%q`; fail closed on ambiguous syntax (`5/15`, macros, Quartz). Every requirement has a test row; every error kind has one.

Cross-spec: S22 must use `*apperrors.ErrInvalidSchedule` and `*apperrors.ErrInvalidTimeZone` in place of `*cron.ScheduleError` / `*cron.ZoneError` (S22 lines 234-235, E11, E13). S26 (optional): name the exact `cron_cases.json` keys from S10 §4 in R16.

VERDICT: pass
