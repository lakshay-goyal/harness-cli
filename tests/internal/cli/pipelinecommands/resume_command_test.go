package pipelinecommands_test

import (
	"testing"

	pipelinecommands "harness_cli/internal/cli/pipelinecommands"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/pipelineerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
)

// T22 (S69 R24): forge resume calls Resume, prints the progress lines and passes the exit code through.
func TestResumeCommandCallsResume(t *testing.T) {
	t.Run("prints the progress lines", func(t *testing.T) {
		service := &pipelineCommandFakeService{events: pipelineCommandProgressEvents(t)}

		result := clitest.RunCommand(t, pipelinecommands.NewResumeCommand(service), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if len(service.calledMethods) != 1 || service.calledMethods[0] != "Resume" {
			t.Errorf("expected one Resume call, got %v", service.calledMethods)
		}
		if result.Stdout != pipelineCommandProgressText {
			t.Errorf("expected\n%s\ngot\n%s", pipelineCommandProgressText, result.Stdout)
		}
	})

	t.Run("uses the answer file prompter with --answers", func(t *testing.T) {
		service := &pipelineCommandFakeService{}
		answerFile := pipelineCommandWriteAnswerFile(t)

		result := clitest.RunCommand(t, pipelinecommands.NewResumeCommand(service), "", "--answers", answerFile)

		if result.ExitCode != sharederrors.ExitCodeSuccess || len(service.prompters) != 1 {
			t.Fatalf("expected one successful call, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if _, isAnswerFile := service.prompters[0].(*prompteradapters.AnswerFilePrompter); !isAnswerFile {
			t.Errorf("expected an AnswerFilePrompter, got %T", service.prompters[0])
		}
	})

	t.Run("passes the exit code through", func(t *testing.T) {
		service := &pipelineCommandFakeService{err: pipelineerrors.NewErrPipelinePhaseBlocked("verify", "blocked", "fix budget spent")}

		result := clitest.RunCommand(t, pipelinecommands.NewResumeCommand(service), "")

		if result.ExitCode != sharederrors.ExitCodeBlocked {
			t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeBlocked, result.ExitCode)
		}
	})
}

// T45 (S69 Q07, §4.7; edge case EC44): forge resume takes no argument and no --use-defaults.
func TestResumeCommandRefusesArgumentsAndUseDefaults(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{name: "an argument", arguments: []string{"extra"}},
		{name: "use defaults flag", arguments: []string{"--use-defaults"}},
		{name: "missing answer file", arguments: []string{"--answers", "missing.yaml"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &pipelineCommandFakeService{events: []eventadapters.Event{pipelineCommandStep(t, 1, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusStarted, 0, 0)}}

			result := clitest.RunCommand(t, pipelinecommands.NewResumeCommand(service), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess || len(service.calledMethods) != 0 {
				t.Errorf("expected a failure without a service call, got exit %d and calls %v", result.ExitCode, service.calledMethods)
			}
		})
	}
}
