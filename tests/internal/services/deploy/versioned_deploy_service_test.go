package deploy_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	deploy "harness_cli/internal/services/deploy"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/testutil"
)

// versionedTestDeployService is the wrapped deploy service: it returns fixed values and counts the calls.
type versionedTestDeployService struct {
	deployment *deploymodels.Deployment
	outcome    deploymodels.RunOutcome
	err        error
	calls      int
}

// Deploy counts the call and returns the fixed deployment.
func (service *versionedTestDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	service.calls++
	return service.deployment, service.err
}

// Undeploy counts the call and returns the fixed deployment.
func (service *versionedTestDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	service.calls++
	return service.deployment, service.err
}

// StartRun counts the call and returns the fixed outcome.
func (service *versionedTestDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	service.calls++
	return service.outcome, service.err
}

// DecideRun counts the call and returns the fixed outcome.
func (service *versionedTestDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	service.calls++
	return service.outcome, service.err
}

// versionedTestCanaryPassed is the outcome of the run that made the deployment live.
var versionedTestCanaryPassed = deploymodels.RunOutcome{RunID: "run-1", Status: deploymodels.RunStatusSucceeded, Canary: true,
	DeploymentStatus: deploymodels.DeploymentStatusLive, GoodCanaryRuns: 3, CanaryRunsRequired: 3}

// newVersionedTestService wraps the fake deploy service around the real version service of the harness.
func newVersionedTestService(harness *versionTestHarness, inner types.DeployService) types.DeployService {
	return deploy.NewVersionedDeployService(inner, harness.service, verifyrepositories.NewReportRepository(harness.forgeStore), testutil.DiscardLogger())
}

// Branch review B01: the first deploy records v1.0.0 with bump and trigger initial, and nothing is live yet.
func TestFirstDeployRecordsTheFirstVersion(t *testing.T) {
	harness := newVersionTestHarness(t)
	inner := &versionedTestDeployService{deployment: &deploymodels.Deployment{Status: deploymodels.DeploymentStatusCanary}}

	deployment, err := newVersionedTestService(harness, inner).Deploy(context.Background(), "local-cron")

	if err != nil || deployment == nil {
		t.Fatalf("expected the deployment, got %v", err)
	}
	history, err := harness.service.History()
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Entries) != 1 || history.Entries[0].Version != "v1.0.0" || history.Entries[0].Status != deploymodels.VersionStatusCandidate {
		t.Fatalf("expected one candidate v1.0.0, got %+v", history.Entries)
	}
	if history.Entries[0].Trigger.Kind != deploymodels.VersionTriggerInitial || history.Entries[0].Bump != deploymodels.WorkflowVersionBumpInitial {
		t.Errorf("expected bump and trigger initial, got %+v", history.Entries[0])
	}
	if history.LiveVersion != "" {
		t.Errorf("expected nothing live during the canary, got %s", history.LiveVersion)
	}
}

// Branch review B01: a deploy that fails records nothing; a second deploy never records another version.
func TestDeployRecordsOnlyAfterASuccessfulFirstDeploy(t *testing.T) {
	t.Run("failed deploy", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		inner := &versionedTestDeployService{err: sharederrors.NewErrInvalidInput("target", "unknown")}

		_, err := newVersionedTestService(harness, inner).Deploy(context.Background(), "nowhere")

		if err == nil {
			t.Fatal("expected the deploy error")
		}
		if harness.forgeFileExists("versions/index.json") {
			t.Error("expected no version store after a failed deploy")
		}
	})

	t.Run("deploy after a version exists", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.recordVersion(t, deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
		inner := &versionedTestDeployService{deployment: &deploymodels.Deployment{Status: deploymodels.DeploymentStatusCanary}}

		_, err := newVersionedTestService(harness, inner).Deploy(context.Background(), "local-cron")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if versions := harness.indexedVersions(t); len(versions) != 1 {
			t.Errorf("expected only v1.0.0, got %v", versions)
		}
	})
}

// Branch review B01: a deploy whose version cannot be recorded (no verify report) still deploys, logs the
// typed error and records nothing; the canary pass tries again.
func TestFirstDeployWithoutAReportLogsAndKeepsTheDeployment(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.deleteForgeFile(t, versionTestReportPath)
	inner := &versionedTestDeployService{deployment: &deploymodels.Deployment{Status: deploymodels.DeploymentStatusCanary}}
	logBuffer := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logBuffer, nil))
	service := deploy.NewVersionedDeployService(inner, harness.service, verifyrepositories.NewReportRepository(harness.forgeStore), logger)

	deployment, err := service.Deploy(context.Background(), "local-cron")

	if err != nil || deployment == nil {
		t.Fatalf("expected the deployment, got %v", err)
	}
	if !strings.Contains(logBuffer.String(), deploy.FirstVersionRecordFailedLog) || !strings.Contains(logBuffer.String(), "no verification report found") {
		t.Errorf("expected the record failure in the log, got %s", logBuffer.String())
	}
	if harness.forgeFileExists("versions/index.json") {
		t.Error("expected nothing recorded without a report")
	}
}

