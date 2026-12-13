package agentcommands

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/agentrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// newMemoryTestScreen builds the session screen with a real memory service on in-memory stores, and reflection on
// exit turned on. cancelled counts how often a turn or reflection was cancelled.
func newMemoryTestScreen(agentService *fakeAgentService) (*sessionModel, agent.MemoryService, *int) {
	memoryService := agent.NewMemoryService(agent.MemoryDependencies{
		GlobalMemoryRepository:  agentrepositories.NewMemoryRepository(storage.NewMemoryFileStore()),
		ProjectMemoryRepository: agentrepositories.NewMemoryRepository(storage.NewMemoryFileStore()),
		ForgeIndexRepository:    sharedrepositories.NewForgeIndexRepository(storage.NewMemoryFileStore()),
		SecretScanner:           shared.NewSecretScanner(),
		Logger:                  testutil.DiscardLogger(),
		CurrentTime:             testutil.FixedClock(),
	})
	model, cancelled := newTestScreen(agentService, &fakeLoginService{savedKey: "k"})
	model.dependencies.memoryService = memoryService
	model.dependencies.reflectOnExit = true
	return model, memoryService, cancelled
}

// finishTurn runs the turn the last prompt started and hands its result to the screen.
func finishTurn(t *testing.T, model *sessionModel) {
	t.Helper()
	model.route(runTurnCommand(t, model))
	model.pendingOutput = nil
}

// runReflection runs the reflection command (the first command of the batch; the second is the spinner) and
// returns its message.
func runReflection(t *testing.T, command tea.Cmd) reflectionFinishedMessage {
	t.Helper()
	if command == nil {
		t.Fatal("no reflection command was returned")
	}
	batch, isBatch := command().(tea.BatchMsg)
	if !isBatch || len(batch) == 0 {
		t.Fatal("the reflection command is not a batch")
	}
	message, isReflection := batch[0]().(reflectionFinishedMessage)
	if !isReflection {
		t.Fatal("the first command of the batch is not the reflection")
	}
	return message
}

func TestMemoryCommandShowsSavedEntriesOfBothScopes(t *testing.T) {
	model, memoryService, _ := newMemoryTestScreen(&fakeAgentService{})
	typeText(model, "/memory remember global fact prefers-typescript: wants every workflow in TypeScript")
	typeText(model, "/memory remember project procedure verify-first: run verify before deploy")
	model.pendingOutput = nil

	typeText(model, "/memory")

	output := printed(model)
	for _, want := range []string{"prefers-typescript", "wants every workflow in TypeScript", "verify-first", "Recent sessions"} {
		if !strings.Contains(output, want) {
			t.Fatalf("/memory output = %q, want %q in it", output, want)
		}
	}
	if len(memoryService.MemoryOverview().Sections[0].Notes) != 1 {
		t.Fatal("the global fact was not saved")
	}
}

func TestMemoryRememberTwiceUpdatesTheEntry(t *testing.T) {
	model, memoryService, _ := newMemoryTestScreen(&fakeAgentService{})
	typeText(model, "/memory remember project fact schedule: every morning at 8")

	typeText(model, "/memory remember project fact schedule: every morning at 9")

	notes := memoryService.MemoryOverview().Sections[2].Notes
	if len(notes) != 1 || notes[0].Description != "every morning at 9" || !strings.Contains(printed(model), "Updated") {
		t.Fatalf("project facts = %+v, output = %q; want one updated entry", notes, printed(model))
	}
}

func TestMemoryForgetDeletesTheEntry(t *testing.T) {
	model, memoryService, _ := newMemoryTestScreen(&fakeAgentService{})
	typeText(model, "/memory remember global procedure short-answers: keep answers short")

	typeText(model, "/memory forget global procedure short-answers")

	if len(memoryService.MemoryOverview().Sections[1].Notes) != 0 || !strings.Contains(printed(model), "Forgot") {
		t.Fatalf("output = %q; want the entry forgotten", printed(model))
	}
}

