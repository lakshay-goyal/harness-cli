# S10 · Cron schedule: test manifest

Written by feature-tdd. Do not hand-edit. All tests are in package `cron` (internal/cron/).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R05 | TestParseRejectsBlankTooLongAndWrongFieldCount | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T02 | R06 | TestParseRejectsUnsupportedSyntaxNamingTheField | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T03 | R07 | TestParseRejectsOutOfRangeValuesAndReversedRanges | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T04 | R01, R02 | TestParseExpandsCronFieldsIntoSortedUniqueValues | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T05 | R02 | TestParseAcceptsMonthAndDayNamesInAnyCase | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T06 | R01, R10 | TestParseFoldsSundaySevenAndRecordsRestriction | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T07 | R03 | TestParseDailyAndWeekdayShorthands | internal/cron/parse_shorthand_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T08 | R04 | TestParseEveryShorthandForEveryAllowedInterval | internal/cron/parse_shorthand_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T09 | R08 | TestParseRejectsMalformedAndUnevenShorthands; TestParseUnevenIntervalReasonListsTheAllowedValues | internal/cron/parse_shorthand_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T10 | R09 | TestParseRejectsSchedulesThatCanNeverFire; TestGuardScheduleCanFireOnlyChecksWhenOnlyDayOfMonthIsRestricted | internal/cron/parse_never_fires_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T11 | R12, R13 | TestResolveWallClockHandlesNormalGapAndRepeatTimes | internal/cron/wall_clock_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T12 | R11 | TestNextFireTimesUsesHalfOpenWindowAtMinuteResolution | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T13 | R11 | TestNextFireTimesTreatsNilLocationAsUTC | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T14 | R10 | TestNextFireTimesUsesEitherDayRuleWhenBothDaysRestricted | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T15 | R12 | TestNextFireTimesShiftsGapMatchesAndFiresThemOnce | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T16 | R13 | TestNextFireTimesFiresRepeatedWallTimeOnce | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T17 | R14 | TestNextFireTimesSkipsMonthsWithoutTheDay | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T18 | R15 | TestCountFireTimesEqualsLengthOfNextFireTimes | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T19 | R16 | TestLoadZoneAcceptsIANANamesAndUTC | internal/cron/zone_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T20 | R16 | TestLoadZoneRejectsBlankLocalAndUnknownNames | internal/cron/zone_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T21 | R05, R06 | TestInvalidScheduleMessageEscapesAndShortensTheExpression | internal/cron/schedule_error_message_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T22 | R17 | TestCronConformanceFileIsConsistent | internal/cron/cron_conformance_test.go | red: compile (undefined: assets.CronConformanceJSON, Parse, ...) |
| T23 | R17 | TestCronPackagePassesEveryConformanceCase | internal/cron/cron_conformance_test.go | red: compile (undefined: assets.CronConformanceJSON, Parse, ...) |
| T24 | R05 (E02) | TestParseAcceptsExactly256BytesAndRejects257 | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T25 | R05 (E03) | TestParseCountsLengthInBytesNotCharacters | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T26 | R06 (E03) | TestParseRejectsNonASCIIFieldsAsSyntaxErrors | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T27 | R05 (E04) | TestInvalidScheduleMessageCutsAtEightyBytesWithoutSplittingCharacters | internal/cron/schedule_error_message_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T28 | R01, R06 (E05, E06) | TestParseRejectsOtherWhitespaceInsideTheExpression | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T29 | R01 (E07) | TestParseTrimsAndJoinsWordsWithSingleSpaces | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T30 | R05, R08 (E15-E17) | TestParseSendsKeywordExpressionsToTheShorthandErrors | internal/cron/parse_shorthand_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T31 | R07 (E18, E19) | TestParseStepsUseTheFieldSpan | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T32 | R01, R07 (E20) | TestParseFoldsSevenInDayOfWeekRanges | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T33 | R02, R06 (E21) | TestParseRejectsMisusedNames | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T34 | R06 (E22) | TestParseAcceptsOnlyOneOrTwoDigits | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T35 | R01 (E23) | TestParseMergesOverlappingListItems | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T36 | R10 (E24) | TestParseRestrictionFollowsTheTextNotTheValues | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T37 | R11 (E28) | TestNextFireTimesIgnoresSecondsInTheWindowBounds | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T38 | R11 (E30) | TestNextFireTimesReturnsNothingForHandBuiltSchedulesWithEmptyLists | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T39 | R11, R15 (E29, E37) | TestNextFireTimesHandlesLongWindowsAndCalendarBoundaries | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T40 | R12 (E31) | TestNextFireTimesHandlesGapShiftedInstantAtWindowEdges | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T41 | R13 (E33) | TestNextFireTimesDoesNotFireTheSecondRepeatedWallTime | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T42 | R12 (E32) | TestNextFireTimesHandlesMidnightGapAndCollapsesEqualInstants | internal/cron/fire_times_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T43 | R16 (E35) | TestLoadZoneRejectsOddNames | internal/cron/zone_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T44 | R01 (E38) | TestParseReturnsEqualValuesAndFreshSlicesOnEveryCall | internal/cron/parse_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T45 | R17 (E39) | TestCronConformanceCheckRejectsBadFiles | internal/cron/cron_conformance_test.go | red: compile (undefined: assets.CronConformanceJSON, Parse, ...) |
| T46 | R05, R16 (E42) | TestScheduleAndZoneErrorsReportExitCodeErrorCodeAndCause | internal/cron/schedule_error_message_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |
| T47 | R08 (E10) | TestParseRejectsOddIntervalNumbers | internal/cron/parse_shorthand_test.go | red: compile (undefined: Parse, Schedule, Form/Field/Kind constants, apperrors.ErrInvalidSchedule) |

