package requests_test

import (
	"errors"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	requests "harness_cli/internal/requests"
)

// 013 HE-1: stdin gives the prompt or the answers, never both.
func TestPrintSessionRequestGivesStdinOneJob(t *testing.T) {
	testCases := []struct {
		name    string
		request requests.PrintSessionRequest
		isValid bool
	}{
		{name: "a prompt alone", request: requests.PrintSessionRequest{Prompt: "build it"}, isValid: true},
		{name: "the prompt from stdin", request: requests.PrintSessionRequest{Prompt: "-"}, isValid: true},
		{name: "the prompt from stdin, the answers from a file",
			request: requests.PrintSessionRequest{Prompt: "-", HasAnswers: true, AnswersPath: "answers.json"}, isValid: true},
		{name: "the answers from stdin", request: requests.PrintSessionRequest{Prompt: "build it", HasAnswers: true, AnswersPath: "-"}, isValid: true},
		{name: "both from stdin", request: requests.PrintSessionRequest{Prompt: "-", HasAnswers: true, AnswersPath: "-"}},
		{name: "an empty answers path", request: requests.PrintSessionRequest{Prompt: "build it", HasAnswers: true}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.request.Validate()

			if testCase.isValid && err != nil {
				t.Fatalf("expected a valid request, got %v", err)
			}
			var invalidInputError *sharederrors.ErrInvalidInput
			if !testCase.isValid && (!errors.As(err, &invalidInputError) || invalidInputError.Field != "--answers") {
				t.Fatalf("expected ErrInvalidInput on --answers, got %v", err)
			}
		})
	}
}
