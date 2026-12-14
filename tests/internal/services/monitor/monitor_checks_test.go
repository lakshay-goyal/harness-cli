package monitor_test

import (
	"strings"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/types"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// monitorCheckDay is the day of the auth fixtures; runs start at the given hour of it.
func monitorCheckDay(hour int) time.Time {
	return time.Date(2026, 11, 28, hour, 0, 0, 0, time.UTC)
}

// monitorFinishedRunsWithFailures returns count finished runs, oldest first; the 1-based numbers in failedNumbers failed.
func monitorFinishedRunsWithFailures(count int, failedNumbers ...int) []deploymodels.RunIndexEntry {
	failed := map[int]bool{}
	for _, failedNumber := range failedNumbers {
		failed[failedNumber] = true
	}
	runs := []deploymodels.RunIndexEntry{}
	for number := 1; number <= count; number++ {
		status := deploymodels.RunStatusSucceeded
		if failed[number] {
			status = deploymodels.RunStatusFailed
		}
		runs = append(runs, monitorTestRun(monitorTestRunID(number), status, monitorTestStartTime(number), monitorTestRunDuration, monitorTestFailureCode))
	}
	return runs
}

// monitorRunsWithDurations returns one succeeded run per duration, oldest first. A negative duration gives a
// FinishedAt before StartedAt.
func monitorRunsWithDurations(durations ...time.Duration) []deploymodels.RunIndexEntry {
	runs := []deploymodels.RunIndexEntry{}
	for index, duration := range durations {
		runs = append(runs, monitorTestRun(monitorTestRunID(index+1), deploymodels.RunStatusSucceeded, monitorTestStartTime(index+1), duration, ""))
	}
	return runs
}

// monitorRepeatDuration returns count copies of the duration.
func monitorRepeatDuration(duration time.Duration, count int) []time.Duration {
	durations := []time.Duration{}
	for index := 0; index < count; index++ {
		durations = append(durations, duration)
	}
	return durations
}

// monitorSecondsFromOneTo returns 1s, 2s … lastSecond s.
func monitorSecondsFromOneTo(lastSecond int) []time.Duration {
	durations := []time.Duration{}
	for second := 1; second <= lastSecond; second++ {
		durations = append(durations, time.Duration(second)*time.Second)
	}
	return durations
}

// monitorExpectCheck compares the fields of a check that a case sets; an empty expected field is not compared.
func monitorExpectCheck(t *testing.T, check monitormodels.MonitorCheck, name string, status string, value string, message string) {
	t.Helper()
	if check.Name != name {
		t.Errorf("expected check %q, got %q", name, check.Name)
	}
	if check.Status != status {
		t.Errorf("expected status %q, got %q (message %q)", status, check.Status, check.Message)
	}
	if value != "" && check.Value != value {
		t.Errorf("expected value %q, got %q", value, check.Value)
	}
	if message != "" && check.Message != message {
		t.Errorf("expected message %q, got %q", message, check.Message)
	}
}

// monitorAuthSucceededAt is a succeeded run that started at the hour of the auth fixture day.
func monitorAuthSucceededAt(runID string, hour int) deploymodels.RunIndexEntry {
	return monitorTestRun(runID, deploymodels.RunStatusSucceeded, monitorCheckDay(hour), monitorTestRunDuration, "")
}

// monitorAuthFailedAt is a failed run with the error code that started at the hour of the auth fixture day.
func monitorAuthFailedAt(runID string, hour int, errorCode string) deploymodels.RunIndexEntry {
	return monitorTestRun(runID, deploymodels.RunStatusFailed, monitorCheckDay(hour), monitorTestRunDuration, errorCode)
}

// monitorReportWithL4Criteria is the fixture report with the given L4 criteria.
func monitorReportWithL4Criteria(criteria ...verifymodels.CriterionResult) *verifymodels.VerifyReport {
	report := monitorTestVerifyReport()
	report.Layers[verifymodels.LayerL4] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Criteria: criteria}
	return report
}

