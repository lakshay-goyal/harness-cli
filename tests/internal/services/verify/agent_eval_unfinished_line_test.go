package verify_test

import (
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"
)

// halfOutcomeCheckLine is an outcome_check with passed=false whose append was cut: Forge was killed while it wrote it.
func halfOutcomeCheckLine(runID string) string {
	return `{"at":"2026-11-28T09:10:00Z","run_id":"` + runID + `","type":"outcome_check","data":{"assertion":"labels_saved","passed":fal`
}

// appendHalfLine adds text without a line break at the end of runs/<logRunID>/events.jsonl.
func appendHalfLine(t *testing.T, store interface {
	AppendFile(relativePath string, data []byte) error
}, logRunID string, text string) {
	t.Helper()

	if err := store.AppendFile(sharedrepositories.RunFilePath(logRunID, sharedrepositories.RunEventsFileName), []byte(text)); err != nil {
		t.Fatalf("could not append the half line: %v", err)
	}
}

// F05: an agent eval run whose log ends with a half-written failed outcome_check is never scored on the checks that are
// left: it is infra. A half line cut before its run id makes every run of that log infra. When the run ran again in
// another log, that new record is scored.
func TestAnAgentEvalRunWithAHalfWrittenLastEventIsInfra(t *testing.T) {
	testCases := []struct {
		name            string
		halfLine        func(runID string) string
		runAgain        bool
		expectedInfra   bool
		expectedChecked bool
	}{
		{name: "half outcome_check names the run", halfLine: halfOutcomeCheckLine, expectedInfra: true},
		{name: "half line cut before its run id", halfLine: func(string) string { return `{"at":"2026-11-28T09:10:00Z","ru` },
			expectedInfra: true},
		{name: "the run ran again in another log", halfLine: halfOutcomeCheckLine, runAgain: true, expectedChecked: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newVerifyLadderTrajectoryRig(t)
			runID := verify.AgentEvalRunID(rig.specHash, "triage", "c1")
			rig.appendEvent(t, runID, eventadapters.EventTypeToolCall, verifyLadderToolCall("t1"))
			rig.appendEvent(t, runID, eventadapters.EventTypeRunFinished, types.RunFinishedData{StopReason: "completed"})
			appendHalfLine(t, rig.forgeStore, runID, testCase.halfLine(runID))
			if testCase.runAgain {
				rig.eventRepository = sharedrepositories.NewEventRepository(rig.forgeStore, "verify-again")
				rig.appendEvent(t, runID, eventadapters.EventTypeRunFinished, types.RunFinishedData{StopReason: "completed"})
				rig.appendEvent(t, runID, verify.OutcomeCheckEventType, types.OutcomeCheckEventData{Assertion: "labels_saved", Passed: true})
			}

			trajectories, err := rig.collect(t, "triage")

			if err != nil || len(trajectories) != 1 || trajectories[0].RunID != runID {
				t.Fatalf("expected one trajectory of %s, got %+v (%v)", runID, trajectories, err)
			}
			isInfra := trajectories[0].InfraReason != ""
			if isInfra != testCase.expectedInfra {
				t.Errorf("infra = %v (%q), want %v", isInfra, trajectories[0].InfraReason, testCase.expectedInfra)
			}
			if testCase.expectedInfra && !strings.Contains(trajectories[0].InfraReason, "never finished") {
				t.Errorf("expected the reason to name the unfinished line, got %q", trajectories[0].InfraReason)
			}
			if trajectories[0].Outcome.Checked != testCase.expectedChecked {
				t.Errorf("outcome checked = %v, want %v", trajectories[0].Outcome.Checked, testCase.expectedChecked)
			}
		})
	}
}

// F05: a recorded run whose log ends with a half-written line is not counted as recorded, so verify runs it again;
// a run whose log ends cleanly is not run again.
func TestVerifyRunsAnAgentEvalRunAgainWhenItsLastEventIsHalfWritten(t *testing.T) {
	fixture := newVerifyLadderAgentFixture(t)
	fixture.saveEvalCases(t, "evals/triage/cases.jsonl", "c1", "c2")
	brokenRunID := verify.AgentEvalRunID(fixture.specHash(t), "triage", "c1")
	cleanRunID := verify.AgentEvalRunID(fixture.specHash(t), "triage", "c2")
	fixture.appendEvent(t, brokenRunID)
	fixture.appendEvent(t, cleanRunID)
	appendHalfLine(t, fixture.forgeStore, brokenRunID, halfOutcomeCheckLine(brokenRunID))

	_, err := fixture.run(t, requests.VerifyRequest{})

	if err != nil {
		t.Fatalf("expected a pass, got %v", err)
	}
	if !reflect.DeepEqual(verifyLadderAgentCaseIDs(fixture.agentEvalRunner), []string{"c1"}) {
		t.Errorf("expected only c1 run again, got %v", verifyLadderAgentCaseIDs(fixture.agentEvalRunner))
	}
}
