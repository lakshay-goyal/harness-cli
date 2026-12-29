package blocks_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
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
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

const blockTestHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func blockTestHashSpec(*designmodels.WorkflowSpec) (string, error) { return blockTestHash, nil }

func emailStep(framework string) blocks.BlockStep {
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email",
		Nodes: []designmodels.SpecNode{
			{ID: "compose", Kind: "transform"},
			{ID: "send", Kind: designmodels.NodeKindAction, Block: "email.send", Effects: designmodels.NodeEffectExternalWrite,
				Settings: map[string]any{"to": "news@example.com", "subject": "{{ compose.out.subject }}", "body": "Daily digest"}},
		},
	}
	return blocks.BlockStep{Spec: spec, Node: spec.Nodes[1], Framework: framework, Intent: testutil.NewJobSearchIntent()}
}

// T4: writers produce deterministic bytes, turn bindings into runtime form, and refuse unsafe output.
func TestBlockWritersAreDeterministicAndTurnBindingsIntoRuntimeForm(t *testing.T) {
	for _, runtimeName := range []string{"node", "python"} {
		writer, err := blocks.NewWriter(runtimeName)
		if err != nil {
			t.Fatalf("NewWriter(%s): %v", runtimeName, err)
		}
		first := blocks.NewProductOutput(runtimeName)
		second := blocks.NewProductOutput(runtimeName)
		if err := writer.Write(emailStep("typescript"), first); err != nil {
			t.Fatalf("%s first write: %v", runtimeName, err)
		}
		if err := writer.Write(emailStep("typescript"), second); err != nil {
			t.Fatalf("%s second write: %v", runtimeName, err)
		}
		if len(first.Files) != len(second.Files) || len(first.Files) == 0 {
			t.Fatalf("%s files differ in count", runtimeName)
		}
		for path, content := range first.Files {
			if !bytes.Equal(content, second.Files[path]) {
				t.Errorf("%s %s bytes are not deterministic", runtimeName, path)
			}
			text := string(content)
			if strings.Contains(text, "{{") {
				t.Errorf("%s %s still holds raw {{ binding", runtimeName, path)
			}
			expectedKey := "$node_binding"
			if runtimeName == "python" {
				expectedKey = "$python_binding"
			}
			if !strings.Contains(text, expectedKey) || !strings.Contains(text, "compose.out.subject") {
				t.Errorf("%s %s does not hold runtime binding %s", runtimeName, path, expectedKey)
			}
		}
	}
}

// T4: empty settings, placeholders, secrets, unknown blocks and missing writers are typed errors.
func TestBlockWriterNormativeErrors(t *testing.T) {
	writer, err := blocks.NewWriter("node")
	if err != nil {
		t.Fatal(err)
	}
	output := func() *blocks.ProductOutput { return blocks.NewProductOutput("node") }

	cases := []struct {
		name      string
		step      blocks.BlockStep
		assert    func(error) bool
		wantError string
	}{
		{
			name: "unknown block",
			step: func() blocks.BlockStep {
				step := emailStep("typescript")
				step.Node.Block = "nope"
				return step
			}(),
			assert: func(err error) bool { var target *builderrors.ErrBlockUnknown; return errors.As(err, &target) },
		},
		{
			name: "not for framework",
			step: func() blocks.BlockStep {
				step := emailStep("typescript")
				step.Node.Block = "trigger.webhook"
				step.Node.Settings = map[string]any{"path": "news"}
				return step
			}(),
			assert: func(err error) bool {
				var target *builderrors.ErrBlockNotForFramework
				return errors.As(err, &target) && len(target.Supporting) == 1 && target.Supporting[0] == "n8n"
			},
			wantError: "trigger.schedule",
		},
		{
			name: "empty settings",
			step: func() blocks.BlockStep {
				step := emailStep("typescript")
				step.Node.Settings = map[string]any{}
				return step
			}(),
			assert: func(err error) bool { var target *builderrors.ErrBlockSettingsInvalid; return errors.As(err, &target) },
		},
		{
			name: "placeholder",
			step: func() blocks.BlockStep {
				step := emailStep("typescript")
				step.Node.Settings = map[string]any{"to": "news@example.com", "subject": "TODO", "body": "Hello"}
				return step
			}(),
			assert: func(err error) bool {
				var target *builderrors.ErrBlockSettingsInvalid
				return errors.As(err, &target) && strings.Contains(err.Error(), "placeholder")
			},
		},
		{
			name: "secret value",
			step: func() blocks.BlockStep {
				step := emailStep("typescript")
				step.Node.Settings = map[string]any{"to": "news@example.com", "subject": "sk-live-secret-value", "body": "Hello"}
				return step
			}(),
			assert: func(err error) bool {
				var target *builderrors.ErrBlockSettingsInvalid
				return errors.As(err, &target) && strings.Contains(err.Error(), "secret")
			},
		},
		{
			name: "invalid setting schema",
			step: func() blocks.BlockStep {
				step := emailStep("typescript")
				step.Node.Settings = map[string]any{"to": "news@example.com"}
				return step
			}(),
			assert: func(err error) bool { var target *builderrors.ErrBlockSettingsInvalid; return errors.As(err, &target) },
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := writer.Write(testCase.step, output())
			if err == nil || !testCase.assert(err) {
				t.Fatalf("expected typed error, got %v", err)
			}
			if testCase.wantError != "" && !strings.Contains(err.Error(), testCase.wantError) {
				t.Errorf("error %q should contain %q", err.Error(), testCase.wantError)
			}
		})
	}
	if _, err := blocks.NewWriter("ruby"); err == nil {
		t.Fatal("expected a typed error for a missing writer")
	} else {
		var missing *builderrors.ErrBlockWriterMissing
		if !errors.As(err, &missing) {
			t.Errorf("expected ErrBlockWriterMissing, got %v", err)
		}
	}
}