func TestMemoryCommandRefusesBadInput(t *testing.T) {
	testCases := []struct {
		name string
		line string
		want string
	}{
		{name: "remember without a description", line: "/memory remember global fact name-only", want: rememberUsage},
		{name: "forget without a name", line: "/memory forget global fact", want: forgetUsage},
		{name: "unknown scope", line: "/memory remember team fact name: description", want: "scope"},
		{name: "a secret", line: "/memory remember global fact key: sk-or-v1-0123456789abcdef0123456789abcdef0123456789abcdef", want: "secret"},
		{name: "forget a missing entry", line: "/memory forget project fact nothing-here", want: "nothing-here"},
		{name: "unknown sub-command", line: "/memory wipe", want: "Unknown /memory command wipe"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			model, _, _ := newMemoryTestScreen(&fakeAgentService{})

			typeText(model, testCase.line)

			if !strings.Contains(printed(model), testCase.want) {
				t.Fatalf("output = %q, want %q in it", printed(model), testCase.want)
			}
		})
	}
}

func TestMemoryCommandWithoutMemorySaysItIsOff(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})

	typeText(model, "/memory")

	if !strings.Contains(printed(model), memoryOffNotice) {
		t.Fatalf("output = %q, want %q", printed(model), memoryOffNotice)
	}
}

func TestExitAfterATurnReflectsFirstThenQuits(t *testing.T) {
	agentService := &fakeAgentService{reflectionOutcome: agent.ReflectionOutcome{Saved: 2, Forgotten: 1, Refused: []string{"remember global fact key: looks like a secret"}}}
	model, _, _ := newMemoryTestScreen(agentService)
	typeText(model, "build me a digest")
	finishTurn(t, model)

	command := typeText(model, "/exit")
	waitingToQuit := model.quitAfterPrinted
	model.route(runReflection(t, command))

	output := printed(model)
	if waitingToQuit || !model.quitAfterPrinted || agentService.reflections != 1 {
		t.Fatalf("quit before reflecting = %v, quit after = %v, reflections = %d", waitingToQuit, model.quitAfterPrinted, agentService.reflections)
	}
	if !strings.Contains(output, "2 saved, 0 updated, 1 forgotten") || !strings.Contains(output, "not saved: remember global fact key") {
		t.Fatalf("output = %q; want the counts and the refused change", output)
	}
}

func TestExitWithoutANewTurnQuitsWithoutReflecting(t *testing.T) {
	agentService := &fakeAgentService{}
	model, _, _ := newMemoryTestScreen(agentService)

	typeText(model, "/exit")

	if !model.quitAfterPrinted || agentService.reflections != 0 {
		t.Fatalf("quit = %v, reflections = %d; want a quit without a reflection", model.quitAfterPrinted, agentService.reflections)
	}
}

func TestExitWithReflectionOffQuitsWithoutReflecting(t *testing.T) {
	agentService := &fakeAgentService{}
	model, _, _ := newMemoryTestScreen(agentService)
	model.dependencies.reflectOnExit = false
	typeText(model, "build me a digest")
	finishTurn(t, model)

	typeText(model, "/exit")

	if !model.quitAfterPrinted || agentService.reflections != 0 {
		t.Fatalf("quit = %v, reflections = %d; want a quit without a reflection", model.quitAfterPrinted, agentService.reflections)
	}
}

func TestEscDuringTheExitReflectionSkipsItAndStillQuits(t *testing.T) {
	agentService := &fakeAgentService{reflectionError: agenterrors.NewErrAgentTurnCancelled()}
	model, _, cancelled := newMemoryTestScreen(agentService)
	typeText(model, "build me a digest")
	finishTurn(t, model)
	cancelledBefore := *cancelled

	command := typeText(model, "/exit")
	model.route(tea.KeyMsg{Type: tea.KeyEsc})
	model.route(runReflection(t, command))

	if *cancelled == cancelledBefore || !model.quitAfterPrinted || !strings.Contains(printed(model), "Skipped saving") {
		t.Fatalf("cancelled = %d, quit = %v, output = %q", *cancelled-cancelledBefore, model.quitAfterPrinted, printed(model))
	}
}

func TestClearAfterATurnReflectsThenStartsANewConversation(t *testing.T) {
	agentService := &fakeAgentService{reflectionError: agenterrors.NewErrReflectionFailed(errors.New("offline"))}
	model, _, _ := newMemoryTestScreen(agentService)
	typeText(model, "build me a digest")
	finishTurn(t, model)
	previousSession := model.session

	command := typeText(model, "/clear")
	sameSessionWhileReflecting := model.session == previousSession
	model.route(runReflection(t, command))

	if !sameSessionWhileReflecting || model.session == previousSession || model.quitAfterPrinted {
		t.Fatal("/clear did not reflect on the old session before starting a new one")
	}
	if !strings.Contains(printed(model), "offline") || !strings.Contains(printed(model), "Started a new conversation") {
		t.Fatalf("output = %q; want the reflection error and the new conversation", printed(model))
	}
}

