package simulate_test

// Tests of the honest simulation result (feature 012, slice 3, S06 Part 2). This file is new on purpose: it needs
// names that do not exist yet (verifymodels.SimulationStatusFailed, verifymodels.AssertionRunsSucceed and the
// SimulationFailure fields NodeID, ErrorCode and FaultInjected), so it fails to compile until they are added.

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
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

// honestFaultsOnRequest is the default simulation with faults on: only then can a failure be one an injected fault caused.
func honestFaultsOnRequest() requests.SimulateRequest {
	return requests.SimulateRequest{Window: requests.DefaultSimulationWindow, Faults: true, Seed: 1}
}

// honestFaultText is the text of the injected error in these tests.
const honestFaultText = "news.rows.read failed with status 429"

// honestExcuseFailure gives a failure the label, the step, the error and the fault details of an injected fault.
func honestExcuseFailure(failure *verifymodels.SimulationFailure) {
	failure.NodeID = "fetch_news"
	failure.ErrorCode = "retry_exhausted"
	failure.Message = "RetryExhaustedError: gave up after 4 attempts: " + honestFaultText
	failure.FaultInjected = true
	failure.Fault = &verifymodels.SimulationFailureFault{
		NodeID: "fetch_news", Kind: verifymodels.FaultKindTooManyRequests, Connector: "news", Operation: "rows.read", Message: honestFaultText,
	}
}

// T4 (S06-048): a run whose failed planned runs were all caused by an injected fault passes runs_succeed; a failed run
// without a fault fails it, even when other failed runs had one. Go checks the details itself (D34 d): the label alone,
// a fault in another step, or an error that is not the injected one does not excuse a failure.
func TestSimulateRunsSucceedIgnoresRunsWithInjectedFaults(t *testing.T) {
	testCases := []struct {
		name           string
		changeOutputs  func(outputs *simulationHarnessOutputs)
		expectedStatus sharedmodels.CheckStatus
	}{
		{name: "every run worked", changeOutputs: func(*simulationHarnessOutputs) {}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "the failed run had a fault", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "retry_exhausted")
			honestExcuseFailure(&outputs.summary.Failures[0])
		}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "a wrapped error that carries the fault's text", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "uncaught_error")
			honestExcuseFailure(&outputs.summary.Failures[0])
			outputs.summary.Failures[0].Message = honestFaultText + "; wrapped by: Error: could not read the news"
		}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "a wrapped error that lost the fault's text", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "uncaught_error")
			honestExcuseFailure(&outputs.summary.Failures[0])
			outputs.summary.Failures[0].Message = "Error: could not read the news"
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the failed run has only the label", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "retry_exhausted")
			outputs.summary.Failures[0].FaultInjected = true
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the fault hit another step", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "retry_exhausted")
			honestExcuseFailure(&outputs.summary.Failures[0])
			outputs.summary.Failures[0].NodeID = "guard"
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the error is not the injected one", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "uncaught_error")
			honestExcuseFailure(&outputs.summary.Failures[0])
			outputs.summary.Failures[0].Message = "TypeError: rows is undefined"
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the fault has no error text", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "retry_exhausted")
			honestExcuseFailure(&outputs.summary.Failures[0])
			outputs.summary.Failures[0].Fault.Message = ""
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the label says no fault", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "retry_exhausted")
			honestExcuseFailure(&outputs.summary.Failures[0])
			outputs.summary.Failures[0].FaultInjected = false
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the failed run had no fault", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "workflow_failed")
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "one run with a fault and one without", changeOutputs: func(outputs *simulationHarnessOutputs) {
			simulationFailFire(outputs, 7, "retry_exhausted")
			simulationFailFire(outputs, 8, "workflow_failed")
			honestExcuseFailure(&outputs.summary.Failures[0])
		}, expectedStatus: sharedmodels.CheckStatusFail},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			testCase.changeOutputs(fixture.nodeRunner.outputs)

			_, runID, err := fixture.build().Simulate(context.Background(), honestFaultsOnRequest())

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