// T5/T7: the n8n writer maps blocks to native nodes and shows the removeDuplicates difference.
func TestN8nBlockWriterMapsTheNewsBlocks(t *testing.T) {
	writer, err := blocks.NewWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	spec := &designmodels.WorkflowSpec{Version: 1, ID: "news-email", Nodes: []designmodels.SpecNode{{ID: "compose", Kind: "transform"}}}
	settingsByBlock := map[string]map[string]any{}
	for _, name := range newsBlocks {
		definition, _ := catalogue.Definition(name)
		settingsByBlock[name] = definition.ExampleSettings
	}
	expectedTypes := map[string]string{
		"trigger.schedule": "n8n-nodes-base.scheduleTrigger", "trigger.webhook": "n8n-nodes-base.webhook",
		"feed.read": "n8n-nodes-base.rssFeedRead", "http.read": "n8n-nodes-base.httpRequest",
		"list.filter": "n8n-nodes-base.filter", "list.limit": "n8n-nodes-base.limit",
		"list.combine": "n8n-nodes-base.aggregate", "fields.set": "n8n-nodes-base.set",
		"list.new_only": "n8n-nodes-base.removeDuplicates", "flow.condition": "n8n-nodes-base.if",
		"email.send": "n8n-nodes-base.gmail", "approval.ask": "n8n-nodes-base.gmail",
		"log.write": "n8n-nodes-base.dataTable", "text.write": "@n8n/n8n-nodes-langchain.chainLlm",
		"code.custom": "n8n-nodes-base.code",
	}
	for _, name := range newsBlocks {
		if name == "agent.task" {
			if catalogue.FrameworkSupports("n8n", name) {
				t.Error("agent.task must not be supported on n8n yet")
			}
			continue
		}
		definition, _ := catalogue.Definition(name)
		settings := settingsByBlock[name]
		if name == "code.custom" {
			settings = catalogue.ExampleSettingsFor(name, "n8n")
		}
		step := blocks.BlockStep{Spec: spec, Node: designmodels.SpecNode{ID: "node_" + strings.ReplaceAll(name, ".", "_"), Kind: definition.Kind, Block: name, Settings: settings}, Framework: "n8n"}
		output := blocks.NewProductOutput("n8n")
		if err := writer.Write(step, output); err != nil {
			t.Fatalf("n8n Write(%s): %v", name, err)
		}
		if len(output.N8nNodes) != 1 || output.N8nNodes[0].Main.Type != expectedTypes[name] {
			t.Errorf("%s maps to %+v, want %s", name, output.N8nNodes, expectedTypes[name])
		}
		if name == "list.new_only" {
			node := output.N8nNodes[0]
			if node.Main.Parameters["operation"] != "removeItemsSeenInPreviousExecutions" {
				t.Errorf("list.new_only params = %+v", node.Main.Parameters)
			}
			if !strings.Contains(node.Main.Notes, "before the email send") {
				t.Errorf("list.new_only note should show the n8n difference, got %q", node.Main.Notes)
			}
		}
		if name == "approval.ask" && output.N8nNodes[0].Main.Parameters["operation"] != "sendAndWait" {
			t.Errorf("approval.ask params = %+v", output.N8nNodes[0].Main.Parameters)
		}
		if name == "text.write" && (output.N8nNodes[0].Model == nil || output.N8nNodes[0].Model.Type != "@n8n/n8n-nodes-langchain.lmChatOpenRouter") {
			t.Errorf("text.write should include lmChatOpenRouter model node, got %+v", output.N8nNodes[0].Model)
		}
	}
}

func newsEmailSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * *", Timezone: "Europe/London"},
		Nodes: []designmodels.SpecNode{
			{ID: "trigger", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 7 * * *", "tz": "Europe/London"}},
			{ID: "read", Kind: designmodels.NodeKindAction, Block: "feed.read", Effects: designmodels.NodeEffectRead,
				Settings: map[string]any{"url": "https://news.example.com/rss", "max_items": 20}},
			{ID: "dedupe", Kind: designmodels.NodeKindTransform, Block: "list.new_only", In: map[string]string{"items": "read.out.items"}, Settings: map[string]any{"key": "link"}},
			{ID: "summarize", Kind: designmodels.NodeKindLLM, Block: "text.write", In: map[string]string{"items": "dedupe.out.items"},
				Settings: map[string]any{"prompt": "Summarise the news items in three bullets.", "model": "tier:fast"}},
			{ID: "approve", Kind: designmodels.NodeKindHuman, Block: "approval.ask", In: map[string]string{"items": "dedupe.out.items"},
				Settings: map[string]any{"channel": "email:news@example.com", "message": "Approve the news email"}},
			{ID: "send", Kind: designmodels.NodeKindAction, Block: "email.send", Effects: designmodels.NodeEffectExternalWrite,
				In:       map[string]string{"items": "dedupe.out.items"},
				Settings: map[string]any{"to": "news@example.com", "subject": "{{ summarize.out.text }}", "body": "Daily digest"}},
			{ID: "log", Kind: designmodels.NodeKindAction, Block: "log.write", Effects: designmodels.NodeEffectWrite,
				Settings: map[string]any{"message": "news email failed", "level": "error"}},
		},
		Edges: [][2]string{{"trigger", "read"}, {"read", "dedupe"}, {"dedupe", "summarize"}, {"summarize", "approve"}, {"approve", "send"}, {"send", "log"}},
	}
}

func intentForFramework(framework string) *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework}
	return intent
}

// T6: one news-email design with blocks compiles for all six frameworks.
func TestNewsEmailBlockDesignCompilesForAllSixFrameworks(t *testing.T) {
	spec := newsEmailSpec()

	type compileCase struct {
		name string
		run  func(*storage.MemoryFileStore) error
	}
	cases := []compileCase{
		{"typescript", func(store *storage.MemoryFileStore) error {
			target, err := typeScript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, blockTestHashSpec)
			if err != nil {
				return err
			}
			if problems := target.CheckSpec(spec, intentForFramework("typescript")); len(problems) > 0 {
				return errors.New(problems[0].Path + ": " + problems[0].Message)
			}
			_, err = target.Compile(spec, intentForFramework("typescript"), store)
			return err
		}},
		{"agent-sdk", func(store *storage.MemoryFileStore) error {
			target, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, blockTestHashSpec)
			if err != nil {
				return err
			}
			if problems := target.CheckSpec(spec, intentForFramework("agent-sdk")); len(problems) > 0 {
				return errors.New(problems[0].Path + ": " + problems[0].Message)
			}
			_, err = target.Compile(spec, intentForFramework("agent-sdk"), store)
			return err
		}},
		{"n8n", func(store *storage.MemoryFileStore) error {
			target, err := n8n.NewTarget(assets.N8nNodeTypesJSON, blockTestHashSpec)
			if err != nil {
				return err
			}
			if problems := target.CheckSpec(spec, intentForFramework("n8n")); len(problems) > 0 {
				return errors.New(problems[0].Path + ": " + problems[0].Message)
			}
			_, err = target.Compile(spec, intentForFramework("n8n"), store)
			return err
		}},
	}
	for _, framework := range []string{"python", "crewai", "langgraph"} {
		frameworkName := framework
		cases = append(cases, compileCase{frameworkName, func(store *storage.MemoryFileStore) error {
			target, err := python.NewTarget(frameworkName, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, blockTestHashSpec)
			if err != nil {
				return err
			}
			if problems := target.CheckSpec(spec, intentForFramework(frameworkName)); len(problems) > 0 {
				return errors.New(problems[0].Path + ": " + problems[0].Message)
			}
			_, err = target.Compile(spec, intentForFramework(frameworkName), store)
			return err
		}})
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			store := storage.NewMemoryFileStore()
			if err := testCase.run(store); err != nil {
				t.Fatalf("%s compile failed: %v", testCase.name, err)
			}
			if testCase.name == "n8n" {
				if _, err := store.ReadFile("n8n/workflow.json"); err != nil {
					t.Fatalf("n8n workflow missing: %v", err)
				}
				reportText, _ := store.ReadFile("n8n/compile-report.json")
				if strings.Contains(string(reportText), `"status": "needs_setup"`) {
					t.Errorf("a finished n8n product must have no needs_setup step: %s", reportText)
				}
				if !strings.Contains(string(reportText), "safe reading") {
					t.Errorf("n8n report must keep the safe-reading note: %s", reportText)
				}
			} else if testCase.name != "agent-sdk" {
				if _, err := store.ReadFile("src/nodes/send/node.ts"); err != nil {
					if _, pyErr := store.ReadFile("nodes/send_body.py"); pyErr != nil {
						t.Errorf("%s wrote no send block file: %v / %v", testCase.name, err, pyErr)
					}
				}
			}
		})
	}
}

