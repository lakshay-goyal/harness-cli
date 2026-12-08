# S10 · Cron schedule

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 1 · **Depends on:** S02
- **Requirements covered:** REQ-C11
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge cannot read a schedule today. There is no `internal/cron/` package and no time-zone code anywhere in `internal/`
(06-context.md lists only the project domain; `internal/apperrors/exit_codes.go:9` is the only piece S10 reuses).
Yet many later steps depend on one schedule meaning. The intent says `every: "weekday 08:00"` (PRD §7.1) and the spec says
`cron: "0 9,13,18 * * 1-5"` with a time zone (PRD §7.2). A trigger node "fires correctly under a fake clock, including
timezone and DST edges" (PRD §7.2 node kinds). L1 runs "fake-clock tests across timezone, DST change, and month boundaries"
(PRD §10.2). The projected run cost is "LLM nodes × schedule" (PRD §5 table, usage-cost-accounting).

REQ-C11 asks for the same schedule rules in Go and in the TypeScript runtime. Go uses them for cost projection (S22),
simulation (S44) and deploy (S51). TypeScript uses them in `cron.ts` (S26). If the two disagree about a DST night, the
simulation and the deployed workflow fire at different times. So S10 builds the Go package. It also writes the rules down
once as a shared conformance file that both languages must pass.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `Parse` gets five fields separated by spaces or tabs THE SYSTEM SHALL read them as minute (0–59), hour (0–23), day of month (1–31), month (1–12) and day of week (0–7, where 0 and 7 both mean Sunday). It SHALL return a `Schedule` with `Form` `cron`, sorted unique value lists, and `Canonical` = the five fields upper-cased and joined by single spaces. |
| R02 | WHEN a cron field uses `*`, a single value, a range `a-b`, a step `*/n` or `a-b/n`, or a comma list of these THE SYSTEM SHALL expand it to the matching values. Month and day-of-week fields SHALL also accept three-letter English names (`JAN`…`DEC`, `SUN`…`SAT`) in any case, including inside ranges and lists. |
| R03 | WHEN `Parse` gets `daily H:MM` or `daily HH:MM` THE SYSTEM SHALL return Form `daily`, fire once a day at that local time, and set `Canonical` to `M H * * *`. For `weekday HH:MM` it SHALL do the same, but only Monday to Friday (`Form` `weekday`, `Canonical` `M H * * 1-5`). Keywords are case-insensitive. |
| R04 | WHEN `Parse` gets `every N minute`, `every N minutes`, `every N hour` or `every N hours` and N divides 60 (minutes: 1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30) or 24 (hours: 1, 2, 3, 4, 6, 8, 12) THE SYSTEM SHALL return Form `every_minutes` with `Canonical` `*/N * * * *` (`* * * * *` for N = 1), or Form `every_hours` with `Canonical` `0 */N * * *` (`0 * * * *` for N = 1). |
| R05 | IF the expression is blank, or longer than 256 characters, or has a field count other than five (and is not a shorthand) THEN `Parse` SHALL return an `*apperrors.ErrInvalidSchedule` with field `expression` and kind `empty`, `too_long` or `field_count`. Its exit code is 2 and its error code `invalid_schedule`. |
| R06 | IF a cron field holds a character or form it does not support (a sign, 3+ digits, an empty list item, a step of 0, a step on a single value such as `5/15`, an unknown or full-length name, an `@` macro, or `L`, `W`, `#`, `?`) THEN `Parse` SHALL return an `ErrInvalidSchedule` with kind `syntax` that names the field. |
| R07 | IF a value or a step is outside the field's range, or a step is larger than the field's span THEN `Parse` SHALL return kind `out_of_range`. IF a range starts after it ends THEN `Parse` SHALL return kind `reversed_range`. Both name the field. |
| R08 | IF a shorthand is malformed (`daily` without a time, `25:00`, `8:5`, extra words, a non-number N, N = 0) THEN `Parse` SHALL return kind `syntax` or `out_of_range` with field `time` or `interval`. IF N is a positive whole number that is not in the allowed list of R04 (for example 7, 45 or 60 minutes, or 5 or 24 hours) THEN it SHALL return kind `uneven_interval` with field `interval`, and the reason SHALL list the allowed values. |
| R09 | IF the day of month is restricted, the day of week is not, and no selected month has the selected day (for example `0 0 30 2 *` or `0 0 31 4,6,9,11 *`; February counts as 29 days) THEN `Parse` SHALL return kind `never_fires` with field `day_of_month`. |
| R10 | WHILE matching days THE SYSTEM SHALL use the crontab rule. When both day of month and day of week are restricted (their text does not start with `*`), a day matches if either one matches. Otherwise a day matches only if both match. |
| R11 | WHEN `NextFireTimes(schedule, location, from, until)` is called THE SYSTEM SHALL return, in ascending order and without duplicates, every instant `t` with `from < t ≤ until` at which the schedule fires in `location`. Each instant SHALL be expressed in `location` and fall on a whole minute. If `until` is not after `from`, or the schedule is the zero `Schedule{}`, the result SHALL be empty. A nil `location` SHALL be treated as UTC. |
| R12 | WHEN a matching local wall-clock time does not exist because the clock jumps forward (a DST gap) THE SYSTEM SHALL fire at the first instant after the gap instead. When two or more matches move to the same instant, they SHALL fire once. |
| R13 | WHEN a matching local wall-clock time happens twice because the clock falls back THE SYSTEM SHALL fire once, at the earlier instant. |
| R14 | WHEN a schedule names day 31, or 29 February THE SYSTEM SHALL fire only in months that have that day (29 February only in leap years, so not in 2100). |
| R15 | WHEN `CountFireTimes` is called THE SYSTEM SHALL return exactly `len(NextFireTimes(...))` for the same arguments. |
| R16 | WHEN `LoadZone(name)` gets an IANA name (or `UTC`) THE SYSTEM SHALL return its location from the tz data built into the binary. IF the name is blank, is `Local`, or is unknown THEN it SHALL return an `*apperrors.ErrInvalidTimeZone` (exit code 2, error code `invalid_time_zone`) and no location. |
| R17 | THE SYSTEM SHALL embed `internal/assets/conformance/cron_cases.json` as `assets.CronConformanceJSON`. The Go package SHALL pass every parse case and fire case in it. The file SHALL be self-consistent: every fire case's `expect_fire_times` length equals its `expect_count`, and its ids are unique. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | When both day fields are restricted, a day matches if either matches. "Restricted" means the field text does not start with `*`. Sunday is 0 or 7. Names are three letters, case-insensitive, and allowed in ranges and lists. | research.md #1 (crontab(5), man7.org) |
| D02 | A step on a single value (`5/15`) is a syntax error, not "5 to max". crontab(5) does not define it, and implementations disagree, so Forge fails closed. A step larger than the field span is `out_of_range`. | research.md #1; 05-architecture.md §8 (fail closed) |
| D03 | DST gap: the match moves to the first instant after the gap, and equal instants collapse to one. DST repeat: fire once, at the earlier instant. These rules apply to every form, including sub-hourly ones. | research.md #2 (cronie cron(8): skipped fixed-time jobs "run immediately", "running the same job twice is avoided"); Q01 |
| D04 | Wall clock to instant is resolved explicitly. Probe the zone offset 12 h before and 12 h after the naive time, keep the candidates whose local reading equals the wall clock, and take the earliest. If there are none, it is a gap, and the instant is the start of the zone period after it (`time.Time.ZoneBounds`). `time.Date` is never trusted at a transition. | research.md #3 (pkg.go.dev/time: Date "does not guarantee which" zone) |
| D05 | The window is half-open `(from, until]`. "Next after now" never returns now, and adjacent windows add up exactly. | 05-architecture.md:32 ("next fire times", "count runs in a window"); `.work/S10/cases.md` (window-bounds case) |
| D06 | The binary embeds tz data (`import _ "time/tzdata"` in `internal/cron/zone.go`). `LoadZone` rejects `""` (which Go silently turns into UTC) and `Local` (which depends on the host). | research.md #3 (LoadLocation falls back to time/tzdata; "" → UTC; "Local" → host) |
| D07 | The two errors live in `internal/apperrors/cron_errors.go` (every spec implicitly owns `apperrors/<slug>_errors.go`, decisions.md D16) as `ErrInvalidSchedule` and `ErrInvalidTimeZone`, copying the `ErrInvalidInput` shape, with exit code `ExitCodeInvalidInput`. The field and kind name constants stay in package `cron`, which imports `apperrors` (never the other way). Callers (S22, S44, S51) wrap them in their own domain errors. | decisions.md D16; AGENTS.md §6 (`Err<What>`, `NewErr<What>`); `internal/apperrors/validation_errors.go:6-21`; Q04 |
| D08 | `every N` accepts only N that divides 60 (minutes) or 24 (hours). With any other N, the canonical cron form (`*/7`) would not fire every N minutes, because the gap resets at the top of the hour. | research.md #1 (steps reset per range); Q03 |
| D09 | `weekday` means Monday to Friday (`1-5`). | PRD §7.1 example `every: "weekday 08:00"`; PRD §7.2 `1-5` example |
| D10 | `CountFireTimes` is `len(NextFireTimes(...))`. A 30-day window at every minute holds about 43,200 times, which is small, and one code path cannot drift from the other. | simple-code.md ("being obvious beats being short") |
| D11 | `Schedule` exposes its expanded value lists. S51 (launchd calendar entries) and S58 (n8n) can then translate it without parsing again. `Canonical` is always a valid 5-field crontab line. | 06-contracts.md:254 (`/* parsed */` left open for S10); S51/S58 rows in 08-workflow.md |
| D12 | The conformance file holds the rules as text plus parse and fire cases. Times are RFC 3339 with the zone offset in effect. Every consumer compares instants. Go also compares the offset text. | 06-contracts.md:258, :412 (shared with S26) |

