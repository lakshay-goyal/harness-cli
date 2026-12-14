package requests_test

import (
	"errors"
	"strings"
	"testing"

	requests "harness_cli/internal/requests"

	"harness_cli/internal/apperrors/sharederrors"
)

// intakeRequestRequireField fails unless err is ErrInvalidInput for the field (exit 2).
func intakeRequestRequireField(t *testing.T, err error, field string) *sharederrors.ErrInvalidInput {
	t.Helper()
	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput for %q, got %v", field, err)
	}
	if invalidInputError.Field != field {
		t.Errorf("expected field %q, got %q", field, invalidInputError.Field)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
	}
	return invalidInputError
}

// T01 (R01, E01, E02, E04, E-04, E-06): the intake request rejects a blank or too long goal and a blank
// or too long answers path when the flag was given; 500 multi-byte runes and an absent flag are fine.
func TestIntakeRequestValidateRejectsBadShapes(t *testing.T) {
	testCases := []struct {
		name          string
		request       requests.IntakeRequest
		expectedField string // "" means the request is valid
	}{
		{name: "blank goal", request: requests.IntakeRequest{Goal: ""}, expectedField: "goal"},
		{name: "whitespace goal", request: requests.IntakeRequest{Goal: " \t\n "}, expectedField: "goal"},
		{name: "501 runes", request: requests.IntakeRequest{Goal: strings.Repeat("ü", 501)}, expectedField: "goal"},
		{name: "500 multi-byte runes", request: requests.IntakeRequest{Goal: strings.Repeat("ü", 500)}},
		{name: "500 emoji and right-to-left runes", request: requests.IntakeRequest{Goal: strings.Repeat("😀", 250) + strings.Repeat("ש", 250)}},
		{name: "blank answers when given", request: requests.IntakeRequest{Goal: "post to X", AnswersPath: "", AnswersFlagGiven: true}, expectedField: "answers"},
		{name: "blank slot to forget", request: requests.IntakeRequest{Goal: "post to X", ForgetAnswers: []string{"schedule", " "}}, expectedField: "forget_answers"},
		{name: "slots to forget", request: requests.IntakeRequest{Goal: "post to X", ForgetAnswers: []string{"schedule", "outputs"}}},
		{name: "change without a slot", request: requests.IntakeRequest{Goal: "post to X", ChangeAnswers: []requests.IntakeAnswerChange{{Slot: " ", Answer: "every hour"}}}, expectedField: "change_answers.slot"},
		{name: "change without an answer", request: requests.IntakeRequest{Goal: "post to X", ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "schedule", Answer: " "}}}, expectedField: "change_answers.answer"},
		{name: "change answer of 501 runes", request: requests.IntakeRequest{Goal: "post to X", ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "schedule", Answer: strings.Repeat("ü", 501)}}}, expectedField: "change_answers.answer"},
		{name: "a changed answer", request: requests.IntakeRequest{Goal: "post to X", ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "schedule", Answer: "every hour"}}}},
		{name: "whitespace answers when given", request: requests.IntakeRequest{Goal: "post to X", AnswersPath: "   ", AnswersFlagGiven: true}, expectedField: "answers"},
		{name: "answers path over 4096 runes", request: requests.IntakeRequest{Goal: "post to X", AnswersPath: strings.Repeat("a", 4097), AnswersFlagGiven: true}, expectedField: "answers"},
		{name: "answers path of 4096 runes", request: requests.IntakeRequest{Goal: "post to X", AnswersPath: strings.Repeat("a", 4096), AnswersFlagGiven: true}},
		{name: "absent answers", request: requests.IntakeRequest{Goal: "post to X"}},
		{name: "answers path with spaces and defaults", request: requests.IntakeRequest{Goal: "post to X", AnswersPath: "my answers/a.json", AnswersFlagGiven: true, UseDefaults: true}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.request.Validate()

			if testCase.expectedField == "" {
				if err != nil {
					t.Errorf("expected a valid request, got %v", err)
				}
				return
			}
			_ = intakeRequestRequireField(t, err, testCase.expectedField)
		})
	}
}

// T02 (R01, E32, E-13): the signer name must not be blank, over 100 runes or hold a control character.
func TestSignIntentRequestValidateRejectsBadSigner(t *testing.T) {
	testCases := []struct {
		name           string
		signedBy       string
		expectedReason string // "" means the request is valid
	}{
		{name: "blank", signedBy: "", expectedReason: "is required"},
		{name: "spaces", signedBy: "   ", expectedReason: "is required"},
		{name: "101 runes", signedBy: strings.Repeat("é", 101), expectedReason: "must be at most 100 characters"},
		{name: "tab character", signedBy: "a\tb", expectedReason: "must not contain control characters"},
		{name: "escape character", signedBy: "alice\x1b[31m", expectedReason: "must not contain control characters"},
		{name: "default user", signedBy: requests.DefaultSignerName},
		{name: "unicode name of 100 runes", signedBy: strings.Repeat("ß", 100)},
		{name: "name with a space", signedBy: "Ada Lovelace"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := requests.SignIntentRequest{SignedBy: testCase.signedBy}.Validate()

			if testCase.expectedReason == "" {
				if err != nil {
					t.Errorf("expected a valid signer, got %v", err)
				}
				return
			}
			invalidInputError := intakeRequestRequireField(t, err, "signed_by")
			if invalidInputError.Reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, invalidInputError.Reason)
			}
		})
	}
}

// T02 (R28, Q01): the default signer name is "user".
func TestDefaultSignerNameIsUser(t *testing.T) {
	if requests.DefaultSignerName != "user" {
		t.Errorf("expected the default signer %q, got %q", "user", requests.DefaultSignerName)
	}
}
