// Package scripts tests the shell scripts in scripts/ by running them with fake toolchains.
//
// Each test puts small fake `node` and `python3` programs first on PATH, so the result never
// depends on what is installed on the machine.
package scripts

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scriptRelativePath is the script under test, seen from this package's folder.
const scriptRelativePath = "../../scripts/run_or_not_run.sh"

// scriptResult is what one script run printed and returned.
type scriptResult struct {
	output   string
	exitCode int
}

// fakeToolchain says which version the fake tools print and whether pytest imports.
type fakeToolchain struct {
	nodeVersionLine   string
	pythonVersionLine string
	pytestInstalled   bool
}

// writeFakeTool writes one executable shell script into binDirectory.
func writeFakeTool(t *testing.T, binDirectory string, toolName string, body string) {
	t.Helper()

	toolPath := filepath.Join(binDirectory, toolName)
	if err := os.WriteFile(toolPath, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("could not write fake %s: %v", toolName, err)
	}
}

// newFakeBinDirectory writes fake node and python3 programs and returns their folder.
func newFakeBinDirectory(t *testing.T, toolchain fakeToolchain) string {
	t.Helper()

	binDirectory := t.TempDir()
	writeFakeTool(t, binDirectory, "node",
		"if [ \"$1\" = \"--version\" ]; then echo \""+toolchain.nodeVersionLine+"\"; exit 0; fi\nexit 0\n")
	pytestExitCode := "1"
	if toolchain.pytestInstalled {
		pytestExitCode = "0"
	}
	writeFakeTool(t, binDirectory, "python3",
		"if [ \"$1\" = \"--version\" ]; then echo \""+toolchain.pythonVersionLine+"\"; exit 0; fi\n"+
			"if [ \"$1\" = \"-c\" ]; then exit "+pytestExitCode+"; fi\nexit 0\n")
	return binDirectory
}

// newSuiteDirectory makes a suite folder (its name may contain spaces) with one marker file.
func newSuiteDirectory(t *testing.T, folderName string) string {
	t.Helper()

	suiteDirectory := filepath.Join(t.TempDir(), folderName)
	if err := os.MkdirAll(suiteDirectory, 0o755); err != nil {
		t.Fatalf("could not create the suite folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(suiteDirectory, "marker.test.ts"), []byte("// marker\n"), 0o644); err != nil {
		t.Fatalf("could not write the marker file: %v", err)
	}
	return suiteDirectory
}

// findScriptFile returns the absolute path of a script file. It reads the file, so that Go's test cache knows the test
// depends on it: Go does not see which files a started program reads.
func findScriptFile(t *testing.T, relativePath string) string {
	t.Helper()

	if _, err := os.ReadFile(relativePath); err != nil {
		t.Fatalf("could not read the script: %v", err)
	}
	absolutePath, err := filepath.Abs(relativePath)
	if err != nil {
		t.Fatalf("could not find the script: %v", err)
	}
	return absolutePath
}

// runScript runs run_or_not_run.sh with only the fake tools and the system folders on PATH.
func runScript(t *testing.T, binDirectory string, arguments ...string) scriptResult {
	t.Helper()

	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed, so the script cannot run here")
	}
	scriptPath := findScriptFile(t, scriptRelativePath)
	command := exec.CommandContext(t.Context(), scriptPath, arguments...)
	command.Env = []string{"PATH=" + binDirectory + ":/usr/bin:/bin", "HOME=" + t.TempDir()}
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output

	runError := command.Run()

	var exitError *exec.ExitError
	if errors.As(runError, &exitError) {
		return scriptResult{output: output.String(), exitCode: exitError.ExitCode()}
	}
	if runError != nil {
		t.Fatalf("could not start %s: %v", scriptPath, runError)
	}
	return scriptResult{output: output.String(), exitCode: 0}
}

// expectScriptLine fails unless the output holds the expected line and the exit code matches.
func expectScriptLine(t *testing.T, result scriptResult, expectedLine string, expectedExitCode int) {
	t.Helper()

	outputLines := strings.Split(result.output, "\n")
	foundLine := false
	for _, outputLine := range outputLines {
		if outputLine == expectedLine {
			foundLine = true
		}
	}
	if !foundLine {
		t.Errorf("expected the line %q, got output:\n%s", expectedLine, result.output)
	}
	if result.exitCode != expectedExitCode {
		t.Errorf("expected exit code %d, got %d", expectedExitCode, result.exitCode)
	}
}

