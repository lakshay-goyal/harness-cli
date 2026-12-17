package build_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// pythonProductTestRunner records Python product runs and answers with a scripted result.
type pythonProductTestRunner struct {
	requests []types.NodeRunRequest
	stdout   string
}

func (runner *pythonProductTestRunner) CheckVersion(context.Context) (string, error) {
	return "Python 3.12.4", nil
}

func (runner *pythonProductTestRunner) Run(_ context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.requests = append(runner.requests, request)
	return types.NodeRunResult{ExitCode: 0, Stdout: []byte(runner.stdout)}, nil
}

// L1 Python: the L1 runner runs main.py --test-node for each node and never starts node.
func TestPythonProductL1RunsTheProductsNodeTests(t *testing.T) {
	specStore := storage.NewMemoryFileStore()
	if err := specStore.WriteFile("spec.yaml", []byte("version: 1\nid: python-product\nintent: .forge/intent.yaml\ntarget: {framework: crewai, hosting: this-computer}\ntrigger: {type: manual}\nnodes:\n  - {id: shape, kind: transform}\n  - {id: consume, kind: transform}\n")); err != nil {
		t.Fatal(err)
	}
	specService := design.NewSpecService(designrepositories.NewSpecRepository(specStore), testutil.DiscardLogger())
	projectStore := storage.NewMemoryFileStore()
	nodeRunner := &fakeL1NodeRunner{version: "v22.18.0"}
	fileRunner := build.NewNodeTestFileRunner(nodeRunner, projectStore, types.NodeTestFileRunnerSettings{})
	pythonRunner := &pythonProductTestRunner{stdout: `{"test":"ok","cases":2,"mutants":1}`}
	checker := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: "/project/exports/crewai/.venv/bin/python"}}
	service := build.NewL1RunnerServiceWithPython(specService, fileRunner, pythonRunner, checker,
		build.DefaultL1RunnerSettings(), testutil.DiscardLogger())

	layer, err := service.RunNodeTests(context.Background(), []string{"shape", "consume"})

	if err != nil || layer.Status != sharedmodels.CheckStatusPass || len(layer.Nodes) != 2 {
		t.Fatalf("layer = %+v, err = %v; want a passing Python L1 layer", layer, err)
	}
	if len(nodeRunner.runRequests) != 0 || nodeRunner.versionCalls != 0 {
		t.Errorf("node ran %d tests and checked its version %d times, want never", len(nodeRunner.runRequests), nodeRunner.versionCalls)
	}
	if len(pythonRunner.requests) != 2 {
		t.Fatalf("python ran %d times, want 2", len(pythonRunner.requests))
	}
	wantArguments := []string{"main.py", "--test-node", "shape"}
	if !reflect.DeepEqual(pythonRunner.requests[0].Arguments, wantArguments) || pythonRunner.requests[0].Program != "/project/exports/crewai/.venv/bin/python" || !strings.HasSuffix(pythonRunner.requests[0].Directory, "exports/crewai") {
		t.Errorf("first request = %+v", pythonRunner.requests[0])
	}
	if layer.Nodes[1].Metrics["cases"] != "2" || layer.Nodes[1].Metrics["mutants"] != "1" {
		t.Errorf("metrics = %v, want the Python case counts", layer.Nodes[1].Metrics)
	}
}