// honestUnsafeWriteKey is the idempotency key of the write that was killed in the tests of D41.
const honestUnsafeWriteKey = "newsletter:run-7:send_email:0"

// honestExcuseKilledWrite makes a failure the stop after a kill: the write was killed, its replay is unsafe, and the
// resumed run stopped at that same write.
func honestExcuseKilledWrite(failure *verifymodels.SimulationFailure) {
	failure.Reason = "unresolved"
	failure.NodeID = "send_email"
	failure.ErrorCode = "idempotency_error"
	failure.Message = `IdempotencyError: effect for key "` + honestUnsafeWriteKey + `" in node send_email may already have happened; replay is unsafe`
	failure.FaultInjected = true
	failure.Fault = &verifymodels.SimulationFailureFault{
		NodeID: "send_email", Kind: verifymodels.FaultKindKill, Connector: "smtp", Operation: "send",
		Message: "simulated process kill at fire 7, attempt 1, call 2", Replay: "unsafe", IdempotencyKey: honestUnsafeWriteKey,
	}
}

// Feature 012, D41: a run killed at a write with replay "unsafe" stops on purpose at that write, so that nothing is
// sent twice. Only exactly that is excused; Go checks every detail itself, and any other failure after a kill counts.
func TestSimulateExcusesOnlyTheStopAtTheKilledUnsafeWrite(t *testing.T) {
	testCases := []struct {
		name           string
		changeFailure  func(failure *verifymodels.SimulationFailure)
		expectedStatus sharedmodels.CheckStatus
	}{
		{name: "the stop at the killed write", changeFailure: func(*verifymodels.SimulationFailure) {}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "another step failed", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.NodeID = "guard" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "another error at the same step", changeFailure: func(failure *verifymodels.SimulationFailure) {
			failure.Message = "TypeError: guard is broken"
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "another error that quotes the key", changeFailure: func(failure *verifymodels.SimulationFailure) {
			failure.Message = `TypeError: cannot read "` + honestUnsafeWriteKey + `"`
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "another reason", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.Reason = "workflow_failed" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the error is about another write", changeFailure: func(failure *verifymodels.SimulationFailure) {
			failure.Fault.IdempotencyKey = "newsletter:run-7:send_email:1"
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "no key", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.Fault.IdempotencyKey = "" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the write is safe to repeat", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.Fault.Replay = "safe" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the killed call was no write", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.Fault.Replay = "" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the label says no fault", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.FaultInjected = false }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "only the text of the kill", changeFailure: func(failure *verifymodels.SimulationFailure) {
			failure.Reason = "retry_exhausted"
			failure.Message = failure.Fault.Message
		}, expectedStatus: sharedmodels.CheckStatusFail},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			simulationFailFire(fixture.nodeRunner.outputs, 7, "unresolved")
			failure := &fixture.nodeRunner.outputs.summary.Failures[0]
			honestExcuseKilledWrite(failure)
			testCase.changeFailure(failure)

			_, runID, err := fixture.build().Simulate(context.Background(), honestFaultsOnRequest())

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

// honestExcuseTimedOutWrite makes a failure the stop after a timeout: the write timed out, its replay is unsafe, and the
// retry stopped at that same write.
func honestExcuseTimedOutWrite(failure *verifymodels.SimulationFailure) {
	honestExcuseKilledWrite(failure)
	failure.Fault.Kind = verifymodels.FaultKindTimeout
	failure.Fault.Message = "news.create_post timed out after 30000 ms"
}

// Feature 012, D57: a timeout at a write with replay "unsafe" ends in the same correct stop as a kill. Only exactly that
// is excused; every detail is checked, and the same counter-cases as for the kill stay failures.
func TestSimulateExcusesOnlyTheStopAtTheTimedOutUnsafeWrite(t *testing.T) {
	testCases := []struct {
		name           string
		changeFailure  func(failure *verifymodels.SimulationFailure)
		expectedStatus sharedmodels.CheckStatus
	}{
		{name: "the stop at the timed out write", changeFailure: func(*verifymodels.SimulationFailure) {}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "another step failed", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.NodeID = "guard" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "another error at the same step", changeFailure: func(failure *verifymodels.SimulationFailure) {
			failure.Message = "TypeError: guard is broken"
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "another reason", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.Reason = "workflow_failed" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the error is about another write", changeFailure: func(failure *verifymodels.SimulationFailure) {
			failure.Fault.IdempotencyKey = "newsletter:run-7:send_email:1"
		}, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "no key", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.Fault.IdempotencyKey = "" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the write is safe to repeat", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.Fault.Replay = "safe" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the timed out call was no write", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.Fault.Replay = "" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the fault hit another step", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.Fault.NodeID = "guard" }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "the label says no fault", changeFailure: func(failure *verifymodels.SimulationFailure) { failure.FaultInjected = false }, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "a too many requests fault claims an unsafe write", changeFailure: func(failure *verifymodels.SimulationFailure) {
			failure.Fault.Kind = verifymodels.FaultKindTooManyRequests
		}, expectedStatus: sharedmodels.CheckStatusFail},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			simulationFailFire(fixture.nodeRunner.outputs, 7, "unresolved")
			failure := &fixture.nodeRunner.outputs.summary.Failures[0]
			honestExcuseTimedOutWrite(failure)
			testCase.changeFailure(failure)

			_, runID, err := fixture.build().Simulate(context.Background(), honestFaultsOnRequest())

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

// honestExcuseEveryFailure makes every failure one that an injected fault caused.
func honestExcuseEveryFailure(outputs *simulationHarnessOutputs) {
	for index := range outputs.summary.Failures {
		honestExcuseFailure(&outputs.summary.Failures[index])
	}
}

// D34 b, d: a run in which no planned run worked fails, whatever the faults, and also when the harness says completed.
func TestSimulateWithoutOneWorkingRunFailsWhateverTheFaults(t *testing.T) {
	testCases := []struct {
		name     string
		exitCode int
		status   string
	}{
		{name: "the harness says failed", exitCode: honestHarnessExitRunsFailed, status: verifymodels.SimulationStatusFailed},
		{name: "the harness says completed", exitCode: 0, status: verifymodels.SimulationStatusCompleted},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := honestFailedFixture(t, honestSameCause)
			honestExcuseEveryFailure(fixture.nodeRunner.outputs)
			fixture.nodeRunner.exitCode = testCase.exitCode
			fixture.nodeRunner.outputs.summary.Status = testCase.status

			layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if layer.Status != sharedmodels.CheckStatusFail {
				t.Fatalf("expected the layer to fail, got %s (notes %v)", layer.Status, layer.Notes)
			}
			message := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed).Message
			expectedMessage := "Failed: 0 of 24 runs worked. First problem: step `fetch_news`: retry_exhausted: RetryExhaustedError: gave up after 4 attempts: " + honestFaultText + ". 24 runs failed for the same reason."
			if message != expectedMessage {
				t.Errorf("expected %q, got %q", expectedMessage, message)
			}
		})
	}
}

// D34 b: a window without a planned run proves nothing, so "0 of 0 runs" fails.
func TestSimulateWithoutAPlannedRunFails(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.nodeRunner.exitCode = honestHarnessExitRunsFailed
	fixture.nodeRunner.outputs = simulationEmptyRunOutputs()
	fixture.nodeRunner.outputs.summary.Status = verifymodels.SimulationStatusFailed

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusFail {
		t.Fatalf("expected the layer to fail, got %s (notes %v)", layer.Status, layer.Notes)
	}
	message := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed).Message
	if message != "Failed: 0 of 0 runs worked. No run was planned in this time window, so nothing was tested." {
		t.Errorf("unexpected message %q", message)
	}
}

