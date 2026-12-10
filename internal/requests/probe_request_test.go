package requests

import (
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
)

// T10 (R12; spec E06; finder E30): node ids must match ^[a-z][a-z0-9_]*$ and be unique, the trigger must be manual or
// deploy; empty NodeIDs means every read node.
func TestProbeRequestRejectsBadNodeIDsAndTriggers(t *testing.T) {
	validCases := []struct {
		name    string
		request ProbeRequest
	}{
		{name: "manual with no node", request: ProbeRequest{Trigger: "manual"}},
		{name: "deploy with no node", request: ProbeRequest{Trigger: "deploy", NodeIDs: []string{}}},
		{name: "two distinct nodes", request: ProbeRequest{Trigger: "manual", NodeIDs: []string{"next_post", "fetch_mentions"}}},
		{name: "finder E30 a long id has no length limit", request: ProbeRequest{Trigger: "manual", NodeIDs: []string{"a" + strings.Repeat("b_1", 70)}}},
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
		request       ProbeRequest
		expectedField string
	}{
		{name: "uppercase id", request: ProbeRequest{Trigger: "manual", NodeIDs: []string{"Publish"}}, expectedField: "node"},
		{name: "id starting with a digit", request: ProbeRequest{Trigger: "manual", NodeIDs: []string{"1a"}}, expectedField: "node"},
		{name: "finder E30 blank id", request: ProbeRequest{Trigger: "manual", NodeIDs: []string{""}}, expectedField: "node"},
		{name: "id with a space", request: ProbeRequest{Trigger: "manual", NodeIDs: []string{"next post"}}, expectedField: "node"},
		{name: "id with a dash", request: ProbeRequest{Trigger: "manual", NodeIDs: []string{"next-post"}}, expectedField: "node"},
		{name: "E06 duplicate id", request: ProbeRequest{Trigger: "manual", NodeIDs: []string{"next_post", "next_post"}}, expectedField: "node"},
		{name: "trigger update is not for the CLI", request: ProbeRequest{Trigger: "update"}, expectedField: "trigger"},
		{name: "finder E30 empty trigger", request: ProbeRequest{Trigger: ""}, expectedField: "trigger"},
		{name: "capitalised trigger", request: ProbeRequest{Trigger: "Manual"}, expectedField: "trigger"},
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
