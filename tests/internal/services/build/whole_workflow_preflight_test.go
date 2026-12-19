package build_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// preflightSampleCase is the proof case a captured whole-workflow sample run received.
type preflightSampleCase struct {
	SampleStubs bool           `json:"sample_stubs"`
	StubNodes   []string       `json:"stub_nodes"`
	StubOutputs map[string]any `json:"stub_outputs"`
	Answers     map[string]any `json:"answers"`
}

// readPreflightCase reads the case JSON path from the run request.
func readPreflightCase(t *testing.T, request types.NodeRunRequest) (string, preflightSampleCase) {
	t.Helper()
	if len(request.Arguments) == 0 {
		t.Fatalf("expected arguments, got %+v", request)
	}
	path := request.Arguments[len(request.Arguments)-1]
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("could not read the proof case %s: %v", path, err)
	}
	var parsed preflightSampleCase
	if err := json.Unmarshal(content, &parsed); err != nil {
		t.Fatalf("proof case is not JSON: %v", err)
	}
	return path, parsed
}

// T1: preflight creates example data from schemas and block example_out, runs before the builder, and a failure
// names the step without calling the builder or recording the gate.
func TestPreflightUsesSchemaAndBlockExamplesAndFailsBeforeBuilder(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "news", Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Shape": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"title": {Type: "string"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "fetch_news", Kind: designmodels.NodeKindAction, Block: "feed.read", Settings: map[string]any{"url": "https://example.com/feed.xml"}},
			{ID: "shape", Kind: designmodels.NodeKindTransform, In: map[string]string{"items": "fetch_news.out.items"}, Out: designmodels.NodeOutput{Schema: "Shape"}},
		},
		Edges: [][2]string{{"start", "fetch_news"}, {"fetch_news", "shape"}},
	}
	fixture := newBuildServiceFixture(t, spec)
	captured := map[string]preflightSampleCase{}
	fixture.nodeRunner.onRun = func(request types.NodeRunRequest) {
		path, parsed := readPreflightCase(t, request)
		stage := "preflight"
		if marker := strings.Index(path, "case-"); marker >= 0 {
			stage = strings.TrimSuffix(strings.TrimPrefix(path[marker:], "case-"), ".json")
		}
		captured[stage] = parsed
	}
	if _, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, nil)); err != nil {
		t.Fatalf("expected the build to pass, got %v", err)
	}
	preflight, found := captured["preflight"]
	if !found || !preflight.SampleStubs || len(preflight.StubNodes) != len(spec.Nodes) {
		t.Fatalf("expected a preflight run with every node stubbed, got %+v", preflight)
	}
	fetchOutput, isObject := preflight.StubOutputs["fetch_news"].(map[string]any)
	if !isObject {
		t.Fatalf("expected the feed.read example output, got %#v", preflight.StubOutputs["fetch_news"])
	}
	items, isList := fetchOutput["items"].([]any)
	if !isList || len(items) != 1 {
		t.Fatalf("expected the block example_out items, got %#v", fetchOutput)
	}
	item, _ := items[0].(map[string]any)
	if item["title"] != "Example" || item["link"] != "https://example.com/a" {
		t.Errorf("expected the feed.read example_out, got %#v", item)
	}
	shapeOutput, _ := preflight.StubOutputs["shape"].(map[string]any)
	if shapeOutput["title"] != "sample-shape" {
		t.Errorf("expected a schema-shaped example for shape, got %#v", preflight.StubOutputs["shape"])
	}

	// A failed preflight names the step and never reaches the builder.
	failed := newBuildServiceFixture(t, spec)
	failed.nodeRunner.exitCode = 1
	failed.nodeRunner.stdout = `{"schema_version":1,"status":"failed","failed_node":"fetch_news","error_code":"missing_input"}`
	result, err := directBuildRun(failed, directBuildDependencies(failed, nil, nil))
	var preflightError *builderrors.ErrBuildPreflightFailed
	if !errors.As(err, &preflightError) || preflightError.Stage != "preflight" || !strings.Contains(err.Error(), "fetch_news") {
		t.Fatalf("expected ErrBuildPreflightFailed naming fetch_news, got %v", err)
	}
	if len(failed.coreAdapter.requests) != 0 || result.GateApproved || failed.callLog.count("RecordGate") != 0 {
		t.Errorf("expected zero builder calls and no gate on preflight failure, got %v", failed.callLog.calls)
	}
}

// T2: after each finished step the whole workflow runs again with that step real and the rest stubbed.
func TestWholeWorkflowRunsAfterEachFinishedStepWithTheRealStepReplaced(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	captured := map[string]preflightSampleCase{}
	fixture.nodeRunner.onRun = func(request types.NodeRunRequest) {
		path, parsed := readPreflightCase(t, request)
		stage := "preflight"
		for _, part := range strings.Split(path, "case-") {
			if strings.HasSuffix(part, ".json") {
				stage = strings.TrimSuffix(part, ".json")
			}
		}
		captured[stage] = parsed
	}
	if _, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, nil)); err != nil {
		t.Fatalf("expected the build to pass, got %v", err)
	}
	order := []string{"preflight", "after-next_post", "after-draft", "after-guard", "after-approve", "after-publish", "after-record"}
	for _, stage := range order {
		if _, found := captured[stage]; !found {
			t.Fatalf("expected sample run %s, got %v", stage, captured)
		}
	}
	if !reflect.DeepEqual(captured["after-draft"].StubNodes, []string{"guard", "approve", "publish", "record"}) {
		t.Errorf("after draft only later steps stay stubbed, got %v", captured["after-draft"].StubNodes)
	}
	if captured["after-draft"].SampleStubs {
		t.Errorf("the after-step run must use real bodies for finished steps")
	}
	if len(captured["after-record"].StubNodes) != 0 {
		t.Errorf("after the last step every step is real, got stubs %v", captured["after-record"].StubNodes)
	}
}
