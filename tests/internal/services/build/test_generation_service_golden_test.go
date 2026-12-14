package build_test

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// testGenerationGoldenFolder is where the node test goldens live (spec Q03: inside the S39 Owns cell).
// The S34 -update flag (typeScriptGoldenUpdate) rewrites them too: go test ./internal/services/ -run Golden -update
const testGenerationGoldenFolder = "test_generation_service_golden"

// testGenerationGoldenFileList is the file in each golden folder that lists every returned path.
const testGenerationGoldenFileList = "files.txt"

// testGenerationSupportPrefix is the folder of the verbatim support files. They are compared with the embedded
// assets instead of being stored in the goldens a second time (like S34 D17 for the runtime).
const testGenerationSupportPrefix = "tests/nodes/support/"

// testGenerationAllKindsSpec returns a spec with one node of each generated kind (two actions: a read and an unsafe
// write) plus an llm and a branch node, in a chain, with a London schedule. It also compiles with S34.
func testGenerationAllKindsSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "all-kinds-tests",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9,13,18 * * 1-5", Timezone: "Europe/London"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Rows": {Type: "object", Required: []string{"items"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"items": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string"}},
			}},
			"Shaped": {Type: "object", Required: []string{"items", "count"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"items": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string"}},
				"count": {Type: "integer"},
			}},
			"Summary": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "fetch", Kind: designmodels.NodeKindAction, Uses: "mcp:sheets/read_rows", Effects: designmodels.NodeEffectRead, In: map[string]string{"fired": "start.out"},
				Out: designmodels.NodeOutput{Schema: "Rows"}, Retry: &designmodels.RetryPolicy{On: []string{"5xx"}, Max: 2, Backoff: designmodels.RetryBackoffExponential},
				Verify: designmodels.NodeVerify{Fixtures: []string{"rows_ok"}, Assert: []string{"out.items != null"}}},
			{ID: "shape", Kind: designmodels.NodeKindTransform, In: map[string]string{"items": "fetch.out.items"}, Out: designmodels.NodeOutput{Schema: "Shaped"},
				Verify: designmodels.NodeVerify{Fixtures: []string{"two_rows"}, Assert: []string{"out.count == 2", "ledger: at most 3 per day"}}},
			{ID: "review", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, OnFail: "stop", In: map[string]string{"shape": "shape.out"},
				Verify: designmodels.NodeVerify{Fixtures: []string{"good_one"}, Mutants: []string{"empty_items", "missing_items"}}},
			{ID: "write_text", Kind: designmodels.NodeKindLLM, Model: "tier:fast", Prompt: "Summarise the rows.", In: map[string]string{"shape": "shape.out"}, Out: designmodels.NodeOutput{Schema: "Summary"}},
			{ID: "route", Kind: designmodels.NodeKindBranch, In: map[string]string{"summary": "write_text.out"}},
			{ID: "each", Kind: designmodels.NodeKindMap, In: map[string]string{"items": "shape.out.items"}},
			{ID: "pause", Kind: designmodels.NodeKindWait, Timeout: "2h", In: map[string]string{"items": "each.out"}},
			{ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "email", Timeout: "1h"}, In: map[string]string{"summary": "write_text.out"}},
			{ID: "publish", Kind: designmodels.NodeKindAction, Uses: "mcp:x/create_post", Effects: designmodels.NodeEffectExternalWrite, In: map[string]string{"text": "write_text.out.text"},
				IdempotencyKey: "sha256(write_text.out.text)", Replay: designmodels.NodeReplayUnsafe, Timeout: "30s",
				Retry: &designmodels.RetryPolicy{On: []string{"429", "5xx"}, Max: 3, Backoff: designmodels.RetryBackoffExponential, RespectRetryAfter: true}},
			{ID: "remember", Kind: designmodels.NodeKindStore, IdempotencyKey: "sha256(run_id, shape.out)", In: map[string]string{"shape": "shape.out"}},
		},
		Edges: [][2]string{
			{"start", "fetch"}, {"fetch", "shape"}, {"shape", "review"}, {"review", "write_text"}, {"write_text", "route"},
			{"route", "each"}, {"each", "pause"}, {"pause", "approve"}, {"approve", "publish"}, {"publish", "remember"},
		},
	}
}

