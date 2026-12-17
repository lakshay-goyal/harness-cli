package agent_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/services/agent"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// recordingPhaseRuns records how every tool call ended.
type recordingPhaseRuns struct {
	types.PhaseRunReporter
	runErrors      []error
	cancelledCalls int
}

// EndRun records the error and whether the call was cancelled.
func (phaseRuns *recordingPhaseRuns) EndRun(ctx context.Context, runError error) {
	phaseRuns.runErrors = append(phaseRuns.runErrors, runError)
	if ctx.Err() != nil {
		phaseRuns.cancelledCalls++
	}
}

// D97: in a chat and in forge -p every tool call tells how it ended, so a phase that Esc or Ctrl-C stopped gets its
// phase_finished although no command ends.
func TestToolboxReportsHowEveryToolCallEnded(t *testing.T) {
	phaseRuns := &recordingPhaseRuns{}
	facetError := errors.New("research stopped")
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		PhaseService:           &fakeResearchPhaseService{log: &researchCallLog{}},
		PhaseRuns:              phaseRuns,
		IntentService:          &fakeResearchIntentService{},
		ResearchFacetService:   &fakeResearchFacetService{log: &researchCallLog{}, runError: facetError},
		SavedAnswerService:     newTestSavedAnswerService(),
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
		Logger:                 testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	toolbox.Run(ctx, types.ToolCall{ID: "call", Name: "run_research", Arguments: "{}"}, nil)

	if len(phaseRuns.runErrors) != 1 || !errors.Is(phaseRuns.runErrors[0], facetError) || phaseRuns.cancelledCalls != 1 {
		t.Errorf("expected one cancelled call with the tool's error, got %+v", phaseRuns)
	}
}
