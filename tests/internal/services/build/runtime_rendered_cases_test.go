package build_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// renderedCaseTestTimeout bounds each shared-case suite run through a rendered product.
const renderedCaseTestTimeout = 10 * time.Minute

// pythonCommandOrSkip returns the python program that has pytest, or skips the test when none is available.
func pythonCommandOrSkip(t *testing.T) string {
	t.Helper()

	pythonCommand := os.Getenv("FORGE_PYTHON_COMMAND")
	if strings.TrimSpace(pythonCommand) == "" {
		pythonCommand = "python3"
	}
	if err := exec.CommandContext(t.Context(), pythonCommand, "-c", "import pytest").Run(); err != nil {
		t.Skip("python3 with pytest not available")
	}
	return pythonCommand
}

// TestSharedRuntimeCasesRunInRenderedProducts renders the four products with the real compile targets and runs the
// shared runtime cases through the files Forge actually wrote, not only the source trees under internal/assets.
func TestSharedRuntimeCasesRunInRenderedProducts(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	pythonCommand := pythonCommandOrSkip(t)
	targets := oneCheckAllTargets(t)
	frameworks := []string{intakemodels.FrameworkTypeScript, intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph}
	productFolders := map[string]string{}
	for _, framework := range frameworks {
		productFolder := t.TempDir()
		spec := oldSpecWithTarget(newXPostingCompileSpec(), framework)
		if _, err := targets[framework].Compile(spec, testutil.NewXPostingIntent(), storage.NewLocalFileStore(productFolder)); err != nil {
			t.Fatalf("could not render the %s product: %v", framework, err)
		}
		productFolders[framework] = productFolder
	}

	t.Run("typescript", func(t *testing.T) {
		assetsFolder := filepath.Join("..", "..", "..", "..", "internal", "assets", "typescript")
		output, exitCode := runRenderedCaseCommand(t, nodeCommand, assetsFolder, []string{
			"FORGE_RENDERED_TYPESCRIPT_PRODUCT=" + productFolders[intakemodels.FrameworkTypeScript],
		}, "--test", "tests/runtime_cases/runtime_cases.test.ts")
		if exitCode != 0 {
			t.Fatalf("the rendered typescript product failed the shared cases:\n%s", output)
		}
	})

	t.Run("python crewai langgraph", func(t *testing.T) {
		assetsFolder := filepath.Join("..", "..", "..", "..", "internal", "assets", "python")
		environment := []string{
			"PYTHONDONTWRITEBYTECODE=1",
			"FORGE_RENDERED_PYTHON_PRODUCT=" + productFolders[intakemodels.FrameworkPython],
			"FORGE_RENDERED_CREWAI_PRODUCT=" + productFolders[intakemodels.FrameworkCrewAI],
			"FORGE_RENDERED_LANGGRAPH_PRODUCT=" + productFolders[intakemodels.FrameworkLangGraph],
		}
		output, exitCode := runRenderedCaseCommand(t, pythonCommand, assetsFolder, environment, "-m", "pytest", "-q", "-p", "no:cacheprovider", "tests/test_runtime_cases.py")
		if exitCode != 0 {
			t.Fatalf("the rendered python-family products failed the shared cases:\n%s", output)
		}
	})
}

// runRenderedCaseCommand runs one command in a folder with extra environment variables and returns its combined output and exit code.
func runRenderedCaseCommand(t *testing.T, command string, folder string, extraEnvironment []string, arguments ...string) (string, int) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), renderedCaseTestTimeout)
	defer cancel()
	process := exec.CommandContext(ctx, command, arguments...)
	process.Dir = folder
	process.Env = append(os.Environ(), extraEnvironment...)
	output, err := process.CombinedOutput()
	if err == nil {
		return string(output), 0
	}
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) {
		t.Fatalf("could not run %s %v: %v", command, arguments, err)
	}
	return string(output), exitError.ExitCode()
}

