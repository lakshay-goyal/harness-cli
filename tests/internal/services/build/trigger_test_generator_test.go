package build_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/cron"
	"harness_cli/internal/models/designmodels"
)

// testGenerationTriggerPlan builds the plan of a trigger node "start" in a spec with this workflow trigger.
func testGenerationTriggerPlan(t *testing.T, trigger designmodels.SpecTrigger) (types.NodeTestPlan, []types.FixtureStub) {
	t.Helper()

	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{{ID: "start", Kind: designmodels.NodeKindTrigger}}, nil)
	spec.Trigger = trigger
	return testGenerationGeneratorFor(t, designmodels.NodeKindTrigger).BuildPlan(spec.Nodes[0], spec)
}

// testGenerationWindowSummary is the label, from and until of one window.
type testGenerationWindowSummary struct {
	Label string
	From  string
	Until string
}

// testGenerationSummarizeWindows returns the label, from and until of every window, in order.
func testGenerationSummarizeWindows(windows []types.PlanWindow) []testGenerationWindowSummary {
	summaries := []testGenerationWindowSummary{}
	for _, window := range windows {
		summaries = append(summaries, testGenerationWindowSummary{Label: window.Label, From: window.From, Until: window.Until})
	}
	return summaries
}

// testGenerationExpectWindowsMatchCron checks every window's count and first instants against internal/cron (D10).
func testGenerationExpectWindowsMatchCron(t *testing.T, expression string, zone string, windows []types.PlanWindow) {
	t.Helper()

	schedule, err := cron.Parse(expression)
	if err != nil {
		t.Fatalf("could not parse %q: %v", expression, err)
	}
	location, err := cron.LoadZone(zone)
	if err != nil {
		t.Fatalf("could not load %q: %v", zone, err)
	}
	for _, window := range windows {
		from, fromError := time.Parse(time.RFC3339, window.From)
		until, untilError := time.Parse(time.RFC3339, window.Until)
		if fromError != nil || untilError != nil {
			t.Fatalf("window %q: expected RFC 3339 from and until, got %q and %q", window.Label, window.From, window.Until)
		}
		if count := cron.CountFireTimes(schedule, location, from, until); window.ExpectedCount != count {
			t.Errorf("window %q: expected count %d from cron, got %d", window.Label, count, window.ExpectedCount)
		}
		expectedFirst := []string{}
		for _, fireTime := range cron.NextFireTimes(schedule, location, from, until) {
			if len(expectedFirst) == 50 {
				break
			}
			expectedFirst = append(expectedFirst, fireTime.UTC().Format(time.RFC3339))
		}
		if window.ExpectedFirst == nil || !reflect.DeepEqual(window.ExpectedFirst, expectedFirst) {
			t.Errorf("window %q: expected first instants %v, got %#v", window.Label, expectedFirst, window.ExpectedFirst)
		}
	}
}

