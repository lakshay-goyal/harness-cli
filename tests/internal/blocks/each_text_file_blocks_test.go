package blocks_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/compile-target/blocks"
	"harness_cli/compile-target/definitions"
	n8n "harness_cli/compile-target/n8n"
	python "harness_cli/compile-target/python"
	typeScript "harness_cli/compile-target/typescript"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// hackerNewsItemURL is the url template of the hn-digest run: one item read per story id.
const hackerNewsItemURL = "https://hacker-news.firebaseio.com/v0/item/{id}.json"

// hackerNewsSpec is the hn-digest goal without AI: read the top ids, read each story, format them, save a file.
func hackerNewsSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "hn-digest", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 9 * * 1", "tz": "UTC"}},
			{ID: "top_ids", Kind: designmodels.NodeKindAction, Block: "http.read", Effects: designmodels.NodeEffectRead,
				Settings: map[string]any{"url": "https://hacker-news.firebaseio.com/v0/topstories.json"}},
			{ID: "stories", Kind: designmodels.NodeKindAction, Block: "http.read_each", Effects: designmodels.NodeEffectRead,
				In: map[string]string{"items": "top_ids.out.body"}, Settings: map[string]any{"url": hackerNewsItemURL, "max_items": 5}},
			{ID: "report", Kind: designmodels.NodeKindTransform, Block: "text.format", Effects: designmodels.NodeEffectNone,
				In:       map[string]string{"items": "stories.out.items"},
				Settings: map[string]any{"item": "- [{title}]({url}) — {score} points", "header": "# Top 5 Hacker News stories\n\n", "footer": "\n"}},
			{ID: "save", Kind: designmodels.NodeKindAction, Block: "file.write", Effects: designmodels.NodeEffectWrite,
				In: map[string]string{"text": "report.out.text"}, Settings: map[string]any{"path": "/data/report.md"}},
		},
		Edges: [][2]string{{"start", "top_ids"}, {"top_ids", "stories"}, {"stories", "report"}, {"report", "save"}},
	}
}

// T1: the three blocks load with all four files and are ready for every framework that has http.read.
func TestEachTextFileBlocksAreInTheCatalogueWhereverHTTPReadIs(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}

	for _, blockName := range []string{"file.write", "http.read_each", "text.format"} {
		definition, found := catalogue.Definition(blockName)

		if !found || definition.Says == "" || len(definition.ExampleOut) == 0 {
			t.Fatalf("block %s is missing or incomplete: %+v", blockName, definition)
		}
		for _, fileName := range []string{"node.ts", "python.py", "cases.json"} {
			if content, readErr := catalogue.File(blockName, fileName); readErr != nil || len(content) == 0 {
				t.Errorf("block %s misses %s", blockName, fileName)
			}
		}
		for _, framework := range intakemodels.FrameworkOptions() {
			if catalogue.FrameworkSupports(framework, "http.read") && !catalogue.FrameworkSupports(framework, blockName) {
				t.Errorf("%s must be ready for %s, like http.read", blockName, framework)
			}
		}
	}
	effects := map[string]string{"file.write": "write", "http.read_each": "read", "text.format": "none"}
	for blockName, want := range effects {
		if definition, _ := catalogue.Definition(blockName); definition.Effects != want {
			t.Errorf("%s effects = %q, want %q", blockName, definition.Effects, want)
		}
	}
}

