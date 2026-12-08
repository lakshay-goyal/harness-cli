# S10 cases

Expected values below were computed on 2026-11-28 with a throw-away prototype of the algorithm in the spec
(scratchpad, not repo code) using Go 1.24 + time/tzdata.

## EARS (become spec R01–R16)
- 5-field cron parse: values, `*`, ranges, `*/n`, `a-b/n`, lists, 3-letter names (month, dow), 0/7 Sunday, case-insensitive.
- Shorthands: `daily H:MM|HH:MM`, `weekday HH:MM` (Mon–Fri), `every N minute(s)|hour(s)`; N divides 60 / 24.
- Errors: empty, too long (>256), wrong field count, syntax (bad char, `a/n`, step 0, empty list item, sign, 3+ digits,
  unknown name, `@macro`, `L W # ?`), out of range, reversed range, never fires (`0 0 30 2 *`), uneven interval.
  All are `*cron.ScheduleError{Expression, Field, Kind, Reason}` → exit 2, error code `invalid_schedule`.
- Day rule: both restricted (no leading `*`) → OR; otherwise AND (crontab(5)).
- Window (from, until]; minute resolution; ascending; no duplicates; results in location.
- Gap → shift to gap end, collapse duplicates; repeat → fire once at earlier instant (cron(8) cronie, adopted for all forms).
- Month/leap edges: day 31 only in 31-day months; 29 Feb only in leap years (2100 not leap).
- CountFireTimes == len(NextFireTimes).
- nil location → UTC; until ≤ from → empty; zero Schedule → empty.
- LoadZone: "" and "Local" rejected, unknown rejected (`*cron.ZoneError`, exit 2, `invalid_time_zone`); tzdata embedded.
- Conformance JSON (schema_version 1, rules, parse_cases, fire_cases) embedded as assets.CronConformanceJSON; Go passes every case.

## Edge cases (edge-case-finder checklist: empty/blank, boundaries, invalid format, duplicates, ordering, time/zone,
## large input, untrusted text, determinism)
- blank / whitespace only → empty; 300-char expression → too_long, message does not echo it all.
- `60 * * * *` out_of_range minute; `* 24 * * *` hour; `* * 0 * *` dom; `* * * 13 *` month; `* * * * 8` dow.
- `5-1 * * * *` reversed; `FRI-MON` reversed; `*/0` syntax; `*/61` out_of_range (step > span 60); `5/15` syntax.
- `1,,2`, `1,` syntax; `+5` syntax; `005` syntax; `MONDAY` syntax; `@daily` syntax; `0 0 L * *` syntax; 6 fields field_count.
- `1,1,1 * * * *` → Minutes [1] (dedup, sorted). `0 9 * * 7` → DaysOfWeek [0]. `0 9 * * 0-7` → all 7 days.
- `30 4 1,15 * 5` Dec 2026 UTC → 1,4,11,15,18,25 (OR rule).
- `0 0 31 * *` 2026 UTC → 7 times (Jan Mar May Jul Aug Oct Dec).
- `0 12 29 2 *` 2026–2033 → 2028, 2032; 2096–2105 → 2096, 2104 (2100 skipped).
- `0 0 30 2 *` never_fires; `0 0 31 4,6,9,11 *` never_fires; `0 0 31 2 1` OK (OR with Monday).
- NY gap `30 2 * * *` 03-07..03-10 → 03-07T02:30-05:00, 03-08T03:00-04:00, 03-09T02:30-04:00.
- NY repeat `30 1 * * *` 10-31..11-03 → 10-31T01:30-04:00, 11-01T01:30-04:00, 11-02T01:30-05:00.
- NY gap `*/15` (01:00-05:00, 04:00-04:00] → 01:15 01:30 01:45 (-05) 03:00 03:15 03:30 03:45 04:00 (-04) = 8.
- NY repeat `*/15` (00:30-04:00, 02:30-05:00] → 00:45 01:00 01:15 01:30 01:45 (-04) 02:00 02:15 02:30 (-05) = 8.
- Berlin gap `30 2 * * *` (03-28T12:00+01, 03-30T12:00+02] → 03-29T03:00+02:00, 03-30T02:30+02:00.
- Lord Howe 30-min gap `15 2 * * *` (10-03T12:00+10:30, 10-05T12:00+11:00] → 10-04T02:30+11:00, 10-05T02:15+11:00.
- Lord Howe 30-min repeat `45 1 * * *` (04-04T12:00+11:00, 04-06T12:00+10:30] → 04-05T01:45+11:00, 04-06T01:45+10:30.
- Apia skipped day `daily 09:00` (2011-12-29T00:00-10:00, 2012-01-01T00:00+14:00] → 12-29T09:00-10:00, 12-31T00:00+14:00, 12-31T09:00+14:00.
- PRD `0 9,13,18 * * 1-5` NY (2026-11-28T09:00Z, 2026-12-05T09:00Z] → 15; 30 days → 60.
- `weekday 08:00` Asia/Kolkata (2026-11-28T09:00Z, 2026-12-05T09:00Z] → 11-30..12-04 08:00+05:30 = 5.
- `every 5 minutes` NY (10-15T00:00-04, 11-14T00:00-05] → 8640 (repeat hour once); (02-25T00:00-05, 03-27T00:00-04] → 8628; UTC 30 d → 8640.
- `every 6 hours` NY (03-07T23:00-05, 03-09T00:00-04] → 03-08 00:00-05, 06:00-04, 12:00-04, 18:00-04, 03-09 00:00-04 = 5.
- boundary `daily 09:00` UTC (11-28T09:00Z, 11-30T09:00Z] → 11-29, 11-30 (from excluded, until included).
- from with seconds 08:59:30 → 09:00 included.
- until == from, until < from → 0. nil location → same as UTC. zero Schedule{} → 0.
- Error text uses %q so control characters in untrusted expressions are escaped.

## Test plan order
parse errors table → parse cron fields → names/sunday → shorthands → never fires → resolveWallClock (gap/repeat/normal)
→ NextFireTimes windows → DST → month/leap → Count == len → nil loc/empty → LoadZone → conformance file consistency → Go
passes every conformance case.

## Open questions
- Q01 sub-hourly in repeated hour: cronie runs them by real time (twice); we fire once → default fire once (never double-send).
- Q02 nil location: no error return in the contract → default UTC (Go's convention for a nil Location inside time.Time).
- Q03 every-N divisibility: N must divide 60 / 24 → default reject others as uneven_interval (cron `*/7` is not every 7).
- Q04 errors live in internal/cron, not apperrors (Owns) → default keep; callers wrap into their domain error.
