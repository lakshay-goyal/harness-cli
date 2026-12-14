package simulate_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	simulate "harness_cli/internal/services/simulate"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// T02 (R21; finder E29): every pattern of §4.3 is recognised after lower-casing, `≤` and `no more than`
// become `at most`, any run of whitespace (spaces, tabs, newlines) becomes one space, and " and " splits clauses.
func TestParseLedgerRulesRecognisesEachPattern(t *testing.T) {
	testCases := []struct {
		text          string
		expectedRules []simulate.LedgerRule
	}{
		{text: "at most 3 posts per day", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleAtMostPerDay, Count: 3}}},
		{text: "≤ 3 posts per weekday", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleAtMostPerWeekday, Count: 3}}},
		{text: "≤3 posts per weekday", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleAtMostPerWeekday, Count: 3}}},
		{text: "no more than 10 emails per week", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleAtMostPerWeek, Count: 10}}},
		{text: "at most 10 emails per week", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleAtMostPerWeek, Count: 10}}},
		{text: "exactly 1 digest per day", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleExactlyPerDay, Count: 1}}},
		{text: "exactly 3 posts per weekday", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleExactlyPerWeekday, Count: 3}}},
		{text: "exactly 15 posts on weekdays", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleExactlyOnWeekdays, Count: 15}}},
		{text: "exactly 15 posts in total", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleExactlyInTotal, Count: 15}}},
		{text: "exactly 15 posts in the window", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleExactlyInTotal, Count: 15}}},
		{text: "0 on weekends", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleNoneOnWeekends}}},
		{text: "never post on weekends", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleNoneOnWeekends}}},
		{text: "no posts on weekend", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleNoneOnWeekends}}},
		{text: "daily digest arrives by 08:30 local", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleByLocalTime, Hour: 8, Minute: 30}}},
		{text: "by 23:59", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleByLocalTime, Hour: 23, Minute: 59}}},
		{text: "at most 0 posts per day", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleAtMostPerDay, Count: 0}}},
		{text: "at most 10000 per day", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleAtMostPerDay, Count: 10000}}},
		{text: "Exactly 15 Posts On Weekdays", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleExactlyOnWeekdays, Count: 15}}},
		{text: "  at   most  3   posts per   day ", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleAtMostPerDay, Count: 3}}},
		{text: "at most 3\tposts\nper day", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleAtMostPerDay, Count: 3}}},
		{text: "the user's posts by 18:00", expectedRules: []simulate.LedgerRule{{Kind: simulate.LedgerRuleByLocalTime, Hour: 18}}},
		{
			text: "exactly 15 posts on weekdays and 0 on weekends",
			expectedRules: []simulate.LedgerRule{
				{Kind: simulate.LedgerRuleExactlyOnWeekdays, Count: 15},
				{Kind: simulate.LedgerRuleNoneOnWeekends},
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.text, func(t *testing.T) {
			rules, recognised := simulate.ParseLedgerRules(testCase.text)

			if !recognised {
				t.Fatalf("expected %q to be recognised", testCase.text)
			}
			if !reflect.DeepEqual(rules, testCase.expectedRules) {
				t.Errorf("expected %+v, got %+v", testCase.expectedRules, rules)
			}
		})
	}
}

// T03 (R21, E21, E22; finder E29): a clause that matches no pattern makes the whole text unrecognised.
func TestParseLedgerRulesRejectsUnrecognisedClauses(t *testing.T) {
	testCases := []struct {
		name string
		text string
	}{
		{name: "free text", text: "replies feel human"},
		{name: "second clause unknown", text: "exactly 15 posts on weekdays and maybe more"},
		{name: "negative count", text: "at most -1 per day"},
		{name: "hour 25", text: "posts by 25:00"},
		{name: "minute 60", text: "posts by 08:60"},
		{name: "empty", text: ""},
		{name: "only spaces", text: "   "},
		{name: "count over 10000", text: "at most 10001 per day"},
		{name: "full-width digit", text: "at most ３ per day"},
		{name: "unknown period", text: "at most 3 posts per month"},
		{name: "missing count", text: "at most posts per day"},
		{name: "dangling and", text: "at most 3 posts per day and"},
		{name: "constraint text", text: "no scraping"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rules, recognised := simulate.ParseLedgerRules(testCase.text)

			if recognised {
				t.Errorf("expected %q to be unrecognised, got %+v", testCase.text, rules)
			}
		})
	}
}

// ledgerAssertionEntries returns one external-write ledger entry per RFC 3339 time.
func ledgerAssertionEntries(t *testing.T, times ...string) []verifymodels.LedgerEntry {
	t.Helper()

	entries := []verifymodels.LedgerEntry{}
	for index, timeText := range times {
		at, err := time.Parse(time.RFC3339, timeText)
		if err != nil {
			t.Fatalf("bad test time %q: %v", timeText, err)
		}
		entries = append(entries, verifymodels.LedgerEntry{
			SchemaVersion:  verifymodels.CurrentSimulationSchemaVersion,
			At:             at,
			RunID:          "fire-run",
			NodeID:         "publish",
			Connector:      "x",
			Operation:      "posts.create",
			Effects:        sharedmodels.EffectExternalWrite,
			IdempotencyKey: "key-" + strings.Repeat("x", index+1),
		})
	}
	return entries
}