// T2: block.json settings are closed and checked: the settings the architect invented in the hn-digest run are refused.
func TestEachTextFileBlockSettingsAreValidated(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name        string
		block       string
		settings    map[string]any
		wantSetting string
	}{
		{"read each example", "http.read_each", map[string]any{"url": hackerNewsItemURL, "max_items": 5}, ""},
		{"read each text answers", "http.read_each", map[string]any{"url": hackerNewsItemURL, "max_items": 100, "response": "text", "timeout_seconds": 5, "max_bytes": 1000}, ""},
		{"read each without placeholder", "http.read_each", map[string]any{"url": "https://example.com/item.json", "max_items": 5}, "url"},
		{"read each with two placeholders", "http.read_each", map[string]any{"url": "https://example.com/{a}/{b}", "max_items": 5}, "url"},
		{"read each local address", "http.read_each", map[string]any{"url": "http://localhost/{id}", "max_items": 5}, "url"},
		{"read each needs max_items", "http.read_each", map[string]any{"url": hackerNewsItemURL}, "max_items"},
		{"read each max_items above 100", "http.read_each", map[string]any{"url": hackerNewsItemURL, "max_items": 101}, "max_items"},
		{"read each invented setting", "http.read_each", map[string]any{"url": hackerNewsItemURL, "max_items": 5, "one_request_per_id": true}, "one_request_per_id"},
		{"format example", "text.format", map[string]any{"item": "- [{title}]({url})", "header": "# Top\n", "footer": "\n", "separator": "\n\n", "max_items": 5}, ""},
		{"format needs item", "text.format", map[string]any{"header": "# Top"}, "item"},
		{"format empty item", "text.format", map[string]any{"item": ""}, "item"},
		{"format invented setting", "text.format", map[string]any{"item": "{title}", "operation": "join"}, "operation"},
		{"file example", "file.write", map[string]any{"path": "/data/report.md", "mode": "append"}, ""},
		{"file needs path", "file.write", map[string]any{"mode": "overwrite"}, "path"},
		{"file unknown mode", "file.write", map[string]any{"path": "/data/report.md", "mode": "replace"}, "mode"},
		{"file path with a new line", "file.write", map[string]any{"path": "/data/a\nb.md"}, "path"},
		{"file path with a binding", "file.write", map[string]any{"path": "/data/{{ report.out.name }}.md"}, "path"},
		{"file path with an n8n expression", "file.write", map[string]any{"path": "={{ $json.name }}"}, "path"},
		{"file invented setting", "file.write", map[string]any{"path": "/data/report.md", "file_path": "/data/report.md"}, "file_path"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			problems := catalogue.ValidateSettings(testCase.block, testCase.settings)

			if testCase.wantSetting == "" && len(problems) != 0 {
				t.Fatalf("valid settings refused: %+v", problems)
			}
			if testCase.wantSetting != "" && (len(problems) == 0 || problems[0].Setting != testCase.wantSetting) {
				t.Fatalf("want a problem on %s, got %+v", testCase.wantSetting, problems)
			}
		})
	}
}

// T3: single-brace {field} placeholders pass the spec block check; a {{ }} binding to an unknown node still fails.
func TestEachTextFileBlockPlaceholdersPassTheSpecBlockCheck(t *testing.T) {
	spec := hackerNewsSpec()

	problems := definitions.BlockProblems(spec, "n8n")
	spec.Nodes[3].Settings["header"] = "# {{ ghost.out.title }}\n"
	unknownBindingProblems := definitions.BlockProblems(spec, "typescript")

	if len(problems) != 0 {
		t.Fatalf("hn-digest blocks refused: %+v", problems)
	}
	if len(unknownBindingProblems) != 1 || !strings.Contains(unknownBindingProblems[0].Refusal.Error(), "ghost") {
		t.Fatalf("want one refusal naming ghost, got %+v", unknownBindingProblems)
	}
}

// T4: the Node and Python writers hand the block and its settings, placeholders untouched, to the shared runtime.
func TestEachTextFileBlocksWriteRuntimeCallsForNodeAndPython(t *testing.T) {
	spec := hackerNewsSpec()
	for _, framework := range []string{"typescript", "python"} {
		writer, err := blocks.NewWriter(blocks.RuntimeForFramework(framework))
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range spec.Nodes[2:] {
			output := blocks.NewProductOutput(blocks.RuntimeForFramework(framework))

			writeErr := writer.Write(blocks.BlockStep{Spec: spec, Node: node, Framework: framework}, output)

			if writeErr != nil {
				t.Fatalf("%s %s: %v", framework, node.Block, writeErr)
			}
			content := ""
			for _, filePath := range output.FilePaths() {
				content += string(output.Files[filePath])
			}
			wantCall := `block: "` + node.Block + `"`
			if framework == "python" {
				wantCall = `run_block("` + node.Block + `"`
			}
			if !strings.Contains(content, wantCall) {
				t.Errorf("%s %s output misses %s:\n%s", framework, node.Block, wantCall, content)
			}
		}
	}
	readEach := writtenFile(t, "typescript", spec, spec.Nodes[2])
	if !strings.Contains(readEach, hackerNewsItemURL) {
		t.Errorf("the url template must reach the runtime unchanged:\n%s", readEach)
	}
}

