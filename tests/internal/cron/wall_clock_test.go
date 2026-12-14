package cron_test

import (
	"testing"
	"time"

	cron "harness_cli/internal/cron"
)

// mustParseTime reads an RFC 3339 time or fails the test.
func mustParseTime(t *testing.T, text string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t.Fatalf("bad test time %q: %v", text, err)
	}
	return parsed
}

// mustLoadZone loads a zone with LoadZone or fails the test.
func mustLoadZone(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := cron.LoadZone(name)
	if err != nil {
		t.Fatalf("LoadZone(%q) failed: %v", name, err)
	}
	return location
}

// T11
func TestResolveWallClockHandlesNormalGapAndRepeatTimes(t *testing.T) {
	testCases := []struct {
		name     string
		zone     string
		year     int
		month    time.Month
		day      int
		hour     int
		minute   int
		wantTime string
	}{
		{"utc normal time", "UTC", 2026, time.December, 1, 9, 5, "2026-12-01T09:05:00Z"},
		{"new york normal summer time", "America/New_York", 2026, time.July, 1, 12, 0, "2026-07-01T12:00:00-04:00"},
		{"new york gap moves to 03:00", "America/New_York", 2026, time.March, 8, 2, 30, "2026-03-08T03:00:00-04:00"},
		{"new york repeat uses the earlier instant", "America/New_York", 2026, time.November, 1, 1, 30, "2026-11-01T01:30:00-04:00"},
		{"berlin gap", "Europe/Berlin", 2026, time.March, 29, 2, 30, "2026-03-29T03:00:00+02:00"},
		{"lord howe half hour gap", "Australia/Lord_Howe", 2026, time.October, 4, 2, 15, "2026-10-04T02:30:00+11:00"},
		{"lord howe half hour repeat", "Australia/Lord_Howe", 2026, time.April, 5, 1, 45, "2026-04-05T01:45:00+11:00"},
		{"auckland gap moves to 03:00", "Pacific/Auckland", 2026, time.September, 27, 2, 30, "2026-09-27T03:00:00+13:00"},
		{"auckland repeat uses the earlier instant", "Pacific/Auckland", 2026, time.April, 5, 2, 30, "2026-04-05T02:30:00+13:00"},
		{"chatham gap moves to 03:45", "Pacific/Chatham", 2026, time.September, 27, 2, 50, "2026-09-27T03:45:00+13:45"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			location := mustLoadZone(t, testCase.zone)

			got := cron.ResolveWallClock(testCase.year, testCase.month, testCase.day, testCase.hour, testCase.minute, location)

			want := mustParseTime(t, testCase.wantTime)
			if !got.Equal(want) {
				t.Errorf("expected %s, got %s", want, got)
			}
		})
	}
}