// testGenerationGenerate runs GenerateNodeTests with the embedded templates into a fresh memory store.
func testGenerationGenerate(t *testing.T, spec *designmodels.WorkflowSpec) ([]string, types.FileStore) {
	t.Helper()

	outputStore := storage.NewMemoryFileStore()
	paths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, outputStore)
	if err != nil {
		t.Fatalf("expected %s to generate, got %v", spec.ID, err)
	}
	return paths, outputStore
}

// testGenerationGoldenCompare checks files.txt against the returned paths, every non-support output against the
// golden folder, and every support output against the embedded asset. With -update it rewrites the folder instead.
func testGenerationGoldenCompare(t *testing.T, caseName string, paths []string, outputStore types.FileStore) {
	t.Helper()

	goldenFolder := filepath.Join(testGenerationGoldenFolder, caseName)
	fileList := strings.Join(paths, "\n") + "\n"
	if *typeScriptGoldenUpdate {
		testGenerationGoldenRewrite(t, goldenFolder, fileList, paths, outputStore)
		return
	}
	goldenList, err := os.ReadFile(filepath.Join(goldenFolder, testGenerationGoldenFileList))
	if err != nil {
		t.Fatalf("golden %s is missing (run go test ./internal/services/ -run Golden -update): %v", caseName, err)
	}
	if string(goldenList) != fileList {
		t.Errorf("files.txt differs from the returned paths:\nwant:\n%s\ngot:\n%s", goldenList, fileList)
	}
	storedPaths := []string{}
	for _, outputPath := range paths {
		if strings.HasPrefix(outputPath, testGenerationSupportPrefix) {
			testGenerationExpectSupportFileVerbatim(t, outputStore, outputPath)
			continue
		}
		storedPaths = append(storedPaths, outputPath)
		typeScriptGoldenCompareOneFile(t, goldenFolder, outputPath, outputStore)
	}
	if goldenPaths := typeScriptGoldenStoredPaths(t, goldenFolder); !reflect.DeepEqual(goldenPaths, storedPaths) {
		t.Errorf("golden folder %s holds %v, the run returned %v", goldenFolder, goldenPaths, storedPaths)
	}
}

// testGenerationExpectSupportFileVerbatim checks that one support output equals its embedded asset byte for byte.
func testGenerationExpectSupportFileVerbatim(t *testing.T, outputStore types.FileStore, outputPath string) {
	t.Helper()

	assetPath := assets.NodeTestTemplateDirectory + "/support/" + outputPath
	expected, err := fs.ReadFile(assets.NodeTestTemplateFiles, assetPath)
	if err != nil {
		t.Errorf("expected the embedded support file %s, got %v", assetPath, err)
		return
	}
	if actual := testGenerationReadFile(t, outputStore, outputPath); actual != string(expected) {
		t.Errorf("%s is not a verbatim copy of %s", outputPath, assetPath)
	}
}

// testGenerationGoldenRewrite replaces the golden folder with the current non-support outputs and files.txt.
func testGenerationGoldenRewrite(t *testing.T, goldenFolder string, fileList string, paths []string, outputStore types.FileStore) {
	t.Helper()

	if err := os.RemoveAll(goldenFolder); err != nil {
		t.Fatalf("could not clear %s: %v", goldenFolder, err)
	}
	goldenFiles := map[string]string{testGenerationGoldenFileList: fileList}
	for _, outputPath := range paths {
		if strings.HasPrefix(outputPath, testGenerationSupportPrefix) {
			continue
		}
		goldenFiles[outputPath] = testGenerationReadFile(t, outputStore, outputPath)
	}
	for outputPath, content := range goldenFiles {
		goldenPath := filepath.Join(goldenFolder, filepath.FromSlash(outputPath))
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatalf("could not create the folder of %s: %v", goldenPath, err)
		}
		if err := os.WriteFile(goldenPath, []byte(content), 0o644); err != nil {
			t.Fatalf("could not write %s: %v", goldenPath, err)
		}
	}
}