func TestMemoryReflectRunsNowAndOnlyWhenThereIsSomethingNew(t *testing.T) {
	agentService := &fakeAgentService{reflectionOutcome: agent.ReflectionOutcome{}}
	model, _, _ := newMemoryTestScreen(agentService)
	model.dependencies.reflectOnExit = false
	typeText(model, "/memory reflect")
	nothingNew := printed(model)
	typeText(model, "build me a digest")
	finishTurn(t, model)

	command := typeText(model, "/memory reflect")
	model.route(runReflection(t, command))

	if !strings.Contains(nothingNew, "Nothing new") || agentService.reflections != 1 {
		t.Fatalf("first output = %q, reflections = %d", nothingNew, agentService.reflections)
	}
	if model.busy || model.quitAfterPrinted || !strings.Contains(printed(model), "Memory unchanged") {
		t.Fatalf("busy = %v, quit = %v, output = %q", model.busy, model.quitAfterPrinted, printed(model))
	}
}

func TestReflectionSummaryNamesWhatChanged(t *testing.T) {
	testCases := []struct {
		name    string
		outcome agent.ReflectionOutcome
		want    string
	}{
		{name: "skipped", outcome: agent.ReflectionOutcome{Skipped: true}, want: "Nothing new"},
		{name: "no change", outcome: agent.ReflectionOutcome{}, want: "Memory unchanged"},
		{name: "changes", outcome: agent.ReflectionOutcome{Saved: 1, Updated: 2, Forgotten: 3}, want: "1 saved, 2 updated, 3 forgotten. See"},
		{name: "everything declined", outcome: agent.ReflectionOutcome{Declined: 2}, want: "0 saved, 0 updated, 0 forgotten, 2 declined"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			summary := reflectionSummary(testCase.outcome)

			if !strings.Contains(summary, testCase.want) {
				t.Fatalf("summary = %q, want %q in it", summary, testCase.want)
			}
		})
	}
}

// approvalQuestion is a question like the one the reflection asks before it saves.
func approvalQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "reflection_changes", Text: "Forge proposes these memory changes. Save them?", Kind: sharedmodels.QuestionKindSingleChoice,
		Why:     "• save global fact prefers-typescript: wants every workflow in TypeScript",
		Options: []sharedmodels.QuestionOption{{Value: "all"}, {Value: "choose"}, {Value: "none"}}, Recommended: "all"}
}

func TestReflectionApprovalQuestionIsShownAndEnterApprovesBeforeQuitting(t *testing.T) {
	model, _, _ := newMemoryTestScreen(&fakeAgentService{})
	typeText(model, "build me a digest")
	finishTurn(t, model)
	typeText(model, "/exit")
	reply := make(chan questionReply, 1)

	model.route(questionMessage{question: approvalQuestion(), reply: reply})
	shownView := model.View()
	model.route(tea.KeyMsg{Type: tea.KeyEnter})
	answered := <-reply
	model.route(reflectionFinishedMessage{outcome: agent.ReflectionOutcome{Saved: 1}, next: afterReflectionQuit})

	if !strings.Contains(shownView, "Save them?") || !strings.Contains(shownView, "prefers-typescript") {
		t.Fatalf("view = %q; want the approval question with the proposed change", shownView)
	}
	if answered.err != nil || strings.Join(answered.answer.Values, ",") != "all" || !model.quitAfterPrinted {
		t.Fatalf("answer = %+v, quit = %v; want all approved, then a quit", answered, model.quitAfterPrinted)
	}
}

