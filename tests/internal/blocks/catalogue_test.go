package blocks_test

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"harness_cli/compile-target/blocks"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/testutil"
)

var newsBlocks = []string{
	"trigger.schedule", "trigger.webhook", "feed.read", "http.read", "list.filter", "list.limit", "list.combine",
	"fields.set", "list.new_only", "flow.condition", "email.send", "approval.ask", "log.write", "text.write",
	"agent.task", "code.custom",
}

// T3: the embedded catalogue loads every news block; block.json is the only model file and every block has cases.json.
func TestBlockCatalogueLoadsEveryNewsBlockAndItsFiles(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatalf("loading catalogue: %v", err)
	}
	names := catalogue.Names()
	for _, wanted := range newsBlocks {
		if !contains(names, wanted) {
			t.Errorf("catalogue misses block %s", wanted)
		}
		definition, found := catalogue.Definition(wanted)
		if !found {
			continue
		}
		if definition.Block != wanted || definition.Kind == "" || definition.Says == "" || len(definition.Writers) == 0 {
			t.Errorf("block %s has an incomplete block.json: %+v", wanted, definition)
		}
		for _, fileName := range []string{"node.ts", "python.py", "cases.json"} {
			if content, readErr := catalogue.File(wanted, fileName); readErr != nil || len(content) == 0 {
				t.Errorf("block %s misses %s", wanted, fileName)
			}
		}
	}
	for _, framework := range []string{"typescript", "python", "crewai", "langgraph", "n8n", "agent-sdk"} {
		page := assets.FrameworkPage(framework)
		if page == "" {
			t.Errorf("missing framework page for %s", framework)
		}
	}
	if catalogue.FrameworkSupports("typescript", "trigger.webhook") {
		t.Error("trigger.webhook must not be ready for typescript")
	}
	if !catalogue.FrameworkSupports("n8n", "trigger.webhook") {
		t.Error("trigger.webhook must be ready for n8n")
	}
	if catalogue.FrameworkSupports("typescript", "agent.task") || !catalogue.FrameworkSupports("crewai", "agent.task") {
		t.Error("agent.task support must match the framework table")
	}
}

// T3: a block without cases.json is refused by the catalogue loader.
func TestBlockCatalogueRefusesAMissingCasesFile(t *testing.T) {
	files := fstest.MapFS{
		"blocks/demo/block.json": {Data: []byte(`{"block":"demo","kind":"transform","effects":"none","says":"Demo.","settings":{"type":"object"},"out":{"type":"object"},"example_settings":{},"example_out":{},"writers":["node"]}`)},
		"blocks/demo/node.ts":    {Data: []byte("// node")},
		"blocks/demo/python.py":  {Data: []byte("# python")},
	}
	_, err := definitions.LoadBlockCatalogue(files)
	var invalid *builderrors.ErrBlockCatalogueInvalid
	if !errors.As(err, &invalid) || !strings.Contains(err.Error(), "cases.json") {
		t.Fatalf("expected ErrBlockCatalogueInvalid naming cases.json, got %v", err)
	}
}

// T2: settings are checked against block.json and unsafe bindings or values are refused.
func TestBlockSettingsValidationRefusesBadShapesAndInjections(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	valid := map[string]any{"to": "news@example.com", "subject": "{{ compose.out.subject }}", "body": "Hello"}
	if problems := catalogue.ValidateSettings("email.send", valid); len(problems) != 0 {
		t.Fatalf("expected valid binding settings, got %+v", problems)
	}
	for _, bad := range []string{"{{ $env.SECRET }}", "{{ compose.out.subject }} {{ other }}", "=1+1"} {
		settings := map[string]any{"to": "news@example.com", "subject": bad, "body": "Hello"}
		if problems := catalogue.ValidateSettings("email.send", settings); len(problems) == 0 {
			t.Errorf("expected settings with %q to be refused", bad)
		}
	}
	missing := map[string]any{"to": "news@example.com"}
	if problems := catalogue.ValidateSettings("email.send", missing); len(problems) == 0 {
		t.Error("expected missing settings to be refused")
	}
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func newsStep(node designmodels.SpecNode, framework string) blocks.BlockStep {
	spec := &designmodels.WorkflowSpec{Version: 1, ID: "news-email", Nodes: []designmodels.SpecNode{{ID: "compose", Kind: "transform"}, node}}
	return blocks.BlockStep{Spec: spec, Node: node, Framework: framework, Intent: testutil.NewJobSearchIntent()}
}