// T08 (R18, E21, D10): Europe/London gets two offset-change windows (36 h either side of each change) and the three
// calendar windows at local midnights, in that order; counts and first instants equal internal/cron.
func TestTriggerWindowsCoverDstAndMonthBoundariesInLondon(t *testing.T) {
	trigger := designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9,13,18 * * 1-5", Timezone: "Europe/London"}

	plan, stubs := testGenerationTriggerPlan(t, trigger)

	if plan.Trigger == nil {
		t.Fatalf("expected a trigger plan, got %+v", plan)
	}
	if plan.Kind != designmodels.NodeKindTrigger || plan.Trigger.Type != designmodels.SpecTriggerSchedule || plan.Trigger.Expression != trigger.Cron || plan.Trigger.TimeZone != "Europe/London" || plan.Trigger.Problem != "" {
		t.Errorf("unexpected trigger plan %+v", plan.Trigger)
	}
	expectedWindows := []testGenerationWindowSummary{
		{Label: "offset change 2027-03-28T01:00:00Z", From: "2027-03-26T13:00:00Z", Until: "2027-03-29T13:00:00Z"},
		{Label: "offset change 2027-10-31T01:00:00Z", From: "2027-10-29T13:00:00Z", Until: "2027-11-01T13:00:00Z"},
		{Label: "month 2027-01-31", From: "2027-01-31T00:00:00Z", Until: "2027-02-02T00:00:00Z"},
		{Label: "month 2027-02-27", From: "2027-02-27T00:00:00Z", Until: "2027-03-02T00:00:00Z"},
		{Label: "year 2027-12-31", From: "2027-12-31T00:00:00Z", Until: "2028-01-02T00:00:00Z"},
	}
	if summaries := testGenerationSummarizeWindows(plan.Trigger.Windows); !reflect.DeepEqual(summaries, expectedWindows) {
		t.Fatalf("expected windows %+v, got %+v", expectedWindows, summaries)
	}
	testGenerationExpectWindowsMatchCron(t, trigger.Cron, "Europe/London", plan.Trigger.Windows)
	springWindow := plan.Trigger.Windows[0]
	expectedSpringFirst := []string{"2027-03-26T18:00:00Z", "2027-03-29T08:00:00Z", "2027-03-29T12:00:00Z"}
	if springWindow.ExpectedCount != 3 || !reflect.DeepEqual(springWindow.ExpectedFirst, expectedSpringFirst) {
		t.Errorf("expected the spring window (from excluded) to hold %v, got %d %v", expectedSpringFirst, springWindow.ExpectedCount, springWindow.ExpectedFirst)
	}
	if len(stubs) != 0 {
		t.Errorf("expected no stubs, got %+v", stubs)
	}
}

// T09 (R18, E22, E23, E31, E32): UTC has only the three calendar windows; a frequent schedule stores its full count
// but only 50 instants; a window without fires stores [] (never null); the window is (from, until], so a fire at
// from is left out and a fire at until is kept.
func TestTriggerWindowsForUtcAndFrequentSchedules(t *testing.T) {
	testCases := []struct {
		name          string
		expression    string
		expectedFirst map[string][]string // by label; nil = only compared with cron
		expectedCount map[string]int
	}{
		{name: "weekday schedule", expression: "0 9,13,18 * * 1-5", expectedCount: map[string]int{"month 2027-01-31": 3}},
		{name: "every 5 minutes", expression: "every 5 minutes", expectedCount: map[string]int{"month 2027-01-31": 576, "month 2027-02-27": 864}},
		{name: "once a year in July", expression: "0 9 1 7 *", expectedCount: map[string]int{"month 2027-01-31": 0, "month 2027-02-27": 0, "year 2027-12-31": 0}},
		{name: "midnight", expression: "0 0 * * *", expectedCount: map[string]int{"month 2027-01-31": 2},
			expectedFirst: map[string][]string{"month 2027-01-31": {"2027-02-01T00:00:00Z", "2027-02-02T00:00:00Z"}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			trigger := designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: testCase.expression, Timezone: "UTC"}

			plan, _ := testGenerationTriggerPlan(t, trigger)

			if plan.Trigger == nil || plan.Trigger.Problem != "" {
				t.Fatalf("expected a trigger plan without a problem, got %+v", plan.Trigger)
			}
			expectedLabels := []string{"month 2027-01-31", "month 2027-02-27", "year 2027-12-31"}
			actualLabels := []string{}
			for _, window := range plan.Trigger.Windows {
				actualLabels = append(actualLabels, window.Label)
				if len(window.ExpectedFirst) > 50 {
					t.Errorf("window %q stores %d instants, at most 50 allowed", window.Label, len(window.ExpectedFirst))
				}
				if count, present := testCase.expectedCount[window.Label]; present && window.ExpectedCount != count {
					t.Errorf("window %q: expected count %d, got %d", window.Label, count, window.ExpectedCount)
				}
				if first, present := testCase.expectedFirst[window.Label]; present && !reflect.DeepEqual(window.ExpectedFirst, first) {
					t.Errorf("window %q: expected first %v, got %v", window.Label, first, window.ExpectedFirst)
				}
			}
			if !reflect.DeepEqual(actualLabels, expectedLabels) {
				t.Errorf("expected only the calendar windows %v, got %v", expectedLabels, actualLabels)
			}
			testGenerationExpectWindowsMatchCron(t, testCase.expression, "UTC", plan.Trigger.Windows)
			planJSON := testGenerationPlanJSON(t, plan)
			if strings.Contains(planJSON, `"expected_first":null`) {
				t.Errorf("expected empty instant lists as [], got %s", planJSON)
			}
		})
	}
}

