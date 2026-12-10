package deployerrors

import (
	"errors"
	"fmt"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
)

// Review B24: every deploy error keeps the exit code, error code and message the user sees.
func TestDeployErrorsHaveTheirExitCodesAndMessages(t *testing.T) {
	cause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
	}{
		{name: "deployment not found", err: NewErrDeploymentNotFound(".forge/deployment.json"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "deployment_not_found",
			expectedMessage: "nothing is deployed (no active deployment in .forge/deployment.json); run forge deploy"},
		{name: "already deployed", err: NewErrAlreadyDeployed("x-posts", "canary"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "already_deployed",
			expectedMessage: "x-posts is already deployed (status canary); run forge undeploy first"},
		{name: "deployed workflow immutable", err: NewErrDeployedWorkflowImmutable("forge build", "x-posts", "live"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "deployed_workflow_immutable",
			expectedMessage: "forge build would change the deployed workflow x-posts (status live) in place; use forge update to change it, or forge undeploy first"},
		{name: "trigger unsupported", err: NewErrDeployTriggerUnsupported("webhook"),
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "deploy_trigger_unsupported",
			expectedMessage: `local-cron can only run schedule or poll triggers, not "webhook"`},
		{name: "autonomy refused", err: NewErrDeployAutonomyRefused("L3", "the workflow sends money"),
			expectedExitCode: sharederrors.ExitCodePolicyRefused, expectedErrorCode: "deploy_autonomy_refused",
			expectedMessage: "autonomy L3 is not allowed: the workflow sends money"},
		{name: "dependency unavailable", err: NewErrDeployDependencyUnavailable("node", "not on PATH", cause),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "deploy_dependency_unavailable",
			expectedMessage: `"node" is unavailable: not on PATH`},
		{name: "scheduler program failed", err: NewErrSchedulerFailed("crontab", "install", "exit status 1", cause),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "scheduler_failed",
			expectedMessage: "crontab install failed: exit status 1"},
		{name: "scheduler block broken", err: NewErrSchedulerFailed("crontab", "install", "two begin markers", fmt.Errorf("read: %w", ErrManagedBlockBroken)),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "scheduler_failed",
			expectedMessage: "crontab install failed: two begin markers"},
		{name: "scheduler mismatch", err: NewErrDeploySchedulerMismatch("crontab", "launchd"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "deploy_scheduler_mismatch",
			expectedMessage: "the deployment uses crontab but FORGE_DEPLOYER selects launchd"},
		{name: "compiled workflow not found", err: NewErrCompiledWorkflowNotFound("/tmp/project"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "compiled_workflow_not_found",
			expectedMessage: "src/main.ts not found in /tmp/project; run forge build"},
		{name: "deployed spec changed", err: NewErrDeployedSpecChanged("sha256:aaaaaaaaaaaa", "abc"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "deployed_spec_changed",
			expectedMessage: "spec.yaml changed since deploy (sha256:a… → abc…); the live version is immutable: use forge update or deploy again"},
		{name: "run in progress", err: NewErrRunInProgress("run-20261128T080000-aaaaaa"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "run_in_progress",
			expectedMessage: "run run-20261128T080000-aaaaaa is still running; try again when it ends"},
		{name: "one secret missing", err: NewErrRunSecretMissing([]string{"X_API_TOKEN"}),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "run_secret_missing",
			expectedMessage: "the run needs X_API_TOKEN, which is not set in the scheduler environment; Forge never stores secret values"},
		{name: "two secrets missing", err: NewErrRunSecretMissing([]string{"X_API_TOKEN", "SMTP_PASSWORD"}),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "run_secret_missing",
			expectedMessage: "the run needs X_API_TOKEN, SMTP_PASSWORD, which are not set in the scheduler environment; Forge never stores secret values"},
		{name: "run not found", err: NewErrRunNotFound("run-x"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "run_not_found",
			expectedMessage: `no run "run-x" was found`},
		{name: "run has no approvals", err: NewErrApprovalNotFound("run-x", ""),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "approval_not_found",
			expectedMessage: "run run-x has no approvals"},
		{name: "node has no approval", err: NewErrApprovalNotFound("run-x", "approve"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "approval_not_found",
			expectedMessage: `run run-x has no approval for node "approve"`},
		{name: "approval already decided", err: NewErrApprovalAlreadyDecided("run-x", "approve", "rejected"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "approval_already_decided",
			expectedMessage: `the approval for node "approve" of run-x is already rejected`},
		{name: "approval expired", err: NewErrApprovalExpired("run-x", "approve", "2026-11-28T09:00:00.000Z"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "approval_expired",
			expectedMessage: `the approval for node "approve" expired at 2026-11-28T09:00:00.000Z; it can only be rejected`},
		{name: "whole deploy file corrupt", err: NewErrDeployFileCorrupt("approvals/run-x.json", 0, "bad json"),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "deploy_file_corrupt",
			expectedMessage: "approvals/run-x.json is corrupt: bad json"},
		{name: "one deploy file line corrupt", err: NewErrDeployFileCorrupt("runs/index.jsonl", 3, "bad json"),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "deploy_file_corrupt",
			expectedMessage: "runs/index.jsonl line 3 is corrupt: bad json"},
		{name: "deploy file too new", err: NewErrUnsupportedDeployFileVersion("deployment.json", 2, 1),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "deploy_file_version_unsupported",
			expectedMessage: "deployment.json has schema_version 2, but this forge reads up to 1"},
		{name: "saving failed", err: NewErrSavingDeployment(cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "deployment_save_failed",
			expectedMessage: "could not save deploy files: disk full"},
		{name: "loading failed", err: NewErrLoadingDeployment(cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "deployment_load_failed",
			expectedMessage: "could not read deploy files: disk full"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)
			var errorCoder sharederrors.ErrorCoder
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

// Review B24: the deploy errors that wrap a lower-level failure give it back through Unwrap.
func TestDeployWrappingErrorsUnwrapToTheirCause(t *testing.T) {
	cause := errors.New("disk full")
	wrappingErrors := []error{
		NewErrDeployDependencyUnavailable("node", "not on PATH", cause),
		NewErrSchedulerFailed("crontab", "install", "exit status 1", cause),
		NewErrSavingDeployment(cause),
		NewErrLoadingDeployment(cause),
	}

	for _, wrappingError := range wrappingErrors {
		if !errors.Is(wrappingError, cause) {
			t.Errorf("expected %T to unwrap to its cause", wrappingError)
		}
	}
}
