package blocks_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/compile-target/blocks"
	"harness_cli/compile-target/definitions"
	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
)

// T2: every n8n block writer emits real settings, the verified type version, no empty setting and mapped status.
func TestN8nWriterUsesVerifiedVersionsAndRealSettingsForEveryBlock(t *testing.T) {
	catalogue, err := loadCatalogue(t)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := newWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]struct {
		nodeType string
		version  float64
		params   []string
	}{
		"trigger.schedule": {"n8n-nodes-base.scheduleTrigger", 1.2, []string{"rule"}},
		"trigger.webhook":  {"n8n-nodes-base.webhook", 2, []string{"path", "httpMethod"}},
		"feed.read":        {"n8n-nodes-base.rssFeedRead", 1.2, []string{"url"}},
		"http.read":        {"n8n-nodes-base.httpRequest", 4.2, []string{"method", "url"}},
		"list.filter":      {"n8n-nodes-base.filter", 2.2, []string{"conditions"}},
		"flow.condition":   {"n8n-nodes-base.if", 2.2, []string{"conditions"}},
		"list.limit":       {"n8n-nodes-base.limit", 1, []string{"maxItems", "keep"}},
		"list.combine":     {"n8n-nodes-base.aggregate", 1, []string{"aggregate"}},
		"fields.set":       {"n8n-nodes-base.set", 3.4, []string{"assignments"}},
		"list.new_only":    {"n8n-nodes-base.removeDuplicates", 2, []string{"operation", "logic", "dedupeValue"}},
		"email.send":       {"n8n-nodes-base.gmail", 2.2, []string{"operation", "sendTo", "subject", "emailType", "message"}},
		"approval.ask":     {"n8n-nodes-base.gmail", 2.2, []string{"operation", "responseType", "options"}},
		"log.write":        {"n8n-nodes-base.dataTable", 1, []string{"resource", "operation", "dataTableId", "columns"}},
		"text.write":       {"@n8n/n8n-nodes-langchain.chainLlm", 1.4, []string{"promptType", "text"}},
		"code.custom":      {"n8n-nodes-base.code", 2, []string{"jsCode"}},
	}
	for blockName, want := range expected {
		definition, _ := catalogue.Definition(blockName)
		settings := catalogue.ExampleSettingsFor(blockName, "n8n")
		if definition.Kind == "" {
			t.Fatalf("missing definition %s", blockName)
		}
		step := blocksStep(blockName, definition.Kind, settings)
		output := newN8nOutput()
		if err := writer.Write(step, output); err != nil {
			t.Errorf("%s: %v", blockName, err)
			continue
		}
		produced := output.N8nNodes[0]
		if produced.Main.Type != want.nodeType || produced.Main.TypeVersion != want.version {
			t.Errorf("%s: got type %s version %v, want %s %v", blockName, produced.Main.Type, produced.Main.TypeVersion, want.nodeType, want.version)
		}
		if produced.Report.Status != buildmodels.N8nNodeStatusMapped {
			t.Errorf("%s: status = %q, want mapped", blockName, produced.Report.Status)
		}
		for _, parameter := range want.params {
			if _, exists := produced.Main.Parameters[parameter]; !exists {
				t.Errorf("%s: missing parameter %s in %+v", blockName, parameter, produced.Main.Parameters)
			}
		}
		workflow := buildmodels.N8nWorkflow{Nodes: []buildmodels.N8nNode{produced.Main}}
		if produced.Model != nil {
			workflow.Nodes = append(workflow.Nodes, *produced.Model)
			if produced.Model.Type != "@n8n/n8n-nodes-langchain.lmChatOpenRouter" || produced.Model.TypeVersion != 1 || produced.Model.Credentials["openRouterApi"].Name == "" {
				t.Errorf("text.write model node = %+v", produced.Model)
			}
		}
		if problems := n8ntarget.FindEmptySettings(workflow); len(problems) != 0 {
			t.Errorf("%s: empty settings %v", blockName, problems)
		}
	}
}

// T3: the block cases.json files are the same shared settings the n8n writer accepts (no case with an error breaks
// the writer, and every valid case maps to a node without empty settings).
func TestN8nWriterAcceptsTheSharedBlockCases(t *testing.T) {
	catalogue, err := loadCatalogue(t)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := newWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, blockName := range catalogue.Names() {
		if !catalogue.FrameworkSupports("n8n", blockName) {
			continue
		}
		raw, err := catalogue.File(blockName, "cases.json")
		if err != nil {
			t.Fatalf("%s cases: %v", blockName, err)
		}
		var document struct {
			Cases []struct {
				Name        string         `json:"name"`
				Settings    map[string]any `json:"settings"`
				ExpectError string         `json:"expect_error"`
			} `json:"cases"`
		}
		if err := json.Unmarshal(raw, &document); err != nil {
			t.Fatalf("%s cases: %v", blockName, err)
		}
		definition, _ := catalogue.Definition(blockName)
		for _, testCase := range document.Cases {
			if testCase.ExpectError != "" || len(testCase.Settings) == 0 {
				continue
			}
			if problems := catalogue.ValidateSettings(blockName, testCase.Settings); len(problems) != 0 {
				continue
			}
			if blockName == "code.custom" && definitions.CodeCustomLanguageProblem("n8n", testCase.Settings) != nil {
				continue // shared source example is TypeScript; the n8n example uses JavaScript (tested above)
			}
			output := newN8nOutput()
			step := blocksStep(blockName, definition.Kind, testCase.Settings)
			if err := writer.Write(step, output); err != nil {
				t.Errorf("%s case %q: n8n writer refused a shared case: %v", blockName, testCase.Name, err)
				continue
			}
			workflow := buildmodels.N8nWorkflow{Nodes: []buildmodels.N8nNode{output.N8nNodes[0].Main}}
			if output.N8nNodes[0].Model != nil {
				workflow.Nodes = append(workflow.Nodes, *output.N8nNodes[0].Model)
			}
			if problems := n8ntarget.FindEmptySettings(workflow); len(problems) != 0 {
				t.Errorf("%s case %q: empty settings %v", blockName, testCase.Name, problems)
			}
			checked++
		}
	}
	if checked < 10 {
		t.Errorf("expected at least 10 shared n8n block cases checked, got %d", checked)
	}
}

