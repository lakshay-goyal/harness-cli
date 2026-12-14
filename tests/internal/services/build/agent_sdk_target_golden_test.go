package build_test

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/storage"
)

// agentSDKGoldenFolder is where the agent-sdk golden projects live (D18).
const agentSDKGoldenFolder = "testdata/golden/agentsdk"

// agentSDKGoldenUpdateRequested reads the -update flag of the TypeScript golden test. It never defines a second
// flag, because a flag defined twice panics (D18). A test binary without that flag simply does not update.
func agentSDKGoldenUpdateRequested() bool {
	updateFlag := flag.Lookup("update")
	if updateFlag == nil {
		return false
	}
	return updateFlag.Value.String() == "true"
}

// agentSDKGoldenCompare checks every output against the golden folder of the case and files.txt against Files.
// With -update it rewrites the folder instead.
func agentSDKGoldenCompare(t *testing.T, caseName string, result buildmodels.CompileResult, outputStore storage.FileStore) {
	t.Helper()

	goldenFolder := filepath.Join(agentSDKGoldenFolder, caseName)
	fileList := strings.Join(result.Files, "\n") + "\n"
	if agentSDKGoldenUpdateRequested() {
		agentSDKGoldenRewrite(t, goldenFolder, fileList, result, outputStore)
		return
	}
	goldenList, err := os.ReadFile(filepath.Join(goldenFolder, "files.txt"))
	if err != nil {
		t.Fatalf("golden %s is missing (run go test ./internal/services/ -run AgentSDKTargetMatchesGolden -update): %v", caseName, err)
	}
	if string(goldenList) != fileList {
		t.Errorf("files.txt differs from the result's Files:\nwant:\n%s\ngot:\n%s", goldenList, fileList)
	}
	for _, outputPath := range result.Files {
		expected, readError := os.ReadFile(filepath.Join(goldenFolder, filepath.FromSlash(outputPath)))
		if readError != nil {
			t.Errorf("golden copy of %s is missing: %v", outputPath, readError)
			continue
		}
		if actual := typeScriptTargetReadFile(t, outputStore, outputPath); actual != string(expected) {
			t.Errorf("%s differs from its golden copy:\nwant:\n%s\ngot:\n%s", outputPath, expected, actual)
		}
	}
}

// agentSDKGoldenRewrite replaces the golden folder with the current outputs and files.txt.
func agentSDKGoldenRewrite(t *testing.T, goldenFolder string, fileList string, result buildmodels.CompileResult, outputStore storage.FileStore) {
	t.Helper()

	if err := os.RemoveAll(goldenFolder); err != nil {
		t.Fatalf("could not clear %s: %v", goldenFolder, err)
	}
	goldenFiles := map[string]string{"files.txt": fileList}
	for _, outputPath := range result.Files {
		goldenFiles[outputPath] = typeScriptTargetReadFile(t, outputStore, outputPath)
	}
	for goldenName, content := range goldenFiles {
		goldenPath := filepath.Join(goldenFolder, filepath.FromSlash(goldenName))
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatalf("could not create the folder of %s: %v", goldenPath, err)
		}
		if err := os.WriteFile(goldenPath, []byte(content), 0o644); err != nil {
			t.Fatalf("could not write %s: %v", goldenPath, err)
		}
	}
}

// agentSDKExpectedPackageJSON is package.json of S58 §4.5 for a spec id.
func agentSDKExpectedPackageJSON(specIdentifier string) string {
	return `{
  "name": "` + specIdentifier + `",
  "version": "0.0.0",
  "private": true,
  "type": "module",
  "engines": { "node": ">=22.18.0" },
  "scripts": {
    "check": "node src/main.ts --check",
    "start": "node src/main.ts --run-once"
  },
  "dependencies": {
    "@anthropic-ai/claude-agent-sdk": "0.3.332",
    "@anthropic-ai/sdk": "1.14.0",
    "@modelcontextprotocol/sdk": "1.32.2",
    "zod": "4.6.7"
  },
  "forge": { "schema_version": 1, "target": "agent-sdk", "spec_hash": "` + typeScriptTargetTestHash + `" }
}
`
}

