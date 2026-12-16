package simulate_test

// Tests of the honest simulation result (feature 012, slice 3, S06 Part 2). This file is new on purpose: it needs
// names that do not exist yet (verifymodels.SimulationStatusFailed, verifymodels.AssertionRunsSucceed and the
// SimulationFailure fields NodeID, ErrorCode and FaultInjected), so it fails to compile until they are added.

import (
	"context"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// honestHarnessExitRunsFailed is the exit code of a generated project that ran, but whose planned runs failed.
const honestHarnessExitRunsFailed = 4

// honestFailureCause is the step, error code and text one failed planned run reports.
type honestFailureCause struct {
	step string
	code string
	text string
}

// honestFailedOutputs is a run of 24 planned runs, none of which worked. Each run's cause comes from causeOf.
func honestFailedOutputs(causeOf func(fire int) honestFailureCause) *simulationHarnessOutputs {
	times := []time.Time{}
	for hour := 0; hour < 24; hour++ {
		times = append(times, time.Date(2026, 11, 30, hour, 0, 0, 0, time.UTC))
	}
	outputs := simulationOutputsForTimes(times)
	outputs.ledger = []verifymodels.LedgerEntry{}
	outputs.summary.Status = verifymodels.SimulationStatusFailed
	outputs.summary.Fires = verifymodels.SimulationFireCounts{Planned: 24, Succeeded: 0, Failed: 24}
	outputs.summary.Ledger.Entries = 0
	for index, at := range times {
		fire := index + 1
		cause := causeOf(fire)
		outputs.summary.Failures = append(outputs.summary.Failures, verifymodels.SimulationFailure{
			Fire: fire, FireRunID: simulationFireRunID(fire, at), ScheduledAt: at, Reason: "workflow_failed",
			NodeID: cause.step, ErrorCode: cause.code, Message: cause.text,
		})
		outputs.transcript[index] = simulationFireFinished(fire, fire, at, 1, verifymodels.FireStatusFailed)
	}
	return outputs
}

// honestSameCause is the cause of every run when all 24 fail the same way.
func honestSameCause(fire int) honestFailureCause {
	return honestFailureCause{step: "fetch_news", code: "http_500", text: "the news source answered 500"}
}

// honestTwoCauses splits the 24 runs into two groups of 12 with different causes.
func honestTwoCauses(fire int) honestFailureCause {
	if fire <= 12 {
		return honestFailureCause{step: "fetch_news", code: "http_500", text: "the news source answered 500"}
	}
	return honestFailureCause{step: "send_email", code: "smtp_refused", text: "the mailbox is full"}
}

// honestFailedFixture is a fixture whose harness exits 4 with a matching failed summary.
func honestFailedFixture(t *testing.T, causeOf func(fire int) honestFailureCause) *simulationServiceFixture {
	t.Helper()

	fixture := newSimulationServiceFixture(t)
	fixture.nodeRunner.exitCode = honestHarnessExitRunsFailed
	fixture.nodeRunner.outputs = honestFailedOutputs(causeOf)
	return fixture
}

// T4 (S06-046, S06-047): exit 4 with a matching summary fails the phase as a normal failure (not error_infra), the
// runs_succeed check fails, and its message says "0 of 24", names step, code and text and groups equal failures.
func TestSimulateExitFourWithMatchingSummaryFailsRunsSucceedAndNamesTheFirstProblem(t *testing.T) {
	fixture := honestFailedFixture(t, honestSameCause)

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected the problem in the layer, not an error, got %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusFail {
		t.Fatalf("expected the layer to fail, got %s (notes %v)", layer.Status, layer.Notes)
	}
	run := fixture.savedRun(t, runID)
	if run.HarnessExitCode != honestHarnessExitRunsFailed {
		t.Errorf("expected the saved run to record exit 4, got %d", run.HarnessExitCode)
	}
	assertion := simulationFindAssertion(t, run, verifymodels.AssertionRunsSucceed)
	if assertion.Status != sharedmodels.CheckStatusFail {
		t.Fatalf("expected runs_succeed to fail, got %s", assertion.Status)
	}
	for _, expectedPart := range []string{"Failed: 0 of 24 runs worked", "step `fetch_news`", "http_500", "the news source answered 500", "24 runs failed for the same reason"} {
		if !strings.Contains(assertion.Message, expectedPart) {
			t.Errorf("expected the message to contain %q, got %q", expectedPart, assertion.Message)
		}
	}
}

// T4 (S06-047): two different reasons give two groups, each with its own count, and the first problem comes first.
func TestSimulateTwoFailureReasonsGiveTwoGroups(t *testing.T) {
	fixture := honestFailedFixture(t, honestTwoCauses)

	_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed)
	if got := strings.Count(assertion.Message, "12 runs failed for the same reason"); got != 2 {
		t.Errorf("expected two groups of 12, got %d in %q", got, assertion.Message)
	}
	firstStepPosition := strings.Index(assertion.Message, "step `fetch_news`")
	secondStepPosition := strings.Index(assertion.Message, "step `send_email`")
	if firstStepPosition < 0 || secondStepPosition < 0 || firstStepPosition > secondStepPosition {
		t.Errorf("expected both steps, the first problem first, got %q", assertion.Message)
	}
	if !strings.Contains(assertion.Message, "smtp_refused") || !strings.Contains(assertion.Message, "the mailbox is full") {
		t.Errorf("expected the second group's code and text, got %q", assertion.Message)
	}
}