// L1 Python: a missing product environment is error_infra and names the reason without falling back to node.
func TestPythonProductL1ReportsAnUnreadyEnvironment(t *testing.T) {
	specStore := storage.NewMemoryFileStore()
	if err := specStore.WriteFile("spec.yaml", []byte("version: 1\nid: python-product\nintent: .forge/intent.yaml\ntarget: {framework: crewai, hosting: this-computer}\ntrigger: {type: manual}\nnodes:\n  - {id: shape, kind: transform}\n")); err != nil {
		t.Fatal(err)
	}
	specService := design.NewSpecService(designrepositories.NewSpecRepository(specStore), testutil.DiscardLogger())
	nodeRunner := &fakeL1NodeRunner{version: "v22.18.0"}
	fileRunner := build.NewNodeTestFileRunner(nodeRunner, storage.NewMemoryFileStore(), types.NodeTestFileRunnerSettings{})
	pythonRunner := &pythonProductTestRunner{}
	checker := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentNotReady, Reason: "mcp is not installed"}}
	service := build.NewL1RunnerServiceWithPython(specService, fileRunner, pythonRunner, checker,
		build.DefaultL1RunnerSettings(), testutil.DiscardLogger())

	layer, err := service.RunNodeTests(context.Background(), nil)

	if err != nil || layer.Status != sharedmodels.CheckStatusErrorInfra || len(pythonRunner.requests) != 0 || len(nodeRunner.runRequests) != 0 {
		t.Fatalf("layer = %+v, err = %v, requests = %v", layer, err, pythonRunner.requests)
	}
	if len(layer.Nodes) != 1 || !strings.Contains(layer.Nodes[0].Failures[0].Message, "mcp is not installed") {
		t.Errorf("nodes = %+v, want the not-ready reason", layer.Nodes)
	}
}

// L2 Python: the edge service writes a case and runs main.py --edge-test instead of the TypeScript harness.
func TestPythonProductL2RunsTheProductsEdgeTests(t *testing.T) {
	specStore := storage.NewMemoryFileStore()
	if err := specStore.WriteFile("spec.yaml", []byte("version: 1\nid: python-product\nintent: .forge/intent.yaml\ntarget: {framework: crewai, hosting: this-computer}\ntrigger: {type: manual}\nschemas:\n  Shape: {type: object, required: [value], properties: {value: {type: string}}}\n  Result: {type: object, required: [seen], properties: {seen: {type: string}}}\nnodes:\n  - {id: shape, kind: transform, out: {schema: Shape}}\n  - {id: consume, kind: transform, in: {value: shape.out.value}, out: {schema: Result}}\nedges:\n  - [shape, consume]\n")); err != nil {
		t.Fatal(err)
	}
	specService := design.NewSpecService(designrepositories.NewSpecRepository(specStore), testutil.DiscardLogger())
	projectStore := storage.NewMemoryFileStore()
	edgeRunner := newEdgeFakeRunner()
	pythonRunner := &pythonProductTestRunner{stdout: `{"schema_version":1,"edge":"ok","from":"shape","to":"consume","samples":3}`}
	checker := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: "/project/exports/crewai/.venv/bin/python"}}
	service := build.NewEdgeTestServiceWithPython(specService, edgeRunner, pythonRunner, checker, projectStore,
		build.DefaultEdgeTestSettings(), testutil.DiscardLogger())

	layer, err := service.RunEdgeTests(context.Background())

	if err != nil || layer.Status != sharedmodels.CheckStatusPass || len(layer.Edges) != 1 {
		t.Fatalf("layer = %+v, err = %v; want passing Python L2", layer, err)
	}
	if len(edgeRunner.RunPaths) != 0 || edgeRunner.CheckVersionCalls != 0 {
		t.Errorf("TypeScript runner ran %v and checked node %d times, want never", edgeRunner.RunPaths, edgeRunner.CheckVersionCalls)
	}
	if len(pythonRunner.requests) != 1 {
		t.Fatalf("python ran %d times, want 1", len(pythonRunner.requests))
	}
	request := pythonRunner.requests[0]
	if !reflect.DeepEqual(request.Arguments, []string{"main.py", "--edge-test", "tests/edges/shape__consume.case.json"}) {
		t.Errorf("arguments = %v", request.Arguments)
	}
	if exists, _ := projectStore.FileExists("exports/crewai/tests/edges/shape__consume.case.json"); !exists {
		t.Error("expected the edge case written inside the product")
	}
}

