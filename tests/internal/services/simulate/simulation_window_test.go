package simulate_test

// Tests of the default simulation window (feature 012, slice 3, D58): a schedule with no planned run in the default
// week is still simulated once, because the window then starts just before the next planned run.

import (
	"context"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/requests"
	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// windowRequest is a request with faults on for the default window.
func windowRequest() requests.SimulateRequest {
	return requests.SimulateRequest{Window: requests.DefaultSimulationWindow, Faults: true, Seed: 1}
}

// Tests run at the fixed time 2026-11-28 09:00 UTC.
func TestSimulateDefaultWindowStartsJustBeforeTheNextPlannedRun(t *testing.T) {
	testCases := []struct {
		name          string
		cron          string
		timezone      string
		expectedStart string
		expectedText  string
	}{
		{name: "monthly", cron: "0 9 15 * *", timezone: "Europe/London", expectedStart: "2026-12-15T08:59:00Z", expectedText: "7d from 2026-12-15 08:59"},
		{name: "yearly", cron: "0 9 1 1 *", timezone: "Europe/London", expectedStart: "2027-01-01T08:59:00Z", expectedText: "7d from 2027-01-01 08:59"},
		{name: "monthly across a time zone change", cron: "0 9 15 6 *", timezone: "Europe/London", expectedStart: "2027-06-15T07:59:00Z", expectedText: "7d from 2027-06-15 08:59"},
		{name: "yearly on a day with a clock change", cron: "0 9 28 3 *", timezone: "Europe/London", expectedStart: "2027-03-28T07:59:00Z", expectedText: "7d from 2027-03-28 08:59"},
		{name: "a run on the 29th of February", cron: "0 9 29 2 *", timezone: "UTC", expectedStart: "2028-02-29T08:59:00Z", expectedText: "7d from 2028-02-29 08:59"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.specService.spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: testCase.cron, Timezone: testCase.timezone}
			oneRunTime, _ := time.Parse(time.RFC3339, testCase.expectedStart)
			fixture.nodeRunner.outputs = simulationOutputsForTimes([]time.Time{oneRunTime.Add(time.Minute)}) // the one run the schedule plans

			layer, runID, err := fixture.build().Simulate(context.Background(), windowRequest())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			arguments := fixture.nodeRunner.runRequests[0].Arguments
			if got := simulationArgumentAfter(arguments, "--start"); got != testCase.expectedStart {
				t.Errorf("expected --start %s, got %s", testCase.expectedStart, got)
			}
			if got := simulationArgumentAfter(arguments, "--window"); got != "7d" {
				t.Errorf("expected --window 7d, got %s", got)
			}
			run := fixture.savedRun(t, runID)
			if run.Window != testCase.expectedText || layer.Simulation.Window != testCase.expectedText {
				t.Errorf("expected the window %q in the run and the layer, got %q and %q", testCase.expectedText, run.Window, layer.Simulation.Window)
			}
			expectedStart, _ := time.Parse(time.RFC3339, testCase.expectedStart)
			if !run.Start.Equal(expectedStart) || !run.End.Equal(expectedStart.Add(7*24*time.Hour)) {
				t.Errorf("expected the window %v to +7d, got %v to %v", expectedStart, run.Start, run.End)
			}
			if !simulationHasNoteContaining(layer.Notes, "no run was planned in the first 7d") {
				t.Errorf("expected a note that the window was moved, got %v", layer.Notes)
			}
			// R02: one run is planned in the moved window, so the counts agree and nothing fails.
			for _, assertionID := range []string{verifymodels.AssertionRunsSucceed, verifymodels.AssertionNoLostItems} {
				if assertion := simulationFindAssertion(t, run, assertionID); assertion.Status != sharedmodels.CheckStatusPass {
					t.Errorf("expected %s to pass, got %s %q", assertionID, assertion.Status, assertion.Message)
				}
			}
		})
	}
}

