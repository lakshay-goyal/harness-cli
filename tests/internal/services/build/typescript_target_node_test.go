package build_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// typeScriptNodeTestTimeout bounds each real node run of T42.
const typeScriptNodeTestTimeout = 3 * time.Minute

// typeScriptNodeVersionPattern reads vMAJOR.MINOR.PATCH from `node --version`.
var typeScriptNodeVersionPattern = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)`)

// typeScriptNodeCommandOrSkip returns the node program to use, or skips the test when node ≥ 22.18 is missing.
func typeScriptNodeCommandOrSkip(t *testing.T) string {
	t.Helper()

	nodeCommand := os.Getenv("FORGE_NODE_COMMAND")
	if strings.TrimSpace(nodeCommand) == "" {
		nodeCommand = "node"
	}
	output, err := exec.CommandContext(context.Background(), nodeCommand, "--version").Output()
	if err != nil {
		t.Skip("node ≥ 22.18 not available")
	}
	match := typeScriptNodeVersionPattern.FindStringSubmatch(strings.TrimSpace(string(output)))
	if match == nil {
		t.Skip("node ≥ 22.18 not available")
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	if major < 22 || (major == 22 && minor < 18) {
		t.Skip("node ≥ 22.18 not available")
	}
	return nodeCommand
}

// typeScriptNodeRun runs node with arguments in the folder and returns stdout, stderr and the exit code.
func typeScriptNodeRun(t *testing.T, nodeCommand string, folder string, arguments ...string) (string, string, int) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), typeScriptNodeTestTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, nodeCommand, arguments...)
	command.Dir = folder
	var standardOutput, errorOutput bytes.Buffer
	command.Stdout = &standardOutput
	command.Stderr = &errorOutput
	err := command.Run()
	if err == nil {
		return standardOutput.String(), errorOutput.String(), 0
	}
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) {
		t.Fatalf("could not run node %v: %v", arguments, err)
	}
	return standardOutput.String(), errorOutput.String(), exitError.ExitCode()
}

// T42 (R24, R26, R30; runs T37–T41, T45, T46): the all-kinds project compiled with the real templates and runtime
// loads in Node (`--check` prints the check line) and passes its own tests; skipped when node ≥ 22.18 is missing.
func TestCompiledProjectLoadsAndPassesItsTestsWithRealNode(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := t.TempDir()
	target := newRealTypeScriptTargetForTest(t)

	_, err := target.Compile(newAllKindsCompileSpec(), testutil.NewJobSearchIntent(), storage.NewLocalFileStore(projectFolder))
	if err != nil {
		t.Fatalf("expected the all-kinds spec to compile, got %v", err)
	}
	checkOutput, checkErrors, checkExitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "src/main.ts", "--check")
	testOutput, testErrors, testExitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "--test", "tests/**/*.test.ts")

	expectedCheckLine := `{"ok":true,"nodes":11,"spec_hash":"` + typeScriptTargetTestHash + `","framework":"typescript","framework_available":true}`
	firstLine, _, _ := strings.Cut(checkOutput, "\n")
	if checkExitCode != 0 || strings.TrimSuffix(firstLine, "\r") != expectedCheckLine {
		t.Errorf("expected --check to exit 0 and print %s, got exit %d\nstdout:\n%s\nstderr:\n%s", expectedCheckLine, checkExitCode, checkOutput, checkErrors)
	}
	if testExitCode != 0 {
		t.Errorf("expected the project tests to pass, got exit %d\nstdout:\n%s\nstderr:\n%s", testExitCode, testOutput, testErrors)
	}
}