// T4: a white-space-only separator, header or footer is real text; a blank item template is still refused.
func TestTextFormatWriterAllowsWhiteSpaceSeparatorButNotABlankItem(t *testing.T) {
	writer, err := blocks.NewWriter("node")
	if err != nil {
		t.Fatal(err)
	}
	node := designmodels.SpecNode{ID: "report", Kind: designmodels.NodeKindTransform, Block: "text.format"}
	spec := &designmodels.WorkflowSpec{Version: 1, ID: "demo", Nodes: []designmodels.SpecNode{node}}

	node.Settings = map[string]any{"item": "- {title}", "separator": "\n\n", "header": "\n", "footer": " "}
	allowedErr := writer.Write(blocks.BlockStep{Spec: spec, Node: node, Framework: "typescript"}, blocks.NewProductOutput("node"))
	node.Settings = map[string]any{"item": "   ", "separator": "\n"}
	blankErr := writer.Write(blocks.BlockStep{Spec: spec, Node: node, Framework: "typescript"}, blocks.NewProductOutput("node"))

	if allowedErr != nil {
		t.Fatalf("white-space separator refused: %v", allowedErr)
	}
	var invalid *builderrors.ErrBlockSettingsInvalid
	if !errors.As(blankErr, &invalid) || !strings.Contains(blankErr.Error(), "item") {
		t.Fatalf("want ErrBlockSettingsInvalid on item, got %v", blankErr)
	}
}

// T5: n8n gets an HTTP Request node per item whose URL expression URL-encodes the item's field.
func TestN8nWriterMapsHTTPReadEachToAnHTTPRequestPerItem(t *testing.T) {
	spec := hackerNewsSpec()

	produced := writtenN8nNode(t, spec, spec.Nodes[2])

	if produced.Main.Type != "n8n-nodes-base.httpRequest" || produced.Main.TypeVersion != 4.2 {
		t.Fatalf("type = %s %v", produced.Main.Type, produced.Main.TypeVersion)
	}
	wantURL := `={{ "https://hacker-news.firebaseio.com/v0/item/" + encodeURIComponent(String($json["id"])) + ".json" }}`
	if produced.Main.Parameters["url"] != wantURL {
		t.Errorf("url = %v, want %s", produced.Main.Parameters["url"], wantURL)
	}
	options, _ := produced.Main.Parameters["options"].(map[string]any)
	response, _ := options["response"].(map[string]any)
	inner, _ := response["response"].(map[string]any)
	if inner["responseFormat"] != "json" || options["timeout"] != 10000 {
		t.Errorf("options = %+v", options)
	}
	if !strings.Contains(produced.Main.Notes, "max_items") || !strings.Contains(produced.Main.Notes, "safe reading") {
		t.Errorf("notes must name the max_items and safe-reading gaps: %q", produced.Main.Notes)
	}
}

// T5: n8n gets a Code node for text.format with the settings as JSON; a {{ }} binding is refused for n8n.
func TestN8nWriterMapsTextFormatToACodeNode(t *testing.T) {
	spec := hackerNewsSpec()

	produced := writtenN8nNode(t, spec, spec.Nodes[3])
	spec.Nodes[3].Settings["header"] = "# {{ start.out.run_date }}"
	bindingErr := writeN8n(spec, spec.Nodes[3], blocks.NewProductOutput("n8n"))

	code, _ := produced.Main.Parameters["jsCode"].(string)
	if produced.Main.Type != "n8n-nodes-base.code" || produced.Main.Parameters["mode"] != "runOnceForAllItems" {
		t.Fatalf("node = %+v", produced.Main)
	}
	if !strings.Contains(code, `"item":"- [{title}]({url}) — {score} points"`) || !strings.Contains(code, "$input.all()") {
		t.Errorf("code misses the settings or the item list:\n%s", code)
	}
	workflow := buildmodels.N8nWorkflow{Nodes: []buildmodels.N8nNode{produced.Main}}
	if problems := append(n8n.FindPlaceholders(workflow), n8n.FindSettingProblems(workflow)...); len(problems) != 0 {
		t.Errorf("text.format code node problems: %v", problems)
	}
	var invalid *builderrors.ErrBlockSettingsInvalid
	if !errors.As(bindingErr, &invalid) {
		t.Fatalf("want ErrBlockSettingsInvalid for a binding, got %v", bindingErr)
	}
}

