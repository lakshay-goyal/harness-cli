package agentcommands_test

import (
	"context"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/types"
)

// slowToStopAgentService is an agent whose turn ends a moment after it was cancelled, like a tool that still writes how
// its phase ended.
type slowToStopAgentService struct {
	fakeAgentService
	started   chan struct{}
	turnEnded bool
}

// RunTurn waits for the cancel, works a little longer and then ends.
func (service *slowToStopAgentService) RunTurn(ctx context.Context, _ *types.Session, _ string, _ types.Prompter, _ types.Observer) error {
	close(service.started)
	<-ctx.Done()
	time.Sleep(50 * time.Millisecond)
	service.turnEnded = true
	return ctx.Err()
}

// D97: quitting during a turn waits until the cancelled turn ended, so that its phase_finished is in the event log.
func TestQuitWaitsForTheInterruptedTurn(t *testing.T) {
	agentService := &slowToStopAgentService{started: make(chan struct{})}
	model := agentcommands.NewSessionModel(types.SessionDependencies{
		AgentService: agentService, LoginService: &fakeLoginService{savedKey: "k"}, Model: "claude-opus-5-5",
		NewTurnContext: func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
	}, &agentcommands.MessageSender{})
	startTurn, isBatch := typeText(model, "build it")().(tea.BatchMsg)
	if !isBatch {
		t.Fatal("expected the prompt to start the turn and the spinner")
	}
	go startTurn[0]() // Bubble Tea runs the turn on its own goroutine too
	<-agentService.started

	model.WaitForInterruptedTurn(5 * time.Second)

	if !agentService.turnEnded {
		t.Error("expected the wait to last until the turn ended")
	}
}

// slowToStopSetupService is a helper install that ends a moment after it was cancelled, like npm.
type slowToStopSetupService struct {
	sessionSetupService
	started      chan struct{}
	installEnded bool
}

// RepairHelper waits for the cancel, works a little longer and then ends.
func (service *slowToStopSetupService) RepairHelper(ctx context.Context) error {
	close(service.started)
	<-ctx.Done()
	time.Sleep(50 * time.Millisecond)
	service.installEnded = true
	return ctx.Err()
}

// TU-7: quitting during the helper install waits until npm was stopped, like a turn.
func TestQuitWaitsForTheHelperInstall(t *testing.T) {
	setup := &slowToStopSetupService{started: make(chan struct{})}
	setup.items = sessionMissingHelperItems()
	setup.canRepair = true
	model := newScreenWithSetup(&fakeAgentService{}, &fakeLoginService{savedKey: "k"}, setup)
	model.Route(tea.KeyMsg{Type: tea.KeyUp})
	install, isBatch := model.Route(tea.KeyMsg{Type: tea.KeyEnter})().(tea.BatchMsg)
	if !isBatch {
		t.Fatal("expected a yes to start the install and the spinner")
	}
	go install[0]() // Bubble Tea runs the install on its own goroutine too
	<-setup.started

	model.WaitForInterruptedTurn(5 * time.Second)

	if !setup.installEnded {
		t.Error("expected the wait to last until the install ended")
	}
}

// D97: with no turn running there is nothing to wait for.
func TestQuitWithoutATurnDoesNotWait(t *testing.T) {
	model, cancelled := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	startedAt := time.Now()

	model.WaitForInterruptedTurn(5 * time.Second)

	if time.Since(startedAt) > time.Second || *cancelled != 0 {
		t.Errorf("expected no wait and no cancel, got %s and %d cancels", time.Since(startedAt), *cancelled)
	}
}
