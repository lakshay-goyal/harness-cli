package verify_test

import (
	"errors"
	"testing"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Branch review B06 (S85 E10): the lint state reader treats "no project yet" as an empty state (build not done),
// passes a real state through, and keeps every other read failure an error.
func TestLintBuildStateReaderTreatsNoProjectAsNotBuilt(t *testing.T) {
	t.Run("no project", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		phaseService := shared.NewPhaseService(sharedrepositories.NewProjectRepository(fileStore), sharedrepositories.NewAuditRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())

		state, err := verify.NewLintBuildStateReader(phaseService).CurrentState()

		if err != nil || state == nil || verify.IsBuildDone(state) {
			t.Fatalf("expected an empty not-built state, got %+v, %v", state, err)
		}
	})

	t.Run("a project", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		projectRepository := sharedrepositories.NewProjectRepository(fileStore)
		buildPassed := &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{sharedmodels.PhaseBuild: {Status: sharedmodels.PhaseStatusPassed}}}
		if err := projectRepository.SaveProjectState(buildPassed); err != nil {
			t.Fatal(err)
		}
		phaseService := shared.NewPhaseService(projectRepository, sharedrepositories.NewAuditRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())

		state, err := verify.NewLintBuildStateReader(phaseService).CurrentState()

		if err != nil || state == nil || state.Phases[sharedmodels.PhaseBuild].Status != sharedmodels.PhaseStatusPassed {
			t.Fatalf("expected the project's state, got %+v, %v", state, err)
		}
	})

	t.Run("corrupt project", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		if err := fileStore.WriteFile("state.json", []byte("not json")); err != nil {
			t.Fatal(err)
		}
		phaseService := shared.NewPhaseService(sharedrepositories.NewProjectRepository(fileStore), sharedrepositories.NewAuditRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())

		_, err := verify.NewLintBuildStateReader(phaseService).CurrentState()

		var notFound *sharederrors.ErrProjectNotFound
		if err == nil || errors.As(err, &notFound) {
			t.Fatalf("expected the read error kept, got %v", err)
		}
	})
}
