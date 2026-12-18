package build_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

func templateCatalogueOrFail(t *testing.T) definitions.TemplateCatalogue {
	t.Helper()
	catalogue, err := definitions.DefaultTemplateCatalogue()
	if err != nil {
		t.Fatalf("default template catalogue: %v", err)
	}
	return catalogue
}

func templateOrFail(t *testing.T, name string) definitions.WorkflowTemplate {
	t.Helper()
	catalogue := templateCatalogueOrFail(t)
	template, found := catalogue.Template(name)
	if !found {
		t.Fatalf("template %s is missing; have %v", name, catalogue.Names())
	}
	return template
}

func templateSpecForTest(t *testing.T, name string) *designmodels.WorkflowSpec {
	t.Helper()
	return templateOrFail(t, name).Spec
}

func templateIntent(framework string) *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	return intent
}

// T1: templates load and validate blocks-only specs, tags, sample data and one expected product per
// supported template x framework.
func TestTemplateCatalogueLoadsBlocksOnlySpecsTagsSamplesAndExpectedProducts(t *testing.T) {
	catalogue := templateCatalogueOrFail(t)
	wantNames := []string{"feed-digest-email", "sheet-report-email", "webhook-to-message"}
	if got := catalogue.Names(); len(got) != len(wantNames) {
		t.Fatalf("templates = %v, want %v", got, wantNames)
	} else {
		for index, want := range wantNames {
			if got[index] != want {
				t.Fatalf("templates = %v, want %v", got, wantNames)
			}
		}
	}
	blockCatalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	expectedCount := 0
	for _, name := range catalogue.Names() {
		template := templateOrFail(t, name)
		if template.Spec == nil {
			t.Fatalf("%s has no spec", name)
		}
		if template.Spec.ID != name || template.Spec.Target != nil {
			t.Errorf("%s spec id/target = %q/%+v, want the template name and no framework target", name, template.Spec.ID, template.Spec.Target)
		}
		if template.Tags.Title == "" || template.Tags.Description == "" || len(template.Tags.Keywords) == 0 {
			t.Errorf("%s tags are incomplete: %+v", name, template.Tags)
		}
		if template.Tags.WrittenBy != "forge" {
			t.Errorf("%s must be written by Forge, tags say %q", name, template.Tags.WrittenBy)
		}
		if len(template.Sample) == 0 {
			t.Errorf("%s has no sample data", name)
		}
		if len(template.Spec.Nodes) < 2 || len(template.Spec.Edges) == 0 {
			t.Errorf("%s spec has no steps/edges", name)
		}
		supported := map[string]bool{}
		for _, node := range template.Spec.Nodes {
			if node.Block == "" {
				t.Errorf("%s node %s has no block; templates are blocks only", name, node.ID)
				continue
			}
			if _, found := blockCatalogue.Definition(node.Block); !found {
				t.Errorf("%s node %s names unknown block %s", name, node.ID, node.Block)
			}
			if len(node.Settings) == 0 {
				t.Errorf("%s node %s has empty settings", name, node.ID)
			}
			if node.Uses != "" || node.Prompt != "" || node.Human != nil || node.Role != "" || node.Goal != "" || node.Backstory != "" {
				t.Errorf("%s node %s carries framework/body parts; templates are blocks only: %+v", name, node.ID, node)
			}
			for _, framework := range intakemodels.FrameworkOptions() {
				if blockCatalogue.FrameworkSupports(framework, node.Block) {
					supported[framework] = true
				}
			}
		}
		// Every framework must support every block of a supported template.
		actualSupported := []string{}
		for _, framework := range intakemodels.FrameworkOptions() {
			allBlocks := true
			for _, node := range template.Spec.Nodes {
				if !blockCatalogue.FrameworkSupports(framework, node.Block) {
					allBlocks = false
					break
				}
			}
			if allBlocks {
				actualSupported = append(actualSupported, framework)
				if _, found := template.Expected[framework]; !found {
					t.Errorf("%s has no expected product for %s", name, framework)
				}
				if _, statErr := fs.Stat(assets.TemplateFiles, "templates/"+name+"/expected/"+framework+".json"); statErr != nil {
					t.Errorf("%s expected file for %s is missing: %v", name, framework, statErr)
				}
			} else if _, found := template.Expected[framework]; found {
				t.Errorf("%s has an expected product for unsupported framework %s", name, framework)
			}
		}
		if len(actualSupported) == 0 {
			t.Errorf("%s has no supported framework", name)
		}
		if name == "webhook-to-message" {
			if len(template.Expected) != 1 || actualSupported[0] != "n8n" {
				t.Errorf("webhook-to-message must support n8n only for now, got expected %v supported %v", len(template.Expected), actualSupported)
			}
		} else if len(actualSupported) != len(intakemodels.FrameworkOptions()) {
			t.Errorf("%s must support all six frameworks, got %v", name, actualSupported)
		}
		expectedCount += len(template.Expected)
		for framework, expected := range template.Expected {
			if expected.Framework != framework || expected.Folder == "" || expected.StartCommand == "" || expected.EntryFile == "" || len(expected.Steps) != len(template.Spec.Nodes) {
				t.Errorf("%s/%s expected product is incomplete: %+v", name, framework, expected)
			}
			for index, step := range expected.Steps {
				node := template.Spec.Nodes[index]
				if step.ID != node.ID || step.Block != node.Block || step.Kind != node.Kind {
					t.Errorf("%s/%s expected step %d = %+v, spec node %+v", name, framework, index, step, node)
				}
			}
			if problems := definitions.BlockProblems(template.Spec, framework); len(problems) != 0 {
				t.Errorf("%s/%s block problems: %+v", name, framework, problems)
			}
		}
	}
	if expectedCount != 13 {
		t.Errorf("expected 13 template products (6+6+1), got %d", expectedCount)
	}
	webhook := templateOrFail(t, "webhook-to-message")
	for _, framework := range []string{"typescript", "python", "crewai", "langgraph", "agent-sdk"} {
		problems := definitions.BlockProblems(webhook.Spec, framework)
		if len(problems) == 0 {
			t.Errorf("webhook-to-message must refuse %s until webhook writers exist", framework)
			continue
		}
		var notForFramework *builderrors.ErrBlockNotForFramework
		if !errors.As(problems[0].Refusal, &notForFramework) || strings.Join(notForFramework.Supporting, ",") != "n8n" {
			t.Errorf("webhook-to-message %s refusal = %v, want ErrBlockNotForFramework naming n8n", framework, problems[0].Refusal)
		}
	}
}

