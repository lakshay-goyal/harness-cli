package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Environment names the eval runner reads; the tests remove them from the inherited environment first.
const (
	llmEvalNodeFixtureVariable = "FORGE_EVAL_LLM_FIXTURE"
	llmEvalNodeAPIKeyVariable  = "ANTHROPIC_API_KEY"
	llmEvalNodeForgeDirectory  = "FORGE_DIR"
	llmEvalNodeCredentialsDir  = "FORGE_CREDENTIALS_DIR"
)

// llmEvalNodeDraftCaseJSON is a case file of draft with a full row.
const llmEvalNodeDraftCaseJSON = `{"node_id":"draft","case_id":"golden-01","inputs":{"row":{"row_id":"r7","text":"Launch day: our tracker is live","link":"https://example.com/launch","status":"queued","scheduled_for":"2026-12-01T09:00:00Z"}}}`

// llmEvalNodeFixtureJSON is an S26 fixture response list whose one answer is a valid DraftPost.
const llmEvalNodeFixtureJSON = `[{"text":"","json":{"text":"Launch day! Our tracker is live: https://example.com/launch"},"model":"fixture","stopReason":"end_turn","inputTokens":1,"outputTokens":1}]`

// llmEvalNodeOutput is one eval node output line of §4.4; pointer fields tell "absent" from "empty".
type llmEvalNodeOutput struct {
	SchemaVersion int             `json:"schema_version"`
	NodeID        string          `json:"node_id"`
	CaseID        *string         `json:"case_id"`
	Status        string          `json:"status"`
	Output        json.RawMessage `json:"output"`
	Error         *string         `json:"error"`
	InfraError    *string         `json:"infra_error"`
}

// llmEvalNodeRunResult is what one `node src/main.ts --eval-node …` run printed.
type llmEvalNodeRunResult struct {
	stdout   string
	stderr   string
	exitCode int
}

// llmEvalNodeCompile compiles a spec with the real TypeScript target into a new temporary folder.
func llmEvalNodeCompile(t *testing.T, spec *designmodels.WorkflowSpec) string {
	t.Helper()

	projectFolder := t.TempDir()
	if _, err := newRealTypeScriptTargetForTest(t).Compile(spec, testutil.NewJobSearchIntent(), storage.NewLocalFileStore(projectFolder)); err != nil {
		t.Fatalf("could not compile %s: %v", spec.ID, err)
	}
	return projectFolder
}

// llmEvalNodeWriteFile writes a file in a folder and returns its absolute path.
func llmEvalNodeWriteFile(t *testing.T, folder string, name string, text string) string {
	t.Helper()

	filePath := filepath.Join(folder, name)
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		t.Fatalf("could not create the folder of %s: %v", filePath, err)
	}
	if err := os.WriteFile(filePath, []byte(text), 0o644); err != nil {
		t.Fatalf("could not write %s: %v", filePath, err)
	}
	return filePath
}

// llmEvalNodeEnvironment is Forge's environment without the eval runner's variables, plus the given ones.
func llmEvalNodeEnvironment(extraVariables ...string) []string {
	environment := []string{}
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if name == llmEvalNodeFixtureVariable || name == llmEvalNodeAPIKeyVariable || name == llmEvalNodeForgeDirectory || name == llmEvalNodeCredentialsDir {
			continue
		}
		environment = append(environment, variable)
	}
	return append(environment, extraVariables...)
}

// llmEvalNodeSavedKeyFolder returns a new folder holding a credentials.json, as forge login writes it.
func llmEvalNodeSavedKeyFolder(t *testing.T) string {
	t.Helper()

	folder := t.TempDir()
	if err := sharedrepositories.NewCredentialsRepository(storage.NewLocalFileStore(folder)).SaveCredentials(testutil.LoggedInCredentials()); err != nil {
		t.Fatalf("could not save the test key: %v", err)
	}
	return folder
}

