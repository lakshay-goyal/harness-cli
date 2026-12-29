package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/processadapters"
	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// checkExampleFakeRunner returns configured outputs per node id and records every request.
type checkExampleFakeRunner struct {
	outputs  map[string]any
	errors   map[string]error
	requests []types.ExampleRunRequest
}

// RunExample records the request and returns the configured output or error.
func (runner *checkExampleFakeRunner) RunExample(_ context.Context, request types.ExampleRunRequest) (json.RawMessage, error) {
	runner.requests = append(runner.requests, request)
	if err := runner.errors[request.Node.ID]; err != nil {
		return nil, err
	}
	output, found := runner.outputs[request.Node.ID]
	if !found {
		return nil, errors.New("no configured output")
	}
	encoded, err := json.Marshal(output)
	return encoded, err
}

// checkExampleFakeCore records the calls and returns a fixed structured answer.
type checkExampleFakeCore struct {
	answer   json.RawMessage
	err      error
	requests []types.AgentRunRequest
}

// Run returns the configured answer.
func (core *checkExampleFakeCore) Run(_ context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	if core.err != nil {
		return types.AgentRunResult{}, core.err
	}
	return types.AgentRunResult{StructuredOutputJSON: core.answer, StopReason: "completed"}, nil
}

// Fork is not used by check example generation.
func (core *checkExampleFakeCore) Fork(context.Context, string) (string, error) {
	return "", nil
}

// newCheckExampleTestService builds the test generation service with optional runtime and model settings.
func newCheckExampleTestService(t *testing.T, settings types.CheckExampleSettings, logger *slog.Logger) types.TestGenerationService {
	t.Helper()
	if logger == nil {
		logger = testutil.DiscardLogger()
	}
	service, err := build.NewTestGenerationServiceWithExamples(assets.NodeTestTemplateFiles, settings, logger)
	if err != nil {
		t.Fatalf("could not build the test generation service: %v", err)
	}
	return service
}

// fixedCheckModel answers every read of the model with the same model.
func fixedCheckModel(model string) func() string {
	return func() string { return model }
}

// checkExampleInputSpec returns a spec whose source transform outputs the schema Object, and whose check node
// consumes it. The check node has the given verify block.
func checkExampleInputSpec(verify designmodels.NodeVerify) *designmodels.WorkflowSpec {
	schema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"name", "items", "recipient", "scheduled_for"},
		Properties: map[string]designmodels.JSONSchemaSubset{
			"name":          {Type: "string"},
			"items":         {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string"}},
			"recipient":     {Type: "string", Format: "email"},
			"scheduled_for": {Type: "string", Format: "date"},
		}}
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		{ID: "source", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "CheckerInput"}},
		{ID: "review", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, In: map[string]string{"item": "source.out"}, Verify: verify},
	}, [][2]string{{"source", "review"}})
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{"CheckerInput": schema}
	return spec
}

// checkExampleChainSpec returns source -> middle -> review so a runner can carry an example through intermediate steps.
func checkExampleChainSpec() *designmodels.WorkflowSpec {
	seedSchema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"value"},
		Properties: map[string]designmodels.JSONSchemaSubset{"value": {Type: "string"}}}
	middleSchema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"value", "count"},
		Properties: map[string]designmodels.JSONSchemaSubset{"value": {Type: "string"}, "count": {Type: "integer"}}}
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		{ID: "seed", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "Seed"}},
		{ID: "middle", Kind: designmodels.NodeKindTransform, In: map[string]string{"seed": "seed.out"}, Out: designmodels.NodeOutput{Schema: "Middle"}},
		{ID: "review", Kind: designmodels.NodeKindCheck, In: map[string]string{"shape": "middle.out"},
			Verify: designmodels.NodeVerify{Fixtures: []string{"good"}, Mutants: []string{"bad"}}},
	}, [][2]string{{"seed", "middle"}, {"middle", "review"}})
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{"Seed": seedSchema, "Middle": middleSchema}
	return spec
}

// checkExampleFixture decodes one generated or handwritten fixture file.
func checkExampleFixture(t *testing.T, fileStore types.FileStore, path string) map[string]any {
	t.Helper()
	decoded := map[string]any{}
	if err := json.Unmarshal([]byte(testGenerationReadFile(t, fileStore, path)), &decoded); err != nil {
		t.Fatalf("fixture %s is not JSON: %v", path, err)
	}
	return decoded
}

// S06-019/T1: named, safe-path and empty-mutants check steps get filled generated examples in plan order.
func TestCheckExampleGenerationFillsNamedPathAndEmptyMutantSteps(t *testing.T) {
	spec := checkExampleInputSpec(designmodels.NodeVerify{})
	spec.Nodes = []designmodels.SpecNode{
		{ID: "source", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "CheckerInput"}},
		{ID: "named", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, In: map[string]string{"item": "source.out"},
			Verify: designmodels.NodeVerify{Fixtures: []string{"named_case"}, Mutants: []string{"named_bad"}}},
		{ID: "path", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, In: map[string]string{"item": "source.out"},
			Verify: designmodels.NodeVerify{Fixtures: []string{"tests/fixtures/shared/cases/custom.json"},
				Mutants: []string{"tests/fixtures/shared/mutants/custom_bad.json"}}},
		{ID: "empty", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, In: map[string]string{"item": "source.out"}},
	}
	spec.Edges = [][2]string{{"source", "named"}, {"source", "path"}, {"source", "empty"}}
	store := storage.NewMemoryFileStore()

	paths, err := newCheckExampleTestService(t, types.CheckExampleSettings{}, nil).GenerateNodeTests(spec, store)

	if err != nil {
		t.Fatalf("expected generated examples, got %v", err)
	}
	expected := []string{
		"tests/fixtures/named/cases/named_case.json",
		"tests/fixtures/named/mutants/named_bad.json",
		"tests/fixtures/shared/cases/custom.json",
		"tests/fixtures/shared/mutants/custom_bad.json",
		"tests/fixtures/empty/cases/good_example.json",
		"tests/fixtures/empty/mutants/empty_list.json",
	}
	for _, path := range expected {
		if !testGenerationContains(paths, path) {
			t.Errorf("expected generated fixture %s in %v", path, paths)
		}
		fixture := checkExampleFixture(t, store, path)
		if fixture["origin"] != "generated" {
			t.Errorf("expected origin generated in %s, got %v", path, fixture["origin"])
		}
		if _, isObject := fixture["inputs"].(map[string]any); !isObject {
			t.Errorf("expected filled inputs in %s, got %v", path, fixture["inputs"])
		}
	}
	namedPlan := testGenerationPlanFromTestFile(t, testGenerationReadFile(t, store, "tests/nodes/named.test.ts"), "describeCheckNode", ", nodeModule);")
	if len(namedPlan.Fixtures) != 1 || namedPlan.Fixtures[0].Name != "named_case" || len(namedPlan.Mutants) != 1 || namedPlan.Mutants[0].Name != "named_bad" {
		t.Errorf("expected named plan order kept, got %+v", namedPlan)
	}
}

