package blocks_test

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// blocksNodeVersionPattern reads vMAJOR.MINOR.PATCH from `node --version`.
var blocksNodeVersionPattern = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)`)

// typeScriptNodeCommandForBlocks returns the node program to use, or skips the test when node ≥ 22.18 is missing.
func typeScriptNodeCommandForBlocks(t *testing.T) string {
	t.Helper()

	command := strings.TrimSpace(os.Getenv("FORGE_NODE_COMMAND"))
	if command == "" {
		command = "node"
	}
	output, err := exec.CommandContext(context.Background(), command, "--version").Output()
	if err != nil {
		t.Skip("node >= 22.18 not available")
	}
	match := blocksNodeVersionPattern.FindStringSubmatch(strings.TrimSpace(string(output)))
	if match == nil {
		t.Skip("node >= 22.18 not available")
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	if major < 22 || (major == 22 && minor < 18) {
		t.Skip("node >= 22.18 not available")
	}
	return command
}

// pythonCommandForBlocks returns the python program to use, or skips the test when python >= 3.11 is missing.
func pythonCommandForBlocks(t *testing.T) string {
	t.Helper()

	command := strings.TrimSpace(os.Getenv("FORGE_PYTHON_COMMAND"))
	if command == "" {
		command = "python3"
	}
	if err := exec.CommandContext(context.Background(), command,
		"-c", "import sys; raise SystemExit(0 if sys.version_info >= (3, 11) else 1)").Run(); err != nil {
		t.Skip("python >= 3.11 not available")
	}
	return command
}
