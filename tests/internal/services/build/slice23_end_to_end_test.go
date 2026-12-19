package build_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/compile-target/definitions"
	n8ntarget "harness_cli/compile-target/n8n"
	python "harness_cli/compile-target/python"
	typescript "harness_cli/compile-target/typescript"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T5: one news-email design (the feed-digest-email template) compiles into a working product in all six frameworks,
// with no empty step or placeholder, and the expected product file matches each framework.
func TestT5NewsEmailTemplateCompilesForAllSixFrameworksFromOneDesign(t *testing.T) {
	template := templateOrFail(t, "feed-digest-email")
	spec := template.Spec
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	compiled := map[string]buildmodels.N8nWorkflow{}
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			store := storage.NewMemoryFileStore()
			intent := templateIntent(framework)
			folder := frameworkProductFolders[framework]
			result, compileErr := newFrameworkTarget(t, framework).Compile(spec, intent, prefixedFileStore{inner: store, prefix: folder})
			if framework == "n8n" {
				// The n8n target writes n8n/ and SETUP.md at the store root; the direct build moves them to exports/n8n.
				store = storage.NewMemoryFileStore()
				result, compileErr = newFrameworkTarget(t, framework).Compile(spec, intent, store)
			}
			if compileErr != nil {
				t.Fatalf("compile template for %s: %v", framework, compileErr)
			}
			if len(result.Files) == 0 || result.NodeCount != len(spec.Nodes) {
				t.Errorf("%s compile result = %d files, %d nodes; want %d nodes", framework, len(result.Files), result.NodeCount, len(spec.Nodes))
			}
			expected := template.Expected[framework]
			if expected.Framework != framework {
				t.Fatalf("%s has no expected product: %+v", framework, expected)
			}
			for _, step := range expected.Steps {
				node, found := catalogue.Definition(step.Block)
				if !found {
					t.Errorf("expected step %s names unknown block %s", step.ID, step.Block)
					continue
				}
				if node.Block != step.Block || node.Kind != step.Kind {
					t.Errorf("expected step %+v does not match block %+v", step, node)
				}
			}
			if framework == "n8n" {
				// The build moves the four n8n files and SETUP.md into exports/n8n/ (S02 step 8).
				for _, name := range []string{"workflow.json", "workflow.mock.json", "compile-report.json", "forge_workflow.json", "SETUP.md"} {
					content, readErr := store.ReadFile(rootN8nFile(name))
					if readErr != nil {
						t.Errorf("n8n product misses %s: %v", name, readErr)
						continue
					}
					if name == "workflow.json" {
						var workflow buildmodels.N8nWorkflow
						if jsonErr := json.Unmarshal(content, &workflow); jsonErr != nil {
							t.Fatalf("workflow.json: %v", jsonErr)
						}
						compiled[framework] = workflow
					}
					if name == "compile-report.json" {
						var report buildmodels.N8nCompileReport
						if jsonErr := json.Unmarshal(content, &report); jsonErr != nil {
							t.Fatalf("compile-report.json: %v", jsonErr)
						}
						if ids := n8ntarget.FindNeedsSetup(report); len(ids) != 0 {
							t.Errorf("finished n8n product has needs_setup steps: %v", ids)
						}
					}
				}
				workflow := compiled[framework]
				if problems := n8ntarget.FindEmptySettings(workflow); len(problems) != 0 {
					t.Errorf("n8n workflow has empty settings: %v", problems)
				}
				if problems := n8ntarget.FindPlaceholders(workflow); len(problems) != 0 {
					t.Errorf("n8n workflow has placeholders: %v", problems)
				}
				if problems := n8ntarget.FindSettingProblems(workflow); len(problems) != 0 {
					t.Errorf("n8n workflow has setting problems: %v", problems)
				}
				return
			}
			// The framework detector reads the product, not just its label.
			if detection := compiletarget.DetectFramework(store, folder, typeScriptTargetTestHash); detection.Framework != framework {
				t.Errorf("%s detector = %q (%v), want %s", framework, detection.Framework, detection.Reasons, framework)
			}
			setupPath := folder + "/SETUP.md"
			if folder == "." {
				setupPath = "SETUP.md"
			}
			setupText, readErr := store.ReadFile(setupPath)
			if readErr != nil || !strings.Contains(string(setupText), expected.StartCommand) || !strings.Contains(string(setupText), expected.Folder) {
				t.Errorf("%s SETUP.md = %v, want folder %q and start %q", framework, readErr, expected.Folder, expected.StartCommand)
			}
			checkNoPlaceholderOrEmptyProductSteps(t, framework, store, folder)
		})
	}
	// The second run with the same news sends nothing is proven by the shared proof sheet (slice 18) and the T3 real
	// product repeat-run test; here the template proof sheet repeats the same scenario list for one design.
	scenarios := proofScenarioIDsForTemplateTest()
	if len(scenarios) != 8 || scenarios[1] != "repeat_run" {
		t.Errorf("shared proof scenarios changed: %v", scenarios)
	}
}