// T10 (R18, E24, E28, Q06): a blank zone, an unknown zone or an expression that does not parse gives a plan whose
// trigger carries a problem naming it and has "windows":[].
func TestTriggerPlanCarriesProblemForBadZoneOrExpression(t *testing.T) {
	testCases := []struct {
		name             string
		trigger          designmodels.SpecTrigger
		expectedContains string
	}{
		{name: "blank zone", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1-5", Timezone: "  "}, expectedContains: "time zone"},
		{name: "unknown zone", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1-5", Timezone: "Mars/Base"}, expectedContains: "Mars/Base"},
		{name: "expression that does not parse", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "not a cron", Timezone: "Europe/London"}, expectedContains: "not a cron"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			plan, _ := testGenerationTriggerPlan(t, testCase.trigger)

			if plan.Trigger == nil {
				t.Fatalf("expected a trigger plan, got %+v", plan)
			}
			if !strings.Contains(plan.Trigger.Problem, testCase.expectedContains) {
				t.Errorf("expected a problem naming %q, got %q", testCase.expectedContains, plan.Trigger.Problem)
			}
			encodedTrigger, err := json.Marshal(plan.Trigger)
			if err != nil || !strings.Contains(string(encodedTrigger), `"windows":[]`) {
				t.Errorf("expected \"windows\":[], got %s (%v)", encodedTrigger, err)
			}
		})
	}
}