// T06 (R07, E07, E08; finder EC17, EC18): rates need 5 of the last 20 finished runs; 0.95 is ok, below trips.
func TestCheckSuccessRateNeedsVolumeAndTripsBelowMinimum(t *testing.T) {
	smallWindow := monitor.DefaultMonitorThresholds()
	smallWindow.WindowRuns = 5
	smallWindow.MinimumRunsForRates = 5
	testCases := []struct {
		name            string
		runs            []deploymodels.RunIndexEntry
		thresholds      types.MonitorThresholds
		expectedStatus  string
		expectedValue   string
		expectedMessage string
	}{
		{name: "no runs", runs: []deploymodels.RunIndexEntry{}, thresholds: monitor.DefaultMonitorThresholds(), expectedStatus: monitormodels.MonitorStatusUnknown, expectedMessage: "only 0 finished runs (need 5)"},
		{name: "4 runs, 2 failed", runs: monitorFinishedRunsWithFailures(4, 2, 4), thresholds: monitor.DefaultMonitorThresholds(), expectedStatus: monitormodels.MonitorStatusUnknown, expectedMessage: "only 4 finished runs (need 5)"},
		{name: "exactly 5 runs", runs: monitorFinishedRunsWithFailures(5), thresholds: monitor.DefaultMonitorThresholds(), expectedStatus: monitormodels.MonitorStatusOK, expectedValue: "1.00 (5/5)"},
		{name: "19 of 20 is the boundary", runs: monitorFinishedRunsWithFailures(20, 7), thresholds: monitor.DefaultMonitorThresholds(), expectedStatus: monitormodels.MonitorStatusOK, expectedValue: "0.95 (19/20)"},
		{name: "18 of 20 trips", runs: monitorFinishedRunsWithFailures(20, 3, 9), thresholds: monitor.DefaultMonitorThresholds(), expectedStatus: monitormodels.MonitorStatusTripped, expectedValue: "0.90 (18/20)"},
		{name: "only the last 20 of 30 count", runs: monitorFinishedRunsWithFailures(30, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10), thresholds: monitor.DefaultMonitorThresholds(), expectedStatus: monitormodels.MonitorStatusOK, expectedValue: "1.00 (20/20)"},
		{name: "failures inside the last 20 of 30 count", runs: monitorFinishedRunsWithFailures(30, 29, 30), thresholds: monitor.DefaultMonitorThresholds(), expectedStatus: monitormodels.MonitorStatusTripped, expectedValue: "0.90 (18/20)"},
		{name: "a window of 5 set by the caller", runs: monitorFinishedRunsWithFailures(10, 1, 2), thresholds: smallWindow, expectedStatus: monitormodels.MonitorStatusOK, expectedValue: "1.00 (5/5)"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			check := monitor.CheckSuccessRate(testCase.runs, testCase.thresholds)

			monitorExpectCheck(t, check, monitormodels.MonitorCheckSuccessRate, testCase.expectedStatus, testCase.expectedValue, testCase.expectedMessage)
			if check.Threshold != ">= 0.95" || check.Source != "default (D04)" {
				t.Errorf("expected threshold `>= 0.95` from `default (D04)`, got %q and %q", check.Threshold, check.Source)
			}
		})
	}
}