## 4. Contracts
Package `internal/cron` (package name `cron`). Pure functions, with no I/O and no logging (05-architecture.md:32).
The four contract names from 06-contracts.md §5 S10 are kept exactly. S10 adds `LoadZone`, the fields of `Schedule`,
and the two error types.

```go
// internal/cron/schedule.go

// Form says which way a schedule was written.
const (
    FormCron         = "cron"
    FormDaily        = "daily"
    FormWeekday      = "weekday"
    FormEveryMinutes = "every_minutes"
    FormEveryHours   = "every_hours"
)

// Schedule is a parsed schedule. Build it only with Parse; treat the fields as read-only.
type Schedule struct {
    Expression           string // the input, trimmed, words joined by single spaces
    Form                 string // one of the Form constants
    Canonical            string // always a valid 5-field crontab line, names upper-cased
    Minutes              []int  // sorted, unique, 0–59
    Hours                []int  // sorted, unique, 0–23
    DaysOfMonth          []int  // sorted, unique, 1–31
    Months               []int  // sorted, unique, 1–12
    DaysOfWeek           []int  // sorted, unique, 0–6 (7 is folded into 0)
    DayOfMonthRestricted bool   // day-of-month text does not start with "*"
    DayOfWeekRestricted  bool   // day-of-week text does not start with "*"
}

// internal/cron/parse.go
func Parse(expression string) (Schedule, error)

// internal/cron/fire_times.go
func NextFireTimes(schedule Schedule, location *time.Location, from time.Time, until time.Time) []time.Time
func CountFireTimes(schedule Schedule, location *time.Location, from, until time.Time) int

// internal/cron/zone.go   (also holds: import _ "time/tzdata")
func LoadZone(name string) (*time.Location, error)
```

