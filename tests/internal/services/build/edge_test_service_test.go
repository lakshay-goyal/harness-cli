package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/logger"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Test file paths and texts the edge service tests expect.
const (
	edgeNextPostToDraftPath = "tests/edges/next_post__draft.test.ts"
	edgeDraftToPublishPath  = "tests/edges/draft__publish.test.ts"
	edgePublishToRecordPath = "tests/edges/publish__record.test.ts"
	edgeFakeNodeVersion     = "v22.18.0"
	edgeSpecPathInStore     = "spec.yaml"
	edgeControlEdgeNote     = "edge approve → publish carries no data"
	edgeInfraAssertion      = "node is available"
	edgeBaseNodesAndSchemas = `version: 1
id: edge-demo
intent: .forge/intent.yaml
trigger: { type: manual }
schemas:
  NextPost:
    type: object
    required: [row]
    properties:
      row: { type: object, required: [id], properties: { id: { type: string } } }
  Draft:
    description: DRAFT_DESCRIPTION
    type: object
    required: [text]
    properties:
      text: { type: string, minLength: 1, maxLength: 280 }
      link: { type: string, format: uri }
  PostResult:
    type: object
    required: [post_id]
    properties:
      post_id: { type: string }
nodes:
  - id: next_post
    kind: action
    uses: mcp:demo/read
    effects: read
    out: { schema: NextPost }
  - id: draft
    kind: llm
    model: tier:fast
    prompt: prompts/draft.md@1
    in: { row: next_post.out.row }
    out: { schema: Draft }
  - id: approve
    kind: human
    in: { draft: trigger.payload }
  - id: publish
    kind: action
    uses: mcp:demo/post
    effects: external_write
    in: { text: draft.out.text }
    out: { schema: PostResult }
  - id: record
    kind: action
    uses: mcp:demo/update
    effects: write
    in: { post_id: publish.out.post_id }
`
)

// edgeServiceSpecYAML returns the demo spec with the given edge list lines, for example "[draft, publish]".
func edgeServiceSpecYAML(edgePairs ...string) string {
	specText := strings.Replace(edgeBaseNodesAndSchemas, "DRAFT_DESCRIPTION", "A draft post.", 1)
	if len(edgePairs) == 0 {
		return specText
	}
	specText += "edges:\n"
	for _, edgePair := range edgePairs {
		specText += "  - " + edgePair + "\n"
	}
	return specText
}

// fakeEdgeTestFileRunner is a scripted EdgeTestFileRunner: a version (or version error), a canned
// NodeResult (or error) per test file path, and hooks that run on every call.
type fakeEdgeTestFileRunner struct {
	Version           string
	VersionError      error
	ResultsByPath     map[string]verifymodels.NodeResult
	ErrorsByPath      map[string]error
	OnCheckVersion    func()
	OnRunTestFile     func(testFilePath string)
	CheckVersionCalls int
	RunPaths          []string
}

// CheckVersion counts the call and returns the scripted version or error.
func (runner *fakeEdgeTestFileRunner) CheckVersion(ctx context.Context) (string, error) {
	runner.CheckVersionCalls++
	if runner.OnCheckVersion != nil {
		runner.OnCheckVersion()
	}
	if runner.VersionError != nil {
		return "", runner.VersionError
	}
	return runner.Version, nil
}

// RunTestFile records the path and returns the scripted result, or a passing result.
func (runner *fakeEdgeTestFileRunner) RunTestFile(ctx context.Context, testFilePath string) (verifymodels.NodeResult, error) {
	runner.RunPaths = append(runner.RunPaths, testFilePath)
	if runner.OnRunTestFile != nil {
		runner.OnRunTestFile(testFilePath)
	}
	if runError, found := runner.ErrorsByPath[testFilePath]; found {
		return verifymodels.NodeResult{}, runError
	}
	if result, found := runner.ResultsByPath[testFilePath]; found {
		return result, nil
	}
	return verifymodels.NodeResult{Status: sharedmodels.CheckStatusPass}, nil
}

// edgeWriteFailingFileStore is a memory store whose WriteFile fails for one chosen path (and calls a hook first).
type edgeWriteFailingFileStore struct {
	*storage.MemoryFileStore
	FailingPath string
	OnWrite     func(path string)
}