// T07 (R08, E10, E11; finder EC19, EC20, EC21): latency uses the nearest-rank p95 of valid durations in the window;
// exactly 0.8 × timeout is ok; negative or missing durations are skipped; a timeout ≤ 0 is unknown.
func TestCheckLatencyUsesNearestRankP95(t *testing.T) {
	exactlyAtLimit := append(monitorRepeatDuration(10*time.Second, 18), 4*time.Minute, 10*time.Minute)
	aboveLimit := append(monitorRepeatDuration(10*time.Second, 18), 4*time.Minute+time.Second, 10*time.Minute)
	negativeSkipped := append(monitorRepeatDuration(10*time.Second, 4), -5*time.Second, -time.Minute)
	zeroCounts := append(monitorRepeatDuration(10*time.Second, 4), 0)
	nilFinishedAt := monitorRunsWithDurations(monitorRepeatDuration(10*time.Second, 5)...)
	nilFinishedAt[2].FinishedAt = nil
	oldSlowRuns := append(monitorRepeatDuration(10*time.Minute, 5), monitorRepeatDuration(10*time.Second, 20)...)
	testCases := []struct {
		name           string
		runs           []deploymodels.RunIndexEntry
		runTimeout     time.Duration
		expectedStatus string
		expectedValue  string
	}{
		{name: "1s to 20s gives p95 19s", runs: monitorRunsWithDurations(monitorSecondsFromOneTo(20)...), runTimeout: monitorTestRunTimeout, expectedStatus: monitormodels.MonitorStatusOK, expectedValue: "p95 19s"},
		{name: "p95 exactly 0.8 × timeout is ok", runs: monitorRunsWithDurations(exactlyAtLimit...), runTimeout: monitorTestRunTimeout, expectedStatus: monitormodels.MonitorStatusOK, expectedValue: "p95 4m0s"},
		{name: "p95 above 0.8 × timeout trips", runs: monitorRunsWithDurations(aboveLimit...), runTimeout: monitorTestRunTimeout, expectedStatus: monitormodels.MonitorStatusTripped, expectedValue: "p95 4m1s"},
		{name: "negative durations are skipped", runs: monitorRunsWithDurations(negativeSkipped...), runTimeout: monitorTestRunTimeout, expectedStatus: monitormodels.MonitorStatusUnknown},
		{name: "a finished run without FinishedAt is skipped", runs: nilFinishedAt, runTimeout: monitorTestRunTimeout, expectedStatus: monitormodels.MonitorStatusUnknown},
		{name: "a zero duration counts", runs: monitorRunsWithDurations(zeroCounts...), runTimeout: monitorTestRunTimeout, expectedStatus: monitormodels.MonitorStatusOK, expectedValue: "p95 10s"},
		{name: "fewer than 5 runs", runs: monitorRunsWithDurations(monitorSecondsFromOneTo(4)...), runTimeout: monitorTestRunTimeout, expectedStatus: monitormodels.MonitorStatusUnknown},
		{name: "timeout 0", runs: monitorRunsWithDurations(monitorSecondsFromOneTo(20)...), runTimeout: 0, expectedStatus: monitormodels.MonitorStatusUnknown},
		{name: "negative timeout", runs: monitorRunsWithDurations(monitorSecondsFromOneTo(20)...), runTimeout: -time.Minute, expectedStatus: monitormodels.MonitorStatusUnknown},
		{name: "only the last 20 runs count", runs: monitorRunsWithDurations(oldSlowRuns...), runTimeout: monitorTestRunTimeout, expectedStatus: monitormodels.MonitorStatusOK, expectedValue: "p95 10s"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			check := monitor.CheckLatency(testCase.runs, testCase.runTimeout, monitor.DefaultMonitorThresholds())

			monitorExpectCheck(t, check, monitormodels.MonitorCheckLatency, testCase.expectedStatus, testCase.expectedValue, "")
			if check.Source != "deploy run timeout" {
				t.Errorf("expected source `deploy run timeout`, got %q", check.Source)
			}
			if testCase.runTimeout == monitorTestRunTimeout && check.Threshold != "<= 4m0s" {
				t.Errorf("expected threshold `<= 4m0s`, got %q", check.Threshold)
			}
		})
	}

	percentileCases := []struct {
		name       string
		values     []time.Duration
		percentile float64
		expected   time.Duration
	}{
		{name: "p95 of 5 values is the 5th", values: monitorSecondsFromOneTo(5), percentile: 0.95, expected: 5 * time.Second},
		{name: "p95 of 20 values is the 19th", values: monitorSecondsFromOneTo(20), percentile: 0.95, expected: 19 * time.Second},
		{name: "duplicates", values: []time.Duration{3 * time.Second, 3 * time.Second, 3 * time.Second, 3 * time.Second, 7 * time.Second}, percentile: 0.95, expected: 7 * time.Second},
		{name: "p50 of 4 values is the 2nd", values: monitorSecondsFromOneTo(4), percentile: 0.5, expected: 2 * time.Second},
		{name: "one value", values: []time.Duration{9 * time.Second}, percentile: 0.95, expected: 9 * time.Second},
		{name: "no values", values: []time.Duration{}, percentile: 0.95, expected: 0},
	}
	for _, testCase := range percentileCases {
		t.Run("PercentileNearestRank "+testCase.name, func(t *testing.T) {
			result := monitor.PercentileNearestRank(testCase.values, testCase.percentile)

			if result != testCase.expected {
				t.Errorf("expected %v, got %v", testCase.expected, result)
			}
		})
	}
}