Unexported helpers (named so the builder and test writer agree; each ≤ 40 lines):

```go
// internal/cron/parse_fields.go
type fieldBounds struct { name string; minimum, maximum int; names []string } // names[i] means minimum+i
func parseCronFields(expression string, words []string) (Schedule, error)
func parseField(expression string, text string, bounds fieldBounds) ([]int, error)      // one comma list
func parseFieldPart(expression string, part string, bounds fieldBounds) ([]int, error)  // one item: *, n, a-b, */n, a-b/n
func parseFieldValue(expression string, text string, bounds fieldBounds) (int, error)   // digits (1–2) or a 3-letter name
// internal/cron/parse_shorthand.go
func parseDailyOrWeekday(expression string, words []string) (Schedule, error)
func parseEvery(expression string, words []string) (Schedule, error)
// internal/cron/parse_never_fires.go
func guardScheduleCanFire(schedule Schedule) error
// internal/cron/wall_clock.go
func resolveWallClock(year int, month time.Month, day, hour, minute int, location *time.Location) time.Time
// internal/cron/fire_times.go
func dayMatches(schedule Schedule, day time.Time) bool
```

Parse dispatch, in this order:
1. Trim the input. If it is blank → `empty`. If it is longer than `maxExpressionLength = 256` bytes → `too_long`.
2. Split the input into words (`strings.Fields`).
3. If the first word, lower-cased, is `daily` or `weekday`, go to `parseDailyOrWeekday`, which needs exactly two words.
4. If the first word is `every`, go to `parseEvery`, which needs exactly three words.
5. If the first word starts with `@` → `syntax`, field `expression`, reason `macros like @daily are not supported; use "daily HH:MM"`.
6. If there are exactly five words, go to `parseCronFields`.
7. Anything else → `field_count`.

`parseCronFields` then runs `guardScheduleCanFire`. Field bounds: minute 0–59, hour 0–23, day_of_month 1–31,
month 1–12 (names JAN…DEC), day_of_week 0–7 (names SUN…SAT). The span used for the step check is
`maximum − minimum + 1`. Values are 1–2 ASCII digits only (`strconv.Atoi` alone would accept `+5`).

```go
// internal/cron/schedule.go (with the Form constants): the field and kind names an ErrInvalidSchedule carries
const (
    FieldExpression = "expression"; FieldMinute = "minute"; FieldHour = "hour"; FieldDayOfMonth = "day_of_month"
    FieldMonth = "month"; FieldDayOfWeek = "day_of_week"; FieldTime = "time"; FieldInterval = "interval"
)
const (
    KindEmpty = "empty"; KindTooLong = "too_long"; KindFieldCount = "field_count"; KindSyntax = "syntax"
    KindOutOfRange = "out_of_range"; KindReversedRange = "reversed_range"; KindNeverFires = "never_fires"
    KindUnevenInterval = "uneven_interval"
)

```

