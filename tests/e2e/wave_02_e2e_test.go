//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters"
	"harness_cli/internal/config"
	"harness_cli/internal/sidecar"
	"harness_cli/internal/testutil"
)

// waveTwoSyntheticSecret is the S13 example key. It matches rule anthropic_api_key and is not a real key.
const waveTwoSyntheticSecret = "sk-ant-a1B2a1B2a1B2a1B2a1B2a1B2"

// repositorySidecarsDirectory returns the absolute path of <repo>/sidecars, found from this test file's folder.
func repositorySidecarsDirectory(t *testing.T) string {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not find this test file's folder")
	}
	sidecarsDirectory, err := filepath.Abs(filepath.Join(filepath.Dir(thisFile), "..", "..", "sidecars"))
	if err != nil {
		t.Fatal(err)
	}
	return sidecarsDirectory
}

// waveTwoVersionIsAtLeast reports whether a version text such as "v22.18.0", "22.9" or "Python 3.11.4" is at least major.minor.
// Parts are compared as numbers, so 22.9 is older than 22.18.
func waveTwoVersionIsAtLeast(versionText string, wantMajor int, wantMinor int) bool {
	fields := strings.Fields(strings.TrimSpace(versionText))
	if len(fields) == 0 {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(fields[len(fields)-1], "v"), ".")
	if len(parts) < 2 {
		return false
	}
	major, majorError := strconv.Atoi(parts[0])
	minor, minorError := strconv.Atoi(parts[1])
	if majorError != nil || minorError != nil {
		return false
	}
	return major > wantMajor || (major == wantMajor && minor >= wantMinor)
}

// requireNode skips the test with "NOT RUN (node missing)" unless node is 22.18 or newer.
func requireNode(t *testing.T) {
	t.Helper()

	output, err := exec.Command("node", "--version").Output()
	if err != nil || !waveTwoVersionIsAtLeast(string(output), 22, 18) {
		t.Skip("NOT RUN (node missing)")
	}
}

// requirePython skips the test with "NOT RUN (python missing)" unless python3 is 3.11 or newer.
func requirePython(t *testing.T) {
	t.Helper()

	output, err := exec.Command("python3", "--version").Output()
	if err != nil || !waveTwoVersionIsAtLeast(string(output), 3, 11) {
		t.Skip("NOT RUN (python missing)")
	}
}

// startHostAndCheckHello starts the host for core, checks hello, then closes it twice (idempotent).
func startHostAndCheckHello(t *testing.T, core string, wantLanguage string) {
	t.Helper()

	t.Setenv("FORGE_SIDECAR_HOME", repositorySidecarsDirectory(t))
	sidecarConfig := config.SidecarConfig{Home: repositorySidecarsDirectory(t), HandshakeTimeout: 30 * time.Second}
	processSpec, err := adapters.SidecarProcessSpecFor(core, sidecarConfig, nil)
	if err != nil {
		t.Fatalf("could not build the process spec for %s: %v", core, err)
	}

	client, err := sidecar.Start(context.Background(), processSpec, sidecar.Handlers{})
	if err != nil {
		t.Fatalf("could not start %s: %v", core, err)
	}
	t.Cleanup(func() { _ = client.Close(context.Background()) })

	hello := client.Hello()
	if hello.ProtocolVersion != sidecar.ProtocolVersion || hello.Language != wantLanguage {
		t.Errorf("unexpected hello %+v", hello)
	}
	if err := client.Close(context.Background()); err != nil {
		t.Errorf("first Close: %v", err)
	}
	if err := client.Close(context.Background()); err != nil {
		t.Errorf("second Close must return nil, got %v", err)
	}
}

// T09 (R02, R06, R10): S12 T30, lint the X posting spec.
func TestUserCanLintTheXPostingSpec(t *testing.T) {
	workingDirectory := t.TempDir()
	writeForgeFile(t, workingDirectory, "spec.yaml", testutil.SpecTestdata(t, "x_posting_valid.yaml"))

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, forgeEnvironment(workingDirectory), "lint")

	if exitCode != 0 || !strings.Contains(standardOutput, "PASS") {
		t.Errorf("lint exit %d, stderr %q, stdout:\n%s", exitCode, errorOutput, standardOutput)
	}
}