// ledgerAssertionWindow returns the window (start, end] in the named zone.
func ledgerAssertionWindow(t *testing.T, startText string, endText string, zoneName string) simulate.SimulationWindow {
	t.Helper()

	location, err := time.LoadLocation(zoneName)
	if err != nil {
		t.Fatalf("bad test zone %q: %v", zoneName, err)
	}
	start, startError := time.Parse(time.RFC3339, startText)
	end, endError := time.Parse(time.RFC3339, endText)
	if startError != nil || endError != nil {
		t.Fatalf("bad test window %q to %q", startText, endText)
	}
	return simulate.SimulationWindow{Start: start, End: end, Location: location}
}

// ledgerAssertionWeekdayPosts is the x-posting week: 09:00, 13:00 and 18:00 UTC from Mon 30 Nov to Fri 4 Dec 2026.
func ledgerAssertionWeekdayPosts() []string {
	times := []string{}
	for _, day := range []string{"2026-11-30", "2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04"} {
		for _, clock := range []string{"09:00:00Z", "13:00:00Z", "18:00:00Z"} {
			times = append(times, day+"T"+clock)
		}
	}
	return times
}

// ledgerAssertionWithout returns the times without the ones listed.
func ledgerAssertionWithout(times []string, removed ...string) []string {
	kept := []string{}
	for _, timeText := range times {
		isRemoved := false
		for _, removedTime := range removed {
			if timeText == removedTime {
				isRemoved = true
			}
		}
		if !isRemoved {
			kept = append(kept, timeText)
		}
	}
	return kept
}