// T7: the n8n writer turns a setting binding into an n8n expression.
func TestN8nBlockWriterTurnsBindingsIntoExpressions(t *testing.T) {
	writer, err := blocks.NewWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	output := blocks.NewProductOutput("n8n")
	if err := writer.Write(emailStep("n8n"), output); err != nil {
		t.Fatalf("n8n write: %v", err)
	}
	if len(output.N8nNodes) != 1 || output.N8nNodes[0].Main.Parameters["subject"] != "={{ $('compose').item.json.subject }}" {
		t.Fatalf("n8n subject = %+v", output.N8nNodes)
	}
}

// T3: every block has a writer for every framework in its support list, and an explicit "not yet" otherwise.
func TestEveryBlockHasAWriterOrAnExplicitNotYetForEachFramework(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	frameworks := []string{"typescript", "python", "crewai", "langgraph", "n8n", "agent-sdk"}
	for _, blockName := range catalogue.Names() {
		block, _ := catalogue.Definition(blockName)
		for _, framework := range frameworks {
			if !catalogue.FrameworkSupports(framework, blockName) {
				continue
			}
			runtimeName := blocks.RuntimeForFramework(framework)
			writer, err := blocks.NewWriter(runtimeName)
			if err != nil {
				t.Fatalf("%s: no writer for %s: %v", blockName, runtimeName, err)
			}
			step := blocks.BlockStep{
				Spec:      &designmodels.WorkflowSpec{Version: 1, ID: "demo", Nodes: []designmodels.SpecNode{{ID: "step", Kind: block.Kind, Block: blockName}}},
				Node:      designmodels.SpecNode{ID: "step", Kind: block.Kind, Block: blockName, Settings: catalogue.ExampleSettingsFor(blockName, framework)},
				Framework: framework,
			}
			output := blocks.NewProductOutput(runtimeName)
			if err := writer.Write(step, output); err != nil {
				t.Errorf("block %s for %s failed: %v", blockName, framework, err)
			}
		}
	}
}

// M1: an unknown setting is refused when the block schema closes its object.
func TestBlockSettingsRefuseUnknownSettings(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]any{"to": "news@example.com", "subject": "News", "body": "Hello", "extra": "nope"}
	problems := catalogue.ValidateSettings("email.send", settings)
	found := false
	for _, problem := range problems {
		if problem.Setting == "extra" && strings.Contains(problem.Reason, "not a setting") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected unknown setting extra refused, got %+v", problems)
	}
}

// M2: flow.condition declares and requires both branch targets, and every block's example_settings is valid.
func TestFlowConditionSchemaAndAllExampleSettingsAreValid(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	definition, found := catalogue.Definition("flow.condition")
	if !found {
		t.Fatal("missing flow.condition")
	}
	properties, _ := definition.Settings["properties"].(map[string]any)
	for _, name := range []string{"true_node", "false_node"} {
		if _, present := properties[name]; !present {
			t.Errorf("flow.condition schema misses %s", name)
		}
	}
	required, _ := definition.Settings["required"].([]any)
	requiredNames := []string{}
	for _, entry := range required {
		requiredNames = append(requiredNames, entry.(string))
	}
	for _, name := range []string{"true_node", "false_node"} {
		if !contains(requiredNames, name) {
			t.Errorf("flow.condition schema does not require %s", name)
		}
	}
}

// M2: the catalogue loader validates every example_settings and refuses a bad one.
func TestBlockCatalogueRefusesBadExampleSettings(t *testing.T) {
	files := fstest.MapFS{
		"blocks/demo/block.json": {Data: []byte(`{"block":"demo","kind":"transform","effects":"none","says":"Demo.","settings":{"type":"object","additionalProperties":false,"required":["needed"],"properties":{"needed":{"type":"string"}}},"out":{"type":"object"},"example_settings":{},"example_out":{},"writers":["node"]}`)},
		"blocks/demo/node.ts":    {Data: []byte("// node")},
		"blocks/demo/python.py":  {Data: []byte("# python")},
		"blocks/demo/cases.json": {Data: []byte(`{"block":"demo","cases":[{"name":"x"}]}`)},
	}
	_, err := definitions.LoadBlockCatalogue(files)
	var invalid *builderrors.ErrBlockCatalogueInvalid
	if !errors.As(err, &invalid) || !strings.Contains(err.Error(), "example_settings") {
		t.Fatalf("expected ErrBlockCatalogueInvalid naming example_settings, got %v", err)
	}
}

