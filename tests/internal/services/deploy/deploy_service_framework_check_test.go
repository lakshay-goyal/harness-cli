package deploy_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/testutil"
)

// requireFrameworkMismatch fails unless err stops with framework_mismatch and nobody was asked.
func requireFrameworkMismatch(t *testing.T, err error, changeService *testutil.FakeFrameworkChangeService) {
	t.Helper()
	var mismatchError *sharederrors.ErrFrameworkMismatch
	if !errors.As(err, &mismatchError) || mismatchError.ExitCode() != 6 {
		t.Fatalf("err = %v, want ErrFrameworkMismatch with exit 6", err)
	}
	if len(changeService.Prompters) != 1 || changeService.Prompters[0] != nil {
		t.Errorf("checked with %v, want once without a person", changeService.Prompters)
	}
}

// T6: deploy stops when config.json names another framework; nothing is installed or written.
func TestDeployStopsWhenTheFrameworkDoesNotMatch(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
	fixture.frameworkChangeService = changeService

	_, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	requireFrameworkMismatch(t, err, changeService)
	if fixture.deploymentFileExists(t) {
		t.Error("a deployment was saved")
	}
}

// T6: a scheduled run has nobody to ask: it stops with exit 6 before it takes the lock or records anything.
func TestAScheduledRunStopsAndChangesNothingWhenTheFrameworkDoesNotMatch(t *testing.T) {
	fixture := deployDueFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
	fixture.frameworkChangeService = changeService
	deploymentBefore := *fixture.savedDeployment(t)

	_, err := fixture.build().StartRun(context.Background(), true)

	requireFrameworkMismatch(t, err, changeService)
	if entries := fixture.indexEntries(t); len(entries) != 0 {
		t.Errorf("recorded runs %+v, want none", entries)
	}
	if fixture.runLock.releaseCalls != 0 {
		t.Error("the run lock was taken")
	}
	if after := *fixture.savedDeployment(t); !reflect.DeepEqual(after, deploymentBefore) {
		t.Errorf("deployment.json changed: %+v", after)
	}
}