// WriteFile fails for the chosen path and writes every other file.
func (store *edgeWriteFailingFileStore) WriteFile(relativePath string, data []byte) error {
	if store.OnWrite != nil {
		store.OnWrite(relativePath)
	}
	if relativePath == store.FailingPath {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// newEdgeFakeRunner returns a fake runner with node installed.
func newEdgeFakeRunner() *fakeEdgeTestFileRunner {
	return &fakeEdgeTestFileRunner{Version: edgeFakeNodeVersion}
}

// newEdgeServiceForTest builds the edge service on a spec held in its own memory store and a project store for the files.
func newEdgeServiceForTest(t *testing.T, specText string, runner types.EdgeTestFileRunner, projectStore types.FileStore, settings types.EdgeTestSettings) types.EdgeTestService {
	t.Helper()

	specStore := newMemoryStoreWithText(t, edgeSpecPathInStore, specText)
	if settings.SpecPath != "" {
		specStore = newMemoryStoreWithText(t, settings.SpecPath, specText)
	}
	specService := design.NewSpecService(designrepositories.NewSpecRepository(specStore), testutil.DiscardLogger())
	return build.NewEdgeTestService(specService, runner, projectStore, settings, testutil.DiscardLogger())
}

// edgeRunWithDefaults runs the edge tests of the spec text with default settings on a fresh project store.
func edgeRunWithDefaults(t *testing.T, specText string, runner *fakeEdgeTestFileRunner) (verifymodels.LayerResult, *storage.MemoryFileStore, error) {
	t.Helper()

	projectStore := storage.NewMemoryFileStore()
	service := newEdgeServiceForTest(t, specText, runner, projectStore, build.DefaultEdgeTestSettings())
	layer, err := service.RunEdgeTests(context.Background())
	return layer, projectStore, err
}

// edgeAssertStatuses checks the From/To/Status of every edge result, in order.
func edgeAssertStatuses(t *testing.T, edges []verifymodels.EdgeResult, expected []verifymodels.EdgeResult) {
	t.Helper()

	if len(edges) != len(expected) {
		t.Fatalf("expected %d edge results, got %d: %+v", len(expected), len(edges), edges)
	}
	for index := range expected {
		if edges[index].From != expected[index].From || edges[index].To != expected[index].To || edges[index].Status != expected[index].Status {
			t.Errorf("edge %d: expected %s→%s %q, got %s→%s %q", index, expected[index].From, expected[index].To, expected[index].Status, edges[index].From, edges[index].To, edges[index].Status)
		}
	}
}

// edgeAssertNoFiles checks that nothing was written under the project store.
func edgeAssertNoFiles(t *testing.T, projectStore types.FileStore) {
	t.Helper()

	for _, directory := range []string{build.EdgeTestDirectory, "tests", ""} {
		files, err := projectStore.ListFiles(directory)
		if err != nil {
			t.Fatalf("could not list %q: %v", directory, err)
		}
		if len(files) != 0 {
			t.Errorf("expected no files in %q, got %v", directory, files)
		}
	}
}

// edgeHasNote says whether the layer holds exactly that note.
func edgeHasNote(layer verifymodels.LayerResult, note string) bool {
	for _, layerNote := range layer.Notes {
		if layerNote == note {
			return true
		}
	}
	return false
}

// T34 (R13): the settings defaults and the test file path follow §4.1.
func TestEdgeTestFilePathAndDefaultSettings(t *testing.T) {
	if build.EdgeTestFilePath("draft", "publish") != "tests/edges/draft__publish.test.ts" {
		t.Errorf("unexpected path %q", build.EdgeTestFilePath("draft", "publish"))
	}
	if build.EdgeTestDirectory != "tests/edges" || build.EdgeHarnessFilePath != "tests/edges/edge_harness.ts" {
		t.Errorf("unexpected constants %q and %q", build.EdgeTestDirectory, build.EdgeHarnessFilePath)
	}
	if build.DefaultEdgeSamples != 3 || build.CurrentEdgeCaseSchemaVersion != 1 {
		t.Errorf("unexpected constants %d and %d", build.DefaultEdgeSamples, build.CurrentEdgeCaseSchemaVersion)
	}
	if build.DefaultEdgeTestSettings().SamplesPerEdge != build.DefaultEdgeSamples {
		t.Errorf("expected %d samples by default, got %d", build.DefaultEdgeSamples, build.DefaultEdgeTestSettings().SamplesPerEdge)
	}
}

// T08 (R01, R03, E01, E02): a missing spec returns S05's ErrSpecNotFound unchanged and writes nothing.
func TestRunEdgeTestsReturnsSpecErrorsAndUnknownForNoEdges(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	runner := newEdgeFakeRunner()
	specService := design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
	missingSpecService := build.NewEdgeTestService(specService, runner, projectStore, build.DefaultEdgeTestSettings(), testutil.DiscardLogger())

	layer, err := missingSpecService.RunEdgeTests(context.Background())

	var notFoundError *designerrors.ErrSpecNotFound
	if !errors.As(err, &notFoundError) {
		t.Fatalf("expected ErrSpecNotFound, got %v", err)
	}
	if layer.Status != "" || len(layer.Edges) != 0 || len(layer.Notes) != 0 {
		t.Errorf("expected an empty layer, got %+v", layer)
	}
	edgeAssertNoFiles(t, projectStore)
	if runner.CheckVersionCalls != 0 || len(runner.RunPaths) != 0 {
		t.Errorf("expected no node call, got %d and %v", runner.CheckVersionCalls, runner.RunPaths)
	}
}

// T08 (R03, E01): a spec with no edges gives unknown with one note, runs no node and writes no file.
func TestRunEdgeTestsReturnsUnknownForASpecWithNoEdges(t *testing.T) {
	runner := newEdgeFakeRunner()

	layer, projectStore, err := edgeRunWithDefaults(t, edgeServiceSpecYAML(), runner)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusUnknown || len(layer.Notes) != 1 || layer.Notes[0] != "spec has no edges" || len(layer.Edges) != 0 {
		t.Errorf("expected unknown with the note %q, got %+v", "spec has no edges", layer)
	}
	if runner.CheckVersionCalls != 0 || len(runner.RunPaths) != 0 {
		t.Errorf("expected no node call, got %d and %v", runner.CheckVersionCalls, runner.RunPaths)
	}
	edgeAssertNoFiles(t, projectStore)
}

// T24 (R01, E03): a corrupt spec file returns the spec service's own error unchanged (same text, same exit code).
func TestRunEdgeTestsReturnsACorruptSpecErrorUnchanged(t *testing.T) {
	specStore := testutil.NewMemoryStoreWithSpec(t, "broken_not_yaml.yaml", edgeSpecPathInStore)
	specService := design.NewSpecService(designrepositories.NewSpecRepository(specStore), testutil.DiscardLogger())
	_, expectedError := specService.GetSpec(edgeSpecPathInStore)
	if expectedError == nil {
		t.Fatal("expected the corrupt test data to fail in GetSpec")
	}
	projectStore := storage.NewMemoryFileStore()
	service := build.NewEdgeTestService(specService, newEdgeFakeRunner(), projectStore, build.DefaultEdgeTestSettings(), testutil.DiscardLogger())

	layer, err := service.RunEdgeTests(context.Background())

	if err == nil || err.Error() != expectedError.Error() || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeFor(expectedError) {
		t.Errorf("expected %v, got %v", expectedError, err)
	}
	if layer.Status != "" {
		t.Errorf("expected an empty layer, got %+v", layer)
	}
	edgeAssertNoFiles(t, projectStore)
}

// T41 (R01, E34 of the edge-case list): a custom spec path with a space is passed to GetSpec.
func TestRunEdgeTestsReadsTheSpecFromTheConfiguredPath(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	settings := build.DefaultEdgeTestSettings()
	settings.SpecPath = "designs/my spec.yaml"
	service := newEdgeServiceForTest(t, edgeServiceSpecYAML("[draft, publish]"), newEdgeFakeRunner(), projectStore, settings)

	layer, err := service.RunEdgeTests(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	edgeAssertStatuses(t, layer.Edges, []verifymodels.EdgeResult{{From: "draft", To: "publish", Status: sharedmodels.CheckStatusPass}})
}

// T09 (R02, R14, E02, E19, E35): three data edges and one duplicate give three files and three runs in spec order,
// the run statuses are copied, and a run failure without a node id gets the consumer's id.
func TestRunEdgeTestsWritesAndRunsOneTestPerDataEdgeInSpecOrder(t *testing.T) {
	runner := newEdgeFakeRunner()
	runner.ResultsByPath = map[string]verifymodels.NodeResult{
		edgeDraftToPublishPath: {ID: "publish", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "sample", Message: "producer draft failed on sample 1: boom"}}},
	}
	specText := edgeServiceSpecYAML("[next_post, draft]", "[draft, publish]", "[publish, record]", "[draft, publish]")

	layer, projectStore, err := edgeRunWithDefaults(t, specText, runner)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	edgeAssertStatuses(t, layer.Edges, []verifymodels.EdgeResult{
		{From: "next_post", To: "draft", Status: sharedmodels.CheckStatusPass},
		{From: "draft", To: "publish", Status: sharedmodels.CheckStatusFail},
		{From: "publish", To: "record", Status: sharedmodels.CheckStatusPass},
	})
	expectedRunPaths := []string{edgeNextPostToDraftPath, edgeDraftToPublishPath, edgePublishToRecordPath}
	if strings.Join(runner.RunPaths, ",") != strings.Join(expectedRunPaths, ",") {
		t.Errorf("expected the runs %v, got %v", expectedRunPaths, runner.RunPaths)
	}
	failures := layer.Edges[1].Failures
	if len(failures) != 1 || failures[0].NodeID != "publish" || failures[0].Message != "producer draft failed on sample 1: boom" {
		t.Errorf("expected the run failure with node id publish, got %v", failures)
	}
	harnessBytes, readError := projectStore.ReadFile(build.EdgeHarnessFilePath)
	if readError != nil || !bytes.Equal(harnessBytes, assets.EdgeHarnessTS) {
		t.Errorf("expected the embedded harness byte for byte, got %v", readError)
	}
	for _, path := range expectedRunPaths {
		if exists, _ := projectStore.FileExists(path); !exists {
			t.Errorf("expected %s to be written", path)
		}
	}
	if runner.CheckVersionCalls != 1 {
		t.Errorf("expected one CheckVersion call, got %d", runner.CheckVersionCalls)
	}
}

// T25 (R02, E05 of the edge-case list): [a,b] and [b,a] are two different edges; the reversed one is a control edge here.
func TestRunEdgeTestsKeepsReversedPairsAsDifferentEdges(t *testing.T) {
	layer, _, err := edgeRunWithDefaults(t, edgeServiceSpecYAML("[draft, publish]", "[publish, draft]"), newEdgeFakeRunner())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	edgeAssertStatuses(t, layer.Edges, []verifymodels.EdgeResult{
		{From: "draft", To: "publish", Status: sharedmodels.CheckStatusPass},
		{From: "publish", To: "draft", Status: sharedmodels.CheckStatusSkipped},
	})
}

// T10 (R10, R15, E05, E09): a control edge is skipped with a note, and a failed compatibility check is neither written nor run.
func TestRunEdgeTestsSkipsControlEdgesAndFailedCompatibility(t *testing.T) {
	specText := strings.Replace(edgeServiceSpecYAML("[approve, publish]", "[draft, publish]"), "text: draft.out.text", "text: draft.out.title", 1)
	runner := newEdgeFakeRunner()

	layer, projectStore, err := edgeRunWithDefaults(t, specText, runner)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	edgeAssertStatuses(t, layer.Edges, []verifymodels.EdgeResult{
		{From: "approve", To: "publish", Status: sharedmodels.CheckStatusSkipped},
		{From: "draft", To: "publish", Status: sharedmodels.CheckStatusFail},
	})
	if len(layer.Edges[0].Failures) != 0 {
		t.Errorf("expected no failures on the control edge, got %v", layer.Edges[0].Failures)
	}
	expectedFailure := sharedmodels.CheckFailure{Assertion: "schema compatibility", Message: `publish.text binds draft.out.title: field "title" is not in schema "Draft"`, NodeID: "publish"}
	if len(layer.Edges[1].Failures) != 1 || layer.Edges[1].Failures[0] != expectedFailure {
		t.Errorf("expected %v, got %v", expectedFailure, layer.Edges[1].Failures)
	}
	if !edgeHasNote(layer, edgeControlEdgeNote) {
		t.Errorf("expected the note %q, got %v", edgeControlEdgeNote, layer.Notes)
	}
	if layer.Status != sharedmodels.CheckStatusFail {
		t.Errorf("expected the layer to fail, got %q", layer.Status)
	}
	if len(runner.RunPaths) != 0 {
		t.Errorf("expected no run, got %v", runner.RunPaths)
	}
	if exists, _ := projectStore.FileExists(edgeDraftToPublishPath); exists {
		t.Error("expected no test file for the failed edge")
	}
}

// T10 (R15, E06): a spec with only control edges gives layer unknown, never pass.
func TestRunEdgeTestsGivesUnknownWhenEveryEdgeIsAControlEdge(t *testing.T) {
	runner := newEdgeFakeRunner()

	layer, projectStore, err := edgeRunWithDefaults(t, edgeServiceSpecYAML("[approve, publish]"), runner)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusUnknown {
		t.Errorf("expected unknown, got %q", layer.Status)
	}
	if !edgeHasNote(layer, edgeControlEdgeNote) || !edgeHasNote(layer, "tested 0 data edges") {
		t.Errorf("expected the control note and %q, got %v", "tested 0 data edges", layer.Notes)
	}
	for _, note := range layer.Notes {
		if strings.HasPrefix(note, "node ") {
			t.Errorf("expected no node note when node was never checked, got %q", note)
		}
	}
	if runner.CheckVersionCalls != 0 {
		t.Errorf("expected no CheckVersion call, got %d", runner.CheckVersionCalls)
	}
	edgeAssertNoFiles(t, projectStore)
}

// T29 (R11, R12, E23 of the edge-case list): when no edge passes compatibility, node is not checked and no harness is written.
func TestRunEdgeTestsWritesNoHarnessWhenEveryEdgeFailsCompatibility(t *testing.T) {
	specText := strings.Replace(edgeServiceSpecYAML("[draft, publish]", "[draft, draft]", "[draft, ghost]"), "text: draft.out.text", "text: draft.out.title", 1)
	runner := newEdgeFakeRunner()

	layer, projectStore, err := edgeRunWithDefaults(t, specText, runner)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	edgeAssertStatuses(t, layer.Edges, []verifymodels.EdgeResult{
		{From: "draft", To: "publish", Status: sharedmodels.CheckStatusFail},
		{From: "draft", To: "draft", Status: sharedmodels.CheckStatusFail},
		{From: "draft", To: "ghost", Status: sharedmodels.CheckStatusFail},
	})
	if layer.Status != sharedmodels.CheckStatusFail || runner.CheckVersionCalls != 0 {
		t.Errorf("expected a failed layer and no CheckVersion call, got %q and %d", layer.Status, runner.CheckVersionCalls)
	}
	edgeAssertNoFiles(t, projectStore)
}

// T11 (R11, E14): when node is missing, every testable edge is error_infra, nothing is written, nothing runs.
func TestRunEdgeTestsMarksEdgesErrorInfraWhenNodeIsMissing(t *testing.T) {
	runner := newEdgeFakeRunner()
	runner.VersionError = errors.New("node: executable file not found")

	layer, projectStore, err := edgeRunWithDefaults(t, edgeServiceSpecYAML("[next_post, draft]", "[draft, publish]"), runner)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	edgeAssertStatuses(t, layer.Edges, []verifymodels.EdgeResult{
		{From: "next_post", To: "draft", Status: sharedmodels.CheckStatusErrorInfra},
		{From: "draft", To: "publish", Status: sharedmodels.CheckStatusErrorInfra},
	})
	expectedFailure := sharedmodels.CheckFailure{Assertion: edgeInfraAssertion, Message: "node is not available: node: executable file not found", NodeID: "draft"}
	if len(layer.Edges[0].Failures) != 1 || layer.Edges[0].Failures[0] != expectedFailure {
		t.Errorf("expected %v, got %v", expectedFailure, layer.Edges[0].Failures)
	}
	if layer.Status != sharedmodels.CheckStatusErrorInfra {
		t.Errorf("expected the layer error_infra, got %q", layer.Status)
	}
	if runner.CheckVersionCalls != 1 || len(runner.RunPaths) != 0 {
		t.Errorf("expected one CheckVersion call and no run, got %d and %v", runner.CheckVersionCalls, runner.RunPaths)
	}
	edgeAssertNoFiles(t, projectStore)
}

// T12 (R12, E15): when the harness cannot be written, every testable edge is error_infra and nothing runs.
func TestRunEdgeTestsReportsErrorInfraWhenTheHarnessCannotBeWritten(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	projectStore := &edgeWriteFailingFileStore{MemoryFileStore: memoryStore, FailingPath: build.EdgeHarnessFilePath}
	runner := newEdgeFakeRunner()
	service := newEdgeServiceForTest(t, edgeServiceSpecYAML("[next_post, draft]", "[draft, publish]"), runner, projectStore, build.DefaultEdgeTestSettings())

	layer, err := service.RunEdgeTests(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedMessage := "cannot write the edge harness: " + testutil.ErrDiskFull.Error()
	for _, edge := range layer.Edges {
		if edge.Status != sharedmodels.CheckStatusErrorInfra || len(edge.Failures) != 1 || edge.Failures[0].Message != expectedMessage {
			t.Errorf("expected error_infra with %q, got %+v", expectedMessage, edge)
		}
	}
	if len(runner.RunPaths) != 0 {
		t.Errorf("expected no run, got %v", runner.RunPaths)
	}
}

// T12 (R13, E16): when one edge file cannot be written, only that edge is error_infra and the others run.
func TestRunEdgeTestsReportsErrorInfraWhenOneEdgeFileCannotBeWritten(t *testing.T) {
	projectStore := &edgeWriteFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore(), FailingPath: edgeDraftToPublishPath}
	runner := newEdgeFakeRunner()
	service := newEdgeServiceForTest(t, edgeServiceSpecYAML("[next_post, draft]", "[draft, publish]", "[publish, record]"), runner, projectStore, build.DefaultEdgeTestSettings())

	layer, err := service.RunEdgeTests(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	edgeAssertStatuses(t, layer.Edges, []verifymodels.EdgeResult{
		{From: "next_post", To: "draft", Status: sharedmodels.CheckStatusPass},
		{From: "draft", To: "publish", Status: sharedmodels.CheckStatusErrorInfra},
		{From: "publish", To: "record", Status: sharedmodels.CheckStatusPass},
	})
	expectedMessage := "cannot write " + edgeDraftToPublishPath + ": " + testutil.ErrDiskFull.Error()
	if len(layer.Edges[1].Failures) != 1 || layer.Edges[1].Failures[0].Message != expectedMessage || layer.Edges[1].Failures[0].NodeID != "publish" {
		t.Errorf("expected the failure %q, got %v", expectedMessage, layer.Edges[1].Failures)
	}
	if strings.Join(runner.RunPaths, ",") != edgeNextPostToDraftPath+","+edgePublishToRecordPath {
		t.Errorf("expected the other two edges to run, got %v", runner.RunPaths)
	}
}

// edgeCaseJSONForTest is the shape of the edge case JSON inside a generated test file (§4.3).
type edgeCaseJSONForTest struct {
	SchemaVersion int                                      `json:"schema_version"`
	From          string                                   `json:"from"`
	To            string                                   `json:"to"`
	Samples       int                                      `json:"samples"`
	Nodes         map[string]edgeNodeJSONForTest           `json:"nodes"`
	Schemas       map[string]designmodels.JSONSchemaSubset `json:"schemas"`
}

// edgeNodeJSONForTest is one node of the edge case JSON.
type edgeNodeJSONForTest struct {
	Kind      string               `json:"kind"`
	OutSchema string               `json:"out_schema"`
	Inputs    []edgeBindingForTest `json:"inputs"`
}

// edgeBindingForTest is one binding of the edge case JSON.
type edgeBindingForTest struct {
	Input    string   `json:"input"`
	Producer string   `json:"producer"`
	Path     []string `json:"path"`
}

// edgeSplitTemplate returns the template text before and after the marker.
func edgeSplitTemplate(t *testing.T) (string, string) {
	t.Helper()

	parts := strings.Split(string(assets.EdgeTestTemplate), assets.EdgeCaseMarker)
	if len(parts) != 2 {
		t.Fatalf("expected the template to hold the marker once, got %d parts", len(parts))
	}
	return parts[0], parts[1]
}

// edgeReadCase reads a generated test file, checks that it is the template around one JSON literal, and decodes the literal.
func edgeReadCase(t *testing.T, projectStore types.FileStore, path string) (string, edgeCaseJSONForTest) {
	t.Helper()

	fileBytes, err := projectStore.ReadFile(path)
	if err != nil {
		t.Fatalf("could not read %s: %v", path, err)
	}
	fileText := string(fileBytes)
	prefix, suffix := edgeSplitTemplate(t)
	if !strings.HasPrefix(fileText, prefix) || !strings.HasSuffix(fileText, suffix) {
		t.Fatalf("expected %s to be the template around the JSON, got %q", path, fileText)
	}
	jsonText := strings.TrimSuffix(strings.TrimPrefix(fileText, prefix), suffix)
	var edgeCase edgeCaseJSONForTest
	decoder := json.NewDecoder(strings.NewReader(jsonText))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&edgeCase); err != nil {
		t.Fatalf("could not decode the JSON of %s: %v\n%s", path, err, jsonText)
	}
	return fileText, edgeCase
}

// T13 (R13, R22): the test file holds the edge case JSON of §4.3: nodes and schemas subsets, inputs sorted by input name.
func TestEdgeTestFileHoldsTheEdgeCaseAsEscapedJSON(t *testing.T) {
	specText := strings.Replace(edgeServiceSpecYAML("[draft, publish]"), "in: { text: draft.out.text }", "in: { text: draft.out.text, link: draft.out.link }", 1)

	_, projectStore, err := edgeRunWithDefaults(t, specText, newEdgeFakeRunner())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	_, edgeCase := edgeReadCase(t, projectStore, edgeDraftToPublishPath)
	if edgeCase.SchemaVersion != 1 || edgeCase.From != "draft" || edgeCase.To != "publish" || edgeCase.Samples != 3 {
		t.Errorf("unexpected header %+v", edgeCase)
	}
	if len(edgeCase.Nodes) != 3 {
		t.Fatalf("expected the nodes draft, next_post and publish, got %v", edgeCase.Nodes)
	}
	if edgeCase.Nodes["draft"].Kind != "llm" || edgeCase.Nodes["draft"].OutSchema != "Draft" {
		t.Errorf("unexpected draft node %+v", edgeCase.Nodes["draft"])
	}
	publishInputs := edgeCase.Nodes["publish"].Inputs
	if len(publishInputs) != 2 || publishInputs[0].Input != "link" || publishInputs[1].Input != "text" || publishInputs[1].Producer != "draft" || publishInputs[1].Path[0] != "text" {
		t.Errorf("expected the publish inputs sorted by name, got %+v", publishInputs)
	}
	if len(edgeCase.Schemas) != 3 || edgeCase.Schemas["Draft"].Type != "object" || edgeCase.Schemas["PostResult"].Type != "object" || edgeCase.Schemas["NextPost"].Type != "object" {
		t.Errorf("expected the schemas Draft, PostResult and NextPost, got %v", edgeCase.Schemas)
	}
	if _, found := edgeCase.Nodes["approve"]; found {
		t.Error("expected unrelated nodes to be left out")
	}
}

// T13 (R13, R22, E17, E28): hostile and non-ASCII schema text is JSON-escaped and decodes back unchanged.
func TestEdgeTestFileEscapesHostileAndUnicodeSchemaText(t *testing.T) {
	hostileDescription := "</script> */ \u2028 \u2029 <b>&</b> 😀 שלום \U0001D11E"
	yamlDescription := `"</script> */ \u2028 \u2029 <b>&</b> 😀 שלום \U0001D11E"`
	specText := strings.Replace(edgeServiceSpecYAML("[draft, publish]"), "description: A draft post.", "description: "+yamlDescription, 1)

	_, projectStore, err := edgeRunWithDefaults(t, specText, newEdgeFakeRunner())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	fileText, edgeCase := edgeReadCase(t, projectStore, edgeDraftToPublishPath)
	if edgeCase.Schemas["Draft"].Description != hostileDescription {
		t.Errorf("expected the description to decode back unchanged, got %q", edgeCase.Schemas["Draft"].Description)
	}
	prefix, suffix := edgeSplitTemplate(t)
	literal := strings.TrimSuffix(strings.TrimPrefix(fileText, prefix), suffix)
	for _, forbidden := range []string{"</", "\u2028", "\u2029", "<", ">", "&"} {
		if strings.Contains(literal, forbidden) {
			t.Errorf("expected the JSON literal not to contain %q", forbidden)
		}
	}
}

// T38 (R13, E31 of the edge-case list): schema text that holds the marker does not confuse the template replacement.
func TestEdgeTestFileKeepsATextThatContainsTheMarker(t *testing.T) {
	markerDescription := "before " + assets.EdgeCaseMarker + " after"
	specText := strings.Replace(edgeServiceSpecYAML("[draft, publish]"), "description: A draft post.", `description: "`+markerDescription+`"`, 1)

	_, projectStore, err := edgeRunWithDefaults(t, specText, newEdgeFakeRunner())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	fileText, edgeCase := edgeReadCase(t, projectStore, edgeDraftToPublishPath)
	if edgeCase.Schemas["Draft"].Description != markerDescription {
		t.Errorf("expected the description to survive, got %q", edgeCase.Schemas["Draft"].Description)
	}
	if strings.Count(fileText, assets.EdgeCaseMarker) != 1 {
		t.Errorf("expected only the marker inside the description to remain, got %d", strings.Count(fileText, assets.EdgeCaseMarker))
	}
}

// T37 (R13, E30 and E15 of the edge-case list): empty lists are emitted as [], never null, and inputs that are
// not "<node>.out" bindings are left out of the JSON.
func TestEdgeTestFileEmitsEmptyListsAndOnlyBindingInputs(t *testing.T) {
	_, projectStore, err := edgeRunWithDefaults(t, edgeServiceSpecYAML("[next_post, draft]", "[publish, record]"), newEdgeFakeRunner())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	fileText, _ := edgeReadCase(t, projectStore, edgeNextPostToDraftPath)
	prefix, suffix := edgeSplitTemplate(t)
	var rawCase map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(fileText, prefix), suffix)), &rawCase); err != nil {
		t.Fatalf("could not decode the JSON: %v", err)
	}

	nodes := rawCase["nodes"].(map[string]any)
	nextPostInputs, isList := nodes["next_post"].(map[string]any)["inputs"].([]any)
	if !isList || len(nextPostInputs) != 0 {
		t.Errorf("expected next_post inputs to be [], got %v", nodes["next_post"])
	}
	draftInputs := nodes["draft"].(map[string]any)["inputs"].([]any)
	if len(draftInputs) != 1 {
		t.Fatalf("expected one draft input, got %v", draftInputs)
	}

	wholeOutputSpec := strings.Replace(edgeServiceSpecYAML("[publish, record]"), "in: { post_id: publish.out.post_id }", "in: { everything: publish.out, literal: hello }", 1)
	_, wholeOutputStore, err := edgeRunWithDefaults(t, wholeOutputSpec, newEdgeFakeRunner())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	_, wholeOutputCase := edgeReadCase(t, wholeOutputStore, edgePublishToRecordPath)
	recordInputs := wholeOutputCase.Nodes["record"].Inputs
	if len(recordInputs) != 1 || recordInputs[0].Input != "everything" || recordInputs[0].Path == nil || len(recordInputs[0].Path) != 0 {
		t.Errorf("expected one binding with path [] and no literal, got %+v", recordInputs)
	}
}