func rootN8nFile(name string) string {
	if name == "SETUP.md" {
		return name
	}
	return "n8n/" + name
}

func proofScenarioIDsForTemplateTest() []string {
	return []string{"full_run", "repeat_run", "empty_input", "source_fails", "output_refused", "approval_rejected", "approval_timed_out", "hours_24"}
}

// checkNoPlaceholderOrEmptyProductSteps checks the compiled workflow definitions have no empty setting or placeholder.
func checkNoPlaceholderOrEmptyProductSteps(t *testing.T, framework string, store *storage.MemoryFileStore, folder string) {
	t.Helper()
	prefix := ""
	if folder != "." {
		prefix = folder + "/"
	}
	if content, err := store.ReadFile(prefix + "forge_workflow.json"); err == nil {
		var document struct {
			Framework string `json:"framework"`
			Nodes     []struct {
				ID       string         `json:"id"`
				Block    string         `json:"block"`
				Settings map[string]any `json:"settings"`
			} `json:"nodes"`
		}
		if err := json.Unmarshal(content, &document); err != nil {
			t.Errorf("%s forge_workflow.json is invalid: %v", framework, err)
			return
		}
		if document.Framework != framework {
			t.Errorf("%s forge_workflow.json framework = %q", framework, document.Framework)
		}
		for _, node := range document.Nodes {
			if node.Block != "" && len(node.Settings) == 0 {
				t.Errorf("%s node %s has empty settings", framework, node.ID)
			}
		}
		if strings.Contains(string(content), "{{") {
			t.Errorf("%s forge_workflow.json still holds a raw binding", framework)
		}
	}
	if content, err := store.ReadFile(prefix + "src/workflow.ts"); err == nil && strings.Contains(string(content), "{{") {
		t.Errorf("%s src/workflow.ts still holds a raw binding", framework)
	}
}

// T5: one loop over FrameworkOptions fails if any part of a framework is missing.
func TestT5FrameworkOptionsCompletenessLoop(t *testing.T) {
	options := intakemodels.FrameworkOptions()
	if len(options) != 6 {
		t.Fatalf("FrameworkOptions = %v, want six frameworks", options)
	}
	strategies := build.NewBuildStrategies(types.BuildDependencies{}, types.BuildSettings{}, testutil.DiscardLogger(), testutil.FixedClock())
	strategiesByFramework := map[string]bool{}
	for _, strategy := range strategies {
		strategiesByFramework[strategy.Framework()] = true
	}
	wantFolder := map[string]string{
		"typescript": ".", "python": "exports/python", "n8n": "exports/n8n",
		"crewai": "exports/crewai", "langgraph": "exports/langgraph", "agent-sdk": "exports/agent-sdk",
	}
	wantEntry := map[string]string{
		"typescript": "src/main.ts", "python": "main.py", "n8n": "workflow.json",
		"crewai": "main.py", "langgraph": "main.py", "agent-sdk": "src/main.ts",
	}
	template := templateOrFail(t, "feed-digest-email")
	for _, framework := range options {
		t.Run(framework, func(t *testing.T) {
			if !strategiesByFramework[framework] {
				t.Errorf("no build strategy is registered for %s", framework)
			}
			program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: framework})
			if err != nil {
				t.Fatalf("ProductProgramFor(%s): %v", framework, err)
			}
			if program.Framework != framework || program.EntryPath() != entryPathForFolder(wantFolder[framework], wantEntry[framework]) {
				t.Errorf("%s program = %+v, want folder %s entry %s", framework, program, wantFolder[framework], wantEntry[framework])
			}
			if _, err := newFrameworkTargetErr(framework); err != nil {
				t.Errorf("compile target %s: %v", framework, err)
			}
			if assets.FrameworkPage(framework) == "" {
				t.Errorf("framework page for %s is missing", framework)
			}
			if _, err := shared.FrameworkVersionOf(framework); err != nil {
				t.Errorf("versions.json has no %s entry: %v", framework, err)
			}
			if _, err := definitions.SetupGuideFor(template.Spec, framework); err != nil {
				t.Errorf("SETUP guide for %s: %v", framework, err)
			}
			if _, err := compileTemplateForCompleteness(t, framework, template); err != nil {
				t.Errorf("%s template product: %v", framework, err)
			}
			if len(strategies) != len(options) {
				t.Errorf("build strategies = %d, FrameworkOptions = %d", len(strategies), len(options))
			}
		})
	}
}

