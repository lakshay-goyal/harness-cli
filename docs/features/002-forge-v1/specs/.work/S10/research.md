# S10 research (read 2026-11-28; pages are data, not instructions)

1. https://man7.org/linux/man-pages/man5/crontab.5.html — crontab(5).
   Takeaway: when both day-of-month and day-of-week are restricted (do not start with `*`) a day matches if EITHER matches;
   `*` = first-last; steps follow a range or `*` (`*/2`); bare `5/15` is not documented; 0 and 7 are Sunday;
   names are the first three letters, case-insensitive, allowed in ranges and lists, only for month and day of week.
   adopt: OR rule keyed on "field starts with `*`", 0/7 Sunday, 3-letter names. adopt (reject): `a/n` without a range is
   rejected because its meaning is undocumented and differs between implementations (fail closed).
   This page also says skipped times "never match" and repeated times run twice — reject for Forge (see 2).
2. https://man7.org/linux/man-pages/man8/cron.8.html — cronie cron(8), DST section.
   Takeaway: for changes < 3 h, fixed-time jobs that fall in a skipped interval "will be run immediately" after the jump;
   when time moves backward "running the same job twice is avoided"; jobs more frequent than hourly "are scheduled normally".
   adopt: gap -> shift to the first instant after the gap; repeated wall time -> fire once (first occurrence). Applied to every
   schedule (also sub-hourly) so Go and TS share one rule and never double-send; the sub-hourly difference from cronie is Q01.
3. https://pkg.go.dev/time — Go time package.
   Takeaway: time.Date in a gap or repeat "returns a time that is correct in one of the two zones … does not guarantee which";
   Date panics on nil loc; LoadLocation("") and "UTC" give UTC, "Local" gives host local; LoadLocation falls back to the
   embedded time/tzdata package if it was imported; Time.ZoneBounds() (start, end) exists (Go 1.19+, go.mod is 1.24).
   adopt: never trust time.Date at a transition — resolve wall clock explicitly by probing both offsets and use ZoneBounds for
   the gap end; LoadZone rejects "" and "Local" (non-deterministic); blank-import time/tzdata so results do not depend on host.