// T39 (R21, E25, E32): running the same edge twice gives equal results and byte-identical files.
func TestRunEdgeTestsGivesTheSameResultsAndFilesOnEveryRun(t *testing.T) {
	specText := edgeServiceSpecYAML("[next_post, draft]", "[draft, publish]")

	firstLayer, firstStore, firstError := edgeRunWithDefaults(t, specText, newEdgeFakeRunner())
	secondLayer, secondStore, secondError := edgeRunWithDefaults(t, specText, newEdgeFakeRunner())

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	firstJSON := requireMarshalJSON(t, firstLayer)
	secondJSON := requireMarshalJSON(t, secondLayer)
	if !bytes.Equal(firstJSON, secondJSON) {
		t.Errorf("expected equal layers, got %s and %s", firstJSON, secondJSON)
	}
	for _, path := range []string{build.EdgeHarnessFilePath, edgeNextPostToDraftPath, edgeDraftToPublishPath} {
		firstBytes, _ := firstStore.ReadFile(path)
		secondBytes, _ := secondStore.ReadFile(path)
		if len(firstBytes) == 0 || !bytes.Equal(firstBytes, secondBytes) {
			t.Errorf("expected %s to be identical on both runs", path)
		}
	}
}

// T40 (§4.1, E33): SamplesPerEdge below 1 means 3; any other value is used as given.
func TestRunEdgeTestsUsesTheConfiguredNumberOfSamples(t *testing.T) {
	testCases := []struct {
		name            string
		samplesPerEdge  int
		expectedSamples int
	}{
		{"zero", 0, 3},
		{"negative", -4, 3},
		{"one", 1, 1},
		{"five", 5, 5},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projectStore := storage.NewMemoryFileStore()
			settings := build.DefaultEdgeTestSettings()
			settings.SamplesPerEdge = testCase.samplesPerEdge
			service := newEdgeServiceForTest(t, edgeServiceSpecYAML("[draft, publish]"), newEdgeFakeRunner(), projectStore, settings)

			if _, err := service.RunEdgeTests(context.Background()); err != nil {
				t.Fatalf("expected no error, got %v", err)
			}

			_, edgeCase := edgeReadCase(t, projectStore, edgeDraftToPublishPath)
			if edgeCase.Samples != testCase.expectedSamples {
				t.Errorf("expected %d samples, got %d", testCase.expectedSamples, edgeCase.Samples)
			}
		})
	}
}

