package agentcommands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// routeEvent gives the screen every message it gets for one event that belongs to no phase.
func routeEvent(t *testing.T, model *agentcommands.SessionModel, eventType string, payload any) {
	t.Helper()
	event, err := eventadapters.NewEvent("run-1", eventType, payload)
	if err != nil {
		t.Fatalf("could not build the %s event: %v", eventType, err)
	}
	for _, message := range agentcommands.ScreenMessagesOf(event) {
		model.Route(message)
	}
}

// routeFinishedRun gives the screen the run_finished event of one agent run, with the phase the event log gave it.
func routeFinishedRun(t *testing.T, model *agentcommands.SessionModel, phase string, usage types.Usage) {
	t.Helper()
	event, err := eventadapters.NewEvent("run-1", eventadapters.EventTypeRunFinished, types.RunFinishedData{SessionID: "s", StopReason: "completed", Usage: usage})
	if err != nil {
		t.Fatalf("could not build the run_finished event: %v", err)
	}
	event.Phase = phase
	for _, message := range agentcommands.ScreenMessagesOf(event) {
		model.Route(message)
	}
}

// lastPrinted runs a slash command and returns only what it printed.
func lastPrinted(model *agentcommands.SessionModel, line string) string {
	model.PendingOutput = nil
	typeText(model, line)
	return printed(model)
}

// CB-1: $0.02 of chat and a $3.00 build are $3.02, in the status line, in the footer and in /cost.
func TestThePhaseCostIsPartOfTheTotal(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "build it")
	model.Route(types.ModelCallFinishedMessage{Usage: types.SessionUsage{PromptTokens: 100, CompletionTokens: 20, CostUSD: 0.02}})
	routeEvent(t, model, eventadapters.EventTypePhaseStarted, types.PhaseStartedData{Phase: "build"})
	costUSD := 3.0

	routeFinishedRun(t, model, "build", types.Usage{Model: "m", InputTokens: 9000, OutputTokens: 1000, CostUSD: costUSD, CostSource: types.CostSourceOpenRouterCost})
	// The same call of the agent core also has a model_call event. It must not count twice.
	routeEvent(t, model, eventadapters.EventTypeModelCall, types.ModelCallData{Role: "build_node", Provider: eventadapters.ModelProviderCore,
		InputTokens: 9000, OutputTokens: 1000, Result: eventadapters.ModelCallResultOK, CostUSD: &costUSD, CostSource: types.CostSourceOpenRouterCost})

	if view := model.View(); strings.Count(view, "$3.02") != 2 {
		t.Errorf("view = %q, want $3.02 in the status line and in the footer", view)
	}
	model.Route(types.TurnFinishedMessage{})
	costLines := lastPrinted(model, "/cost")
	for _, want := range []string{"100 tokens in · ↓ 20 tokens out · $0.02", "Build · ↑ 9.0k tokens in · ↓ 1.0k tokens out · $3.00", "Total · $3.02"} {
		if !strings.Contains(costLines, want) {
			t.Errorf("/cost printed %q, want %q in it", costLines, want)
		}
	}
}

// CB-1: several runs of one phase share a line, and the estimate and unknown marks reach the total.
func TestThePhaseCostKeepsItsMarks(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.Route(types.ModelCallFinishedMessage{Usage: types.SessionUsage{CostUSD: 0.5}})
	routeEvent(t, model, eventadapters.EventTypePhaseStarted, types.PhaseStartedData{Phase: "research"})
	routeFinishedRun(t, model, "research", types.Usage{InputTokens: 10, OutputTokens: 5, CostUSD: 1, CostSource: types.CostSourceOpenRouterListPrice})
	routeFinishedRun(t, model, "research", types.Usage{InputTokens: 10, OutputTokens: 5, CostUSD: 1, CostSource: types.CostSourceOpenRouterCost})
	routeEvent(t, model, eventadapters.EventTypePhaseFinished, types.PhaseFinishedData{Phase: "research", Result: eventadapters.PhaseResultPassed})
	routeFinishedRun(t, model, "", types.Usage{InputTokens: 700, OutputTokens: 100, CostSource: types.CostSourceUnknown})

	costLines := lastPrinted(model, "/cost")

	for _, want := range []string{"Research · ↑ 20 tokens in · ↓ 10 tokens out · $2.00 (estimate)", "Outside a phase · ↑ 700 tokens in · ↓ 100 tokens out · unknown (800 tokens)",
		"Total · $2.50 (estimate) + unknown (800 tokens)"} {
		if !strings.Contains(costLines, want) {
			t.Errorf("/cost printed %q, want %q in it", costLines, want)
		}
	}
	if strings.Count(costLines, "Research") != 1 {
		t.Errorf("/cost printed %q, want one line for research", costLines)
	}
}