// The numbers in the message add up to the failed runs: the runs a fault made fail are counted on their own.
func TestSimulateFailureCountsIncludeTheRunsWithAFault(t *testing.T) {
	fixture := honestFailedFixture(t, honestSameCause)
	outputs := fixture.nodeRunner.outputs
	outputs.summary.Fires = verifymodels.SimulationFireCounts{Planned: 25, Succeeded: 1, Failed: 24}
	for index := 0; index < 21; index++ {
		honestExcuseFailure(&outputs.summary.Failures[index])
	}

	_, runID, err := fixture.build().Simulate(context.Background(), honestFaultsOnRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	message := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed).Message
	expectedMessage := "Failed: 1 of 25 runs worked. First problem: step `fetch_news`: http_500: the news source answered 500. 3 runs failed for the same reason. An injected fault made 21 more runs fail."
	if message != expectedMessage {
		t.Errorf("expected %q, got %q", expectedMessage, message)
	}
}

// The runs_succeed result names the step of the first problem, in the saved run and in the layer the fix loop reads.
func TestSimulateRunsSucceedNamesTheStepOfTheFirstProblem(t *testing.T) {
	fixture := honestFailedFixture(t, honestTwoCauses)
	honestExcuseFailure(&fixture.nodeRunner.outputs.summary.Failures[0])
	fixture.nodeRunner.outputs.summary.Failures[0].NodeID = "other_step"
	fixture.nodeRunner.outputs.summary.Failures[0].Fault.NodeID = "other_step"

	layer, runID, err := fixture.build().Simulate(context.Background(), honestFaultsOnRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed)
	if assertion.NodeID != "fetch_news" {
		t.Errorf("expected the step fetch_news, got %q", assertion.NodeID)
	}
	if len(layer.Simulation.Failures) == 0 || layer.Simulation.Failures[0].NodeID != "fetch_news" {
		t.Errorf("expected the layer's first failure to name fetch_news, got %+v", layer.Simulation.Failures)
	}
}