// llmEvalNodeRun runs `node src/main.ts <arguments>` in the project folder with the environment.
func llmEvalNodeRun(t *testing.T, nodeCommand string, projectFolder string, environment []string, arguments ...string) llmEvalNodeRunResult {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), typeScriptNodeTestTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, nodeCommand, append([]string{"src/main.ts"}, arguments...)...)
	command.Dir = projectFolder
	command.Env = environment
	var standardOutput, errorOutput bytes.Buffer
	command.Stdout = &standardOutput
	command.Stderr = &errorOutput
	err := command.Run()
	result := llmEvalNodeRunResult{stdout: standardOutput.String(), stderr: errorOutput.String()}
	if err == nil {
		return result
	}
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) {
		t.Fatalf("could not run node %v: %v", arguments, err)
	}
	result.exitCode = exitError.ExitCode()
	return result
}

// llmEvalNodeRequireLine checks exit 0 and returns the last non-empty stdout line parsed as §4.4, with the
// status, node id and case id expected and the status's keys present (and the others absent).
func llmEvalNodeRequireLine(t *testing.T, result llmEvalNodeRunResult, status string, nodeID string, caseID string) llmEvalNodeOutput {
	t.Helper()

	if result.exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout:\n%s\nstderr:\n%s", result.exitCode, result.stdout, result.stderr)
	}
	lines := strings.Split(strings.TrimSpace(result.stdout), "\n")
	lastLine := strings.TrimSpace(lines[len(lines)-1])
	var output llmEvalNodeOutput
	if err := json.Unmarshal([]byte(lastLine), &output); err != nil {
		t.Fatalf("last stdout line is not JSON: %v\n%s\nstderr:\n%s", err, result.stdout, result.stderr)
	}
	if output.SchemaVersion != 1 || output.Status != status || output.NodeID != nodeID || output.CaseID == nil || *output.CaseID != caseID {
		t.Fatalf("expected schema 1, status %s, node %q, case %q, got %s\nstderr:\n%s", status, nodeID, caseID, lastLine, result.stderr)
	}
	hasOutput := len(output.Output) > 0
	hasError := output.Error != nil && strings.TrimSpace(*output.Error) != ""
	hasInfraError := output.InfraError != nil && strings.TrimSpace(*output.InfraError) != ""
	expectedKeys := map[string][3]bool{"ok": {true, false, false}, "node_error": {false, true, false}, "error_infra": {false, false, true}}[status]
	if hasOutput != expectedKeys[0] || hasError != expectedKeys[1] || hasInfraError != expectedKeys[2] {
		t.Errorf("status %s: expected output/error/infra_error %v, got %s", status, expectedKeys, lastLine)
	}
	return output
}

// llmEvalNodeShapeBody is a transform body for node shape of the all-kinds project that echoes its inputs, or
// throws a plain string when asked to.
const llmEvalNodeShapeBody = `export async function body(inputs: Record<string, unknown>): Promise<unknown> {
  if (inputs.research === "throw a string") {
    throw "boom";
  }
  return { shaped: inputs };
}
`

// llmEvalNodeAllKindsProject compiles the all-kinds spec and gives its transform node shape a real body.
func llmEvalNodeAllKindsProject(t *testing.T) string {
	t.Helper()

	projectFolder := llmEvalNodeCompile(t, newAllKindsCompileSpec())
	llmEvalNodeWriteFile(t, projectFolder, "src/nodes/shape/body.ts", llmEvalNodeShapeBody)
	return projectFolder
}

