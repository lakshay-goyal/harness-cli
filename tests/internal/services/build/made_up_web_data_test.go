package build_test

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// jsonServiceSpec reads a JSON list from a service with its own code, then reads each story of it. Forge cannot know what
// either address answers.
func jsonServiceSpec() *designmodels.WorkflowSpec {
	story := objectSchema(map[string]designmodels.JSONSchemaSubset{"id": {Type: "integer"}, "title": textSchema()}, "id", "title")
	number := objectSchema(map[string]designmodels.JSONSchemaSubset{"id": {Type: "integer"}}, "id")
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "json-service",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * *", Timezone: "UTC"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Start":   objectSchema(map[string]designmodels.JSONSchemaSubset{"fired_at": textSchema()}, "fired_at"),
			"Page":    objectSchema(map[string]designmodels.JSONSchemaSubset{"body": textSchema()}, "body"),
			"Numbers": listSchema(number),
			"Stories": listSchema(story),
			"Report":  objectSchema(map[string]designmodels.JSONSchemaSubset{"text": textSchema()}, "text"),
		},
		Nodes: []designmodels.SpecNode{
			blockStep("start", "trigger.schedule", designmodels.NodeKindTrigger, "Start", map[string]any{"cron": "0 7 * * *", "tz": "UTC"}, nil),
			blockStep("page", "http.read", designmodels.NodeKindAction, "Page", map[string]any{"url": "https://api.example.com/top.json"}, nil),
			blockStep("numbers", "code.custom", designmodels.NodeKindTransform, "Numbers", map[string]any{"language": "typescript",
				"source": "async function body(inputs, context) {\n  return { items: JSON.parse(inputs.text).stories };\n}\n"}, map[string]string{"text": "page.out.body"}),
			blockStep("stories", "http.read_each", designmodels.NodeKindAction, "Stories", map[string]any{"url": "https://api.example.com/story/{id}.json", "max_items": 5}, map[string]string{"items": "numbers.out.items"}),
			blockStep("report", "text.format", designmodels.NodeKindTransform, "Report", map[string]any{"item": "- {title}"}, map[string]string{"items": "stories.out.items"}),
		},
		Edges: [][2]string{{"start", "page"}, {"page", "numbers"}, {"numbers", "stories"}, {"stories", "report"}},
	}
}

// productSampleRunner runs the sample cases of a build in a real compiled product.
type productSampleRunner struct {
	command string // the node or python that runs the product
	project string
}

func (runner *productSampleRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	var standardOutput, errorOutput bytes.Buffer
	command := exec.CommandContext(ctx, runner.command, request.Arguments...)
	command.Dir, command.Stdout, command.Stderr = runner.project, &standardOutput, &errorOutput
	err := command.Run()
	var exitError *exec.ExitError
	if err != nil && !errors.As(err, &exitError) {
		return types.NodeRunResult{}, err
	}
	return types.NodeRunResult{ExitCode: command.ProcessState.ExitCode(), Stdout: standardOutput.Bytes(), Stderr: errorOutput.Bytes()}, nil
}

// CheckVersion accepts the program the test found.
func (runner *productSampleRunner) CheckVersion(_ context.Context) (string, error) {
	return "v22.18.0", nil
}

// buildWithRealSampleRuns builds the design with every sample run done by its real product.
func buildWithRealSampleRuns(t *testing.T, framework string, spec *designmodels.WorkflowSpec) ([]string, error) {
	t.Helper()
	runner := &productSampleRunner{project: t.TempDir()}
	if framework == intakemodels.FrameworkPython {
		runner.command = fixPythonCommandOrSkip(t)
	} else {
		runner.command = typeScriptNodeCommandOrSkip(t)
	}
	if _, err := oneCheckAllTargets(t)[framework].Compile(spec, testutil.NewXPostingIntent(), storage.NewLocalFileStore(runner.project)); err != nil {
		t.Fatalf("could not compile the product: %v", err)
	}
	fixture := newBuildServiceFixture(t, spec)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	dependencies := directBuildDependencies(fixture, nil, runner)
	dependencies.NodeRunner = runner
	dependencies.BuildStrategies = build.NewBuildStrategies(dependencies, fixture.settings, testutil.DiscardLogger(), fixture.clock)
	result, err := directBuildRun(fixture, dependencies)
	return result.Warnings, err
}

// 013 row 156: a block that stops only because Forge made the web answer up gives a warning, and the build goes on.
func TestBuildWarnsWhenAStepStopsOnMadeUpWebData(t *testing.T) {
	for _, framework := range []string{intakemodels.FrameworkTypeScript, intakemodels.FrameworkPython, intakemodels.FrameworkAgentSDK} {
		t.Run(framework, func(t *testing.T) {
			spec := jsonServiceSpec()
			if framework == intakemodels.FrameworkPython {
				spec.Nodes[2].Settings = map[string]any{"language": "python",
					"source": "def body(inputs, context):\n    import json\n    return {\"items\": json.loads(inputs[\"text\"])[\"stories\"]}\n"}
			}

			warnings, err := buildWithRealSampleRuns(t, framework, spec)

			if err != nil {
				t.Fatalf("expected the build to go on, got %v", err)
			}
			if len(warnings) != 2 {
				t.Fatalf("warnings = %q, want one for numbers and one for stories", warnings)
			}
			for index, stepID := range []string{"numbers", "stories"} {
				if !strings.HasPrefix(warnings[index], "step "+stepID+" is not tested: ") || !strings.Contains(warnings[index], "first run with the real address") {
					t.Errorf("warning %d = %q, want it to name step %s and the first real run", index, warnings[index], stepID)
				}
			}
		})
	}
}

