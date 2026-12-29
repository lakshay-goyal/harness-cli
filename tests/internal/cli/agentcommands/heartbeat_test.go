package agentcommands_test

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/eventadapters"
	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// heartbeatTestClock is a clock the test moves by hand.
type heartbeatTestClock struct {
	mutex sync.Mutex
	now   time.Time
}

func newHeartbeatTestClock() *heartbeatTestClock {
	return &heartbeatTestClock{now: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}
}
func (clock *heartbeatTestClock) current() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.now
}
func (clock *heartbeatTestClock) advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.now = clock.now.Add(duration)
}

func heartbeatEvent(t *testing.T, eventType string, payload any) types.Event {
	t.Helper()
	event, err := eventadapters.NewEvent("run-heartbeat", eventType, payload)
	if err != nil {
		t.Fatal(err)
	}
	return event
}

func newHeartbeatScreen(t *testing.T, clock *heartbeatTestClock, agentService types.AgentService) *agentcommands.SessionModel {
	t.Helper()
	return agentcommands.NewSessionModel(types.SessionDependencies{
		AgentService: agentService, LoginService: &fakeLoginService{savedKey: "k"}, Model: "claude-opus-5-5",
		NewTurnContext: func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
		CurrentTime:    clock.current,
	}, &agentcommands.MessageSender{})
}

// T8 (S08-029, S08-072): 30 silent seconds in the chat print a heartbeat with the label of the last event, and
// waiting for the user stops it.
func TestChatScreenPrintsAHeartbeatAfterFifteenSilentSeconds(t *testing.T) {
	clock := newHeartbeatTestClock()
	model := newHeartbeatScreen(t, clock, &fakeAgentService{})
	typeText(model, "go")
	model.PendingOutput = nil
	model.Route(types.AgentEventMessage{Event: heartbeatEvent(t, eventadapters.EventTypeProgress, types.ProgressData{Label: "reading pages", Done: 2, Total: 6})})

	clock.advance(14 * time.Second)
	model.Route(types.SessionTickMessage{})
	if strings.Contains(printed(model), shared.HeartbeatPhrase) {
		t.Fatalf("expected no heartbeat before 15 s, got %q", printed(model))
	}
	clock.advance(16 * time.Second)
	model.Route(types.SessionTickMessage{})
	heartbeat := printed(model)
	if !strings.Contains(heartbeat, shared.HeartbeatPhrase) || !strings.Contains(heartbeat, "reading pages") || !strings.Contains(heartbeat, "30 s") {
		t.Fatalf("expected a heartbeat with the label and 30 s, got %q", heartbeat)
	}

	model.Route(types.AgentEventMessage{Event: heartbeatEvent(t, eventadapters.EventTypeWaitingForUser, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateStarted})})
	model.PendingOutput = nil
	clock.advance(120 * time.Second)
	model.Route(types.SessionTickMessage{})
	if strings.Contains(printed(model), shared.HeartbeatPhrase) {
		t.Fatalf("expected no heartbeat while waiting for the user, got %q", printed(model))
	}
	model.Route(types.AgentEventMessage{Event: heartbeatEvent(t, eventadapters.EventTypeWaitingForUser, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateEnded, Result: eventadapters.WaitResultAnswered, WaitedMS: 120000})})
	clock.advance(15 * time.Second)
	model.Route(types.SessionTickMessage{})
	if !strings.Contains(printed(model), shared.HeartbeatPhrase) {
		t.Fatalf("expected a heartbeat again after the answer, got %q", printed(model))
	}
}

// T8 (S08-080): the live status line shows phase, label, seconds and total cost, and unknown cost says unknown.
func TestChatScreenShowsTheStatusLine(t *testing.T) {
	clock := newHeartbeatTestClock()
	model := newHeartbeatScreen(t, clock, &fakeAgentService{})
	typeText(model, "go")
	model.Route(types.AgentEventMessage{Event: heartbeatEvent(t, eventadapters.EventTypePhaseStarted, types.PhaseStartedData{Phase: "design"})})
	model.Route(types.AgentEventMessage{Event: heartbeatEvent(t, eventadapters.EventTypeProgress, types.ProgressData{Label: "planning", Done: 1, Total: 1})})
	clock.advance(12 * time.Second)

	beforeUsage := model.View()
	if !strings.Contains(beforeUsage, "total unknown") || strings.Contains(beforeUsage, "$0.00") {
		t.Errorf("expected total unknown before the first usage, got %q", beforeUsage)
	}
	model.Route(types.ModelCallFinishedMessage{Usage: types.SessionUsage{CostUSD: 0.11}})

	view := model.View()
	if !strings.Contains(view, "Design      planning (12 s)      total $0.11") {
		t.Errorf("expected the status line in the view, got %q", view)
	}
	if !strings.Contains(view, "(12s") {
		t.Errorf("expected the spinner to use the injected clock at 12 s, got %q", view)
	}

	model.Route(types.ModelCallFinishedMessage{Usage: types.SessionUsage{HasUnknownCost: true}})
	unknownView := model.View()
	if !strings.Contains(unknownView, "total unknown") || strings.Contains(unknownView, "$0.00") {
		t.Errorf("expected total unknown without $0.00, got %q", unknownView)
	}
}