// T20 (R03, R22): the x_posting node tests equal test_generation_service_golden/x_posting/ file for file, files.txt
// equals the returned paths, the support files are verbatim copies, and a second run gives the same bytes.
func TestNodeTestsMatchGoldenXPosting(t *testing.T) {
	paths, outputStore := testGenerationGenerate(t, testGenerationXPostingSpec(t))

	testGenerationGoldenCompare(t, "x_posting", paths, outputStore)

	againPaths, againStore := testGenerationGenerate(t, testGenerationXPostingSpec(t))
	if !reflect.DeepEqual(testGenerationReadAll(t, againStore, againPaths), testGenerationReadAll(t, outputStore, paths)) {
		t.Error("expected a second run to give the same files")
	}
}

// testGenerationDescribeCalls maps each node of the all-kinds spec to the §4.3 describe call its test file ends with.
func testGenerationDescribeCalls() map[string][2]string {
	return map[string][2]string{
		"tests/nodes/start.test.ts":    {"describeTriggerNode", ", nodeModule, workflow.trigger);"},
		"tests/nodes/fetch.test.ts":    {"describeActionNode", ", nodeModule, schemas);"},
		"tests/nodes/publish.test.ts":  {"describeActionNode", ", nodeModule, schemas);"},
		"tests/nodes/shape.test.ts":    {"describeTransformNode", ", nodeModule, schemas);"},
		"tests/nodes/review.test.ts":   {"describeCheckNode", ", nodeModule);"},
		"tests/nodes/approve.test.ts":  {"describeHumanNode", ", nodeModule);"},
		"tests/nodes/remember.test.ts": {"describeStoreNode", ", nodeModule);"},
		"tests/nodes/pause.test.ts":    {"describeWaitNode", ", nodeModule);"},
		"tests/nodes/each.test.ts":     {"describeMapNode", ", nodeModule);"},
	}
}

// T21 (R02, R03, R22): the all-kinds node tests equal their golden folder; every one of the eight generated kinds has
// a test file with its §4.3 describe call and plan; llm and branch nodes get none; a trigger node means no _trigger.
func TestNodeTestsMatchGoldenAllKinds(t *testing.T) {
	paths, outputStore := testGenerationGenerate(t, testGenerationAllKindsSpec())

	testGenerationGoldenCompare(t, "all_kinds", paths, outputStore)

	for testPath, describeCall := range testGenerationDescribeCalls() {
		if !testGenerationContains(paths, testPath) {
			t.Errorf("expected %s, got %v", testPath, paths)
			continue
		}
		content := testGenerationReadFile(t, outputStore, testPath)
		plan := testGenerationPlanFromTestFile(t, content, describeCall[0], describeCall[1])
		expectedNodeID := strings.TrimSuffix(path.Base(testPath), ".test.ts")
		if plan.NodeID != expectedNodeID || !strings.HasPrefix(content, "// generated by forge (S39) from verify blocks; do not edit\n") {
			t.Errorf("%s: expected the generated header and a plan for %s, got node %q", testPath, expectedNodeID, plan.NodeID)
		}
	}
	startFile := testGenerationReadFile(t, outputStore, "tests/nodes/start.test.ts")
	if !strings.Contains(startFile, `import { workflow } from "../../src/workflow.ts";`) {
		t.Errorf("expected the trigger test to import the workflow, got\n%s", startFile)
	}
	for _, absentPath := range []string{"tests/nodes/write_text.test.ts", "tests/nodes/route.test.ts", "tests/nodes/_trigger.test.ts"} {
		if testGenerationContains(paths, absentPath) {
			t.Errorf("expected no %s, got %v", absentPath, paths)
		}
	}
	for _, stubPath := range []string{"tests/fixtures/shape/cases/two_rows.json", "tests/fixtures/review/cases/good_one.json",
		"tests/fixtures/review/mutants/empty_items.json", "tests/fixtures/review/mutants/missing_items.json"} {
		if !testGenerationContains(paths, stubPath) {
			t.Errorf("expected the stub %s, got %v", stubPath, paths)
		}
	}
	if testGenerationContains(paths, "tests/fixtures/fetch/recorded/rows_ok.json") {
		t.Errorf("expected recordings never stubbed, got %v", paths)
	}
}

