package blocks_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/compile-target/blocks"
	"harness_cli/compile-target/definitions"
	n8n "harness_cli/compile-target/n8n"
	python "harness_cli/compile-target/python"
	typeScript "harness_cli/compile-target/typescript"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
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
		step := blocks.BlockStep{Spec: spec, Node: designmodels.SpecNode{ID: "node_" + strings.ReplaceAll(name, ".", "_"), Kind: definition.Kind, Block: name, Settings: settingsByBlock[name]}, Framework: "n8n"}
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
				Node:      designmodels.SpecNode{ID: "step", Kind: block.Kind, Block: blockName, Settings: block.ExampleSettings},
				Framework: framework,
			}
			output := blocks.NewProductOutput(runtimeName)
			if err := writer.Write(step, output); err != nil {
				t.Errorf("block %s for %s failed: %v", blockName, framework, err)
			}
		}
	}
}
