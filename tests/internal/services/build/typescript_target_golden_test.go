package build_test

import (
	"bytes"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// typeScriptGoldenUpdate rewrites the golden files: go test ./internal/services/ -run Golden -update
var typeScriptGoldenUpdate = flag.Bool("update", false, "rewrite the TypeScript golden files")

// typeScriptGoldenFolder is where the golden projects live.
const typeScriptGoldenFolder = "testdata/golden/typescript"

// typeScriptGoldenFileList is the file in each golden folder that lists every output path.
const typeScriptGoldenFileList = "files.txt"

// typeScriptGoldenRuntimePrefix is the folder S26/S27 own; its files are not stored in goldens (D17).
const typeScriptGoldenRuntimePrefix = "src/runtime/"

// typeScriptGoldenCompile compiles a spec on the embedded templates into a fresh memory store.
func typeScriptGoldenCompile(t *testing.T, spec *designmodels.WorkflowSpec) (buildmodels.CompileResult, types.FileStore) {
	t.Helper()

	outputStore := storage.NewMemoryFileStore()
	result, err := newRealTypeScriptTargetForTest(t).Compile(spec, testutil.NewJobSearchIntent(), outputStore)
	if err != nil {
		t.Fatalf("expected %s to compile, got %v", spec.ID, err)
	}
	return result, outputStore
}

// typeScriptGoldenCompare checks every non-runtime output against the golden folder of the case, and files.txt
// against result.Files. With -update it rewrites the folder instead.
func typeScriptGoldenCompare(t *testing.T, caseName string, result buildmodels.CompileResult, outputStore types.FileStore) {
	t.Helper()

	goldenFolder := filepath.Join(typeScriptGoldenFolder, caseName)
	fileList := strings.Join(result.Files, "\n") + "\n"
	if *typeScriptGoldenUpdate {
		typeScriptGoldenRewrite(t, goldenFolder, fileList, result, outputStore)
		return
	}
	goldenList, err := os.ReadFile(filepath.Join(goldenFolder, typeScriptGoldenFileList))
	if err != nil {
		t.Fatalf("golden %s is missing (run go test ./internal/services/ -run Golden -update): %v", caseName, err)
	}
	if string(goldenList) != fileList {
		t.Errorf("files.txt differs from the result's Files:\nwant:\n%s\ngot:\n%s", goldenList, fileList)
	}
	storedPaths := []string{}
	for _, path := range result.Files {
		if strings.HasPrefix(path, typeScriptGoldenRuntimePrefix) {
			continue
		}
		storedPaths = append(storedPaths, path)
		typeScriptGoldenCompareOneFile(t, goldenFolder, path, outputStore)
	}
	if goldenPaths := typeScriptGoldenStoredPaths(t, goldenFolder); !reflect.DeepEqual(goldenPaths, storedPaths) {
		t.Errorf("golden folder %s holds %v, the compile wrote %v", goldenFolder, goldenPaths, storedPaths)
	}
}

// typeScriptGoldenCompareOneFile compares one output with its golden copy.
func typeScriptGoldenCompareOneFile(t *testing.T, goldenFolder string, path string, outputStore types.FileStore) {
	t.Helper()

	actual, err := outputStore.ReadFile(path)
	if err != nil {
		t.Fatalf("expected output %s, got %v", path, err)
	}
	expected, err := os.ReadFile(filepath.Join(goldenFolder, filepath.FromSlash(path)))
	if err != nil {
		t.Errorf("golden copy of %s is missing: %v", path, err)
		return
	}
	if !bytes.Equal(actual, expected) {
		t.Errorf("%s differs from its golden copy:\nwant:\n%s\ngot:\n%s", path, expected, actual)
	}
}

// typeScriptGoldenStoredPaths lists the files of a golden folder (without files.txt), slash-separated, in byte order.
func typeScriptGoldenStoredPaths(t *testing.T, goldenFolder string) []string {
	t.Helper()

	paths := []string{}
	walkError := filepath.WalkDir(goldenFolder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relativePath, relativeError := filepath.Rel(goldenFolder, path)
		if relativeError != nil {
			return relativeError
		}
		if relativePath != typeScriptGoldenFileList {
			paths = append(paths, filepath.ToSlash(relativePath))
		}
		return nil
	})
	if walkError != nil {
		t.Fatalf("could not list %s: %v", goldenFolder, walkError)
	}
	sort.Strings(paths)
	return paths
}

// typeScriptGoldenRewrite replaces the golden folder with the current outputs and files.txt.
func typeScriptGoldenRewrite(t *testing.T, goldenFolder string, fileList string, result buildmodels.CompileResult, outputStore types.FileStore) {
	t.Helper()

	if err := os.RemoveAll(goldenFolder); err != nil {
		t.Fatalf("could not clear %s: %v", goldenFolder, err)
	}
	goldenFiles := map[string]string{typeScriptGoldenFileList: fileList}
	for _, path := range result.Files {
		if strings.HasPrefix(path, typeScriptGoldenRuntimePrefix) {
			continue
		}
		content, err := outputStore.ReadFile(path)
		if err != nil {
			t.Fatalf("expected output %s, got %v", path, err)
		}
		goldenFiles[path] = string(content)
	}
	for path, content := range goldenFiles {
		goldenPath := filepath.Join(goldenFolder, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatalf("could not create the folder of %s: %v", goldenPath, err)
		}
		if err := os.WriteFile(goldenPath, []byte(content), 0o644); err != nil {
			t.Fatalf("could not write %s: %v", goldenPath, err)
		}
	}
}

