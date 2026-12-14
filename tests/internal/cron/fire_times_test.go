package cron_test

import (
	"testing"
	"time"

	cron "harness_cli/internal/cron"
	"harness_cli/internal/types"
)

// mustParseSchedule parses an expression or fails the test.
func mustParseSchedule(t *testing.T, expression string) types.Schedule {
	t.Helper()
	schedule, err := cron.Parse(expression)
	if err != nil {
		t.Fatalf("Parse(%q) failed: %v", expression, err)
	}
	return schedule
}

// formatTimes prints each time with its own offset, so the test sees the zone the time is expressed in.
func formatTimes(times []time.Time) []string {
	texts := []string{}
	for _, fireTime := range times {
		texts = append(texts, fireTime.Format(time.RFC3339))
	}
	return texts
}

// requireFireTimes fails the test when the times are not exactly the wanted RFC 3339 texts.
func requireFireTimes(t *testing.T, got []time.Time, want []string) {
	t.Helper()
	gotTexts := formatTimes(got)
	if len(gotTexts) != len(want) {
		t.Fatalf("expected %d fire times %v, got %d: %v", len(want), want, len(gotTexts), gotTexts)
	}
	for index := range want {
		if gotTexts[index] != want[index] {
			t.Errorf("fire time %d: expected %s, got %s", index, want[index], gotTexts[index])
		}
	}
}

// fireWindowCase is one schedule, zone and window with the exact wanted fire times.
type fireWindowCase struct {
	name       string
	expression string
	zone       string
	from       string
	until      string
	want       []string
}

// runFireWindowCases checks NextFireTimes and CountFireTimes for each case.
func runFireWindowCases(t *testing.T, testCases []fireWindowCase) {
	t.Helper()
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule := mustParseSchedule(t, testCase.expression)
			location := mustLoadZone(t, testCase.zone)
			from := mustParseTime(t, testCase.from)
			until := mustParseTime(t, testCase.until)

			got := cron.NextFireTimes(schedule, location, from, until)

			requireFireTimes(t, got, testCase.want)
			if cron.CountFireTimes(schedule, location, from, until) != len(testCase.want) {
				t.Errorf("expected CountFireTimes to be %d", len(testCase.want))
			}
		})
	}
}

// T12
func TestNextFireTimesUsesHalfOpenWindowAtMinuteResolution(t *testing.T) {
	runFireWindowCases(t, []fireWindowCase{
		{
			"from is excluded and until is included", "daily 09:00", "UTC",
			"2026-11-28T09:00:00Z", "2026-11-30T09:00:00Z",
			[]string{"2026-11-29T09:00:00Z", "2026-11-30T09:00:00Z"},
		},
		{
			"from half a minute before the fire time", "daily 09:00", "UTC",
			"2026-11-28T08:59:30Z", "2026-11-28T12:00:00Z",
			[]string{"2026-11-28T09:00:00Z"},
		},
		{"until equals from", "daily 09:00", "UTC", "2026-11-28T09:00:00Z", "2026-11-28T09:00:00Z", []string{}},
		{"until before from", "daily 09:00", "UTC", "2026-11-30T09:00:00Z", "2026-11-28T09:00:00Z", []string{}},
		{
			"from and until given in another zone", "daily 09:00", "UTC",
			"2026-11-28T18:00:00+09:00", "2026-11-30T18:00:00+09:00",
			[]string{"2026-11-29T09:00:00Z", "2026-11-30T09:00:00Z"},
		},
	})

	schedule := types.Schedule{}
	from := mustParseTime(t, "2026-11-28T00:00:00Z")
	until := mustParseTime(t, "2026-11-30T00:00:00Z")
	if got := cron.NextFireTimes(schedule, time.UTC, from, until); len(got) != 0 {
		t.Errorf("expected no fire times for the zero Schedule, got %v", formatTimes(got))
	}
	if cron.CountFireTimes(schedule, time.UTC, from, until) != 0 {
		t.Error("expected CountFireTimes to be 0 for the zero Schedule")
	}
}

// T13
func TestNextFireTimesTreatsNilLocationAsUTC(t *testing.T) {
	schedule := mustParseSchedule(t, "daily 09:00")
	from := mustParseTime(t, "2026-11-28T09:00:00+05:30")
	until := mustParseTime(t, "2026-12-01T09:00:00+05:30")

	withNil := cron.NextFireTimes(schedule, nil, from, until)
	withUTC := cron.NextFireTimes(schedule, time.UTC, from, until)

	if len(withUTC) == 0 {
		t.Fatal("expected some fire times")
	}
	requireFireTimes(t, withNil, formatTimes(withUTC))
}