```go
// internal/apperrors/cron_errors.go  (D16 implicit file; copies internal/apperrors/validation_errors.go)

// ErrInvalidSchedule means a schedule expression cannot be used. Field and Kind hold the cron package's names.
type ErrInvalidSchedule struct { Expression, Field, Kind, Reason string }
func NewErrInvalidSchedule(expression, field, kind, reason string) error
func (e *ErrInvalidSchedule) Error() string     // invalid schedule %q: <field>: <reason>   (expression cut to 80 bytes + "…")
func (e *ErrInvalidSchedule) ExitCode() int     { return ExitCodeInvalidInput } // 2
func (e *ErrInvalidSchedule) ErrorCode() string { return "invalid_schedule" }

// ErrInvalidTimeZone means a time-zone name cannot be used.
type ErrInvalidTimeZone struct { Name, Reason string; Cause error }
func NewErrInvalidTimeZone(name, reason string, cause error) error
func (e *ErrInvalidTimeZone) Error() string     // invalid time zone %q: <reason>
func (e *ErrInvalidTimeZone) ExitCode() int     { return ExitCodeInvalidInput } // 2
func (e *ErrInvalidTimeZone) ErrorCode() string { return "invalid_time_zone" }
func (e *ErrInvalidTimeZone) Unwrap() error     { return e.Cause }
```
Error messages quote the expression with `%q`, so control characters in untrusted text (for example an LLM-written spec)
are escaped. Example: `invalid schedule "60 * * * *": minute: 60 is outside 0-59`.

```go
// internal/assets/conformance_assets.go  (package assets, created by S02)

// CronConformanceJSON holds the schedule cases that the Go cron package and the TS runtime (S26) must both pass.
//
//go:embed conformance/cron_cases.json
var CronConformanceJSON []byte
```

**Conformance file format** (`internal/assets/conformance/cron_cases.json`, `schema_version` 1):

```json
{
  "schema_version": 1,
  "rules": {
    "window": "fire times t with from < t <= until, at whole minutes",
    "day_rule": "if day_of_month and day_of_week are both restricted (text not starting with *), a day matches when either matches; otherwise both must match",
    "gap": "a matching wall-clock time that does not exist fires at the first instant after the gap; equal instants fire once",
    "repeat": "a matching wall-clock time that happens twice fires once, at the earlier instant"
  },
  "parse_cases": [
    { "id": "prd-spec-trigger", "expression": "0 9,13,18 * * 1-5", "expect_canonical": "0 9,13,18 * * 1-5" },
    { "id": "minute-out-of-range", "expression": "60 * * * *", "expect_error": { "field": "minute", "kind": "out_of_range" } }
  ],
  "fire_cases": [
    { "id": "new-york-gap-fixed-time", "expression": "30 2 * * *", "timezone": "America/New_York",
      "from": "2026-03-07T00:00:00-05:00", "until": "2026-03-10T00:00:00-04:00", "expect_count": 3,
      "expect_fire_times": ["2026-03-07T02:30:00-05:00", "2026-03-08T03:00:00-04:00", "2026-03-09T02:30:00-04:00"] }
  ]
}
```
Keys (exact; S26 reads the same file): top level `schema_version`, `rules`, `parse_cases`, `fire_cases`. A parse case has `id`,
`expression`, and `expect_canonical` (string) or `expect_error` (`{field, kind}`). A fire case has `id`, `expression`, `timezone`,
`from`, `until` (RFC 3339 with offset), `expect_count` and optional `expect_fire_times`. No other key is allowed.
A parse case has exactly one of `expect_canonical` or `expect_error`. A fire case always has `expect_count`.
`expect_fire_times` is optional, and is left out when the count is large. Consumers compare instants. Go also requires
`t.In(location).Format(time.RFC3339)` to equal each string.

The file must contain at least these cases. All expected values were checked with a prototype of the algorithm above
(see `.work/S10/cases.md`).