// T10 (R10, E10): S12 T31, a cyclic spec exits 6 and keeps JSON on stdout and one Error line on stderr.
func TestLintOfACyclicSpecExitsWithCheckFailed(t *testing.T) {
	workingDirectory := t.TempDir()
	writeForgeFile(t, workingDirectory, "lint_l0_01_cycle.yaml", testutil.SpecTestdata(t, "lint_l0_01_cycle.yaml"))

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, forgeEnvironment(workingDirectory),
		"lint", "--file", "lint_l0_01_cycle.yaml", "--json")

	if exitCode != 6 {
		t.Errorf("expected exit 6, got %d", exitCode)
	}
	if !json.Valid([]byte(standardOutput)) {
		t.Errorf("stdout is not JSON: %q", standardOutput)
	}
	errorLines := strings.Split(strings.TrimSpace(errorOutput), "\n")
	if len(errorLines) != 1 || !strings.HasPrefix(errorLines[0], "Error:") {
		t.Errorf("expected exactly one Error: line, got %q", errorOutput)
	}
}

// T11 (R10, E09): S12 T32, no spec means exit 3, empty stdout and a clear message.
func TestLintWithoutASpecExitsNotFound(t *testing.T) {
	workingDirectory := t.TempDir()

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, forgeEnvironment(workingDirectory), "lint")

	if exitCode != 3 || standardOutput != "" {
		t.Errorf("expected exit 3 and empty stdout, got %d and %q", exitCode, standardOutput)
	}
	if !strings.Contains(errorOutput, "Error: no workflow spec at spec.yaml") {
		t.Errorf("unexpected stderr %q", errorOutput)
	}
}

// T12 (R03, R05, R10): S13 T31, neither the log line nor the error line holds a literal secret.
func TestLogsNeverContainLiteralSecrets(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_LOG_LEVEL=debug")
	secretFileName := waveTwoSyntheticSecret + ".yaml"
	writeForgeFile(t, workingDirectory, secretFileName, testutil.SpecTestdata(t, "x_posting_valid.yaml"))

	_, logErrors, validateExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "spec", "validate", "--file", secretFileName)

	if validateExitCode != 0 {
		t.Fatalf("spec validate exit %d: %s", validateExitCode, logErrors)
	}
	if !strings.Contains(logErrors, "spec validated") || !strings.Contains(logErrors, "[REDACTED]") {
		t.Errorf("expected the redacted info line, got %q", logErrors)
	}
	if strings.Contains(logErrors, waveTwoSyntheticSecret) {
		t.Errorf("the key reached the log: %q", logErrors)
	}

	missingName := waveTwoSyntheticSecret + "-missing.yaml"
	_, lintErrors, lintExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "lint", "--file", missingName)

	if lintExitCode != 3 || !strings.Contains(lintErrors, "Error:") || !strings.Contains(lintErrors, "[REDACTED]") {
		t.Errorf("expected exit 3 with a redacted Error line, got %d: %q", lintExitCode, lintErrors)
	}
	if strings.Contains(lintErrors, waveTwoSyntheticSecret) {
		t.Errorf("the key reached the error line: %q", lintErrors)
	}
}

// T13 (R06, R10, E11): S14 T31, list and show recipes with the real binary.
func TestUserCanListAndShowRecipes(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory)

	listOutput, _, listExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "recipes", "list")
	showOutput, _, showExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "recipes", "show", "jobs/job-search")
	_, _, missingExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "recipes", "show", "nope/nope")

	if listExitCode != 0 {
		t.Errorf("recipes list exit %d", listExitCode)
	}
	for _, recipeID := range []string{"email/lead-follow-up", "jobs/job-search", "social/x-posting"} {
		if !strings.Contains(listOutput, recipeID) {
			t.Errorf("recipes list is missing %s:\n%s", recipeID, listOutput)
		}
	}
	if showExitCode != 0 || !strings.Contains(showOutput, "draft and approve") {
		t.Errorf("recipes show exit %d:\n%s", showExitCode, showOutput)
	}
	if missingExitCode != 3 {
		t.Errorf("expected exit 3 for an unknown recipe, got %d", missingExitCode)
	}
}

// T14 (R10, R11): S15 T28, the Go client and the TypeScript host agree on hello and shutdown.
func TestGoClientAndTypeScriptHostAgreeOnHelloAndShutdown(t *testing.T) {
	requireNode(t)

	startHostAndCheckHello(t, "sidecar-ts", "typescript")
}