// T2: a good example comes from the previous step's example run through intermediate steps in the product runtime.
func TestCheckGoodExampleComesFromRuntimeThroughIntermediateSteps(t *testing.T) {
	runner := &checkExampleFakeRunner{outputs: map[string]any{
		"seed":   map[string]any{"value": "runtime-seed"},
		"middle": map[string]any{"value": "runtime-seed", "count": 2},
	}}
	store := storage.NewMemoryFileStore()

	_, err := newCheckExampleTestService(t, types.CheckExampleSettings{Runner: runner}, nil).GenerateNodeTests(checkExampleChainSpec(), store)

	if err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	fixture := checkExampleFixture(t, store, "tests/fixtures/review/cases/good.json")
	shape := fixture["inputs"].(map[string]any)["shape"].(map[string]any)
	if shape["value"] != "runtime-seed" || shape["count"] != float64(2) {
		t.Errorf("expected runtime output through intermediate steps, got %v", shape)
	}
	if len(runner.requests) != 2 || runner.requests[0].Node.ID != "seed" || runner.requests[1].Node.ID != "middle" {
		t.Fatalf("expected seed then middle via runtime, got %+v", runner.requests)
	}
	middleInput := map[string]any{}
	if err := json.Unmarshal(runner.requests[1].Inputs, &middleInput); err != nil {
		t.Fatalf("middle inputs are not JSON: %v", err)
	}
	if middleInput["seed"].(map[string]any)["value"] != "runtime-seed" {
		t.Errorf("expected middle to receive the runtime seed output, got %v", middleInput)
	}
}

// T2: an invalid runtime example is refused and the validated schema sampler becomes the good example.
func TestCheckGoodExampleRefusesInvalidRuntimeOutputAndSamplesSchema(t *testing.T) {
	runner := &checkExampleFakeRunner{outputs: map[string]any{
		"seed":   map[string]any{"value": "runtime-seed"},
		"middle": map[string]any{"value": 7, "count": "not an integer"},
	}}
	store := storage.NewMemoryFileStore()

	_, err := newCheckExampleTestService(t, types.CheckExampleSettings{Runner: runner}, nil).GenerateNodeTests(checkExampleChainSpec(), store)

	if err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	shape := checkExampleFixture(t, store, "tests/fixtures/review/cases/good.json")["inputs"].(map[string]any)["shape"].(map[string]any)
	if shape["value"] != "sample" || shape["count"] != float64(1) {
		t.Errorf("expected the invalid runtime output refused and sampler used, got %v", shape)
	}
}

// T2: without a product runtime the fallback sampler produces values that respect schema types and formats.
func TestCheckGoodExampleFallbackSamplerIsValid(t *testing.T) {
	store := storage.NewMemoryFileStore()

	_, err := newCheckExampleTestService(t, types.CheckExampleSettings{}, nil).GenerateNodeTests(checkExampleInputSpec(designmodels.NodeVerify{}), store)

	if err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	item := checkExampleFixture(t, store, "tests/fixtures/review/cases/good_example.json")["inputs"].(map[string]any)["item"].(map[string]any)
	if item["name"] != "sample" || item["recipient"] != "aaaa@example.com" || item["scheduled_for"] != "2026-01-15" {
		t.Errorf("expected schema-valid sampler values, got %v", item)
	}
	items, isList := item["items"].([]any)
	if !isList || len(items) != 1 || items[0] != "sample" {
		t.Errorf("expected a one-item sampled list, got %v", item["items"])
	}
}

// T3/T6: Go makes required-field, empty-list, wrong-recipient and old-date mutants; the correct body passes
// and catches all four with no hand-written fixture, while an always-yes body fails.
func TestGeneratedCheckExamplesPassCorrectBodyAndCatchAlwaysYesBodyWithRealNode(t *testing.T) {
	spec := checkExampleInputSpec(designmodels.NodeVerify{
		Mutants: []string{"missing_required_field", "empty_list", "wrong_recipient", "old_date"},
	})
	project := testGenerationBuildRealProject(t, spec)
	correctBody := `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const item = (inputs.item ?? {}) as Record<string, unknown>;
  const failures: string[] = [];
  if (typeof item.name !== "string" || item.name.trim() === "") failures.push("name is required");
  if (!Array.isArray(item.items) || item.items.length === 0) failures.push("items must not be empty");
  if (item.recipient !== "aaaa@example.com") failures.push("wrong recipient");
  if (typeof item.scheduled_for !== "string" || item.scheduled_for < "2026-01-01") failures.push("old date");
  return { passed: failures.length === 0, failures };
}
`
	project.writeFile(t, "src/nodes/review/body.ts", correctBody)

	output := project.expectPass(t, "tests/nodes/review.test.ts", "known good: good_example passes",
		"mutant: missing_required_field is caught", "mutant: empty_list is caught",
		"mutant: wrong_recipient is caught", "mutant: old_date is caught")
	if !strings.Contains(output, "caught 4/4") {
		t.Errorf("expected caught 4/4\n%s", output)
	}

	project.writeFile(t, "src/nodes/review/body.ts", `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  return { passed: true, failures: [] };
}
`)
	project.expectFailure(t, "tests/nodes/review.test.ts", []string{"mutant: missing_required_field is caught", "mutant: old_date is caught"}, "caught 0/4")
}