`go test ./internal/cron/` fails to build, so every row is red. No row is green-before.

## Edge-case decisions (step 2)

| edge | decision |
|---|---|
| E01 | covered by T01 (tab and spaces rows) |
| E02 | new T24 (256 ok, 257 too_long); T01 covers 300 |
| E03 | new T25 (length counts bytes), T26 (non-ASCII is syntax naming the field) |
| E04 | new T27 (80 bytes no ellipsis, 81 cut, no split rune); T21 |
| E05, E06 | new T28: only space and tab separate words; newline, CR, NBSP, ideographic space give syntax on field `expression` (follows spec E20). T26 covers ESC and NUL inside a field. Decision D?? recorded in the result |
| E07 | new T29 |
| E08 | extended T07, T08 (DAILY, WEEKDAY, Every, MINUTES) |
| E09 | extended T09 |
| E10 | new T47 (field interval, kind syntax or out_of_range). Leading zero `every 05` is left unspecified and untested |
| E11 | extended T08 (singular and plural for every N) |
| E12, E13 | covered by T09 plus reason-lists-values test |
| E14 | extended T09 |
| E15, E16, E17 | new T30; T02 covers `@daily * * * *`; T01 covers `dailyx 9:00` |
| E18, E19 | new T31 |
| E20 | new T32 |
| E21 | new T33 |
| E22 | new T34 |
| E23 | new T35; T02 covers leading, trailing and comma-only lists |
| E24 | new T36; T06 |
| E25, E26, E27 | extended T10 plus a direct guard test |
| E28 | new T37; T12 |
| E29 | year-long window in new T39. A zero `from` or a far `until` is out of scope: callers pass a sane window and the spec adds no cap |
| E30 | new T38 (empty lists give an empty result, no panic). Out-of-range values in a hand-built struct are out of scope (Parse is the only builder) |
| E31 | new T40 |
| E32 | new T42 (Sao Paulo midnight gap, two matches collapse) |
| E33 | new T41 |
| E34 | covered by T23 (weekday-kolkata) and T12 (UTC); no extra row |
| E35 | extended T20, new T43. Lowercase `utc` and `local` are out of scope: results depend on the host file system |
| E36 | out of scope: the embedded tzdata import cannot be proved from a test, because Go falls back to host zoneinfo first. Checked in code review |
| E37 | no real clock is used anywhere; year and month boundaries in T39 |
| E38 | new T44 |
| E39 | new T45 (strict decode with DisallowUnknownFields; errors name the case id); T22 applies it to the real file |
| E40 | covered by T23 (instant with Equal, offset text with Format; UTC must be written `Z`) |
| E41 | covered by T22 (embedded bytes not empty) |
| E42 | new T46 |
| E43 | out of scope: S10 has no I/O, files, phase, flags or FORGE_DIR |
