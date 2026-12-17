package design_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
)

// langGraphDemoIntent is the news-email demo request signed for LangGraph.
func langGraphDemoIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          "Every hour, read the news feed, keep new items, write a summary email, ask me to approve it and send it",
		OwnerTimezone: "Europe/London",
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Cron: "0 * * * *"},
		Autonomy:      intakemodels.AutonomyApproveEach,
		IrreversibleActions: []intakemodels.IrreversibleAction{
			{Action: "send the email", Financial: false},
		},
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1", Text: "one email is sent for new items", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC2", Text: "no item is sent twice", Check: intakemodels.CriterionCheckDeterministic},
		},
		Target:        &sharedmodels.ProductTarget{Framework: "langgraph", Hosting: sharedmodels.HostingThisComputer},
		Budget:        intakemodels.IntentBudget{LLMUSDPerMonth: 15},
		FailurePolicy: intakemodels.FailurePolicy{Notify: "email", On: []string{"auth_error"}},
	}
}

// langGraphNewsEmailSpec is the demo news-email design for LangGraph with the same blocks as the other frameworks.
func langGraphNewsEmailSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email", Intent: ".forge/intent.yaml",
		Target:  &sharedmodels.ProductTarget{Framework: "langgraph", Hosting: sharedmodels.HostingThisComputer},
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 * * * *", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 * * * *", "tz": "UTC"}},
			{ID: "fetch_news", Kind: designmodels.NodeKindAction, Block: "feed.read", Settings: map[string]any{"url": "https://example.com/feed.xml"}},
			{ID: "new_items", Kind: designmodels.NodeKindTransform, Block: "list.new_only", Settings: map[string]any{"key": "link"}, In: map[string]string{"items": "fetch_news.out.items"}},
			{ID: "has_news", Kind: designmodels.NodeKindBranch, Block: "flow.condition",
				Settings: map[string]any{"field": "items", "not_equals": []any{}, "true_node": "write_summary", "false_node": "nothing_new"},
				In:       map[string]string{"items": "new_items.out.items"}},
			{ID: "write_summary", Kind: designmodels.NodeKindLLM, Block: "text.write", Role: "News editor", Goal: "Summarise the news.", Backstory: "You edit a news digest.",
				Settings: map[string]any{"prompt": "Summarise the news items."}, In: map[string]string{"items": "new_items.out.items"}},
			{ID: "ask", Kind: designmodels.NodeKindHuman, Block: "approval.ask", Settings: map[string]any{"channel": "cli", "message": "Send the news email?"}, In: map[string]string{"text": "write_summary.out.text"}},
			{ID: "send_email", Kind: designmodels.NodeKindAction, Block: "email.send", Settings: map[string]any{"to": "owner@example.com", "subject": "Daily news", "body": "{{ write_summary.out.text }}"}},
			{ID: "nothing_new", Kind: designmodels.NodeKindAction, Block: "log.write", Settings: map[string]any{"message": "nothing new", "level": "info"}},
		},
		Edges: [][2]string{
			{"start", "fetch_news"}, {"fetch_news", "new_items"}, {"new_items", "has_news"},
			{"has_news", "write_summary"}, {"has_news", "nothing_new"}, {"write_summary", "ask"}, {"ask", "send_email"},
		},
	}
}

// T6 (S05-103, S02): the demo news-email design is valid for LangGraph with the same blocks.
func TestLangGraphDemoDesignIsValidWithTheSameBlocks(t *testing.T) {
	spec := langGraphNewsEmailSpec()

	problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec)

	if len(problems) != 0 {
		t.Fatalf("expected the LangGraph demo design to pass CheckSpec, got %+v", problems)
	}
	if spec.Nodes[3].Block != "flow.condition" || spec.Nodes[4].Block != "text.write" {
		t.Errorf("expected the same blocks, got %v and %v", spec.Nodes[3].Block, spec.Nodes[4].Block)
	}
}

// T6: the design service produces a valid LangGraph design from the demo intent with the same blocks and page.
func TestLangGraphDesignFromDemoIntentIsValidWithTheSameBlocks(t *testing.T) {
	harness := newDesignTestHarness(t)
	intent := langGraphDemoIntent()
	requireNoError(t, intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent), "saving the demo intent")
	proposal := designmodels.VariantProposal{
		SchemaVersion: designmodels.CurrentVariantProposalSchemaVersion,
		Variant:       designmodels.VariantLetterA,
		Style:         designmodels.VariantStyleSimplest,
		Title:         "News email",
		Summary:       "Read the feed every hour, take the right branch and email a summary after approval.",
		Tradeoffs:     []string{"needs an approval each run"},
		Spec:          langGraphNewsEmailSpec(),
	}
	harness.coreAdapter.defaultProposals[designmodels.VariantLetterA] = designTestProposalJSON(t, proposal)

	variants, err := harness.newService().ProposeVariants(context.Background(), 1)
	requireNoError(t, err, "ProposeVariants")

	saved, loadErr := newTestSpecService(harness.memoryStore).GetSpec(variants[0].Record.SpecPath)
	requireNoError(t, loadErr, "loading the designed spec")
	if saved.Target == nil || saved.Target.Framework != "langgraph" {
		t.Fatalf("saved target = %+v, want langgraph", saved.Target)
	}
	blocks := []string{}
	for _, node := range saved.Nodes {
		blocks = append(blocks, node.Block)
	}
	if strings.Join(blocks, ",") != "trigger.schedule,feed.read,list.new_only,flow.condition,text.write,approval.ask,email.send,log.write" {
		t.Errorf("blocks = %v, want the demo blocks", blocks)
	}
	if problems := newTestSpecService(harness.memoryStore).CheckSpec(saved); len(problems) != 0 {
		t.Errorf("expected the designed LangGraph spec to pass CheckSpec, got %+v", problems)
	}
	contextRequests := harness.coreAdapter.requestsWithKey("context")
	if len(contextRequests) == 0 || !strings.Contains(contextRequests[0].Prompt, "# LangGraph") {
		t.Errorf("expected the LangGraph framework page in the design prompt")
	}
}