// T14 (R14, R15): edge and layer statuses combine the compatibility status with the run status; notes list node and edge count.
func TestRunEdgeTestsCombinesEdgeAndLayerStatuses(t *testing.T) {
	warnSpec := strings.Replace(edgeServiceSpecYAML("[draft, publish]", "[publish, record]"), "in: { text: draft.out.text }", "in: { link: draft.out.link }", 1)
	passSpec := edgeServiceSpecYAML("[draft, publish]", "[publish, record]")
	testCases := []struct {
		name                 string
		specText             string
		firstRunStatus       sharedmodels.CheckStatus
		secondRunStatus      sharedmodels.CheckStatus
		expectedEdgeStatuses []sharedmodels.CheckStatus
		expectedLayerStatus  sharedmodels.CheckStatus
	}{
		{"pass and pass", passSpec, sharedmodels.CheckStatusPass, sharedmodels.CheckStatusPass, []sharedmodels.CheckStatus{"pass", "pass"}, sharedmodels.CheckStatusPass},
		{"warn compatibility and pass run", warnSpec, sharedmodels.CheckStatusPass, sharedmodels.CheckStatusPass, []sharedmodels.CheckStatus{"warn", "pass"}, sharedmodels.CheckStatusWarn},
		{"one failed run", passSpec, sharedmodels.CheckStatusFail, sharedmodels.CheckStatusPass, []sharedmodels.CheckStatus{"fail", "pass"}, sharedmodels.CheckStatusFail},
		{"one infra run", passSpec, sharedmodels.CheckStatusPass, sharedmodels.CheckStatusErrorInfra, []sharedmodels.CheckStatus{"pass", "error_infra"}, sharedmodels.CheckStatusErrorInfra},
		{"warn run", passSpec, sharedmodels.CheckStatusWarn, sharedmodels.CheckStatusPass, []sharedmodels.CheckStatus{"warn", "pass"}, sharedmodels.CheckStatusWarn},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			runner := newEdgeFakeRunner()
			runner.ResultsByPath = map[string]verifymodels.NodeResult{
				edgeDraftToPublishPath:  {Status: testCase.firstRunStatus},
				edgePublishToRecordPath: {Status: testCase.secondRunStatus},
			}

			layer, _, err := edgeRunWithDefaults(t, testCase.specText, runner)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if layer.Status != testCase.expectedLayerStatus {
				t.Errorf("expected the layer %q, got %q", testCase.expectedLayerStatus, layer.Status)
			}
			for index, expectedStatus := range testCase.expectedEdgeStatuses {
				if layer.Edges[index].Status != expectedStatus {
					t.Errorf("edge %d: expected %q, got %q", index, expectedStatus, layer.Edges[index].Status)
				}
			}
			expectedNotes := []string{"node " + edgeFakeNodeVersion, "tested 2 data edges"}
			if strings.Join(layer.Notes, "|") != strings.Join(expectedNotes, "|") {
				t.Errorf("expected the notes %v, got %v", expectedNotes, layer.Notes)
			}
		})
	}
}