// T4: one small no-tools model call may add valid bad examples; invalid proposals are ignored and Go mutants stay.
func TestCheckExampleModelCallAddsOnlyValidExtraMutants(t *testing.T) {
	spec := checkExampleInputSpec(designmodels.NodeVerify{})
	core := &checkExampleFakeCore{answer: json.RawMessage(`{
  "node_id": "review",
  "body_ts": "export async function body() { return { passed: true, failures: [] }; }",
  "bad_examples": [
    {"name": "extra_bad", "inputs": {"item": {"name": "changed", "items": ["sample"], "recipient": "aaaa@example.com", "scheduled_for": "2026-01-15"}}},
    {"name": "Bad Name", "inputs": {"item": {"name": "changed", "items": ["sample"], "recipient": "aaaa@example.com", "scheduled_for": "2026-01-15"}}},
    {"name": "unchanged", "inputs": {"item": {"name": "sample", "items": ["sample"], "recipient": "aaaa@example.com", "scheduled_for": "2026-01-15"}}},
    {"name": "missing_name", "inputs": {"item": {"items": ["sample"], "recipient": "aaaa@example.com", "scheduled_for": "2026-01-15"}}},
    {"name": "bad_email", "inputs": {"item": {"name": "changed", "items": ["sample"], "recipient": "not-an-email", "scheduled_for": "2026-01-15"}}},
    {"name": "same_as_go", "inputs": {"item": {"name": "sample", "items": [], "recipient": "aaaa@example.com", "scheduled_for": "2026-01-15"}}},
    {"name": "extra_key", "inputs": {"item": {"name": "changed", "items": ["sample"], "recipient": "aaaa@example.com", "scheduled_for": "2026-01-15", "extra": "x"}}}
  ]
}`)}
	store := storage.NewMemoryFileStore()

	paths, err := newCheckExampleTestService(t, types.CheckExampleSettings{CoreAdapter: core, Model: fixedCheckModel("test-model"), WorkingDirectory: "/tmp/project"}, nil).
		GenerateNodeTests(spec, store)

	if err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	if len(core.requests) != 1 {
		t.Fatalf("expected exactly one model call, got %d", len(core.requests))
	}
	request := core.requests[0]
	if request.Model != "test-model" || request.MaxTurns != 1 || len(request.AllowedTools) != 0 || len(request.WriteAllowlist) != 0 {
		t.Errorf("expected one small no-tools call, got %+v", request)
	}
	if !testGenerationContains(paths, "tests/fixtures/review/mutants/extra_bad.json") {
		t.Errorf("expected the valid model proposal file, got %v", paths)
	}
	if !testGenerationContains(paths, "tests/fixtures/review/mutants/extra_key.json") {
		t.Errorf("expected the valid proposal with an extra property accepted, got %v", paths)
	}
	for _, ignored := range []string{"Bad Name", "unchanged", "missing_name", "bad_email", "same_as_go"} {
		if testGenerationContains(paths, "tests/fixtures/review/mutants/"+ignored+".json") {
			t.Errorf("expected invalid proposal %q ignored", ignored)
		}
	}
	fixture := checkExampleFixture(t, store, "tests/fixtures/review/mutants/empty_list.json")
	if fixture["origin"] != "generated" {
		t.Errorf("expected Go bad example always generated, got %v", fixture)
	}
	if !testGenerationContains(paths, "tests/fixtures/review/mutants/empty_list.json") {
		t.Errorf("expected Go bad example in %v", paths)
	}
}

// CF-3: the model is read at each call, so a login during a session reaches the next check examples.
func TestCheckExamplesReadTheModelAtEachCall(t *testing.T) {
	spec := checkExampleInputSpec(designmodels.NodeVerify{})
	core := &checkExampleFakeCore{answer: json.RawMessage(`{"bad_examples": []}`)}
	currentModel := "first/model"
	service := newCheckExampleTestService(t, types.CheckExampleSettings{CoreAdapter: core,
		Model: func() string { return currentModel }}, nil)

	_, firstError := service.GenerateNodeTests(spec, storage.NewMemoryFileStore())
	currentModel = "second/model"
	_, secondError := service.GenerateNodeTests(spec, storage.NewMemoryFileStore())

	if firstError != nil || secondError != nil || len(core.requests) != 2 {
		t.Fatalf("expected two calls without an error, got %d calls, %v and %v", len(core.requests), firstError, secondError)
	}
	if core.requests[0].Model != "first/model" || core.requests[1].Model != "second/model" {
		t.Errorf("expected the model of each moment, got %q and %q", core.requests[0].Model, core.requests[1].Model)
	}
}

// T4: a model that returns only good examples or a body cannot replace the Go-made bad example.
func TestCheckExampleModelCannotReplaceGoBadExample(t *testing.T) {
	core := &checkExampleFakeCore{answer: json.RawMessage(`{
  "bad_examples": [
    {"name": "empty_list", "inputs": {"item": {"name": "changed", "items": ["sample"], "recipient": "aaaa@example.com", "scheduled_for": "2026-01-15"}}},
    {"name": "only_good", "inputs": {"item": {"name": "sample", "items": ["sample"], "recipient": "aaaa@example.com", "scheduled_for": "2026-01-15"}}}
  ]
}`)}
	store := storage.NewMemoryFileStore()
	spec := checkExampleInputSpec(designmodels.NodeVerify{})

	paths, err := newCheckExampleTestService(t, types.CheckExampleSettings{CoreAdapter: core, Model: fixedCheckModel("test-model")}, nil).GenerateNodeTests(spec, store)

	if err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	fixture := checkExampleFixture(t, store, "tests/fixtures/review/mutants/empty_list.json")
	items := fixture["inputs"].(map[string]any)["item"].(map[string]any)["items"].([]any)
	if len(items) != 0 {
		t.Errorf("expected the model not to replace the Go empty_list mutant, got %v", items)
	}
	if testGenerationContains(paths, "tests/fixtures/review/mutants/only_good.json") {
		t.Errorf("expected unchanged model proposal ignored, got %v", paths)
	}
}