// T13 (R12, R16, R19, E27): the job_search_agent project equals its golden folder file for file; 16 files, 15 templated, 1 LLM.
// S58 §4.3 lists 15 templated files; T13's "13/1" in the plan is a typo (decision D??).
func TestAgentSDKTargetMatchesGoldenJobSearchAgent(t *testing.T) {
	result, outputStore := agentSDKCompileOrFail(t, newAgentSDKJobSearchSpec())

	agentSDKGoldenCompare(t, "job_search_agent", result, outputStore)

	if !reflect.DeepEqual(result.Files, agentSDKExpectedGoldenFiles) {
		t.Errorf("expected the §4.3 files %v, got %v", agentSDKExpectedGoldenFiles, result.Files)
	}
	if result.TemplatedFiles != 15 || result.LLMFiles != 1 || !reflect.DeepEqual(result.LLMOwnedFiles, []string{"prompts/find_jobs.md"}) {
		t.Errorf("expected 15 templated and 1 LLM file, got %d, %d, %v", result.TemplatedFiles, result.LLMFiles, result.LLMOwnedFiles)
	}
	if result.Target != "agent-sdk" || result.Checked || result.NodeVersion != "" || result.SpecHash != typeScriptTargetTestHash {
		t.Errorf("expected target agent-sdk, unchecked, no node version, the spec hash; got %+v", result)
	}
	if result.OutDirectory != outputStore.RootDirectory() || result.KeptFiles == nil || len(result.KeptFiles) != 0 {
		t.Errorf("expected OutDirectory %q and an empty KeptFiles, got %q and %#v", outputStore.RootDirectory(), result.OutDirectory, result.KeptFiles)
	}
	if packageJSON := typeScriptTargetReadFile(t, outputStore, "package.json"); packageJSON != agentSDKExpectedPackageJSON("job-search-agent") {
		t.Errorf("package.json differs from §4.5:\n%s", packageJSON)
	}
	tsconfig := typeScriptTargetReadFile(t, outputStore, "tsconfig.json")
	for _, option := range []string{`"noEmit": true`, `"target": "esnext"`, `"module": "nodenext"`, `"strict": true`, `"rewriteRelativeImportExtensions": true`, `"erasableSyntaxOnly": true`, `"verbatimModuleSyntax": true`} {
		if !strings.Contains(tsconfig, option) {
			t.Errorf("expected %s in tsconfig.json, got:\n%s", option, tsconfig)
		}
	}
	definition := agentSDKDefinitionOf(t, outputStore)
	if definition["id"] != "find_jobs" || definition["max_turns"] != float64(13) || definition["timeout_ms"] != float64(600000) || definition["version"] != "spec-"+typeScriptTargetTestHash[:12] {
		t.Errorf("unexpected definition %v", definition)
	}
}

// T14 (R12, R16, E20): the minimal_agent project has no schema, no connectors and the stub line.
func TestAgentSDKTargetMatchesGoldenMinimalAgent(t *testing.T) {
	result, outputStore := agentSDKCompileOrFail(t, newAgentSDKMinimalSpec())

	agentSDKGoldenCompare(t, "minimal_agent", result, outputStore)

	definition := agentSDKDefinitionOf(t, outputStore)
	for _, absentKey := range []string{"output_schema", "output_schema_name", "model", "timeout_ms"} {
		if _, found := definition[absentKey]; found {
			t.Errorf("expected %s to be left out", absentKey)
		}
	}
	if connectors, ok := definition["mcp_connectors"].([]any); !ok || len(connectors) != 0 || definition["max_turns"] != float64(2) {
		t.Errorf("expected no connectors and max_turns 2, got %v", definition)
	}
	if stub := typeScriptTargetReadFile(t, outputStore, "prompts/read_notes.md"); !strings.Contains(stub, "Write the prompt for read_notes here.") {
		t.Errorf("expected the stub line, got %q", stub)
	}
	if connectorsExample := typeScriptTargetReadFile(t, outputStore, "connectors.example.json"); !strings.Contains(connectorsExample, `"schema_version": 1`) {
		t.Errorf("expected a connectors example with schema_version 1, got %q", connectorsExample)
	}
}
