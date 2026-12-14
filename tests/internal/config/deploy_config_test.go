package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	config "harness_cli/internal/config"

	"harness_cli/internal/apperrors/sharederrors"
)

// deployConfigEnvNames are every variable LoadDeployConfig reads (besides HOME).
var deployConfigEnvNames = []string{
	"FORGE_DEPLOYER", "FORGE_CRONTAB_COMMAND", "FORGE_LAUNCHCTL_COMMAND", "FORGE_LAUNCH_AGENTS_DIR", "FORGE_DEPLOY_RUN_TIMEOUT",
}

// deployConfigClearEnvironment sets every deploy variable to empty (unset for the shared readers) and HOME to home.
func deployConfigClearEnvironment(t *testing.T, home string) {
	t.Helper()

	for _, name := range deployConfigEnvNames {
		t.Setenv(name, "")
	}
	t.Setenv("HOME", home)
}

// deployConfigRequireInvalidVariable fails the test unless err is ErrInvalidInput naming the variable (exit 2).
func deployConfigRequireInvalidVariable(t *testing.T, err error, variableName string) {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInputError.Field != variableName {
		t.Errorf("expected field %q, got %q", variableName, invalidInputError.Field)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T01 (R37, D10, Q04): defaults, overrides, auto → launchd on darwin and crontab elsewhere, and bad values
// (unknown deployer, 0s, 59s, 25h, text) are ErrInvalidInput naming the variable; 1m and 24h are the bounds.
func TestLoadDeployConfigReadsDefaultsAndOverrides(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		deployConfigClearEnvironment(t, "/Users/ana")

		deployConfig, err := config.LoadDeployConfig()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if deployConfig.Deployer != config.ResolveDeployerName("auto", runtime.GOOS) {
			t.Errorf("expected the auto deployer for %s, got %q", runtime.GOOS, deployConfig.Deployer)
		}
		if deployConfig.CrontabCommand != "crontab" || deployConfig.LaunchctlCommand != "launchctl" {
			t.Errorf("expected crontab and launchctl, got %q and %q", deployConfig.CrontabCommand, deployConfig.LaunchctlCommand)
		}
		if deployConfig.LaunchAgentsDirectory != "/Users/ana/Library/LaunchAgents" {
			t.Errorf("expected $HOME/Library/LaunchAgents, got %q", deployConfig.LaunchAgentsDirectory)
		}
		if deployConfig.RunTimeout != 30*time.Minute {
			t.Errorf("expected a 30m run timeout, got %v", deployConfig.RunTimeout)
		}
		if !filepath.IsAbs(deployConfig.ForgeExecutable) {
			t.Errorf("expected an absolute forge executable, got %q", deployConfig.ForgeExecutable)
		}
		if deployConfig.UserID != os.Getuid() {
			t.Errorf("expected the user id %d, got %d", os.Getuid(), deployConfig.UserID)
		}
	})

	t.Run("overrides", func(t *testing.T) {
		deployConfigClearEnvironment(t, "/Users/ana")
		t.Setenv("FORGE_DEPLOYER", "fake")
		t.Setenv("FORGE_CRONTAB_COMMAND", "/usr/bin/crontab")
		t.Setenv("FORGE_LAUNCHCTL_COMMAND", "/bin/launchctl")
		t.Setenv("FORGE_LAUNCH_AGENTS_DIR", "/tmp/agents")
		t.Setenv("FORGE_DEPLOY_RUN_TIMEOUT", "45m")

		deployConfig, err := config.LoadDeployConfig()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if deployConfig.Deployer != config.DeployerFake || deployConfig.CrontabCommand != "/usr/bin/crontab" ||
			deployConfig.LaunchctlCommand != "/bin/launchctl" || deployConfig.LaunchAgentsDirectory != "/tmp/agents" ||
			deployConfig.RunTimeout != 45*time.Minute {
			t.Errorf("expected every override to be used, got %+v", deployConfig)
		}
	})

	resolveCases := []struct {
		choice          string
		operatingSystem string
		expectedName    string
	}{
		{choice: "auto", operatingSystem: "darwin", expectedName: config.DeployerLaunchd},
		{choice: "auto", operatingSystem: "linux", expectedName: config.DeployerCrontab},
		{choice: "crontab", operatingSystem: "darwin", expectedName: config.DeployerCrontab},
		{choice: "launchd", operatingSystem: "linux", expectedName: config.DeployerLaunchd},
		{choice: "fake", operatingSystem: "darwin", expectedName: config.DeployerFake},
	}
	for _, resolveCase := range resolveCases {
		t.Run("resolve "+resolveCase.choice+" on "+resolveCase.operatingSystem, func(t *testing.T) {
			resolvedName := config.ResolveDeployerName(resolveCase.choice, resolveCase.operatingSystem)

			if resolvedName != resolveCase.expectedName {
				t.Errorf("expected %q, got %q", resolveCase.expectedName, resolvedName)
			}
		})
	}
	if config.DeployerCrontab != "crontab" || config.DeployerLaunchd != "launchd" || config.DeployerFake != "fake" {
		t.Errorf("expected the deployer names crontab, launchd and fake")
	}

	timeoutBoundCases := []struct {
		value           string
		expectedTimeout time.Duration
	}{
		{value: "1m", expectedTimeout: time.Minute},
		{value: "24h", expectedTimeout: 24 * time.Hour},
	}
	for _, boundCase := range timeoutBoundCases {
		t.Run("timeout bound "+boundCase.value, func(t *testing.T) {
			deployConfigClearEnvironment(t, "/Users/ana")
			t.Setenv("FORGE_DEPLOY_RUN_TIMEOUT", boundCase.value)

			deployConfig, err := config.LoadDeployConfig()

			if err != nil || deployConfig.RunTimeout != boundCase.expectedTimeout {
				t.Errorf("expected %v, got %v (%v)", boundCase.expectedTimeout, deployConfig.RunTimeout, err)
			}
		})
	}

	badCases := []struct {
		name         string
		variableName string
		value        string
	}{
		{name: "unknown deployer", variableName: "FORGE_DEPLOYER", value: "systemd"},
		{name: "deployer in other case", variableName: "FORGE_DEPLOYER", value: "Crontab"},
		{name: "zero timeout", variableName: "FORGE_DEPLOY_RUN_TIMEOUT", value: "0s"},
		{name: "timeout under a minute", variableName: "FORGE_DEPLOY_RUN_TIMEOUT", value: "59s"},
		{name: "timeout over a day", variableName: "FORGE_DEPLOY_RUN_TIMEOUT", value: "25h"},
		{name: "timeout not a duration", variableName: "FORGE_DEPLOY_RUN_TIMEOUT", value: "soon"},
	}
	for _, badCase := range badCases {
		t.Run(badCase.name, func(t *testing.T) {
			deployConfigClearEnvironment(t, "/Users/ana")
			t.Setenv(badCase.variableName, badCase.value)

			_, err := config.LoadDeployConfig()

			deployConfigRequireInvalidVariable(t, err, badCase.variableName)
		})
	}
}