// T3: scripts/check_n8n_catalogue checks names, versions and required settings against a developer-provided n8n
// file; no n8n nodes.json or generated file is stored in Forge, and ADR 0012 records the pinned container/legal action.
func TestN8nCatalogueScriptAndLicenceHandling(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	script := filepath.Join(root, "scripts", "check_n8n_catalogue")
	var catalogue buildmodels.N8nNodeTypeCatalog
	if err := json.Unmarshal(assets.N8nNodeTypesJSON, &catalogue); err != nil {
		t.Fatal(err)
	}
	// Build a minimal developer-provided n8n nodes file from our own catalogue (only the test fixture).
	nodes := []map[string]any{}
	for _, entry := range catalogue.Nodes {
		nodes = append(nodes, n8nFixtureNode(entry.Type, entry.TypeVersion, entry.RequiredSettings))
	}
	for _, entry := range catalogue.Connectors {
		nodes = append(nodes, n8nFixtureNode(entry.Type, entry.TypeVersion, entry.RequiredSettings))
	}
	fixturePath := filepath.Join(t.TempDir(), "nodes.json")
	writeJSONFile(t, fixturePath, nodes)
	output, err := exec.Command("sh", script, fixturePath).CombinedOutput()
	if err != nil {
		t.Fatalf("check_n8n_catalogue failed on a matching file: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "ok:") {
		t.Errorf("expected ok output, got %s", output)
	}

	// Break one node's required setting and one version; the script must report both and fail.
	nodes[0]["properties"] = []any{}
	nodes[1]["version"] = 99.9
	brokenPath := filepath.Join(t.TempDir(), "broken.json")
	writeJSONFile(t, brokenPath, nodes)
	brokenOutput, err := exec.Command("sh", script, brokenPath).CombinedOutput()
	if err == nil {
		t.Fatalf("check_n8n_catalogue must fail on a mismatching file:\n%s", brokenOutput)
	}
	if !strings.Contains(string(brokenOutput), "required setting") || !strings.Contains(string(brokenOutput), "type_version") {
		t.Errorf("expected required setting and version problems, got %s", brokenOutput)
	}

	// Licence: no nodes.json or generated n8n file copied into Forge's assets.
	entries, err := os.ReadDir(filepath.Join(root, "internal", "assets", "n8n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "node_types.json" {
		names := []string{}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Errorf("internal/assets/n8n must hold only Forge's own node_types.json, got %v", names)
	}
	adr, err := os.ReadFile(filepath.Join(root, "docs", "decisions", "0012-n8n-temporary-container.md"))
	if err != nil {
		t.Fatalf("ADR 0012 missing: %v", err)
	}
	for _, wanted := range []string{"2.50.14", "--network none", "not checked", "check_n8n_catalogue", "legal"} {
		if !strings.Contains(string(adr), wanted) {
			t.Errorf("ADR 0012 must name %q", wanted)
		}
	}
	readme, err := os.ReadFile(filepath.Join(root, "docs", "decisions", "README.md"))
	if err != nil || !strings.Contains(string(readme), "0012-n8n-temporary-container.md") {
		t.Errorf("docs/decisions/README.md must list ADR 0012: %v", err)
	}
	for _, forbidden := range []string{"nodes.json"} {
		if _, err := os.Stat(filepath.Join(root, "internal", "assets", "n8n", forbidden)); err == nil {
			t.Errorf("Forge must not store %s", forbidden)
		}
	}
}

func n8nFixtureNode(nodeType string, version float64, requiredSettings []string) map[string]any {
	properties := []any{}
	for _, name := range requiredSettings {
		properties = append(properties, map[string]any{"name": name})
	}
	return map[string]any{"name": nodeType, "version": version, "properties": properties}
}

func writeJSONFile(t *testing.T, path string, value any) {
	t.Helper()
	content, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

func loadCatalogue(t *testing.T) (definitions.BlockCatalogue, error) {
	t.Helper()
	return definitions.DefaultBlockCatalogue()
}

func newWriter(runtime string) (blocks.BlockWriter, error) {
	return blocks.NewWriter(runtime)
}

func blocksStep(blockName string, kind string, settings map[string]any) blocks.BlockStep {
	return blocks.BlockStep{
		Spec:      &designmodels.WorkflowSpec{Version: 1, ID: "demo", Nodes: []designmodels.SpecNode{{ID: "node", Kind: kind, Block: blockName}}},
		Node:      designmodels.SpecNode{ID: "node", Kind: kind, Block: blockName, Settings: settings},
		Framework: "n8n",
	}
}

func newN8nOutput() *blocks.ProductOutput {
	return blocks.NewProductOutput("n8n")
}