// T5: n8n gets Convert to File (reading the bound text field) before Read/Write Files from Disk.
func TestN8nWriterMapsFileWriteToConvertThenWrite(t *testing.T) {
	spec := hackerNewsSpec()
	spec.Nodes[4].Settings["mode"] = "append"

	produced := writtenN8nNode(t, spec, spec.Nodes[4])

	if produced.Main.Type != "n8n-nodes-base.readWriteFile" || produced.Main.Parameters["fileName"] != "/data/report.md" {
		t.Fatalf("main = %+v", produced.Main)
	}
	options, _ := produced.Main.Parameters["options"].(map[string]any)
	appends, _ := options["append"].(bool)
	if !appends || produced.Main.Parameters["dataPropertyName"] != "data" {
		t.Errorf("write parameters = %+v", produced.Main.Parameters)
	}
	if produced.Before == nil || produced.Before.Type != "n8n-nodes-base.convertToFile" || produced.Before.Name != "save text to file" {
		t.Fatalf("before = %+v", produced.Before)
	}
	if produced.Before.Parameters["operation"] != "toText" || produced.Before.Parameters["sourceProperty"] != "text" || produced.Before.Parameters["binaryPropertyName"] != "data" {
		t.Errorf("convert parameters = %+v", produced.Before.Parameters)
	}
	if !strings.Contains(produced.Main.Notes, blocks.N8nFileWriteMockNote) || !strings.Contains(produced.Main.Notes, "N8N_RESTRICT_FILE_ACCESS_TO") {
		t.Errorf("notes = %q", produced.Main.Notes)
	}
	workflow := buildmodels.N8nWorkflow{Nodes: []buildmodels.N8nNode{*produced.Before, produced.Main}}
	if problems := append(n8n.FindEmptySettings(workflow), n8n.FindSettingProblems(workflow)...); len(problems) != 0 {
		t.Errorf("file.write node problems: %v", problems)
	}
}

// T6: the hn-digest design compiles for all six frameworks.
func TestHackerNewsDigestWithoutAICompilesForAllSixFrameworks(t *testing.T) {
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			spec := hackerNewsSpec()
			target, err := compileTargetFor(framework)
			if err != nil {
				t.Fatal(err)
			}
			store := storage.NewMemoryFileStore()

			problems := target.CheckSpec(spec, intentForFramework(framework))
			_, compileErr := target.Compile(spec, intentForFramework(framework), store)

			if len(problems) != 0 {
				t.Fatalf("CheckSpec: %+v", problems)
			}
			if compileErr != nil {
				t.Fatalf("compile: %v", compileErr)
			}
		})
	}
}

// T6: in the compiled n8n workflow every input of file.write goes through Convert to File, and the mock workflow
// pins the write node so a mock or test run never writes the file.
func TestN8nCompileRoutesFileWriteThroughConvertToFileAndPinsTheWrite(t *testing.T) {
	target, err := n8n.NewTarget(assets.N8nNodeTypesJSON, blockTestHashSpec)
	if err != nil {
		t.Fatal(err)
	}
	store := storage.NewMemoryFileStore()

	_, compileErr := target.Compile(hackerNewsSpec(), intentForFramework("n8n"), store)

	if compileErr != nil {
		t.Fatal(compileErr)
	}
	workflow := readN8nWorkflow(t, store, n8n.N8nWorkflowPath)
	mock := readN8nWorkflow(t, store, n8n.N8nMockWorkflowPath)
	if targets := mainTargets(workflow, "report"); len(targets) != 1 || targets[0] != "save text to file" {
		t.Errorf("report must feed the convert node, got %v", targets)
	}
	if targets := mainTargets(workflow, "save text to file"); len(targets) != 1 || targets[0] != "save" {
		t.Errorf("the convert node must feed save, got %v", targets)
	}
	if _, pinned := mock.PinData["save"]; !pinned {
		t.Errorf("the mock workflow must pin the write node: %v", mock.PinData)
	}
	if problems := n8n.FindSettingProblems(workflow); len(problems) != 0 {
		t.Errorf("workflow problems: %v", problems)
	}
	testCopy, err := n8n.BuildTestCopy(mock, n8n.N8nTestCopyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range testCopy.Nodes {
		if node.Type == "n8n-nodes-base.readWriteFile" {
			t.Errorf("the test copy must replace the file write, got %+v", node)
		}
	}
}

func compileTargetFor(framework string) (types.CompileTarget, error) {
	switch framework {
	case "typescript":
		return typeScript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, blockTestHashSpec)
	case "agent-sdk":
		return agentsdk.NewTarget(assets.AgentSDKTemplateFiles, blockTestHashSpec)
	case "n8n":
		return n8n.NewTarget(assets.N8nNodeTypesJSON, blockTestHashSpec)
	}
	return python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, blockTestHashSpec)
}

func writtenFile(t *testing.T, framework string, spec *designmodels.WorkflowSpec, node designmodels.SpecNode) string {
	t.Helper()
	writer, err := blocks.NewWriter(blocks.RuntimeForFramework(framework))
	if err != nil {
		t.Fatal(err)
	}
	output := blocks.NewProductOutput(blocks.RuntimeForFramework(framework))
	if err := writer.Write(blocks.BlockStep{Spec: spec, Node: node, Framework: framework}, output); err != nil {
		t.Fatal(err)
	}
	return string(output.Files[output.FilePaths()[0]])
}

