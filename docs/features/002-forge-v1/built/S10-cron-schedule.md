# S10 · Cron schedule: what was built

S10 adds the pure Go package `internal/cron`. It has no CLI command, so nothing is wired in `app.go` or `root_command.go`.
Later specs (S22 cost, S44 simulation, S51 deploy) call it.

## Public functions
- `cron.Parse(expression) (Schedule, error)`: reads five-field cron, `daily H:MM`, `weekday HH:MM`, `every N minutes|hours`.
- `cron.NextFireTimes(schedule, location, from, until) []time.Time`: fire times in the half-open window `(from, until]`.
- `cron.CountFireTimes(...)`: `len(NextFireTimes(...))`.
- `cron.LoadZone(name)`: IANA zone from the embedded tz data; refuses `""` and `Local`.

## Files by layer
| layer | files |
|---|---|
| errors | `internal/apperrors/cron_errors.go` (`ErrInvalidSchedule`, `ErrInvalidTimeZone`, exit code 2) |
| model | `internal/cron/schedule.go` (`Schedule`, Form/Field/Kind constants) |
| pure functions | `parse.go` (dispatch), `parse_fields.go` (cron fields), `parse_shorthand.go` (daily/weekday/every), `wall_clock.go`, `fire_times.go`, `zone.go` |
| guard | `parse_never_fires.go` (`guardScheduleCanFire`) |
| assets | `internal/assets/conformance/cron_cases.json`, `internal/assets/conformance_assets.go` (`CronConformanceJSON`) |

## Rules
- Day matching is the crontab rule: if both day fields are restricted (text does not start with `*`), either may match; otherwise both must.
- A wall time inside a DST gap fires at the first instant after the gap; equal instants fire once. A repeated wall time fires once, at the earlier instant.
- `every N` accepts only N that divides 60 (minutes) or 24 (hours).
- Only spaces and tabs separate words; the expression may be at most 256 bytes.

## Data on disk
None. The conformance file is embedded in the binary and is shared with the TypeScript runtime (S26).

## Try it
```bash
go test ./internal/cron/... ./internal/assets/...
```
