package requests_test

import (
	"errors"
	"strings"
	"testing"

	requests "harness_cli/internal/requests"

	"harness_cli/internal/apperrors/sharederrors"
)

// T10 (R12; spec E06; finder E30): node ids must match ^[a-z][a-z0-9_]*$ and be unique, the trigger must be manual or
// deploy; empty NodeIDs means every read node.
func TestProbeRequestRejectsBadNodeIDsAndTriggers(t *testing.T) {
	validCases := []struct {
		name    string
		request requests.ProbeRequest
	}{
		{name: "manual with no node", request: requests.ProbeRequest{Trigger: "manual"}},
		{name: "deploy with no node", request: requests.ProbeRequest{Trigger: "deploy", NodeIDs: []string{}}},
		{name: "two distinct nodes", request: requests.ProbeRequest{Trigger: "manual", NodeIDs: []string{"next_post", "fetch_mentions"}}},
		{name: "finder E30 a long id has no length limit", request: requests.ProbeRequest{Trigger: "manual", NodeIDs: []string{"a" + strings.Repeat("b_1", 70)}}},
	}
	for _, testCase := range validCases {
		t.Run("valid: "+testCase.name, func(t *testing.T) {
			err := testCase.request.Validate()

			if err != nil {
				t.Errorf("expected a valid request, got %v", err)
			}
		})
	}

	invalidCases := []struct {
		name          string
		request       requests.ProbeRequest
		expectedField string
	}{
		{name: "uppercase id", request: requests.ProbeRequest{Trigger: "manual", NodeIDs: []string{"Publish"}}, expectedField: "node"},
		{name: "id starting with a digit", request: requests.ProbeRequest{Trigger: "manual", NodeIDs: []string{"1a"}}, expectedField: "node"},
		{name: "finder E30 blank id", request: requests.ProbeRequest{Trigger: "manual", NodeIDs: []string{""}}, expectedField: "node"},
		{name: "id with a space", request: requests.ProbeRequest{Trigger: "manual", NodeIDs: []string{"next post"}}, expectedField: "node"},
		{name: "id with a dash", request: requests.ProbeRequest{Trigger: "manual", NodeIDs: []string{"next-post"}}, expectedField: "node"},
		{name: "E06 duplicate id", request: requests.ProbeRequest{Trigger: "manual", NodeIDs: []string{"next_post", "next_post"}}, expectedField: "node"},
		{name: "trigger update is not for the CLI", request: requests.ProbeRequest{Trigger: "update"}, expectedField: "trigger"},
		{name: "finder E30 empty trigger", request: requests.ProbeRequest{Trigger: ""}, expectedField: "trigger"},
		{name: "capitalised trigger", request: requests.ProbeRequest{Trigger: "Manual"}, expectedField: "trigger"},
	}
	for _, testCase := range invalidCases {
		t.Run("invalid: "+testCase.name, func(t *testing.T) {
			err := testCase.request.Validate()

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected field %q, got %q", testCase.expectedField, invalidInputError.Field)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}
