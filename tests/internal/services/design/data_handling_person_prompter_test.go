package design_test

import (
	"context"
	"testing"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// dataHandlingPerson is a prompter with a person, or without one.
type dataHandlingPerson struct {
	dataHandlingFakePrompter
	isPerson bool
}

func (prompter *dataHandlingPerson) AsksPerson() bool { return prompter.isPerson }

// dataHandlingPersonService is the wrapped design service. It only looks at who answers the prompter it was given.
type dataHandlingPersonService struct {
	types.DesignService
	asksPerson bool
}

func (inner *dataHandlingPersonService) RunDesign(_ context.Context, _ int, prompter types.Prompter) (designmodels.DesignOutcome, error) {
	inner.asksPerson = prompteradapters.AsksPerson(prompter)
	return designmodels.DesignOutcome{}, nil
}

// D102 (B1): the prompter that adds the data text to the pick question does not hide the person, and makes none up.
func TestDisclosingPrompterPassesOnWhetherAPersonAnswers(t *testing.T) {
	for _, isPerson := range []bool{true, false} {
		harness := newDataHandlingHarness(t)
		inner := &dataHandlingPersonService{}
		prompter := &dataHandlingPerson{isPerson: isPerson, dataHandlingFakePrompter: dataHandlingFakePrompter{answer: sharedmodels.Answer{}}}

		_, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 2, prompter)

		if err != nil || inner.asksPerson != isPerson {
			t.Errorf("person %v: the design service saw %v (%v)", isPerson, inner.asksPerson, err)
		}
	}
}