// T1: broken template files are refused; the embedded templates are Forge's own files.
func TestTemplateCatalogueRefusesBrokenTemplatesAndTemplatesAreForgeOwned(t *testing.T) {
	t.Run("missing expected product", func(t *testing.T) {
		files := templateMapFS(t)
		delete(files, "templates/feed-digest-email/expected/typescript.json")
		_, err := definitions.LoadTemplateCatalogue(files)
		var invalid *builderrors.ErrTemplateInvalid
		if !errors.As(err, &invalid) {
			t.Fatalf("expected ErrTemplateInvalid for a missing expected product, got %v", err)
		}
	})
	t.Run("non-block node", func(t *testing.T) {
		files := templateMapFS(t)
		content := string(files["templates/feed-digest-email/spec.yaml"].Data)
		content = strings.Replace(content, "    block: feed.read", "    uses: mcp:rss/list_items\n    block: feed.read", 1)
		files["templates/feed-digest-email/spec.yaml"] = &fstest.MapFile{Data: []byte(content)}
		_, err := definitions.LoadTemplateCatalogue(files)
		var invalid *builderrors.ErrTemplateInvalid
		if !errors.As(err, &invalid) {
			t.Fatalf("expected ErrTemplateInvalid for a node without blocks-only shape, got %v", err)
		}
	})
	t.Run("framework target in template spec", func(t *testing.T) {
		files := templateMapFS(t)
		content := string(files["templates/feed-digest-email/spec.yaml"].Data)
		content = strings.Replace(content, "intent: .forge/intent.yaml", "intent: .forge/intent.yaml\ntarget:\n  framework: typescript", 1)
		files["templates/feed-digest-email/spec.yaml"] = &fstest.MapFile{Data: []byte(content)}
		_, err := definitions.LoadTemplateCatalogue(files)
		var invalid *builderrors.ErrTemplateInvalid
		if !errors.As(err, &invalid) {
			t.Fatalf("expected ErrTemplateInvalid for a framework-specific template, got %v", err)
		}
	})
	// No template writer accepts a model output: the loader only reads embedded Forge files.
	for _, source := range []string{
		filepath.Join("internal", "assets", "template_assets.go"),
	} {
		textBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", source))
		if err != nil {
			t.Fatalf("read %s: %v", source, err)
		}
		text := string(textBytes)
		if !strings.Contains(text, "//go:embed all:templates") {
			t.Errorf("%s must embed Forge's own templates", source)
		}
	}
}

func templateMapFS(t *testing.T) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	err := fs.WalkDir(assets.TemplateFiles, ".", func(filePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		content, readErr := fs.ReadFile(assets.TemplateFiles, filePath)
		if readErr != nil {
			return readErr
		}
		files[filePath] = &fstest.MapFile{Data: content}
		return nil
	})
	if err != nil {
		t.Fatalf("walk template assets: %v", err)
	}
	return files
}

