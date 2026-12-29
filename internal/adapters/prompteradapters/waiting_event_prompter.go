package prompteradapters

import (
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// waitingEventPrompter wraps the prompter that asks a person and reports how long Forge waited for the answer.
type waitingEventPrompter struct {
	inner types.Prompter
	sink  types.EventSink
	runID func() string
	clock func() time.Time
}

// NewWaitingEventPrompter returns a prompter that asks like inner and sends two waiting_for_user events per question:
// one when the wait starts and one when it ends.
func NewWaitingEventPrompter(inner types.Prompter, sink types.EventSink, runID func() string, clock func() time.Time) types.Prompter {
	return &waitingEventPrompter{inner: inner, sink: sink, runID: runID, clock: clock}
}

// AsksPerson says what the inner prompter says: the wait is only measured, a person still answers.
func (prompter *waitingEventPrompter) AsksPerson() bool { return AsksPerson(prompter.inner) }

// AnswerFilePath says what the inner prompter says.
func (prompter *waitingEventPrompter) AnswerFilePath() string { return AnswerFilePath(prompter.inner) }

// AnswerForSlot says what the inner prompter says. Nobody waits, so there is no event.
func (prompter *waitingEventPrompter) AnswerForSlot(slotID string) ([]string, bool) {
	return AnswerForSlot(prompter.inner, slotID)
}

// Ask asks the inner prompter and returns its answer or error unchanged.
func (prompter *waitingEventPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	// 1. Say that Forge waits for the user now.
	startedAt := prompter.clock()
	prompter.emit(types.WaitingForUserData{QuestionID: question.ID, State: eventadapters.WaitingStateStarted})

	// 2. Wait for the answer.
	answer, askError := prompter.inner.Ask(question)

	// 3. Say that the wait is over, how it ended and how long it took.
	result := eventadapters.WaitResultAnswered
	if askError != nil {
		result = eventadapters.WaitResultCancelled
	}
	prompter.emit(types.WaitingForUserData{
		QuestionID: question.ID,
		State:      eventadapters.WaitingStateEnded,
		Result:     result,
		WaitedMS:   prompter.clock().Sub(startedAt).Milliseconds(),
	})
	return answer, askError
}

// emit sends one waiting_for_user event. A lost event never stops the question.
func (prompter *waitingEventPrompter) emit(data types.WaitingForUserData) {
	eventadapters.EmitBestEffort(prompter.sink, prompter.runID(), eventadapters.EventTypeWaitingForUser, data)
}