// D34 c: an already built project refuses the plan key it does not know; Forge says to build again instead.
func TestSimulateWithAProjectThatDoesNotKnowThePlanSaysToBuildAgain(t *testing.T) {
	testCases := []struct {
		name       string
		cron       string
		unknownKey string
	}{
		{name: "several runs", cron: "0 9 * * *", unknownKey: "from_fire"},
		{name: "one run", cron: "0 9 * * 1", unknownKey: "skip_unsafe_writes"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.specService.spec.Trigger.Cron = testCase.cron
			fixture.nodeRunner.exitCode = 2
			fixture.nodeRunner.stderr = "simulation: invalid fault plan: faults[0]." + testCase.unknownKey + ": unknown key\n"

			run, err := fixture.build().SimulatePhase(context.Background(), requests.SimulateRequest{Window: "7d", Faults: true, Seed: 1})

			if run == nil {
				t.Fatalf("expected the run back, got %v", err)
			}
			layer, runID := run.Layer, run.RunID
			expectedNote := `the built project is older than this version of Forge and does not know its fault plan; build it again (run_build), then run the simulation again (run_simulation)`
			if layer.Status != sharedmodels.CheckStatusUnknown || !simulationNotesContain(layer.Notes, expectedNote) {
				t.Errorf("expected unknown with the note %q, got %s %v", expectedNote, layer.Status, layer.Notes)
			}
			if err == nil || !strings.Contains(err.Error(), expectedNote) || strings.Contains(err.Error(), "not tried") {
				t.Errorf("expected the error line to say build again and nothing about faults, got %v", err)
			}
			if simulationNotesContain(layer.Notes, "unknown key") {
				t.Errorf("expected no raw harness text, got %v", layer.Notes)
			}
			planBytes, err := fixture.forgeStore.ReadFile("sim/fault-plans/" + runID + ".json")
			if err != nil || !strings.Contains(string(planBytes), `"`+testCase.unknownKey+`"`) {
				t.Errorf("expected the plan to use the key %s, so an old project refuses it, got %s (%v)", testCase.unknownKey, planBytes, err)
			}
		})
	}
}

