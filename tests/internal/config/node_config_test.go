package config_test

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	config "harness_cli/internal/config"

	"harness_cli/internal/apperrors/sharederrors"
)

// T01 (R32): FORGE_NODE_COMMAND unset or empty means "node"; a set value is used as it is.
func TestLoadNodeConfigDefaultsToNode(t *testing.T) {
	testCases := []struct {
		name            string
		commandValue    string
		expectedCommand string
	}{
		{name: "not set", commandValue: "", expectedCommand: config.DefaultNodeCommand},
		{name: "set to a path", commandValue: "/opt/node/bin/node", expectedCommand: "/opt/node/bin/node"},
		{name: "set to a path with a space", commandValue: "/opt/my node/bin/node", expectedCommand: "/opt/my node/bin/node"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(config.NodeCommandEnvName, testCase.commandValue)

			nodeConfig, err := config.LoadNodeConfig()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if nodeConfig.Command != testCase.expectedCommand {
				t.Errorf("expected command %q, got %q", testCase.expectedCommand, nodeConfig.Command)
			}
		})
	}
	if config.DefaultNodeCommand != "node" || config.NodeCommandEnvName != "FORGE_NODE_COMMAND" {
		t.Errorf("expected FORGE_NODE_COMMAND with default node, got %q with default %q", config.NodeCommandEnvName, config.DefaultNodeCommand)
	}
	if config.NodeCheckTimeout != 60*time.Second {
		t.Errorf("expected the --check timeout to be 60s, got %v", config.NodeCheckTimeout)
	}
}

// T02 (R32, E38): a NUL byte or a line break in FORGE_NODE_COMMAND is ErrInvalidInput naming the variable.
func TestLoadNodeConfigRejectsLineBreaksAndNul(t *testing.T) {
	testCases := []struct {
		name         string
		commandValue string
	}{
		{name: "line feed", commandValue: "node\n--inspect"},
		{name: "carriage return", commandValue: "node\r"},
		{name: "nul byte", commandValue: "node\x00"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// Some systems refuse a NUL byte in an environment value; then no user can set one either.
			if testCase.name == "nul byte" {
				nodeConfigSetRawEnvironment(t, testCase.commandValue)
			} else {
				t.Setenv(config.NodeCommandEnvName, testCase.commandValue)
			}

			_, err := config.LoadNodeConfig()

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != config.NodeCommandEnvName {
				t.Errorf("expected field %q, got %q", config.NodeCommandEnvName, invalidInputError.Field)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// nodeConfigSetRawEnvironment sets FORGE_NODE_COMMAND to a value with a NUL byte, or skips the case when the
// operating system refuses such a value. t.Setenv runs first so the old value comes back after the test.
func nodeConfigSetRawEnvironment(t *testing.T, value string) {
	t.Helper()

	t.Setenv(config.NodeCommandEnvName, "")
	if err := os.Setenv(config.NodeCommandEnvName, value); err != nil { //nolint:usetesting // t.Setenv would fail the test, but this helper must skip when the system refuses the value
		t.Skipf("the operating system refuses a NUL byte in an environment value: %v", err)
	}
}

// T47 (R32, E08): a whitespace-only value counts as blank ("node"); any other value is kept unchanged,
// so "node --inspect" stays one program name (no shell splitting) and surrounding spaces are not trimmed.
func TestLoadNodeConfigTreatsWhitespaceAsBlankAndKeepsOtherValues(t *testing.T) {
	testCases := []struct {
		name            string
		commandValue    string
		expectedCommand string
	}{
		{name: "spaces only", commandValue: "   ", expectedCommand: "node"},
		{name: "tab only", commandValue: "\t", expectedCommand: "node"},
		{name: "a command with an argument stays one name", commandValue: "node --inspect", expectedCommand: "node --inspect"},
		{name: "surrounding spaces are kept", commandValue: " node ", expectedCommand: " node "},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(config.NodeCommandEnvName, testCase.commandValue)

			nodeConfig, err := config.LoadNodeConfig()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if nodeConfig.Command != testCase.expectedCommand {
				t.Errorf("expected command %q, got %q", testCase.expectedCommand, nodeConfig.Command)
			}
		})
	}
}

// SI-6: the runs that test generated TypeScript get a few harmless variables and FORGE_DIR, never a secret of the
// user's shell. A chosen node program changes nothing about that.
func TestLoadNodeConfigPassesOnlyHarmlessVariablesToChecks(t *testing.T) {
	for _, command := range []string{"", "/opt/node/bin/node"} {
		t.Run("command "+command, func(t *testing.T) {
			t.Setenv(config.NodeCommandEnvName, command)
			t.Setenv(config.ForgeDirectoryEnvName, "state")
			t.Setenv("HOME", "/home/ada")
			t.Setenv("DEMO_SHELL_SECRET", "shell-secret-4711")
			t.Setenv("NODE_OPTIONS", "--require ./other.js")

			nodeConfig, err := config.LoadNodeConfig()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			for _, expected := range []string{"FORGE_DIR=state", "HOME=/home/ada", "PATH=" + os.Getenv("PATH")} {
				if !slices.Contains(nodeConfig.CheckEnvironment, expected) {
					t.Errorf("expected %q in %v", expected, nodeConfig.CheckEnvironment)
				}
			}
			allVariables := strings.Join(nodeConfig.CheckEnvironment, "\n")
			if strings.Contains(allVariables, "DEMO_SHELL_SECRET") || strings.Contains(allVariables, "NODE_OPTIONS") {
				t.Errorf("expected no other variable, got %v", nodeConfig.CheckEnvironment)
			}
		})
	}
}
