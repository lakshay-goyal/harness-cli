package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// F03: when the Agent SDK environment turns not ready after the final compile, the export is not checked, has
// BuiltNotRun true and its reason says "not checked: ".
func TestFixF03AgentSDKFinalEnvironmentNotReadyClearsCheckedAndPrefixesReason(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk", Hosting: sharedmodels.HostingThisComputer}
	fixture.environmentService = &testutil.FakeProductEnvironmentService{
		Prepared: types.ProductEnvironment{Status: types.ProductEnvironmentReady},
		Checked:  types.ProductEnvironment{Status: types.ProductEnvironmentNotReady, Reason: "its packages are not installed"},
	}
	result, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, nil))
	var notRun *builderrors.ErrBuiltNotRun
	if !errors.As(err, &notRun) {
		t.Fatalf("expected ErrBuiltNotRun after final environment became not ready, got %v", err)
	}
	if result.Export.Checked || !result.Export.BuiltNotRun || !strings.HasPrefix(result.Export.NotRunReason, "not checked: ") {
		t.Errorf("final non-ready export must be unchecked with not checked reason, got %+v", result.Export)
	}
}

// F03: a Python-family product whose framework is not available is not checked even when its environment is ready.
func TestFixF03PythonUnavailableFrameworkIsNotChecked(t *testing.T) {
	runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(pythonEnvironmentCheckLine("crewai", false, "") + "\n")}}
	compileService := compileWithOutputStore(t, runner, storage.NewMemoryFileStore(), nil)
	result, err := compileService.Compile(context.Background(), "crewai", "/project/exports/crewai")
	if err != nil {
		t.Fatalf("compile must finish as not checked, not fail: %v", err)
	}
	if result.Checked || !result.BuiltNotRun || !strings.HasPrefix(result.NotRunReason, "not checked: ") {
		t.Errorf("framework_available:false must be not checked with reason, got %+v", result)
	}
}

// F10 + validator minor: setup guide refuses a missing spec with invalid input (not template invalid), and the
// template loader refuses placeholder settings.
func TestFixF10SetupGuideMissingSpecAndTemplatePlaceholder(t *testing.T) {
	_, err := definitions.SetupGuideFor(nil, "typescript")
	var invalidInput *sharederrors.ErrInvalidInput
	var templateInvalid *builderrors.ErrTemplateInvalid
	if !errors.As(err, &invalidInput) || errors.As(err, &templateInvalid) {
		t.Errorf("SetupGuideFor(nil) must be ErrInvalidInput, got %v", err)
	}
	spec := templateSpecForTest(t, "feed-digest-email")
	_, err = definitions.SetupGuideFor(spec, "ruby")
	if !errors.As(err, &invalidInput) || errors.As(err, &templateInvalid) {
		t.Errorf("SetupGuideFor(unknown framework) must be ErrInvalidInput, got %v", err)
	}
	files := templateMapFS(t)
	content := string(files["templates/feed-digest-email/spec.yaml"].Data)
	content = strings.Replace(content, "prompt: Summarise the new AI news items in three short bullets.", "prompt: Write the prompt for write_digest here.", 1)
	if content == string(files["templates/feed-digest-email/spec.yaml"].Data) {
		t.Fatal("feed template spec has no prompt line to replace")
	}
	files["templates/feed-digest-email/spec.yaml"] = &fstest.MapFile{Data: []byte(content)}
	_, err = definitions.LoadTemplateCatalogue(files)
	if !errors.As(err, &templateInvalid) {
		t.Errorf("template with a placeholder prompt setting must be refused with ErrTemplateInvalid, got %v", err)
	}
}