// TestGeneratedTriggerTestRefusesADriftedTriggerOutputSchema proves the generated trigger test validates against the
// published schema: changing the schema it reads makes the test fail.
func TestGeneratedTriggerTestRefusesADriftedTriggerOutputSchema(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := t.TempDir()
	store := storage.NewLocalFileStore(projectFolder)
	spec := oldSpecWithTarget(newAllKindsCompileSpec(), intakemodels.FrameworkTypeScript)
	if _, err := newRealTypeScriptTargetForTest(t).Compile(spec, testutil.NewJobSearchIntent(), store); err != nil {
		t.Fatalf("could not render the trigger project: %v", err)
	}
	if _, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, store); err != nil {
		t.Fatalf("could not generate the trigger test: %v", err)
	}
	_, stderr, exitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "--test", "tests/nodes/start.test.ts")
	if exitCode != 0 {
		t.Fatalf("the generated trigger test must pass on its own project, got exit %d:\n%s", exitCode, stderr)
	}

	schemaPath := filepath.Join(projectFolder, "src", "runtime", "trigger_output.schema.json")
	schemaBytes, readError := os.ReadFile(schemaPath)
	if readError != nil {
		t.Fatalf("the rendered product must carry the trigger output schema: %v", readError)
	}
	schema := map[string]any{}
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		t.Fatalf("the trigger output schema in the product is not JSON: %v", err)
	}
	required := append(asStringList(schema["required"]), "unexpected")
	schema["required"] = required
	properties := schema["properties"].(map[string]any)
	properties["unexpected"] = map[string]any{"type": "string"}
	changed, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(schemaPath, append(changed, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	output, stderr, exitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "--test", "tests/nodes/start.test.ts")
	if exitCode == 0 {
		t.Fatalf("expected the generated trigger test to catch the drifted schema, got exit 0:\n%s", output)
	}
	if !strings.Contains(output+stderr, "unexpected") {
		t.Fatalf("expected the failure to name the drifted field, got:\n%s\n%s", output, stderr)
	}
}

// asStringList converts a decoded JSON string array.
func asStringList(value any) []string {
	items := []string{}
	for _, item := range value.([]any) {
		items = append(items, item.(string))
	}
	return items
}

// TestGeneratedTriggerTestRefusesADriftedTriggerValue proves the generated trigger test checks pattern and format
// rules of the published schema, not just field names.
func TestGeneratedTriggerTestRefusesADriftedTriggerValue(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := t.TempDir()
	store := storage.NewLocalFileStore(projectFolder)
	spec := oldSpecWithTarget(newAllKindsCompileSpec(), intakemodels.FrameworkTypeScript)
	if _, err := newRealTypeScriptTargetForTest(t).Compile(spec, testutil.NewJobSearchIntent(), store); err != nil {
		t.Fatalf("could not render the trigger project: %v", err)
	}
	if _, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, store); err != nil {
		t.Fatalf("could not generate the trigger test: %v", err)
	}
	nodePath := filepath.Join(projectFolder, "src", "nodes", "start", "node.ts")
	nodeText, readError := os.ReadFile(nodePath)
	if readError != nil {
		t.Fatal(readError)
	}
	mutated := strings.Replace(string(nodeText),
		"return runTriggerNode(definition, context, inputs);",
		"const value = (await runTriggerNode(definition, context, inputs)) as Record<string, unknown>;\n  return { ...value, run_id: \"not-a-run-id\", run_date: \"2026-02-30\" };", 1)
	if mutated == string(nodeText) {
		t.Fatal("could not find the trigger node run line to mutate")
	}
	if err := os.WriteFile(nodePath, []byte(mutated), 0o644); err != nil {
		t.Fatal(err)
	}

	output, stderr, exitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "--test", "tests/nodes/start.test.ts")
	if exitCode == 0 {
		t.Fatalf("expected the generated trigger test to catch malformed run_id and run_date, got exit 0:\n%s", output)
	}
	if !strings.Contains(output+stderr, "run_id") || !strings.Contains(output+stderr, "run_date") {
		t.Fatalf("expected the failure to name run_id and run_date, got:\n%s\n%s", output, stderr)
	}
}