// T08 (R09, E12, E13; finder EC22, EC23, EC24, EC28): above the budget trips; above 80% or a projection above the
// budget warns; exactly the budget warns and exactly 80% is ok; the projection divides by at least 1 hour;
// a budget not above 0 is unknown.
func TestCheckLLMCostComparesMonthToDateAndProjection(t *testing.T) {
	testCases := []struct {
		name           string
		monthToDateUSD float64
		budgetUSD      float64
		now            time.Time
		expectedStatus string
		expectedValue  string
	}{
		{name: "15.01 of 15 trips", monthToDateUSD: 15.01, budgetUSD: 15, now: monitorCheckDay(9), expectedStatus: monitormodels.MonitorStatusTripped},
		{name: "3 on day 3 projects to 30 and warns", monthToDateUSD: 3, budgetUSD: 15, now: time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), expectedStatus: monitormodels.MonitorStatusWarn, expectedValue: "$3.00 of $15.00 (projected $30.00)"},
		{name: "81 percent warns", monthToDateUSD: 12.15, budgetUSD: 15, now: monitorCheckDay(9), expectedStatus: monitormodels.MonitorStatusWarn},
		{name: "exactly the budget warns, not trips", monthToDateUSD: 15, budgetUSD: 15, now: monitorCheckDay(9), expectedStatus: monitormodels.MonitorStatusWarn},
		{name: "exactly 80 percent is ok", monthToDateUSD: 12, budgetUSD: 15, now: monitorCheckDay(9), expectedStatus: monitormodels.MonitorStatusOK},
		{name: "low spend is ok", monthToDateUSD: 1, budgetUSD: 15, now: monitorCheckDay(9), expectedStatus: monitormodels.MonitorStatusOK},
		{name: "no spend is ok", monthToDateUSD: 0, budgetUSD: 15, now: monitorCheckDay(9), expectedStatus: monitormodels.MonitorStatusOK},
		{name: "first instant of the month divides by 1 hour", monthToDateUSD: 0.015, budgetUSD: 15, now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), expectedStatus: monitormodels.MonitorStatusOK},
		{name: "first half hour divides by 1 hour", monthToDateUSD: 0.015, budgetUSD: 15, now: time.Date(2026, 12, 1, 0, 30, 0, 0, time.UTC), expectedStatus: monitormodels.MonitorStatusOK},
		{name: "budget 0 is unknown", monthToDateUSD: 1, budgetUSD: 0, now: monitorCheckDay(9), expectedStatus: monitormodels.MonitorStatusUnknown},
		{name: "negative budget is unknown", monthToDateUSD: 1, budgetUSD: -5, now: monitorCheckDay(9), expectedStatus: monitormodels.MonitorStatusUnknown},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			check := monitor.CheckLLMCost(testCase.monthToDateUSD, testCase.budgetUSD, testCase.now, monitor.DefaultMonitorThresholds())

			monitorExpectCheck(t, check, monitormodels.MonitorCheckLLMCost, testCase.expectedStatus, testCase.expectedValue, "")
			if check.Source != "intent.budget.llm_usd_per_month" {
				t.Errorf("expected source intent.budget.llm_usd_per_month, got %q", check.Source)
			}
			if testCase.budgetUSD == 15 && check.Threshold != "<= $15.00" {
				t.Errorf("expected threshold `<= $15.00`, got %q", check.Threshold)
			}
			if testCase.expectedStatus == monitormodels.MonitorStatusUnknown && check.Message == "" {
				t.Error("expected an unknown check to say why")
			}
		})
	}
}