// D34 c: a window with one run tries only the kill, and the result says so. Any other window, and a run without faults,
// has no such note.
func TestSimulateSaysWhichFaultsAWindowWithOneRunDidNotTry(t *testing.T) {
	expectedNote := "the faults 429 (too many requests) and timeout were not tried, because the time window has only one run; use a longer window to try them"
	testCases := []struct {
		name         string
		cron         string
		faults       bool
		expectedNote bool
	}{
		{name: "weekly with faults", cron: "0 9 * * 1", faults: true, expectedNote: true},
		{name: "weekly without faults", cron: "0 9 * * 1", faults: false, expectedNote: false},
		{name: "daily with faults", cron: "0 9 * * *", faults: true, expectedNote: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.specService.spec.Trigger.Cron = testCase.cron
			fixture.nodeRunner.outputs.summary.FaultsInjected = map[string]int{verifymodels.FaultKindKill: 1}

			layer, runID, err := fixture.build().Simulate(context.Background(), requests.SimulateRequest{Window: "7d", Faults: testCase.faults, Seed: 1})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if simulationNotesContain(layer.Notes, expectedNote) != testCase.expectedNote {
				t.Errorf("expected the note: %v, got %v", testCase.expectedNote, layer.Notes)
			}
			if savedNotes := fixture.savedRun(t, runID).Layer.Notes; simulationNotesContain(savedNotes, expectedNote) != testCase.expectedNote {
				t.Errorf("expected the note in the saved run: %v, got %v", testCase.expectedNote, savedNotes)
			}
		})
	}
}

// Feature 012, D41: when the only run had no call at which a kill could be tried, the note and untried_faults say so.
func TestSimulateSaysWhenTheKillOfTheOnlyRunWasNotTried(t *testing.T) {
	testCases := []struct {
		name             string
		cron             string
		faults           bool
		kills            int
		expectedUntried  []string
		expectedKillInfo bool
	}{
		{name: "one run, no kill", cron: "0 9 * * 1", faults: true, expectedUntried: []string{"429", "timeout", "kill"}, expectedKillInfo: true},
		{name: "one run with the kill", cron: "0 9 * * 1", faults: true, kills: 1, expectedUntried: []string{"429", "timeout"}},
		{name: "one run without faults", cron: "0 9 * * 1"},
		{name: "several runs, no kill", cron: "0 9 * * *", faults: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.specService.spec.Trigger.Cron = testCase.cron
			fixture.nodeRunner.outputs.summary.FaultsInjected = map[string]int{verifymodels.FaultKindKill: testCase.kills}

			layer, runID, err := fixture.build().Simulate(context.Background(), requests.SimulateRequest{Window: "7d", Faults: testCase.faults, Seed: 1})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if untried := fixture.savedRun(t, runID).UntriedFaults; !reflect.DeepEqual(untried, testCase.expectedUntried) {
				t.Errorf("expected untried_faults %v, got %v", testCase.expectedUntried, untried)
			}
			expectedNote := "the faults 429 (too many requests), timeout and kill were not tried, because the time window has only one run and that run had no safe call left for the kill; use a longer window to try them"
			if simulationNotesContain(layer.Notes, expectedNote) != testCase.expectedKillInfo {
				t.Errorf("expected the note about the kill: %v, got %v", testCase.expectedKillInfo, layer.Notes)
			}
		})
	}
}