// T30 (R31; D17, D18): in a compiled x-posting project, `--eval-node` prints one §4.4 line and exits 0: ok with
// a fixture answer, node_error for a node failure, error_infra for a missing or mismatched case file, an unknown
// node, a read action without connectors (simulate mode answers writes without one, so next_post stands in for
// publish) and a missing API key; a transform node with only inputs gives ok with case_id ""; a missing --case
// exits 2.
func TestEvalRunnerInACompiledProjectReportsOkNodeErrorAndInfra(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := llmEvalNodeCompile(t, newXPostingCompileSpec())
	scratchFolder := t.TempDir()
	draftCasePath := llmEvalNodeWriteFile(t, scratchFolder, "golden-01.json", llmEvalNodeDraftCaseJSON)
	fixturePath := llmEvalNodeWriteFile(t, scratchFolder, "fixture.json", llmEvalNodeFixtureJSON)
	exhaustedFixturePath := llmEvalNodeWriteFile(t, scratchFolder, "exhausted.json", "[]")
	withFixture := llmEvalNodeEnvironment(llmEvalNodeFixtureVariable + "=" + fixturePath)

	t.Run("ok with a fixture answer", func(t *testing.T) {
		result := llmEvalNodeRun(t, nodeCommand, projectFolder, withFixture, "--eval-node", "draft", "--case", draftCasePath)

		output := llmEvalNodeRequireLine(t, result, "ok", "draft", "golden-01")
		if !llmEvalSameJSON(t, output.Output, []byte(`{"text":"Launch day! Our tracker is live: https://example.com/launch"}`)) {
			t.Errorf("expected the fixture's json as output, got %s", output.Output)
		}
	})

	t.Run("node error when the llm answer fails", func(t *testing.T) {
		environment := llmEvalNodeEnvironment(llmEvalNodeFixtureVariable + "=" + exhaustedFixturePath)

		result := llmEvalNodeRun(t, nodeCommand, projectFolder, environment, "--eval-node", "draft", "--case", draftCasePath)

		output := llmEvalNodeRequireLine(t, result, "node_error", "draft", "golden-01")
		if !strings.Contains(*output.Error, "LlmOutputError") {
			t.Errorf("expected the error to name LlmOutputError, got %q", *output.Error)
		}
	})

	infraCases := []struct {
		name           string
		nodeID         string
		caseFile       string
		environment    []string
		expectedCaseID string
		expectedText   string
	}{
		{"missing case file", "draft", filepath.Join(scratchFolder, "missing.json"), withFixture, "", ""},
		{"case for another node", "draft", llmEvalNodeWriteFile(t, scratchFolder, "other.json", `{"node_id":"publish","inputs":{"text":"hi"}}`), withFixture, "", ""},
		{"unknown node", "nope", llmEvalNodeWriteFile(t, scratchFolder, "nope.json", `{"inputs":{"row":{}}}`), withFixture, "", ""},
		{"read action without connector", "next_post", llmEvalNodeWriteFile(t, scratchFolder, "next_post.json", `{"node_id":"next_post","case_id":"edge-01","inputs":{}}`), withFixture, "edge-01", "connector_not_configured"},
		{"no fixture and no API key", "draft", draftCasePath, llmEvalNodeEnvironment(), "golden-01", "LlmConfigurationError"},
		// ADR 0008: an ANTHROPIC_API_KEY in the environment is not a key; the runner still says to run forge login.
		{"no fixture, only a shell Anthropic key", "draft", draftCasePath, llmEvalNodeEnvironment("ANTHROPIC_API_KEY=a-shell-key-0000"), "golden-01", "forge login"},
		// ADR 0008 (review F01): the key is read from FORGE_CREDENTIALS_DIR, so the run gets past the key to the SDK load.
		{"no fixture, key in FORGE_CREDENTIALS_DIR", "draft", draftCasePath, llmEvalNodeEnvironment(llmEvalNodeCredentialsDir + "=" + llmEvalNodeSavedKeyFolder(t)), "golden-01", "npm install"},
	}
	for _, testCase := range infraCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := llmEvalNodeRun(t, nodeCommand, projectFolder, testCase.environment, "--eval-node", testCase.nodeID, "--case", testCase.caseFile)

			output := llmEvalNodeRequireLine(t, result, "error_infra", testCase.nodeID, testCase.expectedCaseID)
			if !strings.Contains(*output.InfraError, testCase.expectedText) {
				t.Errorf("expected infra_error to contain %q, got %q", testCase.expectedText, *output.InfraError)
			}
		})
	}

	t.Run("missing --case", func(t *testing.T) {
		result := llmEvalNodeRun(t, nodeCommand, projectFolder, withFixture, "--eval-node", "draft")

		if result.exitCode != 2 || strings.TrimSpace(result.stderr) == "" {
			t.Errorf("expected exit 2 with usage on stderr, got %d\nstdout:\n%s\nstderr:\n%s", result.exitCode, result.stdout, result.stderr)
		}
	})

	t.Run("live state folder is never used", func(t *testing.T) {
		llmEvalNodeRun(t, nodeCommand, projectFolder, withFixture, "--eval-node", "draft", "--case", draftCasePath)

		if _, err := os.Stat(filepath.Join(projectFolder, ".forge", "idempotency.jsonl")); err == nil {
			t.Error("expected no live .forge/idempotency.jsonl after an eval run")
		}
	})

	t.Run("transform node with inputs only", func(t *testing.T) {
		allKindsFolder := llmEvalNodeAllKindsProject(t)
		casePath := llmEvalNodeWriteFile(t, scratchFolder, "shape.json", `{"inputs":{"research":"notes"}}`)

		result := llmEvalNodeRun(t, nodeCommand, allKindsFolder, withFixture, "--eval-node", "shape", "--case", casePath)

		output := llmEvalNodeRequireLine(t, result, "ok", "shape", "")
		if !llmEvalSameJSON(t, output.Output, []byte(`{"shaped":{"research":"notes"}}`)) {
			t.Errorf("expected the echoed inputs, got %s", output.Output)
		}
	})
}