func writeN8n(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, output *blocks.ProductOutput) error {
	writer, err := blocks.NewWriter("n8n")
	if err != nil {
		return err
	}
	return writer.Write(blocks.BlockStep{Spec: spec, Node: node, Framework: "n8n"}, output)
}

func writtenN8nNode(t *testing.T, spec *designmodels.WorkflowSpec, node designmodels.SpecNode) blocks.N8nNodeOutput {
	t.Helper()
	output := blocks.NewProductOutput("n8n")
	if err := writeN8n(spec, node, output); err != nil {
		t.Fatalf("n8n %s: %v", node.Block, err)
	}
	if len(output.N8nNodes) != 1 {
		t.Fatalf("n8n %s produced %d outputs", node.Block, len(output.N8nNodes))
	}
	return output.N8nNodes[0]
}

func readN8nWorkflow(t *testing.T, store *storage.MemoryFileStore, filePath string) buildmodels.N8nWorkflow {
	t.Helper()
	content, err := store.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	var workflow buildmodels.N8nWorkflow
	if err := json.Unmarshal(content, &workflow); err != nil {
		t.Fatal(err)
	}
	return workflow
}

func mainTargets(workflow buildmodels.N8nWorkflow, from string) []string {
	targets := []string{}
	for _, output := range workflow.Connections[from][buildmodels.N8nConnectionMain] {
		for _, connection := range output {
			targets = append(targets, connection.Node)
		}
	}
	return targets
}

// T7: sample and proof runs answer the list URL with a JSON list and the filled item URL with a JSON item, so a real
// http.read_each step reads JSON instead of the "*" sample feed.
func TestReadEachSampleFeedsAnswerTheListAndTheItemURL(t *testing.T) {
	spec := hackerNewsSpec()

	feeds, feedsErr := definitions.ReadEachSampleFeeds(spec, false)
	emptyFeeds, emptyErr := definitions.ReadEachSampleFeeds(spec, true)
	spec.Nodes[2].In["items"] = "top_ids.out.status"
	otherShape, otherErr := definitions.ReadEachSampleFeeds(spec, false)
	nilFeeds, nilErr := definitions.ReadEachSampleFeeds(nil, false)
	if feedsErr != nil || emptyErr != nil || otherErr != nil || nilErr != nil {
		t.Fatalf("errors: %v %v %v %v", feedsErr, emptyErr, otherErr, nilErr)
	}

	listAnswer, _ := feeds["https://hacker-news.firebaseio.com/v0/topstories.json"].(map[string]any)
	itemAnswer, _ := feeds["https://hacker-news.firebaseio.com/v0/item/1.json"].(map[string]any)
	if listAnswer["body"] != "[1]" || listAnswer["status"] != 200 {
		t.Errorf("list answer = %+v", listAnswer)
	}
	var item map[string]any
	if body, _ := itemAnswer["body"].(string); json.Unmarshal([]byte(body), &item) != nil || item["title"] != "Example story" {
		t.Errorf("item answer = %+v", itemAnswer)
	}
	emptyList, _ := emptyFeeds["https://hacker-news.firebaseio.com/v0/topstories.json"].(map[string]any)
	if emptyList["body"] != "[]" {
		t.Errorf("empty list answer = %+v", emptyList)
	}
	if len(otherShape) != 0 || len(nilFeeds) != 0 {
		t.Errorf("only an http.read body list gets answers, got %+v", otherShape)
	}
}

// F14: a broken block catalogue is returned to the caller, not hidden behind an empty feed list.
func TestReadEachSampleFeedsReturnsABrokenCatalogueError(t *testing.T) {
	brokenCatalogue, catalogueErr := definitions.LoadBlockCatalogue(fstest.MapFS{})

	feeds, err := definitions.ReadEachSampleFeedsFrom(hackerNewsSpec(), false, brokenCatalogue, catalogueErr)

	var invalid *builderrors.ErrBlockCatalogueInvalid
	if !errors.As(err, &invalid) || feeds != nil {
		t.Fatalf("want ErrBlockCatalogueInvalid and no feeds, got %v %v", err, feeds)
	}
}

