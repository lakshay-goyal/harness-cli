package requests

import (
	"unicode"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/validators"
)

// Limits for the intake and sign requests.
const (
	maxIntakeGoalLength    = 500 // same limit as the init goal
	maxAnswersPathLength   = 4096
	maxChangedAnswerLength = 500
	maxSignerNameLength    = 100
	// DefaultSignerName is used when `forge intent sign` gets no --signed-by flag.
	DefaultSignerName = "user"
)

// IntakeRequest is the input of `forge intake`.
type IntakeRequest struct {
	Goal             string
	AnswersPath      string // empty = ask in the terminal
	AnswersFlagGiven bool   // true when --answers was on the command line, even with an empty value
	UseDefaults      bool
	ForgetAnswers    []string             // slot ids whose saved answers are dropped, so the interview asks them again
	ChangeAnswers    []IntakeAnswerChange // new answers the user gave outside the interview; they replace the saved ones
}

// IntakeAnswerChange is one requirement the user changed: the slot and the new answer in the user's words.
type IntakeAnswerChange struct {
	Slot   string `json:"slot"`
	Answer string `json:"answer"`
}

// Validate checks the shape: goal not blank and at most 500 runes; no blank slot id to forget; every change has
// a slot and an answer of at most 500 runes; the answers path, when the flag was given, not blank and at most
// 4096 runes.
func (request IntakeRequest) Validate() error {
	if err := validators.RequireNotBlank("goal", request.Goal); err != nil {
		return err
	}
	if err := validators.RequireMaxLength("goal", request.Goal, maxIntakeGoalLength); err != nil {
		return err
	}
	for _, slotID := range request.ForgetAnswers {
		if err := validators.RequireNotBlank("forget_answers", slotID); err != nil {
			return err
		}
	}
	if err := validateAnswerChanges(request.ChangeAnswers); err != nil {
		return err
	}
	if !request.AnswersFlagGiven {
		return nil
	}
	if err := validators.RequireNotBlank("answers", request.AnswersPath); err != nil {
		return err
	}
	return validators.RequireMaxLength("answers", request.AnswersPath, maxAnswersPathLength)
}

// validateAnswerChanges checks that every change names a slot and gives a short answer.
func validateAnswerChanges(changes []IntakeAnswerChange) error {
	for _, change := range changes {
		if err := validators.RequireNotBlank("change_answers.slot", change.Slot); err != nil {
			return err
		}
		if err := validators.RequireNotBlank("change_answers.answer", change.Answer); err != nil {
			return err
		}
		if err := validators.RequireMaxLength("change_answers.answer", change.Answer, maxChangedAnswerLength); err != nil {
			return err
		}
	}
	return nil
}

// SignIntentRequest is the input of `forge intent sign`.
type SignIntentRequest struct {
	SignedBy string
}

// Validate checks that SignedBy is not blank, is at most 100 runes and holds no control character.
func (request SignIntentRequest) Validate() error {
	if err := validators.RequireNotBlank("signed_by", request.SignedBy); err != nil {
		return err
	}
	if err := validators.RequireMaxLength("signed_by", request.SignedBy, maxSignerNameLength); err != nil {
		return err
	}
	return requireIntakeNoControlCharacters("signed_by", request.SignedBy)
}

// requireIntakeNoControlCharacters fails when the value holds a control character such as a tab or ESC.
// It lives here, not in validators/, because only the signer name needs it so far (spec S29 §4.1).
func requireIntakeNoControlCharacters(field string, value string) error {
	for _, character := range value {
		if unicode.IsControl(character) {
			return sharederrors.NewErrInvalidInput(field, "must not contain control characters")
		}
	}
	return nil
}