// F07: pin updates reject vague strings such as latest, and the notes document the owner-only update path.
func TestFixF07VersionPinGuardRejectsVagueStringsAndDocumentsOwnerCheck(t *testing.T) {
	for _, bad := range []string{"", "latest", "1.x", ">=1.15", "1.15.52 beta", "^1.15.52", "1"} {
		if err := shared.GuardFrameworkVersionUpdate("crewai", bad, true); err == nil {
			t.Errorf("pin update accepted vague version %q", bad)
		}
	}
	for _, good := range []string{"1.15.53", "0.3.333", "2.50.15", "1.15.53-rc.1"} {
		if err := shared.GuardFrameworkVersionUpdate("crewai", good, true); err != nil {
			t.Errorf("pin update rejected exact version %q: %v", good, err)
		}
	}
	root := filepath.Join("..", "..", "..", "..")
	notes, err := os.ReadFile(filepath.Join(root, "docs", "features", "012-harness-quality", "reviews", "slice-23-notes.md"))
	if err != nil {
		t.Fatal(err)
	}
	lowered := strings.ToLower(string(notes))
	for _, phrase := range []string{"owner", "guardframeworkversionupdate", "shared cases"} {
		if !strings.Contains(lowered, phrase) {
			t.Errorf("slice notes must document the owner pin-update check %q", phrase)
		}
	}
}

// F05: expected/<fw>.json is compared with an actually built delivery layout (including direct n8n build) and
// SETUP.md, and the repeat proof runs (or says not checked) per supported framework.
func TestFixF05ExpectedProductsMatchActualDeliveryAndRepeatProof(t *testing.T) {
	catalogue := templateCatalogueOrFail(t)
	for _, templateName := range catalogue.Names() {
		template := templateOrFail(t, templateName)
		for _, framework := range []string{"typescript", "python", "crewai", "langgraph", "agent-sdk", "n8n"} {
			expected, found := template.Expected[framework]
			if !found {
				continue
			}
			t.Run(templateName+"/"+framework, func(t *testing.T) {
				productDirectory := t.TempDir()
				var store types.FileStore
				if framework == "n8n" {
					store = buildTemplateN8nDirect(t, template)
				} else {
					localStore := storage.NewLocalFileStore(productDirectory)
					compileTemplateProductForFix(t, framework, template, productDirectory)
					store = localStore
				}
				if expected.Framework != framework {
					t.Fatalf("expected framework = %q, want %s", expected.Framework, framework)
				}
				entryPath := entryPathForFolder(expected.Folder, expected.EntryFile)
				if exists, err := store.FileExists(entryPath); err != nil || !exists {
					t.Errorf("expected entry file %s is missing in the built product (err %v)", entryPath, err)
				}
				setupPath := entryPathForFolder(expected.Folder, definitions.SetupGuideFile)
				setupContent, err := store.ReadFile(setupPath)
				if err != nil {
					t.Fatalf("expected SETUP.md at %s: %v", setupPath, err)
				}
				setupText := strings.ReplaceAll(string(setupContent), "`", "")
				if !strings.Contains(setupText, expected.StartCommand) {
					t.Errorf("%s SETUP.md misses start command %q:\n%s", framework, expected.StartCommand, setupContent)
				}
				if !strings.Contains(setupText, expected.Folder) {
					t.Errorf("%s SETUP.md misses folder %q:\n%s", framework, expected.Folder, setupContent)
				}
				if !strings.Contains(strings.ToLower(setupText), strings.ToLower(expected.SwitchOn)) {
					t.Errorf("%s SETUP.md misses switch-on word %q:\n%s", framework, expected.SwitchOn, setupContent)
				}
				lastAccountIndex := -1
				for _, account := range expected.Accounts {
					index := strings.Index(setupText, "**"+account+"**")
					if index < 0 || index <= lastAccountIndex {
						t.Errorf("%s SETUP.md accounts are missing or out of order at %q:\n%s", framework, account, setupContent)
						break
					}
					lastAccountIndex = index
				}
				assertActualProductStepsMatchExpected(t, framework, store, expected)
				if templateName == "feed-digest-email" {
					t.Run("repeat-proof", func(t *testing.T) {
						runTemplateRepeatProofOrSkip(t, framework, productDirectory)
					})
				}
			})
		}
	}
}