// testGenerationForbiddenPatterns are the R21 rules: non-erasable TypeScript, live connector loaders and the LLM client.
func testGenerationForbiddenPatterns() map[string]*regexp.Regexp {
	return map[string]*regexp.Regexp{
		"enum":                     regexp.MustCompile(`(?m)^\s*(export\s+)?(const\s+)?enum\s`),
		"namespace":                regexp.MustCompile(`(?m)^\s*(export\s+)?(declare\s+)?namespace\s`),
		"decorator":                regexp.MustCompile(`(?m)^\s*@[A-Za-z]`),
		"parameter property":       regexp.MustCompile(`constructor\s*\([^)]*\b(private|public|protected|readonly)\s`),
		"connectors.ts":            regexp.MustCompile(`connectors\.ts`),
		"createMcpConnectorClient": regexp.MustCompile(`createMcpConnectorClient`),
		"createAnthropicLlmClient": regexp.MustCompile(`createAnthropicLlmClient`),
	}
}

// testGenerationImportPatterns find every module specifier: `... from "x"` on an import, export or closing-brace
// line, a bare `import "x"`, and a dynamic `import("x")`.
func testGenerationImportPatterns() []*regexp.Regexp {
	return []*regexp.Regexp{
		regexp.MustCompile(`(?m)^\s*(?:import|export|\})[^\n]*?\bfrom\s+["']([^"']+)["']`),
		regexp.MustCompile(`(?m)^\s*import\s+["']([^"']+)["']`),
		regexp.MustCompile(`\bimport\(\s*["']([^"']+)["']`),
	}
}

// testGenerationExpectStrippableSource fails the test when one TypeScript file breaks an R21 rule.
func testGenerationExpectStrippableSource(t *testing.T, name string, content string) {
	t.Helper()

	for rule, pattern := range testGenerationForbiddenPatterns() {
		if pattern.MatchString(content) {
			t.Errorf("%s breaks R21 (%s): %q", name, rule, pattern.FindString(content))
		}
	}
	for _, importPattern := range testGenerationImportPatterns() {
		for _, match := range importPattern.FindAllStringSubmatch(content, -1) {
			testGenerationExpectAllowedImport(t, name, match[1])
		}
	}
}

// testGenerationExpectAllowedImport fails the test unless a specifier is a node: built-in or a relative .ts file.
func testGenerationExpectAllowedImport(t *testing.T, name string, specifier string) {
	t.Helper()

	if strings.HasPrefix(specifier, "node:") {
		return
	}
	isRelative := strings.HasPrefix(specifier, "./") || strings.HasPrefix(specifier, "../")
	if !isRelative || !strings.HasSuffix(specifier, ".ts") {
		t.Errorf("%s imports %q: only node: built-ins and relative .ts files are allowed", name, specifier)
	}
}