// T5: generated files carry origin generated; person-edited files are kept, generated files refresh on input change.
func TestCheckExampleOriginKeepsPersonEditsAndRegeneratesGeneratedFiles(t *testing.T) {
	t.Run("person-edited missing or different origin is kept and reported", func(t *testing.T) {
		store := &testGenerationRecordingStore{FileStore: storage.NewMemoryFileStore()}
		editedMissing := `{"schema_version":1,"node_id":"review","name":"empty_list","inputs":{"mine":true}}` + "\n"
		editedHuman := `{"schema_version":1,"node_id":"review","name":"old_date","origin":"human","inputs":{"mine":true}}` + "\n"
		if err := store.WriteFile("tests/fixtures/review/mutants/empty_list.json", []byte(editedMissing)); err != nil {
			t.Fatal(err)
		}
		if err := store.WriteFile("tests/fixtures/review/mutants/old_date.json", []byte(editedHuman)); err != nil {
			t.Fatal(err)
		}
		store.writtenPaths = nil
		var logBuffer bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logBuffer, nil))
		spec := checkExampleInputSpec(designmodels.NodeVerify{Mutants: []string{"empty_list", "old_date"}})

		paths, err := newCheckExampleTestService(t, types.CheckExampleSettings{}, logger).GenerateNodeTests(spec, store)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if testGenerationReadFile(t, store, "tests/fixtures/review/mutants/empty_list.json") != editedMissing ||
			testGenerationReadFile(t, store, "tests/fixtures/review/mutants/old_date.json") != editedHuman {
			t.Errorf("expected person-edited files kept byte for byte")
		}
		for _, keptPath := range []string{"tests/fixtures/review/mutants/empty_list.json", "tests/fixtures/review/mutants/old_date.json"} {
			if testGenerationContains(store.writtenPaths, keptPath) || !testGenerationContains(paths, keptPath) {
				t.Errorf("expected %s kept, listed, and not written; wrote %v", keptPath, store.writtenPaths)
			}
		}
		logText := logBuffer.String()
		for _, text := range []string{`"kept_person_edited":2`,
			`"tests/fixtures/review/mutants/empty_list.json"`,
			`"tests/fixtures/review/mutants/old_date.json"`} {
			if !strings.Contains(logText, text) {
				t.Errorf("expected the log to contain %s, got %s", text, logText)
			}
		}
	})
	t.Run("old non-example stub is kept but not counted as person edited", func(t *testing.T) {
		store := &testGenerationRecordingStore{FileStore: storage.NewMemoryFileStore()}
		legacy := `{"schema_version":1,"node_id":"seed","name":"old_case","inputs":null,"expected":null}` + "\n"
		oldPath := "tests/fixtures/seed/cases/old_case.json"
		if err := store.WriteFile(oldPath, []byte(legacy)); err != nil {
			t.Fatal(err)
		}
		store.writtenPaths = nil
		var logBuffer bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logBuffer, nil))
		spec := checkExampleChainSpec()
		spec.Nodes[0].Verify = designmodels.NodeVerify{Fixtures: []string{"old_case"}}

		paths, err := newCheckExampleTestService(t, types.CheckExampleSettings{}, logger).GenerateNodeTests(spec, store)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if testGenerationReadFile(t, store, oldPath) != legacy || testGenerationContains(store.writtenPaths, oldPath) || !testGenerationContains(paths, oldPath) {
			t.Errorf("expected the old stub kept byte for byte, listed and not written")
		}
		logText := logBuffer.String()
		if !strings.Contains(logText, `"kept_person_edited":0`) || !strings.Contains(logText, oldPath) || !strings.Contains(logText, `"kept_old_stubs":1`) {
			t.Errorf("expected the old stub logged as old rather than person edited, got %s", logText)
		}
	})
	t.Run("generated file refreshes when input changes and stays put when it does not", func(t *testing.T) {
		store := &testGenerationRecordingStore{FileStore: storage.NewMemoryFileStore()}
		spec := checkExampleInputSpec(designmodels.NodeVerify{})
		service := newCheckExampleTestService(t, types.CheckExampleSettings{}, nil)
		if _, err := service.GenerateNodeTests(spec, store); err != nil {
			t.Fatalf("first generation failed: %v", err)
		}
		casePath := "tests/fixtures/review/cases/good_example.json"
		before := checkExampleFixture(t, store, casePath)
		if before["origin"] != "generated" {
			t.Fatalf("expected origin generated, got %v", before)
		}
		store.writtenPaths = nil
		if _, err := service.GenerateNodeTests(spec, store); err != nil {
			t.Fatalf("second generation failed: %v", err)
		}
		if testGenerationContains(store.writtenPaths, casePath) {
			t.Errorf("expected an unchanged generated file not rewritten, wrote %v", store.writtenPaths)
		}
		spec.Schemas["CheckerInput"].Properties["name"] = designmodels.JSONSchemaSubset{Type: "string", Enum: []string{"changed_enum"}}
		if _, err := service.GenerateNodeTests(spec, store); err != nil {
			t.Fatalf("regeneration failed: %v", err)
		}
		after := checkExampleFixture(t, store, casePath)
		name := after["inputs"].(map[string]any)["item"].(map[string]any)["name"]
		if after["origin"] != "generated" || name != "changed_enum" {
			t.Errorf("expected the generated file regenerated with new input, got %v", after)
		}
		if !testGenerationContains(store.writtenPaths, casePath) {
			t.Errorf("expected regenerated file written, wrote %v", store.writtenPaths)
		}
	})
}

// T7: unsafe fixture paths are refused without a file, and plan order stays as declared.
func TestCheckExampleUnsafePathsStillRefusedInPlanOrder(t *testing.T) {
	store := storage.NewMemoryFileStore()
	spec := checkExampleInputSpec(designmodels.NodeVerify{
		Fixtures: []string{"first", "../escape", "tests/fixtures/ok.json"},
		Mutants:  []string{"tests/fixtures/ok_mutant.json", "/etc/x.json"},
	})

	_, err := newCheckExampleTestService(t, types.CheckExampleSettings{}, nil).GenerateNodeTests(spec, store)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	plan := testGenerationPlanFromTestFile(t, testGenerationReadFile(t, store, "tests/nodes/review.test.ts"), "describeCheckNode", ", nodeModule);")
	if len(plan.Fixtures) != 3 || plan.Fixtures[0].Name != "first" || plan.Fixtures[1].Name != "../escape" ||
		plan.Fixtures[1].Problem == "" || plan.Fixtures[2].Path != "tests/fixtures/ok.json" {
		t.Errorf("expected fixture plan order and refusal kept, got %+v", plan.Fixtures)
	}
	if len(plan.Mutants) != 2 || plan.Mutants[0].Path != "tests/fixtures/ok_mutant.json" || plan.Mutants[1].Problem == "" {
		t.Errorf("expected mutant plan order and refusal kept, got %+v", plan.Mutants)
	}
	for _, refused := range []string{"../escape", "/etc/x.json"} {
		if _, err := store.ReadFile("tests/fixtures/review/mutants/" + refused + ".json"); err == nil {
			t.Errorf("expected no file for unsafe entry %q", refused)
		}
	}
}

// Ensure the fake runner satisfies the public interface at compile time.
var _ types.CheckExampleRunner = (*checkExampleFakeRunner)(nil)
var _ types.CoreAdapter = (*checkExampleFakeCore)(nil)

// T1/T6: a path-fixture check and an empty-mutants check pass their first real-node build with generated files.
func TestGeneratedCheckExamplesPathAndEmptyMutantsPassFirstBuildWithRealNode(t *testing.T) {
	cases := []struct {
		name           string
		verify         designmodels.NodeVerify
		goodTestName   string
		mutantTestName string
	}{
		{name: "safe path fixture and mutant", verify: designmodels.NodeVerify{
			Fixtures: []string{"tests/fixtures/custom/cases/custom.json"},
			Mutants:  []string{"tests/fixtures/custom/mutants/custom_bad.json"},
		}, goodTestName: "known good: custom passes", mutantTestName: "mutant: custom_bad is caught"},
		{name: "no mutants declared", verify: designmodels.NodeVerify{},
			goodTestName: "known good: good_example passes", mutantTestName: "mutant: empty_list is caught"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			project := testGenerationBuildRealProject(t, checkExampleInputSpec(testCase.verify))
			project.writeFile(t, "src/nodes/review/body.ts", `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const item = (inputs.item ?? {}) as Record<string, unknown>;
  const passed = Array.isArray(item.items) && item.items.length > 0 && typeof item.name === "string";
  return { passed, failures: passed ? [] : ["invalid check input"] };
}
`)
			project.expectPass(t, "tests/nodes/review.test.ts", testCase.goodTestName, testCase.mutantTestName)
		})
	}
}

