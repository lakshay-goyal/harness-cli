package services

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// guardAnswerArguments makes sure there is an intent to change and a slot to fill.
func guardAnswerArguments(intent *models.IntentContract, slot models.RecipeSlot) error {
	if intent == nil {
		return apperrors.NewErrInvalidInput("intent", "is required")
	}
	if isBlank(slot.ID) {
		return apperrors.NewErrInvalidInput("slot", "is required")
	}
	return nil
}

// guardAnswerBelongsToSlot stops an answer for one question from filling another slot.
func guardAnswerBelongsToSlot(slot models.RecipeSlot, answer models.Answer) error {
	if answer.QuestionID != "" && answer.QuestionID != slot.ID {
		reason := fmt.Sprintf("%q does not belong to slot %q", answer.QuestionID, slot.ID)
		return apperrors.NewErrInvalidInput("answer.question_id", reason)
	}
	return nil
}

// resolveAnswerValues returns the values to store: the slot default when the user took it, else the non-blank answers.
func resolveAnswerValues(slot models.RecipeSlot, answer models.Answer) ([]string, error) {
	answerField := "answer." + slot.ID
	if answer.UsedDefault {
		if isBlank(slot.Default) {
			return nil, apperrors.NewErrInvalidInput(answerField, "has no default; please answer it")
		}
		return []string{slot.Default}, nil
	}
	values := []string{}
	for _, value := range answer.Values {
		if !isBlank(value) {
			values = append(values, value)
		}
	}
	if len(values) == 0 {
		return nil, apperrors.NewErrInvalidInput(answerField, "an answer is required")
	}
	return values, nil
}

// guardValuesAreOptions makes sure every value is one of the slot's options, when the slot has options.
func guardValuesAreOptions(slot models.RecipeSlot, values []string) error {
	if len(slot.Options) == 0 {
		return nil
	}
	for _, value := range values {
		if !isOneOf(value, slot.Options) {
			reason := "must be one of: " + strings.Join(slot.Options, ", ")
			return apperrors.NewErrInvalidInput("answer."+slot.ID, reason)
		}
	}
	return nil
}

// guardValueCount makes sure a single-value field gets exactly one value.
func guardValueCount(slot models.RecipeSlot, values []string) error {
	if isIntentFieldManyValued(slot.IntentField) || len(values) == 1 {
		return nil
	}
	reason := fmt.Sprintf("expects one value, got %d", len(values))
	return apperrors.NewErrInvalidInput("answer."+slot.ID, reason)
}

// guardFieldAcceptsValues makes sure the slot's intent field exists and can hold the values.
func guardFieldAcceptsValues(slot models.RecipeSlot, values []string) error {
	if !isIntentFieldKnown(slot.IntentField) {
		reason := fmt.Sprintf("unknown intent field %q", slot.IntentField)
		return apperrors.NewErrInvalidInput("slots."+slot.ID+".intent_field", reason)
	}
	for _, value := range values {
		reason := checkIntentFieldValue(slot.IntentField, value)
		if reason != "" {
			return apperrors.NewErrInvalidInput("answer."+slot.ID, reason)
		}
	}
	return nil
}
