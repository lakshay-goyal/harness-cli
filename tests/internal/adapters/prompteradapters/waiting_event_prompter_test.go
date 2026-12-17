package prompteradapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Needs prompteradapters.NewWaitingEventPrompter and WaitingForUserData (feature 012, slice 2).

// waitingTestRunID is the run id of the waiting events.
const waitingTestRunID = "run-20261128T090000-wait01"

// waitingTestClock is a clock the fake user moves by hand.
type waitingTestClock struct{ current time.Time }

func (clock *waitingTestClock) now() time.Time { return clock.current }

// slowUserPrompter takes the clock forward while it "waits for the user", then answers or fails.
type slowUserPrompter struct {
	clock     *waitingTestClock
	thinkTime time.Duration
	err       error
}

// Ask moves the clock and returns the programmed answer or error.
func (prompter *slowUserPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.clock.current = prompter.clock.current.Add(prompter.thinkTime)
	if prompter.err != nil {
		return sharedmodels.Answer{}, prompter.err
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{"yes"}}, nil
}

// waitingEventsOf decodes the waiting_for_user events of a sink.
func waitingEventsOf(t *testing.T, sink *testutil.RecordingEventSink) []types.WaitingForUserData {
	t.Helper()
	waiting := []types.WaitingForUserData{}
	for _, event := range sink.Events {
		if event.Type != eventadapters.EventTypeWaitingForUser {
			continue
		}
		var data types.WaitingForUserData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("event data is not WaitingForUserData: %s", event.Data)
		}
		waiting = append(waiting, data)
	}
	return waiting
}

// T4 (S08-020, S08-023): a question gives a start event, then an end event that carries the time the user took.
func TestWaitingEventPrompterSendsStartAndEndWithTheWaitingTime(t *testing.T) {
	clock := &waitingTestClock{current: testutil.FixedTime}
	sink := &testutil.RecordingEventSink{}
	inner := &slowUserPrompter{clock: clock, thinkTime: 90 * time.Second}
	prompter := prompteradapters.NewWaitingEventPrompter(inner, sink, func() string { return waitingTestRunID }, clock.now)

	answer, err := prompter.Ask(sharedmodels.Question{ID: "q-autonomy", Text: "How much may run without you?"})

	if err != nil || answer.QuestionID != "q-autonomy" || len(answer.Values) != 1 {
		t.Fatalf("expected the inner answer unchanged, got %+v, %v", answer, err)
	}
	waiting := waitingEventsOf(t, sink)
	if len(waiting) != 2 {
		t.Fatalf("expected two waiting_for_user events, got %+v", waiting)
	}
	if waiting[0].QuestionID != "q-autonomy" || waiting[0].State != eventadapters.WaitingStateStarted {
		t.Errorf("expected a started event for q-autonomy, got %+v", waiting[0])
	}
	if waiting[1].QuestionID != "q-autonomy" || waiting[1].State != eventadapters.WaitingStateEnded ||
		waiting[1].Result != eventadapters.WaitResultAnswered || waiting[1].WaitedMS != 90000 {
		t.Errorf("expected an ended event: answered after 90000 ms, got %+v", waiting[1])
	}
	for _, event := range sink.Events {
		if event.RunID != waitingTestRunID {
			t.Errorf("expected the run id on %s, got %q", event.Type, event.RunID)
		}
	}
}

// T4: a question that is cancelled still ends the waiting, with the result cancelled and the time so far; the
// error comes back unchanged.
func TestWaitingEventPrompterEndsTheWaitingWhenTheQuestionIsCancelled(t *testing.T) {
	clock := &waitingTestClock{current: testutil.FixedTime}
	sink := &testutil.RecordingEventSink{}
	inner := &slowUserPrompter{clock: clock, thinkTime: 20 * time.Second, err: context.Canceled}
	prompter := prompteradapters.NewWaitingEventPrompter(inner, sink, func() string { return waitingTestRunID }, clock.now)

	_, err := prompter.Ask(sharedmodels.Question{ID: "q-cancelled", Text: "Ready?"})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected the inner error unchanged, got %v", err)
	}
	waiting := waitingEventsOf(t, sink)
	if len(waiting) != 2 || waiting[1].State != eventadapters.WaitingStateEnded {
		t.Fatalf("expected a started and an ended event, got %+v", waiting)
	}
	if waiting[1].Result != eventadapters.WaitResultCancelled || waiting[1].WaitedMS != 20000 {
		t.Errorf("expected cancelled after 20000 ms, got %+v", waiting[1])
	}
}

// T4: a sink that fails never fails the question.
func TestWaitingEventPrompterIgnoresAFailingSink(t *testing.T) {
	clock := &waitingTestClock{current: testutil.FixedTime}
	sink := &testutil.RecordingEventSink{FailOnCall: 1}
	inner := &slowUserPrompter{clock: clock}
	prompter := prompteradapters.NewWaitingEventPrompter(inner, sink, func() string { return waitingTestRunID }, clock.now)

	answer, err := prompter.Ask(sharedmodels.Question{ID: "q1", Text: "Ready?"})

	if err != nil || answer.QuestionID != "q1" {
		t.Errorf("expected the answer although an event was not saved, got %+v, %v", answer, err)
	}
}