// T2: the real TypeScript product runtime carries the example through the intermediate transform steps.
func TestCheckGoodExampleUsesRealTypeScriptRuntimeThroughSteps(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := filepath.Join(t.TempDir(), "runtime example project")
	if err := os.MkdirAll(projectFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	seedSchema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"value"},
		Properties: map[string]designmodels.JSONSchemaSubset{"value": {Type: "string"}}}
	middleSchema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"value", "count"},
		Properties: map[string]designmodels.JSONSchemaSubset{"value": {Type: "string"}, "count": {Type: "integer"}}}
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		{ID: "seed", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "Seed"}},
		{ID: "middle", Kind: designmodels.NodeKindTransform, In: map[string]string{"seed": "seed.out"}, Out: designmodels.NodeOutput{Schema: "Middle"}},
		{ID: "review", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, In: map[string]string{"shape": "middle.out"}},
	}, [][2]string{{"seed", "middle"}, {"middle", "review"}})
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{"Seed": seedSchema, "Middle": middleSchema}
	store := storage.NewLocalFileStore(projectFolder)
	if _, err := newRealTypeScriptTargetForTest(t).Compile(spec, testutil.NewJobSearchIntent(), store); err != nil {
		t.Fatalf("could not compile the example project: %v", err)
	}
	if err := store.WriteFile("src/nodes/seed/body.ts", []byte(`import type { NodeContext } from "../../forge/node_context.ts";
export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> { return { value: "seed-runtime" }; }
`)); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("src/nodes/middle/body.ts", []byte(`import type { NodeContext } from "../../forge/node_context.ts";
export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const seed = inputs.seed as { value?: string };
  return { value: String(seed.value) + "-middle", count: 2 };
}
`)); err != nil {
		t.Fatal(err)
	}
	runner := build.NewTypeScriptCheckExampleRunner(processadapters.NewNodeRunner(nodeCommand, processadapters.NewProcessRunner(), time.Now), projectFolder)

	_, err := newCheckExampleTestService(t, types.CheckExampleSettings{Runner: runner}, nil).GenerateNodeTests(spec, store)

	if err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	shape := checkExampleFixture(t, store, "tests/fixtures/review/cases/good_example.json")["inputs"].(map[string]any)["shape"].(map[string]any)
	if shape["value"] != "seed-runtime-middle" || shape["count"] != float64(2) {
		t.Errorf("expected the real runtime output through seed and middle, got %v", shape)
	}
}

// T3/T6: object-only and null-only schemas still get a distinct mutant that a correct check catches.
func TestGeneratedCheckExamplesMutateObjectAndNullOnlySchemas(t *testing.T) {
	cases := []struct {
		name   string
		schema designmodels.JSONSchemaSubset
		body   string
	}{
		{name: "object only", schema: designmodels.JSONSchemaSubset{Type: "object"},
			body: `import type { NodeContext } from "../../forge/node_context.ts";
export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const item = inputs.item;
  const passed = typeof item === "object" && item !== null && !Array.isArray(item);
  return { passed, failures: passed ? [] : ["item must be an object"] };
}
`},
		{name: "null only", schema: designmodels.JSONSchemaSubset{Type: "null"},
			body: `import type { NodeContext } from "../../forge/node_context.ts";
export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const passed = inputs.item === null;
  return { passed, failures: passed ? [] : ["item must be null"] };
}
`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := checkExampleInputSpec(designmodels.NodeVerify{Mutants: []string{"wrong_shape"}})
			spec.Schemas["CheckerInput"] = testCase.schema
			store := storage.NewMemoryFileStore()
			if _, err := newCheckExampleTestService(t, types.CheckExampleSettings{}, nil).GenerateNodeTests(spec, store); err != nil {
				t.Fatalf("expected generated fixtures, got %v", err)
			}
			good := checkExampleFixture(t, store, "tests/fixtures/review/cases/good_example.json")["inputs"]
			mutant := checkExampleFixture(t, store, "tests/fixtures/review/mutants/wrong_shape.json")["inputs"]
			if canonicalFixtureText(t, good) == canonicalFixtureText(t, mutant) {
				t.Fatalf("expected the mutant to differ from the good example, both %v", good)
			}
			project := testGenerationBuildRealProject(t, spec)
			project.writeFile(t, "src/nodes/review/body.ts", testCase.body)
			project.expectPass(t, "tests/nodes/review.test.ts", "known good: good_example passes", "mutant: wrong_shape is caught")
		})
	}
}

// canonicalFixtureText encodes a fixture value for comparison.
func canonicalFixtureText(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode fixture value: %v", err)
	}
	return string(encoded)
}

// T3/MINOR: an https rule gets a non-https link mutant that an https-only correct check catches.
func TestGeneratedCheckExamplesHTTPSRuleMutationBreaksHTTPS(t *testing.T) {
	schema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"link"},
		Properties: map[string]designmodels.JSONSchemaSubset{"link": {Type: "string", Format: "uri"}}}
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		{ID: "source", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "LinkInput"}},
		{ID: "review", Kind: designmodels.NodeKindCheck, Rules: []string{"link must use https"}, In: map[string]string{"item": "source.out"},
			Verify: designmodels.NodeVerify{Mutants: []string{"dead_link"}}},
	}, [][2]string{{"source", "review"}})
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{"LinkInput": schema}
	store := storage.NewMemoryFileStore()
	if _, err := newCheckExampleTestService(t, types.CheckExampleSettings{}, nil).GenerateNodeTests(spec, store); err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	mutant := checkExampleFixture(t, store, "tests/fixtures/review/mutants/dead_link.json")["inputs"].(map[string]any)["item"].(map[string]any)
	link, _ := mutant["link"].(string)
	if strings.HasPrefix(link, "https://") || !strings.HasPrefix(link, "http://") {
		t.Fatalf("expected a non-https link mutant for the https rule, got %q", link)
	}
	project := testGenerationBuildRealProject(t, spec)
	project.writeFile(t, "src/nodes/review/body.ts", `import type { NodeContext } from "../../forge/node_context.ts";
export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const item = (inputs.item ?? {}) as Record<string, unknown>;
  const passed = typeof item.link === "string" && item.link.startsWith("https://");
  return { passed, failures: passed ? [] : ["link must use https"] };
}
`)
	project.expectPass(t, "tests/nodes/review.test.ts", "known good: good_example passes", "mutant: dead_link is caught")
}

// MINOR: a refused mutant entry does not shift the rule matched to a later safe mutant.
func TestGeneratedCheckExamplesRuleIndexUsesSafeMutantIndex(t *testing.T) {
	schema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"name"},
		Properties: map[string]designmodels.JSONSchemaSubset{
			"name": {Type: "string"},
			"link": {Type: "string", Format: "uri"},
		}}
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		{ID: "source", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "Input"}},
		{ID: "review", Kind: designmodels.NodeKindCheck, Rules: []string{"remove name", "dead link"}, In: map[string]string{"item": "source.out"},
			Verify: designmodels.NodeVerify{Mutants: []string{"../escape", "custom_mutant"}}},
	}, [][2]string{{"source", "review"}})
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{"Input": schema}
	store := storage.NewMemoryFileStore()
	if _, err := newCheckExampleTestService(t, types.CheckExampleSettings{}, nil).GenerateNodeTests(spec, store); err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	mutant := checkExampleFixture(t, store, "tests/fixtures/review/mutants/custom_mutant.json")["inputs"].(map[string]any)["item"].(map[string]any)
	if _, found := mutant["name"]; found {
		t.Errorf("expected the first safe mutant to follow rule 0 (remove name), got %v", mutant)
	}
}

