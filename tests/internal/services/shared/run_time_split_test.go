package shared_test

import (
	"encoding/json"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
)

// Needs shared.SplitRunTime and types.RunTimeSplit (feature 012, slice 2).

// splitTestEvent builds a saved event of a run at an elapsed time.
func splitTestEvent(t *testing.T, runID string, eventType string, elapsedMS int64, payload any) types.Event {
	t.Helper()
	event, err := eventadapters.NewEvent(runID, eventType, payload)
	if err != nil {
		t.Fatalf("could not encode the payload: %v", err)
	}
	event.ElapsedMS = elapsedMS
	return event
}

// T4 (S08-023): the time of a run splits into working time and waiting time. The waiting is the sum of the ended
// questions, a cancelled one included; here 70 s in total, 60 s of it waiting.
func TestSplitRunTimeSeparatesWaitingFromWorking(t *testing.T) {
	events := []types.Event{
		splitTestEvent(t, "run-1", eventadapters.EventTypeRunStarted, 0, types.RunStartedData{ProfileName: "p", Model: "m"}),
		splitTestEvent(t, "run-1", eventadapters.EventTypeWaitingForUser, 1000, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateStarted}),
		splitTestEvent(t, "run-1", eventadapters.EventTypeWaitingForUser, 41000, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateEnded, Result: eventadapters.WaitResultAnswered, WaitedMS: 40000}),
		splitTestEvent(t, "run-1", eventadapters.EventTypeWaitingForUser, 42000, types.WaitingForUserData{QuestionID: "q2", State: eventadapters.WaitingStateStarted}),
		splitTestEvent(t, "run-1", eventadapters.EventTypeWaitingForUser, 62000, types.WaitingForUserData{QuestionID: "q2", State: eventadapters.WaitingStateEnded, Result: eventadapters.WaitResultCancelled, WaitedMS: 20000}),
		splitTestEvent(t, "run-1", eventadapters.EventTypeRunFinished, 70000, types.RunFinishedData{ProfileName: "p"}),
		splitTestEvent(t, "run-2", eventadapters.EventTypeWaitingForUser, 5, types.WaitingForUserData{QuestionID: "other", State: eventadapters.WaitingStateEnded, WaitedMS: 999999}),
	}

	split := shared.SplitRunTime(events, "run-1")

	if split.TotalMS != 70000 || split.WaitingMS != 60000 || split.WorkingMS != 10000 {
		t.Errorf("expected total 70000, waiting 60000, working 10000, got %+v", split)
	}
}

// T4: a run with no question has no waiting time; its working time is its whole time.
func TestSplitRunTimeWithoutQuestionsHasNoWaiting(t *testing.T) {
	events := []types.Event{
		{RunID: "run-1", Type: eventadapters.EventTypeRunStarted, Data: json.RawMessage(`{}`), ElapsedMS: 0},
		{RunID: "run-1", Type: eventadapters.EventTypeRunFinished, Data: json.RawMessage(`{}`), ElapsedMS: 5000},
	}

	split := shared.SplitRunTime(events, "run-1")

	if split.TotalMS != 5000 || split.WaitingMS != 0 || split.WorkingMS != 5000 {
		t.Errorf("expected 5000, 0 and 5000, got %+v", split)
	}
}
