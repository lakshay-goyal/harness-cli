package deployerrors_test

import (
	"errors"
	"testing"

	deployerrors "harness_cli/internal/apperrors/deployerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Review B24: every version error keeps the exit code, error code and message the user sees.
func TestVersionErrorsHaveTheirExitCodesAndMessages(t *testing.T) {
	cause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
	}{
		{name: "version not found", err: deployerrors.NewErrVersionNotFound("v1.2.0"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "version_not_found",
			expectedMessage: "version v1.2.0 is not in the version store"},
		{name: "version incomplete", err: deployerrors.NewErrVersionIncomplete("v1.2.0"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "version_incomplete",
			expectedMessage: "version v1.2.0 was never finished (no meta.json); record a new version instead"},
		{name: "no live version", err: deployerrors.NewErrNoLiveVersion(),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "no_live_version",
			expectedMessage: "no version is live yet; deploy the workflow and let its canary pass first"},
		{name: "no earlier version", err: deployerrors.NewErrNoEarlierVersion("v1.0.0"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "no_earlier_live_version",
			expectedMessage: "no version older than v1.0.0 was ever live; nothing to roll back to"},
		{name: "source not found", err: deployerrors.NewErrVersionSourceNotFound("spec.yaml"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "version_source_not_found",
			expectedMessage: "cannot record a version: spec.yaml does not exist"},
		{name: "version already exists", err: deployerrors.NewErrVersionAlreadyExists("v1.2.0"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "version_already_exists",
			expectedMessage: "version v1.2.0 already exists and versions are never rewritten"},
		{name: "version already live", err: deployerrors.NewErrVersionAlreadyLive("v1.2.0"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "version_already_live",
			expectedMessage: "version v1.2.0 is already live"},
		{name: "version not newer", err: deployerrors.NewErrVersionNotNewer("v1.0.0", "v1.2.0"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "version_not_newer",
			expectedMessage: "version v1.0.0 is not newer than the live version v1.2.0; use forge rollback to go back"},
		{name: "version never live", err: deployerrors.NewErrVersionNeverLive("v1.1.0"),
			expectedExitCode: sharederrors.ExitCodeGateNotPassed, expectedErrorCode: "version_never_live",
			expectedMessage: "version v1.1.0 was never live; only versions that passed promotion can be rolled back to"},
		{name: "version not verified", err: deployerrors.NewErrVersionNotVerified("fail"),
			expectedExitCode: sharederrors.ExitCodeGateNotPassed, expectedErrorCode: "version_not_verified",
			expectedMessage: "the verify report verdict is fail; only pass or pass_with_warnings can be recorded"},
		{name: "report mismatch with long and short hashes", err: deployerrors.NewErrVersionReportMismatch("0123456789abcdef", "abc"),
			expectedExitCode: sharederrors.ExitCodeGateNotPassed, expectedErrorCode: "version_report_mismatch",
			expectedMessage: "the verify report checked spec abc, not this spec 0123456789ab; run forge verify again"},
		{name: "promotion refused", err: deployerrors.NewErrPromotionRefused("v1.2.0", []string{"canary_runs", "error_rate"}),
			expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedErrorCode: "promotion_refused",
			expectedMessage: "version v1.2.0 cannot be promoted: canary_runs, error_rate"},
		{name: "source invalid", err: deployerrors.NewErrVersionSourceInvalid("verify-report.json", cause),
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "version_source_invalid",
			expectedMessage: "verify-report.json is not a valid verify report: disk full"},
		{name: "loading source failed", err: deployerrors.NewErrLoadingVersionSource("spec.yaml", cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "version_source_load_failed",
			expectedMessage: "could not read spec.yaml: disk full"},
		{name: "saving version failed", err: deployerrors.NewErrSavingVersion("v1.2.0", cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "version_save_failed",
			expectedMessage: "could not save version v1.2.0: disk full"},
		{name: "loading store failed", err: deployerrors.NewErrLoadingVersionStore(cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "version_store_load_failed",
			expectedMessage: "could not read the version store: disk full"},
		{name: "store corrupt", err: deployerrors.NewErrVersionStoreCorrupt("versions/index.json", "bad json"),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "version_store_corrupt",
			expectedMessage: "the version store file versions/index.json is damaged: bad json"},
		{name: "version corrupt", err: deployerrors.NewErrVersionCorrupt("v1.2.0", "spec.yaml", "does not match its hash"),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "version_corrupt",
			expectedMessage: "version v1.2.0 is damaged: spec.yaml does not match its hash; it cannot be made live"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)
			var errorCoder types.ErrorCoder
			isErrorCoder := errors.As(testCase.err, &errorCoder)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
			if !isErrorCoder || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, testCase.err)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}
}

// Review B24: the version errors that wrap a lower-level failure give it back through Unwrap.
func TestVersionWrappingErrorsUnwrapToTheirCause(t *testing.T) {
	cause := errors.New("disk full")
	wrappingErrors := []error{
		deployerrors.NewErrVersionSourceInvalid("verify-report.json", cause),
		deployerrors.NewErrLoadingVersionSource("spec.yaml", cause),
		deployerrors.NewErrSavingVersion("v1.2.0", cause),
		deployerrors.NewErrLoadingVersionStore(cause),
	}

	for _, wrappingError := range wrappingErrors {
		if !errors.Is(wrappingError, cause) {
			t.Errorf("expected %T to unwrap to its cause", wrappingError)
		}
	}
}
