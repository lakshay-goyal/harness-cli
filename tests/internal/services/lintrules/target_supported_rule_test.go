package lintrules_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

func LintInputWithBlockFor(framework string, block string) types.LintInput {
	spec := testutil.LintLinearSpec()
	spec.Target = &sharedmodels.ProductTarget{Framework: framework}
	spec.Nodes[1].Block = block
	if spec.Nodes[1].Kind != "" {
		spec.Nodes[1].Kind = designmodels.NodeKindTransform
	}
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework}
	return types.LintInput{Spec: spec, Intent: intent}
}

// T3: L0-11 refuses a block with no writer for the chosen framework, naming the block and the supporting frameworks.
func TestTargetSupportedRuleRefusesABlockNotYetAvailableForTheFramework(t *testing.T) {
	rule := lintrules.NewTargetSupportedRule()
	if rule.ID() != "L0-11" || lintrules.TargetSupportedRuleID != "L0-11" {
		t.Fatalf("rule id = %s, want L0-11", rule.ID())
	}

	webhookFindings := rule.Check(LintInputWithBlockFor("typescript", "trigger.webhook"))
	if len(webhookFindings) != 1 || webhookFindings[0].Severity != designmodels.LintSeverityError {
		t.Fatalf("expected one L0-11 error for trigger.webhook on typescript, got %+v", webhookFindings)
	}
	for _, wanted := range []string{"trigger.webhook", "n8n", "trigger.schedule"} {
		if !strings.Contains(webhookFindings[0].Message, wanted) {
			t.Errorf("trigger.webhook refusal should mention %q, got %q", wanted, webhookFindings[0].Message)
		}
	}

	agentFindings := rule.Check(LintInputWithBlockFor("typescript", "agent.task"))
	if len(agentFindings) != 1 {
		t.Fatalf("expected one L0-11 error for agent.task on typescript, got %+v", agentFindings)
	}
	for _, wanted := range []string{"agent.task", "crewai", "langgraph", "agent-sdk"} {
		if !strings.Contains(agentFindings[0].Message, wanted) {
			t.Errorf("agent.task refusal should mention %q, got %q", wanted, agentFindings[0].Message)
		}
	}
	if findings := rule.Check(LintInputWithBlockFor("n8n", "trigger.webhook")); len(findings) != 0 {
		t.Errorf("expected no L0-11 findings for trigger.webhook on n8n, got %+v", findings)
	}
	customInput := LintInputWithBlockFor("typescript", "code.custom")
	customInput.Spec.Nodes[1].Settings = map[string]any{"source": "def body(inputs, context):\n    return {}", "language": "python"}
	customFindings := rule.Check(customInput)
	if len(customFindings) != 1 || !strings.Contains(customFindings[0].Message, "language") {
		t.Errorf("expected L0-11 to refuse python code.custom under typescript, got %+v", customFindings)
	}
	_ = intake.FrameworkOf
}
