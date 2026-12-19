package intake_test

import (
	"context"
	"testing"

	"harness_cli/internal/requests"
)

// personIntakePrompter wraps the scripted prompter and says a person answers.
type personIntakePrompter struct {
	*intakeScriptedPrompter
}

func (prompter *personIntakePrompter) AsksPerson() bool { return true }

// T7: a headless goal that says "deep research" (for example from a file) never turns deep research on; a person's
// explicit words do.
func TestHeadlessDeepResearchInAFileChangesNothingButAPersonRequestDoes(t *testing.T) {
	t.Run("headless", func(t *testing.T) {
		harness := newTestIntakeService(t, intakeTestOptions{})
		request := requests.IntakeRequest{Goal: "Please do deep research about email law"}
		intent, err := harness.runIntake(request)
		if err != nil {
			t.Fatalf("expected intake to finish, got %v", err)
		}
		if intent.DeepResearch {
			t.Errorf("expected a headless run never to raise the tool limits")
		}
		if harness.savedIntent(t).DeepResearch {
			t.Errorf("expected the saved intent to have deep research off")
		}
	})

	t.Run("person", func(t *testing.T) {
		harness := newTestIntakeService(t, intakeTestOptions{})
		prompter := &personIntakePrompter{intakeScriptedPrompter: harness.prompter}
		intent, err := harness.service.RunIntake(context.Background(),
			requests.IntakeRequest{Goal: "Please do deep research about email law"}, prompter)
		if err != nil {
			t.Fatalf("expected intake to finish, got %v", err)
		}
		if !intent.DeepResearch {
			t.Errorf("expected the person's explicit deep research request to be recorded")
		}
	})
}
