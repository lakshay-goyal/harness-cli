package services

import (
	"fmt"
	"sort"

	"harness_cli/internal/models"
)

// The fixed "why" texts of the questions.
const (
	slotWhyRequired = "Forge needs this before it can design the workflow."
	slotWhyOptional = "Optional. Choose the default to skip it."
)

// NextQuestions returns the questions to ask next: open slots only, required first, then by leverage, then by id.
func (engine *slotEngine) NextQuestions(states []models.SlotState, budgetLeft int) []models.Question {
	// 1. Work out how many questions fit.
	questionLimit := budgetLeft
	if questionLimit > RoundOneQuestionBudget {
		questionLimit = RoundOneQuestionBudget
	}
	if questionLimit <= 0 {
		return []models.Question{}
	}
	// 2. Keep the open slots and put them in asking order (on a copy).
	openStates := sortOpenStates(states)
	// 3. Build one question per slot, up to the limit.
	questions := []models.Question{}
	for _, state := range openStates {
		if len(questions) == questionLimit {
			break
		}
		questions = append(questions, buildQuestion(state))
	}
	return questions
}

// sortOpenStates copies the open states and sorts the copy: required first, leverage high to low, id A to Z.
func sortOpenStates(states []models.SlotState) []models.SlotState {
	openStates := []models.SlotState{}
	for _, state := range states {
		if isSlotStateOpen(state) {
			openStates = append(openStates, state)
		}
	}
	sort.SliceStable(openStates, func(left int, right int) bool {
		return isAskedBefore(openStates[left].Slot, openStates[right].Slot)
	})
	return openStates
}

// isAskedBefore says whether the first slot must be asked before the second.
func isAskedBefore(first models.RecipeSlot, second models.RecipeSlot) bool {
	if first.Required != second.Required {
		return first.Required
	}
	if first.Leverage != second.Leverage {
		return first.Leverage > second.Leverage
	}
	return first.ID < second.ID
}

// buildQuestion turns one open slot into a typed question.
func buildQuestion(state models.SlotState) models.Question {
	slot := state.Slot
	question := models.Question{
		ID: slot.ID, Slot: slot.ID, Text: slot.Question, Kind: models.QuestionKindFreeText,
		Default: slot.Default, Recommended: slot.Default, Why: slotWhyRequired,
	}
	if len(slot.Options) > 0 {
		question.Kind = models.QuestionKindSingleChoice
	}
	for _, option := range slot.Options {
		question.Options = append(question.Options, models.QuestionOption{Value: option, Label: option})
	}
	if state.Filled {
		question.Recommended = state.Value
		question.Why = fmt.Sprintf("Forge read %q from your request. Confirm it or give the right value.", state.Value)
	} else if !slot.Required {
		question.Why = slotWhyOptional
	}
	return question
}