// T39 (R18, E29): findZoneOffsetChanges finds every UTC-offset change of 2027, in time order: none for zones
// without DST (UTC, +05:30, +05:45, São Paulo), two for northern and southern DST, and the half-hour change of
// Lord Howe; Sydney's calendar windows start at local (not UTC) midnights.
func TestTriggerOffsetChangesForZonesWithoutAndWithUnusualDst(t *testing.T) {
	testCases := []struct {
		zone            string
		expectedChanges []string
	}{
		{zone: "UTC", expectedChanges: []string{}},
		{zone: "Asia/Kolkata", expectedChanges: []string{}},
		{zone: "Asia/Kathmandu", expectedChanges: []string{}},
		{zone: "America/Sao_Paulo", expectedChanges: []string{}},
		{zone: "Europe/London", expectedChanges: []string{"2027-03-28T01:00:00Z", "2027-10-31T01:00:00Z"}},
		{zone: "America/New_York", expectedChanges: []string{"2027-03-14T07:00:00Z", "2027-11-07T06:00:00Z"}},
		{zone: "Australia/Sydney", expectedChanges: []string{"2027-04-03T16:00:00Z", "2027-10-02T16:00:00Z"}},
		{zone: "Australia/Lord_Howe", expectedChanges: []string{"2027-04-03T15:00:00Z", "2027-10-02T15:30:00Z"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.zone, func(t *testing.T) {
			location, err := cron.LoadZone(testCase.zone)
			if err != nil {
				t.Fatalf("could not load %s: %v", testCase.zone, err)
			}

			changes := build.FindZoneOffsetChanges(location, 2027)

			actualChanges := []string{}
			for _, change := range changes {
				actualChanges = append(actualChanges, change.UTC().Format(time.RFC3339))
			}
			if !reflect.DeepEqual(actualChanges, testCase.expectedChanges) {
				t.Errorf("expected offset changes %v, got %v", testCase.expectedChanges, actualChanges)
			}
		})
	}
}

// T39 (R18, E29): a southern-hemisphere zone puts its offset windows first and its calendar windows at local midnight.
func TestTriggerWindowsForSydneyUseLocalMidnights(t *testing.T) {
	trigger := designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * *", Timezone: "Australia/Sydney"}

	plan, _ := testGenerationTriggerPlan(t, trigger)

	if plan.Trigger == nil || plan.Trigger.Problem != "" {
		t.Fatalf("expected a trigger plan without a problem, got %+v", plan.Trigger)
	}
	expectedWindows := []testGenerationWindowSummary{
		{Label: "offset change 2027-04-03T16:00:00Z", From: "2027-04-02T04:00:00Z", Until: "2027-04-05T04:00:00Z"},
		{Label: "offset change 2027-10-02T16:00:00Z", From: "2027-10-01T04:00:00Z", Until: "2027-10-04T04:00:00Z"},
		{Label: "month 2027-01-31", From: "2027-01-30T13:00:00Z", Until: "2027-02-01T13:00:00Z"},
		{Label: "month 2027-02-27", From: "2027-02-26T13:00:00Z", Until: "2027-03-01T13:00:00Z"},
		{Label: "year 2027-12-31", From: "2027-12-30T13:00:00Z", Until: "2028-01-01T13:00:00Z"},
	}
	if summaries := testGenerationSummarizeWindows(plan.Trigger.Windows); !reflect.DeepEqual(summaries, expectedWindows) {
		t.Errorf("expected windows %+v, got %+v", expectedWindows, summaries)
	}
	testGenerationExpectWindowsMatchCron(t, trigger.Cron, trigger.Timezone, plan.Trigger.Windows)
}

// T40 (R02, R18, E34): a trigger node in a webhook or manual spec gets a trigger plan with that type, no expression,
// no zone, "windows":[] and no problem (there is no schedule to check).
func TestTriggerTestGeneratorBuildsPlanForWebhookAndManualTriggers(t *testing.T) {
	for _, triggerType := range []string{designmodels.SpecTriggerWebhook, designmodels.SpecTriggerManual} {
		t.Run(triggerType, func(t *testing.T) {
			plan, stubs := testGenerationTriggerPlan(t, designmodels.SpecTrigger{Type: triggerType})

			if plan.Trigger == nil {
				t.Fatalf("expected a trigger plan, got %+v", plan)
			}
			expectedTrigger := `{"type":"` + triggerType + `","expression":"","time_zone":"","windows":[],"problem":""}`
			encodedTrigger, err := json.Marshal(plan.Trigger)
			if err != nil || string(encodedTrigger) != expectedTrigger {
				t.Errorf("expected %s, got %s (%v)", expectedTrigger, encodedTrigger, err)
			}
			if len(stubs) != 0 {
				t.Errorf("expected no stubs, got %+v", stubs)
			}
		})
	}
}

// T41 (R18, D10, E30): a London schedule that fires at 01:30 local, inside the spring-forward gap and the fall-back
// repeat, still gets both offset-change windows, and each window's count and first instants equal internal/cron, so
// the Go expectation and S26's cron.ts are compared on the hardest instants.
func TestTriggerWindowsAroundDstGapAndRepeatMatchCron(t *testing.T) {
	trigger := designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "30 1 * * *", Timezone: "Europe/London"}

	plan, _ := testGenerationTriggerPlan(t, trigger)

	if plan.Trigger == nil || plan.Trigger.Problem != "" {
		t.Fatalf("expected a trigger plan without a problem, got %+v", plan.Trigger)
	}
	labels := []string{}
	for _, window := range plan.Trigger.Windows {
		labels = append(labels, window.Label)
	}
	expectedLabels := []string{"offset change 2027-03-28T01:00:00Z", "offset change 2027-10-31T01:00:00Z", "month 2027-01-31", "month 2027-02-27", "year 2027-12-31"}
	if !reflect.DeepEqual(labels, expectedLabels) {
		t.Fatalf("expected windows %v, got %v", expectedLabels, labels)
	}
	testGenerationExpectWindowsMatchCron(t, trigger.Cron, trigger.Timezone, plan.Trigger.Windows)
	for _, window := range plan.Trigger.Windows[:2] {
		if window.ExpectedCount == 0 {
			t.Errorf("window %q: expected the daily 01:30 schedule to fire around the change, got 0", window.Label)
		}
	}
}