// F01: n8n runs a helper Code node before the HTTP Request: it reads the list, keeps the first max_items and
// turns a plain value (a story id) into an item that has the placeholder field.
func TestN8nWriterAddsAListItemsHelperBeforeHTTPReadEach(t *testing.T) {
	spec := hackerNewsSpec()

	produced := writtenN8nNode(t, spec, spec.Nodes[2])

	helper := produced.Before
	if helper == nil || helper.Type != "n8n-nodes-base.code" || helper.Name != "stories list items" {
		t.Fatalf("helper = %+v", helper)
	}
	code, _ := helper.Parameters["jsCode"].(string)
	// An empty list is a valid answer (no stories this week): the helper passes no items on instead of failing.
	for _, want := range []string{`{"field":"id","max_items":5}`, "entries.slice(0, settings.max_items)", "JSON.parse(value)", "wrap(entry)", "missing_input", "$input.all()", "if (entries.length === 0 && sawList) return [];"} {
		if !strings.Contains(code, want) {
			t.Errorf("helper code misses %q:\n%s", want, code)
		}
	}
	if helper.Parameters["mode"] != "runOnceForAllItems" {
		t.Errorf("helper mode = %v", helper.Parameters["mode"])
	}
	if strings.Contains(produced.Main.Notes, "does not stop at max_items") {
		t.Errorf("the note must not say max_items is ignored: %q", produced.Main.Notes)
	}
}

// F01: in the compiled hn-digest workflow the story ids go through the helper node, which holds the limit 5.
func TestN8nCompileEnforcesTheReadEachLimitThroughTheHelperNode(t *testing.T) {
	target, err := n8n.NewTarget(assets.N8nNodeTypesJSON, blockTestHashSpec)
	if err != nil {
		t.Fatal(err)
	}
	store := storage.NewMemoryFileStore()

	_, compileErr := target.Compile(hackerNewsSpec(), intentForFramework("n8n"), store)

	if compileErr != nil {
		t.Fatal(compileErr)
	}
	workflow := readN8nWorkflow(t, store, n8n.N8nWorkflowPath)
	if targets := mainTargets(workflow, "top_ids"); len(targets) != 1 || targets[0] != "top_ids result" {
		t.Errorf("top_ids must feed its result node, got %v", targets)
	}
	if targets := mainTargets(workflow, "top_ids result"); len(targets) != 1 || targets[0] != "stories list items" {
		t.Errorf("the top_ids result node must feed the helper node, got %v", targets)
	}
	if targets := mainTargets(workflow, "stories list items"); len(targets) != 1 || targets[0] != "stories" {
		t.Errorf("the helper node must feed stories, got %v", targets)
	}
	helperCode := ""
	for _, node := range workflow.Nodes {
		if node.Name == "stories list items" {
			helperCode, _ = node.Parameters["jsCode"].(string)
		}
	}
	if !strings.Contains(helperCode, `"max_items":5`) || !strings.Contains(helperCode, "slice(0, settings.max_items)") {
		t.Errorf("the generated workflow must enforce the limit 5:\n%s", helperCode)
	}
}

// F02: n8n refuses a file.write path that is a binding or an n8n expression.
func TestN8nWriterRefusesANonLiteralFileWritePath(t *testing.T) {
	for _, path := range []string{"/data/{{ report.out.name }}.md", "={{ $json.name }}"} {
		spec := hackerNewsSpec()
		spec.Nodes[4].Settings["path"] = path

		err := writeN8n(spec, spec.Nodes[4], blocks.NewProductOutput("n8n"))

		var invalid *builderrors.ErrBlockSettingsInvalid
		if !errors.As(err, &invalid) {
			t.Errorf("path %q: want ErrBlockSettingsInvalid, got %v", path, err)
		}
	}
}

// F17: a relative path starts in n8n's working folder, and the report says so.
func TestN8nFileWriteNotesSayARelativePathStartsInN8nsWorkingFolder(t *testing.T) {
	spec := hackerNewsSpec()

	produced := writtenN8nNode(t, spec, spec.Nodes[4])

	if !strings.Contains(produced.Main.Notes, "relative to n8n's working folder") {
		t.Errorf("notes = %q", produced.Main.Notes)
	}
	foundInReport := false
	for _, note := range produced.Report.Notes {
		foundInReport = foundInReport || strings.Contains(note, "relative to n8n's working folder")
	}
	if !foundInReport {
		t.Errorf("report notes = %v", produced.Report.Notes)
	}
}

