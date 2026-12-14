package deploy_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/adapters/deployadapters"
	"harness_cli/internal/cron"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/testutil"
)

// deployIntervalKey is one calendar interval as text, so a test can compare intervals as a set.
func deployIntervalKey(interval deployadapters.CalendarInterval) string {
	parts := ""
	for _, field := range []*int{interval.Month, interval.Day, interval.Weekday, interval.Hour, interval.Minute} {
		if field == nil {
			parts += "*,"
			continue
		}
		parts += strconv.Itoa(*field) + ","
	}
	return parts
}

// T15 (R09, R13, D08; E10–E15; finder E18): calendar mode only when both zones keep the same offset for a year
// (same name, or different names with equal offsets); launchd intervals take the product of restricted fields, the
// union when both day fields are restricted, and more than 256 intervals or "every minute" fall back to the minute tick.
func TestPlanScheduleChoosesCalendarOrMinuteTick(t *testing.T) {
	testCases := []struct {
		name                string
		expression          string
		workflowZone        string
		machineZone         string
		expectedMode        string
		expectedIntervals   int
		expectedIntervalSet []deployadapters.CalendarInterval // nil = only the count is checked
	}{
		{name: "zones differ (E10)", expression: "0 9 * * *", workflowZone: "Europe/Berlin", machineZone: "America/New_York", expectedMode: deploymodels.ScheduleModeMinuteTick},
		{name: "both UTC (E11)", expression: "0 9,13,18 * * 1-5", workflowZone: "UTC", machineZone: "UTC", expectedMode: deploymodels.ScheduleModeCalendar, expectedIntervals: 15},
		{name: "same offsets, other names (finder E18)", expression: "0 9 * * *", workflowZone: "Atlantic/Reykjavik", machineZone: "UTC", expectedMode: deploymodels.ScheduleModeCalendar, expectedIntervals: 1},
		{name: "same rules, other names", expression: "0 9 * * *", workflowZone: "Europe/Paris", machineZone: "Europe/Berlin", expectedMode: deploymodels.ScheduleModeCalendar, expectedIntervals: 1},
		{
			name: "both day fields restricted (E12)", expression: "0 9 1 * MON", workflowZone: "UTC", machineZone: "UTC",
			expectedMode: deploymodels.ScheduleModeCalendar, expectedIntervals: 2,
			expectedIntervalSet: []deployadapters.CalendarInterval{
				{Day: deployIntPointer(1), Hour: deployIntPointer(9), Minute: deployIntPointer(0)},
				{Weekday: deployIntPointer(1), Hour: deployIntPointer(9), Minute: deployIntPointer(0)},
			},
		},
		{name: "every five minutes on weekdays (E13)", expression: "*/5 * * * 1-5", workflowZone: "UTC", machineZone: "UTC", expectedMode: deploymodels.ScheduleModeCalendar, expectedIntervals: 60},
		{name: "every minute (E14)", expression: "* * * * *", workflowZone: "UTC", machineZone: "UTC", expectedMode: deploymodels.ScheduleModeMinuteTick},
		{name: "more than 256 intervals (E15)", expression: "*/2 9-17 * * *", workflowZone: "UTC", machineZone: "UTC", expectedMode: deploymodels.ScheduleModeMinuteTick},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule, err := cron.Parse(testCase.expression)
			if err != nil {
				t.Fatalf("could not parse %q: %v", testCase.expression, err)
			}

			mode, crontabFields, intervals := deploy.PlanSchedule(schedule, deployLoadZone(t, testCase.workflowZone), deployLoadZone(t, testCase.machineZone), testutil.FixedTime)

			if mode != testCase.expectedMode {
				t.Fatalf("expected mode %s, got %s", testCase.expectedMode, mode)
			}
			if mode == deploymodels.ScheduleModeMinuteTick {
				if crontabFields != "* * * * *" || len(intervals) != 0 {
					t.Errorf("expected the minute tick with no intervals, got %q and %d intervals", crontabFields, len(intervals))
				}
				return
			}
			if crontabFields != schedule.Canonical {
				t.Errorf("expected the canonical line %q, got %q", schedule.Canonical, crontabFields)
			}
			if len(intervals) != testCase.expectedIntervals {
				t.Errorf("expected %d intervals, got %d", testCase.expectedIntervals, len(intervals))
			}
			deployRequireIntervalSet(t, intervals, testCase.expectedIntervalSet)
		})
	}
}

