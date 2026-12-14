package adopterrors_test

import (
	"errors"
	"testing"

	adopterrors "harness_cli/internal/apperrors/adopterrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// errAdoptErrorsCause is the wrapped error used by the adopt error table.
var errAdoptErrorsCause = errors.New("cause")

// adoptErrorCode is what every adopt error offers: a message, an exit code and an error code.
type adoptErrorCode interface {
	error
	ExitCode() int
	ErrorCode() string
}

// asAdoptErrorCode turns a returned error into the adoptErrorCode view, or fails the test.
func asAdoptErrorCode(t *testing.T, err error) adoptErrorCode {
	t.Helper()
	var coded adoptErrorCode
	if !errors.As(err, &coded) {
		t.Fatalf("expected an error with an exit code and an error code, got %T", err)
	}
	return coded
}

// Every adopt error keeps its message, exit code and error code (spec 4.7).
func TestAdoptErrorsKeepMessagesAndCodes(t *testing.T) {
	tests := []struct {
		name         string
		err          adoptErrorCode
		wantMessage  string
		wantExitCode int
		wantCode     string
		wantWrapped  bool
	}{
		{"not found", asAdoptErrorCode(t, adopterrors.NewErrAdoptSourceNotFound("a.json")), "cannot adopt a.json: the file does not exist in the project folder", sharederrors.ExitCodeNotFound, "adopt_source_not_found", false},
		{"too large", asAdoptErrorCode(t, adopterrors.NewErrAdoptSourceTooLarge("a.sh", 20, 10)), "a.sh is 20 bytes; adopt reads at most 10", sharederrors.ExitCodeInvalidInput, "adopt_source_too_large", false},
		{"unsupported", asAdoptErrorCode(t, adopterrors.NewErrAdoptUnsupportedSource("a.txt", ".txt")), "cannot tell what a.txt is (.txt); use --kind n8n or --kind script", sharederrors.ExitCodeInvalidInput, "adopt_source_unsupported", false},
		{"invalid", asAdoptErrorCode(t, adopterrors.NewErrAdoptSourceInvalid("a.json", "no nodes")), "a.json is not an n8n workflow export: no nodes", sharederrors.ExitCodeInvalidInput, "adopt_source_invalid", false},
		{"would overwrite", asAdoptErrorCode(t, adopterrors.NewErrAdoptWouldOverwrite("spec.yaml")), "adopt would overwrite spec.yaml; adopt only into a new project", sharederrors.ExitCodeConflict, "adopt_would_overwrite", false},
		{"inference failed", asAdoptErrorCode(t, adopterrors.NewErrAdoptInferenceFailed([]string{"a", "b"})), "could not infer a spec from the script: a; b", sharederrors.ExitCodeBlocked, "adopt_inference_failed", false},
		{"spec invalid", asAdoptErrorCode(t, adopterrors.NewErrAdoptedSpecInvalid([]string{"a", "b"})), "the adopted spec is not valid: a; b", sharederrors.ExitCodeBlocked, "adopted_spec_invalid", false},
		{"intent invalid", asAdoptErrorCode(t, adopterrors.NewErrAdoptedIntentInvalid([]string{"a", "b"})), "the adopted intent is not valid: a; b", sharederrors.ExitCodeInternalError, "adopted_intent_invalid", false},
		{"loading source", asAdoptErrorCode(t, adopterrors.NewErrLoadingAdoptSource("a.json", errAdoptErrorsCause)), "could not read a.json: cause", sharederrors.ExitCodeInternalError, "adopt_source_load_failed", true},
		{"checking target", asAdoptErrorCode(t, adopterrors.NewErrCheckingAdoptTarget("spec.yaml", errAdoptErrorsCause)), "could not check whether spec.yaml already exists: cause", sharederrors.ExitCodeInternalError, "adopt_target_check_failed", true},
		{"saving", asAdoptErrorCode(t, adopterrors.NewErrSavingAdoption("spec.yaml", errAdoptErrorsCause)), "could not save spec.yaml: cause; nothing was kept", sharederrors.ExitCodeInternalError, "adopt_save_failed", true},
		{"cancelled", asAdoptErrorCode(t, adopterrors.NewErrAdoptCancelled(errAdoptErrorsCause)), "adopt cancelled: cause; nothing was written", sharederrors.ExitCodeCancelled, "adopt_cancelled", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.err.Error() != test.wantMessage {
				t.Errorf("expected message %q, got %q", test.wantMessage, test.err.Error())
			}
			if test.err.ExitCode() != test.wantExitCode {
				t.Errorf("expected exit code %d, got %d", test.wantExitCode, test.err.ExitCode())
			}
			if test.wantCode != "" && test.err.ErrorCode() != test.wantCode {
				t.Errorf("expected error code %q, got %q", test.wantCode, test.err.ErrorCode())
			}
			if test.wantWrapped && !errors.Is(test.err, errAdoptErrorsCause) {
				t.Errorf("expected the error to wrap its cause")
			}
		})
	}
}