// The trial run: the n8n proof container has no network, and a product's web reads kept their real httpRequest, so
// verify always failed with "getaddrinfo EAI_AGAIN hacker-news.firebaseio.com". A product test copy now answers web
// reads with sample data: a JSON list of ids, and a sample story per item for a per-item read.
func TestProductTestCopyAnswersWebReadsWithSampleData(t *testing.T) {
	mock := buildmodels.N8nWorkflow{Nodes: []buildmodels.N8nNode{
		{Name: "fetch_ids", Type: "n8n-nodes-base.httpRequest", Parameters: map[string]any{"url": "https://hacker-news.firebaseio.com/v0/topstories.json"}},
		{Name: "fetch_items", Type: "n8n-nodes-base.httpRequest", Parameters: map[string]any{"url": `={{ "https://hacker-news.firebaseio.com/v0/item/" + $json["id"] + ".json" }}`}},
	}, Connections: map[string]buildmodels.N8nNodeConnections{}}

	testCopy, err := n8n.BuildTestCopy(mock, n8n.N8nTestCopyOptions{SampleHTTP: true})
	failing, failErr := n8n.BuildTestCopy(mock, n8n.N8nTestCopyOptions{SampleHTTP: true, SourceFails: true})
	kept, realErr := n8n.BuildTestCopy(mock, n8n.N8nTestCopyOptions{})

	if err != nil || failErr != nil || realErr != nil {
		t.Fatalf("BuildTestCopy: %v %v %v", err, failErr, realErr)
	}
	codeOf := func(workflow buildmodels.N8nWorkflow, name string) string {
		for _, node := range workflow.Nodes {
			if node.Name == name && node.Type == "n8n-nodes-base.code" {
				code, _ := node.Parameters["jsCode"].(string)
				return code
			}
		}
		return ""
	}
	if code := codeOf(testCopy, "fetch_ids"); !strings.Contains(code, `[1,2,3,4,5]`) {
		t.Errorf("fetch_ids stand-in = %q, want a JSON list of ids", code)
	}
	if code := codeOf(testCopy, "fetch_items"); !strings.Contains(code, "$input.all().map") || !strings.Contains(code, "score: 100") {
		t.Errorf("fetch_items stand-in = %q, want one sample story per item", code)
	}
	if code := codeOf(failing, "fetch_ids"); !strings.Contains(code, "forge_source_failed") {
		t.Errorf("a failing source must throw, got %q", code)
	}
	if codeOf(kept, "fetch_ids") != "" {
		t.Errorf("without SampleHTTP the real request is kept")
	}
}

// Trial 3: a code.custom source written for Forge (`input.body`, returning an object) failed in n8n with "input is
// not defined". The n8n writer now puts the source inside the embedded wrapper, whose behaviour is tested by
// internal/assets/typescript/tests/n8n_code_custom_wrapper.test.ts, and notes that context is empty in n8n.
func TestN8nCodeCustomNodeRunsTheSourceInsideTheForgeWrapper(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	writer, err := newWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	definition, _ := catalogue.Definition("code.custom")
	source := "const payload = input.body;\nreturn { items: JSON.parse(payload).slice(0, 5) };"
	output := newN8nOutput()

	err = writer.Write(blocksStep("code.custom", definition.Kind, map[string]any{"language": "javascript", "source": source}), output)

	if err != nil {
		t.Fatalf("n8n writer refused code.custom: %v", err)
	}
	node := output.N8nNodes[0].Main
	jsCode, _ := node.Parameters["jsCode"].(string)
	wrapperStart, wrapperEnd, _ := strings.Cut(assets.N8nCodeCustomWrapperJS, assets.N8nCodeCustomSourceMarker)
	if !strings.HasPrefix(jsCode, wrapperStart) || !strings.HasSuffix(jsCode, wrapperEnd) || !strings.Contains(jsCode, source) {
		t.Errorf("jsCode is not the source inside the Forge wrapper:\n%s", jsCode)
	}
	if !strings.Contains(node.Notes, "context is empty") {
		t.Errorf("notes = %q, want the empty-context note", node.Notes)
	}
}

// weatherSpec is the forge-demo shape: http.read gives a JSON object, code.custom picks fields, text.format writes
// one line, file.write saves it; a failed read routes to a log step.
func weatherSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "weather", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 8 * * *", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 8 * * *", "tz": "UTC"}},
			{ID: "fetch", Kind: designmodels.NodeKindAction, Block: "http.read", Effects: designmodels.NodeEffectRead, OnFail: "route(log_failure)",
				Settings: map[string]any{"url": "https://api.open-meteo.com/v1/forecast?latitude=51.5&longitude=-0.12&daily=temperature_2m_max"}},
			{ID: "log_failure", Kind: designmodels.NodeKindAction, Block: "log.write", Effects: designmodels.NodeEffectWrite,
				Settings: map[string]any{"message": "the weather read failed"}},
			{ID: "extract", Kind: designmodels.NodeKindTransform, Block: "code.custom", Effects: designmodels.NodeEffectNone,
				Settings: map[string]any{"language": "javascript", "source": "const data = JSON.parse(input.body);\nreturn { items: [{ high: data.daily.temperature_2m_max[0] }] };"}},
			{ID: "report", Kind: designmodels.NodeKindTransform, Block: "text.format", Effects: designmodels.NodeEffectNone,
				In: map[string]string{"items": "extract.out.items"}, Settings: map[string]any{"item": "- High: {high}"}},
			{ID: "save", Kind: designmodels.NodeKindAction, Block: "file.write", Effects: designmodels.NodeEffectWrite,
				In: map[string]string{"text": "report.out.text"}, Settings: map[string]any{"path": "/data/weather.md"}},
		},
		Edges: [][2]string{{"start", "fetch"}, {"fetch", "extract"}, {"fetch", "log_failure"}, {"extract", "report"}, {"report", "save"}},
	}
}