| kind | id | expression | zone | window `(from, until]` | expected |
|---|---|---|---|---|---|
| parse | prd-spec-trigger | `0 9,13,18 * * 1-5` | — | — | canonical `0 9,13,18 * * 1-5` |
| parse | names-mixed-case | `0 9 * jan-Mar mon-fri` | — | — | canonical `0 9 * JAN-MAR MON-FRI` |
| parse | intent-weekday | `weekday 08:00` | — | — | canonical `0 8 * * 1-5` |
| parse | daily-short-hour | `Daily 7:05` | — | — | canonical `5 7 * * *` |
| parse | every-15-minutes | `every 15 minutes` | — | — | canonical `*/15 * * * *` |
| parse | every-1-hour | `every 1 hour` | — | — | canonical `0 * * * *` |
| parse | minute-out-of-range | `60 * * * *` | — | — | error minute / out_of_range |
| parse | dow-out-of-range | `0 0 * * 8` | — | — | error day_of_week / out_of_range |
| parse | reversed-range | `0 0 * * FRI-MON` | — | — | error day_of_week / reversed_range |
| parse | step-on-value | `5/15 * * * *` | — | — | error minute / syntax |
| parse | step-zero | `*/0 * * * *` | — | — | error minute / syntax |
| parse | six-fields | `0 0 0 * * *` | — | — | error expression / field_count |
| parse | macro | `@daily` | — | — | error expression / syntax |
| parse | never-fires-feb-30 | `0 0 30 2 *` | — | — | error day_of_month / never_fires |
| parse | uneven-every | `every 7 minutes` | — | — | error interval / uneven_interval |
| parse | bad-time | `daily 24:00` | — | — | error time / out_of_range |
| fire | new-york-gap-fixed-time | `30 2 * * *` | America/New_York | 2026-03-07T00:00-05:00 → 2026-03-10T00:00-04:00 | 3: 03-07T02:30-05:00, 03-08T03:00-04:00, 03-09T02:30-04:00 |
| fire | new-york-repeat-fixed-time | `30 1 * * *` | America/New_York | 2026-10-31T00:00-04:00 → 2026-11-03T00:00-05:00 | 3: 10-31T01:30-04:00, 11-01T01:30-04:00, 11-02T01:30-05:00 |
| fire | new-york-gap-quarter-hour | `*/15 * * * *` | America/New_York | 2026-03-08T01:00-05:00 → 2026-03-08T04:00-04:00 | 8: 01:15, 01:30, 01:45 (-05:00), 03:00, 03:15, 03:30, 03:45, 04:00 (-04:00) |
| fire | new-york-repeat-quarter-hour | `*/15 * * * *` | America/New_York | 2026-11-01T00:30-04:00 → 2026-11-01T02:30-05:00 | 8: 00:45, 01:00, 01:15, 01:30, 01:45 (-04:00), 02:00, 02:15, 02:30 (-05:00) |
| fire | berlin-gap | `30 2 * * *` | Europe/Berlin | 2026-03-28T12:00+01:00 → 2026-03-30T12:00+02:00 | 2: 03-29T03:00+02:00, 03-30T02:30+02:00 |
| fire | lord-howe-half-hour-gap | `15 2 * * *` | Australia/Lord_Howe | 2026-10-03T12:00+10:30 → 2026-10-05T12:00+11:00 | 2: 10-04T02:30+11:00, 10-05T02:15+11:00 |
| fire | lord-howe-half-hour-repeat | `45 1 * * *` | Australia/Lord_Howe | 2026-04-04T12:00+11:00 → 2026-04-06T12:00+10:30 | 2: 04-05T01:45+11:00, 04-06T01:45+10:30 |
| fire | apia-skipped-day | `daily 09:00` | Pacific/Apia | 2011-12-29T00:00-10:00 → 2012-01-01T00:00+14:00 | 3: 12-29T09:00-10:00, 12-31T00:00+14:00, 12-31T09:00+14:00 |
| fire | prd-trigger-week | `0 9,13,18 * * 1-5` | America/New_York | 2026-11-28T09:00Z → 2026-12-05T09:00Z | count 15 |
| fire | prd-trigger-30-days | `0 9,13,18 * * 1-5` | America/New_York | 2026-11-28T09:00Z → 2026-12-28T09:00Z | count 60 |
| fire | weekday-kolkata | `weekday 08:00` | Asia/Kolkata | 2026-11-28T09:00Z → 2026-12-05T09:00Z | 5: 11-30 … 12-04 at 08:00+05:30 |
| fire | day-or-rule | `30 4 1,15 * 5` | UTC | 2026-12-01T00:00Z → 2027-01-01T00:00Z | 6: Dec 1, 4, 11, 15, 18, 25 at 04:30Z |
| fire | day-31 | `0 0 31 * *` | UTC | 2026-01-01T00:00Z → 2027-01-01T00:00Z | 7: Jan, Mar, May, Jul, Aug, Oct, Dec 31 |
| fire | leap-day | `0 12 29 2 *` | UTC | 2026-01-01T00:00Z → 2033-01-01T00:00Z | 2: 2028-02-29T12:00Z, 2032-02-29T12:00Z |
| fire | leap-day-century | `0 12 29 2 *` | UTC | 2096-01-01T00:00Z → 2105-01-01T00:00Z | 2: 2096-02-29T12:00Z, 2104-02-29T12:00Z |
| fire | every-5-minutes-fall | `every 5 minutes` | America/New_York | 2026-10-15T00:00-04:00 → 2026-11-14T00:00-05:00 | count 8640 |
| fire | every-5-minutes-spring | `every 5 minutes` | America/New_York | 2026-02-25T00:00-05:00 → 2026-03-27T00:00-04:00 | count 8628 |
| fire | every-6-hours-gap | `every 6 hours` | America/New_York | 2026-03-07T23:00-05:00 → 2026-03-09T00:00-04:00 | 5: 03-08T00:00-05:00, 06:00-04:00, 12:00-04:00, 18:00-04:00, 03-09T00:00-04:00 |
| fire | window-bounds | `daily 09:00` | UTC | 2026-11-28T09:00Z → 2026-11-30T09:00Z | 2: 11-29T09:00Z, 11-30T09:00Z |
| fire | empty-window | `daily 09:00` | UTC | 2026-11-28T09:00Z → 2026-11-28T09:00Z | count 0 |

