package pipelinecommands_test

import (
	"testing"

	pipelinecommands "harness_cli/internal/cli/pipelinecommands"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
)

// T23 (S69 R24): forge research calls RunResearch, prints the progress lines and passes the exit code through.
func TestResearchCommandCallsRunResearch(t *testing.T) {
	t.Run("prints the progress lines", func(t *testing.T) {
		service := &pipelineCommandFakeService{events: pipelineCommandProgressEvents(t)}

		result := clitest.RunCommand(t, pipelinecommands.NewResearchCommand(service), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if len(service.calledMethods) != 1 || service.calledMethods[0] != "RunResearch" {
			t.Errorf("expected one RunResearch call, got %v", service.calledMethods)
		}
		if result.Stdout != pipelineCommandProgressText {
			t.Errorf("expected\n%s\ngot\n%s", pipelineCommandProgressText, result.Stdout)
		}
	})

	t.Run("passes the exit code through (E11)", func(t *testing.T) {
		service := &pipelineCommandFakeService{err: sharederrors.NewErrPhaseOutOfOrder("research", "intake", "pending")}

		result := clitest.RunCommand(t, pipelinecommands.NewResearchCommand(service), "")

		if result.ExitCode != sharederrors.ExitCodeGateNotPassed {
			t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeGateNotPassed, result.ExitCode)
		}
		if len(service.calledMethods) != 1 {
			t.Errorf("expected one call, got %v", service.calledMethods)
		}
	})

	t.Run("an argument is refused without a service call", func(t *testing.T) {
		service := &pipelineCommandFakeService{}

		result := clitest.RunCommand(t, pipelinecommands.NewResearchCommand(service), "", "extra")

		if result.ExitCode == sharederrors.ExitCodeSuccess || len(service.calledMethods) != 0 {
			t.Errorf("expected a failure without a service call, got exit %d and calls %v", result.ExitCode, service.calledMethods)
		}
	})

	t.Run("a missing answer file is refused without a service call", func(t *testing.T) {
		service := &pipelineCommandFakeService{}

		result := clitest.RunCommand(t, pipelinecommands.NewResearchCommand(service), "", "--answers", "missing.yaml")

		if result.ExitCode == sharederrors.ExitCodeSuccess || len(service.calledMethods) != 0 {
			t.Errorf("expected a failure without a service call, got exit %d and calls %v", result.ExitCode, service.calledMethods)
		}
	})
}