// T2/fresh first build: a fresh compile's first build derives the check example through built earlier bodies.
func TestFreshCompileFirstBuildDerivesGoodExampleFromRealRuntime(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := filepath.Join(t.TempDir(), "fresh build")
	projectStore := storage.NewLocalFileStore(projectFolder)
	seedSchema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"value"},
		Properties: map[string]designmodels.JSONSchemaSubset{"value": {Type: "string"}}}
	middleSchema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"value", "count"},
		Properties: map[string]designmodels.JSONSchemaSubset{"value": {Type: "string"}, "count": {Type: "integer"}}}
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		{ID: "seed", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "Seed"}},
		{ID: "middle", Kind: designmodels.NodeKindTransform, In: map[string]string{"seed": "seed.out"}, Out: designmodels.NodeOutput{Schema: "Middle"}},
		{ID: "review", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, In: map[string]string{"shape": "middle.out"}},
	}, [][2]string{{"seed", "middle"}, {"middle", "review"}})
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{"Seed": seedSchema, "Middle": middleSchema}
	if _, err := newRealTypeScriptTargetForTest(t).Compile(spec, testutil.NewJobSearchIntent(), projectStore); err != nil {
		t.Fatalf("could not compile the fresh project: %v", err)
	}
	runner := build.NewTypeScriptCheckExampleRunner(processadapters.NewNodeRunner(nodeCommand, processadapters.NewProcessRunner(), time.Now), projectFolder)
	modelCore := &checkExampleFakeCore{answer: json.RawMessage(`{"bad_examples":[{"name":"model_bad","inputs":{"shape":{"value":"changed","count":2}}}]}`)}
	testGenerationService, err := build.NewTestGenerationServiceWithExamples(assets.NodeTestTemplateFiles,
		types.CheckExampleSettings{Runner: runner, CoreAdapter: modelCore, Model: fixedCheckModel("check-model"), WorkingDirectory: projectFolder}, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build test generation: %v", err)
	}
	callLog := &buildServiceCallLog{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	profile := testutil.TestAgentProfile(sharedmodels.ProfileBuilder, sharedmodels.ProfileModeBuild,
		[]string{"Read", "Glob", "Grep", "Write", "Edit"}, []string{"src/nodes/*/body.ts", "prompts/**"}, []string{".forge/judge/**"})
	seedBody := `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  return { value: "seed-runtime" };
}
`
	middleBody := `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const seed = inputs.seed as { value?: string };
  return { value: String(seed.value) + "-middle", count: 2 };
}
`
	reviewBody := `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  return { passed: true, failures: [] };
}
`
	core := &buildServiceFakeCoreAdapter{t: t, callLog: callLog, kindsByNode: map[string]string{
		"seed": designmodels.NodeKindTransform, "middle": designmodels.NodeKindTransform, "review": designmodels.NodeKindCheck,
	}, answersByNode: map[string][]buildServiceCoreAnswer{
		"seed":   {buildServiceAnswer(string(nodeBodyAnswer(t, "seed", seedBody, "", "")), 0)},
		"middle": {buildServiceAnswer(string(nodeBodyAnswer(t, "middle", middleBody, "", "")), 0)},
		"review": {buildServiceAnswer(string(nodeBodyAnswer(t, "review", reviewBody, "", "")), 0)},
	}}
	dependencies := types.BuildDependencies{
		PhaseService:          &buildServiceFakePhaseService{callLog: callLog},
		SpecService:           &buildServiceFakeSpecService{callLog: callLog, spec: spec},
		IntentService:         &buildServiceFakeIntentService{callLog: callLog, intent: testutil.NewXPostingIntent()},
		ProfileService:        &buildServiceFakeProfileService{callLog: callLog, profile: profile},
		CompileService:        &buildServiceFakeCompileService{callLog: callLog, spec: spec, memoryStore: storage.NewMemoryFileStore(), specHash: nodeBodyTestSpecHash, errorsByCall: map[int]error{}},
		TestGenerationService: testGenerationService,
		L1RunnerService: &buildServiceFakeL1Runner{callLog: callLog,
			resultsByNode: map[string][]verifymodels.NodeResult{}, layersByNode: map[string]verifymodels.LayerResult{},
			errorsByNode: map[string]error{}, cancel: cancel},
		CoreAdapter:          core,
		EventSink:            &testutil.RecordingEventSink{},
		ProjectFileStore:     projectStore,
		DeploymentRepository: deployrepositories.NewDeploymentRepository(storage.NewMemoryFileStore()),
		ExportService:        &buildServiceFakeExportService{callLog: callLog, export: buildmodels.FrameworkExport{Framework: "typescript"}},
	}
	service := build.NewBuildService(dependencies, types.BuildSettings{
		ProjectDirectory: projectFolder, RandomSource: bytes.NewReader(buildServiceTestRandomBytes),
	}, testutil.DiscardLogger(), testutil.FixedClock())

	if _, err := service.Build(ctx); err != nil {
		t.Fatalf("expected the first build to pass, got %v", err)
	}
	shape := checkExampleFixture(t, projectStore, "tests/fixtures/review/cases/good_example.json")["inputs"].(map[string]any)["shape"].(map[string]any)
	if shape["value"] != "seed-runtime-middle" || shape["count"] != float64(2) {
		t.Errorf("expected the first build to derive the runtime output through seed and middle, got %v", shape)
	}
	if len(modelCore.requests) != 1 {
		t.Fatalf("expected exactly one model proposal call after the runtime refresh, got %d", len(modelCore.requests))
	}
	if !strings.Contains(modelCore.requests[0].Prompt, "seed-runtime-middle") {
		t.Errorf("expected the model proposal to see the runtime good example, got %s", modelCore.requests[0].Prompt)
	}
	modelFixture := checkExampleFixture(t, projectStore, "tests/fixtures/review/mutants/model_bad.json")
	if modelFixture["origin"] != "generated" {
		t.Errorf("expected the kept model mutant fixture, got %v", modelFixture)
	}
	plan := testGenerationPlanFromTestFile(t, testGenerationReadFile(t, projectStore, "tests/nodes/review.test.ts"), "describeCheckNode", ", nodeModule);")
	foundModelMutant := false
	for _, mutant := range plan.Mutants {
		if mutant.Name == "model_bad" {
			foundModelMutant = true
		}
	}
	if !foundModelMutant {
		t.Errorf("expected the refreshed check plan to keep the model mutant, got %+v", plan.Mutants)
	}
}