// T09 (R10, E16, E17, Q01; finder EC29, EC30, EC31, EC32): auth trips when the newest auth failure started strictly
// after the newest success; only `unauthorized` and `secret_missing` are auth failures.
func TestCheckAuthComparesLatestAuthFailureWithLatestSuccess(t *testing.T) {
	failureWithoutFinish := monitorAuthFailedAt("run-b", 13, "unauthorized")
	failureWithoutFinish.FinishedAt = nil
	testCases := []struct {
		name            string
		runs            []deploymodels.RunIndexEntry
		expectedStatus  string
		expectedValue   string
		expectedMessage string
	}{
		{name: "failure at 13:00 after success at 09:00", runs: []deploymodels.RunIndexEntry{monitorAuthSucceededAt("run-a", 9), monitorAuthFailedAt("run-b", 13, "unauthorized")}, expectedStatus: monitormodels.MonitorStatusTripped, expectedValue: "unauthorized at 2026-11-28T13:00:00Z"},
		{name: "success at 13:00 after failure at 09:00", runs: []deploymodels.RunIndexEntry{monitorAuthFailedAt("run-a", 9, "unauthorized"), monitorAuthSucceededAt("run-b", 13)}, expectedStatus: monitormodels.MonitorStatusOK, expectedMessage: "credentials worked at 2026-11-28T13:00:00Z"},
		{name: "no finished runs", runs: []deploymodels.RunIndexEntry{}, expectedStatus: monitormodels.MonitorStatusUnknown},
		{name: "secret_missing newer than the last success", runs: []deploymodels.RunIndexEntry{monitorAuthSucceededAt("run-a", 9), monitorAuthFailedAt("run-b", 13, "secret_missing")}, expectedStatus: monitormodels.MonitorStatusTripped, expectedValue: "secret_missing at 2026-11-28T13:00:00Z"},
		{name: "connector_error is not an auth failure", runs: []deploymodels.RunIndexEntry{monitorAuthSucceededAt("run-a", 9), monitorAuthFailedAt("run-b", 13, "connector_error")}, expectedStatus: monitormodels.MonitorStatusOK},
		{name: "only auth failures", runs: []deploymodels.RunIndexEntry{monitorAuthFailedAt("run-a", 9, "unauthorized")}, expectedStatus: monitormodels.MonitorStatusTripped},
		{name: "only successes", runs: []deploymodels.RunIndexEntry{monitorAuthSucceededAt("run-a", 9), monitorAuthSucceededAt("run-b", 13)}, expectedStatus: monitormodels.MonitorStatusOK, expectedMessage: "credentials worked at 2026-11-28T13:00:00Z"},
		{name: "failure and success started at the same time", runs: []deploymodels.RunIndexEntry{monitorAuthFailedAt("run-a", 13, "unauthorized"), monitorAuthSucceededAt("run-b", 13)}, expectedStatus: monitormodels.MonitorStatusOK},
		{name: "a failure without FinishedAt is dated by its start", runs: []deploymodels.RunIndexEntry{monitorAuthSucceededAt("run-a", 9), failureWithoutFinish}, expectedStatus: monitormodels.MonitorStatusTripped, expectedValue: "unauthorized at 2026-11-28T13:00:00Z"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			check := monitor.CheckAuth(testCase.runs)

			monitorExpectCheck(t, check, monitormodels.MonitorCheckAuth, testCase.expectedStatus, testCase.expectedValue, testCase.expectedMessage)
			if check.Threshold != "a success after the last auth failure" || check.Source != "run error codes" {
				t.Errorf("expected the §4.3 threshold and source, got %q and %q", check.Threshold, check.Source)
			}
		})
	}

	errorCodeCases := []struct {
		errorCode string
		expected  bool
	}{
		{errorCode: "unauthorized", expected: true},
		{errorCode: "secret_missing", expected: true},
		{errorCode: "connector_error", expected: false},
		{errorCode: "connector_call_failed", expected: false},
		{errorCode: "runtime_exit_1", expected: false},
		{errorCode: "", expected: false},
		{errorCode: "Unauthorized", expected: false},
		{errorCode: " unauthorized", expected: false},
	}
	for _, testCase := range errorCodeCases {
		t.Run("IsAuthFailureErrorCode "+testCase.errorCode, func(t *testing.T) {
			if monitor.IsAuthFailureErrorCode(testCase.errorCode) != testCase.expected {
				t.Errorf("expected %v for %q", testCase.expected, testCase.errorCode)
			}
		})
	}
}

