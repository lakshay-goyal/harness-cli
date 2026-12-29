package build_test

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// The short model name of the cheap model, and the id a product must send for it. n8n talks to OpenRouter itself, so
// its model step needs the OpenRouter form of the id; every other runtime makes that form when it calls the model.
const (
	shortNameForTest       = "tier:fast"
	realModelIDForTest     = "claude-haiku-5-5"
	openRouterModelForTest = "anthropic/claude-haiku-5.5"
)

// blockModelIDForTest is the model id a block step of one framework must hold.
func blockModelIDForTest(framework string) string {
	if framework == intakemodels.FrameworkN8n {
		return openRouterModelForTest
	}
	return realModelIDForTest
}

// blockStepSpecForTest is a manual workflow with one text.write step.
func blockStepSpecForTest(stepModel string, settingsModel string) *designmodels.WorkflowSpec {
	settings := map[string]any{"prompt": "Write one line."}
	if settingsModel != "" {
		settings["model"] = settingsModel
	}
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "one-line", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 7 * * *", "tz": "Europe/London"}},
			{ID: "write", Kind: designmodels.NodeKindLLM, Block: "text.write", Model: stepModel, Settings: settings},
		},
		Edges: [][2]string{{"start", "write"}},
	}
}

// llmStepSpecForTest is a manual workflow with one llm step that uses no block.
func llmStepSpecForTest(model string) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "one-line", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "write", Kind: designmodels.NodeKindLLM, Model: model, Prompt: "Write one line."},
		},
		Edges: [][2]string{{"start", "write"}},
	}
}

// productFilesForTest compiles a spec for one framework and returns every file of the product.
func productFilesForTest(t *testing.T, framework string, spec *designmodels.WorkflowSpec) map[string]string {
	t.Helper()
	store := storage.NewMemoryFileStore()
	result, err := newFrameworkTarget(t, framework).Compile(spec, templateIntent(framework), store)
	if err != nil {
		t.Fatalf("compile for %s: %v", framework, err)
	}
	files := map[string]string{}
	for _, path := range result.Files {
		content, err := store.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		files[path] = string(content)
	}
	return files
}

// requireSameProductForTest checks that two products hold the same files, byte for byte.
func requireSameProductForTest(t *testing.T, actual map[string]string, expected map[string]string) {
	t.Helper()
	if len(actual) != len(expected) {
		t.Errorf("the product has %d files, want %d", len(actual), len(expected))
	}
	for path, content := range expected {
		if actual[path] != content {
			t.Errorf("%s differs:\n%s\nwant:\n%s", path, actual[path], content)
		}
	}
}

// requireProductNamesModelForTest checks that at least one product file holds the model id as a JSON or Python text.
func requireProductNamesModelForTest(t *testing.T, files map[string]string, modelID string) {
	t.Helper()
	for _, content := range files {
		if strings.Contains(content, `"`+modelID+`"`) {
			return
		}
	}
	t.Errorf("no product file names the model %s", modelID)
}

// withBlockModelsForTest returns a deep copy of a spec whose AI steps name the given models.
func withBlockModelsForTest(t *testing.T, spec *designmodels.WorkflowSpec, stepModel string, settingsModel string) *designmodels.WorkflowSpec {
	t.Helper()
	encoded, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	copied := &designmodels.WorkflowSpec{}
	if err := json.Unmarshal(encoded, copied); err != nil {
		t.Fatal(err)
	}
	for index := range copied.Nodes {
		if copied.Nodes[index].Kind == designmodels.NodeKindLLM {
			copied.Nodes[index].Model = stepModel
			copied.Nodes[index].Settings["model"] = settingsModel
		}
	}
	return copied
}

// CF-1: a template that names tier:fast gives the same product as one that names the real model.
func TestTemplateWithAShortModelNameGivesTheProductOfTheRealModel(t *testing.T) {
	for _, templateName := range []string{"feed-digest-email", "sheet-report-email"} {
		for _, framework := range intakemodels.FrameworkOptions() {
			t.Run(templateName+"/"+framework, func(t *testing.T) {
				spec := withBlockModelsForTest(t, templateSpecForTest(t, templateName), shortNameForTest, shortNameForTest)
				specWithRealModel := withBlockModelsForTest(t, spec, realModelIDForTest, blockModelIDForTest(framework))

				files := productFilesForTest(t, framework, spec)

				requireSameProductForTest(t, files, productFilesForTest(t, framework, specWithRealModel))
				requireProductNamesModelForTest(t, files, blockModelIDForTest(framework))
			})
		}
	}
}

