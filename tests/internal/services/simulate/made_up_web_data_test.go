package simulate_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// proofCodeByFramework reads a list out of the JSON a service answers, in the language of each product.
var proofCodeByFramework = map[string]map[string]any{
	"typescript": {"language": "typescript", "source": "async function body(inputs, context) {\n  return { items: JSON.parse(inputs.text).stories };\n}\n"},
	"python":     {"language": "python", "source": "def body(inputs, context):\n    import json\n    return {\"items\": json.loads(inputs[\"text\"])[\"stories\"]}\n"},
}

// proofJSONServiceSpec reads a list with its own code out of a service's answer and then each story of the list.
func proofJSONServiceSpec(framework string) *designmodels.WorkflowSpec {
	text := designmodels.JSONSchemaSubset{Type: "string"}
	object := func(fields map[string]designmodels.JSONSchemaSubset, required ...string) designmodels.JSONSchemaSubset {
		return designmodels.JSONSchemaSubset{Type: "object", Properties: fields, Required: required}
	}
	list := func(item designmodels.JSONSchemaSubset) designmodels.JSONSchemaSubset {
		return object(map[string]designmodels.JSONSchemaSubset{"items": {Type: "array", Items: &item}}, "items")
	}
	step := func(stepID string, block string, kind string, effects string, schema string, settings map[string]any, inputs map[string]string) designmodels.SpecNode {
		return designmodels.SpecNode{ID: stepID, Block: block, Kind: kind, Effects: effects, Settings: settings, In: inputs, Out: designmodels.NodeOutput{Schema: schema}}
	}
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "json-service",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * *", Timezone: "UTC"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Numbers": list(object(map[string]designmodels.JSONSchemaSubset{"id": {Type: "integer"}}, "id")),
			"Stories": list(object(map[string]designmodels.JSONSchemaSubset{"title": text}, "title")),
		},
		Nodes: []designmodels.SpecNode{
			step("start", "trigger.schedule", designmodels.NodeKindTrigger, "none", "", map[string]any{"cron": "0 7 * * *", "tz": "UTC"}, nil),
			step("page", "http.read", designmodels.NodeKindAction, "read", "", map[string]any{"url": "https://api.example.com/top.json"}, nil),
			step("numbers", "code.custom", designmodels.NodeKindTransform, "none", "Numbers", proofCodeByFramework[framework], map[string]string{"text": "page.out.body"}),
			step("stories", "http.read_each", designmodels.NodeKindAction, "read", "Stories", map[string]any{"url": "https://api.example.com/story/{id}.json", "max_items": 5}, map[string]string{"items": "numbers.out.items"}),
			step("report", "text.format", designmodels.NodeKindTransform, "none", "", map[string]any{"item": "- {title}"}, map[string]string{"items": "stories.out.items"}),
		},
		Edges: [][2]string{{"start", "page"}, {"page", "numbers"}, {"numbers", "stories"}, {"stories", "report"}},
	}
}

// 013 row 156: a step that stops only on the web answer Forge made up does not fail the proof sheet. The sheet names it.
func TestProofSheetNamesStepsThatStopOnMadeUpWebData(t *testing.T) {
	for framework := range proofCodeByFramework {
		t.Run(framework, func(t *testing.T) {
			sheet := runProofWithDefaultNotice(t, framework, proofJSONServiceSpec(framework))

			if sheet.Failed() || sheet.HasUnrun() {
				t.Errorf("expected every scenario to pass, got %+v", sheet.Rows)
			}
			if !reflect.DeepEqual(sheet.UntestedSteps, []string{"numbers", "stories"}) {
				t.Errorf("untested steps = %q, want numbers and stories", sheet.UntestedSteps)
			}
			if !strings.Contains(strings.Join(sheet.Notes, "\n"), "not tested: numbers, stories. ") {
				t.Errorf("expected a note that names the untested steps, got %q", sheet.Notes)
			}
		})
	}
}

