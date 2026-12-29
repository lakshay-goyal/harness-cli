package build_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// textSchema and objectSchema keep the schemas of this file short.
func textSchema() designmodels.JSONSchemaSubset {
	return designmodels.JSONSchemaSubset{Type: "string"}
}

func objectSchema(properties map[string]designmodels.JSONSchemaSubset, required ...string) designmodels.JSONSchemaSubset {
	return designmodels.JSONSchemaSubset{Type: "object", Properties: properties, Required: required}
}

// listSchema is the schema {items: [item]}.
func listSchema(item designmodels.JSONSchemaSubset) designmodels.JSONSchemaSubset {
	return objectSchema(map[string]designmodels.JSONSchemaSubset{"items": {Type: "array", Items: &item}}, "items")
}

// modelWrittenSchemasSpec is a design as a model writes it. The schemas of the trigger, the page and the new stories
// leave out fields the step gives. The other schemas name fields the block leaves open, such as headline.
func modelWrittenSchemasSpec() *designmodels.WorkflowSpec {
	shortestText := 40
	dateTime := designmodels.JSONSchemaSubset{Type: "string", Format: "date-time"}
	story := objectSchema(map[string]designmodels.JSONSchemaSubset{"headline": textSchema(), "points": {Type: "integer"}}, "headline", "points")
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "model-written",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * *", Timezone: "UTC"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Start":   objectSchema(map[string]designmodels.JSONSchemaSubset{"fired_at": textSchema(), "run_id": textSchema()}, "fired_at", "run_id"),
			"Page":    objectSchema(map[string]designmodels.JSONSchemaSubset{"status": {Type: "integer"}, "body": textSchema()}, "status", "body"),
			"Feed":    listSchema(objectSchema(map[string]designmodels.JSONSchemaSubset{"title": textSchema(), "published_at": dateTime}, "title", "published_at")),
			"Stories": listSchema(story),
			"Mail":    objectSchema(map[string]designmodels.JSONSchemaSubset{"subject": textSchema()}, "subject"),
			"Urgency": objectSchema(map[string]designmodels.JSONSchemaSubset{"text": {Type: "string", Enum: []string{"urgent", "normal"}}}, "text"),
			"Digest":  objectSchema(map[string]designmodels.JSONSchemaSubset{"text": {Type: "string", MinLength: &shortestText}}, "text"),
		},
		Nodes: []designmodels.SpecNode{
			blockStep("start", "trigger.schedule", designmodels.NodeKindTrigger, "Start", map[string]any{"cron": "0 7 * * *", "tz": "UTC"}, nil),
			blockStep("page", "http.read", designmodels.NodeKindAction, "Page", map[string]any{"url": "https://example.com/news"}, nil),
			blockStep("feed", "feed.read", designmodels.NodeKindAction, "Feed", map[string]any{"url": "https://example.com/feed.xml"}, nil),
			blockStep("top", "list.limit", designmodels.NodeKindTransform, "Stories", map[string]any{"max": 5}, map[string]string{"items": "feed.out.items"}),
			blockStep("fresh", "list.new_only", designmodels.NodeKindTransform, "Stories", map[string]any{"key": "headline"}, map[string]string{"items": "top.out.items"}),
			blockStep("mail", "fields.set", designmodels.NodeKindTransform, "Mail", map[string]any{"fields": map[string]any{"subject": "News"}}, nil),
			blockStep("urgency", "text.write", designmodels.NodeKindLLM, "Urgency", map[string]any{"prompt": "Say urgent or normal."}, nil),
			blockStep("digest", "text.format", designmodels.NodeKindTransform, "Digest", map[string]any{"item": "- {headline}"}, map[string]string{"items": "fresh.out.items"}),
		},
		Edges: [][2]string{{"start", "page"}, {"page", "feed"}, {"feed", "top"}, {"top", "fresh"}, {"fresh", "mail"}, {"mail", "urgency"}, {"urgency", "digest"}},
	}
}

// blockStep is one step that runs a block.
func blockStep(stepID string, block string, kind string, schemaName string, settings map[string]any, inputs map[string]string) designmodels.SpecNode {
	return designmodels.SpecNode{ID: stepID, Block: block, Kind: kind, Settings: settings, In: inputs, Out: designmodels.NodeOutput{Schema: schemaName}}
}

