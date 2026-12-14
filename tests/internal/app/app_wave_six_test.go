package app_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	app "harness_cli/internal/app"

	"harness_cli/internal/config"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/storage"
)

// The stand-in must satisfy the whole DeployService interface (E19); a changed interface breaks this line at compile time.
var _ deploy.DeployService = app.UnavailableDeployService{}

// S53 T24 (R05, E12): newDeployer picks the adapter FORGE_DEPLOYER resolved to, using fakes only.
func TestNewDeployerPicksTheAdapterOfTheResolvedChoice(t *testing.T) {
	forgeDirectory := t.TempDir()
	testCases := []struct {
		deployerName string
		wantType     string
	}{
		{config.DeployerCrontab, "crontabDeployer"},
		{config.DeployerLaunchd, "launchdDeployer"},
		{config.DeployerFake, "fakeDeployer"},
	}
	for _, testCase := range testCases {
		deployConfig := config.DeployConfig{Deployer: testCase.deployerName, CrontabCommand: "crontab-not-run",
			LaunchctlCommand: "launchctl-not-run", LaunchAgentsDirectory: t.TempDir()}

		deployer := app.NewDeployer(deployConfig, nil, storage.NewMemoryFileStore(), forgeDirectory)

		if !strings.HasSuffix(typeNameOf(deployer), testCase.wantType) {
			t.Errorf("%s: expected %s, got %s", testCase.deployerName, testCase.wantType, typeNameOf(deployer))
		}
	}
}

// typeNameOf returns the Go type name of a value, for example "*adapters.fakeDeployer".
func typeNameOf(value any) string {
	return strings.TrimPrefix(strings.TrimPrefix(fmt.Sprintf("%T", value), "*"), "adapters.")
}

// S53 T25 (R05, E14): the deploy settings carry the absolute folders and the machine zone.
func TestNewDeploySettingsCopiesTheResolvedValues(t *testing.T) {
	forgeDirectory := filepath.Join(t.TempDir(), "forge dir with spaces")
	deployConfig := config.DeployConfig{ForgeExecutable: "/usr/local/bin/forge", RunTimeout: 7 * time.Minute}

	settings := app.NewDeploySettings(deployConfig, config.NodeConfig{Command: "node"}, config.PythonConfig{Command: "python3"}, forgeDirectory, "/project")

	if settings.ForgeDirectory != forgeDirectory || settings.ProjectDirectory != "/project" || settings.NodeCommand != "node" ||
		settings.ForgeExecutable != "/usr/local/bin/forge" || settings.RunTimeout != 7*time.Minute || settings.MachineZone != time.Local {
		t.Errorf("settings were not copied: %+v", settings)
	}
}

// S53 T26 (D05, E10): the stand-in returns its reason from all four methods and builds no result.
func TestUnavailableDeployServiceReturnsItsReasonEverywhere(t *testing.T) {
	reason := context.DeadlineExceeded
	standIn := app.UnavailableDeployService{Reason: reason}
	ctx := context.Background()

	deployment, deployError := standIn.Deploy(ctx, deploymodels.DeployTargetLocalCron)
	undeployment, undeployError := standIn.Undeploy(ctx)
	_, startError := standIn.StartRun(ctx, true)
	_, decideError := standIn.DecideRun(ctx, deploymodels.ApprovalDecision{})

	if deployment != nil || undeployment != nil {
		t.Error("expected no deployment")
	}
	for _, err := range []error{deployError, undeployError, startError, decideError} {
		if !errors.Is(err, reason) {
			t.Errorf("expected the reason unchanged, got %v", err)
		}
	}
}
