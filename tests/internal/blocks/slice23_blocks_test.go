package blocks_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/compile-target/blocks"
	"harness_cli/compile-target/definitions"
	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

func slice23Intent(framework string) *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework}
	return intent
}

// T2: every block x framework has either a working writer with real output or an explicit not-yet refusal naming
// the frameworks that do support it. No generated output has an empty setting, a placeholder or code that only throws.
func TestBlockFrameworkMatrixWriterOrExplicitNotYet(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	for _, blockName := range catalogue.Names() {
		definition, _ := catalogue.Definition(blockName)
		for _, framework := range intakemodels.FrameworkOptions() {
			t.Run(blockName+"/"+framework, func(t *testing.T) {
				supported := catalogue.FrameworkSupports(framework, blockName)
				settings := catalogue.ExampleSettingsFor(blockName, framework)
				step := blocks.BlockStep{
					Spec: &designmodels.WorkflowSpec{Version: 1, ID: "matrix", Nodes: []designmodels.SpecNode{
						{ID: "step", Kind: definition.Kind, Block: blockName},
					}},
					Node:      designmodels.SpecNode{ID: "step", Kind: definition.Kind, Block: blockName, Settings: settings},
					Framework: framework,
					Intent:    slice23Intent(framework),
				}
				runtimeName := blocks.RuntimeForFramework(framework)
				writer, err := blocks.NewWriter(runtimeName)
				if err != nil {
					t.Fatalf("no writer for runtime %s: %v", runtimeName, err)
				}
				if !supported {
					refusal := catalogue.SupportProblem(framework, blockName)
					var notForFramework *builderrors.ErrBlockNotForFramework
					if !errors.As(refusal, &notForFramework) {
						t.Fatalf("unsupported block must return ErrBlockNotForFramework, got %v", refusal)
					}
					if len(notForFramework.Supporting) == 0 || !strings.Contains(refusal.Error(), blockName) {
						t.Errorf("refusal must name the block and supporting frameworks, got %v", refusal)
					}
					writerErr := writer.Write(step, blocks.NewProductOutput(runtimeName))
					if !errors.As(writerErr, &notForFramework) {
						t.Errorf("writer must refuse unsupported block with ErrBlockNotForFramework, got %v", writerErr)
					}
					return
				}
				if len(settings) == 0 {
					t.Fatalf("example settings for %s/%s are empty", blockName, framework)
				}
				output := blocks.NewProductOutput(runtimeName)
				if err := writer.Write(step, output); err != nil {
					t.Fatalf("write %s/%s: %v", blockName, framework, err)
				}
				if runtimeName == definitions.BlockRuntimeN8n {
					if len(output.N8nNodes) != 1 {
						t.Fatalf("n8n writer produced %d nodes", len(output.N8nNodes))
					}
					produced := output.N8nNodes[0]
					if produced.Report.Status == buildmodels.N8nNodeStatusNeedsSetup {
						t.Errorf("finished n8n block must not be needs_setup: %+v", produced.Report)
					}
					workflow := buildmodels.N8nWorkflow{Nodes: []buildmodels.N8nNode{produced.Main}}
					if produced.Model != nil {
						workflow.Nodes = append(workflow.Nodes, *produced.Model)
					}
					if problems := n8ntarget.FindEmptySettings(workflow); len(problems) != 0 {
						t.Errorf("n8n %s has empty settings: %v", blockName, problems)
					}
					if problems := n8ntarget.FindPlaceholders(workflow); len(problems) != 0 {
						t.Errorf("n8n %s has placeholders: %v", blockName, problems)
					}
					return
				}
				if len(output.FilePaths()) == 0 {
					t.Fatalf("%s writer for %s wrote no files", runtimeName, blockName)
				}
				for filePath, content := range output.Files {
					text := string(content)
					if strings.TrimSpace(text) == "" {
						t.Errorf("%s generated empty file %s", blockName, filePath)
					}
					if strings.Contains(text, "{{") {
						t.Errorf("%s generated raw binding text in %s", blockName, filePath)
					}
					if definitions.IsPlaceholderText(text) {
						t.Errorf("%s generated placeholder text in %s", blockName, filePath)
					}
					assertNotThrowingOnly(t, blockName, filePath, text)
				}
				// The rendered definition carries real settings, not an empty object.
				definitionJSON, err := definitions.BuildBlockNodeDefinitionForRuntime(step.Spec, step.Node, runtimeName)
				if err != nil {
					t.Fatalf("definition for %s/%s: %v", blockName, framework, err)
				}
				var parsed struct {
					Settings map[string]any `json:"settings"`
				}
				if err := json.Unmarshal([]byte(definitionJSON), &parsed); err != nil || len(parsed.Settings) == 0 {
					t.Errorf("%s/%s definition settings are empty or invalid: %s (%v)", blockName, framework, definitionJSON, err)
				}
			})
		}
	}
}