No command, flag or exit-code row is added. S10 has no CLI surface.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/apperrors/cron_errors.go | new | errors (D16 implicit file, D07) | `ErrInvalidSchedule`, `ErrInvalidTimeZone` | internal/apperrors/validation_errors.go, project_errors.go (Unwrap) |
| 2 | internal/cron/schedule.go | new | model | `Schedule`, Form, Field and Kind constants, `maxExpressionLength` | internal/models/project_state.go (plain struct + constants) |
| 3 | internal/cron/parse_fields.go | new | pure function | field bounds, list/range/step/name parsing | — |
| 4 | internal/cron/parse_shorthand.go | new | pure function | `daily`, `weekday`, `every` | — |
| 5 | internal/cron/parse_never_fires.go | new | guard | `guardScheduleCanFire` | internal/services/project_service_guards.go (guard shape) |
| 6 | internal/cron/parse.go | new | pure function | `Parse` dispatch | — |
| 7 | internal/cron/wall_clock.go | new | pure function | `resolveWallClock` (D04) | — |
| 8 | internal/cron/fire_times.go | new | pure function | `dayMatches`, `NextFireTimes`, `CountFireTimes` | — |
| 9 | internal/cron/zone.go | new | pure function | `LoadZone`, blank import `time/tzdata` | — |
| 10 | internal/assets/conformance/cron_cases.json | new | asset | every case in the §4 table, plus any the builder adds | — |
| 11 | internal/assets/conformance_assets.go | new | asset | `//go:embed` → `CronConformanceJSON` | S02's assets doc file |
| 12 | tests (see §7) | new | tests | `internal/cron/*_test.go` | internal/services/project_service_test.go (table style) |
| 13 | docs/features/002-forge-v1/built/S10-cron-schedule.md | new | docs | what was built: package, rules, file format | — |

How `NextFireTimes` walks (keep it to plain loops):
1. Use UTC if `location` is nil.
2. Return an empty result if `until` is not after `from`, or if `schedule.Minutes` is empty.
3. Walk each local calendar date from `from.In(location)` to `until.In(location)`, inclusive. Hold each date as noon UTC
   and step with `AddDate(0, 0, 1)`, so the walk itself is never touched by DST.
4. For each date that passes `dayMatches`, loop over `Hours` and then `Minutes` in ascending order. Each instant comes
   from `resolveWallClock`.
5. Keep an instant only if `from < instant ≤ until` and it is not equal to the last instant kept.
6. Append it as `instant.In(location)`.

