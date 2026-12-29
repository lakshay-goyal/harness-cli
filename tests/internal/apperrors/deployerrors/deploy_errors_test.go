package deployerrors_test

import (
	"errors"
	"fmt"
	"testing"

	deployerrors "harness_cli/internal/apperrors/deployerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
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
		{name: "deployment not found", err: deployerrors.NewErrDeploymentNotFound(".forge/deployment.json"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "deployment_not_found",
			expectedMessage: "nothing is deployed (no active deployment in .forge/deployment.json); deploying is not available from the chat yet"},
		{name: "already deployed", err: deployerrors.NewErrAlreadyDeployed("x-posts", "canary"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "already_deployed",
			expectedMessage: "x-posts is already deployed (status canary); deploying again is not available from the chat yet"},
		{name: "deployed workflow immutable", err: deployerrors.NewErrDeployedWorkflowImmutable("forge build", "x-posts", "live"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "deployed_workflow_immutable",
			expectedMessage: "forge build would change the deployed workflow x-posts (status live) in place, so nothing was changed. A deployed workflow is never changed in place, and changing it is not available from the chat yet"},
		{name: "trigger unsupported", err: deployerrors.NewErrDeployTriggerUnsupported("webhook"),
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "deploy_trigger_unsupported",
			expectedMessage: `local-cron can only run schedule or poll triggers, not "webhook"`},
		{name: "autonomy refused", err: deployerrors.NewErrDeployAutonomyRefused("L3", "the workflow sends money"),
			expectedExitCode: sharederrors.ExitCodePolicyRefused, expectedErrorCode: "deploy_autonomy_refused",
			expectedMessage: "autonomy L3 is not allowed: the workflow sends money"},
		{name: "dependency unavailable", err: deployerrors.NewErrDeployDependencyUnavailable("node", "not on PATH", cause),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "deploy_dependency_unavailable",
			expectedMessage: `"node" is unavailable: not on PATH`},
		{name: "scheduler program failed", err: deployerrors.NewErrSchedulerFailed("crontab", "install", "exit status 1", cause),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "scheduler_failed",
			expectedMessage: "crontab install failed: exit status 1"},
		{name: "scheduler block broken", err: deployerrors.NewErrSchedulerFailed("crontab", "install", "two begin markers", fmt.Errorf("read: %w", deployerrors.ErrManagedBlockBroken)),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "scheduler_failed",
			expectedMessage: "crontab install failed: two begin markers"},
		{name: "scheduler mismatch", err: deployerrors.NewErrDeploySchedulerMismatch("crontab", "launchd"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "deploy_scheduler_mismatch",
			expectedMessage: "the deployment uses crontab but FORGE_DEPLOYER selects launchd"},
		{name: "compiled workflow not found", err: deployerrors.NewErrCompiledWorkflowNotFound("/tmp/project"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "compiled_workflow_not_found",
			expectedMessage: "src/main.ts not found in /tmp/project; ask Forge in the chat to build again (run_build)"},
		{name: "deployed spec changed", err: deployerrors.NewErrDeployedSpecChanged("sha256:aaaaaaaaaaaa", "abc"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "deployed_spec_changed",
			expectedMessage: "spec.yaml changed since deploy (sha256:a… → abc…); the live version is never changed in place, and changing it is not available from the chat yet"},
		{name: "run in progress", err: deployerrors.NewErrRunInProgress("run-20261128T080000-aaaaaa"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "run_in_progress",
			expectedMessage: "run run-20261128T080000-aaaaaa is still running; try again when it ends"},
		{name: "one secret missing", err: deployerrors.NewErrRunSecretMissing([]string{"X_API_TOKEN"}),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "run_secret_missing",
			expectedMessage: "the run needs X_API_TOKEN, which is not set in the scheduler environment; Forge never stores secret values"},
		{name: "two secrets missing", err: deployerrors.NewErrRunSecretMissing([]string{"X_API_TOKEN", "SMTP_PASSWORD"}),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "run_secret_missing",
			expectedMessage: "the run needs X_API_TOKEN, SMTP_PASSWORD, which are not set in the scheduler environment; Forge never stores secret values"},
		{name: "run not found", err: deployerrors.NewErrRunNotFound("run-x"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "run_not_found",
			expectedMessage: `no run "run-x" was found`},
		{name: "run has no approvals", err: deployerrors.NewErrApprovalNotFound("run-x", ""),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "approval_not_found",
			expectedMessage: "run run-x has no approvals"},
		{name: "node has no approval", err: deployerrors.NewErrApprovalNotFound("run-x", "approve"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "approval_not_found",
			expectedMessage: `run run-x has no approval for node "approve"`},
		{name: "approval already decided", err: deployerrors.NewErrApprovalAlreadyDecided("run-x", "approve", "rejected"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "approval_already_decided",
			expectedMessage: `the approval for node "approve" of run-x is already rejected`},
		{name: "approval expired", err: deployerrors.NewErrApprovalExpired("run-x", "approve", "2026-11-28T09:00:00.000Z"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "approval_expired",
			expectedMessage: `the approval for node "approve" expired at 2026-11-28T09:00:00.000Z; it can only be rejected`},
		{name: "whole deploy file corrupt", err: deployerrors.NewErrDeployFileCorrupt("approvals/run-x.json", 0, "bad json"),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "deploy_file_corrupt",
			expectedMessage: "approvals/run-x.json is corrupt: bad json"},
		{name: "one deploy file line corrupt", err: deployerrors.NewErrDeployFileCorrupt("runs/index.jsonl", 3, "bad json"),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "deploy_file_corrupt",
			expectedMessage: "runs/index.jsonl line 3 is corrupt: bad json"},
		{name: "deploy file too new", err: deployerrors.NewErrUnsupportedDeployFileVersion("deployment.json", 2, 1),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "deploy_file_version_unsupported",
			expectedMessage: "deployment.json has schema_version 2, but this forge reads up to 1"},
		{name: "saving failed", err: deployerrors.NewErrSavingDeployment(cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "deployment_save_failed",
			expectedMessage: "could not save deploy files: disk full"},
		{name: "loading failed", err: deployerrors.NewErrLoadingDeployment(cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "deployment_load_failed",
			expectedMessage: "could not read deploy files: disk full"},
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

// Review B24: the deploy errors that wrap a lower-level failure give it back through Unwrap.
func TestDeployWrappingErrorsUnwrapToTheirCause(t *testing.T) {
	cause := errors.New("disk full")
	wrappingErrors := []error{
		deployerrors.NewErrDeployDependencyUnavailable("node", "not on PATH", cause),
		deployerrors.NewErrSchedulerFailed("crontab", "install", "exit status 1", cause),
		deployerrors.NewErrSavingDeployment(cause),
		deployerrors.NewErrLoadingDeployment(cause),
	}

	for _, wrappingError := range wrappingErrors {
		if !errors.Is(wrappingError, cause) {
			t.Errorf("expected %T to unwrap to its cause", wrappingError)
		}
	}
}