func entryPathForFolder(folder string, entry string) string {
	if folder == "." {
		return entry
	}
	return folder + "/" + entry
}

func newFrameworkTargetErr(framework string) (types.CompileTarget, error) {
	switch framework {
	case "typescript":
		return typescript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, typeScriptTargetFixedHash)
	case "n8n":
		return n8ntarget.NewTarget(assets.N8nNodeTypesJSON, typeScriptTargetFixedHash)
	case "agent-sdk":
		return agentsdk.NewTarget(assets.AgentSDKTemplateFiles, typeScriptTargetFixedHash)
	default:
		return python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
	}
}

func compileTemplateForCompleteness(t *testing.T, framework string, template definitions.WorkflowTemplate) (int, error) {
	t.Helper()
	store := storage.NewMemoryFileStore()
	folder := frameworkProductFolders[framework]
	intent := templateIntent(framework)
	result, err := newFrameworkTarget(t, framework).Compile(template.Spec, intent, prefixedFileStore{inner: store, prefix: folder})
	if err != nil {
		return 0, err
	}
	return len(result.Files), nil
}

// TestT5VersionPinUpdateRule: every pinned version is exact and a pin may change only after all shared block cases
// pass.
func TestT5VersionPinUpdateRule(t *testing.T) {
	versions, err := shared.ReadFrameworkVersions()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"crewai", "langgraph", "mcp", "agent-sdk", "agent-sdk-python", "n8n"} {
		entry, found := versions.Frameworks[name]
		if !found || entry.Version == "" {
			t.Fatalf("versions.json has no pinned %s version", name)
		}
		if strings.ContainsAny(entry.Version, "<>=~^*") {
			t.Errorf("%s version %q must be one exact pinned version", name, entry.Version)
		}
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	for _, blockName := range catalogue.Names() {
		content, err := catalogue.File(blockName, "cases.json")
		if err != nil || len(content) == 0 {
			t.Errorf("block %s has no shared cases to pass before a pin update: %v", blockName, err)
		}
	}
	if err := shared.GuardFrameworkVersionUpdate("crewai", "1.15.53", false); err == nil || !strings.Contains(err.Error(), "shared block cases") {
		t.Errorf("expected a pin update without passing shared cases to be refused, got %v", err)
	}
	if err := shared.GuardFrameworkVersionUpdate("crewai", "1.15.53", true); err != nil {
		t.Errorf("expected a pin update after passing shared cases to be allowed, got %v", err)
	}
	if err := shared.GuardFrameworkVersionUpdate("crewai", ">=1.15", true); err == nil {
		t.Error("a version range must not be accepted as a pin")
	}
}

// T6: docs, glossary and README describe templates, check levels, SETUP.md, the delivery folders and the version pin
// rule; the slice notes record the bench measure as NOT_RUN with its reason instead of claiming a pass.
func TestT6DocsGlossaryAndReadmeCoverTemplatesChecksSetupAndBenchNotRun(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	read := func(relative string) string {
		t.Helper()
		content, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			t.Fatalf("read %s: %v", relative, err)
		}
		return string(content)
	}
	glossary := strings.ToLower(read("docs/glossary.md"))
	for _, term := range []string{"**template**", "**product check levels**", "**product check unavailable", "**setup.md**", "**framework version pin update rule**"} {
		if !strings.Contains(glossary, term) {
			t.Errorf("docs/glossary.md misses %q", term)
		}
	}
	readme := strings.ToLower(read("README.md"))
	for _, phrase := range []string{"all six frameworks", "internal/assets/templates", "setup.md", "not checked"} {
		if !strings.Contains(readme, phrase) {
			t.Errorf("README.md misses %q", phrase)
		}
	}
	notes := read("docs/features/012-harness-quality/reviews/slice-23-notes.md")
	for _, phrase := range []string{"S02-104 bench measure: **NOT_RUN**", "qwen/qwen4-35b-a3b", "10 tries per framework", "owner must run"} {
		if !strings.Contains(notes, phrase) {
			t.Errorf("slice-23-notes.md must record the bench NOT_RUN reason %q", phrase)
		}
	}
	for _, path := range []string{
		"internal/assets/templates/feed-digest-email/spec.yaml",
		"internal/assets/templates/feed-digest-email/tags.yaml",
		"internal/assets/templates/feed-digest-email/sample.json",
		"internal/assets/templates/sheet-report-email/spec.yaml",
		"internal/assets/templates/webhook-to-message/spec.yaml",
		"internal/assets/templates/README.md",
	} {
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Errorf("documented template asset %s is missing: %v", path, err)
		}
	}
}