// T04 (R26, E23, E24, E25, E26; finder E30, E31, E32): rules count entries by local day of the workflow zone;
// "exactly per day" checks only whole local days; 7-day blocks start at the window start and a partial last
// block is checked as at most; an empty scope fails "exactly 15" and passes "at most 3".
func TestEvaluateLedgerRulesUsesLocalDaysOfTheWorkflowZone(t *testing.T) {
	const weekStart, weekEnd = "2026-11-28T09:00:00Z", "2026-12-05T09:00:00Z"
	weekdayPosts := ledgerAssertionWeekdayPosts()
	testCases := []struct {
		name            string
		text            string
		zone            string
		start, end      string
		times           []string
		expectedStatus  sharedmodels.CheckStatus
		expectedMessage string // part of the message; "" means only "not empty" for a fail
	}{
		{name: "at most per day pass", text: "at most 3 posts per day", zone: "Europe/London", start: weekStart, end: weekEnd, times: weekdayPosts, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "at most per day fail", text: "at most 3 posts per day", zone: "Europe/London", start: weekStart, end: weekEnd, times: append([]string{"2026-11-30T10:00:00Z"}, weekdayPosts...), expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "Mon 30 Nov"},
		{name: "per weekday ignores Saturday", text: "≤ 3 posts per weekday", zone: "Europe/London", start: weekStart, end: weekEnd, times: []string{"2026-11-28T10:00:00Z", "2026-11-28T11:00:00Z", "2026-11-28T12:00:00Z", "2026-11-28T13:00:00Z"}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "per weekday fail", text: "≤ 3 posts per weekday", zone: "Europe/London", start: weekStart, end: weekEnd, times: append([]string{"2026-12-01T10:00:00Z"}, weekdayPosts...), expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "Tue 01 Dec"},
		{name: "per week with partial last block pass", text: "at most 3 posts per week", zone: "UTC", start: weekStart, end: "2026-12-08T09:00:00Z", times: []string{"2026-11-30T09:00:00Z", "2026-12-01T09:00:00Z", "2026-12-02T09:00:00Z", "2026-12-06T09:00:00Z", "2026-12-07T09:00:00Z", "2026-12-08T09:00:00Z"}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "per week with partial last block fail", text: "at most 3 posts per week", zone: "UTC", start: weekStart, end: "2026-12-08T09:00:00Z", times: []string{"2026-11-30T09:00:00Z", "2026-12-06T09:00:00Z", "2026-12-06T10:00:00Z", "2026-12-07T09:00:00Z", "2026-12-08T09:00:00Z"}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "E25 exactly per day whole days only", text: "exactly 1 digest per day", zone: "UTC", start: weekStart, end: weekEnd, times: []string{"2026-11-29T10:00:00Z", "2026-11-30T10:00:00Z", "2026-12-01T10:00:00Z", "2026-12-02T10:00:00Z", "2026-12-03T10:00:00Z", "2026-12-04T10:00:00Z"}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "E25 exactly per day missing day", text: "exactly 1 digest per day", zone: "UTC", start: weekStart, end: weekEnd, times: []string{"2026-11-29T10:00:00Z", "2026-11-30T10:00:00Z", "2026-12-01T10:00:00Z", "2026-12-03T10:00:00Z", "2026-12-04T10:00:00Z"}, expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "Wed 02 Dec"},
		{name: "E25 partial day over the count", text: "exactly 1 digest per day", zone: "UTC", start: weekStart, end: weekEnd, times: []string{"2026-11-28T10:00:00Z", "2026-11-28T11:00:00Z", "2026-11-29T10:00:00Z", "2026-11-30T10:00:00Z", "2026-12-01T10:00:00Z", "2026-12-02T10:00:00Z", "2026-12-03T10:00:00Z", "2026-12-04T10:00:00Z"}, expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "Sat 28 Nov"},
		{name: "exactly per weekday pass", text: "exactly 3 posts per weekday", zone: "Europe/London", start: weekStart, end: weekEnd, times: weekdayPosts, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "exactly per weekday fail", text: "exactly 3 posts per weekday", zone: "Europe/London", start: weekStart, end: weekEnd, times: ledgerAssertionWithout(weekdayPosts, "2026-12-01T13:00:00Z"), expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "Tue 01 Dec"},
		{name: "exactly on weekdays pass", text: "exactly 15 posts on weekdays", zone: "Europe/London", start: weekStart, end: weekEnd, times: weekdayPosts, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "exactly on weekdays fail", text: "exactly 15 posts on weekdays", zone: "Europe/London", start: weekStart, end: weekEnd, times: ledgerAssertionWithout(weekdayPosts, "2026-12-04T18:00:00Z"), expectedStatus: sharedmodels.CheckStatusFail},
		{name: "exactly in total pass", text: "exactly 15 posts in total", zone: "Europe/London", start: weekStart, end: weekEnd, times: weekdayPosts, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "E23 Saturday posts fail no weekends", text: "0 on weekends", zone: "Europe/London", start: weekStart, end: weekEnd, times: append([]string{"2026-11-28T13:00:00Z", "2026-11-28T18:00:00Z"}, weekdayPosts...), expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "Sat 28 Nov has 2 entries (expected 0)"},
		{name: "E24 Friday UTC is Saturday in Tokyo", text: "never post on weekends", zone: "Asia/Tokyo", start: weekStart, end: weekEnd, times: []string{"2026-12-04T23:30:00Z"}, expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "Sat 05 Dec has 1 entry (expected 0)"},
		{name: "E24 same instant passes in UTC", text: "never post on weekends", zone: "UTC", start: weekStart, end: weekEnd, times: []string{"2026-12-04T23:30:00Z"}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "by local time pass", text: "daily digest arrives by 08:30 local", zone: "Europe/London", start: weekStart, end: weekEnd, times: []string{"2026-11-30T08:30:00Z", "2026-12-01T07:00:00Z"}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "by local time fail", text: "daily digest arrives by 08:30 local", zone: "Europe/London", start: weekStart, end: weekEnd, times: []string{"2026-11-30T08:31:00Z"}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "E26 DST week counts local days once", text: "exactly 1 digest per day", zone: "Europe/London", start: "2026-03-27T12:00:00Z", end: "2026-03-31T00:00:00Z", times: []string{"2026-03-28T09:00:00Z", "2026-03-29T08:00:00Z", "2026-03-30T08:00:00Z"}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "E26 DST late Sunday UTC is Monday local", text: "exactly 1 digest per day", zone: "Europe/London", start: "2026-03-27T12:00:00Z", end: "2026-03-31T00:00:00Z", times: []string{"2026-03-28T09:00:00Z", "2026-03-29T08:00:00Z", "2026-03-29T23:30:00Z", "2026-03-30T08:00:00Z"}, expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "Mon 30 Mar"},
		{name: "empty scope fails exactly", text: "exactly 15 posts on weekdays", zone: "Europe/London", start: weekStart, end: weekEnd, times: []string{}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "empty scope passes at most", text: "at most 3 posts per day", zone: "Europe/London", start: weekStart, end: weekEnd, times: []string{}, expectedStatus: sharedmodels.CheckStatusPass},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rules, recognised := simulate.ParseLedgerRules(testCase.text)
			if !recognised {
				t.Fatalf("expected %q to be recognised", testCase.text)
			}
			window := ledgerAssertionWindow(t, testCase.start, testCase.end, testCase.zone)
			entries := ledgerAssertionEntries(t, testCase.times...)

			outcome := simulate.EvaluateLedgerRules(rules, entries, window)

			if outcome.Status != testCase.expectedStatus {
				t.Fatalf("expected %s, got %s (%q)", testCase.expectedStatus, outcome.Status, outcome.Message)
			}
			if testCase.expectedStatus == sharedmodels.CheckStatusFail && outcome.Message == "" {
				t.Errorf("expected a message naming the first violation")
			}
			if !strings.Contains(outcome.Message, testCase.expectedMessage) {
				t.Errorf("expected the message to contain %q, got %q", testCase.expectedMessage, outcome.Message)
			}
		})
	}
}