// T15 (R10, R11): S16 T30, the Go client and the Python host agree on hello and shutdown.
func TestGoClientAndPythonHostAgreeOnHelloAndShutdown(t *testing.T) {
	requirePython(t)

	startHostAndCheckHello(t, "sidecar-py", "python")
}

// T16 (R07, R10, E03): S17 T37 first part, a missing sidecar home breaks nothing until a core is used.
func TestStatusWithAMissingSidecarHomeStillWorks(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_CORE=sidecar-ts",
		"FORGE_SIDECAR_HOME="+filepath.Join(workingDirectory, "no-sidecars"))

	_, initErrors, initExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "init", "demo", "--goal", "x")
	_, statusErrors, statusExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "status")

	if initExitCode != 0 || statusExitCode != 0 {
		t.Errorf("init exit %d (%s), status exit %d (%s)", initExitCode, initErrors, statusExitCode, statusErrors)
	}
}

// T17 (R08, R10, E02): S18 T25 first part, a bad judge setting or a missing codex breaks no command that does not judge.
func TestBadJudgeSettingDoesNotBreakCommandsThatDoNotJudge(t *testing.T) {
	for _, variable := range []string{"FORGE_JUDGE=gpt", "FORGE_CODEX_COMMAND=/nonexistent/codex"} {
		workingDirectory := t.TempDir()
		environment := forgeEnvironment(workingDirectory, variable)

		for _, arguments := range [][]string{{"version"}, {"recipes", "list"}} {
			_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)

			if exitCode != 0 {
				t.Errorf("%s %v: exit %d, stderr %q", variable, arguments, exitCode, errorOutput)
			}
		}
	}
}

// T18 (R12): the feature README lists the wave 2 row and the handed-on rows.
func TestFeatureReadmeListsWaveTwoAndTheHandedOnRows(t *testing.T) {
	_, thisFile, _, _ := runtime.Caller(0)
	readmePath := filepath.Join(filepath.Dir(thisFile), "..", "..", "docs", "features", "002-forge-v1", "README.md")
	readmeBytes, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}

	readmeText := string(readmeBytes)

	if !strings.Contains(readmeText, "S20") || !strings.Contains(readmeText, "wire-wave-2") {
		t.Errorf("README has no wave 2 wiring row naming S20 and wire-wave-2")
	}
	for _, handedOnRow := range []string{"S17 T37", "S18 T25", "S07 T33"} {
		if !strings.Contains(readmeText, handedOnRow) {
			t.Errorf("README does not list the handed-on row %s", handedOnRow)
		}
	}
}

// T29 (E37): `recipes` alone prints help with exit 0, and `recipes list --json` is valid JSON.
func TestRecipesAloneShowsHelpAndListJSONIsValid(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory)

	helpOutput, _, helpExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "recipes")
	jsonOutput, _, jsonExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "recipes", "list", "--json")

	if helpExitCode != 0 || !strings.Contains(helpOutput, "list") || !strings.Contains(helpOutput, "show") {
		t.Errorf("recipes exit %d, output:\n%s", helpExitCode, helpOutput)
	}
	if jsonExitCode != 0 || !json.Valid([]byte(jsonOutput)) {
		t.Errorf("recipes list --json exit %d, valid JSON: %v", jsonExitCode, json.Valid([]byte(jsonOutput)))
	}
}

// T30 (E38): version texts are compared as numbers, so 22.9 is older than 22.18.
func TestVersionComparisonReadsPartsAsNumbers(t *testing.T) {
	testCases := []struct {
		versionText string
		major       int
		minor       int
		want        bool
	}{
		{"v22.18.0\n", 22, 18, true},
		{"v22.9.0", 22, 18, false},
		{"22.9", 22, 18, false},
		{"v24.22.0", 22, 18, true},
		{"Python 3.11.4", 3, 11, true},
		{"Python 3.9.18", 3, 11, false},
		{"garbage", 3, 11, false},
		{"", 3, 11, false},
	}

	for _, testCase := range testCases {
		if got := waveTwoVersionIsAtLeast(testCase.versionText, testCase.major, testCase.minor); got != testCase.want {
			t.Errorf("%q at least %d.%d: got %v, want %v", testCase.versionText, testCase.major, testCase.minor, got, testCase.want)
		}
	}
}
