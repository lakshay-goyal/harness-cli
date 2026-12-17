package design_test

import (
	"strings"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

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
