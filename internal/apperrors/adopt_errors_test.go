package apperrors

import (
	"errors"
	"testing"
)

// adoptErrorsCause is the wrapped error used by the adopt error table.
var adoptErrorsCause = errors.New("cause")

// Every adopt error keeps its message, exit code and error code (spec 4.7).
func TestAdoptErrorsKeepMessagesAndCodes(t *testing.T) {
	type adoptErrorCode interface {
		error
		ExitCode() int
		ErrorCode() string
	}
	tests := []struct {
		name         string
		err          adoptErrorCode
		wantMessage  string
		wantExitCode int
		wantCode     string
		wantWrapped  bool
	}{
		{"not found", NewErrAdoptSourceNotFound("a.json").(adoptErrorCode), "cannot adopt a.json: the file does not exist in the project folder", ExitCodeNotFound, "adopt_source_not_found", false},
		{"too large", NewErrAdoptSourceTooLarge("a.sh", 20, 10).(adoptErrorCode), "a.sh is 20 bytes; adopt reads at most 10", ExitCodeInvalidInput, "adopt_source_too_large", false},
		{"unsupported", NewErrAdoptUnsupportedSource("a.txt", ".txt").(adoptErrorCode), "cannot tell what a.txt is (.txt); use --kind n8n or --kind script", ExitCodeInvalidInput, "adopt_source_unsupported", false},
		{"invalid", NewErrAdoptSourceInvalid("a.json", "no nodes").(adoptErrorCode), "a.json is not an n8n workflow export: no nodes", ExitCodeInvalidInput, "adopt_source_invalid", false},
		{"would overwrite", NewErrAdoptWouldOverwrite("spec.yaml").(adoptErrorCode), "adopt would overwrite spec.yaml; adopt only into a new project", ExitCodeConflict, "adopt_would_overwrite", false},
		{"inference failed", NewErrAdoptInferenceFailed([]string{"a", "b"}).(adoptErrorCode), "could not infer a spec from the script: a; b", ExitCodeBlocked, "adopt_inference_failed", false},
		{"spec invalid", NewErrAdoptedSpecInvalid([]string{"a", "b"}).(adoptErrorCode), "the adopted spec is not valid: a; b", ExitCodeBlocked, "adopted_spec_invalid", false},
		{"intent invalid", NewErrAdoptedIntentInvalid([]string{"a", "b"}).(adoptErrorCode), "the adopted intent is not valid: a; b", ExitCodeInternalError, "adopted_intent_invalid", false},
		{"loading source", NewErrLoadingAdoptSource("a.json", adoptErrorsCause).(adoptErrorCode), "could not read a.json: cause", ExitCodeInternalError, "adopt_source_load_failed", true},
		{"checking target", NewErrCheckingAdoptTarget("spec.yaml", adoptErrorsCause).(adoptErrorCode), "could not check whether spec.yaml already exists: cause", ExitCodeInternalError, "adopt_target_check_failed", true},
		{"saving", NewErrSavingAdoption("spec.yaml", adoptErrorsCause).(adoptErrorCode), "could not save spec.yaml: cause; nothing was kept", ExitCodeInternalError, "adopt_save_failed", true},
		{"cancelled", NewErrAdoptCancelled(adoptErrorsCause).(adoptErrorCode), "adopt cancelled: cause; nothing was written", ExitCodeCancelled, "adopt_cancelled", true},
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
			if test.wantWrapped && !errors.Is(test.err, adoptErrorsCause) {
				t.Errorf("expected the error to wrap its cause")
			}
		})
	}
}
