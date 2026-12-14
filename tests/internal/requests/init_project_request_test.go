package requests_test

import (
	"errors"
	"strings"
	"testing"

	requests "harness_cli/internal/requests"

	"harness_cli/internal/apperrors/sharederrors"
)

func TestInitProjectRequestAcceptsAValidRequest(t *testing.T) {
	request := requests.InitProjectRequest{Name: "x-scheduler", Goal: "post my calendar to X"}

	if err := request.Validate(); err != nil {
		t.Errorf("expected a valid request, got %v", err)
	}
}

func TestInitProjectRequestRejectsBadInput(t *testing.T) {
	testCases := []struct {
		name          string
		request       requests.InitProjectRequest
		expectedField string
	}{
		{name: "missing name", request: requests.InitProjectRequest{Name: ""}, expectedField: "name"},
		{name: "name with capitals", request: requests.InitProjectRequest{Name: "MyProject"}, expectedField: "name"},
		{name: "name too long", request: requests.InitProjectRequest{Name: strings.Repeat("a", 61)}, expectedField: "name"},
		{name: "goal too long", request: requests.InitProjectRequest{Name: "ok", Goal: strings.Repeat("g", 501)}, expectedField: "goal"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.request.Validate()

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected field %q, got %q", testCase.expectedField, invalidInputError.Field)
			}
		})
	}
}
