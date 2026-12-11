package requests

import (
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
)

func TestLoginRequestAcceptsAnOpenRouterKey(t *testing.T) {
	request := LoginRequest{APIKey: "sk-or-v1-" + strings.Repeat("a", 64)}

	if err := request.Validate(); err != nil {
		t.Errorf("expected a valid request, got %v", err)
	}
}

func TestLoginRequestRejectsBadKeys(t *testing.T) {
	testCases := []struct {
		name    string
		request LoginRequest
	}{
		{name: "empty", request: LoginRequest{APIKey: ""}},
		{name: "only spaces", request: LoginRequest{APIKey: "   "}},
		{name: "space inside", request: LoginRequest{APIKey: "sk-or-v1 abc"}},
		{name: "too long", request: LoginRequest{APIKey: strings.Repeat("a", 257)}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.request.Validate()

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != "api key" {
				t.Errorf("expected field %q, got %q", "api key", invalidInputError.Field)
			}
		})
	}
}