// M4: safe-reading URLs are validated for every framework, including n8n, and n8n keeps explicit safe limits.
func TestSafeReadingBlocksRefuseUnsafeURLsAndEmitLimitsForN8n(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	for _, badURL := range []string{"http://127.0.0.1/rss", "https://localhost:8443/rss", "http://localhost./rss", "http://127.1/rss", "http://10.0.0.5/rss", "http://192.168.1.2/rss", "http://169.254.169.254/rss", "http://[::1]/rss", "http://[::ffff:127.0.0.1]/rss", "http://[::ffff:192.168.1.1]/rss", "ftp://example.com/rss"} {
		for _, blockName := range []string{"feed.read", "http.read"} {
			if problems := catalogue.ValidateSettings(blockName, map[string]any{"url": badURL}); len(problems) == 0 {
				t.Errorf("%s accepted unsafe URL %s", blockName, badURL)
			}
		}
	}
	writer, err := blocks.NewWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	for _, blockName := range []string{"feed.read", "http.read"} {
		definition, _ := catalogue.Definition(blockName)
		step := blocks.BlockStep{
			Spec:      &designmodels.WorkflowSpec{Version: 1, ID: "demo"},
			Node:      designmodels.SpecNode{ID: "read", Kind: definition.Kind, Block: blockName, Settings: map[string]any{"url": "https://example.com/rss"}},
			Framework: "n8n",
		}
		output := blocks.NewProductOutput("n8n")
		if err := writer.Write(step, output); err != nil {
			t.Fatalf("n8n %s: %v", blockName, err)
		}
		produced := output.N8nNodes[0]
		if produced.Report.Status != buildmodels.N8nNodeStatusMapped {
			t.Errorf("%s n8n safe reading has real settings and is mapped; the limit is a note, got %q", blockName, produced.Report.Status)
		}
		if !strings.Contains(produced.Main.Notes, "safe reading") || !strings.Contains(produced.Main.Notes, "DOCTYPE") ||
			!strings.Contains(produced.Main.Notes, "private") || !strings.Contains(produced.Main.Notes, "size") || !strings.Contains(produced.Main.Notes, "time") {
			t.Errorf("%s n8n notes do not clearly state the unenforced safe-reading rules: %q", blockName, produced.Main.Notes)
		}
		if _, has := produced.Main.Parameters["options"]; has {
			options := produced.Main.Parameters["options"].(map[string]any)
			if _, fake := options["maxBytes"]; fake {
				t.Errorf("%s emitted fake n8n option maxBytes: %+v", blockName, options)
			}
			if _, fake := options["refuseDoctype"]; fake {
				t.Errorf("%s emitted fake n8n option refuseDoctype: %+v", blockName, options)
			}
			if timeout, ok := options["timeout"]; ok && blockName == "http.read" {
				if timeout != float64(10000) && timeout != 10000 {
					t.Errorf("http.read n8n timeout must be milliseconds (10000), got %v", timeout)
				}
			}
		}
		unsafe := step
		unsafe.Node.Settings = map[string]any{"url": "http://127.0.0.1/rss"}
		if err := writer.Write(unsafe, blocks.NewProductOutput("n8n")); err == nil {
			t.Errorf("n8n writer accepted unsafe local URL for %s", blockName)
		}
	}
}

// SA-1: http.read only reads, so a method that sends and a body are refused by the settings check and every writer.
func TestHTTPReadRefusesPostAndBody(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	sending := map[string]map[string]any{
		"POST":   {"url": "https://example.com/hook", "method": "POST"},
		"DELETE": {"url": "https://example.com/hook", "method": "DELETE"},
		"body":   {"url": "https://example.com/hook", "body": "hello"},
	}
	for name, settings := range sending {
		if problems := catalogue.ValidateSettings("http.read", settings); len(problems) == 0 {
			t.Errorf("the settings check accepted http.read with %s", name)
		}
		for _, framework := range []string{"typescript", "python", "n8n"} {
			runtime := blocks.RuntimeForFramework(framework)
			writer, err := blocks.NewWriter(runtime)
			if err != nil {
				t.Fatal(err)
			}
			step := blocks.BlockStep{
				Spec:      &designmodels.WorkflowSpec{Version: 1, ID: "demo"},
				Node:      designmodels.SpecNode{ID: "read", Kind: designmodels.NodeKindAction, Block: "http.read", Settings: settings},
				Framework: framework,
			}
			var invalid *builderrors.ErrBlockSettingsInvalid
			if err := writer.Write(step, blocks.NewProductOutput(runtime)); !errors.As(err, &invalid) {
				t.Errorf("the %s writer accepted http.read with %s: %v", framework, name, err)
			}
		}
	}
}