// assertNotThrowingOnly refuses a generated file whose whole content is only a throw or raise stub.
func assertNotThrowingOnly(t *testing.T, blockName string, filePath string, text string) {
	t.Helper()
	lines := []string{}
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "import ") || strings.HasPrefix(trimmed, "from ") || strings.HasPrefix(trimmed, "export ") || strings.HasPrefix(trimmed, "const ") || strings.HasPrefix(trimmed, "BLOCK_FRAMEWORK") {
			continue
		}
		lines = append(lines, trimmed)
	}
	body := strings.Join(lines, " ")
	if body == "" {
		t.Errorf("%s/%s has no executable body, only comments/imports", blockName, filePath)
	}
	if (strings.HasPrefix(body, "throw ") || strings.HasPrefix(body, "raise ")) && !strings.Contains(body, "return ") {
		t.Errorf("%s/%s is code that only throws: %s", blockName, filePath, body)
	}
}

// T2: the block table shapes: trigger.webhook is n8n only, list blocks and flow.condition work in all runtimes,
// agent.task supports only CrewAI/LangGraph/Agent SDK, and code.custom needs the framework's language.
func TestBlockSupportTableAndCodeCustomLanguagePerFramework(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	all := intakemodels.FrameworkOptions()
	for _, blockName := range []string{"list.filter", "list.limit", "list.combine", "fields.set", "flow.condition", "code.custom"} {
		for _, framework := range all {
			if !catalogue.FrameworkSupports(framework, blockName) {
				t.Errorf("%s must be ready for %s", blockName, framework)
			}
		}
	}
	for _, framework := range all {
		if catalogue.FrameworkSupports(framework, "trigger.webhook") != (framework == "n8n") {
			t.Errorf("trigger.webhook support for %s must be n8n only", framework)
		}
	}
	for _, framework := range []string{"crewai", "langgraph", "agent-sdk"} {
		if !catalogue.FrameworkSupports(framework, "agent.task") {
			t.Errorf("agent.task must be ready for %s", framework)
		}
	}
	for _, framework := range []string{"typescript", "python", "n8n"} {
		if catalogue.FrameworkSupports(framework, "agent.task") {
			t.Errorf("agent.task must be not yet for %s", framework)
		}
	}
	wantLanguage := map[string]string{
		"typescript": "typescript", "agent-sdk": "typescript", "python": "python",
		"crewai": "python", "langgraph": "python", "n8n": "javascript",
	}
	for framework, language := range wantLanguage {
		settings := catalogue.ExampleSettingsFor("code.custom", framework)
		if settings["language"] != language {
			t.Errorf("code.custom %s language = %v, want %s", framework, settings["language"], language)
		}
		if err := definitions.CodeCustomLanguageProblem(framework, settings); err != nil {
			t.Errorf("code.custom %s example refused: %v", framework, err)
		}
		other := "python"
		if language == "python" {
			other = "typescript"
		}
		source, _ := settings["source"].(string)
		if err := definitions.CodeCustomLanguageProblem(framework, map[string]any{"source": source, "language": other}); err == nil {
			t.Errorf("code.custom %s accepted %s source", framework, other)
		}
	}
}

// T2: L0-11 stops a design that names a not-yet block, naming the block and the frameworks that support it.
func TestL011RefusesNotYetBlocksWithBlockAndSupportingFrameworks(t *testing.T) {
	rule := lintrules.NewTargetSupportedRule()
	makeSpec := func(blockName string, settings map[string]any, framework string) *designmodels.WorkflowSpec {
		definition, _ := definitions.DefaultBlockCatalogue()
		block, _ := definition.Definition(blockName)
		return &designmodels.WorkflowSpec{
			Version: 1, ID: "not-yet", Intent: ".forge/intent.yaml",
			Target:  &sharedmodels.ProductTarget{Framework: framework},
			Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
			Nodes: []designmodels.SpecNode{
				{ID: "step", Kind: block.Kind, Block: blockName, Settings: settings},
			},
		}
	}
	for _, framework := range []string{"typescript", "python", "crewai", "langgraph", "agent-sdk"} {
		findings := rule.Check(types.LintInput{Spec: makeSpec("trigger.webhook", map[string]any{"path": "incoming"}, framework), Intent: slice23Intent(framework), Now: testutil.FixedTime})
		if len(findings) == 0 || findings[0].Severity != designmodels.LintSeverityError {
			t.Errorf("L0-11 must refuse trigger.webhook for %s, got %+v", framework, findings)
			continue
		}
		message := strings.ToLower(findings[0].Message)
		if !strings.Contains(message, "trigger.webhook") || !strings.Contains(message, "n8n") {
			t.Errorf("L0-11 refusal must name the block and supporting frameworks, got %q", findings[0].Message)
		}
	}
	findings := rule.Check(types.LintInput{Spec: makeSpec("agent.task", map[string]any{"prompt": "Find news", "tools": []any{"web_search"}}, "typescript"), Intent: slice23Intent("typescript"), Now: testutil.FixedTime})
	if len(findings) == 0 {
		t.Fatal("L0-11 must refuse agent.task for typescript")
	}
	message := strings.ToLower(findings[0].Message)
	for _, wanted := range []string{"agent.task", "crewai", "langgraph", "agent-sdk"} {
		if !strings.Contains(message, wanted) {
			t.Errorf("L0-11 refusal must name %q, got %q", wanted, findings[0].Message)
		}
	}
	if findings := rule.Check(types.LintInput{Spec: makeSpec("trigger.webhook", map[string]any{"path": "incoming"}, "n8n"), Intent: slice23Intent("n8n"), Now: testutil.FixedTime}); len(findings) != 0 {
		t.Errorf("L0-11 must accept trigger.webhook for n8n, got %+v", findings)
	}
}