// T10 (R11, R13, E19–E24; finder EC34, EC36, EC37, EC38): the baseline needs a decided L4 criterion; the verdict is
// decoded strictly and only sent pairs score, each once; a drop of exactly 0.10 is allowed despite float noise.
func TestBaselineAndDriftScoringFailClosed(t *testing.T) {
	t.Run("BaselinePassRate", func(t *testing.T) {
		withoutL4 := monitorTestVerifyReport()
		delete(withoutL4.Layers, verifymodels.LayerL4)
		testCases := []struct {
			name         string
			report       *verifymodels.VerifyReport
			expectedRate float64
			expectedOK   bool
		}{
			{name: "nil report", report: nil, expectedOK: false},
			{name: "no L4 layer", report: withoutL4, expectedOK: false},
			{name: "no decided criterion", report: monitorReportWithL4Criteria(verifymodels.CriterionResult{ID: "SC1", Status: sharedmodels.CheckStatusWarn}, verifymodels.CriterionResult{ID: "SC2", Status: sharedmodels.CheckStatusUnknown}), expectedOK: false},
			{name: "one pass, one fail, one warn", report: monitorReportWithL4Criteria(verifymodels.CriterionResult{ID: "SC1", Status: sharedmodels.CheckStatusPass}, verifymodels.CriterionResult{ID: "SC2", Status: sharedmodels.CheckStatusFail}, verifymodels.CriterionResult{ID: "SC3", Status: sharedmodels.CheckStatusWarn}), expectedRate: 0.5, expectedOK: true},
			{name: "all pass", report: monitorTestVerifyReport(), expectedRate: 1.0, expectedOK: true},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				rate, ok := monitor.BaselinePassRate(testCase.report)

				if ok != testCase.expectedOK || (ok && rate != testCase.expectedRate) {
					t.Errorf("expected (%v, %v), got (%v, %v)", testCase.expectedRate, testCase.expectedOK, rate, ok)
				}
			})
		}
	})

	t.Run("ScoreDriftVerdict", func(t *testing.T) {
		sentRunIDs := []string{"run-a", "run-b"}
		sentCriterionIDs := []string{"SC1", "SC2"}
		testCases := []struct {
			name            string
			verdict         string
			expectedPassed  int
			expectedDecided int
			expectError     bool
		}{
			{name: "pass, fail and unknown", verdict: `{"samples":[{"run_id":"run-a","criteria":[{"id":"SC1","verdict":"pass","note":""},{"id":"SC2","verdict":"fail","note":"off topic"}]},{"run_id":"run-b","criteria":[{"id":"SC1","verdict":"pass","note":""},{"id":"SC2","verdict":"unknown","note":""}]}]}`, expectedPassed: 2, expectedDecided: 3},
			{name: "unknown run id and extra criterion are ignored", verdict: `{"samples":[{"run_id":"run-a","criteria":[{"id":"SC1","verdict":"pass","note":""},{"id":"SC9","verdict":"fail","note":""}]},{"run_id":"run-z","criteria":[{"id":"SC1","verdict":"fail","note":""}]}]}`, expectedPassed: 1, expectedDecided: 1},
			{name: "duplicate pairs count once", verdict: `{"samples":[{"run_id":"run-a","criteria":[{"id":"SC1","verdict":"pass","note":""},{"id":"SC1","verdict":"pass","note":""}]},{"run_id":"run-a","criteria":[{"id":"SC1","verdict":"pass","note":""}]}]}`, expectedPassed: 1, expectedDecided: 1},
			{name: "every pair unknown", verdict: `{"samples":[{"run_id":"run-a","criteria":[{"id":"SC1","verdict":"unknown","note":""}]}]}`, expectedPassed: 0, expectedDecided: 0},
			{name: "omitted criteria are simply not scored", verdict: `{"samples":[{"run_id":"run-b","criteria":[{"id":"SC2","verdict":"fail","note":""}]}]}`, expectedPassed: 0, expectedDecided: 1},
			{name: "not JSON", verdict: `the outputs look fine`, expectError: true},
			{name: "samples missing", verdict: `{}`, expectError: true},
			{name: "extra top-level key", verdict: `{"samples":[],"summary":"fine"}`, expectError: true},
			{name: "extra key in a criterion", verdict: `{"samples":[{"run_id":"run-a","criteria":[{"id":"SC1","verdict":"pass","note":"","score":1}]}]}`, expectError: true},
			{name: "verdict outside pass, fail, unknown", verdict: `{"samples":[{"run_id":"run-a","criteria":[{"id":"SC1","verdict":"maybe","note":""}]}]}`, expectError: true},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				passed, decided, err := monitor.ScoreDriftVerdict([]byte(testCase.verdict), sentRunIDs, sentCriterionIDs)

				if testCase.expectError {
					if err == nil {
						t.Errorf("expected a decode error, got passed %d decided %d", passed, decided)
					}
					return
				}
				if err != nil || passed != testCase.expectedPassed || decided != testCase.expectedDecided {
					t.Errorf("expected %d/%d, got %d/%d (%v)", testCase.expectedPassed, testCase.expectedDecided, passed, decided, err)
				}
			})
		}
	})

	t.Run("CheckJudgeDrift", func(t *testing.T) {
		testCases := []struct {
			name           string
			baseline       float64
			passed         int
			decided        int
			fellBack       bool
			expectedStatus string
			expectedValue  string
		}{
			{name: "0.80 against 0.92 trips", baseline: 0.92, passed: 40, decided: 50, expectedStatus: monitormodels.MonitorStatusTripped, expectedValue: "0.80 vs baseline 0.92"},
			{name: "0.82 against 0.92 is a drop of exactly 0.10", baseline: 0.92, passed: 41, decided: 50, expectedStatus: monitormodels.MonitorStatusOK, expectedValue: "0.82 vs baseline 0.92"},
			{name: "0.90 against 1.00 is ok", baseline: 1.0, passed: 9, decided: 10, expectedStatus: monitormodels.MonitorStatusOK},
			{name: "0.80 against 1.00 trips", baseline: 1.0, passed: 8, decided: 10, expectedStatus: monitormodels.MonitorStatusTripped},
			{name: "baseline 0 never trips", baseline: 0, passed: 0, decided: 10, expectedStatus: monitormodels.MonitorStatusOK},
			{name: "better than baseline", baseline: 0.5, passed: 10, decided: 10, expectedStatus: monitormodels.MonitorStatusOK},
			{name: "nothing decided is unknown", baseline: 0.92, passed: 0, decided: 0, expectedStatus: monitormodels.MonitorStatusUnknown},
			{name: "fell back and ok", baseline: 0.92, passed: 46, decided: 50, fellBack: true, expectedStatus: monitormodels.MonitorStatusOK},
			{name: "fell back and tripped", baseline: 0.92, passed: 40, decided: 50, fellBack: true, expectedStatus: monitormodels.MonitorStatusTripped},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				check := monitor.CheckJudgeDrift(testCase.baseline, testCase.passed, testCase.decided, testCase.fellBack, monitor.DefaultMonitorThresholds())

				monitorExpectCheck(t, check, monitormodels.MonitorCheckJudgeDrift, testCase.expectedStatus, testCase.expectedValue, "")
				if check.Threshold != "drop <= 0.10" {
					t.Errorf("expected threshold `drop <= 0.10`, got %q", check.Threshold)
				}
				if testCase.fellBack != strings.HasSuffix(check.Message, " (judge fell back)") {
					t.Errorf("expected the fell-back suffix only when the judge fell back, got %q", check.Message)
				}
			})
		}
	})
}
