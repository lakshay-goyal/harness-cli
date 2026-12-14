package verifyerrors_test

import (
	"errors"
	"testing"

	verifyerrors "harness_cli/internal/apperrors/verifyerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// T02 (R19, R21; §4.8): every fix-loop error has its exit code, error code and message, the three
// ErrFixBudgetExhausted messages follow the stop reason, and the wrapping errors keep their cause.
func TestFixErrorsKeepExitCodesMessagesAndCauses(t *testing.T) {
	fixCause := errors.New("disk full")
	blockedReportPath := "reports/blocked-2026-11-28T09-00.json"
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{
			name:             "budget exhausted after tries",
			err:              verifyerrors.NewErrFixBudgetExhausted(blockedReportPath, "tries_exhausted", "draft", "L1", "out.text.length <= 280", 3),
			expectedExitCode: sharederrors.ExitCodeBlocked, expectedErrorCode: "fix_budget_exhausted",
			expectedMessage: `verification is blocked after 3 fix tries: node "draft" still fails L1 out.text.length <= 280 (report: reports/blocked-2026-11-28T09-00.json)`,
		},
		{
			name:             "budget exhausted by tokens",
			err:              verifyerrors.NewErrFixBudgetExhausted(blockedReportPath, "token_budget_exhausted", "draft", "L1", "out.text.length <= 280", 1),
			expectedExitCode: sharederrors.ExitCodeBlocked, expectedErrorCode: "fix_budget_exhausted",
			expectedMessage: `verification is blocked after 1 fix tries: node "draft" still fails L1 out.text.length <= 280 (report: reports/blocked-2026-11-28T09-00.json)`,
		},
		{
			name:             "not fixable",
			err:              verifyerrors.NewErrFixBudgetExhausted(blockedReportPath, "not_fixable", "", "L0", "", 0),
			expectedExitCode: sharederrors.ExitCodeBlocked, expectedErrorCode: "fix_budget_exhausted",
			expectedMessage: "verification is blocked: L0 failed and the builder cannot fix it (report: reports/blocked-2026-11-28T09-00.json)",
		},
		{
			name:             "repeated fix",
			err:              verifyerrors.NewErrFixBudgetExhausted(blockedReportPath, "repeated_fix", "draft", "L1", "out.text.length <= 280", 2),
			expectedExitCode: sharederrors.ExitCodeBlocked, expectedErrorCode: "fix_budget_exhausted",
			expectedMessage: `verification is blocked: the builder repeated an earlier fix for node "draft" (report: reports/blocked-2026-11-28T09-00.json)`,
		},
		{
			name:             "builder unavailable",
			err:              verifyerrors.NewErrFixBuilderUnavailable("draft", fixCause),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "fix_builder_unavailable",
			expectedMessage: `the builder could not run for node "draft": disk full`, expectedCause: fixCause,
		},
		{
			name:             "saving the blocked report",
			err:              verifyerrors.NewErrSavingBlockedReport(fixCause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "blocked_report_save_failed",
			expectedMessage: "could not save the blocked report: disk full", expectedCause: fixCause,
		},
		{
			name:             "misconfigured",
			err:              verifyerrors.NewErrFixMisconfigured("CoreAdapter"),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "fix_misconfigured",
			expectedMessage: "the fix loop is not wired: CoreAdapter is missing",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			exitCode := sharederrors.ExitCodeFor(testCase.err)
			message := testCase.err.Error()
			var errorCoder types.ErrorCoder
			hasErrorCode := errors.As(testCase.err, &errorCoder)

			if exitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, exitCode)
			}
			if !hasErrorCode || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, errorCoder)
			}
			if message != testCase.expectedMessage {
				t.Errorf("expected message\n%q\ngot\n%q", testCase.expectedMessage, message)
			}
			if testCase.expectedCause != nil && !errors.Is(testCase.err, testCase.expectedCause) {
				t.Errorf("expected the cause to be kept, got %v", testCase.err)
			}
		})
	}
}

// T02 (R19; §4.8): ErrFixBudgetExhausted keeps every field so callers can read the report path and the open node.
func TestErrFixBudgetExhaustedKeepsItsFields(t *testing.T) {
	err := verifyerrors.NewErrFixBudgetExhausted("reports/blocked-2026-11-28T09-00.json", "tries_exhausted", "draft", "L1", "out.text.length <= 280", 3)

	var budgetExhausted *verifyerrors.ErrFixBudgetExhausted
	if !errors.As(err, &budgetExhausted) {
		t.Fatalf("expected *ErrFixBudgetExhausted, got %T", err)
	}
	expected := verifyerrors.ErrFixBudgetExhausted{
		ReportPath: "reports/blocked-2026-11-28T09-00.json", StopReason: "tries_exhausted",
		NodeID: "draft", Layer: "L1", Assertion: "out.text.length <= 280", Attempts: 3,
	}
	if *budgetExhausted != expected {
		t.Errorf("expected %+v, got %+v", expected, *budgetExhausted)
	}
}
