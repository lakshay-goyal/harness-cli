package simulate_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/services/simulate"
	"harness_cli/internal/storage"
)

// Checkpoint D blocker: the generated CrewAI orchestrator contains `api_key=self.api_key`; level 1 must treat
// Forge's generated framework files as runtime code, not user workflow content holding a secret.
func TestCrewAIProductCheckLevel1DoesNotFlagGeneratedOrchestratorSecret(t *testing.T) {
	project := t.TempDir()
	compileSlice23Product(t, project, "crewai")
	runner := newSlice23FakeRunner(slice23NodeCheckLine("crewai", nil))

	report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
		Framework: "crewai", Store: storage.NewLocalFileStore(project), Folder: "exports/crewai",
		Spec: slice23TemplateSpec(t), SpecHash: slice23SpecHash, NodeRunner: runner,
		ProjectDirectory: project, PythonProgram: "python3", Intent: proofDemoIntent("crewai"),
		SkipProof: true,
	})
	if err != nil {
		t.Fatalf("CheckProduct: %v", err)
	}

	level := report.Level(1)
	if level.Status != simulate.ProductCheckPassed {
		t.Fatalf("level 1 must pass for the generated CrewAI product, got %+v", level)
	}
	if strings.Contains(level.Detail, "secret-like") {
		t.Errorf("generated CrewAI orchestrator must not be reported as a secret, got %q", level.Detail)
	}
}