// R2: invalid runtime email or URI outputs are refused and the validated sampler supplies the good example.
func TestGeneratedCheckExampleRefusesInvalidRuntimeFormats(t *testing.T) {
	cases := []struct {
		name     string
		field    string
		badValue string
		check    func(any) bool
	}{
		{name: "email", field: "recipient", badValue: "not-an-email", check: func(value any) bool {
			text, _ := value.(string)
			return strings.Count(text, "@") == 1 && !strings.HasPrefix(text, "not")
		}},
		{name: "uri", field: "link", badValue: "not a uri", check: func(value any) bool {
			text, _ := value.(string)
			return strings.HasPrefix(text, "https://")
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			schema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{testCase.field},
				Properties: map[string]designmodels.JSONSchemaSubset{testCase.field: {Type: "string", Format: testCase.name}}}
			spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
				{ID: "source", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "FormatInput"}},
				{ID: "review", Kind: designmodels.NodeKindCheck, In: map[string]string{"item": "source.out"}},
			}, [][2]string{{"source", "review"}})
			spec.Schemas = map[string]designmodels.JSONSchemaSubset{"FormatInput": schema}
			runner := &checkExampleFakeRunner{outputs: map[string]any{
				"source": map[string]any{testCase.field: testCase.badValue},
			}}
			store := storage.NewMemoryFileStore()
			if _, err := newCheckExampleTestService(t, types.CheckExampleSettings{Runner: runner}, nil).GenerateNodeTests(spec, store); err != nil {
				t.Fatalf("expected generated fixtures, got %v", err)
			}
			value := checkExampleFixture(t, store, "tests/fixtures/review/cases/good_example.json")["inputs"].(map[string]any)["item"].(map[string]any)[testCase.field]
			if !testCase.check(value) {
				t.Errorf("expected the invalid runtime %s refused and sampler used, got %v", testCase.name, value)
			}
		})
	}
}

// R2: a model proposal with an invalid email or URI format is ignored.
func TestCheckExampleModelProposalRejectsInvalidFormats(t *testing.T) {
	schema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"email", "link"},
		Properties: map[string]designmodels.JSONSchemaSubset{
			"email": {Type: "string", Format: "email"},
			"link":  {Type: "string", Format: "uri"},
		}}
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		{ID: "source", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "Formats"}},
		{ID: "review", Kind: designmodels.NodeKindCheck, In: map[string]string{"item": "source.out"}},
	}, [][2]string{{"source", "review"}})
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{"Formats": schema}
	core := &checkExampleFakeCore{answer: json.RawMessage(`{"bad_examples":[
	  {"name":"bad_email","inputs":{"item":{"email":"bad","link":"https://example.com/a"}}},
	  {"name":"bad_uri","inputs":{"item":{"email":"a@b.co","link":"not a uri"}}},
	  {"name":"good_extra","inputs":{"item":{"email":"b@c.co","link":"https://example.com/b"}}}
	]}`)}
	store := storage.NewMemoryFileStore()
	paths, err := newCheckExampleTestService(t, types.CheckExampleSettings{CoreAdapter: core, Model: fixedCheckModel("m")}, nil).GenerateNodeTests(spec, store)
	if err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	if !testGenerationContains(paths, "tests/fixtures/review/mutants/good_extra.json") {
		t.Errorf("expected the valid proposal kept, got %v", paths)
	}
	for _, ignored := range []string{"bad_email", "bad_uri"} {
		if testGenerationContains(paths, "tests/fixtures/review/mutants/"+ignored+".json") {
			t.Errorf("expected invalid format proposal %q ignored", ignored)
		}
	}
}

// R4: schema-bounded email and date-time samples stay valid and within minLength/maxLength.
func TestCheckExampleSamplerHonorsEmailAndDateTimeBounds(t *testing.T) {
	spec := checkExampleInputSpec(designmodels.NodeVerify{})
	minTwelve, maxTwelve := 12, 12
	minDateTime, maxDateTime := 24, 28
	spec.Schemas["CheckerInput"] = designmodels.JSONSchemaSubset{Type: "object", Required: []string{"recipient", "scheduled_for"},
		Properties: map[string]designmodels.JSONSchemaSubset{
			"recipient":     {Type: "string", Format: "email", MinLength: &minTwelve, MaxLength: &maxTwelve},
			"scheduled_for": {Type: "string", Format: "date-time", MinLength: &minDateTime, MaxLength: &maxDateTime},
		}}
	store := storage.NewMemoryFileStore()
	if _, err := newCheckExampleTestService(t, types.CheckExampleSettings{}, nil).GenerateNodeTests(spec, store); err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	item := checkExampleFixture(t, store, "tests/fixtures/review/cases/good_example.json")["inputs"].(map[string]any)["item"].(map[string]any)
	email, _ := item["recipient"].(string)
	if len([]rune(email)) != 12 || strings.Count(email, "@") != 1 {
		t.Errorf("expected a valid 12-character email sample, got %q", email)
	}
	scheduled, _ := item["scheduled_for"].(string)
	if length := len([]rune(scheduled)); length < minDateTime || length > maxDateTime {
		t.Errorf("expected date-time length in %d..%d, got %q (%d)", minDateTime, maxDateTime, scheduled, length)
	}
}

// R3: mutant names choose their matching rules before positional order, and banned rules get their own term.
func TestCheckExampleMismatchedRuleOrderAndBannedTermRule(t *testing.T) {
	schema := designmodels.JSONSchemaSubset{Type: "object", Required: []string{"text", "link"},
		Properties: map[string]designmodels.JSONSchemaSubset{
			"text": {Type: "string"},
			"link": {Type: "string", Format: "uri"},
		}}
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		{ID: "source", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "GuardInput"}},
		{ID: "review", Kind: designmodels.NodeKindCheck,
			Rules:  []string{"link must use https", "must not contain guaranteed terms"},
			In:     map[string]string{"item": "source.out"},
			Verify: designmodels.NodeVerify{Mutants: []string{"banned_term", "dead_link"}}},
	}, [][2]string{{"source", "review"}})
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{"GuardInput": schema}
	store := storage.NewMemoryFileStore()
	if _, err := newCheckExampleTestService(t, types.CheckExampleSettings{}, nil).GenerateNodeTests(spec, store); err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	bannedItem := checkExampleFixture(t, store, "tests/fixtures/review/mutants/banned_term.json")["inputs"].(map[string]any)["item"].(map[string]any)
	if bannedItem["text"] != "guaranteed" {
		t.Errorf("expected the banned term mutant to contain the rule's term guaranteed, got %v", bannedItem["text"])
	}
	deadItem := checkExampleFixture(t, store, "tests/fixtures/review/mutants/dead_link.json")["inputs"].(map[string]any)["item"].(map[string]any)
	if link, _ := deadItem["link"].(string); strings.HasPrefix(link, "https://") {
		t.Errorf("expected dead_link to break the https rule, got %q", link)
	}
	project := testGenerationBuildRealProject(t, spec)
	project.writeFile(t, "src/nodes/review/body.ts", `import type { NodeContext } from "../../forge/node_context.ts";
export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const item = (inputs.item ?? {}) as Record<string, unknown>;
  const text = String(item.text ?? "").toLowerCase();
  const link = String(item.link ?? "");
  const failures: string[] = [];
  if (!link.startsWith("https://")) failures.push("link must use https");
  if (text.includes("guaranteed")) failures.push("must not contain guaranteed terms");
  return { passed: failures.length === 0, failures };
}
`)
	project.expectPass(t, "tests/nodes/review.test.ts", "known good: good_example passes", "mutant: banned_term is caught", "mutant: dead_link is caught")
}