// CB-1: a phase that waits for the person goes on in the next turn, or after a restart of Forge, without a second
// phase_started event. All its runs share its line in /cost.
func TestAPhaseThatGoesOnInTheNextTurnKeepsItsCostLine(t *testing.T) {
	const phaseStarted, runFinished = eventadapters.EventTypePhaseStarted, eventadapters.EventTypeRunFinished
	fileStore := storage.NewMemoryFileStore()
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	firstForge := openObservedLog(fileStore, model)
	typeText(model, "design it")
	emitToLog(t, firstForge, phaseStarted, types.PhaseStartedData{Phase: "design"})
	emitToLog(t, firstForge, runFinished, finishedRunOf(1))
	model.Route(types.TurnFinishedMessage{})

	typeText(model, "change the design")
	emitToLog(t, firstForge, runFinished, finishedRunOf(2))
	model.Route(types.TurnFinishedMessage{})

	costLines := lastPrinted(model, "/cost")
	if !strings.Contains(costLines, "Design · ↑ 10 tokens in · ↓ 2 tokens out · $3.00") || strings.Contains(costLines, "Outside a phase") {
		t.Errorf("/cost printed %q, want one line for design with $3.00", costLines)
	}

	restartedModel, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	restartedForge := openObservedLog(fileStore, restartedModel)
	emitToLog(t, restartedForge, runFinished, finishedRunOf(4))

	if costLines := lastPrinted(restartedModel, "/cost"); !strings.Contains(costLines, "Design · ↑ 5 tokens in · ↓ 1 tokens out · $4.00") {
		t.Errorf("after a restart /cost printed %q, want the run under design", costLines)
	}
}

// openObservedLog builds the event log of one Forge process on the saved files. The screen hears every event of it.
func openObservedLog(fileStore types.FileStore, model *agentcommands.SessionModel) types.ObservedEventLogService {
	redactor := shared.NewPassThroughEventRedactor()
	eventLog := shared.NewEventLogService(sharedrepositories.NewEventRepository(fileStore), sharedrepositories.NewSessionRepository(fileStore),
		&testutil.RecordingBuildCostRecorder{}, redactor, sharedrepositories.NewEventTextRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
	observedLog := shared.NewObservedEventLogService(eventLog, redactor)
	observedLog.SetListener(func(event types.Event) {
		for _, message := range agentcommands.ScreenMessagesOf(event) {
			model.Route(message)
		}
	})
	return observedLog
}

// emitToLog sends one event to the log.
func emitToLog(t *testing.T, eventLog types.EventSink, eventType string, payload any) {
	t.Helper()
	if err := eventadapters.EmitPayload(eventLog, "run-1", eventType, payload); err != nil {
		t.Fatalf("could not emit %s: %v", eventType, err)
	}
}

// finishedRunOf is an agent run of 5 tokens in, 1 out and the given cost.
func finishedRunOf(costUSD float64) types.RunFinishedData {
	return types.RunFinishedData{SessionID: "s", StopReason: "completed",
		Usage: types.Usage{Model: "m", InputTokens: 5, OutputTokens: 1, CostUSD: costUSD, CostSource: types.CostSourceOpenRouterCost}}
}

// CB-1: /clear starts the totals again, the cost of the phases included.
func TestClearForgetsThePhaseCost(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	routeFinishedRun(t, model, "", types.Usage{CostUSD: 3, CostSource: types.CostSourceOpenRouterCost})

	typeText(model, "/clear")

	if usage := model.SessionUsage(); len(usage.PhaseCosts) != 0 || strings.Contains(model.View(), "$3") {
		t.Errorf("usage = %+v, view = %q; want no phase cost", usage, model.View())
	}
}