// T14 (R14): compatibility failures come first, then the run failures; the compatibility warning stays in the edge.
func TestRunEdgeTestsListsCompatibilityFailuresBeforeRunFailures(t *testing.T) {
	warnSpec := strings.Replace(edgeServiceSpecYAML("[draft, publish]"), "in: { text: draft.out.text }", "in: { link: draft.out.link }", 1)
	runner := newEdgeFakeRunner()
	runner.ResultsByPath = map[string]verifymodels.NodeResult{
		edgeDraftToPublishPath: {Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "sample 0", Message: "x"}, {Assertion: "sample 1", Message: "y", NodeID: "draft"}}},
	}

	layer, _, err := edgeRunWithDefaults(t, warnSpec, runner)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	failures := layer.Edges[0].Failures
	if len(failures) != 3 || failures[0].Assertion != "schema compatibility" || failures[1].Message != "x" || failures[1].NodeID != "publish" || failures[2].NodeID != "draft" {
		t.Errorf("expected the warning, then both run failures with node ids set, got %+v", failures)
	}
	if layer.Edges[0].Status != sharedmodels.CheckStatusFail {
		t.Errorf("expected fail, got %q", layer.Edges[0].Status)
	}
}

// T32 (R14, E20 of the edge-case list): unusual run statuses still give a sane edge status: skipped is ignored,
// fail without failures is still fail, pass with failures keeps its failures.
func TestRunEdgeTestsHandlesUnusualRunResults(t *testing.T) {
	runner := newEdgeFakeRunner()
	runner.ResultsByPath = map[string]verifymodels.NodeResult{
		edgeNextPostToDraftPath: {Status: sharedmodels.CheckStatusSkipped},
		edgeDraftToPublishPath:  {Status: sharedmodels.CheckStatusFail},
		edgePublishToRecordPath: {Status: sharedmodels.CheckStatusPass, Failures: []sharedmodels.CheckFailure{{Assertion: "a", Message: "kept"}}},
	}

	layer, _, err := edgeRunWithDefaults(t, edgeServiceSpecYAML("[next_post, draft]", "[draft, publish]", "[publish, record]"), runner)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	edgeAssertStatuses(t, layer.Edges, []verifymodels.EdgeResult{
		{From: "next_post", To: "draft", Status: sharedmodels.CheckStatusPass},
		{From: "draft", To: "publish", Status: sharedmodels.CheckStatusFail},
		{From: "publish", To: "record", Status: sharedmodels.CheckStatusPass},
	})
	if len(layer.Edges[1].Failures) != 0 {
		t.Errorf("expected no invented failures, got %v", layer.Edges[1].Failures)
	}
	if len(layer.Edges[2].Failures) != 1 || layer.Edges[2].Failures[0].NodeID != "record" {
		t.Errorf("expected the failure kept with node id record, got %v", layer.Edges[2].Failures)
	}
}

