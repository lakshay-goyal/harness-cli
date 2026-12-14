package monitor_test

import (
	"errors"
	"strings"
	"testing"

	monitor "harness_cli/internal/services/monitor"

	"harness_cli/internal/apperrors/sharederrors"
)

// T01 (R02, R03; spec E01, E02, E03; finder E01, E03, E04): ValidateUpdateRequest refuses every bad shape with
// ErrInvalidInput (exit 2) naming the field: a blank, too long or control-character change; an unknown or wrongly
// cased trigger; a too long or control-character detail; and any changed-claim id that is not ^C[0-9]+$.
func TestValidateUpdateRequestRejectsBadShapes(t *testing.T) {
	testCases := []struct {
		name      string
		request   monitor.UpdateRequest
		wantField string
	}{
		{name: "E01 blank change", request: monitor.UpdateRequest{Change: "   "}, wantField: "change"},
		{name: "empty change", request: monitor.UpdateRequest{Change: ""}, wantField: "change"},
		{name: "only newline and tab", request: monitor.UpdateRequest{Change: "\n\t\n"}, wantField: "change"},
		{name: "E02 change of 2001 characters", request: monitor.UpdateRequest{Change: strings.Repeat("a", 2001)}, wantField: "change"},
		{name: "change of 2001 runes", request: monitor.UpdateRequest{Change: strings.Repeat("é", 2001)}, wantField: "change"},
		{name: "E02 change with NUL", request: monitor.UpdateRequest{Change: "post\x00 more"}, wantField: "change"},
		{name: "change with escape", request: monitor.UpdateRequest{Change: "post \x1b[31m red"}, wantField: "change"},
		{name: "E03 trigger manual", request: monitor.UpdateRequest{Change: "x", TriggerKind: "manual"}, wantField: "trigger"},
		{name: "trigger wrong case", request: monitor.UpdateRequest{Change: "x", TriggerKind: "USER_REQUEST"}, wantField: "trigger"},
		{name: "detail of 501 characters", request: monitor.UpdateRequest{Change: "x", TriggerDetail: strings.Repeat("d", 501)}, wantField: "detail"},
		{name: "detail with bell", request: monitor.UpdateRequest{Change: "x", TriggerDetail: "ring \x07"}, wantField: "detail"},
		{name: "detail with newline", request: monitor.UpdateRequest{Change: "x", TriggerDetail: "two\nlines"}, wantField: "detail"},
		{name: "claim X1", request: monitor.UpdateRequest{Change: "x", ChangedClaims: []string{"X1"}}, wantField: "changed_claims"},
		{name: "claim lower case", request: monitor.UpdateRequest{Change: "x", ChangedClaims: []string{"c7"}}, wantField: "changed_claims"},
		{name: "claim empty element", request: monitor.UpdateRequest{Change: "x", ChangedClaims: []string{"C7", "", "C12"}}, wantField: "changed_claims"},
		{name: "claim with a space", request: monitor.UpdateRequest{Change: "x", ChangedClaims: []string{"C7", " C12"}}, wantField: "changed_claims"},
		{name: "claim C alone", request: monitor.UpdateRequest{Change: "x", ChangedClaims: []string{"C"}}, wantField: "changed_claims"},
		{name: "claim with suffix", request: monitor.UpdateRequest{Change: "x", ChangedClaims: []string{"C7a"}}, wantField: "changed_claims"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := monitor.ValidateUpdateRequest(testCase.request)

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInput.Field != testCase.wantField {
				t.Errorf("expected field %q, got %q", testCase.wantField, invalidInput.Field)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T39 (R02, R03; finder E01, E02, E03, E04): the limits count runes, not bytes, and the edges are allowed: a change
// of exactly 2000 characters (ASCII, accented or emoji), a change with newlines and tabs, a blank trigger, each of the
// three trigger kinds, a 500-rune detail, and claim ids C0, C7 and C12.
func TestValidateUpdateRequestAcceptsBoundaryShapes(t *testing.T) {
	testCases := []struct {
		name    string
		request monitor.UpdateRequest
	}{
		{name: "2000 ASCII characters", request: monitor.UpdateRequest{Change: strings.Repeat("a", 2000)}},
		{name: "2000 accented runes", request: monitor.UpdateRequest{Change: strings.Repeat("é", 2000)}},
		{name: "2000 emoji runes", request: monitor.UpdateRequest{Change: strings.Repeat("🚀", 2000)}},
		{name: "2000 CJK runes", request: monitor.UpdateRequest{Change: strings.Repeat("投", 2000)}},
		{name: "newline and tab", request: monitor.UpdateRequest{Change: "also post to LinkedIn\n\tand keep X"}},
		{name: "blank trigger means user_request", request: monitor.UpdateRequest{Change: "x", TriggerKind: ""}},
		{name: "user_request", request: monitor.UpdateRequest{Change: "x", TriggerKind: "user_request"}},
		{name: "monitor_alert", request: monitor.UpdateRequest{Change: "x", TriggerKind: "monitor_alert"}},
		{name: "research_expiry", request: monitor.UpdateRequest{Change: "x", TriggerKind: "research_expiry"}},
		{name: "500-rune detail", request: monitor.UpdateRequest{Change: "x", TriggerDetail: strings.Repeat("ü", 500)}},
		{name: "claims", request: monitor.UpdateRequest{Change: "x", TriggerKind: "research_expiry", ChangedClaims: []string{"C0", "C7", "C12"}}},
		{name: "no claims", request: monitor.UpdateRequest{Change: "x", ChangedClaims: nil}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := monitor.ValidateUpdateRequest(testCase.request)

			if err != nil {
				t.Errorf("expected the request to be valid, got %v", err)
			}
		})
	}
}