// Branch review B01: the run that passes the canary makes v1.0.0 live; a canary run makes nothing live.
func TestCanaryPassMakesTheFirstVersionLive(t *testing.T) {
	testCases := []struct {
		name         string
		outcome      deploymodels.RunOutcome
		expectedLive string
	}{
		{"canary still running", deploymodels.RunOutcome{RunID: "run-1", Status: deploymodels.RunStatusSucceeded, Canary: true,
			DeploymentStatus: deploymodels.DeploymentStatusCanary, GoodCanaryRuns: 1, CanaryRunsRequired: 3}, ""},
		{"canary passed", versionedTestCanaryPassed, "v1.0.0"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.recordVersion(t, deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
			inner := &versionedTestDeployService{outcome: testCase.outcome}

			outcome, err := newVersionedTestService(harness, inner).StartRun(context.Background(), true)

			if err != nil || outcome.RunID != testCase.outcome.RunID {
				t.Fatalf("expected the inner outcome, got %+v, %v", outcome, err)
			}
			history, err := harness.service.History()
			if err != nil {
				t.Fatal(err)
			}
			if history.LiveVersion != testCase.expectedLive {
				t.Errorf("expected live %q, got %q", testCase.expectedLive, history.LiveVersion)
			}
		})
	}
}

// Branch review B01: when deploy could not record v1.0.0, the canary pass records it and makes it live (DecideRun too).
func TestCanaryPassRecordsTheFirstVersionWhenDeployCouldNot(t *testing.T) {
	harness := newVersionTestHarness(t)
	inner := &versionedTestDeployService{outcome: versionedTestCanaryPassed}

	_, err := newVersionedTestService(harness, inner).DecideRun(context.Background(), deploymodels.ApprovalDecision{})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if pointer := harness.livePointer(t); pointer.LiveVersion != "v1.0.0" {
		t.Errorf("expected v1.0.0 live, got %q", pointer.LiveVersion)
	}
}

// Branch review B01: a store with a live version belongs to the update flow; the decorator leaves it alone.
func TestCanaryPassWithALiveVersionChangesNothing(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.seedPromotedVersions(t, 1)
	harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
	harness.resetRecording()
	inner := &versionedTestDeployService{outcome: versionedTestCanaryPassed}

	_, err := newVersionedTestService(harness, inner).StartRun(context.Background(), true)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if pointer := harness.livePointer(t); pointer.LiveVersion != "v1.0.0" {
		t.Errorf("expected v1.0.0 to stay live, got %q", pointer.LiveVersion)
	}
	if len(harness.forgeStore.writtenPaths) != 0 {
		t.Errorf("expected no writes, got %v", harness.forgeStore.writtenPaths)
	}
}

// Branch review B01: a failing promotion is logged and never changes the run's result; a failed run is returned unchanged.
func TestFirstVersionPromotionNeverChangesTheRunResult(t *testing.T) {
	t.Run("promotion fails", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.recordVersion(t, deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
		harness.forgeStore.failingWritePath = "versions/live.json"
		inner := &versionedTestDeployService{outcome: versionedTestCanaryPassed}
		logBuffer := &bytes.Buffer{}
		logger := slog.New(slog.NewJSONHandler(logBuffer, nil))
		service := deploy.NewVersionedDeployService(inner, harness.service, verifyrepositories.NewReportRepository(harness.forgeStore), logger)

		outcome, err := service.StartRun(context.Background(), true)

		if err != nil || outcome.Status != deploymodels.RunStatusSucceeded {
			t.Fatalf("expected the succeeded run unchanged, got %+v, %v", outcome, err)
		}
		if !strings.Contains(logBuffer.String(), deploy.FirstVersionPromoteFailedLog) {
			t.Errorf("expected the promotion failure in the log, got %s", logBuffer.String())
		}
	})

	t.Run("run fails", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		runError := sharederrors.NewErrInvalidInput("run", "failed")
		inner := &versionedTestDeployService{outcome: versionedTestCanaryPassed, err: runError}

		_, err := newVersionedTestService(harness, inner).StartRun(context.Background(), true)

		if !errors.Is(err, runError) {
			t.Fatalf("expected the run error, got %v", err)
		}
		if harness.forgeFileExists("versions/index.json") {
			t.Error("expected nothing recorded after a failed run")
		}
	})
}