// T43 (R31; edge case E39): a fixture variable naming a missing or corrupt file and an inputs value that is not
// an object are error_infra; a node that throws a plain string is node_error carrying that text.
func TestEvalRunnerReportsBadFixturesAndInputsAsInfraAndThrownStringsAsNodeErrors(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := llmEvalNodeAllKindsProject(t)
	scratchFolder := t.TempDir()
	llmCasePath := llmEvalNodeWriteFile(t, scratchFolder, "llm.json", `{"node_id":"write_text","inputs":{"rows":[]}}`)
	corruptFixturePath := llmEvalNodeWriteFile(t, scratchFolder, "corrupt.json", "{not json")
	fixturePath := llmEvalNodeWriteFile(t, scratchFolder, "fixture.json", llmEvalNodeFixtureJSON)

	infraCases := []struct {
		name        string
		nodeID      string
		casePath    string
		environment []string
	}{
		{"fixture file missing", "write_text", llmCasePath, llmEvalNodeEnvironment(llmEvalNodeFixtureVariable + "=" + filepath.Join(scratchFolder, "missing.json"))},
		{"fixture file corrupt", "write_text", llmCasePath, llmEvalNodeEnvironment(llmEvalNodeFixtureVariable + "=" + corruptFixturePath)},
		{"inputs is an array", "shape", llmEvalNodeWriteFile(t, scratchFolder, "array.json", `{"node_id":"shape","inputs":["notes"]}`), llmEvalNodeEnvironment(llmEvalNodeFixtureVariable + "=" + fixturePath)},
		{"case file not JSON", "shape", llmEvalNodeWriteFile(t, scratchFolder, "broken.json", `{"inputs":`), llmEvalNodeEnvironment(llmEvalNodeFixtureVariable + "=" + fixturePath)},
	}
	for _, testCase := range infraCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := llmEvalNodeRun(t, nodeCommand, projectFolder, testCase.environment, "--eval-node", testCase.nodeID, "--case", testCase.casePath)

			llmEvalNodeRequireLine(t, result, "error_infra", testCase.nodeID, "")
		})
	}

	t.Run("thrown string", func(t *testing.T) {
		casePath := llmEvalNodeWriteFile(t, scratchFolder, "throw.json", `{"node_id":"shape","case_id":"case-03","inputs":{"research":"throw a string"}}`)

		result := llmEvalNodeRun(t, nodeCommand, projectFolder, llmEvalNodeEnvironment(llmEvalNodeFixtureVariable+"="+fixturePath), "--eval-node", "shape", "--case", casePath)

		output := llmEvalNodeRequireLine(t, result, "node_error", "shape", "case-03")
		if !strings.Contains(*output.Error, "boom") {
			t.Errorf("expected the thrown text in error, got %q", *output.Error)
		}
	})
}