// notifyingWriter records output and signals every write, so a test can wait for a heartbeat line.
type notifyingWriter struct {
	mutex   sync.Mutex
	buffer  bytes.Buffer
	written chan string
}

func newNotifyingWriter() *notifyingWriter {
	return &notifyingWriter{written: make(chan string, 32)}
}

func (writer *notifyingWriter) Write(data []byte) (int, error) {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	count, err := writer.buffer.Write(data)
	select {
	case writer.written <- string(data):
	default:
	}
	return count, err
}

func (writer *notifyingWriter) String() string {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	return writer.buffer.String()
}

// blockingPrintAgent waits until the test releases it and emitted the events it was given.
type blockingPrintAgent struct {
	printModeAgent
	started chan struct{}
	release chan struct{}
}

func (agentService *blockingPrintAgent) RunTurn(_ context.Context, _ *types.Session, _ string, _ types.Prompter, observer types.Observer) error {
	close(agentService.started)
	<-agentService.release
	observer.TextDelta("done")
	return nil
}

// T8: `forge -p` prints a heartbeat after 15 silent seconds too.
func TestPrintModePrintsAHeartbeatAfterFifteenSilentSeconds(t *testing.T) {
	clock := newHeartbeatTestClock()
	ticks := make(chan time.Time, 1)
	events := shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor())
	agentService := &blockingPrintAgent{started: make(chan struct{}), release: make(chan struct{})}
	agentService.events = events
	rootCommand := &cobra.Command{Use: "forge"}
	agentcommands.AttachSession(rootCommand, types.SessionServices{
		AgentService: agentService, LoginService: &fakeLoginService{savedKey: "k"}, EventObserver: events,
		Model: "claude-opus-5-5", ProjectDirectory: "/project", CurrentTime: clock.current, HeartbeatTicks: ticks,
	})
	output := newNotifyingWriter()
	rootCommand.SetArgs([]string{"-p", "build it"})
	rootCommand.SetIn(strings.NewReader(""))
	rootCommand.SetOut(output)
	rootCommand.SetErr(&bytes.Buffer{})
	rootCommand.SilenceErrors, rootCommand.SilenceUsage = true, true
	done := make(chan error, 1)
	go func() { done <- rootCommand.Execute() }()
	<-agentService.started

	clock.advance(30 * time.Second)
	ticks <- clock.current()
	select {
	case line := <-output.written:
		if !strings.Contains(line, shared.HeartbeatPhrase) || !strings.Contains(line, "30 s") {
			t.Errorf("expected a heartbeat line, got %q", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected a heartbeat line in forge -p")
	}
	close(agentService.release)
	if err := <-done; err != nil {
		t.Fatalf("expected -p to finish, got %v", err)
	}
	if !strings.Contains(output.String(), "done") {
		t.Errorf("expected the answer in the output, got %q", output.String())
	}
}

// R-5: phase_started derives a fresh label from the phase, and phase_finished clears the phase and label.
func TestStatusLineResetsLabelOnPhaseStartAndClearsOnPhaseFinished(t *testing.T) {
	clock := newHeartbeatTestClock()
	model := newHeartbeatScreen(t, clock, &fakeAgentService{})
	typeText(model, "go")
	model.Route(types.AgentEventMessage{Event: heartbeatEvent(t, eventadapters.EventTypeProgress, types.ProgressData{Label: "old work", Done: 1, Total: 1})})
	if !strings.Contains(model.View(), "old work") {
		t.Fatalf("expected the old progress label, got %q", model.View())
	}

	model.Route(types.AgentEventMessage{Event: heartbeatEvent(t, eventadapters.EventTypePhaseStarted, types.PhaseStartedData{Phase: "research"})})
	startedView := model.View()
	if strings.Contains(startedView, "old work") || !strings.Contains(startedView, "Research") || !strings.Contains(startedView, "research (") {
		t.Errorf("expected the label reset to the started phase, got %q", startedView)
	}

	model.Route(types.AgentEventMessage{Event: heartbeatEvent(t, eventadapters.EventTypePhaseFinished, types.PhaseFinishedData{Phase: "research", Result: eventadapters.PhaseResultPassed})})
	finishedView := model.View()
	if strings.Contains(finishedView, "Research") || !strings.Contains(finishedView, "Forge") || !strings.Contains(finishedView, "working (0 s)") {
		t.Errorf("expected the phase and label cleared after the end, got %q", finishedView)
	}
}

// waitingPrintAgent asks one terminal question before it finishes.
type waitingPrintAgent struct {
	printModeAgent
}

func (agentService *waitingPrintAgent) RunTurn(_ context.Context, _ *types.Session, _ string, prompter types.Prompter, observer types.Observer) error {
	_, err := prompter.Ask(sharedmodels.Question{ID: "name", Text: "Your name?", Kind: sharedmodels.QuestionKindFreeText})
	return err
}

// R-7: `forge -p` pauses its heartbeat while the terminal prompter waits for an answer.
func TestPrintModePausesTheHeartbeatWhileThePrompterWaits(t *testing.T) {
	clock := newHeartbeatTestClock()
	ticks := make(chan time.Time, 4)
	events := shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor())
	agentService := &waitingPrintAgent{}
	agentService.events = events
	rootCommand := &cobra.Command{Use: "forge"}
	agentcommands.AttachSession(rootCommand, types.SessionServices{
		AgentService: agentService, LoginService: &fakeLoginService{savedKey: "k"}, EventObserver: events,
		Model: "claude-opus-5-5", ProjectDirectory: "/project", CurrentTime: clock.current, HeartbeatTicks: ticks,
	})
	inputRead, inputWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer inputRead.Close()
	defer inputWrite.Close()
	output := newNotifyingWriter()
	rootCommand.SetArgs([]string{"-p", "ask me"})
	rootCommand.SetIn(inputRead)
	rootCommand.SetOut(output)
	rootCommand.SetErr(&bytes.Buffer{})
	rootCommand.SilenceErrors, rootCommand.SilenceUsage = true, true
	done := make(chan error, 1)
	go func() { done <- rootCommand.Execute() }()

	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(output.String(), "Your name?") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(output.String(), "Your name?") {
		t.Fatalf("expected the question in the output, got %q", output.String())
	}
	clock.advance(30 * time.Second)
	ticks <- clock.current()
	time.Sleep(50 * time.Millisecond)
	if strings.Contains(output.String(), shared.HeartbeatPhrase) {
		t.Fatalf("expected no heartbeat while waiting for the answer, got %q", output.String())
	}
	if _, err := inputWrite.WriteString("Alice\n"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("expected -p to finish, got %v", err)
	}
}