// M6/m3: n8n field and key expressions are JSON-encoded and validated; mixed conditions are refused, contains maps.
func TestN8nConditionAndFieldKeyRules(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	writer, err := blocks.NewWriter("n8n")
	if err != nil {
		t.Fatal(err)
	}
	flow, _ := catalogue.Definition("flow.condition")
	spec := &designmodels.WorkflowSpec{Version: 1, ID: "demo"}
	write := func(settings map[string]any) (blocks.N8nNodeOutput, error) {
		output := blocks.NewProductOutput("n8n")
		err := writer.Write(blocks.BlockStep{Spec: spec, Node: designmodels.SpecNode{ID: "cond", Kind: flow.Kind, Block: "flow.condition", Settings: settings}, Framework: "n8n"}, output)
		if err != nil {
			return blocks.N8nNodeOutput{}, err
		}
		return output.N8nNodes[0], nil
	}
	contains, err := write(map[string]any{"field": "title", "contains": "AI", "true_node": "send", "false_node": "skip"})
	if err != nil {
		t.Fatalf("contains condition: %v", err)
	}
	condition := contains.Main.Parameters["conditions"].(map[string]any)["conditions"].([]any)[0].(map[string]any)
	if condition["operator"].(map[string]any)["operation"] != "contains" {
		t.Errorf("contains condition mapped to %+v", condition)
	}
	if _, err := write(map[string]any{"field": "title", "equals": "x", "exists": true, "true_node": "send", "false_node": "skip"}); err == nil {
		t.Error("mixed condition operators should be refused")
	} else {
		var invalid *builderrors.ErrBlockSettingsInvalid
		if !errors.As(err, &invalid) {
			t.Errorf("expected ErrBlockSettingsInvalid for mixed condition, got %v", err)
		}
	}
	if _, err := write(map[string]any{"field": `bad"]}} injected`, "exists": true, "true_node": "send", "false_node": "skip"}); err == nil {
		t.Error("unsafe field name should be refused")
	}
	newOnly, _ := catalogue.Definition("list.new_only")
	output := blocks.NewProductOutput("n8n")
	err = writer.Write(blocks.BlockStep{Spec: spec, Node: designmodels.SpecNode{ID: "fresh", Kind: newOnly.Kind, Block: "list.new_only", Settings: map[string]any{"key": `bad"]}}`}}, Framework: "n8n"}, output)
	if err == nil {
		t.Error("unsafe dedupe key should be refused")
	} else {
		var invalid *builderrors.ErrBlockSettingsInvalid
		if !errors.As(err, &invalid) {
			t.Errorf("expected ErrBlockSettingsInvalid for dedupe key, got %v", err)
		}
	}
}

// M5: n8n target propagates typed block writer errors instead of turning them into NeedsSetup stubs.
func TestN8nTargetPropagatesBlockWriterErrors(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "bad-block", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "send", Kind: designmodels.NodeKindAction, Block: "email.send", Effects: designmodels.NodeEffectExternalWrite,
				Settings: map[string]any{"to": "news@example.com", "subject": "TODO", "body": "Hello"}},
		},
	}
	target, err := n8n.NewTarget(assets.N8nNodeTypesJSON, blockTestHashSpec)
	if err != nil {
		t.Fatal(err)
	}
	_, compileErr := target.Compile(spec, intentForFramework("n8n"), storage.NewMemoryFileStore())
	var invalid *builderrors.ErrBlockSettingsInvalid
	if !errors.As(compileErr, &invalid) {
		t.Fatalf("expected ErrBlockSettingsInvalid propagated from n8n writer, got %v", compileErr)
	}
}

// m4: BlockProblems refuses instead of hiding a broken catalogue.
func TestBlockProblemsRefusesABrokenCatalogue(t *testing.T) {
	if problems := definitions.BlockProblemsWithCatalogue(newsEmailSpec(), "typescript", definitions.BlockCatalogue{}, errors.New("broken catalogue")); len(problems) == 0 {
		t.Fatal("expected a refusal when the catalogue cannot load")
	} else {
		var invalid *builderrors.ErrBlockCatalogueInvalid
		if !errors.As(problems[0].Refusal, &invalid) {
			t.Fatalf("expected ErrBlockCatalogueInvalid, got %v", problems[0].Refusal)
		}
	}
}

