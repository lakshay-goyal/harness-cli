package agentcommands_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/types"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
)

// discardEventLog is an event log that keeps nothing.
type discardEventLog struct{}

func (discardEventLog) Emit(types.Event) error { return nil }

func (discardEventLog) ListEvents(string) ([]types.Event, error) { return nil, nil }

func (discardEventLog) FindOpenPhases() []types.OpenPhase { return nil }

func (discardEventLog) AppendEvent(types.Event) error                    { return nil }
func (discardEventLog) FindSession(string) (*types.SessionRecord, error) { return nil, nil }

// printModeAgent streams reasoning and text, calls one tool whose own agent emits an event, and records the model
// it was given.
type printModeAgent struct {
	events     types.ObservedEventLogService
	usedModel  string
	turnError  error
	gotPrompts []string
}

func (service *printModeAgent) NewSession(model string) *types.Session {
	service.usedModel = model
	return &types.Session{Model: model}
}

func (service *printModeAgent) RunTurn(_ context.Context, _ *types.Session, prompt string, _ types.Prompter, observer types.Observer) error {
	service.gotPrompts = append(service.gotPrompts, prompt)
	observer.ReasoningDelta("check the project")
	observer.TextDelta("Building now.")
	call := types.ToolCall{ID: "c1", Name: "run_build", Arguments: "{}"}
	observer.ToolStarted(call)
	toolData := json.RawMessage(`{"tool_name":"write_file","input":{}}`)
	_ = service.events.Emit(types.Event{Type: eventadapters.EventTypeToolCall, Data: toolData})
	noticeData := json.RawMessage(`{"text":"Framework: crewai (from your login)","notice":true}`)
	_ = service.events.Emit(types.Event{Type: eventadapters.EventTypeAssistantText, Data: noticeData})
	modelTextData := json.RawMessage(`{"text":"a phase agent talks to itself"}`)
	_ = service.events.Emit(types.Event{Type: eventadapters.EventTypeAssistantText, Data: modelTextData})
	observer.ToolFinished(call, types.ToolResult{Text: "built 3 nodes"})
	return service.turnError
}

func (service *printModeAgent) ToolNames() []string { return nil }

func (service *printModeAgent) CompactSession(context.Context, *types.Session, requests.CompactConversationRequest) (types.CompactionOutcome, error) {
	return types.CompactionOutcome{Skipped: true}, nil
}

func (service *printModeAgent) ReflectOnSession(context.Context, *types.Session, types.Prompter) (types.ReflectionOutcome, error) {
	return types.ReflectionOutcome{Skipped: true}, nil
}

// newSessionRoot builds a bare root command with the session attached, like root_command.go does.
func newSessionRoot(agentService types.AgentService, events types.ObservedEventLogService) *cobra.Command {
	rootCommand := &cobra.Command{Use: "forge"}
	agentcommands.AttachSession(rootCommand, types.SessionServices{AgentService: agentService, LoginService: &fakeLoginService{savedKey: "k"},
		EventObserver: events, Model: "claude-opus-5-5", ProjectDirectory: "/project"})
	return rootCommand
}

func TestPrintModePrintsReasoningToolCallsAndProgress(t *testing.T) {
	events := shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor())
	agentService := &printModeAgent{events: events}

	result := clitest.RunCommand(t, newSessionRoot(agentService, events), "", "-p", "build a digest", "--model", "anthropic/claude-sonnet-5.5")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("exit = %d, stderr = %q", result.ExitCode, result.Stderr)
	}
	for _, want := range []string{"Thinking", "check the project", "Building now.", "Run build", "write_file", "Framework: crewai (from your login)\n", "built 3 nodes"} {
		if !strings.Contains(result.Stdout, want) {
			t.Fatalf("stdout = %q, want %q in it", result.Stdout, want)
		}
	}
	if strings.Contains(result.Stdout, "a phase agent talks to itself") {
		t.Errorf("stdout = %q, want no text of a phase's own agent", result.Stdout)
	}
	if agentService.usedModel != "anthropic/claude-sonnet-5.5" || agentService.gotPrompts[0] != "build a digest" {
		t.Fatalf("model = %q, prompts = %v", agentService.usedModel, agentService.gotPrompts)
	}
}

func TestPrintModeExitsWithTheTurnsError(t *testing.T) {
	events := shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor())
	agentService := &printModeAgent{events: events, turnError: sharederrors.NewErrNotLoggedIn("/project")}

	result := clitest.RunCommand(t, newSessionRoot(agentService, events), "", "-p", "go")

	if result.ExitCode == sharederrors.ExitCodeSuccess || !strings.Contains(result.Stderr, "login") {
		t.Fatalf("exit = %d, stderr = %q; want the not-logged-in error", result.ExitCode, result.Stderr)
	}
}

func TestBareForgeWithoutATerminalShowsTheHelp(t *testing.T) {
	events := shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor())
	agentService := &printModeAgent{events: events}

	result := clitest.RunCommand(t, newSessionRoot(agentService, events), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess || !strings.Contains(result.Stdout, "--print") || len(agentService.gotPrompts) != 0 {
		t.Fatalf("exit = %d, stdout = %q; want the help and no turn", result.ExitCode, result.Stdout)
	}
}

func TestUpdatePrintsOneQueuedBlockAtATimeInOrder(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.Print("first")

	_, firstCommand := model.Update(types.SubEventMessage{})
	model.Print("second")
	_, whileBusy := model.Update(types.SubEventMessage{})
	_, secondCommand := model.Update(types.PrintDoneMessage{})

	if firstCommand == nil || whileBusy != nil || secondCommand == nil || len(model.PendingOutput) != 0 {
		t.Fatalf("first = %v, while busy = %v, second = %v, pending = %v", firstCommand != nil, whileBusy != nil, secondCommand != nil, model.PendingOutput)
	}
}
