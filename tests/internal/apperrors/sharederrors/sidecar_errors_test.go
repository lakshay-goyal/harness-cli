package sharederrors_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	sharederrors "harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// T41 (§4.8, E63): every sidecar error has its exit code, its ErrorCode and a message that names the
// language or the method.
func TestSidecarErrorsHaveTheirExitAndErrorCodes(t *testing.T) {
	cause := errors.New("underlying cause")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedInMessage string
	}{
		{name: "unavailable", err: &sharederrors.ErrSidecarUnavailable{Language: "typescript", Reason: "could not start", Cause: cause}, expectedExitCode: 9, expectedErrorCode: "sidecar_unavailable", expectedInMessage: "typescript"},
		{name: "protocol mismatch", err: &sharederrors.ErrSidecarProtocolMismatch{Language: "python", Field: "protocol_version"}, expectedExitCode: 9, expectedErrorCode: "sidecar_protocol_mismatch", expectedInMessage: "python"},
		{name: "crashed", err: &sharederrors.ErrSidecarCrashed{Language: "typescript", ExitStatus: 3, Cause: cause}, expectedExitCode: 9, expectedErrorCode: "sidecar_crashed", expectedInMessage: "typescript"},
		{name: "protocol violation", err: &sharederrors.ErrSidecarProtocolViolation{Language: "typescript", Reason: "line too long"}, expectedExitCode: 9, expectedErrorCode: "sidecar_protocol_violation", expectedInMessage: "typescript"},
		{name: "closed", err: &sharederrors.ErrSidecarClosed{Language: "python"}, expectedExitCode: 1, expectedErrorCode: "sidecar_closed", expectedInMessage: "python"},
		{name: "home unknown", err: &sharederrors.ErrSidecarHomeUnknown{Cause: cause}, expectedExitCode: 1, expectedErrorCode: "sidecar_home_unknown", expectedInMessage: "working directory"},
		{name: "call timed out", err: &sharederrors.ErrSidecarCallTimedOut{Method: "agent.run", Cause: cause}, expectedExitCode: 9, expectedErrorCode: "sidecar_call_timed_out", expectedInMessage: "agent.run"},
		{name: "call cancelled", err: &sharederrors.ErrSidecarCallCancelled{Method: "agent.run", Cause: cause}, expectedExitCode: 10, expectedErrorCode: "sidecar_call_cancelled", expectedInMessage: "agent.run"},
		{name: "message too large", err: &sharederrors.ErrSidecarMessageTooLarge{Method: "agent.run", Size: 9, Limit: 8}, expectedExitCode: 1, expectedErrorCode: "sidecar_message_too_large", expectedInMessage: "agent.run"},
		{name: "capability not supported", err: &sharederrors.ErrCapabilityNotSupported{Language: "typescript", Capability: "text.extract"}, expectedExitCode: 9, expectedErrorCode: "capability_not_supported", expectedInMessage: "AI helper is not installed completely"},
		{name: "run aborted", err: &sharederrors.ErrSidecarRunAborted{Method: "agent.run", Message: "aborted"}, expectedExitCode: 10, expectedErrorCode: "sidecar_run_aborted", expectedInMessage: "agent.run"},
		{name: "upstream", err: &sharederrors.ErrSidecarUpstream{Method: "agent.run", Message: "sdk broke"}, expectedExitCode: 9, expectedErrorCode: "sidecar_upstream_error", expectedInMessage: "agent.run"},
		{name: "budget exceeded", err: &sharederrors.ErrSidecarBudgetExceeded{Method: "agent.run", Message: "over budget"}, expectedExitCode: 10, expectedErrorCode: "sidecar_budget_exceeded", expectedInMessage: "agent.run"},
		{name: "call failed", err: &sharederrors.ErrSidecarCallFailed{Method: "agent.fork", Message: "odd", Code: 7}, expectedExitCode: 1, expectedErrorCode: "sidecar_call_failed", expectedInMessage: "agent.fork"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
			var errorCoder types.ErrorCoder
			if !errors.As(testCase.err, &errorCoder) || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, errorCoder)
			}
			if !strings.Contains(testCase.err.Error(), testCase.expectedInMessage) {
				t.Errorf("expected the message to name %q, got %q", testCase.expectedInMessage, testCase.err.Error())
			}
		})
	}
	t.Run("unavailable message reads as the spec example", requireUnavailableMessageNamesLanguageAndReason)
	t.Run("capability error gives a fix and not the technical name", requireCapabilityErrorTextNamesNoTechnicalMethod)
	t.Run("errors with a cause keep it", requireSidecarErrorsKeepTheirCause)
	t.Run("remote errors return their data but never print it", requireRemoteErrorsReturnTheirDataButNeverPrintIt)
}

