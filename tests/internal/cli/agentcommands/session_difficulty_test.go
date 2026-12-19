package agentcommands_test

import (
	"context"
	"testing"

	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// newDifficultyScreen builds the session screen around a real agent service and a project state with the number.
func newDifficultyScreen(t *testing.T, number int) (*agentcommands.SessionModel, types.PhaseService) {
	t.Helper()
	store := storage.NewMemoryFileStore()
	repository := sharedrepositories.NewProjectRepository(store)
	state := &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Goal: "post every hour",
		Phase: sharedmodels.PhaseDesign, Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{},
		Difficulty: &sharedmodels.ComplexityScore{Number: number, SetBy: sharedmodels.ComplexitySetByForge},
	}
	if err := repository.SaveProjectState(state); err != nil {
		t.Fatalf("saving project state failed: %v", err)
	}
	phaseService := shared.NewLockedPhaseService(
		shared.NewPhaseService(repository, sharedrepositories.NewAuditRepository(store), testutil.DiscardLogger(), testutil.FixedClock()),
		storage.AsLockingFileStore(store), testutil.DiscardLogger())
	agentService := agent.NewAgentService(types.AgentDependencies{
		PhaseService: phaseService, Logger: testutil.DiscardLogger(), CurrentTime: testutil.FixedClock(),
	})
	model := agentcommands.NewSessionModel(types.SessionDependencies{
		AgentService: agentService, LoginService: &fakeLoginService{savedKey: "k"}, Version: "test", Folder: "~/project",
		Model: "claude-opus-5-5", PhaseService: phaseService, CurrentTime: testutil.FixedClock(),
		NewTurnContext: func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
	}, &agentcommands.MessageSender{})
	model.PendingOutput = nil
	return model, phaseService
}

func TestDifficultyCommandUpdatesActiveSessionEffort(t *testing.T) {
	model, phaseService := newDifficultyScreen(t, 2)
	if model.Session.ReasoningEffort != "low" {
		t.Fatalf("number 2 session effort = %q, want low", model.Session.ReasoningEffort)
	}

	typeText(model, "/difficulty 4")

	if model.Session.ReasoningEffort != "medium" {
		t.Errorf("after /difficulty 4 session effort = %q, want medium", model.Session.ReasoningEffort)
	}
	state, err := phaseService.CurrentState()
	if err != nil || state == nil || state.Difficulty == nil || state.Difficulty.Number != 4 {
		t.Errorf("saved difficulty = %+v, %v; want 4", state, err)
	}
}

func TestEffortOverrideSurvivesDifficultyChange(t *testing.T) {
	model, _ := newDifficultyScreen(t, 2)

	typeText(model, "/effort high")
	typeText(model, "/difficulty 4")

	if model.Session.ReasoningEffort != "high" {
		t.Errorf("session effort = %q, want the /effort override high", model.Session.ReasoningEffort)
	}
}