// T54 (R37; finder E16): with HOME unset the launchd default folder cannot be built, so launchd without
// FORGE_LAUNCH_AGENTS_DIR is ErrInvalidInput naming FORGE_LAUNCH_AGENTS_DIR; crontab and an explicit folder still work.
func TestLoadDeployConfigNeedsAHomeForTheLaunchdDefault(t *testing.T) {
	t.Run("launchd without HOME", func(t *testing.T) {
		deployConfigClearEnvironment(t, "")
		t.Setenv("FORGE_DEPLOYER", "launchd")

		_, err := config.LoadDeployConfig()

		deployConfigRequireInvalidVariable(t, err, "FORGE_LAUNCH_AGENTS_DIR")
	})

	t.Run("launchd without HOME but with a folder", func(t *testing.T) {
		deployConfigClearEnvironment(t, "")
		t.Setenv("FORGE_DEPLOYER", "launchd")
		t.Setenv("FORGE_LAUNCH_AGENTS_DIR", "/tmp/agents")

		deployConfig, err := config.LoadDeployConfig()

		if err != nil || deployConfig.LaunchAgentsDirectory != "/tmp/agents" {
			t.Errorf("expected the explicit folder, got %q (%v)", deployConfig.LaunchAgentsDirectory, err)
		}
	})

	t.Run("crontab without HOME", func(t *testing.T) {
		deployConfigClearEnvironment(t, "")
		t.Setenv("FORGE_DEPLOYER", "crontab")

		deployConfig, err := config.LoadDeployConfig()

		if err != nil || deployConfig.Deployer != config.DeployerCrontab {
			t.Errorf("expected crontab to work without HOME, got %q (%v)", deployConfig.Deployer, err)
		}
	})
}
