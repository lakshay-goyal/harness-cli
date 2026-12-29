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

// goTestsScriptRelativePath is the script that runs the Go tests, seen from this package's folder.
const goTestsScriptRelativePath = "../../scripts/run_go_tests.sh"

// goTestReportRelativePath is the program the script pipes the test events through.
const goTestReportRelativePath = "../../scripts/go_test_report/main.go"

// passingPackage, skippingPackage, failingPackage, crashingPackage, exitingPackage and brokenPackage are small Go test
// files. The tests write one of them into a module of their own and run the script on it.
const (
	passingPackage = `package sample
import "testing"
func TestPasses(t *testing.T) { t.Log("a log line nobody needs") }
`
	skippingPackage = `package sample
import ("fmt"; "testing")
func TestNeedsGit(t *testing.T) { t.Skip("git is missing") }
func TestParent(t *testing.T) {
	fmt.Println("printed --- SKIP: TestThatDoesNotExist (0.00s)")
	t.Run("with docker", func(t *testing.T) { t.Skipf("docker is missing\nstart it first") })
	t.Run("without docker", func(t *testing.T) {})
}
func TestSaysNothing(t *testing.T) { t.SkipNow() }
`
	failingPackage = `package sample
import ("fmt"; "testing")
func TestPasses(t *testing.T) { t.Log("a log line nobody needs") }
func TestSkips(t *testing.T) { t.Skip("node is missing") }
func TestFails(t *testing.T) { t.Run("inner", func(t *testing.T) { fmt.Println("=== schedule attempt 2 (exit 1) ==="); t.Error("expected 1, got 2") }) }
`
	crashingPackage = `package sample
import "testing"
func TestCrashes(t *testing.T) { panic("the sample crashed") }
`
	// Go sends no event for the end of this test, just as for a test that runs into the -timeout limit.
	exitingPackage = `package sample
import ("fmt"; "os"; "testing")
func TestExits(t *testing.T) { fmt.Println("the sample stops here"); os.Exit(1) }
`
	brokenPackage = `package sample
import "testing"
func TestDoesNotCompile(t *testing.T) { thisNameDoesNotExist() }
`
)

// newSampleModule writes a Go module with one package that holds the test file, and returns its folder.
func newSampleModule(t *testing.T, testFileContent string) string {
	t.Helper()

	moduleDirectory := filepath.Join(t.TempDir(), "my module")
	if err := os.MkdirAll(moduleDirectory, 0o755); err != nil {
		t.Fatalf("could not create the module folder: %v", err)
	}
	files := map[string]string{"go.mod": "module sample\n\ngo 1.24\n", "sample.go": "package sample\n", "sample_test.go": testFileContent}
	for fileName, content := range files {
		if err := os.WriteFile(filepath.Join(moduleDirectory, fileName), []byte(content), 0o644); err != nil {
			t.Fatalf("could not write %s: %v", fileName, err)
		}
	}
	return moduleDirectory
}

// runGoTestsScript runs run_go_tests.sh inside the module and returns what it printed and its exit code.
func runGoTestsScript(t *testing.T, moduleDirectory string, arguments ...string) scriptResult {
	t.Helper()

	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed, so the script cannot run here")
	}
	scriptPath := findScriptFile(t, goTestsScriptRelativePath)
	findScriptFile(t, goTestReportRelativePath)
	command := exec.CommandContext(t.Context(), scriptPath, arguments...)
	command.Dir = moduleDirectory
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output

	runError := command.Run()

	var exitError *exec.ExitError
	if runError != nil && !errors.As(runError, &exitError) {
		t.Fatalf("could not start %s: %v", scriptPath, runError)
	}
	return scriptResult{output: output.String(), exitCode: command.ProcessState.ExitCode()}
}