// T22 (R21, D05, D11, E50): every generated test file of both specs and every embedded support module uses only
// strippable syntax, relative .ts or node: imports, and never names connectors.ts or a live client factory.
func TestGeneratedNodeTestsUseOnlyStrippableSyntaxAndNoLiveConnectors(t *testing.T) {
	xPostingPaths, xPostingStore := testGenerationGenerate(t, testGenerationXPostingSpec(t))
	allKindsPaths, allKindsStore := testGenerationGenerate(t, testGenerationAllKindsSpec())

	scannedFiles := 0
	for _, generated := range []struct {
		paths []string
		store types.FileStore
	}{{xPostingPaths, xPostingStore}, {allKindsPaths, allKindsStore}} {
		for _, outputPath := range generated.paths {
			if !strings.HasSuffix(outputPath, ".ts") {
				continue
			}
			testGenerationExpectStrippableSource(t, outputPath, testGenerationReadFile(t, generated.store, outputPath))
			scannedFiles++
		}
	}
	walkError := fs.WalkDir(assets.NodeTestTemplateFiles, assets.NodeTestTemplateDirectory, func(assetPath string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, readError := fs.ReadFile(assets.NodeTestTemplateFiles, assetPath)
		if readError != nil {
			return readError
		}
		testGenerationExpectStrippableSource(t, assetPath, string(content))
		scannedFiles++
		return nil
	})
	if walkError != nil {
		t.Fatalf("could not walk the embedded node test templates: %v", walkError)
	}
	if scannedFiles < 2*len(testGenerationSupportPaths()) {
		t.Errorf("expected the support modules and test files to be scanned, scanned %d", scannedFiles)
	}
}

// T43 (R03, §4.3, E18, E19): the embedded tree holds the seven support modules, one template per kind and the
// workflow trigger template, no *.test.ts and no .stub.tmpl; and a support file ending .test.ts is never copied.
func TestNodeTestTemplatesShipNoRuntimeTestsAndSkipSupportTestFiles(t *testing.T) {
	embeddedPaths := []string{}
	walkError := fs.WalkDir(assets.NodeTestTemplateFiles, assets.NodeTestTemplateDirectory, func(assetPath string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		embeddedPaths = append(embeddedPaths, strings.TrimPrefix(assetPath, assets.NodeTestTemplateDirectory+"/"))
		return nil
	})
	if walkError != nil {
		t.Fatalf("could not walk the embedded node test templates: %v", walkError)
	}
	expectedPaths := []string{"workflow_trigger/tests/nodes/_trigger.test.ts.tmpl"}
	for _, kind := range testGenerationKinds() {
		expectedPaths = append(expectedPaths, "kinds/"+kind+"/tests/nodes/NODE_ID.test.ts.tmpl")
	}
	for _, supportPath := range testGenerationSupportPaths() {
		expectedPaths = append(expectedPaths, "support/"+supportPath)
	}
	sort.Strings(expectedPaths)
	sort.Strings(embeddedPaths)
	if !reflect.DeepEqual(embeddedPaths, expectedPaths) {
		t.Errorf("expected the embedded tree\n%s\ngot\n%s", strings.Join(expectedPaths, "\n"), strings.Join(embeddedPaths, "\n"))
	}
	for _, embeddedPath := range embeddedPaths {
		if strings.HasSuffix(embeddedPath, ".test.ts") || strings.HasSuffix(embeddedPath, ".stub.tmpl") {
			t.Errorf("expected no *.test.ts or .stub.tmpl asset, got %s", embeddedPath)
		}
	}

	templateFiles := testGenerationTestTemplatesWith("support/tests/nodes/support/node_test_kit.test.ts", "// a support test\n")
	service, err := build.NewTestGenerationService(templateFiles, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("expected the templates to parse, got %v", err)
	}
	paths, generateError := service.GenerateNodeTests(testGenerationXPostingSpec(t), storage.NewMemoryFileStore())
	if generateError != nil {
		t.Fatalf("expected no error, got %v", generateError)
	}
	if testGenerationContains(paths, "tests/nodes/support/node_test_kit.test.ts") || !testGenerationContains(paths, "tests/nodes/support/node_test_kit.ts") {
		t.Errorf("expected the support module copied and its .test.ts skipped, got %v", paths)
	}
}
