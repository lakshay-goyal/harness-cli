package blocks_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"harness_cli/compile-target/blocks"
	"harness_cli/compile-target/definitions"
	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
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
	limitFirstCases := 0
	limitLastCases := 0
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
			if blockName == "list.limit" {
				keep, _ := output.N8nNodes[0].Main.Parameters["keep"].(string)
				wantKeep := "firstItems"
				if fromEnd, _ := testCase.Settings["from_end"].(bool); fromEnd {
					wantKeep = "lastItems"
					limitLastCases++
				} else {
					limitFirstCases++
				}
				if keep != wantKeep {
					t.Errorf("list.limit case %q: keep = %q, want %q", testCase.Name, keep, wantKeep)
				}
			}
			checked++
		}
	}
	if checked < 10 {
		t.Errorf("expected at least 10 shared n8n block cases checked, got %d", checked)
	}
	if limitFirstCases == 0 || limitLastCases == 0 {
		t.Errorf("expected shared list.limit cases with and without from_end, got %d first and %d last", limitFirstCases, limitLastCases)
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
	// Build a minimal developer-provided n8n nodes file deterministically from our own catalogue (test fixture).
	// Choose explicit nodes: one with required settings to empty, one to give an unknown version.
	nodeKeys := make([]string, 0, len(catalogue.Nodes))
	for name := range catalogue.Nodes {
		nodeKeys = append(nodeKeys, name)
	}
	sort.Strings(nodeKeys)
	nodes := []map[string]any{}
	requiredIndex := -1
	for _, name := range nodeKeys {
		entry := catalogue.Nodes[name]
		if requiredIndex < 0 && len(entry.RequiredSettings) > 0 {
			requiredIndex = len(nodes)
		}
		nodes = append(nodes, n8nFixtureNode(entry.Type, entry.TypeVersion, entry.RequiredSettings))
	}
	connectorKeys := make([]string, 0, len(catalogue.Connectors))
	for name := range catalogue.Connectors {
		connectorKeys = append(connectorKeys, name)
	}
	sort.Strings(connectorKeys)
	for _, name := range connectorKeys {
		entry := catalogue.Connectors[name]
		nodes = append(nodes, n8nFixtureNode(entry.Type, entry.TypeVersion, entry.RequiredSettings))
	}
	if requiredIndex < 0 {
		t.Fatal("the n8n catalogue has no node with required settings")
	}
	fixturePath := filepath.Join(t.TempDir(), "nodes.json")
	writeJSONFile(t, fixturePath, nodes)
	output, err := exec.CommandContext(context.Background(), "sh", script, fixturePath).CombinedOutput()
	if err != nil {
		t.Fatalf("check_n8n_catalogue failed on a matching file: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "ok:") {
		t.Errorf("expected ok output, got %s", output)
	}

	// Break the chosen node's required settings and a node's version; the script must report both and fail.
	nodes[requiredIndex]["properties"] = []any{}
	versionIndex := 0
	if versionIndex == requiredIndex && len(nodes) > 1 {
		versionIndex = 1
	}
	nodes[versionIndex]["version"] = 99.9
	brokenPath := filepath.Join(t.TempDir(), "broken.json")
	writeJSONFile(t, brokenPath, nodes)
	brokenOutput, err := exec.CommandContext(context.Background(), "sh", script, brokenPath).CombinedOutput()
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

// Minor: FindEmptySettings detects an empty list parameter (not only empty strings and nil).
func TestN8nFindEmptySettingsDetectsEmptyLists(t *testing.T) {
	workflow := buildmodels.N8nWorkflow{Nodes: []buildmodels.N8nNode{{
		Name: "fetch", Type: "n8n-nodes-base.code",
		Parameters: map[string]any{"items": []any{}, "nested": map[string]any{"values": []any{}}, "ok": []any{"one"}},
	}}}
	problems := n8ntarget.FindEmptySettings(workflow)
	joined := strings.Join(problems, " | ")
	if !strings.Contains(joined, "node \"fetch\" parameter items is empty") || !strings.Contains(joined, "nested.values is empty") {
		t.Errorf("expected empty list parameters reported, got %v", problems)
	}
	if strings.Contains(joined, "ok") {
		t.Errorf("non-empty list must not be reported, got %v", problems)
	}
}

// Minor: n8n approval.ask refuses a non-email channel such as cli instead of writing sendTo: "cli".
func TestN8nApprovalAskRefusesNonEmailChannel(t *testing.T) {
	writer, err := newWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	definition, found := mustCatalogue(t).Definition("approval.ask")
	if !found {
		t.Fatal("missing approval.ask definition")
	}
	bad := blocksStep("approval.ask", definition.Kind, map[string]any{"channel": "cli", "message": "Send?"})
	err = writer.Write(bad, newN8nOutput())
	var invalid *builderrors.ErrBlockSettingsInvalid
	if !errors.As(err, &invalid) || invalid.Setting != "channel" || !strings.Contains(err.Error(), "email") {
		t.Errorf("expected ErrBlockSettingsInvalid naming channel and email, got %v", err)
	}
	good := blocksStep("approval.ask", definition.Kind, map[string]any{"channel": "email:news@example.com", "message": "Send?"})
	output := newN8nOutput()
	if err := writer.Write(good, output); err != nil {
		t.Fatalf("email channel should write: %v", err)
	}
	if sendTo := output.N8nNodes[0].Main.Parameters["sendTo"]; sendTo != "news@example.com" {
		t.Errorf("sendTo = %v, want news@example.com", sendTo)
	}
}

// mustCatalogue loads the embedded block catalogue or fails the test.
func mustCatalogue(t *testing.T) definitions.BlockCatalogue {
	t.Helper()
	catalogue, err := loadCatalogue(t)
	if err != nil {
		t.Fatal(err)
	}
	return catalogue
}

// F4 (slice 19 review): list-level conditions are mapped to the n8n item stream, not to a missing $json["items"]
// field that real rssFeedRead/removeDuplicates items never have; item-level filters keep using $json.
func TestN8nConditionMapsListLevelItemsToTheItemStream(t *testing.T) {
	writer, err := newWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	conditionStep := blocksStep("flow.condition", designmodels.NodeKindBranch, map[string]any{
		"field": "items", "not_equals": []any{}, "true_node": "summarize", "false_node": "nothing",
	})
	output := newN8nOutput()
	if err := writer.Write(conditionStep, output); err != nil {
		t.Fatalf("flow.condition write: %v", err)
	}
	condition := output.N8nNodes[0].Main.Parameters["conditions"].(map[string]any)["conditions"].([]any)[0].(map[string]any)
	leftValue, _ := condition["leftValue"].(string)
	if strings.Contains(leftValue, `$json["items"]`) {
		t.Errorf("list-level condition must not read the missing per-item items field: %s", leftValue)
	}
	if !strings.Contains(leftValue, "$input.all()") {
		t.Errorf("expected the list-level condition to read the n8n item stream, got %s", leftValue)
	}
	if condition["rightValue"] != "[]" {
		t.Errorf("expected the empty-list right value [], got %v", condition["rightValue"])
	}

	filterStep := blocksStep("list.filter", designmodels.NodeKindTransform, map[string]any{"field": "title", "contains": "AI"})
	filterOutput := newN8nOutput()
	if err := writer.Write(filterStep, filterOutput); err != nil {
		t.Fatalf("list.filter write: %v", err)
	}
	filterCondition := filterOutput.N8nNodes[0].Main.Parameters["conditions"].(map[string]any)["conditions"].([]any)[0].(map[string]any)
	if filterCondition["leftValue"] != `={{ $json["title"] }}` {
		t.Errorf("item-level filter should read the item field, got %v", filterCondition["leftValue"])
	}
}

// F8 (slice 19 review): valid text with TODO inside it is not a placeholder; a TODO marker still is.
func TestN8nWriterAcceptsTodoTextButRefusesPlaceholderMarkers(t *testing.T) {
	catalogue, err := loadCatalogue(t)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := newWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	textDef, _ := catalogue.Definition("text.write")
	valid := blocksStep("text.write", textDef.Kind, map[string]any{"prompt": "Summarize my TODO list"})
	if err := writer.Write(valid, newN8nOutput()); err != nil {
		t.Errorf("a real prompt mentioning a TODO list must be accepted, got %v", err)
	}
	feedDef, _ := catalogue.Definition("feed.read")
	validURL := blocksStep("feed.read", feedDef.Kind, map[string]any{"url": "https://example.com/todo"})
	if err := writer.Write(validURL, newN8nOutput()); err != nil {
		t.Errorf("a URL containing todo must be accepted, got %v", err)
	}
	bad := blocksStep("text.write", textDef.Kind, map[string]any{"prompt": "TODO: write the prompt"})
	if err := writer.Write(bad, newN8nOutput()); err == nil {
		t.Error("a TODO: placeholder marker must still be refused")
	}
}

// R3 (slice 19 review): approval.ask defaults a missing message and rejects an explicit empty one; fields.set
// refuses an empty fields object in the block schema and the writer.
func TestN8nApprovalMessageAndEmptyFieldsAreValidated(t *testing.T) {
	catalogue := mustCatalogue(t)
	writer, err := newWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	approvalDef, _ := catalogue.Definition("approval.ask")
	if problems := catalogue.ValidateSettings("approval.ask", map[string]any{"channel": "email:news@example.com"}); len(problems) != 0 {
		t.Errorf("approval.ask without message should be allowed and defaulted, got %+v", problems)
	}
	if problems := catalogue.ValidateSettings("approval.ask", map[string]any{"channel": "email:news@example.com", "message": ""}); len(problems) == 0 {
		t.Error("approval.ask with an empty message must be refused by its schema")
	}
	missingMessage := blocksStep("approval.ask", approvalDef.Kind, map[string]any{"channel": "email:news@example.com"})
	output := newN8nOutput()
	if err := writer.Write(missingMessage, output); err != nil {
		t.Fatalf("approval.ask without message should write with a default: %v", err)
	}
	message, _ := output.N8nNodes[0].Main.Parameters["message"].(string)
	if strings.TrimSpace(message) == "" {
		t.Errorf("approval.ask default message must not be empty: %+v", output.N8nNodes[0].Main.Parameters)
	}
	if problems := n8ntarget.FindSettingProblems(buildmodels.N8nWorkflow{Nodes: []buildmodels.N8nNode{output.N8nNodes[0].Main}}); len(problems) != 0 {
		t.Errorf("defaulted approval node has setting problems: %v", problems)
	}
	emptyMessage := blocksStep("approval.ask", approvalDef.Kind, map[string]any{"channel": "email:news@example.com", "message": ""})
	var invalid *builderrors.ErrBlockSettingsInvalid
	if err := writer.Write(emptyMessage, newN8nOutput()); !errors.As(err, &invalid) || invalid.Setting != "message" {
		t.Errorf("approval.ask with an explicit empty message must be refused, got %v", err)
	}

	fieldsDef, _ := catalogue.Definition("fields.set")
	if problems := catalogue.ValidateSettings("fields.set", map[string]any{"fields": map[string]any{}}); len(problems) == 0 {
		t.Error("fields.set with an empty fields object must be refused by its schema")
	}
	emptyFields := blocksStep("fields.set", fieldsDef.Kind, map[string]any{"fields": map[string]any{}})
	if err := writer.Write(emptyFields, newN8nOutput()); !errors.As(err, &invalid) || invalid.Setting != "fields" {
		t.Errorf("fields.set with empty fields must be refused, got %v", err)
	}
	blockSpec := &designmodels.WorkflowSpec{Version: 1, ID: "bad-fields", Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{{ID: "set", Kind: designmodels.NodeKindTransform, Block: "fields.set", Settings: map[string]any{"fields": map[string]any{}}}}}
	if problems := definitions.BlockProblems(blockSpec, "n8n"); len(problems) == 0 || !strings.Contains(problems[0].Path, "settings.fields") {
		t.Errorf("BlockProblems must refuse empty fields.set fields, got %+v", problems)
	}
}

// R2 (slice 19 review): a block node on_fail route must name an existing direct successor; CheckSpec, Compile and
// BlockProblems all refuse a dangling or later route instead of emitting a dangling error-output connection.
func TestN8nBlockOnFailRouteMustNameDirectSuccessor(t *testing.T) {
	target, err := n8ntarget.NewTarget(assets.N8nNodeTypesJSON, func(*designmodels.WorkflowSpec) (string, error) {
		return strings.Repeat("d", 64), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	intent := &intakemodels.IntentContract{OwnerTimezone: "UTC"}
	for _, testCase := range []struct{ name, onFail string }{
		{"missing target", "route(ghost)"},
		{"not a direct successor", "route(log_failure)"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			spec := &designmodels.WorkflowSpec{
				Version: 1, ID: "route-block", Intent: ".forge/intent.yaml",
				Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
				Nodes: []designmodels.SpecNode{
					{ID: "read", Kind: designmodels.NodeKindAction, Block: "feed.read", Settings: map[string]any{"url": "https://example.com/feed.xml"}, OnFail: testCase.onFail},
					{ID: "fresh", Kind: designmodels.NodeKindTransform, Block: "list.new_only", Settings: map[string]any{"key": "link"}},
					{ID: "log_failure", Kind: designmodels.NodeKindAction, Block: "log.write", Settings: map[string]any{"message": "failed"}},
				},
				Edges: [][2]string{{"read", "fresh"}, {"fresh", "log_failure"}},
			}
			spec.Target = &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkN8n, Hosting: sharedmodels.HostingN8nSelfHosted}
			problems := target.CheckSpec(spec, intent)
			if len(problems) != 1 || problems[0].Path != "nodes[0].on_fail" || !strings.Contains(problems[0].Message, "direct successor") {
				t.Errorf("expected one on_fail refusal for a block node, got %+v", problems)
			}
			if _, compileErr := target.Compile(spec, intent, storage.NewMemoryFileStore()); compileErr == nil {
				t.Error("Compile must refuse a block on_fail route that is not a direct successor")
			}
			blockProblems := definitions.BlockProblems(spec, "n8n")
			if len(blockProblems) != 1 || blockProblems[0].Path != "nodes[0].on_fail" {
				t.Errorf("BlockProblems must refuse the block on_fail route, got %+v", blockProblems)
			}
		})
	}
}