// T14
func TestNextFireTimesUsesEitherDayRuleWhenBothDaysRestricted(t *testing.T) {
	runFireWindowCases(t, []fireWindowCase{
		{
			"both restricted means either day matches", "30 4 1,15 * 5", "UTC",
			"2026-12-01T00:00:00Z", "2027-01-01T00:00:00Z",
			[]string{
				"2026-12-01T04:30:00Z", "2026-12-04T04:30:00Z", "2026-12-11T04:30:00Z",
				"2026-12-15T04:30:00Z", "2026-12-18T04:30:00Z", "2026-12-25T04:30:00Z",
			},
		},
		{
			"day of month star step with a weekday means both", "0 12 */2 * 1", "UTC",
			"2026-12-01T00:00:00Z", "2027-01-01T00:00:00Z",
			[]string{"2026-12-07T12:00:00Z", "2026-12-21T12:00:00Z"},
		},
		{
			"restricted day of month with star step weekday means both", "0 12 1 * */2", "UTC",
			"2026-12-01T00:00:00Z", "2026-12-31T00:00:00Z",
			[]string{"2026-12-01T12:00:00Z"},
		},
	})
}

// T15
func TestNextFireTimesShiftsGapMatchesAndFiresThemOnce(t *testing.T) {
	runFireWindowCases(t, []fireWindowCase{
		{
			"new york gap fixed time", "30 2 * * *", "America/New_York",
			"2026-03-07T00:00:00-05:00", "2026-03-10T00:00:00-04:00",
			[]string{"2026-03-07T02:30:00-05:00", "2026-03-08T03:00:00-04:00", "2026-03-09T02:30:00-04:00"},
		},
		{
			"new york gap quarter hour", "*/15 * * * *", "America/New_York",
			"2026-03-08T01:00:00-05:00", "2026-03-08T04:00:00-04:00",
			[]string{
				"2026-03-08T01:15:00-05:00", "2026-03-08T01:30:00-05:00", "2026-03-08T01:45:00-05:00",
				"2026-03-08T03:00:00-04:00", "2026-03-08T03:15:00-04:00", "2026-03-08T03:30:00-04:00",
				"2026-03-08T03:45:00-04:00", "2026-03-08T04:00:00-04:00",
			},
		},
		{
			"berlin gap", "30 2 * * *", "Europe/Berlin",
			"2026-03-28T12:00:00+01:00", "2026-03-30T12:00:00+02:00",
			[]string{"2026-03-29T03:00:00+02:00", "2026-03-30T02:30:00+02:00"},
		},
		{
			"lord howe half hour gap", "15 2 * * *", "Australia/Lord_Howe",
			"2026-10-03T12:00:00+10:30", "2026-10-05T12:00:00+11:00",
			[]string{"2026-10-04T02:30:00+11:00", "2026-10-05T02:15:00+11:00"},
		},
		{
			"apia skipped day", "daily 09:00", "Pacific/Apia",
			"2011-12-29T00:00:00-10:00", "2012-01-01T00:00:00+14:00",
			[]string{"2011-12-29T09:00:00-10:00", "2011-12-31T00:00:00+14:00", "2011-12-31T09:00:00+14:00"},
		},
		{
			"every six hours across the gap", "every 6 hours", "America/New_York",
			"2026-03-07T23:00:00-05:00", "2026-03-09T00:00:00-04:00",
			[]string{
				"2026-03-08T00:00:00-05:00", "2026-03-08T06:00:00-04:00", "2026-03-08T12:00:00-04:00",
				"2026-03-08T18:00:00-04:00", "2026-03-09T00:00:00-04:00",
			},
		},
	})
}

