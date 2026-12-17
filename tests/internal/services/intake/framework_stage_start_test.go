package intake_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// frameworkNotices returns every line Forge itself sent to the event log.
func frameworkNotices(t *testing.T, events []types.Event) []string {
	t.Helper()
	lines := []string{}
	for _, event := range events {
		var data types.AssistantTextData
		if err := json.Unmarshal(event.Data, &data); err == nil && data.Notice {
			lines = append(lines, data.Text)
		}
	}
	return lines
}

// Every stage after intake refuses to start while config.json names another framework, and the state stays as it was.
func TestEveryStageRefusesToStartWhenTheFrameworkWasChanged(t *testing.T) {
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == sharedmodels.PhaseIntake {
			continue
		}
		t.Run(string(phaseGate.Phase), func(t *testing.T) {
			harness, _ := signedN8nProject(t)
			editFrameworkInConfig(t, harness, "crewai")
			stateBefore := harness.fileBytes(t, "state.json")
			phaseService := intake.NewFrameworkCheckedPhaseService(harness.phaseService, newFrameworkChangeService(harness))

			err := phaseService.StartPhase(phaseGate.Phase)

			if errorCodeOf(err) != "framework_mismatch" {
				t.Fatalf("err = %v, want framework_mismatch", err)
			}
			requireExitCode(t, err, 6)
			if !bytes.Equal(stateBefore, harness.fileBytes(t, "state.json")) {
				t.Error("state.json changed")
			}
			if lines := frameworkNotices(t, harness.sink.Events); len(lines) != 0 {
				t.Errorf("announced %v for a stage that did not start", lines)
			}
		})
	}
}

// Intake writes the contract, so it starts although the old contract is for another framework.
func TestIntakeStartsAlthoughTheFrameworkWasChanged(t *testing.T) {
	harness, _ := signedN8nProject(t)
	editFrameworkInConfig(t, harness, "crewai")
	phaseService := intake.NewFrameworkCheckedPhaseService(harness.phaseService, newFrameworkChangeService(harness))

	err := phaseService.StartPhase(sharedmodels.PhaseIntake)

	requireNoError(t, err, "starting intake")
}

// A stage that starts says which framework it works for.
func TestAStartedStageAnnouncesTheFramework(t *testing.T) {
	harness, _ := signedN8nProject(t)
	phaseService := intake.NewFrameworkCheckedPhaseService(harness.phaseService, newFrameworkChangeService(harness))

	err := phaseService.StartPhase(sharedmodels.PhaseVerify)

	requireNoError(t, err, "starting verify")
	lines := frameworkNotices(t, harness.sink.Events)
	if len(lines) != 1 || lines[0] != "Framework: n8n (from your login)" {
		t.Errorf("announced %v, want the one framework line", lines)
	}
}

// A stage that its own phase service refuses announces nothing.
func TestAStageThatDoesNotStartAnnouncesNothing(t *testing.T) {
	harness, _ := signedN8nProject(t)
	changeService := &testutil.FakeFrameworkChangeService{}
	phaseService := intake.NewFrameworkCheckedPhaseService(harness.phaseService, changeService)

	err := phaseService.StartPhase(sharedmodels.PhaseSimulate)

	if err == nil || changeService.Announcements != 0 {
		t.Errorf("err = %v, announcements = %d; want an error and none", err, changeService.Announcements)
	}
}

// T7: a contract from before the target existed counts as TypeScript, and the user is told so at the stage start.
func TestAnOldContractIsAnnouncedAsTypeScriptAtTheStageStart(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	intent := intakeSignableIntent()
	intent.Assumptions = nil
	harness.saveSignedIntent(t, intent)

	newFrameworkChangeService(harness).AnnounceFramework()

	expected := "This contract was made before the framework was saved in the contract; it counts as typescript."
	lines := frameworkNotices(t, harness.sink.Events)
	if len(lines) != 1 || lines[0] != expected {
		t.Errorf("announced %v, want %q", lines, expected)
	}
}

// T1: an edited target in a signed contract fails the signature check before anybody is asked.
func TestAnEditedTargetFailsTheSignatureCheckFirst(t *testing.T) {
	harness, _ := signedN8nProject(t)
	edited := harness.savedIntent(t)
	edited.Target.Framework = "crewai"
	requireNoError(t, harness.intentRepository.SaveIntent(edited), "editing the signed target")
	prompter := &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerYes}

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), prompter)

	_, expectedError := harness.intentService.ValidateIntent()
	if expectedError == nil || err == nil || err.Error() != expectedError.Error() {
		t.Errorf("err = %v, want the signature error %v", err, expectedError)
	}
	if len(prompter.questions) != 0 {
		t.Errorf("asked %d questions, want none", len(prompter.questions))
	}
}

// The sign question shows the login framework even when somebody typed another target into the unsigned file.
func TestFrameworkToSignIsTheLoginFramework(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.config.SetPreferences(map[string]string{"framework": "python"}), "saving the login framework")
	draft := intakeSignableIntent()
	draft.Target = &sharedmodels.ProductTarget{Framework: "n8n"}

	framework, _, err := newFrameworkChangeService(harness).FrameworkToSign(draft)

	requireNoError(t, err, "FrameworkToSign")
	if framework != "python" {
		t.Errorf("framework = %q, want python", framework)
	}
}