// CF-1: an llm step without a block gets the real model too, and not the default model of the runtime.
func TestLLMStepWithAShortModelNameGivesTheProductOfTheRealModel(t *testing.T) {
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			files := productFilesForTest(t, framework, llmStepSpecForTest(shortNameForTest))

			requireSameProductForTest(t, files, productFilesForTest(t, framework, llmStepSpecForTest(realModelIDForTest)))
			requireProductNamesModelForTest(t, files, realModelIDForTest)
		})
	}
}

// CF-1: the block runtimes read the model of the settings only, so a model on the step must reach the settings.
func TestBlockStepGetsTheModelOfTheStepWhenItsSettingsNameNone(t *testing.T) {
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run("short name/"+framework, func(t *testing.T) {
			requireSameProductForTest(t,
				productFilesForTest(t, framework, blockStepSpecForTest(shortNameForTest, "")),
				productFilesForTest(t, framework, blockStepSpecForTest(realModelIDForTest, blockModelIDForTest(framework))))
		})
		t.Run("model id/"+framework, func(t *testing.T) {
			requireSameProductForTest(t,
				productFilesForTest(t, framework, blockStepSpecForTest("claude-sonnet-5-5", "")),
				productFilesForTest(t, framework, blockStepSpecForTest("claude-sonnet-5-5", "claude-sonnet-5-5")))
		})
	}
}

// CF-1: the saved design keeps the short name, so its hash stays the same.
func TestCompileLeavesTheShortModelNameInTheSpec(t *testing.T) {
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			spec := blockStepSpecForTest(shortNameForTest, shortNameForTest)

			productFilesForTest(t, framework, spec)

			if spec.Nodes[1].Model != shortNameForTest || spec.Nodes[1].Settings["model"] != shortNameForTest {
				t.Errorf("the compile changed the spec: %+v", spec.Nodes[1])
			}
			settingsWithoutModel := blockStepSpecForTest(shortNameForTest, "")
			productFilesForTest(t, framework, settingsWithoutModel)
			if _, hasModel := settingsWithoutModel.Nodes[1].Settings["model"]; hasModel {
				t.Errorf("the compile added a model to the settings of the spec: %+v", settingsWithoutModel.Nodes[1])
			}
		})
	}
}

// CF-1: a short name Forge does not know is refused by the spec check, with the place and a value that works.
func TestUnknownShortModelNameIsRefusedAndNeverReachesAProduct(t *testing.T) {
	specs := map[string]struct {
		spec *designmodels.WorkflowSpec
		path string
	}{
		"llm step":               {llmStepSpecForTest("tier:smart"), "nodes[1].model"},
		"block step":             {blockStepSpecForTest("tier:smart", realModelIDForTest), "nodes[1].model"},
		"block settings":         {blockStepSpecForTest("", "tier:smart"), "nodes[1].settings.model"},
		"wrong capital letter":   {blockStepSpecForTest("", "Tier:fast"), "nodes[1].settings.model"},
		"space after the name":   {llmStepSpecForTest("tier:fast "), "nodes[1].model"},
		"no name after the tier": {llmStepSpecForTest("tier:"), "nodes[1].model"},
	}
	for name, test := range specs {
		for _, framework := range intakemodels.FrameworkOptions() {
			t.Run(name+"/"+framework, func(t *testing.T) {
				target := newFrameworkTarget(t, framework)

				message := ""
				for _, problem := range target.CheckSpec(test.spec, templateIntent(framework)) {
					if problem.Path == test.path && !problem.Warning {
						message = problem.Message
					}
				}
				if !strings.Contains(message, "tier:fast") || !strings.Contains(message, `"write"`) {
					t.Errorf("the finding at %s must name the step and tier:fast, got %q", test.path, message)
				}

				store := storage.NewMemoryFileStore()
				if _, err := target.Compile(test.spec, templateIntent(framework), store); err == nil {
					t.Error("expected the compile to refuse the unknown short name")
				}
			})
		}
	}
}

