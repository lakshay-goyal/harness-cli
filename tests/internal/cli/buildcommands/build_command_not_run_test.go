package buildcommands_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/buildcommands"
	"harness_cli/internal/cli/clitest"
)

// T7 (S01-107): an export built without its framework installed prints "built, not run", never "load check passed".
func TestBuildCommandPrintsBuiltNotRunForAnExportWithoutItsFramework(t *testing.T) {
	notRunResult := buildCommandSuccessResult()
	exportJSON := `{"framework":"crewai","exported":true,"directory":"exports/crewai","files":31,"checked":true,"built_not_run":true,"not_run_reason":"its packages are not installed"}`
	if err := json.Unmarshal([]byte(exportJSON), &notRunResult.Export); err != nil {
		t.Fatalf("could not decode the export: %v", err)
	}
	notRunResult.GateApproved = false
	notRunError := builderrors.NewErrBuiltNotRun("crewai", "exports/crewai/.venv", "python_environment.crewai", "its packages are not installed")
	buildService := &buildCommandFakeService{result: notRunResult, err: notRunError}

	result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")

	if result.ExitCode != sharederrors.ExitCodeBlocked || !strings.Contains(result.Stderr, "built, not run") || strings.Contains(result.Stdout, "forge verify") || !strings.Contains(result.Stdout, "gate build_compiled not approved") {
		t.Errorf("exit = %d, stderr = %q, stdout = %q; want exit 7, an open gate and no next step", result.ExitCode, result.Stderr, result.Stdout)
	}

	if !strings.Contains(result.Stdout, "built, not run: its packages are not installed") || strings.Contains(result.Stdout, "load check passed") {
		t.Errorf("expected \"built, not run\" and no \"load check passed\", got %q", result.Stdout)
	}
}

// The compile command says the same about a product whose framework is not installed.
func TestCompileCommandPrintsBuiltNotRun(t *testing.T) {
	notRunResult := compileCommandSuccessResult()
	notRunResult.Target = "crewai"
	notRunResult.BuiltNotRun = true

	result := clitest.RunCommand(t, buildcommands.NewCompileCommand(&compileCommandFakeService{result: notRunResult}), "")

	if !strings.Contains(result.Stdout, "check:  built, not run") {
		t.Errorf("expected \"built, not run\", got %q", result.Stdout)
	}
}

// F14: the reason can hold what a program printed, so its control characters never reach the terminal.
func TestCompileCommandCleansTheNotRunReason(t *testing.T) {
	notRunResult := compileCommandSuccessResult()
	notRunResult.Target = "crewai"
	notRunResult.BuiltNotRun = true
	notRunResult.NotRunReason = "mcp says \x1b[2Jno"

	result := clitest.RunCommand(t, buildcommands.NewCompileCommand(&compileCommandFakeService{result: notRunResult}), "")

	if !strings.Contains(result.Stdout, "cannot run yet: mcp says ?[2Jno") {
		t.Errorf("stdout = %q, want the reason without the control character", result.Stdout)
	}
}
