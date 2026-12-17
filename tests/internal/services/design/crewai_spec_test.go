package design_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
)

// crewAIDemoIntent is the news-email demo request signed for CrewAI.
func crewAIDemoIntent() *intakemodels.IntentContract {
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
		Target:        &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer},
		Budget:        intakemodels.IntentBudget{LLMUSDPerMonth: 15},
		FailurePolicy: intakemodels.FailurePolicy{Notify: "email", On: []string{"auth_error"}},
	}
}

// crewAINewsEmailSpec is the demo news-email design for CrewAI with the same blocks.
func crewAINewsEmailSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email", Intent: ".forge/intent.yaml",
		Target:  &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer},
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 * * * *", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 * * * *", "tz": "UTC"}},
			{ID: "fetch_news", Kind: designmodels.NodeKindAction, Block: "feed.read", Settings: map[string]any{"url": "https://example.com/feed.xml"}},
			{ID: "new_items", Kind: designmodels.NodeKindTransform, Block: "list.new_only", Settings: map[string]any{"key": "link"}, In: map[string]string{"items": "fetch_news.out.items"}},
			{ID: "write_summary", Kind: designmodels.NodeKindLLM, Block: "text.write", Role: "News editor", Goal: "Summarise the news.", Backstory: "You edit a news digest.",
				Settings: map[string]any{"prompt": "Summarise the news items."}, In: map[string]string{"items": "new_items.out.items"}},
			{ID: "ask", Kind: designmodels.NodeKindHuman, Block: "approval.ask", Settings: map[string]any{"channel": "cli"}, In: map[string]string{"text": "write_summary.out.text"}},
			{ID: "send_email", Kind: designmodels.NodeKindAction, Block: "email.send", Settings: map[string]any{"to": "owner@example.com", "subject": "Daily news", "body": "{{ write_summary.out.text }}"}},
		},
		Edges: [][2]string{{"start", "fetch_news"}, {"fetch_news", "new_items"}, {"new_items", "write_summary"}, {"write_summary", "ask"}, {"ask", "send_email"}},
	}
}

// T6 (S05-103): the demo news-email design is valid for CrewAI with the same blocks and role fields.
func TestCrewAIDemoDesignIsValidWithTheSameBlocks(t *testing.T) {
	spec := crewAINewsEmailSpec()

	problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec)

	if len(problems) != 0 {
		t.Fatalf("expected the CrewAI demo design to pass CheckSpec, got %+v", problems)
	}
	if got := spec.Nodes[3].Role; got != "News editor" {
		t.Errorf("role = %q, want News editor", got)
	}
}

// T6 (S05-103): the design service produces a valid CrewAI design from the demo news-email intent with the same
// blocks and the CrewAI role fields.
func TestCrewAIDesignFromDemoIntentIsValidWithTheSameBlocks(t *testing.T) {
	harness := newDesignTestHarness(t)
	intent := crewAIDemoIntent()
	requireNoError(t, intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent), "saving the demo intent")
	proposal := designmodels.VariantProposal{
		SchemaVersion: designmodels.CurrentVariantProposalSchemaVersion,
		Variant:       designmodels.VariantLetterA,
		Style:         designmodels.VariantStyleSimplest,
		Title:         "News email",
		Summary:       "Read the feed every hour and email a summary after approval.",
		Tradeoffs:     []string{"needs an approval each run"},
		Spec:          crewAINewsEmailSpec(),
	}
	harness.coreAdapter.defaultProposals[designmodels.VariantLetterA] = designTestProposalJSON(t, proposal)

	variants, err := harness.newService().ProposeVariants(context.Background(), 1)
	requireNoError(t, err, "ProposeVariants")

	saved, loadErr := newTestSpecService(harness.memoryStore).GetSpec(variants[0].Record.SpecPath)
	requireNoError(t, loadErr, "loading the designed spec")
	if saved.Target == nil || saved.Target.Framework != "crewai" {
		t.Fatalf("saved target = %+v, want crewai", saved.Target)
	}
	blocks := []string{}
	for _, node := range saved.Nodes {
		blocks = append(blocks, node.Block)
	}
	if strings.Join(blocks, ",") != "trigger.schedule,feed.read,list.new_only,text.write,approval.ask,email.send" {
		t.Errorf("blocks = %v, want the demo blocks", blocks)
	}
	if saved.Nodes[3].Role != "News editor" {
		t.Errorf("role = %q, want News editor", saved.Nodes[3].Role)
	}
	if problems := newTestSpecService(harness.memoryStore).CheckSpec(saved); len(problems) != 0 {
		t.Errorf("expected the designed CrewAI spec to pass CheckSpec, got %+v", problems)
	}
	contextRequests := harness.coreAdapter.requestsWithKey("context")
	if len(contextRequests) == 0 || !strings.Contains(contextRequests[0].Prompt, "# CrewAI") {
		t.Errorf("expected the CrewAI framework page in the design prompt")
	}
}

// T2 (S02-043, S02-118): role, goal and backstory decode from YAML and old specs without them still pass.
func TestCrewAIRoleGoalBackstoryDecodeFromYAML(t *testing.T) {
	yamlText := `version: 1
id: news-email
intent: .forge/intent.yaml
trigger: {type: manual}
nodes:
  - id: write_summary
    kind: llm
    block: text.write
    role: Sports editor
    goal: Write the sports summary.
    backstory: You edit sports news.
    settings:
      prompt: Summarise the sports news.
`
	spec := loadSpecFromYAML(t, yamlText)
	node := spec.Nodes[0]
	if node.Role != "Sports editor" || node.Goal != "Write the sports summary." || node.Backstory != "You edit sports news." {
		t.Errorf("role fields did not decode: %+v", node)
	}
	if problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec); len(problems) != 0 {
		t.Errorf("expected no problems, got %+v", problems)
	}
	blank := "version: 1\nid: news-email\nintent: .forge/intent.yaml\ntrigger: {type: manual}\nnodes:\n  - id: write_summary\n    kind: llm\n    block: text.write\n    settings:\n      prompt: Summarise.\n"
	if problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(loadSpecFromYAML(t, blank)); len(problems) != 0 {
		t.Errorf("expected optional role fields to be accepted, got %+v", problems)
	}
	if !strings.Contains(string(assets.WorkflowSpecSchemaJSON), `"role"`) {
		t.Error("the workflow spec schema must name role")
	}
}