// buildTemplateN8nDirect runs the real direct n8n build strategy into exports/n8n/.
func buildTemplateN8nDirect(t *testing.T, template definitions.WorkflowTemplate) types.FileStore {
	t.Helper()
	fixture := newBuildServiceFixture(t, template.Spec)
	fixture.intentService.intent = templateIntent("n8n")
	realCompile := &n8nRealCompileService{t: t, store: fixture.projectStore, spec: template.Spec, intent: fixture.intentService.intent, hash: nodeBodyTestSpecHash}
	strategies := buildNewStrategiesWithCompile(fixture, realCompile)
	dependencies := directBuildDependencies(fixture, strategies, nil)
	dependencies.CompileService = realCompile
	if _, err := directBuildRun(fixture, dependencies); err != nil {
		t.Fatalf("direct n8n build of template: %v", err)
	}
	return fixture.projectStore
}

// compileTemplateProductForFix compiles the template into its delivery layout under projectDirectory.
func compileTemplateProductForFix(t *testing.T, framework string, template definitions.WorkflowTemplate, projectDirectory string) {
	t.Helper()
	outputDirectory := projectDirectory
	if framework != "typescript" {
		outputDirectory = filepath.Join(projectDirectory, "exports", framework)
	}
	if _, err := newFrameworkTarget(t, framework).Compile(template.Spec, templateIntent(framework), storage.NewLocalFileStore(outputDirectory)); err != nil {
		t.Fatalf("compile %s template product: %v", framework, err)
	}
}

// assertActualProductStepsMatchExpected compares the built product's actual steps with expected/<fw>.json.
func assertActualProductStepsMatchExpected(t *testing.T, framework string, store types.FileStore, expected definitions.TemplateExpected) {
	t.Helper()
	prefix := ""
	if expected.Folder != "." {
		prefix = expected.Folder + "/"
	}
	switch framework {
	case "python", "crewai", "langgraph":
		content, err := store.ReadFile(prefix + "forge_workflow.json")
		if err != nil {
			t.Fatalf("read forge_workflow.json: %v", err)
		}
		var document struct {
			Nodes []struct {
				ID    string `json:"id"`
				Kind  string `json:"kind"`
				Block string `json:"block"`
			} `json:"nodes"`
		}
		if err := json.Unmarshal(content, &document); err != nil {
			t.Fatalf("decode forge_workflow.json: %v", err)
		}
		if len(document.Nodes) != len(expected.Steps) {
			t.Fatalf("%s actual steps = %d, expected %d", framework, len(document.Nodes), len(expected.Steps))
		}
		for index, step := range expected.Steps {
			actual := document.Nodes[index]
			if actual.ID != step.ID || actual.Kind != step.Kind || actual.Block != step.Block {
				t.Errorf("%s actual step %d = %+v, expected %+v", framework, index, actual, step)
			}
		}
	case "typescript", "agent-sdk":
		for _, step := range expected.Steps {
			nodePath := prefix + "src/nodes/" + step.ID + "/node.ts"
			content, err := store.ReadFile(nodePath)
			if err != nil {
				t.Errorf("%s actual product misses step file %s: %v", framework, nodePath, err)
				continue
			}
			if !strings.Contains(string(content), `block: "`+step.Block+`"`) {
				t.Errorf("%s step %s node.ts does not name block %s", framework, step.ID, step.Block)
			}
		}
	case "n8n":
		content, err := store.ReadFile(prefix + "workflow.json")
		if err != nil {
			t.Fatalf("read n8n workflow.json: %v", err)
		}
		var workflow struct {
			Nodes []struct {
				Name string `json:"name"`
			} `json:"nodes"`
		}
		if err := json.Unmarshal(content, &workflow); err != nil {
			t.Fatalf("decode workflow.json: %v", err)
		}
		names := map[string]bool{}
		for _, node := range workflow.Nodes {
			names[node.Name] = true
		}
		for _, step := range expected.Steps {
			if !names[step.ID] {
				t.Errorf("n8n actual workflow misses step %s", step.ID)
			}
		}
	}
}

