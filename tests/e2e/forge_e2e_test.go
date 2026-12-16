//go:build e2e

// Package e2e runs the real forge binary the way a user would.
//
// Run with: make test-e2e   (or: go test -tags e2e ./tests/e2e/...)
// The build tag keeps these slower tests out of a plain `go test ./...`.
package e2e

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// forgeBinaryPath is set once in TestMain after building the binary.
var forgeBinaryPath string

func TestMain(m *testing.M) {
	buildDirectory, err := os.MkdirTemp("", "forge-e2e-")
	if err != nil {
		panic(err)
	}

	forgeBinaryPath = filepath.Join(buildDirectory, "forge")
	buildCommand := exec.CommandContext(context.Background(), "go", "build", "-o", forgeBinaryPath, "harness_cli/cmd/forge")
	buildCommand.Stderr = os.Stderr
	if err := buildCommand.Run(); err != nil {
		panic("could not build forge for e2e tests: " + err.Error())
	}

	exitCode := m.Run()
	os.RemoveAll(buildDirectory)
	os.Exit(exitCode)
}

// runForgeBinary runs the built binary inside workingDirectory.
func runForgeBinary(t *testing.T, workingDirectory string, arguments ...string) (string, string, int) {
	t.Helper()

	command := exec.CommandContext(t.Context(), forgeBinaryPath, arguments...)
	command.Dir = workingDirectory
	environment := append(os.Environ(), "FORGE_DIR="+filepath.Join(workingDirectory, ".forge"))
	command.Env = withInternalCommands(append(environment, offlinePriceEnvironment(workingDirectory)...))

	var standardOutput, errorOutput bytes.Buffer
	command.Stdout = &standardOutput
	command.Stderr = &errorOutput

	err := command.Run()
	exitCode := 0
	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		exitCode = exitError.ExitCode()
	} else if err != nil {
		t.Fatalf("could not run forge: %v", err)
	}
	return standardOutput.String(), errorOutput.String(), exitCode
}

func TestUserCanInitAndSeeStatus(t *testing.T) {
	workingDirectory := t.TempDir()

	_, initErrors, initExitCode := runForgeBinary(t, workingDirectory, "init", "demo", "--goal", "post to X")
	statusOutput, _, statusExitCode := runForgeBinary(t, workingDirectory, "status")

	if initExitCode != 0 {
		t.Fatalf("init exited with %d: %s", initExitCode, initErrors)
	}
	if statusExitCode != 0 || !strings.Contains(statusOutput, "Project: demo") {
		t.Errorf("unexpected status (exit %d):\n%s", statusExitCode, statusOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "state.json")); err != nil {
		t.Errorf("expected .forge/state.json on disk: %v", err)
	}
}

func TestInitTwiceFailsWithConflictExitCode(t *testing.T) {
	workingDirectory := t.TempDir()
	runForgeBinary(t, workingDirectory, "init", "demo")

	_, errorOutput, exitCode := runForgeBinary(t, workingDirectory, "init", "demo")

	if exitCode != 4 {
		t.Errorf("expected exit code 4 (conflict), got %d: %s", exitCode, errorOutput)
	}
}
