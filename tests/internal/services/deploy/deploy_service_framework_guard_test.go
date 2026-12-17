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

// deployGuardMismatch is the error the framework guard returns in these tests.
var deployGuardMismatch = sharederrors.NewErrFrameworkMismatch("n8n", "python")

// T7 (S01-069): a deploy is a stage. It is checked at its start and at its end, in that order, so a product that was
// changed after the tests is seen when it is deployed.
func TestDeployIsCheckedAtItsStartAndItsEnd(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{}
	fixture.frameworkChangeService = changeService

	_, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if want := []string{"deploy start", "deploy end"}; !reflect.DeepEqual(changeService.GuardCalls, want) {
		t.Errorf("guard calls = %v, want %v", changeService.GuardCalls, want)
	}
}

// T5, T7: a forced mismatch at the start of a deploy stops it before anything is installed or saved.
func TestDeployStopsAtItsStartWhenTheFrameworkGuardFails(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"deploy start": deployGuardMismatch}}

	_, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if !errors.Is(err, deployGuardMismatch) || fixture.deploymentFileExists(t) {
		t.Errorf("err = %v, deployment saved = %v; want the mismatch and no deployment", err, fixture.deploymentFileExists(t))
	}
}

// T5, T6: a forced mismatch at the end of a deploy fails it: the result is an error, never a deployment that counts as
// done.
func TestDeployFailsWhenTheFrameworkGuardFailsAtItsEnd(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"deploy end": deployGuardMismatch}}

	deployment, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if !errors.Is(err, deployGuardMismatch) {
		t.Errorf("err = %v (deployment %+v), want the mismatch", err, deployment)
	}
}

// T7 (S01-069): each run of the deployed workflow is a stage. A scheduled run checks the product at its start and at
// its end, and a forced mismatch at its start stops it with a refused entry in the run index and the run lock untaken.
func TestEveryRunIsCheckedAtItsStartAndItsEnd(t *testing.T) {
	fixture := deployDueFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{}
	fixture.frameworkChangeService = changeService
	fixture.nodeRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}

	if _, err := fixture.build().StartRun(context.Background(), true); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if want := []string{"run start", "run end"}; !reflect.DeepEqual(changeService.GuardCalls, want) {
		t.Errorf("guard calls = %v, want %v", changeService.GuardCalls, want)
	}
}

// T5, T7: a product folder that was changed after the tests stops the next scheduled run at its start: exit 6, one
// refused entry, no run lock, deployment.json as it was.
func TestARunStopsAtItsStartWhenTheFrameworkGuardFails(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"run start": deployGuardMismatch}}
	deploymentBefore := *fixture.savedDeployment(t)

	_, err := fixture.build().StartRun(context.Background(), true)

	if !errors.Is(err, deployGuardMismatch) {
		t.Fatalf("err = %v, want the guard's mismatch", err)
	}
	requireOneRefusedRun(t, fixture, err)
	if fixture.runLock.releaseCalls != 0 {
		t.Error("the run lock was taken")
	}
	if after := *fixture.savedDeployment(t); !reflect.DeepEqual(after, deploymentBefore) {
		t.Errorf("deployment.json changed: %+v", after)
	}
}

// T5, T6: a forced mismatch at the end of a run fails the run; it never reports a run that went well.
func TestARunFailsWhenTheFrameworkGuardFailsAtItsEnd(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"run end": deployGuardMismatch}}
	fixture.nodeRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}

	_, err := fixture.build().StartRun(context.Background(), true)

	if !errors.Is(err, deployGuardMismatch) {
		t.Errorf("err = %v, want the guard's mismatch", err)
	}
}

// S01-138: a failed run is a stage too and is checked at its end, saving the event; the failure result stays.
func TestAFailedRunIsCheckedAtItsEndToo(t *testing.T) {
	fixture := deployDueFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{}
	fixture.frameworkChangeService = changeService
	fixture.nodeRunner.steps = []deployNodeStep{{exitCode: 1, stdout: deploySummaryLine(deploymodels.RunStatusFailed, "", "")}}

	_, _ = fixture.build().StartRun(context.Background(), true)

	if want := []string{"run start", "run end"}; !reflect.DeepEqual(changeService.GuardCalls, want) {
		t.Errorf("guard calls = %v, want %v", changeService.GuardCalls, want)
	}
}