// storyReportSpec reads a list of ids, then each story, as a model designs it: the story schema names the fields of the
// real service, of which the block's own example holds only some.
func storyReportSpec() *designmodels.WorkflowSpec {
	longestTitle := 10
	story := objectSchema(map[string]designmodels.JSONSchemaSubset{
		"title": {Type: "string", MaxLength: &longestTitle}, "url": {Type: "string", Enum: []string{"https://example.com/a"}}, "by": textSchema(), "score": {Type: "integer"}, "time": {Type: "integer"},
	}, "title", "by", "score", "time")
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "story-report",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * *", Timezone: "UTC"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Start":   objectSchema(map[string]designmodels.JSONSchemaSubset{"fired_at": textSchema()}, "fired_at"),
			"Page":    objectSchema(map[string]designmodels.JSONSchemaSubset{"body": textSchema()}, "body"),
			"Stories": listSchema(story),
			"Urgency": objectSchema(map[string]designmodels.JSONSchemaSubset{"text": {Type: "string", Enum: []string{"urgent", "normal"}}}, "text"),
			"Report":  objectSchema(map[string]designmodels.JSONSchemaSubset{"text": textSchema()}, "text"),
		},
		Nodes: []designmodels.SpecNode{
			blockStep("start", "trigger.schedule", designmodels.NodeKindTrigger, "Start", map[string]any{"cron": "0 7 * * *", "tz": "UTC"}, nil),
			blockStep("ids", "http.read", designmodels.NodeKindAction, "Page", map[string]any{"url": "https://example.com/top.json"}, nil),
			blockStep("stories", "http.read_each", designmodels.NodeKindAction, "Stories", map[string]any{"url": "https://example.com/item/{id}.json", "max_items": 5}, map[string]string{"items": "ids.out.body"}),
			blockStep("top", "list.limit", designmodels.NodeKindTransform, "Stories", map[string]any{"max": 3}, map[string]string{"items": "stories.out.items"}),
			blockStep("report", "text.format", designmodels.NodeKindTransform, "Report", map[string]any{"item": "- {title} by {by}"}, map[string]string{"items": "top.out.items"}),
			blockStep("urgency", "text.write", designmodels.NodeKindLLM, "Urgency", map[string]any{"prompt": "Say urgent or normal."}, nil),
		},
		Edges: [][2]string{{"start", "ids"}, {"ids", "stories"}, {"stories", "top"}, {"top", "report"}, {"report", "urgency"}},
	}
}

// sampleCasesOf returns the sample case of every stage of a build: before the first step, and after each step.
func sampleCasesOf(t *testing.T, spec *designmodels.WorkflowSpec) map[string]string {
	t.Helper()
	fixture := newBuildServiceFixture(t, spec)
	sampleCases := map[string]string{}
	fixture.nodeRunner.onRun = func(request types.NodeRunRequest) {
		casePath := request.Arguments[len(request.Arguments)-1]
		content, err := os.ReadFile(casePath)
		if err != nil {
			t.Fatalf("could not read the sample case: %v", err)
		}
		sampleCases[strings.TrimSuffix(strings.TrimPrefix(filepath.Base(casePath), "case-"), ".json")] = string(content)
	}
	if _, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, nil)); err != nil {
		t.Fatalf("expected the build to pass, got %v", err)
	}
	return sampleCases
}

// expectSampleRunPasses compiles the design as a TypeScript and a Python product and runs one sample case in each.
func expectSampleRunPasses(t *testing.T, spec *designmodels.WorkflowSpec, sampleCase string) {
	t.Helper()
	commands := map[string][]string{
		intakemodels.FrameworkTypeScript: {typeScriptNodeCommandOrSkip(t), "src/main.ts"},
		intakemodels.FrameworkPython:     {fixPythonCommandOrSkip(t), "main.py"},
	}
	for framework, command := range commands {
		t.Run(framework, func(t *testing.T) {
			project := t.TempDir()
			if _, err := oneCheckAllTargets(t)[framework].Compile(spec, testutil.NewXPostingIntent(), storage.NewLocalFileStore(project)); err != nil {
				t.Fatalf("could not compile the product: %v", err)
			}
			writeFileForTest(t, project, "sample-case.json", sampleCase)

			run := exec.CommandContext(t.Context(), command[0], command[1], "--proof", filepath.Join(project, "sample-case.json"))
			run.Dir = project
			run.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
			output, err := run.CombinedOutput()

			if err != nil || !strings.Contains(strings.ReplaceAll(string(output), " ", ""), `"status":"succeeded"`) {
				t.Fatalf("expected the sample run to pass, got %v\n%s", err, output)
			}
		})
	}
}

// The first sample run of a build passes for a design whose schemas do not repeat the example output of each block.
func TestSampleRunPassesForSchemasThatDifferFromTheBlockExamples(t *testing.T) {
	spec := modelWrittenSchemasSpec()

	sampleCases := sampleCasesOf(t, spec)

	expectSampleRunPasses(t, spec, sampleCases["preflight"])
}

// Every sample run of a build passes while the real blocks replace their examples one by one.
func TestEverySampleRunPassesForAReportOfServiceItems(t *testing.T) {
	spec := storyReportSpec()

	sampleCases := sampleCasesOf(t, spec)

	if len(sampleCases) != 1+len(spec.Nodes) {
		t.Fatalf("expected one sample run before the first step and one after each step, got %d", len(sampleCases))
	}
	for stage, sampleCase := range sampleCases {
		t.Run(stage, func(t *testing.T) { expectSampleRunPasses(t, spec, sampleCase) })
	}
}

// The generated test of a block step passes when the design leaves out a field the block gives (seen_keys).
func TestGeneratedStepTestAllowsFieldsOnlyTheBlockGives(t *testing.T) {
	project := testGenerationBuildRealProject(t, modelWrittenSchemasSpec())

	project.expectPass(t, "tests/nodes/fresh.test.ts", "property: deterministic, pure, schema-valid")
}