// deployRequireIntervalSet fails the test unless the intervals hold exactly the expected ones (any order).
func deployRequireIntervalSet(t *testing.T, intervals []deployadapters.CalendarInterval, expected []deployadapters.CalendarInterval) {
	t.Helper()

	if expected == nil {
		return
	}
	expectedKeys := map[string]bool{}
	for _, interval := range expected {
		expectedKeys[deployIntervalKey(interval)] = true
	}
	for _, interval := range intervals {
		if !expectedKeys[deployIntervalKey(interval)] {
			t.Errorf("unexpected interval %s", deployIntervalKey(interval))
		}
	}
}

// deployIntPointer returns a pointer to the number, for calendar intervals.
func deployIntPointer(number int) *int {
	return &number
}

// T16 (R17, D16; E16–E19; finder E20, E21, E22): a scheduled tick is due when a fire lies in (later of last_fire_at and
// now − 5 m, now]; a due tick runs node once and saves the latest fire as last_fire_at, a tick that is not due runs
// nothing.
func TestDueFireTimeUsesCatchUpWindowAndLastFire(t *testing.T) {
	testCases := []struct {
		name             string
		schedule         string
		timeZone         string
		lastFireAt       *time.Time
		now              time.Time
		expectDue        bool
		expectedLastFire time.Time
	}{
		{name: "late tick inside the window (E16)", schedule: "0 9 * * *", timeZone: "UTC", lastFireAt: deployTimePointer(time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)),
			now: time.Date(2026, 11, 30, 9, 3, 10, 0, time.UTC), expectDue: true, expectedLastFire: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)},
		{name: "tick outside the window (E17)", schedule: "0 9 * * *", timeZone: "UTC", now: time.Date(2026, 11, 30, 9, 7, 0, 0, time.UTC)},
		{name: "second tick of the minute (E18)", schedule: "0 9 * * *", timeZone: "UTC", lastFireAt: deployTimePointer(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)),
			now: time.Date(2026, 11, 30, 9, 0, 40, 0, time.UTC)},
		{name: "repeated hour fires once (E19)", schedule: "30 1 * * *", timeZone: "America/New_York", lastFireAt: deployTimePointer(time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)),
			now: time.Date(2026, 11, 1, 6, 31, 0, 0, time.UTC)},
		{name: "first tick of the repeated hour (E19)", schedule: "30 1 * * *", timeZone: "America/New_York",
			now: time.Date(2026, 11, 1, 5, 31, 0, 0, time.UTC), expectDue: true, expectedLastFire: time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)},
		{name: "skipped hour fires after the gap (finder E20)", schedule: "30 2 * * *", timeZone: "America/New_York",
			now: time.Date(2027, 3, 14, 7, 1, 0, 0, time.UTC), expectDue: true, expectedLastFire: time.Date(2027, 3, 14, 7, 0, 0, 0, time.UTC)},
		{name: "last fire in the future (finder E21)", schedule: "0 9 * * *", timeZone: "UTC", lastFireAt: deployTimePointer(time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)),
			now: time.Date(2026, 11, 30, 9, 3, 0, 0, time.UTC)},
		{name: "fire exactly five minutes ago (finder E22)", schedule: "0 9 * * *", timeZone: "UTC", now: time.Date(2026, 11, 30, 9, 5, 0, 0, time.UTC)},
		{name: "fire exactly now (finder E22)", schedule: "0 9 * * *", timeZone: "UTC", now: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC),
			expectDue: true, expectedLastFire: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			deployment := fixture.canaryDeployment(t)
			deployment.Schedule = testCase.schedule
			deployment.InstalledSchedule = testCase.schedule
			deployment.TimeZone = testCase.timeZone
			deployment.LastFireAt = testCase.lastFireAt
			fixture.writeDeployment(t, deployment)
			fixture.clock.now = testCase.now
			deployService := fixture.build()

			outcome, err := deployService.StartRun(context.Background(), true)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if !testCase.expectDue {
				if outcome.RunID != "" || len(fixture.nodeRunner.requests) != 0 {
					t.Errorf("expected not a fire time, got run %q and %d node runs", outcome.RunID, len(fixture.nodeRunner.requests))
				}
				return
			}
			if len(fixture.nodeRunner.requests) != 1 || outcome.Trigger != deploymodels.RunTriggerSchedule {
				t.Fatalf("expected one scheduled node run, got %d (trigger %q)", len(fixture.nodeRunner.requests), outcome.Trigger)
			}
			savedLastFire := fixture.savedDeployment(t).LastFireAt
			if savedLastFire == nil || !savedLastFire.Equal(testCase.expectedLastFire) {
				t.Errorf("expected last_fire_at %v, got %v", testCase.expectedLastFire, savedLastFire)
			}
		})
	}
}

// deployTimePointer returns a pointer to the time.
func deployTimePointer(value time.Time) *time.Time {
	return &value
}