// F4: a converted Python product (LangGraph) keeps the TypeScript path in L1 instead of running --test-node.
func TestLangGraphConvertedProductL1TakesTheTypeScriptPath(t *testing.T) {
	specStore := storage.NewMemoryFileStore()
	if err := specStore.WriteFile("spec.yaml", []byte("version: 1\nid: langgraph-product\nintent: .forge/intent.yaml\ntarget: {framework: langgraph, hosting: this-computer}\ntrigger: {type: manual}\nnodes:\n  - {id: shape, kind: transform}\n")); err != nil {
		t.Fatal(err)
	}
	specService := design.NewSpecService(designrepositories.NewSpecRepository(specStore), testutil.DiscardLogger())
	projectStore := storage.NewMemoryFileStore()
	const testFile = "tests/nodes/shape.test.ts"
	if err := projectStore.WriteFile(testFile, []byte("// test")); err != nil {
		t.Fatal(err)
	}
	nodeRunner := &fakeL1NodeRunner{version: "v22.18.0", recordRuns: true,
		resultsByPath: map[string]types.NodeRunResult{testFile: {ExitCode: 0, Stdout: []byte(`<testsuites><testcase name="works"/></testsuites>`)}}}
	fileRunner := build.NewNodeTestFileRunner(nodeRunner, projectStore, types.NodeTestFileRunnerSettings{})
	pythonRunner := &pythonProductTestRunner{stdout: `{"test":"ok","cases":0,"mutants":0}`}
	checker := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: "/project/exports/langgraph/.venv/bin/python"}}
	service := build.NewL1RunnerServiceWithPython(specService, fileRunner, pythonRunner, checker,
		build.DefaultL1RunnerSettings(), testutil.DiscardLogger())

	layer, err := service.RunNodeTests(context.Background(), []string{"shape"})

	if err != nil || layer.Status != sharedmodels.CheckStatusPass || len(layer.Nodes) != 1 {
		t.Fatalf("layer = %+v, err = %v; want the TypeScript L1 path to pass", layer, err)
	}
	if len(pythonRunner.requests) != 0 {
		t.Errorf("python ran %v, want never for a converted LangGraph product", pythonRunner.requests)
	}
	if nodeRunner.versionCalls != 1 || len(nodeRunner.runRequests) != 1 {
		t.Errorf("node version calls = %d, runs = %d; want 1 and 1", nodeRunner.versionCalls, len(nodeRunner.runRequests))
	}
}

// F4: a converted Python product (LangGraph) keeps the TypeScript edge path in L2 instead of --edge-test.
func TestLangGraphConvertedProductL2TakesTheTypeScriptPath(t *testing.T) {
	specStore := storage.NewMemoryFileStore()
	if err := specStore.WriteFile("spec.yaml", []byte("version: 1\nid: langgraph-product\nintent: .forge/intent.yaml\ntarget: {framework: langgraph, hosting: this-computer}\ntrigger: {type: manual}\nschemas:\n  Shape: {type: object, required: [value], properties: {value: {type: string}}}\n  Result: {type: object, required: [seen], properties: {seen: {type: string}}}\nnodes:\n  - {id: shape, kind: transform, out: {schema: Shape}}\n  - {id: consume, kind: transform, in: {value: shape.out.value}, out: {schema: Result}}\nedges:\n  - [shape, consume]\n")); err != nil {
		t.Fatal(err)
	}
	specService := design.NewSpecService(designrepositories.NewSpecRepository(specStore), testutil.DiscardLogger())
	projectStore := storage.NewMemoryFileStore()
	edgeRunner := newEdgeFakeRunner()
	pythonRunner := &pythonProductTestRunner{stdout: `{"schema_version":1,"edge":"ok","from":"shape","to":"consume","samples":3}`}
	checker := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: "/project/exports/langgraph/.venv/bin/python"}}
	service := build.NewEdgeTestServiceWithPython(specService, edgeRunner, pythonRunner, checker, projectStore,
		build.DefaultEdgeTestSettings(), testutil.DiscardLogger())

	layer, err := service.RunEdgeTests(context.Background())

	if err != nil || layer.Status != sharedmodels.CheckStatusPass || len(layer.Edges) != 1 {
		t.Fatalf("layer = %+v, err = %v; want the TypeScript L2 path to pass", layer, err)
	}
	if len(pythonRunner.requests) != 0 {
		t.Errorf("python ran %v, want never for a converted LangGraph product", pythonRunner.requests)
	}
	if edgeRunner.CheckVersionCalls != 1 || len(edgeRunner.RunPaths) != 1 {
		t.Errorf("edge runner version calls = %d, runs = %v; want 1 and one run", edgeRunner.CheckVersionCalls, edgeRunner.RunPaths)
	}
}
