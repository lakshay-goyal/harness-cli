package build_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	python "harness_cli/compile-target/python"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// pythonTargetTestStub is a small body stub template with the same data the real one uses.
const pythonTargetTestStub = "# <% .ID %> (<% .Kind %>): <% .ReturnContract %>\nraise NotImplementedError\n"

// pythonTargetTestFiles is a small python project tree: common files, one file per framework, and cache leftovers
// that must never be copied.
func pythonTargetTestFiles() fstest.MapFS {
	return fstest.MapFS{
		"python/project/common/main.py":                             {Data: []byte("print('main')\n")},
		"python/project/common/forge_runtime/__init__.py":           {Data: []byte("")},
		"python/project/common/forge_runtime/__pycache__/x.pyc":     {Data: []byte("cache")},
		"python/project/common/forge_runtime/stale.pyc":             {Data: []byte("cache")},
		"python/project/common/.DS_Store":                           {Data: []byte("finder")},
		"python/project/python/orchestrator.py":                     {Data: []byte("# python orchestrator\n")},
		"python/project/crewai/orchestrator.py":                     {Data: []byte("# crewai orchestrator\n")},
		"python/project/crewai/requirements.txt":                    {Data: []byte("crewai\n")},
		"python/project/langgraph/orchestrator.py":                  {Data: []byte("# langgraph orchestrator\n")},
		"python/project/langgraph/.pytest_cache/v/cache/lastfailed": {Data: []byte("{}")},
	}
}

// newPythonTargetForTest builds one python-family target on the small tree and the fixed hash.
func newPythonTargetForTest(t *testing.T, framework string) types.CompileTarget {
	t.Helper()

	target, err := python.NewTarget(framework, pythonTargetTestFiles(), pythonTargetTestStub, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the %s target: %v", framework, err)
	}
	return target
}

func TestPythonTargetWritesTheWorkflowFileStubsAndTheFrameworkOrchestrator(t *testing.T) {
	testCases := []struct {
		framework        string
		wantOrchestrator string
	}{
		{framework: "python", wantOrchestrator: "# python orchestrator\n"},
		{framework: "crewai", wantOrchestrator: "# crewai orchestrator\n"},
		{framework: "langgraph", wantOrchestrator: "# langgraph orchestrator\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.framework, func(t *testing.T) {
			target := newPythonTargetForTest(t, testCase.framework)
			outputStore := storage.NewMemoryFileStore()

			result, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if target.Name() != testCase.framework || result.Target != testCase.framework {
				t.Errorf("expected target %q, got name %q result %q", testCase.framework, target.Name(), result.Target)
			}
			if orchestrator := typeScriptTargetReadFile(t, outputStore, "orchestrator.py"); orchestrator != testCase.wantOrchestrator {
				t.Errorf("expected the %s orchestrator, got %q", testCase.framework, orchestrator)
			}
			if result.NodeCount != 5 || result.SpecHash != typeScriptTargetTestHash {
				t.Errorf("expected 5 nodes and the fixed hash, got %d %q", result.NodeCount, result.SpecHash)
			}
		})
	}
}

func TestPythonTargetWorkflowFileHoldsTheTypeScriptNodeDefinitionsInRunOrder(t *testing.T) {
	target := newPythonTargetForTest(t, "python")
	outputStore := storage.NewMemoryFileStore()

	_, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	var workflow struct {
		SchemaVersion int               `json:"schema_version"`
		Framework     string            `json:"framework"`
		SpecID        string            `json:"spec_id"`
		SpecHash      string            `json:"spec_hash"`
		Order         []string          `json:"order"`
		Trigger       map[string]any    `json:"trigger"`
		Schemas       map[string]any    `json:"schemas"`
		Nodes         []json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(typeScriptTargetReadFile(t, outputStore, python.WorkflowFile)), &workflow); err != nil {
		t.Fatalf("expected forge_workflow.json to be JSON, got %v", err)
	}
	if workflow.SchemaVersion != 1 || workflow.Framework != "python" || workflow.SpecID != "x-scheduled-posts" || workflow.SpecHash != typeScriptTargetTestHash {
		t.Errorf("unexpected header: %+v", workflow)
	}
	if len(workflow.Nodes) != len(workflow.Order) || len(workflow.Nodes) != 5 {
		t.Fatalf("expected one definition per ordered node, got %d nodes and order %v", len(workflow.Nodes), workflow.Order)
	}
	for index, rawNode := range workflow.Nodes {
		var node struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rawNode, &node); err != nil || node.ID != workflow.Order[index] {
			t.Errorf("node %d: expected id %q, got %q (%v)", index, workflow.Order[index], node.ID, err)
		}
	}
	if workflow.Trigger["type"] != "schedule" || len(workflow.Schemas) == 0 {
		t.Errorf("expected the trigger and schemas, got %v and %d schemas", workflow.Trigger, len(workflow.Schemas))
	}
}

func TestPythonTargetWritesBodyAndPromptStubsOnlyForBodyKinds(t *testing.T) {
	target := newPythonTargetForTest(t, "python")
	outputStore := storage.NewMemoryFileStore()

	result, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	wantLLMFiles := []string{"nodes/draft_body.py", "nodes/guard_body.py", "prompts/draft.md"}
	gotLLMFiles := []string{}
	for _, file := range result.Files {
		if strings.HasPrefix(file, "nodes/") || strings.HasPrefix(file, "prompts/") {
			gotLLMFiles = append(gotLLMFiles, file)
		}
	}
	if !reflect.DeepEqual(sortedTexts(gotLLMFiles), wantLLMFiles) {
		t.Errorf("expected stubs %v, got %v", wantLLMFiles, gotLLMFiles)
	}
	draftStub := typeScriptTargetReadFile(t, outputStore, "nodes/draft_body.py")
	if !strings.Contains(draftStub, "# draft (llm): def build_prompt(") {
		t.Errorf("expected the llm stub to name build_prompt, got %q", draftStub)
	}
	guardStub := typeScriptTargetReadFile(t, outputStore, "nodes/guard_body.py")
	if !strings.Contains(guardStub, `{"passed": bool, "failures": [str]}`) {
		t.Errorf("expected the check stub to give the check contract, got %q", guardStub)
	}
	if prompt := typeScriptTargetReadFile(t, outputStore, "prompts/draft.md"); !strings.HasPrefix(prompt, "Write one post in the brand voice.") {
		t.Errorf("expected the spec prompt as the prompt stub, got %q", prompt)
	}
}

