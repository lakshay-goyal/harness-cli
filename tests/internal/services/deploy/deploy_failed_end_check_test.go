package deploy_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/testutil"
)

// A deploy that fails the check at its end is taken out again: no scheduler entry keeps starting a product that Forge
// just refused.
func TestADeployThatFailsItsEndCheckLeavesNothingScheduled(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"deploy end": deployGuardMismatch}}

	_, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if !errors.Is(err, deployGuardMismatch) {
		t.Fatalf("err = %v, want the mismatch", err)
	}
	if len(fixture.deployer.uninstalledIDs) != 1 {
		t.Errorf("uninstalled entries = %v, want one", fixture.deployer.uninstalledIDs)
	}
	if status := fixture.savedDeployment(t).Status; status != deploymodels.DeploymentStatusUndeployed {
		t.Errorf("deployment status = %s, want undeployed", status)
	}
}

// A run that fails the check at its end is saved as failed with the reason, so it never counts as a good canary run.
func TestARunThatFailsItsEndCheckIsSavedAsFailed(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"run end": deployGuardMismatch}}
	fixture.nodeRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}

	_, err := fixture.build().StartRun(context.Background(), true)

	entries := fixture.indexEntries(t)
	if err == nil || len(entries) == 0 {
		t.Fatalf("err = %v, runs = %+v; want an error and a saved run", err, entries)
	}
	last := entries[len(entries)-1]
	if last.Status != deploymodels.RunStatusFailed || last.ErrorCode != "framework_mismatch" || last.Reason != err.Error() {
		t.Errorf("saved run = %+v, want failed with the mismatch", last)
	}
}
