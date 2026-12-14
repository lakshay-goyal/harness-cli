package cli_test

import (
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
)

// Branch review B17: every usage mistake exits 2 (ErrInvalidInput) through the root command, whichever command it
// hits; a command's own typed argument error is kept as it is.
func TestUsageMistakesExitTwoForEveryCommand(t *testing.T) {
	testCases := []struct {
		name         string
		arguments    []string
		expectedText string
	}{
		{name: "missing argument", arguments: []string{"init"}, expectedText: "Error: invalid arguments: accepts 1 arg(s), received 0"},
		{name: "extra argument", arguments: []string{"status", "extra-arg"}, expectedText: `Error: invalid arguments: unknown command "extra-arg" for "forge status"`},
		{name: "unknown command", arguments: []string{"nosuchcmd"}, expectedText: `Error: invalid arguments: unknown command "nosuchcmd" for "forge"`},
		{name: "unknown root flag", arguments: []string{"--nope"}, expectedText: "Error: invalid flags: unknown flag: --nope"},
		{name: "unknown command flag", arguments: []string{"status", "--nope"}, expectedText: "Error: invalid flags: unknown flag: --nope"},
		{name: "bad flag value", arguments: []string{"bench", "run", "--parallel", "two"}, expectedText: `Error: invalid flags: invalid argument "two" for "--parallel" flag`},
		{name: "a command's own check", arguments: []string{"compile", "extra"}, expectedText: "Error: invalid arguments:"},
		{name: "login takes the key on standard input, never as an argument", arguments: []string{"login", "sk-or-v1-key"}, expectedText: "Error: invalid arguments: forge login takes no arguments"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			application := newTestApp(t)

			result := runForge(application, testCase.arguments...)

			if result.exitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d: %s", result.exitCode, result.errorOutput)
			}
			if !strings.HasPrefix(result.errorOutput, testCase.expectedText) {
				t.Errorf("expected %q, got %q", testCase.expectedText, result.errorOutput)
			}
		})
	}
}

// ADR 0008: a key typed as an argument to forge login is never printed back.
func TestLoginWithAnArgumentDoesNotPrintIt(t *testing.T) {
	application := newTestApp(t)

	result := runForge(application, "login", "sk-or-v1-typed-as-an-argument")

	if strings.Contains(result.standardOutput+result.errorOutput, "sk-or-v1-typed-as-an-argument") {
		t.Errorf("the argument was printed: %q", result.errorOutput)
	}
}

// Branch review B17: `forge` without a command still prints the help and exits 0.
func TestForgeWithoutACommandPrintsTheHelp(t *testing.T) {
	application := newTestApp(t)

	result := runForge(application, []string{}...)

	if result.exitCode != sharederrors.ExitCodeSuccess || !strings.Contains(result.standardOutput, "Available Commands:") {
		t.Errorf("expected the help and exit 0, got %d:\n%s%s", result.exitCode, result.standardOutput, result.errorOutput)
	}
}