// fakeCheckExampleNodeRunner records node runs and returns configured output or error.
type fakeCheckExampleNodeRunner struct {
	result       types.NodeRunResult
	err          error
	contexts     []context.Context
	contextError error
}

// Run returns the configured result.
func (runner *fakeCheckExampleNodeRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.contexts = append(runner.contexts, ctx)
	runner.contextError = ctx.Err()
	return runner.result, runner.err
}

// CheckVersion returns a fixed version.
func (runner *fakeCheckExampleNodeRunner) CheckVersion(context.Context) (string, error) {
	return "v22.18.0", nil
}

// R6: the runtime runner returns typed errors for configuration, kind, output and process failures.
func TestCheckExampleRunnerErrorPathsAreTyped(t *testing.T) {
	transform := designmodels.SpecNode{ID: "seed", Kind: designmodels.NodeKindTransform}
	check := designmodels.SpecNode{ID: "review", Kind: designmodels.NodeKindCheck}
	ctx := context.Background()
	request := types.ExampleRunRequest{Node: transform, Inputs: json.RawMessage(`{}`)}
	assertTypedRunError := func(t *testing.T, err error) {
		t.Helper()
		var runError *builderrors.ErrExampleRun
		if !errors.As(err, &runError) || runError.ErrorCode() != "check_example_run_failed" || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Fatalf("expected ErrExampleRun with internal exit code, got %v", err)
		}
	}
	t.Run("unconfigured", func(t *testing.T) {
		_, err := build.NewTypeScriptCheckExampleRunner(nil, "").RunExample(ctx, request)
		assertTypedRunError(t, err)
	})
	t.Run("unsupported kind", func(t *testing.T) {
		_, err := build.NewTypeScriptCheckExampleRunner(&fakeCheckExampleNodeRunner{}, "/tmp").RunExample(ctx, types.ExampleRunRequest{Node: check})
		assertTypedRunError(t, err)
	})
	t.Run("no result line", func(t *testing.T) {
		_, err := build.NewTypeScriptCheckExampleRunner(&fakeCheckExampleNodeRunner{result: types.NodeRunResult{Stdout: []byte("  ")}}, "/tmp").RunExample(ctx, request)
		assertTypedRunError(t, err)
	})
	t.Run("invalid output JSON", func(t *testing.T) {
		_, err := build.NewTypeScriptCheckExampleRunner(&fakeCheckExampleNodeRunner{result: types.NodeRunResult{Stdout: []byte("not-json\n")}}, "/tmp").RunExample(ctx, request)
		assertTypedRunError(t, err)
	})
	t.Run("non-ok status", func(t *testing.T) {
		_, err := build.NewTypeScriptCheckExampleRunner(&fakeCheckExampleNodeRunner{result: types.NodeRunResult{Stdout: []byte("{\"status\":\"node_error\",\"error\":\"boom\"}\n")}}, "/tmp").RunExample(ctx, request)
		assertTypedRunError(t, err)
	})
	t.Run("process error", func(t *testing.T) {
		processErr := errors.New("process failed")
		_, err := build.NewTypeScriptCheckExampleRunner(&fakeCheckExampleNodeRunner{err: processErr}, "/tmp").RunExample(ctx, request)
		assertTypedRunError(t, err)
		if !errors.Is(err, processErr) {
			t.Errorf("expected the process error wrapped, got %v", err)
		}
	})
	t.Run("write case file failure", func(t *testing.T) {
		t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
		_, err := build.NewTypeScriptCheckExampleRunner(&fakeCheckExampleNodeRunner{}, "/tmp").RunExample(ctx, request)
		assertTypedRunError(t, err)
	})
	t.Run("success and per-run context", func(t *testing.T) {
		fake := &fakeCheckExampleNodeRunner{result: types.NodeRunResult{Stdout: []byte("{\"status\":\"ok\",\"output\":{\"value\":\"x\"}}\n")}}
		output, err := build.NewTypeScriptCheckExampleRunner(fake, "/tmp").RunExample(ctx, request)
		if err != nil || string(output) != `{"value":"x"}` {
			t.Fatalf("expected ok output, got %s and %v", output, err)
		}
		if len(fake.contexts) != 1 || fake.contextError != nil {
			t.Errorf("expected one live run context, got %d with %v", len(fake.contexts), fake.contextError)
		}
	})
	t.Run("cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		fake := &fakeCheckExampleNodeRunner{result: types.NodeRunResult{Stdout: []byte("{\"status\":\"ok\",\"output\":{}}\n")}}
		_, err := build.NewTypeScriptCheckExampleRunner(fake, "/tmp").RunExample(ctx, types.ExampleRunRequest{Node: transform, Inputs: json.RawMessage(`{}`)})
		if !errors.Is(err, context.Canceled) || len(fake.contexts) != 0 {
			t.Errorf("expected cancellation before running node, got %v and %d runs", err, len(fake.contexts))
		}
	})
}

// R6: a runtime runner error falls back to the schema sampler.
func TestCheckExampleRunnerErrorsFallBackToSampler(t *testing.T) {
	runner := &checkExampleFakeRunner{errors: map[string]error{
		"seed":   errors.New("seed runtime failed"),
		"middle": errors.New("middle runtime failed"),
	}}
	store := storage.NewMemoryFileStore()
	if _, err := newCheckExampleTestService(t, types.CheckExampleSettings{Runner: runner}, nil).GenerateNodeTests(checkExampleChainSpec(), store); err != nil {
		t.Fatalf("expected generated fixtures, got %v", err)
	}
	shape := checkExampleFixture(t, store, "tests/fixtures/review/cases/good.json")["inputs"].(map[string]any)["shape"].(map[string]any)
	if shape["value"] != "sample" || shape["count"] != float64(1) {
		t.Errorf("expected the sampler fallback after runtime errors, got %v", shape)
	}
}