The output stays ascending. A gap-shifted instant is never later than any wall time after the gap.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `""`, `"   "`, `"\t"` | `ErrInvalidSchedule` expression/empty, exit 2 |
| E02 | 300-character expression | expression/too_long; `Error()` shows at most 80 bytes of it followed by `…` |
| E03 | `60 * * * *`, `* 24 * * *`, `* * 0 * *`, `* * 32 * *`, `* * * 13 *`, `* * * * 8` | out_of_range for minute, hour, day_of_month, day_of_month, month, day_of_week |
| E04 | `5-1 * * * *`, `0 0 * * FRI-MON` | reversed_range for that field |
| E05 | `*/0 * * * *`, `5/15 * * * *`, `1,,2 * * * *`, `1, * * * *`, `+5 * * * *`, `005 * * * *`, `0 0 * * MONDAY`, `0 0 L * *`, `0 0 * * 1#2`, `0 0 ? * *` | syntax for the named field |
| E06 | `*/61 * * * *` (step > span 60) | minute/out_of_range |
| E07 | `0 0 0 * * *`, `0 0 *`, `daily`, `daily 08:00 pm`, `every 5`, `every five minutes`, `every 0 minutes`, `every 5 days` | field_count (cron) or syntax/out_of_range on field time/interval, as R05/R08 say. `every 0 minutes` is interval/out_of_range; `every 5 days` is interval/syntax |
| E08 | `every 7 minutes`, `every 45 minutes`, `every 60 minutes`, `every 5 hours`, `every 24 hours` | interval/uneven_interval; the reason names the allowed values |
| E09 | `daily 24:00`, `daily 8:5`, `daily 08:60`, `weekday 8.00` | time/out_of_range for 24:00 and 08:60; time/syntax for 8:5 and 8.00 |
| E10 | `1,1,1 * * * *`; `3,1,2 * * * *` | Minutes `[1]`; Minutes `[1 2 3]` (sorted, unique) |
| E11 | `0 9 * * 7`; `0 9 * * 0-7`; `0 9 * * */2` | DaysOfWeek `[0]`; `[0 1 2 3 4 5 6]`; `[0 2 4 6]` and DayOfWeekRestricted = false |
| E12 | `0 0 30 2 *`, `0 0 31 4,6,9,11 *` | day_of_month/never_fires |
| E13 | `0 0 31 2 1` | valid: both restricted → OR → fires every Monday in February |
| E14 | NY / Berlin / Lord Howe gaps and repeats, Apia skipped day | exactly the fire times in the §4 table |
| E15 | `from` at 08:59:30 UTC, `daily 09:00` | 09:00:00 is included (minute resolution, strictly after `from`) |
| E16 | `until == from`; `until` before `from`; `Schedule{}` | empty result; CountFireTimes 0 |
| E17 | nil location | same result as `time.UTC` |
| E18 | `from` and `until` given in a zone other than `location` | same instants as when they are given in `location` |
| E19 | `LoadZone("")`, `LoadZone("Local")`, `LoadZone("Mars/Base")`, `LoadZone("../etc/passwd")` | `ErrInvalidTimeZone`, exit 2, nil location. Unknown names keep the cause |
| E20 | expression with a newline or ESC byte | syntax error; `Error()` shows them escaped (`\n`, `\x1b`) |
| E21 | a conformance file whose case has `expect_fire_times` length ≠ `expect_count`, or duplicate ids | the consistency test fails and names the case id |

## 7. Test plan (TDD order)
Tests are in package `cron` (internal), except the conformance test, which also imports `internal/assets`.
Use table-driven tests with `t.Run(testCase.name, …)`. No test uses the real clock or the host time zone.
There are no e2e rows. S10 has no CLI surface, so wire-wave-1 has nothing to add; real-binary checks arrive with the S22, S44 and S51 commands.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R05 | unit | TestParseRejectsBlankTooLongAndWrongFieldCount | internal/cron/parse_test.go | E01, E02, six/three fields; Field, Kind, exit 2, error code |
| T02 | R06 | unit | TestParseRejectsUnsupportedSyntaxNamingTheField | internal/cron/parse_test.go | E05, `@daily`; Field and Kind per row |
| T03 | R07 | unit | TestParseRejectsOutOfRangeValuesAndReversedRanges | internal/cron/parse_test.go | E03, E04, E06 |
| T04 | R01, R02 | unit | TestParseExpandsCronFieldsIntoSortedUniqueValues | internal/cron/parse_test.go | `*`, values, ranges, steps, lists, E10, Canonical |
| T05 | R02 | unit | TestParseAcceptsMonthAndDayNamesInAnyCase | internal/cron/parse_test.go | `jan-Mar`, `mon-fri`, `SUN,sat`; canonical upper-cased |
| T06 | R01, R10 | unit | TestParseFoldsSundaySevenAndRecordsRestriction | internal/cron/parse_test.go | E11, restriction flags from leading `*` |
| T07 | R03 | unit | TestParseDailyAndWeekdayShorthands | internal/cron/parse_shorthand_test.go | form, canonical, values; `Daily 7:05`; `weekday 08:00` |
| T08 | R04 | unit | TestParseEveryShorthandForEveryAllowedInterval | internal/cron/parse_shorthand_test.go | every allowed N for minutes and hours; N = 1 canonical |
| T09 | R08 | unit | TestParseRejectsMalformedAndUnevenShorthands | internal/cron/parse_shorthand_test.go | E07, E08, E09 |
| T10 | R09 | unit | TestParseRejectsSchedulesThatCanNeverFire | internal/cron/parse_never_fires_test.go | E12, and E13 passes |
| T11 | R12, R13 | unit | TestResolveWallClockHandlesNormalGapAndRepeatTimes | internal/cron/wall_clock_test.go | normal → exact; NY 02:30 gap → 03:00-04:00; NY 01:30 repeat → -04:00; Lord Howe 30-min cases |
| T12 | R11 | unit | TestNextFireTimesUsesHalfOpenWindowAtMinuteResolution | internal/cron/fire_times_test.go | window-bounds, E15, E16, E18 |
| T13 | R11 | unit | TestNextFireTimesTreatsNilLocationAsUTC | internal/cron/fire_times_test.go | E17 |
| T14 | R10 | unit | TestNextFireTimesUsesEitherDayRuleWhenBothDaysRestricted | internal/cron/fire_times_test.go | day-or-rule; AND with `*/2` day-of-week |
| T15 | R12 | unit | TestNextFireTimesShiftsGapMatchesAndFiresThemOnce | internal/cron/fire_times_test.go | NY gap fixed + quarter-hour, Berlin, Lord Howe, Apia, every-6-hours-gap |
| T16 | R13 | unit | TestNextFireTimesFiresRepeatedWallTimeOnce | internal/cron/fire_times_test.go | NY repeat fixed + quarter-hour, Lord Howe repeat |
| T17 | R14 | unit | TestNextFireTimesSkipsMonthsWithoutTheDay | internal/cron/fire_times_test.go | day-31, leap-day, leap-day-century |
| T18 | R15 | unit | TestCountFireTimesEqualsLengthOfNextFireTimes | internal/cron/fire_times_test.go | the PRD trigger over a week and 30 days (15, 60), every-5-minutes fall and spring (8640, 8628) |
| T19 | R16 | unit | TestLoadZoneAcceptsIANANamesAndUTC | internal/cron/zone_test.go | `America/New_York`, `Australia/Lord_Howe`, `UTC` |
| T20 | R16 | unit | TestLoadZoneRejectsBlankLocalAndUnknownNames | internal/cron/zone_test.go | E19; exit 2; `errors.Unwrap` keeps the cause for unknown names |
| T21 | R05, R06 | unit | TestInvalidScheduleMessageEscapesAndShortensTheExpression | internal/cron/schedule_error_message_test.go | E02, E20; message format |
| T22 | R17 | unit | TestCronConformanceFileIsConsistent | internal/cron/cron_conformance_test.go | E21: schema_version 1, unique ids, one expectation per parse case, count = len(times), every §4 id present |
| T23 | R17 | unit | TestCronPackagePassesEveryConformanceCase | internal/cron/cron_conformance_test.go | every parse and fire case, with instant and offset text compared |

