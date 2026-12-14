package deployerrors_test

import (
	"errors"
	"testing"

	deployerrors "harness_cli/internal/apperrors/deployerrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// errLiveReadProbeErrorsCause is a plain error used as the wrapped cause.
var errLiveReadProbeErrorsCause = errors.New("disk full")

// TestLiveReadProbeErrorsHaveTheDocumentedCodesAndMessages checks the spec S77 §4.5 table: message, exit code and
// error code of each live read probe error.
func TestLiveReadProbeErrorsHaveTheDocumentedCodesAndMessages(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedCode     string
		expectedExitCode int
		expectedMessage  string
	}{
		{"run failed timed out with a cause", deployerrors.NewErrLiveProbeRunFailed("timed_out", "", errLiveReadProbeErrorsCause), "live_probe_run_failed", sharederrors.ExitCodeDependencyUnavailable, "the live read probe could not run (timed_out): disk full"},
		{"run failed node not started with a cause", deployerrors.NewErrLiveProbeRunFailed("node_not_started", "", errLiveReadProbeErrorsCause), "live_probe_run_failed", sharederrors.ExitCodeDependencyUnavailable, "the live read probe could not run (node_not_started): disk full"},
		{"run failed detail wins over the cause", deployerrors.NewErrLiveProbeRunFailed("bad_report", "forge probe: unexpected Error", errLiveReadProbeErrorsCause), "live_probe_run_failed", sharederrors.ExitCodeDependencyUnavailable, "the live read probe could not run (bad_report): forge probe: unexpected Error"},
		{"run failed without detail or cause", deployerrors.NewErrLiveProbeRunFailed("bad_exit", "", nil), "live_probe_run_failed", sharederrors.ExitCodeDependencyUnavailable, "the live read probe could not run (bad_exit)"},
		{"misconfigured", deployerrors.NewErrLiveProbeMisconfigured("NodeRunner"), "live_probe_misconfigured", sharederrors.ExitCodeInternalError, "live read probe is not wired: NodeRunner is missing or invalid"},
		{"saving", deployerrors.NewErrSavingLiveProbe(errLiveReadProbeErrorsCause), "live_probe_save_failed", sharederrors.ExitCodeInternalError, "could not save the live read probe record: disk full"},
		{"record corrupt", deployerrors.NewErrLiveProbeRecordCorrupt("probes/run-20261128T090000-0a1b2c.json"), "live_probe_record_corrupt", sharederrors.ExitCodeInternalError, "probes/run-20261128T090000-0a1b2c.json is not a valid probe record"},
		{"unsupported version", deployerrors.NewErrUnsupportedLiveProbeVersion(2, 1), "live_probe_version_unsupported", sharederrors.ExitCodeInternalError, "probe record has schema_version 2, but this forge reads up to 1"},
		{"checking a file", deployerrors.NewErrCheckingLiveProbeFile("connectors.json", errLiveReadProbeErrorsCause), "live_probe_file_check_failed", sharederrors.ExitCodeInternalError, "could not check whether connectors.json exists: disk full"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			codedError, isCoded := testCase.err.(interface{ ErrorCode() string })

			if !isCoded || codedError.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q", testCase.expectedCode)
			}
			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(testCase.err))
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}
}

// TestLiveReadProbeWrappingErrorsUnwrapToTheirCause checks that the wrapping probe errors keep their cause (§4.5).
func TestLiveReadProbeWrappingErrorsUnwrapToTheirCause(t *testing.T) {
	wrappingErrors := []error{
		deployerrors.NewErrLiveProbeRunFailed("node_not_started", "", errLiveReadProbeErrorsCause),
		deployerrors.NewErrSavingLiveProbe(errLiveReadProbeErrorsCause),
		deployerrors.NewErrCheckingLiveProbeFile("src/probe.ts", errLiveReadProbeErrorsCause),
	}
	for _, wrappingError := range wrappingErrors {
		isCause := errors.Is(wrappingError, errLiveReadProbeErrorsCause)

		if !isCause {
			t.Errorf("expected %v to unwrap to its cause", wrappingError)
		}
	}
}
