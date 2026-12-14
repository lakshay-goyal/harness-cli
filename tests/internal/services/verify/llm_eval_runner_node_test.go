package verify_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// waveSevenEvalRunnerConnectorFixture is a recorded google-sheets answer: one queued calendar row (S27 fixture file).
const waveSevenEvalRunnerConnectorFixture = `{"schema_version":1,"connector":"google-sheets","calls":[` +
	`{"operation":"read_rows","repeat":true,"result":{"row_id":"row-1","text":"Hello","status":"queued","scheduled_for":"2026-01-01T09:00:00Z"}}]}`

// waveSevenEvalRunnerOutput is the part of the eval runner's one output line (S40 §4.4) these tests read.
type waveSevenEvalRunnerOutput struct {
	Status     string         `json:"status"`
	Output     map[string]any `json:"output"`
	InfraError string         `json:"infra_error"`
}

// waveSevenEvalRunnerCompiledProject compiles the x-posting spec into a temp folder with the real templates and
// keeps every eval state file inside it.
func waveSevenEvalRunnerCompiledProject(t *testing.T) string {
	t.Helper()

	projectFolder := t.TempDir()
	t.Setenv("FORGE_DIR", filepath.Join(projectFolder, ".forge"))
	target := newRealTypeScriptTargetForTest(t)
	if _, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), storage.NewLocalFileStore(projectFolder)); err != nil {
		t.Fatalf("expected the x-posting spec to compile, got %v", err)
	}
	return projectFolder
}

// waveSevenEvalRunnerWriteFile writes one file under the project folder, making its folders.
func waveSevenEvalRunnerWriteFile(t *testing.T, projectFolder string, relativePath string, content string) {
	t.Helper()

	path := filepath.Join(projectFolder, filepath.FromSlash(relativePath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// waveSevenEvalRunnerRun runs `node src/main.ts --eval-node <node> --case <file>` on inputsJSON and decodes the last line.
func waveSevenEvalRunnerRun(t *testing.T, nodeCommand string, projectFolder string, nodeID string, inputsJSON string) waveSevenEvalRunnerOutput {
	t.Helper()

	caseFile := filepath.ToSlash(filepath.Join("cases", nodeID+".json"))
	waveSevenEvalRunnerWriteFile(t, projectFolder, caseFile, `{"node_id":"`+nodeID+`","case_id":"case-1","inputs":`+inputsJSON+`}`)
	standardOutput, errorOutput, exitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "src/main.ts", "--eval-node", nodeID, "--case", caseFile)
	if exitCode != 0 {
		t.Fatalf("expected the eval run of %s to exit 0, got %d\nstdout:\n%s\nstderr:\n%s", nodeID, exitCode, standardOutput, errorOutput)
	}
	lines := strings.Split(strings.TrimSpace(standardOutput), "\n")
	var output waveSevenEvalRunnerOutput
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &output); err != nil {
		t.Fatalf("the last line of the eval run of %s is not JSON: %v\nstdout:\n%s", nodeID, err, standardOutput)
	}
	return output
}

// S43 Q06 (S61 F01): an eval run answers connector reads from tests/fixtures/connector_responses.json, as S35
// simulations do, and a write node whose idempotency key names a node that did not run is simulated, not refused.
func TestEvalNodeAnswersConnectorReadsFromRecordedFixturesAndSimulatesWrites(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := waveSevenEvalRunnerCompiledProject(t)
	waveSevenEvalRunnerWriteFile(t, projectFolder, "tests/fixtures/connector_responses.json", waveSevenEvalRunnerConnectorFixture)

	readOutput := waveSevenEvalRunnerRun(t, nodeCommand, projectFolder, "next_post", `{}`)
	writeOutput := waveSevenEvalRunnerRun(t, nodeCommand, projectFolder, "publish", `{"text":"Hello","link":"https://example.com/a"}`)

	if readOutput.Status != "ok" || readOutput.Output["row_id"] != "row-1" {
		t.Errorf("expected next_post to read the recorded row, got %+v", readOutput)
	}
	if writeOutput.Status != "ok" || !isJSONTrue(writeOutput.Output["simulated"]) {
		t.Errorf("expected publish to be simulated, got %+v", writeOutput)
	}
}

// S40 R31 kept: without recorded connector answers an eval run still has no connector, so a read is error_infra.
func TestEvalNodeWithoutConnectorFixturesReportsConnectorNotConfigured(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := waveSevenEvalRunnerCompiledProject(t)

	readOutput := waveSevenEvalRunnerRun(t, nodeCommand, projectFolder, "next_post", `{}`)

	if readOutput.Status != "error_infra" || !strings.Contains(readOutput.InfraError, "connector_not_configured") {
		t.Errorf("expected error_infra with connector_not_configured, got %+v", readOutput)
	}
}