// A mistake of the design still stops the build, also right after a step that reads the web.
func TestBuildStillStopsAtADesignMistakeNextToWebData(t *testing.T) {
	mistakes := map[string]func(spec *designmodels.WorkflowSpec){
		"code with a misspelled name": func(spec *designmodels.WorkflowSpec) {
			spec.Nodes[2].Settings["source"] = "async function body(inputs, context) { return { items: JSON.parse(inptus.text) }; }"
		},
		"code that fails without web text": func(spec *designmodels.WorkflowSpec) {
			spec.Nodes[2].In = map[string]string{"text": "start.out.fired_at"}
		},
		"an item without the field of the address": func(spec *designmodels.WorkflowSpec) {
			spec.Nodes[1] = blockStep("page", "feed.read", designmodels.NodeKindAction, "Stories", map[string]any{"url": "https://example.com/feed.xml"}, nil)
			spec.Schemas["Stories"] = listSchema(objectSchema(map[string]designmodels.JSONSchemaSubset{"title": textSchema()}, "title"))
			spec.Nodes[2] = blockStep("numbers", "list.limit", designmodels.NodeKindTransform, "Stories", map[string]any{"max": 3}, map[string]string{"items": "page.out.items"})
		},
	}
	for name, makeMistake := range mistakes {
		t.Run(name, func(t *testing.T) {
			spec := jsonServiceSpec()
			makeMistake(spec)

			warnings, err := buildWithRealSampleRuns(t, intakemodels.FrameworkTypeScript, spec)

			var workflowFailed *builderrors.ErrBuildPreflightFailed
			if !errors.As(err, &workflowFailed) || len(warnings) != 0 {
				t.Errorf("err = %v, warnings = %q; want the sample run to stop the build", err, warnings)
			}
		})
	}
}

// Texts that http.read_each read are web text too, so code that reads them as JSON gives a warning.
func TestBuildWarnsWhenCodeStopsOnTextsReadOneByOne(t *testing.T) {
	spec := jsonServiceSpec()
	text := textSchema()
	spec.Schemas["Texts"] = listSchema(text)
	spec.Nodes = []designmodels.SpecNode{
		spec.Nodes[0],
		blockStep("ids", "fields.set", designmodels.NodeKindTransform, "Texts", map[string]any{"fields": map[string]any{"items": []any{"1"}}}, nil),
		blockStep("texts", "http.read_each", designmodels.NodeKindAction, "Texts", map[string]any{"url": "https://api.example.com/{id}", "max_items": 5, "response": "text"}, map[string]string{"items": "ids.out.items"}),
		blockStep("numbers", "code.custom", designmodels.NodeKindTransform, "Numbers", map[string]any{"language": "typescript",
			"source": "async function body(inputs, context) { return { items: inputs.texts.map((text) => JSON.parse(text)) }; }"}, map[string]string{"texts": "texts.out.items"}),
	}
	spec.Edges = [][2]string{{"start", "ids"}, {"ids", "texts"}, {"texts", "numbers"}}

	warnings, err := buildWithRealSampleRuns(t, intakemodels.FrameworkTypeScript, spec)

	if err != nil || len(warnings) != 1 || !strings.HasPrefix(warnings[0], "step numbers is not tested: ") {
		t.Errorf("err = %v, warnings = %q; want one warning about numbers", err, warnings)
	}
}

// endlessRunner passes every sample run until the code step is real; from then on the workflow never ends.
type endlessRunner struct{ productSampleRunner }

func (runner *endlessRunner) Run(_ context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	if strings.Contains(request.Arguments[len(request.Arguments)-1], "after-numbers") {
		return types.NodeRunResult{}, context.DeadlineExceeded
	}
	return types.NodeRunResult{}, nil
}

// Code that never ends is a mistake of the code, not of the web data.
func TestBuildStopsWhenCodeThatReadsWebTextNeverEnds(t *testing.T) {
	fixture := newBuildServiceFixture(t, jsonServiceSpec())
	dependencies := directBuildDependencies(fixture, nil, nil)
	dependencies.NodeRunner = &endlessRunner{}

	result, err := directBuildRun(fixture, dependencies)

	var workflowFailed *builderrors.ErrBuildPreflightFailed
	if !errors.As(err, &workflowFailed) || !workflowFailed.Step.TimedOut || len(result.Warnings) != 0 {
		t.Errorf("err = %v, warnings = %q; want the build to stop", err, result.Warnings)
	}
}

// A misspelled name in Python code stops the build too.
func TestBuildStopsAtAMisspelledNameInPythonCode(t *testing.T) {
	spec := jsonServiceSpec()
	spec.Nodes[2].Settings = map[string]any{"language": "python", "source": "def body(inputs, context):\n    return {\"items\": inptus[\"text\"]}\n"}

	warnings, err := buildWithRealSampleRuns(t, intakemodels.FrameworkPython, spec)

	if err == nil || !strings.Contains(err.Error(), "is not defined") || len(warnings) != 0 {
		t.Errorf("err = %v, warnings = %q; want the build to stop at the misspelled name", err, warnings)
	}
}