## 8. Out of scope
- `@` macros (`@daily`, `@reboot`), seconds or years fields, Quartz extensions (`L`, `W`, `#`, `?`), wrap-around ranges.
  All are rejected (R06).
- Any CLI command. S10 adds no command, so wire-wave-1 (S11) registers nothing from S10 and builds nothing in `app.go`.
- Checking the intent's `OwnerTimezone` or a spec's `trigger`. S04 and S05 store these fields. Later lint, cost (S22),
  simulation (S44) and deploy (S51) specs call `cron.Parse` and `cron.LoadZone` and wrap the errors.
- The TypeScript `cron.ts` (S26). S10 only defines and ships the conformance file that it must pass.
- Translating a `Schedule` into crontab lines or launchd plists (S51) or n8n nodes (S58). `Canonical` and the value lists
  are provided for them.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | cronie runs sub-hourly jobs "normally" through a DST repeat, so they fire twice in the repeated hour. Should Forge model that? | No. Every form fires a repeated wall time once (D03). A deployed workflow never double-sends because of the model, and S51 documents the OS difference. |
| Q02 | `NextFireTimes` has no error return (06-contracts.md §5), so what does a nil location mean? | UTC, which is Go's meaning of a nil `Location` inside `time.Time`. Callers should use `LoadZone`, which never returns nil without an error. |
| Q03 | Should `every N` allow an N that does not divide 60 or 24? | No. Return `uneven_interval` and list the allowed values (D08). |
| Q04 | Should the errors move to `internal/apperrors/cron_errors.go`? | Resolved: yes (D07, decisions.md D16), named `ErrInvalidSchedule` / `ErrInvalidTimeZone`; `ErrorCode()` values unchanged, so S26's TS `ScheduleError`/`ZoneError` codes still match. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/cron/... ./internal/assets/...
go test -count=1 -run 'Conformance' ./internal/cron/...
make verify
```
`make test-runtime` is not affected: S26 adds the TypeScript side of the conformance check.

## 11. Research notes
- Either-day rule, 0/7 Sunday, three-letter names, and rejecting `a/n` → research.md #1 (D01, D02).
- Gap → fire right after it; repeat → fire once (cronie behaviour, applied to every form) → research.md #2 (D03, Q01).
- Explicit wall-clock resolution with `ZoneBounds`, `LoadZone` refusing `""`/`Local`, embedded tzdata → research.md #3 (D04, D06).
- See `.work/S10/research.md`.