// forge-demo: n8n's HTTP Request node spreads a JSON object over the item (and splits a JSON list into items), so
// code reading input.body failed with "undefined is not valid JSON". http.read now asks n8n for the full text
// response, and a result node after it gives {status, body, headers} like every other runtime.
func TestN8nHTTPReadGivesStatusBodyAndHeadersThroughItsResultNode(t *testing.T) {
	target, err := n8n.NewTarget(assets.N8nNodeTypesJSON, blockTestHashSpec)
	if err != nil {
		t.Fatal(err)
	}
	store := storage.NewMemoryFileStore()

	_, compileErr := target.Compile(weatherSpec(), intentForFramework("n8n"), store)

	if compileErr != nil {
		t.Fatal(compileErr)
	}
	workflow := readN8nWorkflow(t, store, n8n.N8nWorkflowPath)
	var fetch, result buildmodels.N8nNode
	for _, node := range workflow.Nodes {
		switch node.Name {
		case "fetch":
			fetch = node
		case "fetch" + blocks.N8nHTTPReadResultNameSuffix:
			result = node
		}
	}
	options, _ := fetch.Parameters["options"].(map[string]any)
	response, _ := options["response"].(map[string]any)
	inner, _ := response["response"].(map[string]any)
	fullResponse, _ := inner["fullResponse"].(bool)
	if fetch.Type != "n8n-nodes-base.httpRequest" || !fullResponse || inner["responseFormat"] != "text" {
		t.Errorf("fetch must be an HTTP Request asking for the full text response, got %s %+v", fetch.Type, options)
	}
	code, _ := result.Parameters["jsCode"].(string)
	for _, want := range []string{"status: response.statusCode", "body", "headers: response.headers"} {
		if !strings.Contains(code, want) {
			t.Errorf("result node code misses %q:\n%s", want, code)
		}
	}
	if targets := mainTargets(workflow, "fetch result"); !slices.Contains(targets, "extract") {
		t.Errorf("the result node must feed extract, got %v", targets)
	}
	if targets := mainTargets(workflow, "fetch"); slices.Contains(targets, "extract") {
		t.Errorf("fetch must reach extract only through its result node, got %v", targets)
	}
}

// The result node takes over only the normal output: a failed read still leaves the HTTP Request node by its error
// output to the on_fail route, and the mock pins n8n's raw response on the HTTP node and Forge's shape after it.
func TestN8nHTTPReadKeepsItsFailureRouteAndPinsBothShapes(t *testing.T) {
	target, err := n8n.NewTarget(assets.N8nNodeTypesJSON, blockTestHashSpec)
	if err != nil {
		t.Fatal(err)
	}
	store := storage.NewMemoryFileStore()

	_, compileErr := target.Compile(weatherSpec(), intentForFramework("n8n"), store)

	if compileErr != nil {
		t.Fatal(compileErr)
	}
	workflow := readN8nWorkflow(t, store, n8n.N8nWorkflowPath)
	outputs := workflow.Connections["fetch"][buildmodels.N8nConnectionMain]
	if len(outputs) != 2 || len(outputs[0]) != 1 || outputs[0][0].Node != "fetch result" {
		t.Fatalf("fetch outputs = %+v, want the result node first and the failure route second", outputs)
	}
	if len(outputs[1]) != 1 || outputs[1][0].Node != "log_failure" {
		t.Errorf("the failure route must stay on fetch, got %+v", outputs[1])
	}
	mock := readN8nWorkflow(t, store, n8n.N8nMockWorkflowPath)
	raw, forge := mock.PinData["fetch"], mock.PinData["fetch result"]
	if len(raw) != 1 || raw[0].JSON["statusCode"] == nil || raw[0].JSON["data"] == nil {
		t.Errorf("fetch pin = %+v, want n8n's full response shape", raw)
	}
	if len(forge) != 1 || forge[0].JSON["status"] == nil || forge[0].JSON["body"] == nil {
		t.Errorf("fetch result pin = %+v, want Forge's {status, body, headers}", forge)
	}
}