// Code that breaks without web text still fails the proof sheet.
func TestProofSheetStillFailsForADesignMistake(t *testing.T) {
	spec := proofJSONServiceSpec("typescript")
	spec.Nodes[2].In = map[string]string{"text": "start.out.fired_at"}

	sheet := runProofWithDefaultNotice(t, "typescript", spec)

	if row := proofRow(sheet, verifymodels.ProofRowFullRun); row.Status != verifymodels.ProofStatusFailed || len(sheet.UntestedSteps) != 0 {
		t.Errorf("expected the full run to fail and no untested step, got %+v and %q", row, sheet.UntestedSteps)
	}
}

// An untested step makes a passing simulation a warning, and the phase goes on.
func TestSimulationWarnsAboutUntestedSteps(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.specService.spec.Nodes[0].Block = "feed.read"
	sheet := proofSheetWithRow(verifymodels.ProofStatusPassed)
	sheet.UntestedSteps = []string{"numbers"}
	fixture.proofService = &proofServiceFake{sheet: sheet}

	run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if err != nil || run.Layer.Status != sharedmodels.CheckStatusWarn {
		t.Fatalf("expected a warning and no error, got %v and %+v", err, run)
	}
	if !strings.Contains(strings.Join(run.Layer.Notes, "\n"), "not tested: numbers. ") || len(fixture.phaseService.blockedPhases) != 0 {
		t.Errorf("expected a note and no blocked phase, got %q and %v", run.Layer.Notes, fixture.phaseService.blockedPhases)
	}
}

// setItemsStep makes the step before http.read_each give a fixed list, so the first web read is the made-up one.
func setItemsStep(spec *designmodels.WorkflowSpec) {
	spec.Nodes[2] = designmodels.SpecNode{ID: "numbers", Block: "fields.set", Kind: designmodels.NodeKindTransform, Effects: "none",
		Settings: map[string]any{"fields": map[string]any{"items": []any{map[string]any{"id": 1}}}}, Out: designmodels.NodeOutput{Schema: "Numbers"}}
	spec.Nodes = append(spec.Nodes[:1], spec.Nodes[2:]...)
	spec.Edges = [][2]string{{"start", "numbers"}, {"numbers", "stories"}, {"stories", "report"}}
}

// An untested step still reads the web when the source fails, so that row tests it.
func TestProofSheetTestsTheFailedSourceOfAnUntestedStep(t *testing.T) {
	spec := proofJSONServiceSpec("typescript")
	setItemsStep(spec)

	sheet := runProofWithDefaultNotice(t, "typescript", spec)

	if sheet.Failed() || !reflect.DeepEqual(sheet.UntestedSteps, []string{"stories"}) {
		t.Errorf("expected no failed row and stories untested, got %+v and %q", sheet.Rows, sheet.UntestedSteps)
	}
}

// Code that works on the sample feed and crashes on an empty one fails its row.
func TestProofSheetFailsForCodeThatCrashesOnAnEmptyFeed(t *testing.T) {
	spec := proofJSONServiceSpec("typescript")
	spec.Nodes[2].Settings = map[string]any{"language": "typescript",
		"source": "async function body(inputs, context) { return { items: [{ id: 1, title: inputs.text.match(/<title>(.*?)<\\/title>/)[1] }] }; }"}
	spec.Nodes = append(spec.Nodes[:3], spec.Nodes[4])
	spec.Nodes[3].In = map[string]string{"items": "numbers.out.items"}
	spec.Schemas["Numbers"] = spec.Schemas["Stories"]
	spec.Edges = [][2]string{{"start", "page"}, {"page", "numbers"}, {"numbers", "report"}}

	sheet := runProofWithDefaultNotice(t, "typescript", spec)

	if row := proofRow(sheet, verifymodels.ProofRowFullRun); row.Status != verifymodels.ProofStatusPassed {
		t.Errorf("the full run should pass: %+v", row)
	}
	if row := proofRow(sheet, verifymodels.ProofRowEmptyInput); row.Status != verifymodels.ProofStatusFailed || len(sheet.UntestedSteps) != 0 {
		t.Errorf("the empty input should fail and no step be untested: %+v, %q", row, sheet.UntestedSteps)
	}
}