// The error line gives the reason of an inconclusive result, also when the note about untried faults is there too.
func TestSimulatePhaseOfOneRunNamesTheUnknownCheckAndNotTheUntriedFaults(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.specService.spec.Trigger.Cron = "0 9 * * 1"
	fixture.nodeRunner.outputs = simulationOutputsForTimes([]time.Time{time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)}) // the one Monday run, as the schedule plans
	fixture.nodeRunner.outputs.summary.FaultsInjected = map[string]int{verifymodels.FaultKindKill: 1}
	fixture.intentService.intent.SuccessCriteria = []intakemodels.SuccessCriterion{{ID: "SC1", Text: "replies feel human", Check: intakemodels.CriterionCheckSimulatedClock}}

	run, err := fixture.build().SimulatePhase(context.Background(), requests.SimulateRequest{Window: "7d", Faults: true, Seed: 1})

	if run == nil || run.Layer.Status != sharedmodels.CheckStatusUnknown {
		t.Fatalf("expected an inconclusive run, got %+v (%v)", run, err)
	}
	if err == nil || !strings.Contains(err.Error(), "SC1") || strings.Contains(err.Error(), "not tried") {
		t.Errorf("expected the error line to name SC1, got %v", err)
	}
	if !simulationNotesContain(run.Layer.Notes, "were not tried") {
		t.Errorf("expected the note about untried faults too, got %v", run.Layer.Notes)
	}
}

// Review F04: Forge does not trust the counts of summary.json alone. They must agree with the finished events of the
// transcript, and the planned count with the schedule over the simulated window.
func TestSimulateNoLostItemsComparesTheSummaryWithTheTranscriptAndTheSchedule(t *testing.T) {
	testCases := []struct {
		name            string
		changeOutputs   func(outputs *simulationHarnessOutputs)
		expectedStatus  sharedmodels.CheckStatus
		expectedMessage string
	}{
		{name: "everything agrees", changeOutputs: func(*simulationHarnessOutputs) {}, expectedStatus: sharedmodels.CheckStatusPass},
		{name: "the transcript shows a failed run the summary does not count", changeOutputs: func(outputs *simulationHarnessOutputs) {
			at := outputs.ledger[6].At
			outputs.transcript[6] = simulationFireFinished(7, 7, at, 1, verifymodels.FireStatusFailed)
		}, expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "transcript.jsonl shows 14 runs that worked and 1 that failed, but summary.json says 15 and 0"},
		{name: "the summary counts a failure the transcript does not show", changeOutputs: func(outputs *simulationHarnessOutputs) {
			outputs.summary.Fires.Succeeded = 14
			outputs.summary.Fires.Failed = 1
		}, expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "transcript.jsonl shows 15 runs that worked and 0 that failed, but summary.json says 14 and 1"},
		{name: "the planned count is not the schedule's", changeOutputs: func(outputs *simulationHarnessOutputs) {
			outputs.summary.Fires = verifymodels.SimulationFireCounts{Planned: 14, Succeeded: 14}
			outputs.transcript = outputs.transcript[:14]
		}, expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "summary.json says 14 runs were planned, but the schedule has 15 in this window"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			testCase.changeOutputs(fixture.nodeRunner.outputs)

			_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionNoLostItems)
			if assertion.Status != testCase.expectedStatus || !strings.Contains(assertion.Message, testCase.expectedMessage) {
				t.Errorf("expected %s with %q, got %s with %q", testCase.expectedStatus, testCase.expectedMessage, assertion.Status, assertion.Message)
			}
		})
	}
}

// Review F05: with faults off nothing was injected, so a failure that the summary blames on a fault is excused by nothing.
func TestSimulateWithFaultsOffExcusesNoFailure(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	simulationFailFire(fixture.nodeRunner.outputs, 7, "retry_exhausted")
	honestExcuseFailure(&fixture.nodeRunner.outputs.summary.Failures[0])
	fixture.nodeRunner.exitCode = honestHarnessExitRunsFailed
	fixture.nodeRunner.outputs.summary.Status = verifymodels.SimulationStatusFailed

	_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionRunsSucceed)
	if assertion.Status != sharedmodels.CheckStatusFail || !strings.Contains(assertion.Message, "step `fetch_news`") {
		t.Errorf("expected runs_succeed to fail on the failure, got %s %q", assertion.Status, assertion.Message)
	}
}
