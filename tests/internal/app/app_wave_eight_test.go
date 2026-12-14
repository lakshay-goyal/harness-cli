package app_test

import (
	"os"
	"path/filepath"
	"testing"

	app "harness_cli/internal/app"
)

// S68 F03: the scorecard opens all seven repositories over one task's Forge folder.
func TestOpenScorecardTaskArtifactsFillsEveryRepository(t *testing.T) {
	artifacts := app.OpenScorecardTaskArtifacts(t.TempDir())

	if artifacts.ProjectRepository == nil || artifacts.IntentRepository == nil || artifacts.ResearchRepository == nil ||
		artifacts.EventRepository == nil || artifacts.VariantRepository == nil || artifacts.ReportRepository == nil ||
		artifacts.SimulationRepository == nil {
		t.Errorf("expected all seven repositories to be set, got %+v", artifacts)
	}
}

// S68 F03: an empty path opens the embedded tasks, and a folder path opens the tasks inside that folder.
func TestOpenBenchTaskRepositoryOpensEmbeddedTasksAndAFolder(t *testing.T) {
	embeddedTaskIDs, err := app.OpenBenchTaskRepository("").ListTaskIDs()
	if err != nil || len(embeddedTaskIDs) == 0 {
		t.Fatalf("expected the embedded tasks, got %v and %v", embeddedTaskIDs, err)
	}
	tasksDirectory := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tasksDirectory, "only-folder"), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err = app.OpenBenchTaskRepository(tasksDirectory).ListTaskIDs()

	if err == nil {
		t.Error("expected an error for a task folder without task.yaml, so the folder really was read")
	}
}