// T4 (S06-047): SimulatePhase turns exit 4 into the normal failed-phase error (exit 6) and blocks the phase;
// it is not the infrastructure error (exit 9).
func TestSimulatePhaseExitFourIsANormalPhaseFailure(t *testing.T) {
	fixture := honestFailedFixture(t, honestSameCause)

	run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if run == nil {
		t.Fatalf("expected the run back")
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCheckFailed || simulationErrorCodeOf(err) != "simulation_failed" {
		t.Errorf("expected simulation_failed with exit 6, got %v (exit %d)", err, sharederrors.ExitCodeFor(err))
	}
	if len(fixture.phaseService.blockedPhases) != 1 {
		t.Errorf("expected the phase to be blocked once, got %v", fixture.phaseService.blockedPhases)
	}
}

// T4 (S06-048): a run whose failed planned runs all had an injected fault passes runs_succeed; a failed run without
// a fault fails it, even when other failed runs had one.
func TestSimulateRunsSucceedIgnoresRunsWithInjectedFaults(t *testing.T) {
	testCases := []struct {
		name           string
		changeOutputs  func(outputs *simulationHarnessOutputs)
		expectedStatus sharedmodels.CheckStatus
	}{
		{name: "every run worked", changeOutputs: func(*simulationHarnessOutputs) {}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "the failed run had a fault", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "retry_exhausted")
			outputs.summary.Failures[0].FaultInjected = true
		}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "the failed run had no fault", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "workflow_failed")
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "one run with a fault and one without", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "retry_exhausted")
			simulationFailFire(outputs, 8, "workflow_failed")
			outputs.summary.Failures[0].FaultInjected = true
		}, expectedStatus: sharedmodels.CheckStatusFail},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			testCase.changeOutputs(fixture.nodeRunner.outputs)

			_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed)
			if assertion.Status != testCase.expectedStatus {
				t.Errorf("expected runs_succeed %s, got %s (%q)", testCase.expectedStatus, assertion.Status, assertion.Message)
			}
		})
	}
}

// T5 (S06-085): when label and exit code disagree it is a harness problem (error_infra, no assertion runs):
// failed with exit 0, completed with exit 4, failed with no failure behind it.
func TestSimulateLabelAndExitCodeThatDisagreeAreAHarnessProblem(t *testing.T) {
	testCases := []struct {
		name          string
		exitCode      int
		changeOutputs func(outputs *simulationHarnessOutputs)
	}{
		{name: "failed summary with exit 0", exitCode: 0, changeOutputs: func(outputs *simulationHarnessOutputs) {
			outputs.summary.Status = verifymodels.SimulationStatusFailed
		}},
		{name: "failed summary without a failed run behind it", exitCode: honestHarnessExitRunsFailed, changeOutputs: func(outputs *simulationHarnessOutputs) {
			outputs.summary.Status = verifymodels.SimulationStatusFailed
		}},
		{name: "completed summary with exit 4", exitCode: honestHarnessExitRunsFailed, changeOutputs: func(*simulationHarnessOutputs) {}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.nodeRunner.exitCode = testCase.exitCode
			testCase.changeOutputs(fixture.nodeRunner.outputs)

			layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected the problem in the layer, not an error, got %v", err)
			}
			if layer.Status != sharedmodels.CheckStatusErrorInfra {
				t.Errorf("expected error_infra, got %s (notes %v)", layer.Status, layer.Notes)
			}
			if len(fixture.savedRun(t, runID).Assertions) != 0 {
				t.Errorf("expected no assertion to run")
			}
		})
	}
}