// requireUnavailableMessageNamesLanguageAndReason checks the spec's example message (part of T41).
func requireUnavailableMessageNamesLanguageAndReason(t *testing.T) {
	err := &sharederrors.ErrSidecarUnavailable{Language: "typescript", Reason: "it exited before answering sidecar.hello (exit status 1)"}

	message := err.Error()

	expectedMessage := "the typescript sidecar is unavailable: it exited before answering sidecar.hello (exit status 1)"
	if message != expectedMessage {
		t.Errorf("expected %q, got %q", expectedMessage, message)
	}
}

// requireCapabilityErrorTextNamesNoTechnicalMethod checks the S11 error text.
func requireCapabilityErrorTextNamesNoTechnicalMethod(t *testing.T) {
	err := sharederrors.NewErrCapabilityNotSupported("typescript", "agent.run")

	message := err.Error()

	if !strings.HasPrefix(message, "Forge's AI helper is not installed completely. Run: ") {
		t.Errorf("message = %q, want the S11 setup text", message)
	}
	if strings.Contains(message, "does not support") || strings.Contains(message, "agent.run") {
		t.Errorf("message = %q, must not show the technical method", message)
	}
	var capabilityError *sharederrors.ErrCapabilityNotSupported
	if !errors.As(err, &capabilityError) || capabilityError.Capability != "agent.run" {
		t.Errorf("expected the capability field to keep agent.run for the log")
	}
	if capabilityError.Fix == "" || !strings.Contains(capabilityError.Fix, "login") {
		t.Errorf("Fix = %q, want the full login command computed at construction", capabilityError.Fix)
	}
}

// F10: Error uses the stored Fix and is pure; a struct literal with a Fix does not need the executable path.
func TestCapabilityErrorUsesItsStoredFix(t *testing.T) {
	err := &sharederrors.ErrCapabilityNotSupported{Language: "typescript", Capability: "agent.run", Fix: "/custom/forge login"}

	if err.Error() != "Forge's AI helper is not installed completely. Run: /custom/forge login" {
		t.Errorf("Error() = %q, want the stored Fix", err.Error())
	}
}

// requireSidecarErrorsKeepTheirCause checks that the errors with a Cause keep it for errors.Is (part of T41).
func requireSidecarErrorsKeepTheirCause(t *testing.T) {
	cause := errors.New("underlying cause")
	errorsWithCause := []error{
		&sharederrors.ErrSidecarUnavailable{Language: "typescript", Reason: "x", Cause: cause},
		&sharederrors.ErrSidecarCrashed{Language: "typescript", Cause: cause},
		&sharederrors.ErrSidecarHomeUnknown{Cause: cause},
		&sharederrors.ErrSidecarCallTimedOut{Method: "agent.run", Cause: cause},
		&sharederrors.ErrSidecarCallCancelled{Method: "agent.run", Cause: cause},
	}

	for _, err := range errorsWithCause {
		if !errors.Is(err, cause) {
			t.Errorf("expected %T to keep its cause", err)
		}
	}
}

// requireRemoteErrorsReturnTheirDataButNeverPrintIt checks that the four remote errors return Data from
// ErrorData exactly, nil when absent, and never put it into Error() (part of T41, E31).
func requireRemoteErrorsReturnTheirDataButNeverPrintIt(t *testing.T) {
	data := json.RawMessage(`{"session_id":"secret-session-77","usage":{"cost_usd":1.5}}`)
	testCases := []struct {
		name string
		err  interface {
			error
			ErrorData() json.RawMessage
		}
		expectedData json.RawMessage
	}{
		{name: "run aborted with data", err: &sharederrors.ErrSidecarRunAborted{Method: "agent.run", Message: "aborted", Data: data}, expectedData: data},
		{name: "upstream without data", err: &sharederrors.ErrSidecarUpstream{Method: "agent.run", Message: "sdk broke"}, expectedData: nil},
		{name: "budget exceeded with data", err: &sharederrors.ErrSidecarBudgetExceeded{Method: "agent.run", Message: "over", Data: data}, expectedData: data},
		{name: "call failed with data", err: &sharederrors.ErrSidecarCallFailed{Method: "agent.run", Message: "odd", Code: 7, Data: data}, expectedData: data},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualData := testCase.err.ErrorData()

			if string(actualData) != string(testCase.expectedData) || (testCase.expectedData == nil && actualData != nil) {
				t.Errorf("expected data %s, got %s", testCase.expectedData, actualData)
			}
			if strings.Contains(testCase.err.Error(), "secret-session-77") {
				t.Errorf("expected Error() not to contain the data, got %q", testCase.err.Error())
			}
		})
	}
}