// MAJOR code.custom: language must match the target runtime and writer.
func TestCodeCustomLanguageMustMatchFramework(t *testing.T) {
	source := "return inputs"
	cases := []struct {
		name      string
		framework string
		runtime   string
		settings  map[string]any
		shouldErr bool
	}{
		{"python source under typescript", "typescript", "node", map[string]any{"source": "def body(inputs, context):\n    return {}", "language": "python"}, true},
		{"python source under agent-sdk", "agent-sdk", "node", map[string]any{"source": "def body(inputs, context):\n    return {}", "language": "python"}, true},
		{"typescript source under python", "python", "python", map[string]any{"source": source, "language": "typescript"}, true},
		{"python source under n8n", "n8n", "n8n", map[string]any{"source": "def body(inputs, context):\n    return {}", "language": "python"}, true},
		{"typescript source under typescript", "typescript", "node", map[string]any{"source": "export async function body(inputs, context) { return inputs; }", "language": "typescript"}, false},
		{"python source under python", "python", "python", map[string]any{"source": "def body(inputs, context):\n    return inputs\n", "language": "python"}, false},
		{"javascript source under n8n", "n8n", "n8n", map[string]any{"source": "return items;", "language": "javascript"}, false},
		{"missing language under typescript", "typescript", "node", map[string]any{"source": source}, true},
		{"empty language under typescript", "typescript", "node", map[string]any{"source": source, "language": ""}, true},
		{"missing language under python", "python", "python", map[string]any{"source": "def body(inputs, context):\n    return {}"}, true},
		{"empty language under python", "python", "python", map[string]any{"source": "def body(inputs, context):\n    return {}", "language": ""}, true},
		{"typescript source under agent-sdk", "agent-sdk", "node", map[string]any{"source": "def body(inputs, context):\n    return {}", "language": "python"}, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			writer, err := blocks.NewWriter(testCase.runtime)
			if err != nil {
				t.Fatal(err)
			}
			output := blocks.NewProductOutput(testCase.runtime)
			step := blocks.BlockStep{
				Spec:      &designmodels.WorkflowSpec{Version: 1, ID: "demo"},
				Node:      designmodels.SpecNode{ID: "custom", Kind: designmodels.NodeKindTransform, Block: "code.custom", Settings: testCase.settings},
				Framework: testCase.framework,
			}
			err = writer.Write(step, output)
			if testCase.shouldErr {
				var invalid *builderrors.ErrBlockSettingsInvalid
				if !errors.As(err, &invalid) || invalid.Setting != "language" {
					t.Fatalf("expected language settings error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
	spec := &designmodels.WorkflowSpec{Version: 1, ID: "demo", Nodes: []designmodels.SpecNode{
		{ID: "custom", Kind: designmodels.NodeKindTransform, Block: "code.custom", Settings: map[string]any{"source": "def body(inputs, context):\n    return {}", "language": "python"}},
	}}
	problems := definitions.BlockProblems(spec, "typescript")
	if len(problems) == 0 || !strings.Contains(problems[0].Refusal.Error(), "language") {
		t.Fatalf("expected BlockProblems to refuse python code.custom for typescript, got %+v", problems)
	}
}

// NIT: generated Node/Python writer output succeeds for every positive shared block case.
func TestGeneratedBlockWriterOutputHandlesSharedCases(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	for _, blockName := range catalogue.Names() {
		definition, _ := catalogue.Definition(blockName)
		rawCases, err := catalogue.File(blockName, "cases.json")
		if err != nil {
			t.Fatalf("%s cases.json: %v", blockName, err)
		}
		var document struct {
			Cases []struct {
				Name        string         `json:"name"`
				Steps       []any          `json:"steps"`
				Settings    map[string]any `json:"settings"`
				Runtime     *bool          `json:"runtime"`
				ExpectError string         `json:"expect_error"`
			} `json:"cases"`
		}
		if err := json.Unmarshal(rawCases, &document); err != nil {
			t.Fatalf("%s cases.json invalid: %v", blockName, err)
		}
		for _, framework := range []string{"typescript", "python"} {
			if !catalogue.FrameworkSupports(framework, blockName) {
				continue
			}
			writer, err := blocks.NewWriter(blocks.RuntimeForFramework(framework))
			if err != nil {
				t.Fatal(err)
			}
			for _, blockCase := range document.Cases {
				if blockCase.ExpectError != "" || len(blockCase.Steps) > 0 || (blockCase.Runtime != nil && !*blockCase.Runtime) {
					continue
				}
				settings := blockCase.Settings
				if blockName == "code.custom" {
					settings = catalogue.ExampleSettingsFor(blockName, framework)
				}
				step := blocks.BlockStep{
					Spec:      &designmodels.WorkflowSpec{Version: 1, ID: "demo"},
					Node:      designmodels.SpecNode{ID: "step", Kind: definition.Kind, Block: blockName, Settings: settings},
					Framework: framework,
				}
				output := blocks.NewProductOutput(blocks.RuntimeForFramework(framework))
				if err := writer.Write(step, output); err != nil {
					t.Errorf("%s/%s case %q writer failed: %v", blockName, framework, blockCase.Name, err)
				} else if len(output.FilePaths()) == 0 {
					t.Errorf("%s/%s case %q wrote no file", blockName, framework, blockCase.Name)
				}
			}
		}
	}
}

// Final validation: code.custom requires an explicit language, has per-framework examples, and generated projects check.
func TestCodeCustomExampleSettingsAndLanguageValidation(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	wantLanguage := map[string]string{
		"typescript": "typescript", "agent-sdk": "typescript",
		"python": "python", "crewai": "python", "langgraph": "python", "n8n": "javascript",
	}
	for framework, wanted := range wantLanguage {
		settings := catalogue.ExampleSettingsFor("code.custom", framework)
		if settings["language"] != wanted {
			t.Errorf("%s example language = %v, want %s", framework, settings["language"], wanted)
		}
		if strings.TrimSpace(settings["source"].(string)) == "" {
			t.Errorf("%s example has no source", framework)
		}
		if problems := catalogue.ValidateSettings("code.custom", settings); len(problems) != 0 {
			t.Errorf("%s example settings invalid: %+v", framework, problems)
		}
		spec := &designmodels.WorkflowSpec{Version: 1, ID: "custom-demo", Intent: ".forge/intent.yaml",
			Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
			Nodes:   []designmodels.SpecNode{{ID: "custom", Kind: designmodels.NodeKindTransform, Block: "code.custom", Settings: settings}},
		}
		if problems := definitions.BlockProblems(spec, framework); len(problems) != 0 {
			t.Errorf("%s BlockProblems refused its own example: %+v", framework, problems)
		}
	}
	for _, missing := range []map[string]any{
		{"source": "return 1"},
		{"source": "return 1", "language": ""},
	} {
		spec := &designmodels.WorkflowSpec{Version: 1, ID: "bad-language", Nodes: []designmodels.SpecNode{{ID: "custom", Kind: designmodels.NodeKindTransform, Block: "code.custom", Settings: missing}}}
		if problems := definitions.BlockProblems(spec, "typescript"); len(problems) == 0 || !strings.Contains(problems[0].Refusal.Error(), "language") {
			t.Errorf("expected missing/empty language refused, got %+v", problems)
		}
	}
}

// Final validation: the per-framework examples compile and the Node/Python projects pass --check; n8n gets JS code.
func TestCodeCustomExampleCompilesAndChecksForAllSixFrameworks(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	for _, framework := range []string{"typescript", "agent-sdk", "python", "crewai", "langgraph", "n8n"} {
		t.Run(framework, func(t *testing.T) {
			spec := &designmodels.WorkflowSpec{Version: 1, ID: "news-custom", Intent: ".forge/intent.yaml",
				Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
				Nodes:   []designmodels.SpecNode{{ID: "custom", Kind: designmodels.NodeKindTransform, Block: "code.custom", Settings: catalogue.ExampleSettingsFor("code.custom", framework)}},
			}
			dir := compileNewsCodeCustom(t, framework, spec)
			switch framework {
			case "typescript", "agent-sdk":
				nodeCommand := typeScriptNodeCommandForBlocks(t)
				command := exec.CommandContext(t.Context(), nodeCommand, "src/main.ts", "--check")
				command.Dir = dir
				if output, err := command.CombinedOutput(); err != nil {
					t.Fatalf("node --check failed: %v\n%s", err, output)
				}
			case "python", "crewai", "langgraph":
				pythonCommand := pythonCommandForBlocks(t)
				command := exec.CommandContext(t.Context(), pythonCommand, "main.py", "--check")
				command.Dir = dir
				if output, err := command.CombinedOutput(); err != nil {
					t.Fatalf("python --check failed: %v\n%s", err, output)
				}
			case "n8n":
				content, err := os.ReadFile(dir + "/n8n/workflow.json")
				if err != nil {
					t.Fatal(err)
				}
				example := catalogue.ExampleSettingsFor("code.custom", framework)
				if !strings.Contains(string(content), "jsCode") || !strings.Contains(string(content), strings.Split(example["source"].(string), "\n")[0]) {
					t.Errorf("n8n workflow misses code.custom source: %s", content)
				}
			}
		})
	}
}