// T16
func TestNextFireTimesFiresRepeatedWallTimeOnce(t *testing.T) {
	runFireWindowCases(t, []fireWindowCase{
		{
			"new york repeat fixed time", "30 1 * * *", "America/New_York",
			"2026-10-31T00:00:00-04:00", "2026-11-03T00:00:00-05:00",
			[]string{"2026-10-31T01:30:00-04:00", "2026-11-01T01:30:00-04:00", "2026-11-02T01:30:00-05:00"},
		},
		{
			"new york repeat quarter hour", "*/15 * * * *", "America/New_York",
			"2026-11-01T00:30:00-04:00", "2026-11-01T02:30:00-05:00",
			[]string{
				"2026-11-01T00:45:00-04:00", "2026-11-01T01:00:00-04:00", "2026-11-01T01:15:00-04:00",
				"2026-11-01T01:30:00-04:00", "2026-11-01T01:45:00-04:00", "2026-11-01T02:00:00-05:00",
				"2026-11-01T02:15:00-05:00", "2026-11-01T02:30:00-05:00",
			},
		},
		{
			"lord howe repeat", "45 1 * * *", "Australia/Lord_Howe",
			"2026-04-04T12:00:00+11:00", "2026-04-06T12:00:00+10:30",
			[]string{"2026-04-05T01:45:00+11:00", "2026-04-06T01:45:00+10:30"},
		},
	})
}

// T17
func TestNextFireTimesSkipsMonthsWithoutTheDay(t *testing.T) {
	runFireWindowCases(t, []fireWindowCase{
		{
			"day 31", "0 0 31 * *", "UTC",
			"2026-01-01T00:00:00Z", "2027-01-01T00:00:00Z",
			[]string{
				"2026-01-31T00:00:00Z", "2026-03-31T00:00:00Z", "2026-05-31T00:00:00Z", "2026-07-31T00:00:00Z",
				"2026-08-31T00:00:00Z", "2026-10-31T00:00:00Z", "2026-12-31T00:00:00Z",
			},
		},
		{
			"leap day", "0 12 29 2 *", "UTC",
			"2026-01-01T00:00:00Z", "2033-01-01T00:00:00Z",
			[]string{"2028-02-29T12:00:00Z", "2032-02-29T12:00:00Z"},
		},
		{
			"leap day skips the year 2100", "0 12 29 2 *", "UTC",
			"2096-01-01T00:00:00Z", "2105-01-01T00:00:00Z",
			[]string{"2096-02-29T12:00:00Z", "2104-02-29T12:00:00Z"},
		},
	})
}

// T18
func TestCountFireTimesEqualsLengthOfNextFireTimes(t *testing.T) {
	testCases := []struct {
		name       string
		expression string
		from       string
		until      string
		wantCount  int
	}{
		{"PRD trigger over a week", "0 9,13,18 * * 1-5", "2026-11-28T09:00:00Z", "2026-12-05T09:00:00Z", 15},
		{"PRD trigger over 30 days", "0 9,13,18 * * 1-5", "2026-11-28T09:00:00Z", "2026-12-28T09:00:00Z", 60},
		{"every 5 minutes across the fall change", "every 5 minutes", "2026-10-15T00:00:00-04:00", "2026-11-14T00:00:00-05:00", 8640},
		{"every 5 minutes across the spring change", "every 5 minutes", "2026-02-25T00:00:00-05:00", "2026-03-27T00:00:00-04:00", 8628},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule := mustParseSchedule(t, testCase.expression)
			location := mustLoadZone(t, "America/New_York")
			from := mustParseTime(t, testCase.from)
			until := mustParseTime(t, testCase.until)

			count := cron.CountFireTimes(schedule, location, from, until)
			fireTimes := cron.NextFireTimes(schedule, location, from, until)

			if count != testCase.wantCount {
				t.Errorf("expected count %d, got %d", testCase.wantCount, count)
			}
			if count != len(fireTimes) {
				t.Errorf("expected count %d to equal %d fire times", count, len(fireTimes))
			}
		})
	}
}

// T37 (edge case E28: seconds and fractions in the window)
func TestNextFireTimesIgnoresSecondsInTheWindowBounds(t *testing.T) {
	runFireWindowCases(t, []fireWindowCase{
		{
			"from a little after the fire time", "daily 09:00", "UTC",
			"2026-11-28T09:00:00.5Z", "2026-11-29T08:00:00Z",
			[]string{},
		},
		{
			"until a little after the fire time", "daily 09:00", "UTC",
			"2026-11-27T12:00:00Z", "2026-11-28T09:00:30Z",
			[]string{"2026-11-28T09:00:00Z"},
		},
	})
}