// runTemplateRepeatProofOrSkip runs the real product proof repeat scenario for TS/Python, or says not checked when
// the framework package/container is absent from this machine; a missing package never counts as passed.
func runTemplateRepeatProofOrSkip(t *testing.T, framework string, projectDirectory string) {
	t.Helper()
	caseDocument := map[string]any{
		"schema_version": 1, "id": "proof-repeat-run", "nodes_total": len(templateSpecForTest(t, "feed-digest-email").Nodes),
		"runs": []any{
			map[string]any{"run_id": "run-20270104T090000-000001", "now": "2027-01-04T09:00:00Z"},
			map[string]any{"run_id": "run-20270104T100000-000002", "now": "2027-01-04T10:00:00Z"},
		},
		"answers": map[string]any{
			"connectors": map[string]any{"gmail.send": []any{map[string]any{"returns": map[string]any{"message_id": "m-1", "sent": true}}}},
			"models":     map[string]any{"*": []any{map[string]any{"returns": map[string]any{"text": "Summary", "json": map[string]any{"text": "Summary"}}}}},
			"feeds":      map[string]any{"*": map[string]any{"status": 200, "headers": map[string]any{"content-type": "application/rss+xml"}, "body": `<rss version="2.0"><channel><item><title>Sample</title><link>https://example.com/news/1</link></item></channel></rss>`}},
			"approval":   "approved",
		},
	}
	casePath := filepath.Join(t.TempDir(), "repeat-case.json")
	encoded, err := json.Marshal(caseDocument)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(casePath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	var command *exec.Cmd
	switch framework {
	case "typescript":
		nodeCommand := typeScriptNodeCommandOrSkip(t)
		command = exec.CommandContext(t.Context(), nodeCommand, "src/main.ts", "--proof", casePath)
		command.Dir = projectDirectory
	case "python":
		pythonCommand := fixPythonCommandOrSkip(t)
		command = exec.CommandContext(t.Context(), pythonCommand, "main.py", "--proof", casePath)
		command.Dir = filepath.Join(projectDirectory, "exports", "python")
	default:
		if framework == "crewai" || framework == "langgraph" {
			pythonCommand := fixPythonCommandOrSkip(t)
			module := framework
			if err := exec.CommandContext(t.Context(), pythonCommand, "-c", "import importlib.util; raise SystemExit(0 if importlib.util.find_spec('"+module+"') is not None else 1)").Run(); err != nil {
				t.Skip("not checked: " + framework + " is not installed")
			}
			command = exec.CommandContext(t.Context(), pythonCommand, "main.py", "--proof", casePath)
			command.Dir = filepath.Join(projectDirectory, "exports", framework)
		} else {
			t.Skip("not checked: " + framework + " repeat proof requires its real package or pinned container, which is not available here")
		}
	}
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("%s repeat proof failed: %v\nstdout:\n%s\nstderr:\n%s", framework, err, stdout.String(), stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	var line map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &line); err != nil {
		t.Fatalf("%s proof output is not JSON: %v\n%s", framework, err, stdout.String())
	}
	runs, _ := line["runs"].([]any)
	if len(runs) != 2 {
		t.Fatalf("%s repeat proof expected two runs, got %v", framework, line)
	}
	firstSends, _ := runs[0].(map[string]any)["sends"].([]any)
	secondSends, _ := runs[1].(map[string]any)["sends"].([]any)
	if len(firstSends) == 0 {
		t.Errorf("%s first run should record a send, got %v", framework, runs[0])
	}
	if len(secondSends) != 0 {
		t.Errorf("%s second run with the same news must send nothing, got %v", framework, secondSends)
	}
}

func fixPythonCommandOrSkip(t *testing.T) string {
	t.Helper()
	command := strings.TrimSpace(os.Getenv("FORGE_PYTHON_COMMAND"))
	if command == "" {
		command = strings.TrimSpace(os.Getenv("FORGE_TEST_PYTHON"))
	}
	if command == "" {
		command = "python3"
	}
	if err := exec.CommandContext(t.Context(), command, "-c", "import sys; raise SystemExit(0 if sys.version_info >= (3, 11) else 1)").Run(); err != nil {
		t.Skip("not checked: python >= 3.11 is not available")
	}
	return command
}
