package buildcommands_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/cli/buildcommands"
	"harness_cli/internal/cli/clitest"
)

// T7 (S01-107): an export built without its framework installed prints "built, not run", never "load check passed".
func TestBuildCommandPrintsBuiltNotRunForAnExportWithoutItsFramework(t *testing.T) {
	notRunResult := buildCommandSuccessResult()
	exportJSON := `{"framework":"crewai","exported":true,"directory":"exports/crewai","files":31,"checked":true,"built_not_run":true}`
	if err := json.Unmarshal([]byte(exportJSON), &notRunResult.Export); err != nil {
		t.Fatalf("could not decode the export: %v", err)
	}
	buildService := &buildCommandFakeService{result: notRunResult}

	result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")

	if !strings.Contains(result.Stdout, "built, not run") || strings.Contains(result.Stdout, "load check passed") {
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