// T31 (R14, E19 of the edge-case list): a Go error from RunTestFile makes only that edge error_infra; the other edges still run.
func TestRunEdgeTestsTurnsARunnerErrorIntoErrorInfraForThatEdgeOnly(t *testing.T) {
	runner := newEdgeFakeRunner()
	runner.ErrorsByPath = map[string]error{edgeDraftToPublishPath: errors.New("cannot start node")}

	layer, _, err := edgeRunWithDefaults(t, edgeServiceSpecYAML("[next_post, draft]", "[draft, publish]", "[publish, record]"), runner)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	edgeAssertStatuses(t, layer.Edges, []verifymodels.EdgeResult{
		{From: "next_post", To: "draft", Status: sharedmodels.CheckStatusPass},
		{From: "draft", To: "publish", Status: sharedmodels.CheckStatusErrorInfra},
		{From: "publish", To: "record", Status: sharedmodels.CheckStatusPass},
	})
	if len(layer.Edges[1].Failures) == 0 || layer.Edges[1].Failures[0].NodeID != "publish" || !strings.Contains(layer.Edges[1].Failures[0].Message, "cannot start node") {
		t.Errorf("expected a failure naming the runner error with node id publish, got %v", layer.Edges[1].Failures)
	}
	if len(runner.RunPaths) != 3 {
		t.Errorf("expected all three edges to run, got %v", runner.RunPaths)
	}
}

