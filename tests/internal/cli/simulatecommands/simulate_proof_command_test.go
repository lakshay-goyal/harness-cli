package simulatecommands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	simulatecommands "harness_cli/internal/cli/simulatecommands"
	"harness_cli/internal/models/verifymodels"
)

func simulateCommandProofRun() *verifymodels.SimulationRun {
	run := simulateCommandPassingRun(1)
	run.Proof = &verifymodels.ProofSheet{
		SchemaVersion: 1, Product: "Python project", Framework: "python", FrameworkSteps: 0,
		Rows: []verifymodels.ProofRow{
			{ID: verifymodels.ProofRowFullRun, Label: "Full run with sample news", Status: verifymodels.ProofStatusPassed, Detail: "every step ran"},
			{ID: verifymodels.ProofRowSourceFails, Label: "News site is down", Status: verifymodels.ProofStatusFailed, Detail: "failure logged 0 times"},
			{ID: verifymodels.ProofRowRealEmail, Label: verifymodels.ProofRealEmailLabel, Status: verifymodels.ProofStatusNotDone, Detail: verifymodels.ProofRealEmailDetail},
		},
		Notes: []string{verifymodels.ProofSpeedNote},
	}
	return run
}

// T6: the simulate command text renders the proof sheet header, passed/failed/not-done rows and note.
func TestSimulateCommandPrintsTheProofSheet(t *testing.T) {
	run := simulateCommandProofRun()
	result := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(&simulateCommandFakeService{run: run}), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected exit 0, got %d: %s", result.ExitCode, result.Stderr)
	}
	for _, want := range []string{
		"Proof sheet:", "Product tested: Python project (framework: python, framework_steps: 0)",
		"Full run with sample news", "passed (every step ran)", "News site is down", "failed: failure logged 0 times",
		"One real email to you", "not done yet. Say \"send one test\"", "Note: " + verifymodels.ProofSpeedNote,
	} {
		if !strings.Contains(result.Stdout, want) {
			t.Errorf("expected %q in:\n%s", want, result.Stdout)
		}
	}
	// The real-email, not-done row is never shown as passed.
	for _, line := range strings.Split(result.Stdout, "\n") {
		if strings.Contains(line, "One real email to you") && strings.Contains(line, "passed") {
			t.Errorf("a not-done row was shown as passed: %q", line)
		}
	}
}

// T6: the JSON DTO carries the proof sheet.
func TestSimulateCommandJSONIncludesTheProofSheet(t *testing.T) {
	run := simulateCommandProofRun()
	result := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(&simulateCommandFakeService{run: run}), "", "--json")
	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected exit 0, got %d: %s", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, `"proof"`) || !strings.Contains(result.Stdout, `"framework_steps": 0`) || !strings.Contains(result.Stdout, `"not_done"`) {
		t.Errorf("expected the proof sheet in the JSON DTO:\n%s", result.Stdout)
	}
}
