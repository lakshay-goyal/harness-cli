package requests_test

import (
	"errors"
	"strings"
	"testing"

	requests "harness_cli/internal/requests"

	"harness_cli/internal/apperrors/sharederrors"
)

func TestChangeModelRequestAcceptsChatModelsAndRefusesOthers(t *testing.T) {
	testCases := []struct {
		name          string
		model         string
		wantErrorText string // empty: the request is valid
	}{
		{name: "plain id", model: "anthropic/claude-sonnet-5.5"},
		{name: "chat variant", model: "z-ai/glm-5.3-flash:nitro"},
		{name: "blank", model: "  ", wantErrorText: "is required"},
		{name: "not a model id", model: "x;rm", wantErrorText: "must be a model id"},
		{name: "too long", model: strings.Repeat("a", 121), wantErrorText: "at most 120 characters"},
		{name: "batch variant", model: "z-ai/glm-5.3-flash:batch", wantErrorText: "use z-ai/glm-5.3-flash instead"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := requests.ChangeModelRequest{Model: testCase.model}.Validate()

			if testCase.wantErrorText == "" {
				if err != nil {
					t.Fatalf("expected a valid request, got %v", err)
				}
				return
			}
			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != "model" {
				t.Fatalf("expected ErrInvalidInput on field model, got %v", err)
			}
			if !strings.Contains(err.Error(), testCase.wantErrorText) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), testCase.wantErrorText)
			}
		})
	}
}