func TestEscOnTheReflectionApprovalQuestionSkipsSavingAndStillQuits(t *testing.T) {
	model, _, cancelled := newMemoryTestScreen(&fakeAgentService{})
	typeText(model, "build me a digest")
	finishTurn(t, model)
	typeText(model, "/exit")
	cancelledBefore := *cancelled
	reply := make(chan questionReply, 1)
	model.route(questionMessage{question: approvalQuestion(), reply: reply})

	model.route(tea.KeyMsg{Type: tea.KeyEsc})
	answered := <-reply
	model.route(reflectionFinishedMessage{err: agenterrors.NewErrAgentTurnCancelled(), next: afterReflectionQuit})

	if answered.err == nil || *cancelled == cancelledBefore {
		t.Fatalf("reply = %+v, cancelled = %d; want the question released and the reflection cancelled", answered, *cancelled-cancelledBefore)
	}
	if !model.quitAfterPrinted || !strings.Contains(printed(model), "Skipped saving") {
		t.Fatalf("quit = %v, output = %q", model.quitAfterPrinted, printed(model))
	}
}

func TestReflectionFinishingClosesAnOpenApprovalQuestion(t *testing.T) {
	model, _, _ := newMemoryTestScreen(&fakeAgentService{})
	reply := make(chan questionReply, 1)
	model.route(questionMessage{question: approvalQuestion(), reply: reply})

	model.route(reflectionFinishedMessage{next: afterReflectionNothing})

	answered := <-reply
	var inputClosed *sharederrors.ErrPromptInputClosed
	if !errors.As(answered.err, &inputClosed) || model.question != nil {
		t.Fatalf("reply = %+v, want ErrPromptInputClosed and no open panel", answered)
	}
}

func TestReflectionPrompterGivesUpWhenTheReflectionIsCancelled(t *testing.T) {
	question := approvalQuestion()
	agentService := &fakeAgentService{reflectionQuestion: &question}
	model, _, _ := newMemoryTestScreen(agentService)
	typeText(model, "build me a digest")
	finishTurn(t, model)
	command := typeText(model, "/exit")
	batch, isBatch := command().(tea.BatchMsg)
	if !isBatch {
		t.Fatal("the reflection command is not a batch")
	}
	finished := make(chan tea.Msg, 1)
	go func() { finished <- batch[0]() }()

	model.route(tea.KeyMsg{Type: tea.KeyEsc})
	message, _ := (<-finished).(reflectionFinishedMessage)

	var inputClosed *sharederrors.ErrPromptInputClosed
	if !errors.As(message.err, &inputClosed) || message.next != afterReflectionQuit {
		t.Fatalf("message = %+v; want the waiting approval question given up and the quit kept", message)
	}
}

func TestMemoryRememberNeverEchoesTheTypedDescriptionIntoTheScrollback(t *testing.T) {
	model, _, _ := newMemoryTestScreen(&fakeAgentService{})

	typeText(model, "/memory remember global fact key: sk-or-v1-0123456789abcdef0123456789abcdef0123456789abcdef")

	output := printed(model)
	if strings.Contains(output, "sk-or") || !strings.Contains(output, "/memory remember global fact …") || !strings.Contains(output, "secret") {
		t.Fatalf("output = %q; want the line echoed without the key, then the refusal", output)
	}
}

func TestReflectionRefusalLinesAreDrawnWithoutEscapeSequences(t *testing.T) {
	model, _, _ := newMemoryTestScreen(&fakeAgentService{})

	model.route(reflectionFinishedMessage{outcome: agent.ReflectionOutcome{Refused: []string{"rem\x1b[31member global fact: refused"}}})

	if strings.Contains(printed(model), "\x1b") || !strings.Contains(printed(model), "global fact: refused") {
		t.Fatalf("output = %q; want the escape sequence dropped", printed(model))
	}
}

func TestLoginFinishingDuringAReflectionSwitchesTheModelOnlyAfterItEnds(t *testing.T) {
	model, _, _ := newMemoryTestScreen(&fakeAgentService{})
	typeText(model, "build me a digest")
	finishTurn(t, model)
	typeText(model, "/memory reflect")

	model.route(loginFinishedMessage{maskedKey: "sk-or-…abcd", model: "openai/gpt-6", framework: "typescript"})
	modelWhileBusy := model.session.Model
	model.route(reflectionFinishedMessage{next: afterReflectionNothing})

	if modelWhileBusy != "claude-opus-5-5" || model.session.Model != "openai/gpt-6" || !strings.Contains(printed(model), "model openai/gpt-6") {
		t.Fatalf("model while busy = %q, after = %q, output = %q", modelWhileBusy, model.session.Model, printed(model))
	}
}