// CF-1: the simple Agent SDK project and the eval runner build their definition from one agent step.
func TestAgentStepDefinitionHoldsTheRealModel(t *testing.T) {
	node := designmodels.SpecNode{ID: "worker", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectRead,
		Tools: []string{"Read"}, StepCap: 5, Prompt: "Do it.", Model: shortNameForTest}
	spec := &designmodels.WorkflowSpec{Version: 1, ID: "one-agent", Nodes: []designmodels.SpecNode{node}}

	definition, err := agentsdk.BuildAgentNodeDefinition(spec, node, "sha256:abc")
	if err != nil {
		t.Fatal(err)
	}
	if definition.Model != realModelIDForTest {
		t.Errorf("definition model = %q, want %q", definition.Model, realModelIDForTest)
	}

	node.Model = "tier:smart"
	_, err = agentsdk.BuildAgentNodeDefinition(spec, node, "sha256:abc")
	var unsupported *builderrors.ErrCompileSpecUnsupported
	if !errors.As(err, &unsupported) || unsupported.Field != "model" {
		t.Errorf("expected ErrCompileSpecUnsupported for the model, got %v", err)
	}
}

// CF-1: a builder that writes the body of a step may copy the model name out of the prompt, so the prompt holds the id.
func TestBuilderPromptsNameTheRealModel(t *testing.T) {
	spec := llmStepSpecForTest(shortNameForTest)
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			prompt := build.BuildNodePrompt(types.NodePromptInput{Node: spec.Nodes[1], Spec: spec, Intent: templateIntent(framework)})
			requireRealModelInPromptForTest(t, prompt)
		})
	}
	t.Run("python port", func(t *testing.T) {
		requireRealModelInPromptForTest(t, build.BuildPythonPortPrompt("python", spec.Nodes[1], spec, templateIntent("python"), "body", ""))
	})
}

// requireRealModelInPromptForTest checks that a prompt names the model id and never a short name.
func requireRealModelInPromptForTest(t *testing.T, prompt string) {
	t.Helper()
	if strings.Contains(prompt, "tier:") {
		t.Error("the prompt still holds a short model name")
	}
	if !strings.Contains(prompt, realModelIDForTest) {
		t.Errorf("the prompt does not name %s", realModelIDForTest)
	}
}

// modelNameInProductForTest finds a model name in a product file, written as JSON or as Python.
var modelNameInProductForTest = regexp.MustCompile(`"model"\s*:\s*"([^"]+)"`)

// productModelsForTest returns every model name in the files of a product.
func productModelsForTest(files map[string]string) []string {
	models := []string{}
	for _, content := range files {
		for _, match := range modelNameInProductForTest.FindAllStringSubmatch(content, -1) {
			models = append(models, match[1])
		}
	}
	return models
}

// monthlyCostForTest is the projected monthly cost of a spec that runs once a day.
func monthlyCostForTest(t *testing.T, spec *designmodels.WorkflowSpec) float64 {
	t.Helper()
	prices, err := shared.NewModelPriceService(nil, sharedrepositories.NewModelPriceRepository(storage.NewMemoryFileStore()), assets.ModelPricesJSON, testutil.FixedClock(), testutil.DiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	costService, err := shared.NewCostServiceWithModelPrices(assets.ModelPricesJSON, prices, testutil.FixedClock())
	if err != nil {
		t.Fatal(err)
	}
	dailySpec := *spec
	dailySpec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * *", Timezone: "UTC"}
	projection, err := costService.ProjectMonthlyCost(&dailySpec, testutil.NewJobSearchIntent())
	if err != nil {
		t.Fatal(err)
	}
	return projection.TotalUSDPerMonth
}

// CF-1: every model in the compiled product costs what the estimate of the same spec says, so both mean the same model.
func TestProductModelIsTheModelTheCostEstimatePrices(t *testing.T) {
	specs := map[string]*designmodels.WorkflowSpec{
		"short name in the settings": blockStepSpecForTest(shortNameForTest, shortNameForTest),
		"short name on the step":     blockStepSpecForTest(shortNameForTest, ""),
		"model id on the step":       blockStepSpecForTest("claude-sonnet-5-5", ""),
		"step without a block":       llmStepSpecForTest(shortNameForTest),
	}
	for name, spec := range specs {
		for _, framework := range intakemodels.FrameworkOptions() {
			t.Run(name+"/"+framework, func(t *testing.T) {
				productModels := productModelsForTest(productFilesForTest(t, framework, spec))

				if len(productModels) == 0 {
					t.Fatal("the product names no model")
				}
				estimate := monthlyCostForTest(t, spec)
				for _, productModel := range productModels {
					productCost := monthlyCostForTest(t, llmStepSpecForTest(productModel))
					if strings.HasPrefix(productModel, "tier:") || productCost != estimate {
						t.Errorf("the product runs %s for $%v a month, but the estimate says $%v", productModel, productCost, estimate)
					}
				}
			})
		}
	}
}
