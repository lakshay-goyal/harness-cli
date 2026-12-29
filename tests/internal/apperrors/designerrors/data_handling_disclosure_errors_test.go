package designerrors_test

import (
	"errors"
	"strings"
	"testing"

	designerrors "harness_cli/internal/apperrors/designerrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// T47 (§4.2): every data-handling error has its exit code, error code and message.
func TestDataHandlingErrorsHaveExitCodesCodesAndMessages(t *testing.T) {
	diskError := errors.New("disk full")
	testCases := []struct {
		name            string
		err             error
		expectedExit    int
		expectedCode    string
		expectedMessage string
	}{
		{"undeclared", designerrors.NewErrDataHandlingUndeclared("c", []string{"send", "notify"}), sharederrors.ExitCodeCheckFailed, "data_handling_undeclared",
			`variant "c" cannot be picked: node(s) send data off the machine without declaring where (send, notify); ask Forge in the chat to design again and name where that data goes (run_design)`},
		{"not recorded", designerrors.NewErrDataHandlingNotRecorded(), sharederrors.ExitCodeNotFound, "data_handling_not_recorded",
			"no data-handling record for the picked spec; ask Forge in the chat to run the design again (run_design)"},
		{"stale", designerrors.NewErrDataHandlingStale("aaa", "bbb"), sharederrors.ExitCodeConflict, "data_handling_stale",
			"the data-handling record does not match spec.yaml; ask Forge in the chat to run the design again (run_design)"},
		{"corrupt", designerrors.NewErrDataHandlingFileCorrupt("data_handling.json", "unsupported schema_version 2", nil), sharederrors.ExitCodeInvalidInput, "data_handling_file_corrupt",
			"data_handling.json cannot be used: unsupported schema_version 2; ask Forge in the chat to run the design again (run_design)"},
		{"load failed", designerrors.NewErrLoadingDataHandling(diskError), sharederrors.ExitCodeInternalError, "data_handling_load_failed",
			"cannot read data_handling.json: disk full"},
		{"save failed", designerrors.NewErrSavingDataHandling(diskError), sharederrors.ExitCodeInternalError, "data_handling_save_failed",
			"cannot save data_handling.json: disk full"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExit {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExit, sharederrors.ExitCodeFor(testCase.err))
			}
			if codeError, isCoded := testCase.err.(interface{ ErrorCode() string }); !isCoded || codeError.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedCode, testCase.err)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}
	if !errors.Is(designerrors.NewErrLoadingDataHandling(diskError), diskError) || !errors.Is(designerrors.NewErrSavingDataHandling(diskError), diskError) {
		t.Errorf("expected the load and save errors to unwrap to the cause")
	}
}

// T46 (E14, §4.2): the undeclared error shows control characters in node ids as "?".
func TestDataHandlingUndeclaredErrorReplacesControlCharactersInNodeIDs(t *testing.T) {
	err := designerrors.NewErrDataHandlingUndeclared("c", []string{"se\x1b[31mnd", "no\ntify", "c1\u0085x"})

	message := err.Error()

	for _, forbidden := range []string{"\x1b", "\n", "\u0085"} {
		if strings.Contains(message, forbidden) {
			t.Errorf("expected no control character %q in %q", forbidden, message)
		}
	}
	if !strings.Contains(message, "se?[31mnd, no?tify, c1?x") {
		t.Errorf("expected control characters replaced by ?, got %q", message)
	}
}