// simulationHasNoteContaining reports whether one of the notes contains the text.
func simulationHasNoteContaining(notes []string, text string) bool {
	for _, note := range notes {
		if strings.Contains(note, text) {
			return true
		}
	}
	return false
}

func TestSimulateDefaultWindowStaysWhenItHoldsARun(t *testing.T) {
	fixture := newSimulationServiceFixture(t)

	layer, runID, err := fixture.build().Simulate(context.Background(), windowRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got := simulationArgumentAfter(fixture.nodeRunner.runRequests[0].Arguments, "--start"); got != "2026-11-28T09:00:00Z" {
		t.Errorf("expected the window to start now, got %s", got)
	}
	if run := fixture.savedRun(t, runID); run.Window != "7d" || layer.Simulation.Window != "7d" {
		t.Errorf("expected the window 7d, got %q and %q", run.Window, layer.Simulation.Window)
	}
	if simulationHasNoteContaining(layer.Notes, "no run was planned") {
		t.Errorf("expected no note about a moved window, got %v", layer.Notes)
	}
}

func TestSimulateDefaultWindowPlansTheFaultsForTheMovedWindow(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.specService.spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 15 * *", Timezone: "Europe/London"}

	_, runID, err := fixture.build().Simulate(context.Background(), windowRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if run := fixture.savedRun(t, runID); !strings.Contains(strings.Join(run.UntriedFaults, ","), verifymodels.FaultKindTimeout) {
		t.Errorf("expected the faults of a one run window (timeout not tried), got %v", run.UntriedFaults)
	}
}

// An explicit window stays as given; its message says to use a longer one.
func TestSimulateExplicitWindowWithoutARunStaysAndSaysToUseALongerOne(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.specService.spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 15 * *", Timezone: "Europe/London"}
	fixture.nodeRunner.exitCode = honestHarnessExitRunsFailed
	fixture.nodeRunner.outputs = honestFailedOutputs(honestSameCause)
	fixture.nodeRunner.outputs.summary.Fires = verifymodels.SimulationFireCounts{}
	fixture.nodeRunner.outputs.summary.Failures = nil

	_, runID, err := fixture.build().Simulate(context.Background(), requests.SimulateRequest{Window: "7d", ExplicitWindow: true, Faults: true, Seed: 1})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got := simulationArgumentAfter(fixture.nodeRunner.runRequests[0].Arguments, "--start"); got != "2026-11-28T09:00:00Z" {
		t.Errorf("expected the explicit window to start now, got %s", got)
	}
	assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed)
	if assertion.Status != sharedmodels.CheckStatusFail || !strings.Contains(assertion.Message, "Use a longer window") {
		t.Errorf("expected a failed check that says to use a longer window, got %s %q", assertion.Status, assertion.Message)
	}
}

// R02: a monthly workflow also passes a shadow run: both sides simulate the default window, which moves to the run.
func TestSimulateMonthlyWorkflowPassesAShadowRun(t *testing.T) {
	sides := []types.ShadowSide{}
	for range 2 {
		fixture := newSimulationServiceFixture(t)
		fixture.specService.spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 15 * *", Timezone: "Europe/London"}
		fixture.nodeRunner.outputs = simulationOutputsForTimes([]time.Time{time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)})
		fixture.intentService.intent.SuccessCriteria = nil // the x-posting criteria expect 15 weekday posts
		sides = append(sides, types.ShadowSide{
			SimulationService:    fixture.build(),
			SimulationRepository: simulaterepositories.NewSimulationRepository(fixture.forgeStore, fixture.projectStore),
		})
	}

	comparison, err := simulate.NewShadowRunService(testutil.DiscardLogger()).RunShadow(context.Background(), types.ShadowRunRequest{Baseline: sides[0], Candidate: sides[1]})

	if err != nil || !comparison.Passed {
		t.Errorf("expected the shadow run of a monthly workflow to pass, got %+v (%v)", comparison, err)
	}
}