// T38 (edge case E30: a hand-built schedule with an empty list gives nothing and does not panic)
func TestNextFireTimesReturnsNothingForHandBuiltSchedulesWithEmptyLists(t *testing.T) {
	full := types.Schedule{
		Minutes: []int{0}, Hours: []int{9}, DaysOfMonth: integersBetween(1, 31),
		Months: integersBetween(1, 12), DaysOfWeek: integersBetween(0, 6),
	}
	noHours := full
	noHours.Hours = nil
	noDaysOfMonth := full
	noDaysOfMonth.DaysOfMonth = nil
	noMonths := full
	noMonths.Months = nil
	noDaysOfWeek := full
	noDaysOfWeek.DaysOfWeek = nil
	testCases := []struct {
		name     string
		schedule types.Schedule
	}{
		{"no hours", noHours},
		{"no days of month", noDaysOfMonth},
		{"no months", noMonths},
		{"no days of week", noDaysOfWeek},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			from := mustParseTime(t, "2026-11-28T00:00:00Z")
			until := mustParseTime(t, "2026-12-28T00:00:00Z")

			got := cron.NextFireTimes(testCase.schedule, time.UTC, from, until)

			if len(got) != 0 {
				t.Errorf("expected no fire times, got %v", formatTimes(got))
			}
		})
	}
}

// T39 (edge cases E29, E37: a long window and the year and month boundaries)
func TestNextFireTimesHandlesLongWindowsAndCalendarBoundaries(t *testing.T) {
	everyMinute := mustParseSchedule(t, "* * * * *")
	yearStart := mustParseTime(t, "2026-01-01T00:00:00Z")
	yearEnd := mustParseTime(t, "2027-01-01T00:00:00Z")
	if count := cron.CountFireTimes(everyMinute, time.UTC, yearStart, yearEnd); count != 525600 {
		t.Errorf("expected 525600 fire times in a year, got %d", count)
	}

	runFireWindowCases(t, []fireWindowCase{
		{
			"year boundary", "0 0 1 1 *", "UTC",
			"2026-12-31T23:59:59Z", "2027-01-01T00:00:00Z",
			[]string{"2027-01-01T00:00:00Z"},
		},
		{
			"leap year month boundary", "0 0 * * *", "UTC",
			"2028-02-28T12:00:00Z", "2028-03-02T00:00:00Z",
			[]string{"2028-02-29T00:00:00Z", "2028-03-01T00:00:00Z", "2028-03-02T00:00:00Z"},
		},
	})
}

// T40 (edge case E31: a gap-shifted instant right at the window edges)
func TestNextFireTimesHandlesGapShiftedInstantAtWindowEdges(t *testing.T) {
	runFireWindowCases(t, []fireWindowCase{
		{
			"until is exactly the shifted instant", "30 2 * * *", "America/New_York",
			"2026-03-08T01:59:00-05:00", "2026-03-08T03:00:00-04:00",
			[]string{"2026-03-08T03:00:00-04:00"},
		},
		{
			"from is exactly the shifted instant", "30 2 * * *", "America/New_York",
			"2026-03-08T03:00:00-04:00", "2026-03-09T03:00:00-04:00",
			[]string{"2026-03-09T02:30:00-04:00"},
		},
	})
}

// T41 (edge case E33: the second pass of a repeated wall time at the window bounds)
func TestNextFireTimesDoesNotFireTheSecondRepeatedWallTime(t *testing.T) {
	runFireWindowCases(t, []fireWindowCase{
		{
			"from is the earlier 01:30", "30 1 * * *", "America/New_York",
			"2026-11-01T01:30:00-04:00", "2026-11-01T23:00:00-05:00",
			[]string{},
		},
		{
			"until is the later 01:30", "30 1 * * *", "America/New_York",
			"2026-11-01T01:29:00-04:00", "2026-11-01T01:30:00-05:00",
			[]string{"2026-11-01T01:30:00-04:00"},
		},
	})
}

// T42 (edge case E32: a gap at midnight, and two matches moving to one instant)
func TestNextFireTimesHandlesMidnightGapAndCollapsesEqualInstants(t *testing.T) {
	runFireWindowCases(t, []fireWindowCase{
		{
			"sao paulo midnight gap", "30 0 * * *", "America/Sao_Paulo",
			"2018-11-03T12:00:00-03:00", "2018-11-05T12:00:00-02:00",
			[]string{"2018-11-04T01:00:00-02:00", "2018-11-05T00:30:00-02:00"},
		},
		{
			"two matches move to the same instant", "0,30 0 * * *", "America/Sao_Paulo",
			"2018-11-03T12:00:00-03:00", "2018-11-05T12:00:00-02:00",
			[]string{"2018-11-04T01:00:00-02:00", "2018-11-05T00:00:00-02:00", "2018-11-05T00:30:00-02:00"},
		},
	})
}