// T49 (R20, E28-E30 and the script gaps found by edge-case-finder): each NOT RUN reason, passed and FAILED.
func TestRunOrNotRunReportsEachOutcome(t *testing.T) {
	modernToolchain := fakeToolchain{nodeVersionLine: "v22.18.0", pythonVersionLine: "Python 3.12.1", pytestInstalled: true}
	suiteDirectory := newSuiteDirectory(t, "suite")
	suiteWithSpaces := newSuiteDirectory(t, "my suite folder")
	missingDirectory := filepath.Join(t.TempDir(), "no-such-folder")
	plainFile := filepath.Join(suiteDirectory, "marker.test.ts")
	testCases := []struct {
		name             string
		toolchain        fakeToolchain
		arguments        []string
		expectedLine     string
		expectedExitCode int
	}{
		{
			name:         "suite folder missing",
			toolchain:    modernToolchain,
			arguments:    []string{"demo", missingDirectory, "node", "22.18", "node", "--test"},
			expectedLine: "demo: NOT RUN (no tests in " + missingDirectory + ")",
		},
		{
			name:         "suite path is a file",
			toolchain:    modernToolchain,
			arguments:    []string{"demo", plainFile, "node", "22.18", "node", "--test"},
			expectedLine: "demo: NOT RUN (no tests in " + plainFile + ")",
		},
		{
			name:         "tool not on PATH",
			toolchain:    modernToolchain,
			arguments:    []string{"demo", suiteDirectory, "forge-no-such-tool", "1.0", "forge-no-such-tool"},
			expectedLine: "demo: NOT RUN (forge-no-such-tool is not installed)",
		},
		{
			name:         "node older major with a leading v",
			toolchain:    fakeToolchain{nodeVersionLine: "v20.11.1"},
			arguments:    []string{"demo", suiteDirectory, "node", "22.18", "node", "--test"},
			expectedLine: "demo: NOT RUN (node 20.11 is older than 22.18)",
		},
		{
			name:         "minor version compared as a number",
			toolchain:    fakeToolchain{nodeVersionLine: "v22.9.0"},
			arguments:    []string{"demo", suiteDirectory, "node", "22.18", "node", "--test"},
			expectedLine: "demo: NOT RUN (node 22.9 is older than 22.18)",
		},
		{
			name:         "python older than the minimum",
			toolchain:    fakeToolchain{pythonVersionLine: "Python 3.10.4", pytestInstalled: true},
			arguments:    []string{"python-sidecar", suiteDirectory, "python3", "3.11", "python3", "-m", "pytest", "-q"},
			expectedLine: "python-sidecar: NOT RUN (python3 3.10 is older than 3.11)",
		},
		{
			name:         "pytest missing",
			toolchain:    fakeToolchain{pythonVersionLine: "Python 3.12.1", pytestInstalled: false},
			arguments:    []string{"python-sidecar", suiteDirectory, "python3", "3.11", "python3", "-m", "pytest", "-q"},
			expectedLine: "python-sidecar: NOT RUN (pytest is not installed)",
		},
		{
			name:         "suite passes and runs inside the folder",
			toolchain:    modernToolchain,
			arguments:    []string{"demo", suiteDirectory, "node", "22.18", "sh", "-c", "test -f marker.test.ts"},
			expectedLine: "demo: passed",
		},
		{
			name:         "newer major with a lower minor passes",
			toolchain:    fakeToolchain{nodeVersionLine: "v23.1.0"},
			arguments:    []string{"demo", suiteDirectory, "node", "22.18", "sh", "-c", "exit 0"},
			expectedLine: "demo: passed",
		},
		{
			name:         "minimum without a minor counts as minor 0",
			toolchain:    fakeToolchain{nodeVersionLine: "v22.18.0"},
			arguments:    []string{"demo", suiteDirectory, "node", "22", "sh", "-c", "exit 0"},
			expectedLine: "demo: passed",
		},
		{
			name:         "suite folder with spaces",
			toolchain:    modernToolchain,
			arguments:    []string{"demo", suiteWithSpaces, "node", "22.18", "sh", "-c", "test -f marker.test.ts"},
			expectedLine: "demo: passed",
		},
		{
			name:         "node suite that skipped tests is not all passed (review B25)",
			toolchain:    modernToolchain,
			arguments:    []string{"demo", suiteDirectory, "node", "22.18", "sh", "-c", "echo 'ℹ pass 12'; echo 'ℹ skipped 4'; echo 'ℹ todo 0'"},
			expectedLine: "demo: passed (4 skipped: NOT RUN)",
		},
		{
			name:         "tap reporter skip count is read too (review B25)",
			toolchain:    modernToolchain,
			arguments:    []string{"demo", suiteDirectory, "node", "22.18", "sh", "-c", "echo '# pass 12'; echo '# skipped 2'"},
			expectedLine: "demo: passed (2 skipped: NOT RUN)",
		},
		{
			name:         "pytest suite that skipped a test is not all passed (review B25)",
			toolchain:    modernToolchain,
			arguments:    []string{"python-sidecar", suiteDirectory, "python3", "3.11", "sh", "-c", "echo '243 passed, 1 skipped in 2.10s'"},
			expectedLine: "python-sidecar: passed (1 skipped: NOT RUN)",
		},
		{
			name:         "zero skipped is a plain pass (review B25)",
			toolchain:    modernToolchain,
			arguments:    []string{"demo", suiteDirectory, "node", "22.18", "sh", "-c", "echo 'ℹ pass 12'; echo 'ℹ skipped 0'"},
			expectedLine: "demo: passed",
		},
		{
			name:             "suite fails and keeps the exit code",
			toolchain:        modernToolchain,
			arguments:        []string{"demo", suiteDirectory, "node", "22.18", "sh", "-c", "exit 3"},
			expectedLine:     "demo: FAILED",
			expectedExitCode: 3,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			binDirectory := newFakeBinDirectory(t, testCase.toolchain)

			result := runScript(t, binDirectory, testCase.arguments...)

			expectScriptLine(t, result, testCase.expectedLine, testCase.expectedExitCode)
		})
	}
}

// T50 (R20, script gap "fewer than 5 arguments"): a call without a command is a usage error, never a silent pass.
func TestRunOrNotRunWithTooFewArgumentsFails(t *testing.T) {
	binDirectory := newFakeBinDirectory(t, fakeToolchain{nodeVersionLine: "v22.18.0"})
	suiteDirectory := newSuiteDirectory(t, "suite")

	result := runScript(t, binDirectory, "demo", suiteDirectory, "node", "22.18")

	if result.exitCode == 0 {
		t.Errorf("expected a non-zero exit code, got 0 with output:\n%s", result.output)
	}
}
