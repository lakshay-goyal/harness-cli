package cli_test

import (
	"sort"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	cli "harness_cli/internal/cli"
	"harness_cli/internal/config"
)

// The user-facing CLI has one sub-command, login, next to the bare agent session. Every phase and scripting
// command is registered only when the harness itself starts the binary.
func TestUserRootCommandRegistersOnlyLogin(t *testing.T) {
	t.Setenv(config.InternalCommandsEnvName, "")
	rootCommand := cli.NewRootCommand(newTestApp(t))

	names := []string{}
	for _, child := range rootCommand.Commands() {
		names = append(names, child.Name())
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "login" {
		t.Errorf("expected only login as a user sub-command, got %v", names)
	}
}

func TestUserCannotRunPhaseOrScriptingCommands(t *testing.T) {
	t.Setenv(config.InternalCommandsEnvName, "")
	application := newTestApp(t)

	commands := [][]string{
		{"init", "demo"}, {"status"}, {"version"}, {"intake", "post to X"}, {"research"},
		{"design"}, {"build"}, {"verify"}, {"simulate"}, {"accept"}, {"compile"},
		{"new", "post to X"}, {"resume"}, {"exec", "--json", "post to X"}, {"bench", "run"},
		{"deploy"}, {"runs"}, {"monitor"}, {"recipes", "list"}, {"metrics", "north-star"},
	}
	for _, arguments := range commands {
		result := runForge(application, arguments...)
		if result.exitCode != sharederrors.ExitCodeInvalidInput {
			t.Errorf("forge %v: expected exit 2, got %d (stdout %q, stderr %q)", arguments, result.exitCode, result.standardOutput, result.errorOutput)
			continue
		}
		if result.standardOutput != "" {
			t.Errorf("forge %v: expected nothing on stdout, got %q", arguments, result.standardOutput)
		}
		if !strings.Contains(result.errorOutput, "unknown command") && !strings.Contains(result.errorOutput, "unknown flag") {
			t.Errorf("forge %v: expected an unknown command or flag error, got %q", arguments, result.errorOutput)
		}
	}
}

func TestUserStillGetsLoginAndTheAgentHelp(t *testing.T) {
	t.Setenv(config.InternalCommandsEnvName, "")
	application := newTestApp(t)

	helpResult := runForge(application, "--help")
	if helpResult.exitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("help exited %d: %s", helpResult.exitCode, helpResult.errorOutput)
	}
	commandList := helpResult.standardOutput
	if !strings.Contains(commandList, "login") || !strings.Contains(commandList, "--print") {
		t.Errorf("expected help with login and --print:\n%s", commandList)
	}
	for _, commandName := range []string{"intake", "research", "design", "build", "verify", "new", "exec", "bench"} {
		if strings.Contains(commandList, "  "+commandName+" ") {
			t.Errorf("expected no user command row for %q:\n%s", commandName, commandList)
		}
	}
}

// The harness keeps the internal commands for its scheduler and bench children: with the switch set, the same
// binary resolves every phase command, still hidden from the help.
func TestInternalSwitchRegistersPhaseCommands(t *testing.T) {
	t.Setenv(config.InternalCommandsEnvName, config.InternalCommandsEnvValue)
	rootCommand := cli.NewRootCommand(newTestApp(t))

	for _, path := range [][]string{{"intake"}, {"research"}, {"design"}, {"build"}, {"verify"}, {"new"}, {"resume"}, {"exec"}, {"runs", "start"}} {
		found, _, err := rootCommand.Find(path)
		if err != nil || found == nil || found.Name() != path[len(path)-1] {
			t.Errorf("expected internal command %v, got %v (error %v)", path, found, err)
		}
	}
	loginCommand, _, _ := rootCommand.Find([]string{"login"})
	if loginCommand == nil || loginCommand.Hidden {
		t.Errorf("expected login to stay visible, got %+v", loginCommand)
	}
}
