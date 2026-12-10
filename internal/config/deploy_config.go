package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
)

// Resolved deployer names; wiring (S53) compares DeployConfig.Deployer with these, never with string literals.
const (
	DeployerCrontab = "crontab"
	DeployerLaunchd = "launchd"
	DeployerFake    = "fake"
)

// deployerAuto lets Forge pick the scheduler from the operating system.
const deployerAuto = "auto"

// darwinOperatingSystem is runtime.GOOS on macOS, where auto picks launchd.
const darwinOperatingSystem = "darwin"

// Environment variable names and defaults of the deploy settings (S51 §4.9).
const (
	DeployerEnvName              = "FORGE_DEPLOYER"
	CrontabCommandEnvName        = "FORGE_CRONTAB_COMMAND"
	LaunchctlCommandEnvName      = "FORGE_LAUNCHCTL_COMMAND"
	LaunchAgentsDirectoryEnvName = "FORGE_LAUNCH_AGENTS_DIR"
	DeployRunTimeoutEnvName      = "FORGE_DEPLOY_RUN_TIMEOUT"
	DefaultCrontabCommand        = "crontab"
	DefaultLaunchctlCommand      = "launchctl"
	DefaultDeployRunTimeout      = 30 * time.Minute
)

// The allowed range of FORGE_DEPLOY_RUN_TIMEOUT.
const (
	minimumDeployRunTimeout = time.Minute
	maximumDeployRunTimeout = 24 * time.Hour
)

// launchAgentsFolderUnderHome is the default launchd folder, relative to $HOME.
const launchAgentsFolderUnderHome = "Library/LaunchAgents"

// Reasons given when a deploy setting is not allowed.
const (
	deployRunTimeoutRangeReason   = "must be between 1m and 24h"
	launchAgentsNeedsHomeReason   = "must be set when HOME is blank and the launchd deployer is used"
	forgeExecutableNotFoundReason = "cannot find the running forge program"
)

// homeEnvName is the variable that holds the user's home folder.
const homeEnvName = "HOME"

// allowedDeployerChoices lists every value FORGE_DEPLOYER may have.
var allowedDeployerChoices = []string{deployerAuto, DeployerCrontab, DeployerLaunchd, DeployerFake}

// DeployConfig is the deploy settings: which scheduler, the programs it uses, and how long a run may take.
type DeployConfig struct {
	Deployer              string // resolved: crontab | launchd | fake
	CrontabCommand        string
	LaunchctlCommand      string
	LaunchAgentsDirectory string
	RunTimeout            time.Duration
	ForgeExecutable       string // os.Executable, symlinks resolved
	UserID                int    // os.Getuid
}

// LoadDeployConfig reads the deploy settings from the environment.
func LoadDeployConfig() (DeployConfig, error) {
	deployerChoice, err := readChoiceEnvOrDefault(DeployerEnvName, deployerAuto, allowedDeployerChoices)
	if err != nil {
		return DeployConfig{}, err
	}
	runTimeout, err := readDeployRunTimeout()
	if err != nil {
		return DeployConfig{}, err
	}
	forgeExecutable, err := findForgeExecutable()
	if err != nil {
		return DeployConfig{}, err
	}
	deployConfig := DeployConfig{
		Deployer:              ResolveDeployerName(deployerChoice, runtime.GOOS),
		CrontabCommand:        readEnvOrDefault(CrontabCommandEnvName, DefaultCrontabCommand),
		LaunchctlCommand:      readEnvOrDefault(LaunchctlCommandEnvName, DefaultLaunchctlCommand),
		LaunchAgentsDirectory: readEnvOrDefault(LaunchAgentsDirectoryEnvName, defaultLaunchAgentsDirectory()),
		RunTimeout:            runTimeout,
		ForgeExecutable:       forgeExecutable,
		UserID:                os.Getuid(),
	}
	if deployConfig.Deployer == DeployerLaunchd && deployConfig.LaunchAgentsDirectory == "" {
		return DeployConfig{}, sharederrors.NewErrInvalidInput(LaunchAgentsDirectoryEnvName, launchAgentsNeedsHomeReason)
	}
	return deployConfig, nil
}

// ResolveDeployerName turns a FORGE_DEPLOYER choice into a scheduler name: "auto" is launchd on darwin, else crontab.
func ResolveDeployerName(choice string, operatingSystem string) string {
	if choice != deployerAuto {
		return choice
	}
	if operatingSystem == darwinOperatingSystem {
		return DeployerLaunchd
	}
	return DeployerCrontab
}

// readDeployRunTimeout reads FORGE_DEPLOY_RUN_TIMEOUT and checks that it is between 1 minute and 24 hours.
func readDeployRunTimeout() (time.Duration, error) {
	runTimeout, err := readDurationEnvOrDefault(DeployRunTimeoutEnvName, DefaultDeployRunTimeout)
	if err != nil {
		return 0, err
	}
	if runTimeout < minimumDeployRunTimeout || runTimeout > maximumDeployRunTimeout {
		return 0, sharederrors.NewErrInvalidInput(DeployRunTimeoutEnvName, deployRunTimeoutRangeReason)
	}
	return runTimeout, nil
}

// defaultLaunchAgentsDirectory is $HOME/Library/LaunchAgents, or "" when HOME is blank.
func defaultLaunchAgentsDirectory() string {
	homeDirectory := os.Getenv(homeEnvName)
	if strings.TrimSpace(homeDirectory) == "" {
		return ""
	}
	return filepath.Join(homeDirectory, launchAgentsFolderUnderHome)
}

// findForgeExecutable returns the absolute path of the running forge program, with symlinks resolved, so the
// scheduler entry keeps working when a symlink such as /usr/local/bin/forge changes.
func findForgeExecutable() (string, error) {
	executablePath, err := os.Executable()
	if err != nil {
		return "", sharederrors.NewErrInvalidInput("forge_executable", forgeExecutableNotFoundReason)
	}
	resolvedPath, err := filepath.EvalSymlinks(executablePath)
	if err != nil {
		return "", sharederrors.NewErrInvalidInput("forge_executable", forgeExecutableNotFoundReason)
	}
	return filepath.Abs(resolvedPath)
}