// T4: SETUP.md is written from block data, accounts are in order, switch-on steps are framework-specific,
// folders and start commands match the delivery table, and no secret values appear.
func TestSetupGuideIsWrittenFromBlockDataForEveryFramework(t *testing.T) {
	feedSpec := templateSpecForTest(t, "feed-digest-email")
	scanner := shared.NewSecretScanner()
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			guide, err := definitions.SetupGuideFor(feedSpec, framework)
			if err != nil {
				t.Fatalf("SetupGuideFor: %v", err)
			}
			if matches := scanner.FindLiteralSecrets(guide); len(matches) != 0 {
				t.Errorf("SETUP.md must hold no secret values, found %d", len(matches))
			}
			gmail := strings.Index(guide, "Gmail")
			openRouter := strings.Index(guide, "OpenRouter")
			n8n := strings.Index(guide, "n8n account")
			if gmail < 0 || openRouter < 0 || gmail > openRouter {
				t.Errorf("accounts must list Gmail then OpenRouter, got Gmail=%d OpenRouter=%d\n%s", gmail, openRouter, guide)
			}
			if framework == "n8n" {
				if n8n < 0 || openRouter > n8n {
					t.Errorf("n8n account must come after Gmail and OpenRouter, got %d\n%s", n8n, guide)
				}
			} else if n8n >= 0 {
				t.Errorf("non-n8n guide must not ask for an n8n account:\n%s", guide)
			}
			switch framework {
			case "typescript":
				for _, wanted := range []string{"project root", "npm start", "while the computer is on"} {
					if !strings.Contains(guide, wanted) {
						t.Errorf("typescript guide misses %q:\n%s", wanted, guide)
					}
				}
			case "python", "crewai", "langgraph":
				for _, wanted := range []string{"exports/" + framework + "/", "main.py --run-once", "local environment", "while the computer is on"} {
					if !strings.Contains(guide, wanted) {
						t.Errorf("%s guide misses %q:\n%s", framework, wanted, guide)
					}
				}
			case "n8n":
				for _, wanted := range []string{"exports/n8n/", "workflow.json", "activate"} {
					if !strings.Contains(guide, wanted) {
						t.Errorf("n8n guide misses %q:\n%s", wanted, guide)
					}
				}
				if strings.Contains(guide, "exports/n8n/n8n") {
					t.Errorf("n8n guide must use exports/n8n/, not the old exports/n8n/n8n/:\n%s", guide)
				}
			case "agent-sdk":
				for _, wanted := range []string{"exports/agent-sdk/", "npm start", "while the computer is on"} {
					if !strings.Contains(guide, wanted) {
						t.Errorf("agent-sdk guide misses %q:\n%s", wanted, guide)
					}
				}
			}
			manualIndex := strings.Index(guide, "What only you can do")
			if manualIndex < 0 {
				t.Fatalf("setup guide has no manual list:\n%s", guide)
			}
			manual := guide[manualIndex:]
			if len(strings.Split(strings.TrimSpace(manual), "\n")) > 7 {
				t.Errorf("the manual list must be short:\n%s", manual)
			}
		})
	}
	webhookSpec := templateSpecForTest(t, "webhook-to-message")
	guide, err := definitions.SetupGuideFor(webhookSpec, "n8n")
	if err != nil {
		t.Fatalf("webhook n8n SetupGuideFor: %v", err)
	}
	if strings.Contains(guide, "OpenRouter") {
		t.Errorf("webhook-to-message has no AI block, so it must not ask for OpenRouter:\n%s", guide)
	}
	if !strings.Contains(guide, "Gmail") || !strings.Contains(guide, "n8n account") || !strings.Contains(guide, "activate") {
		t.Errorf("webhook n8n guide misses Gmail, n8n account or activation:\n%s", guide)
	}
}

// T4: every compiled product carries SETUP.md in its delivery folder with the right start step.
func TestCompiledProductsCarrySetupGuideInTheirDeliveryFolder(t *testing.T) {
	spec := templateSpecForTest(t, "feed-digest-email")
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			store := storage.NewMemoryFileStore()
			intent := templateIntent(framework)
			folder := frameworkProductFolders[framework]
			var compileErr error
			if framework == "n8n" {
				_, compileErr = newFrameworkTarget(t, framework).Compile(spec, intent, store)
			} else {
				_, compileErr = newFrameworkTarget(t, framework).Compile(spec, intent, prefixedFileStore{inner: store, prefix: folder})
			}
			if compileErr != nil {
				t.Fatalf("compile template for %s: %v", framework, compileErr)
			}
			setupPath := "SETUP.md"
			if framework != "n8n" && folder != "." {
				setupPath = folder + "/SETUP.md"
			}
			content, err := store.ReadFile(setupPath)
			if err != nil {
				t.Fatalf("%s product has no %s: %v", framework, setupPath, err)
			}
			want := map[string]string{
				"typescript": "npm start", "python": "main.py --run-once", "crewai": "main.py --run-once",
				"langgraph": "main.py --run-once", "n8n": "workflow.json", "agent-sdk": "npm start",
			}[framework]
			if !strings.Contains(string(content), want) {
				t.Errorf("%s SETUP.md misses %q:\n%s", framework, want, content)
			}
			if framework == "n8n" {
				if _, err := store.ReadFile("workflow.json"); err == nil {
					t.Error("n8n target must write its workflow under n8n/, not the root")
				}
				if _, err := store.ReadFile("n8n/workflow.json"); err != nil {
					t.Errorf("n8n target misses n8n/workflow.json: %v", err)
				}
			}
		})
	}
}