// T15 (R16, E18): a context cancelled before the run returns an empty layer and the context error unchanged.
func TestRunEdgeTestsReturnsTheContextErrorWhenCancelledBeforeTheRun(t *testing.T) {
	runner := newEdgeFakeRunner()
	projectStore := storage.NewMemoryFileStore()
	service := newEdgeServiceForTest(t, edgeServiceSpecYAML("[draft, publish]"), runner, projectStore, build.DefaultEdgeTestSettings())
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()

	layer, err := service.RunEdgeTests(cancelledContext)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled unchanged, got %v", err)
	}
	if layer.Status != "" || len(layer.Edges) != 0 || len(layer.Notes) != 0 {
		t.Errorf("expected an empty layer, got %+v", layer)
	}
	if len(runner.RunPaths) != 0 {
		t.Errorf("expected no run, got %v", runner.RunPaths)
	}
}

// T15 (R16, E18): a context cancelled during the first edge stops the run: empty layer, Canceled, no second run.
func TestRunEdgeTestsReturnsTheContextErrorWhenCancelledDuringAnEdge(t *testing.T) {
	cancellableContext, cancel := context.WithCancel(context.Background())
	runner := newEdgeFakeRunner()
	runner.OnRunTestFile = func(string) { cancel() }
	service := newEdgeServiceForTest(t, edgeServiceSpecYAML("[next_post, draft]", "[draft, publish]"), runner, storage.NewMemoryFileStore(), build.DefaultEdgeTestSettings())

	layer, err := service.RunEdgeTests(cancellableContext)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled unchanged, got %v", err)
	}
	if layer.Status != "" || len(layer.Edges) != 0 || len(layer.Notes) != 0 {
		t.Errorf("expected an empty layer, got %+v", layer)
	}
	if len(runner.RunPaths) != 1 {
		t.Errorf("expected the second edge not to run, got %v", runner.RunPaths)
	}
}