// T5 (S06-089): a summary that says completed while its failures show a failed planned run (exit 0) still fails
// runs_succeed; Go does not trust the label.
func TestSimulateCompletedLabelWithAFailedPlannedRunStillFailsRunsSucceed(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	simulationFailFire(fixture.nodeRunner.outputs, 7, "workflow_failed")

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusFail {
		t.Errorf("expected the layer to fail, got %s", layer.Status)
	}
	assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed)
	if assertion.Status != sharedmodels.CheckStatusFail || !strings.Contains(assertion.Message, "14 of 15 runs worked") {
		t.Errorf("expected runs_succeed to fail with 14 of 15, got %s %q", assertion.Status, assertion.Message)
	}
}

// T6 (S06-104): exit 1 and exit 2 are read as before (aborted is error_infra, refused is unknown), and exit 3 or any
// other code is still error_infra. Only exit 4 is the new "ran, but runs failed".
func TestSimulateExitCodesOneTwoAndOthersKeepTheirMeaning(t *testing.T) {
	testCases := []struct {
		name             string
		exitCode         int
		expectedStatus   sharedmodels.CheckStatus
		expectedNotePart string
	}{
		{name: "exit 1 is aborted", exitCode: 1, expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "simulation aborted"},
		{name: "exit 2 is refused", exitCode: 2, expectedStatus: sharedmodels.CheckStatusUnknown, expectedNotePart: "the harness refused the input"},
		{name: "exit 5 is unknown to Go", exitCode: 5, expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "exited with code 5"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.nodeRunner.exitCode = testCase.exitCode
			fixture.nodeRunner.stderr = "boom\n"

			layer, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected the problem in the layer, got %v", err)
			}
			if layer.Status != testCase.expectedStatus || !simulationNotesContain(layer.Notes, testCase.expectedNotePart) {
				t.Errorf("expected %s with a note containing %q, got %s %v", testCase.expectedStatus, testCase.expectedNotePart, layer.Status, layer.Notes)
			}
		})
	}
}

// T5 (S06-089): a failed run that the summary counts but does not list has no known fault, so it fails runs_succeed.
func TestSimulateFailedRunMissingFromTheFailureListFailsRunsSucceed(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	simulationFailFire(fixture.nodeRunner.outputs, 7, "workflow_failed")
	fixture.nodeRunner.outputs.summary.Failures = []verifymodels.SimulationFailure{}

	_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed)
	if assertion.Status != sharedmodels.CheckStatusFail || assertion.Message != "Failed: 14 of 15 runs worked." {
		t.Errorf("expected runs_succeed to fail with the count only, got %s %q", assertion.Status, assertion.Message)
	}
}

// T4 (S06-047): five reasons show three problems and point to summary.json for the rest; a failure without a step or
// code shows the harness's reason; unanswered approvals are counted on their own; control characters are cleaned.
func TestSimulateManyFailureReasonsAreCutAndApprovalsAreCounted(t *testing.T) {
	fixture := honestFailedFixture(t, func(fire int) honestFailureCause {
		return honestFailureCause{text: "bad\x1b answer " + strings.Repeat("x", fire%5)}
	})
	fixture.nodeRunner.outputs.summary.Fires.WaitingApproval = 2

	_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	message := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed).Message
	for _, expectedPart := range []string{"First problem: workflow_failed: bad? answer x. 5 runs failed for the same reason.", "2 more problems are in summary.json.", "Runs that waited for an approval nobody gave: 2."} {
		if !strings.Contains(message, expectedPart) {
			t.Errorf("expected the message to contain %q, got %q", expectedPart, message)
		}
	}
	if strings.Count(message, "Next problem: ") != 2 {
		t.Errorf("expected three problems in all, got %q", message)
	}
}

// T4 (S06-047): the phase error and the block reason both carry the first problem, so `forge new` and the agent show it.
func TestSimulatePhaseErrorNamesTheFirstProblem(t *testing.T) {
	fixture := honestFailedFixture(t, honestSameCause)

	_, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	expectedText := "Failed: 0 of 24 runs worked. First problem: step `fetch_news`: http_500: the news source answered 500. 24 runs failed for the same reason."
	if err == nil || !strings.Contains(err.Error(), expectedText) {
		t.Errorf("expected the error to contain %q, got %v", expectedText, err)
	}
	if len(fixture.phaseService.blockReasons) != 1 || !strings.Contains(fixture.phaseService.blockReasons[0], expectedText) {
		t.Errorf("expected the block reason to contain %q, got %v", expectedText, fixture.phaseService.blockReasons)
	}
}