// TE-7: `go test` prints "ok" for a package whose tests were skipped. The script names every skipped test and its
// reason, and keeps the exit code of go test.
func TestRunGoTestsReportsEachOutcome(t *testing.T) {
	testCases := []struct {
		name             string
		testFile         string
		expectedLines    []string
		expectedText     string // part of a line, for text that differs between Go versions
		expectedExitCode int
	}{
		{
			name:          "every test ran",
			testFile:      passingPackage,
			expectedLines: []string{"demo: passed"},
		},
		{
			name:     "skipped tests are named with their reason",
			testFile: skippingPackage,
			expectedLines: []string{
				"demo: NOT RUN sample TestNeedsGit (git is missing)",
				"demo: NOT RUN sample TestParent/with_docker (docker is missing start it first)",
				"demo: NOT RUN sample TestSaysNothing (the test gives no reason)",
				"demo: passed (3 skipped: NOT RUN)",
			},
		},
		{
			name:             "a failed test keeps its output, the exit code and the skips",
			testFile:         failingPackage,
			expectedLines:    []string{"=== schedule attempt 2 (exit 1) ===", "    sample_test.go:5: expected 1, got 2", "--- FAIL: TestFails/inner (0.00s)", "FAIL", "demo: NOT RUN sample TestSkips (node is missing)", "demo: FAILED"},
			expectedExitCode: 1,
		},
		{
			name:             "a crash shows the panic",
			testFile:         crashingPackage,
			expectedLines:    []string{"--- FAIL: TestCrashes (0.00s)", "demo: FAILED"},
			expectedText:     "panic: the sample crashed",
			expectedExitCode: 1,
		},
		{
			name:             "a test that never ended keeps its output",
			testFile:         exitingPackage,
			expectedLines:    []string{"the sample stops here", "demo: FAILED"},
			expectedExitCode: 1,
		},
		{
			name:             "a package that does not compile shows why",
			testFile:         brokenPackage,
			expectedLines:    []string{"./sample_test.go:3:41: undefined: thisNameDoesNotExist", "demo: FAILED"},
			expectedExitCode: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := runGoTestsScript(t, newSampleModule(t, testCase.testFile), "demo", "./...")

			for _, expectedLine := range testCase.expectedLines {
				expectScriptLine(t, result, expectedLine, testCase.expectedExitCode)
			}
			if !strings.Contains(result.output, testCase.expectedText) {
				t.Errorf("expected %q, got output:\n%s", testCase.expectedText, result.output)
			}
			for _, hiddenText := range []string{"=== RUN", "a log line nobody needs", "TestThatDoesNotExist", "{\"Time\""} {
				if strings.Contains(result.output, hiddenText) {
					t.Errorf("the output must not hold %q, got:\n%s", hiddenText, result.output)
				}
			}
		})
	}
}

// TE-7: the flags go to go test unchanged, and a second run comes from Go's test cache and still names the skips.
func TestRunGoTestsPassesTheFlagsOnAndKeepsTheTestCache(t *testing.T) {
	moduleDirectory := newSampleModule(t, skippingPackage)
	arguments := []string{"demo", "-timeout", "5m", "-coverprofile=coverage.out", "-coverpkg=./...", "./..."}

	runGoTestsScript(t, moduleDirectory, arguments...)
	secondResult := runGoTestsScript(t, moduleDirectory, arguments...)

	if !strings.Contains(secondResult.output, "ok  \tsample\t(cached)\tcoverage:") {
		t.Errorf("expected the package line from the cache with its coverage, got:\n%s", secondResult.output)
	}
	expectScriptLine(t, secondResult, "demo: passed (3 skipped: NOT RUN)", 0)
	if _, err := os.Stat(filepath.Join(moduleDirectory, "coverage.out")); err != nil {
		t.Errorf("expected the coverage file: %v", err)
	}
}

// TE-7: a wrong flag or a missing argument is never a pass.
func TestRunGoTestsWithWrongArgumentsFails(t *testing.T) {
	testCases := []struct {
		name         string
		arguments    []string
		expectedText string
	}{
		{name: "no arguments for go test", arguments: []string{"demo"}, expectedText: "usage:"},
		{name: "a flag value go test refuses", arguments: []string{"demo", "-timeout", "soon", "./..."}, expectedText: "invalid value"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := runGoTestsScript(t, newSampleModule(t, passingPackage), testCase.arguments...)

			if result.exitCode != 2 || !strings.Contains(result.output, testCase.expectedText) {
				t.Errorf("expected exit code 2 and %q, got %d with output:\n%s", testCase.expectedText, result.exitCode, result.output)
			}
		})
	}
}
