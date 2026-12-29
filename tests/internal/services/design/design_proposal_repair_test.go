package design_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
)

// The hn-digest run: the architect gave http.read an invented "authentication: none" and an AI block the kind of an
// action; Go fixes what the block decides by itself, and leaves invented settings with a meaning to the repair.
func TestAutoFixBlockNodesSetsKindAndEffectsAndDropsOnlyEmptyInventedSettings(t *testing.T) {
	spec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{
		{ID: "fetch", Kind: "transform", Block: "http.read", Effects: "none",
			Settings: map[string]any{"url": "https://example.com/a.json", "authentication": "none", "ids_source": "fetch_ids.out.ids"}},
		{ID: "own", Kind: "action", Uses: "mcp:x/create_post", Effects: "external_write"},
	}}

	fixed, notes, err := design.AutoFixBlockNodes(spec)
	if err != nil {
		t.Fatalf("AutoFixBlockNodes: %v", err)
	}

	fetch := fixed.Nodes[0]
	if fetch.Kind != "action" || fetch.Effects != "read" {
		t.Errorf("fetch = %+v, want the kind and effects of http.read", fetch)
	}
	if _, kept := fetch.Settings["authentication"]; kept {
		t.Errorf("settings = %v, want the empty invented setting removed", fetch.Settings)
	}
	if fetch.Settings["ids_source"] != "fetch_ids.out.ids" || fetch.Settings["url"] != "https://example.com/a.json" {
		t.Errorf("settings = %v, want the real setting and the invented one with a meaning kept", fetch.Settings)
	}
	if fixed.Nodes[1].Kind != "action" || len(notes) != 3 {
		t.Errorf("notes = %q, want three fixes and the node without a block left alone", notes)
	}
	if spec.Nodes[0].Kind != "transform" {
		t.Errorf("the input spec was changed; AutoFixBlockNodes must work on a copy")
	}
}