func TestPythonTargetKeepsPortedBodiesAndSkipsCacheFiles(t *testing.T) {
	target := newPythonTargetForTest(t, "langgraph")
	outputStore := storage.NewMemoryFileStore()
	portedBody := "def body(inputs, context):\n    return {\"passed\": True, \"failures\": []}\n"
	if err := outputStore.WriteFile("nodes/guard_body.py", []byte(portedBody)); err != nil {
		t.Fatalf("could not write the ported body: %v", err)
	}

	result, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if body := typeScriptTargetReadFile(t, outputStore, "nodes/guard_body.py"); body != portedBody {
		t.Errorf("expected the ported body to be kept, got %q", body)
	}
	if !reflect.DeepEqual(result.KeptFiles, []string{"nodes/guard_body.py"}) {
		t.Errorf("expected the ported body listed as kept, got %v", result.KeptFiles)
	}
	for _, file := range result.Files {
		if strings.Contains(file, "__pycache__") || strings.HasSuffix(file, ".pyc") || strings.Contains(file, ".pytest_cache") || strings.Contains(file, ".DS_Store") {
			t.Errorf("expected no cache file or dotfile in the export, got %q", file)
		}
	}
	if typeScriptTargetReadFile(t, outputStore, "forge_runtime/__init__.py") != "" {
		t.Errorf("expected the empty __init__.py to be copied as is")
	}
}

func TestPythonTargetReturnsTheHashErrorAndWritesNothing(t *testing.T) {
	target, err := python.NewTarget("python", pythonTargetTestFiles(), pythonTargetTestStub, typeScriptTargetFailingHash)
	if err != nil {
		t.Fatalf("could not build the target: %v", err)
	}
	outputStore := newTypeScriptTargetRecordingStore()

	_, compileError := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

	if !errors.Is(compileError, errTypeScriptTargetHashError) {
		t.Errorf("expected the hash error unchanged, got %v", compileError)
	}
	if len(outputStore.writtenPaths) != 0 {
		t.Errorf("expected nothing written, got %v", outputStore.writtenPaths)
	}
}

func TestNewPythonFamilyTargetRefusesBadInput(t *testing.T) {
	testCases := []struct {
		name      string
		framework string
		stub      string
	}{
		{name: "not a python framework", framework: "n8n", stub: pythonTargetTestStub},
		{name: "framework folder missing", framework: "python", stub: "<% .Missing"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := python.NewTarget(testCase.framework, pythonTargetTestFiles(), testCase.stub, typeScriptTargetFixedHash)

			var renderingError *builderrors.ErrRenderingTemplate
			if !errors.As(err, &renderingError) {
				t.Errorf("expected ErrRenderingTemplate, got %v", err)
			}
		})
	}
}

func TestEmbeddedPythonProjectBuildsEveryPythonFamilyTarget(t *testing.T) {
	for _, framework := range []string{"python", "crewai", "langgraph"} {
		t.Run(framework, func(t *testing.T) {
			outputStore := storage.NewMemoryFileStore()
			target, err := python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
			if err != nil {
				t.Fatalf("expected the embedded files to build the %s target, got %v", framework, err)
			}

			_, compileError := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

			if compileError != nil {
				t.Fatalf("expected no error, got %v", compileError)
			}
			for _, requiredFile := range []string{"main.py", "orchestrator.py", "requirements.txt", python.WorkflowFile, "nodes/draft_body.py"} {
				exists, err := outputStore.FileExists(requiredFile)
				if err != nil || !exists {
					t.Errorf("expected %s in the %s export", requiredFile, framework)
				}
			}
		})
	}
}

// T6 (S07-050): the python export carries the same value_rules.json file as the TypeScript test kit and the helper.
func TestPythonTargetCopiesTheSharedValueRulesAndTestHelper(t *testing.T) {
	outputStore := storage.NewMemoryFileStore()
	target, err := python.NewTarget("python", assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the python target: %v", err)
	}

	if _, compileError := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore); compileError != nil {
		t.Fatalf("expected no compile error, got %v", compileError)
	}

	sharedRules := typeScriptTargetReadFile(t, outputStore, "tests/nodes/support/value_rules.json")
	embeddedRules, err := assets.NodeTestTemplateFiles.ReadFile("typescript/tests/nodes/support/tests/nodes/support/value_rules.json")
	if err != nil {
		t.Fatalf("could not read the embedded value rules: %v", err)
	}
	if sharedRules != string(embeddedRules) {
		t.Errorf("expected the python export to copy the shared value rules byte for byte")
	}
	if helper := typeScriptTargetReadFile(t, outputStore, "tests/nodes/support/node_test_kit.py"); !strings.Contains(helper, "value_rules.json") {
		t.Errorf("expected the python test helper to read value_rules.json, got %q", helper)
	}
}

// sortedTexts returns the texts in byte order without changing the input.
func sortedTexts(texts []string) []string {
	sorted := append([]string{}, texts...)
	sort.Strings(sorted)
	return sorted
}
