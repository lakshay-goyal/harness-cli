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

func TestLoginRequestFrameworkMustBeOneForgeBuilds(t *testing.T) {
	validKey := "sk-or-v1-" + strings.Repeat("a", 64)
	testCases := []struct {
		name      string
		framework string
		isValid   bool
	}{
		{name: "blank means the default", framework: "", isValid: true},
		{name: "typescript", framework: "typescript", isValid: true},
		{name: "crewai", framework: "crewai", isValid: true},
		{name: "agent-sdk", framework: "agent-sdk", isValid: true},
		{name: "unknown", framework: "cobol", isValid: false},
		{name: "upper case is not normalised here", framework: "Python", isValid: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := LoginRequest{APIKey: validKey, Framework: testCase.framework}.Validate()

			if testCase.isValid && err != nil {
				t.Fatalf("expected a valid request, got %v", err)
			}
			var invalidInputError *sharederrors.ErrInvalidInput
			if !testCase.isValid && (!errors.As(err, &invalidInputError) || invalidInputError.Field != "framework") {
				t.Fatalf("expected ErrInvalidInput on field framework, got %v", err)
			}
		})
	}
}