// streamingPrintAgent streams one piece of text every time the test releases it.
type streamingPrintAgent struct {
	printModeAgent
	pieces  chan string
	written chan struct{}
}

func (agentService *streamingPrintAgent) RunTurn(_ context.Context, _ *types.Session, _ string, _ types.Prompter, observer types.Observer) error {
	for piece := range agentService.pieces {
		if strings.HasPrefix(piece, "thought") {
			observer.ReasoningDelta(piece)
		} else {
			observer.TextDelta(piece)
		}
		agentService.written <- struct{}{}
	}
	return nil
}

// 013 TU-6: 60 seconds of steady thoughts and text print no heartbeat in forge -p. 15 silent seconds after it print one.
func TestPrintModeStreamedTextIsASignOfLife(t *testing.T) {
	clock := newHeartbeatTestClock()
	ticks := make(chan time.Time)
	agentService := &streamingPrintAgent{pieces: make(chan string), written: make(chan struct{})}
	rootCommand := &cobra.Command{Use: "forge"}
	agentcommands.AttachSession(rootCommand, types.SessionServices{
		AgentService: agentService, EventObserver: discardEventLogForSetup(), CurrentTime: clock.current, HeartbeatTicks: ticks,
	})
	output := newNotifyingWriter()
	rootCommand.SetArgs([]string{"-p", "write a long answer"})
	rootCommand.SetIn(strings.NewReader(""))
	rootCommand.SetOut(output)
	rootCommand.SetErr(&bytes.Buffer{})
	done := make(chan error, 1)
	go func() { done <- rootCommand.Execute() }()

	for _, piece := range []string{"thought 1 ", "thought 2 ", "thought 3 ", "text 1 ", "text 2 ", "text 3 "} {
		clock.advance(10 * time.Second)
		agentService.pieces <- piece
		<-agentService.written
		// The second tick is taken only after the first was handled, so the output is complete here.
		ticks <- clock.current()
		ticks <- clock.current()
	}
	if strings.Contains(output.String(), shared.HeartbeatPhrase) {
		t.Errorf("output = %q, want no heartbeat while text streams", output.String())
	}

	clock.advance(shared.HeartbeatInterval)
	ticks <- clock.current()
	ticks <- clock.current()
	if !strings.Contains(output.String(), shared.HeartbeatPhrase) {
		t.Errorf("output = %q, want a heartbeat after 15 silent seconds", output.String())
	}
	close(agentService.pieces)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