func TestPersonAskedForNoAIReadsTheProcessingAnswerAndTheGoal(t *testing.T) {
	testCases := []struct {
		name   string
		intent *intakemodels.IntentContract
		want   bool
	}{
		{name: "list chosen by the person", intent: &intakemodels.IntentContract{Goal: "fetch stories",
			Assumptions: []intakemodels.Assumption{{Slot: "processing", Value: "list"}}}, want: true},
		{name: "list only assumed by Forge", intent: &intakemodels.IntentContract{Goal: "fetch stories",
			Assumptions: []intakemodels.Assumption{{Slot: "processing", Value: "list", Assumed: true}}}, want: false},
		{name: "the goal says no AI summary", intent: &intakemodels.IntentContract{Goal: "Save the top 5 stories, no AI summary"}, want: true},
		{name: "an AI summary is wanted", intent: &intakemodels.IntentContract{Goal: "Summarise the top 5 stories",
			Assumptions: []intakemodels.Assumption{{Slot: "processing", Value: "AI summary"}}}, want: false},
		{name: "the person's AI answer wins over goal words", intent: &intakemodels.IntentContract{Goal: "no AI jargon in the summary",
			Assumptions: []intakemodels.Assumption{{Slot: "processing", Value: "AI summary"}}}, want: false},
		{name: "no air is not no AI", intent: &intakemodels.IntentContract{Goal: "Summarize with AI and alert me when there is no air quality data"}, want: false},
		{name: "no model numbers is not no AI", intent: &intakemodels.IntentContract{Goal: "list phones with no model numbers"}, want: false},
		{name: "casino aid is not no AI", intent: &intakemodels.IntentContract{Goal: "track casino aid grants"}, want: false},
		{name: "without an LLM", intent: &intakemodels.IntentContract{Goal: "Build the list without an LLM"}, want: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := design.PersonAskedForNoAI(testCase.intent); got != testCase.want {
				t.Errorf("PersonAskedForNoAI = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestNoAIProblemsNamesEveryLLMNodeOnlyWhenThePersonAskedForNoAI(t *testing.T) {
	spec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{
		{ID: "fetch", Kind: "action", Block: "http.read"},
		{ID: "write_report", Kind: "llm", Block: "text.write"},
		{ID: "research", Kind: "agent", Block: "agent.task"},
		{ID: "own_agent", Kind: "agent"},
	}}
	noAI := &intakemodels.IntentContract{Goal: "save the stories, no AI summary"}

	problems := design.NoAIProblems(spec, noAI)

	if len(problems) != 3 || !strings.Contains(problems[0], "write_report") || !strings.Contains(problems[0], "the person asked for no AI step") {
		t.Errorf("problems = %q, want the llm node and both agent nodes named", problems)
	}
	if others := design.NoAIProblems(spec, &intakemodels.IntentContract{Goal: "summarise the stories"}); len(others) != 0 {
		t.Errorf("problems = %q, want none when AI is allowed", others)
	}
}

func TestRepairHintsSayHowToFixEachKindOfProblemOnce(t *testing.T) {
	problems := []string{
		"spec: nodes[1].settings.authentication: is not a setting of this block",
		"spec: nodes[2].settings.ids_source: is not a setting of this block",
		"spec: nodes[4].settings.prompt: may only contain a binding like {{ compose.out.subject }}",
		"title must be 1 to 80 characters",
		"spec: nodes[3].settings.method: must be one of the listed values",
	}

	hints := design.RepairHints(problems)

	if len(hints) != 3 || !strings.Contains(hints[0], "file.write") || !strings.Contains(hints[1], "text.format") || !strings.Contains(hints[2], "connector") {
		t.Errorf("hints = %q, want one hint per kind of problem, none for a problem without one", hints)
	}
}

// A design for a person who asked for no AI rejects an llm node, and every repair is told how to fix it, with the
// settings of the blocks and the agent's guidance; after the first proposal two repairs run before design fails.
func TestNoAIDesignRepairsTwiceWithHintsBlockSettingsAndGuidance(t *testing.T) {
	harness := newDesignTestHarness(t)
	intent := testutil.NewXPostingIntent()
	intent.Goal += " No AI summary."
	if err := intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent); err != nil {
		t.Fatalf("arrange intent: %v", err)
	}
	ctx := shared.WithDesignGuidance(context.Background(), "write the file with file.write")

	_, err := harness.newService().ProposeVariants(ctx, 1)

	var invalid *designerrors.ErrVariantProposalInvalid
	if !errors.As(err, &invalid) || !strings.Contains(invalid.Problems[0], "the person asked for no AI step") {
		t.Fatalf("err = %v, want the proposal with an llm node refused for a no-AI request", err)
	}
	repairRequests := harness.coreAdapter.requestsWithKey("a-repair")
	if len(repairRequests) != 2 {
		t.Fatalf("repair runs = %d, want 2 (three attempts in all)", len(repairRequests))
	}
	prompt := repairRequests[0].Prompt
	for _, wanted := range []string{`<data name="how_to_fix">`, "Replace the llm node with text.format", `<data name="block_settings">`,
		"The person asked for no AI step", "write the file with file.write"} {
		if !strings.Contains(prompt, wanted) {
			t.Errorf("repair prompt does not hold %q:\n%s", wanted, prompt)
		}
	}
}

// The hn-digest chain: the skeleton binds http.read_each to the list body of the http.read before it, text.format to
// the fetched items and file.write to the rendered text, so the architect does not have to write the bindings.
func TestSkeletonBindsTheInputsOfTheDataBlocks(t *testing.T) {
	harness := newDesignTestHarness(t)
	dataBlocks := `{"blocks":[{"id":"top_ids","block":"http.read"},{"id":"stories","block":"http.read_each"},` +
		`{"id":"render","block":"text.format"},{"id":"save","block":"file.write"}],`
	_, defaultPlan, _ := strings.Cut(designTestDefaultBlockPlan, `"plan":`)
	harness.coreAdapter.replies["context"] = []designCoreReply{{structuredOutput: dataBlocks + `"plan":` + defaultPlan}}

	_, _ = harness.newService().ProposeVariants(context.Background(), 1)

	fillRequests := harness.coreAdapter.requestsWithKey("a")
	if len(fillRequests) == 0 {
		t.Fatalf("expected the fill call of variant a")
	}
	prompt := fillRequests[0].Prompt
	for _, wanted := range []string{`"in":{"items":"top_ids.out.body"}`, `"in":{"items":"stories.out.items"}`, `"in":{"text":"render.out.text"}`} {
		if !strings.Contains(prompt, wanted) {
			t.Errorf("skeleton does not hold %s:\n%s", wanted, prompt)
		}
	}
}

// The hn-digest first proposal declared text.write as a file write: Go must not "fix" it into an AI node that writes
// nothing; the check reports it and the hint names file.write.
func TestAutoFixNeverWeakensTheEffectsANodeDeclares(t *testing.T) {
	spec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{
		{ID: "write_report", Kind: "action", Block: "text.write", Effects: "write", Settings: map[string]any{"prompt": "x"}},
		{ID: "post", Kind: "action", Block: "http.read", Effects: "external_write", Settings: map[string]any{"url": "https://example.com"}},
	}}

	fixed, notes, err := design.AutoFixBlockNodes(spec)

	if err != nil || len(notes) != 0 {
		t.Fatalf("notes = %q, err = %v; want nothing fixed", notes, err)
	}
	if fixed.Nodes[0].Kind != "action" || fixed.Nodes[0].Effects != "write" || fixed.Nodes[1].Effects != "external_write" {
		t.Errorf("nodes = %+v, want the declared kind and effects kept for the check to report", fixed.Nodes)
	}
	hints := design.RepairHints([]string{"spec: nodes[0].effects: block text.write needs effects none"})
	if len(hints) != 1 || !strings.Contains(hints[0], "file.write") {
		t.Errorf("hints = %q, want the hint that names the block made for the step", hints)
	}
}

// The agent's guidance stays in force when the person then asks to change something: both are the change request.
func TestChangeRequestKeepsTheAgentsGuidance(t *testing.T) {
	harness := newDesignTestHarness(t)
	prompter := &designScriptedPrompter{answers: []string{"change", "send a summary email too", "accept"}}
	ctx := shared.WithDesignGuidance(context.Background(), "write the file with file.write")

	_, err := harness.newService().RunDesign(ctx, 1, prompter)

	if err != nil {
		t.Fatalf("RunDesign: %v", err)
	}
	contextRequests := harness.coreAdapter.requestsWithKey("context")
	if len(contextRequests) != 2 {
		t.Fatalf("context requests = %d, want 2", len(contextRequests))
	}
	for index, request := range contextRequests {
		if !strings.Contains(request.Prompt, "write the file with file.write") {
			t.Errorf("context prompt %d lost the agent's guidance:\n%s", index+1, request.Prompt)
		}
	}
	if !strings.Contains(contextRequests[1].Prompt, "send a summary email too") {
		t.Errorf("the second context prompt lost the person's change")
	}
}

// The trial run: fetch_items (http.read_each) declared an out schema with "body", and build_report read
// fetch_items.out.body, which never comes. A block node may declare only its block's own output fields.
func TestBlockOutProblemsNamesAnOutputFieldTheBlockNeverGives(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"ItemsOut": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"body": {Type: "array"}}},
			"GoodOut":  {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"items": {Type: "array"}}},
			"Anything": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"markdown": {Type: "string"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "fetch_items", Block: "http.read_each", Out: designmodels.NodeOutput{Schema: "ItemsOut"}},
			{ID: "fetch_more", Block: "http.read_each", Out: designmodels.NodeOutput{Schema: "GoodOut"}},
			{ID: "build_report", Block: "code.custom", Out: designmodels.NodeOutput{Schema: "Anything"}},
		},
	}

	problems := design.BlockOutProblems(spec)

	if len(problems) != 1 || !strings.Contains(problems[0], `fetch_items, block http.read_each): out field "body" is not an output of the block (it outputs items)`) {
		t.Errorf("problems = %q, want only the body field of fetch_items", problems)
	}
	if hints := design.RepairHints(problems); len(hints) != 1 || !strings.Contains(hints[0], "fetch_items.out.items") {
		t.Errorf("hints = %q, want the output-fields hint", hints)
	}
}