// T18 (R07, R13, R15, R23, R25, E25): the x_posting project equals its golden folder file for file.
func TestTypeScriptTargetMatchesGoldenXPostingProject(t *testing.T) {
	result, outputStore := typeScriptGoldenCompile(t, newXPostingCompileSpec())

	typeScriptGoldenCompare(t, "x_posting", result, outputStore)

	expectedProjectFiles := []string{
		"package.json", "tsconfig.json", "connectors.example.json", "prompts/draft.md",
		"src/main.ts", "src/workflow.ts", "src/schemas.ts",
		"src/forge/node_context.ts", "src/forge/run_node.ts", "src/forge/run_workflow.ts", "src/forge/connector_errors.ts",
		"src/forge/workflow_errors.ts", "src/forge/check_project.ts", "src/forge/connectors.ts", "src/forge/simulation_adapter.ts",
		"src/nodes/next_post/node.ts", "src/nodes/draft/node.ts", "src/nodes/guard/node.ts", "src/nodes/approve/node.ts", "src/nodes/publish/node.ts",
		"src/nodes/draft/body.ts", "src/nodes/guard/body.ts",
		"tests/forge/run_node.test.ts", "tests/forge/run_workflow.test.ts", "tests/forge/fixtures/workflow_fixture.ts",
		"src/runtime/retry.ts",
	}
	for _, expectedPath := range expectedProjectFiles {
		if !typeScriptGoldenContains(result.Files, expectedPath) {
			t.Errorf("expected the §4.5 output %s, got %v", expectedPath, result.Files)
		}
	}
	for _, path := range result.Files {
		if strings.HasPrefix(path, typeScriptGoldenRuntimePrefix) && strings.HasSuffix(path, ".test.ts") {
			t.Errorf("expected no runtime test files, got %s", path)
		}
	}
	typeScriptGoldenExpectPackageJSON(t, outputStore)
}

// typeScriptGoldenContains reports whether a list holds a value.
func typeScriptGoldenContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// typeScriptGoldenExpectPackageJSON checks package.json and tsconfig.json against §4.5 (R25).
func typeScriptGoldenExpectPackageJSON(t *testing.T, outputStore types.FileStore) {
	t.Helper()

	expectedPackage := `{
  "name": "x-scheduled-posts",
  "version": "0.0.0",
  "private": true,
  "type": "module",
  "engines": { "node": ">=22.18.0" },
  "scripts": {
    "check": "node src/main.ts --check",
    "start": "node src/main.ts --run-once",
    "test": "node --test \"tests/**/*.test.ts\""
  },
  "dependencies": {
    "@anthropic-ai/sdk": "1.14.0",
    "@modelcontextprotocol/client": "2.4.0"
  },
  "forge": { "schema_version": 1, "target": "typescript", "spec_hash": "` + typeScriptTargetTestHash + `" }
}
`
	if packageJSON := typeScriptTargetReadFile(t, outputStore, "package.json"); packageJSON != expectedPackage {
		t.Errorf("package.json differs from §4.5:\nwant:\n%s\ngot:\n%s", expectedPackage, packageJSON)
	}
	tsconfig := typeScriptTargetReadFile(t, outputStore, "tsconfig.json")
	for _, option := range []string{`"noEmit": true`, `"target": "esnext"`, `"module": "nodenext"`, `"strict": true`, `"rewriteRelativeImportExtensions": true`, `"erasableSyntaxOnly": true`, `"verbatimModuleSyntax": true`} {
		if !strings.Contains(tsconfig, option) {
			t.Errorf("expected %s in tsconfig.json, got:\n%s", option, tsconfig)
		}
	}
}

// T19 (R07, R13, R15): the all-kinds project equals its golden folder: 11 node files, 5 body stubs, 1 prompt stub.
func TestTypeScriptTargetMatchesGoldenAllKindsProject(t *testing.T) {
	result, outputStore := typeScriptGoldenCompile(t, newAllKindsCompileSpec())

	typeScriptGoldenCompare(t, "all_kinds", result, outputStore)

	nodeFileCount := 0
	for _, path := range result.Files {
		if strings.HasPrefix(path, "src/nodes/") && strings.HasSuffix(path, "/node.ts") {
			nodeFileCount++
		}
	}
	if nodeFileCount != 11 {
		t.Errorf("expected 11 node.ts files, got %d", nodeFileCount)
	}
	expectedOwned := []string{
		"prompts/write_text.md",
		"src/nodes/research/body.ts", "src/nodes/review/body.ts", "src/nodes/route/body.ts",
		"src/nodes/shape/body.ts", "src/nodes/write_text/body.ts",
	}
	if !reflect.DeepEqual(result.LLMOwnedFiles, expectedOwned) || result.LLMFiles != 6 {
		t.Errorf("expected 5 body stubs and 1 prompt stub %v, got %v (%d)", expectedOwned, result.LLMOwnedFiles, result.LLMFiles)
	}
}
