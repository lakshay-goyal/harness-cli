package verify_test

import (
	"slices"
	"strings"
	"testing"
)

// ADR 0008 (review F01): with a credentials folder set, every eval node run gets FORGE_CREDENTIALS_DIR on top of
// Forge's environment, so an update workspace finds the live key; without one, node gets Forge's environment as is.
func TestEvaluateNodeTellsTheRunnerWhereTheKeyIs(t *testing.T) {
	t.Run("credentials folder set", func(t *testing.T) {
		rig := newLLMEvalTestRig(t)
		rig.settings.CredentialsDirectory = "/live/.forge"
		rig.useSingleCase(t, llmEvalGoldenCase("golden-01", false))

		_, err := rig.evaluate(1)

		requireNoError(t, err, "EvaluateNode")
		if len(rig.runner.requests) != 1 || !slices.Contains(rig.runner.requests[0].Environment, "FORGE_CREDENTIALS_DIR=/live/.forge") {
			t.Fatalf("expected FORGE_CREDENTIALS_DIR in the run's environment, got %+v", rig.runner.requests)
		}
		if !slices.ContainsFunc(rig.runner.requests[0].Environment, func(entry string) bool { return strings.HasPrefix(entry, "PATH=") }) {
			t.Errorf("expected Forge's own environment kept, got %q", rig.runner.requests[0].Environment)
		}
	})
	t.Run("no credentials folder", func(t *testing.T) {
		rig := newLLMEvalTestRig(t)
		rig.useSingleCase(t, llmEvalGoldenCase("golden-01", false))

		_, err := rig.evaluate(1)

		requireNoError(t, err, "EvaluateNode")
		if len(rig.runner.requests) != 1 || rig.runner.requests[0].Environment != nil {
			t.Errorf("expected a nil environment (Forge's own), got %+v", rig.runner.requests)
		}
	})
}
