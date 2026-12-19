package lintrules_test

import (
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/types"
)

// noAIFileDigestSpec reads a list, reads each item, formats it and saves a file, with no model and no approval.
func noAIFileDigestSpec() *designmodels.WorkflowSpec {
	return targetSpec(&designmodels.WorkflowSpec{
		Version: 1, ID: "hn-digest", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "top_ids", Kind: designmodels.NodeKindAction, Block: "http.read", Effects: designmodels.NodeEffectRead,
				Settings: map[string]any{"url": "https://hacker-news.firebaseio.com/v0/topstories.json"}},
			{ID: "stories", Kind: designmodels.NodeKindAction, Block: "http.read_each", Effects: designmodels.NodeEffectRead,
				In: map[string]string{"items": "top_ids.out.body"}, Settings: map[string]any{"url": "https://hacker-news.firebaseio.com/v0/item/{id}.json", "max_items": 5}},
			{ID: "report", Kind: designmodels.NodeKindTransform, Block: "text.format", Effects: designmodels.NodeEffectNone,
				In: map[string]string{"items": "stories.out.items"}, Settings: map[string]any{"item": "- [{title}]({url})"}},
			{ID: "save", Kind: designmodels.NodeKindAction, Block: "file.write", Effects: designmodels.NodeEffectWrite,
				In: map[string]string{"text": "report.out.text"}, Settings: map[string]any{"path": "/data/report.md"}},
		},
		Edges: [][2]string{{"top_ids", "stories"}, {"stories", "report"}, {"report", "save"}},
	})
}

// A local file write needs no approval and no idempotency key, and read_each and text.format pass the block rules.
func TestFileWriteDigestPassesTheWriteApprovalSourceAndEffectRules(t *testing.T) {
	rules := []types.Rule{
		lintrules.NewExternalWriteRule(), lintrules.NewAutonomyGateRule(), lintrules.NewDataEgressRule(),
		lintrules.NewConcreteSourceRule(), lintrules.NewTargetSupportedRule(), lintrules.NewApprovalPayloadRule(),
		lintrules.NewTruthfulEffectsRule(),
	}
	for _, rule := range rules {
		findings := policyCheckWithoutPanic(t, rule, newRuleInput(noAIFileDigestSpec()))

		for _, finding := range findings {
			if finding.Severity == designmodels.LintSeverityError {
				t.Errorf("%s refused the no-AI file digest: %+v", rule.ID(), finding)
			}
		}
	}
}

// L0-16 still refuses a file.write step that claims effects none.
func TestTruthfulEffectsRuleRefusesFileWriteClaimingNoEffects(t *testing.T) {
	spec := noAIFileDigestSpec()
	spec.Nodes[3].Effects = designmodels.NodeEffectNone

	findings := policyCheckWithoutPanic(t, lintrules.NewTruthfulEffectsRule(), newRuleInput(spec))

	if len(findings) != 1 || findings[0].NodeID != "save" || findings[0].Severity != designmodels.LintSeverityError {
		t.Fatalf("want one L0-16 error on save, got %+v", findings)
	}
}