// T30 (R16, E18 and E24 of the edge-case list): cancelling inside CheckVersion or inside a file write returns the
// context error, not error_infra edges.
func TestRunEdgeTestsReturnsTheContextErrorWhenCancelledInsideCheckVersionOrAFileWrite(t *testing.T) {
	t.Run("during CheckVersion", func(t *testing.T) {
		cancellableContext, cancel := context.WithCancel(context.Background())
		runner := newEdgeFakeRunner()
		runner.VersionError = context.Canceled
		runner.OnCheckVersion = cancel
		service := newEdgeServiceForTest(t, edgeServiceSpecYAML("[draft, publish]"), runner, storage.NewMemoryFileStore(), build.DefaultEdgeTestSettings())

		layer, err := service.RunEdgeTests(cancellableContext)

		if !errors.Is(err, context.Canceled) || layer.Status != "" || len(layer.Edges) != 0 {
			t.Errorf("expected Canceled and an empty layer, got %v and %+v", err, layer)
		}
	})
	t.Run("during an edge file write", func(t *testing.T) {
		cancellableContext, cancel := context.WithCancel(context.Background())
		runner := newEdgeFakeRunner()
		projectStore := &edgeWriteFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore(), FailingPath: edgeDraftToPublishPath}
		projectStore.OnWrite = func(path string) {
			if path == edgeDraftToPublishPath {
				cancel()
			}
		}
		service := newEdgeServiceForTest(t, edgeServiceSpecYAML("[draft, publish]"), runner, projectStore, build.DefaultEdgeTestSettings())

		layer, err := service.RunEdgeTests(cancellableContext)

		if !errors.Is(err, context.Canceled) || layer.Status != "" || len(layer.Edges) != 0 {
			t.Errorf("expected Canceled and an empty layer, got %v and %+v", err, layer)
		}
	})
}

// T16 (R22, R23): the log has the finished record and one warn per infra edge, and never the test output text.
func TestRunEdgeTestsLogsStatusesButNotTestOutput(t *testing.T) {
	const secretOutputText = "SECRET-NODE-OUTPUT-TEXT"
	var logOutput bytes.Buffer
	runner := newEdgeFakeRunner()
	runner.ResultsByPath = map[string]verifymodels.NodeResult{
		edgeDraftToPublishPath:  {Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "sample", Message: secretOutputText}}},
		edgePublishToRecordPath: {Status: sharedmodels.CheckStatusErrorInfra, Failures: []sharedmodels.CheckFailure{{Assertion: "sample", Message: "[forge-infra] " + secretOutputText}}},
	}
	specText := edgeServiceSpecYAML("[next_post, draft]", "[draft, publish]", "[publish, record]")
	specService := design.NewSpecService(designrepositories.NewSpecRepository(newMemoryStoreWithText(t, edgeSpecPathInStore, specText)), testutil.DiscardLogger())
	service := build.NewEdgeTestService(specService, runner, storage.NewMemoryFileStore(), build.DefaultEdgeTestSettings(), logger.NewWithWriter(&logOutput, "debug"))

	if _, err := service.RunEdgeTests(context.Background()); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	logText := logOutput.String()
	if strings.Count(logText, "l2 edge tests finished") != 1 {
		t.Errorf("expected one finished record, got:\n%s", logText)
	}
	if strings.Count(logText, "level=WARN") != 1 {
		t.Errorf("expected one warn record for the one infra edge, got:\n%s", logText)
	}
	if !strings.Contains(logText, "publish") || !strings.Contains(logText, "record") {
		t.Errorf("expected the warn record to name the edge endpoints, got:\n%s", logText)
	}
	if strings.Contains(logText, secretOutputText) {
		t.Errorf("expected the log not to hold test output, got:\n%s", logText)
	}
}

// F02: a consumer id with "/" or ".." never reaches a file path: the edge fails and nothing is written or run.
func TestRunEdgeTestsFailsAnEdgeWhoseConsumerIdIsNotSafeForAFilePath(t *testing.T) {
	unsafeID := "x/../../evil"
	specText := strings.Replace(edgeServiceSpecYAML("[draft, publish]"), "  - id: record", "  - id: \""+unsafeID+"\"", 1)
	specText = strings.Replace(specText, "[draft, publish]", "[publish, \""+unsafeID+"\"]", 1)
	runner := newEdgeFakeRunner()

	layer, projectStore, err := edgeRunWithDefaults(t, specText, runner)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(layer.Edges) != 1 || layer.Edges[0].Status != sharedmodels.CheckStatusFail {
		t.Fatalf("expected one failed edge, got %+v", layer.Edges)
	}
	if !strings.Contains(layer.Edges[0].Failures[0].Message, unsafeID) {
		t.Errorf("expected the failure to name the bad id, got %q", layer.Edges[0].Failures[0].Message)
	}
	if runner.CheckVersionCalls != 0 || len(runner.RunPaths) != 0 {
		t.Errorf("expected nothing to run, got %d version calls and %v", runner.CheckVersionCalls, runner.RunPaths)
	}
	edgeAssertNoFiles(t, projectStore)
}

// F3 (slice 19 review): an n8n spec has no Node edge test files; the L2 runner never starts Node and says not checked.
func TestRunEdgeTestsForN8nSkipsNodeAndSaysNotChecked(t *testing.T) {
	specText := "target: {framework: n8n}\n" + edgeServiceSpecYAML("[next_post, draft]", "[draft, publish]")
	runner := newEdgeFakeRunner()

	layer, projectStore, err := edgeRunWithDefaults(t, specText, runner)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if runner.CheckVersionCalls != 0 || len(runner.RunPaths) != 0 {
		t.Errorf("n8n L2 must not check Node version or run Node edge tests: version %d runs %v", runner.CheckVersionCalls, runner.RunPaths)
	}
	if layer.Status == sharedmodels.CheckStatusPass {
		t.Errorf("n8n L2 must never pass when not checked: %+v", layer)
	}
	notes := strings.Join(layer.Notes, " | ")
	if !strings.Contains(notes, "not checked") || !strings.Contains(notes, "n8n") {
		t.Errorf("n8n L2 must say not checked with a reason, got notes %v", layer.Notes)
	}
	if files, _ := projectStore.ListFiles("tests/edges"); len(files) != 0 {
		t.Errorf("n8n L2 must not write Node edge test files, got %v", files)
	}
}
