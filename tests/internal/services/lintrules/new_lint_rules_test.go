package lintrules_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

func newRuleInput(spec *designmodels.WorkflowSpec) types.LintInput {
	return types.LintInput{Spec: spec, Intent: testutil.NewXPostingIntent(), Now: testutil.FixedTime}
}

func targetSpec(spec *designmodels.WorkflowSpec) *designmodels.WorkflowSpec {
	spec.Target = &sharedmodels.ProductTarget{Framework: "typescript"}
	return spec
}

// T2: L0-10 concrete_source refuses a read step without an address, query or resource.
func TestConcreteSourceRuleRefusesAReadStepWithNoSource(t *testing.T) {
	rule := lintrules.NewConcreteSourceRule()
	if rule.ID() != "L0-10" || lintrules.ConcreteSourceRuleID != "L0-10" {
		t.Fatalf("rule id = %s", rule.ID())
	}
	bad := targetSpec(&designmodels.WorkflowSpec{
		Version: 1, ID: "x", Intent: ".forge/intent.yaml", Trigger: designmodels.SpecTrigger{Type: "manual"},
		Nodes: []designmodels.SpecNode{{ID: "read_news", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead, Uses: "mcp:feed/read", Settings: map[string]any{"max_items": 10}}},
	})
	findings := policyCheckWithoutPanic(t, rule, newRuleInput(bad))
	if len(findings) != 1 || findings[0].Severity != designmodels.LintSeverityError || !strings.Contains(strings.ToLower(findings[0].Message), "url") {
		t.Errorf("expected one L0-10 error with a fix, got %+v", findings)
	}
	for _, settings := range []map[string]any{{"url": "https://example.com/rss"}, {"query": "AI news"}, {"resource": "news"}} {
		good := targetSpec(&designmodels.WorkflowSpec{
			Version: 1, ID: "x", Intent: ".forge/intent.yaml", Trigger: designmodels.SpecTrigger{Type: "manual"},
			Nodes: []designmodels.SpecNode{{ID: "read_news", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead, Settings: settings}},
		})
		if got := policyCheckWithoutPanic(t, rule, newRuleInput(good)); len(got) != 0 {
			t.Errorf("expected settings %v to pass, got %+v", settings, got)
		}
	}
	oldSpec := &designmodels.WorkflowSpec{
		Version: 1, ID: "x", Intent: ".forge/intent.yaml", Trigger: designmodels.SpecTrigger{Type: "manual"},
		Nodes: []designmodels.SpecNode{{ID: "read_news", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead}},
	}
	mustNot := newRuleInput(oldSpec)
	if findings := policyCheckWithoutPanic(t, lintrules.NewConcreteSourceRule(), mustNot); len(findings) != 1 || findings[0].Severity != designmodels.LintSeverityWarning {
		t.Errorf("old spec without target should get a warning, got %+v", findings)
	}
}

// T2 (S05-106): L0-11 refuses trigger.webhook for CrewAI and accepts it for n8n.
func TestTargetSupportedRuleCrewAINotYetRefusedAndN8nAccepted(t *testing.T) {
	rule := lintrules.NewTargetSupportedRule()
	crewAI := LintInputWithBlockFor(intakemodels.FrameworkCrewAI, "trigger.webhook")
	crewAIFindings := policyCheckWithoutPanic(t, rule, crewAI)
	if len(crewAIFindings) != 1 || crewAIFindings[0].Severity != designmodels.LintSeverityError || !strings.Contains(crewAIFindings[0].Message, "trigger.webhook") {
		t.Errorf("expected one L0-11 error for trigger.webhook on crewai, got %+v", crewAIFindings)
	}
	n8nFindings := policyCheckWithoutPanic(t, rule, LintInputWithBlockFor(intakemodels.FrameworkN8n, "trigger.webhook"))
	if len(n8nFindings) != 0 {
		t.Errorf("expected trigger.webhook accepted on n8n, got %+v", n8nFindings)
	}
}

// T2: L0-11 target_supported refuses a target that differs from the intent.
func TestTargetSupportedRuleRefusesAMismatchedTarget(t *testing.T) {
	spec := targetSpec(testutil.LintLinearSpec())
	spec.Target.Framework = "n8n"
	findings := lintrules.NewTargetSupportedRule().Check(newRuleInput(spec))
	if len(findings) != 1 || findings[0].Severity != designmodels.LintSeverityError {
		t.Fatalf("expected one L0-11 target mismatch error, got %+v", findings)
	}
	if !strings.Contains(findings[0].Message, "n8n") || !strings.Contains(findings[0].Message, "typescript") {
		t.Errorf("mismatch message should name both frameworks, got %q", findings[0].Message)
	}
}

// T2: L0-12 approval_payload refuses an approval that shows nothing or a write not shown.
func TestApprovalPayloadRuleRefusesBlankApprovalAndUnshownWrite(t *testing.T) {
	rule := lintrules.NewApprovalPayloadRule()
	if rule.ID() != "L0-12" || lintrules.ApprovalPayloadRuleID != "L0-12" {
		t.Fatalf("rule id = %s", rule.ID())
	}
	build := func(shows []string, inputBinding string) *designmodels.WorkflowSpec {
		return targetSpec(&designmodels.WorkflowSpec{
			Version: 1, ID: "x", Intent: ".forge/intent.yaml", Trigger: designmodels.SpecTrigger{Type: "manual"},
			Schemas: map[string]designmodels.JSONSchemaSubset{"Draft": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}}},
			Nodes: []designmodels.SpecNode{
				{ID: "draft", Kind: designmodels.NodeKindLLM, Out: designmodels.NodeOutput{Schema: "Draft"}},
				{ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "email", Policy: "every_run", Shows: shows}},
				{ID: "send", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite, In: map[string]string{"text": inputBinding}},
			},
			Edges: [][2]string{{"draft", "approve"}, {"approve", "send"}},
		})
	}
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(build(nil, "draft.out.text"))); len(findings) == 0 || findings[0].Severity != designmodels.LintSeverityError || !strings.Contains(strings.ToLower(findings[0].Message), "shows") {
		t.Errorf("blank shows must be refused, got %+v", findings)
	}
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(build([]string{"other.out.field"}, "draft.out.text"))); len(findings) == 0 || findings[0].Severity != designmodels.LintSeverityError {
		t.Errorf("a write sending something not shown must be refused, got %+v", findings)
	}
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(build([]string{"draft.out.text"}, "draft.out.text"))); len(findings) != 0 {
		t.Errorf("shown write must pass, got %+v", findings)
	}
}

// F3 (L0-12): every human.shows entry must name a real field of an upstream node's output schema.
func TestApprovalPayloadRuleRefusesShowsEntriesThatAreNotUpstreamSchemaFields(t *testing.T) {
	rule := lintrules.NewApprovalPayloadRule()
	build := func(shows []string, inputBinding string) *designmodels.WorkflowSpec {
		return targetSpec(&designmodels.WorkflowSpec{
			Version: 1, ID: "x", Intent: ".forge/intent.yaml", Trigger: designmodels.SpecTrigger{Type: "manual"},
			Schemas: map[string]designmodels.JSONSchemaSubset{"Draft": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"text": {Type: "string"},
				"link": {Type: "string"},
			}}},
			Nodes: []designmodels.SpecNode{
				{ID: "draft", Kind: designmodels.NodeKindLLM, Out: designmodels.NodeOutput{Schema: "Draft"}},
				{ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "email", Policy: "every_run", Shows: shows}},
				{ID: "send", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite, In: map[string]string{"text": inputBinding}},
			},
			Edges: [][2]string{{"draft", "approve"}, {"approve", "send"}},
		})
	}
	failing := []struct {
		name  string
		shows string
	}{
		{"not a node reference", "nonsense"},
		{"unknown node", "ghost.out.text"},
		{"missing field", "draft.out.missing"},
		{"field of a node after the approval", "send.out.text"},
	}
	for _, testCase := range failing {
		t.Run(testCase.name, func(t *testing.T) {
			findings := policyCheckWithoutPanic(t, rule, newRuleInput(build([]string{testCase.shows}, "draft.out.text")))
			found := false
			for _, finding := range findings {
				if finding.Severity == designmodels.LintSeverityError && strings.Contains(finding.Path, ".human.shows") {
					found = true
					if !strings.Contains(finding.Message, "human.shows") || !strings.Contains(finding.Message, "upstream") || !strings.Contains(finding.Message, "draft.out") {
						t.Errorf("expected a shows validation fix naming human.shows, upstream and an example, got %q", finding.Message)
					}
				}
			}
			if !found {
				t.Errorf("expected an L0-12 error on human.shows for %q, got %+v", testCase.shows, findings)
			}
		})
	}
	passing := []struct {
		name  string
		shows string
		input string
	}{
		{"required field", "draft.out.text", "draft.out.text"},
		{"optional field", "draft.out.link", "draft.out.link"},
		{"whole output", "draft.out", "draft.out.text"},
	}
	for _, testCase := range passing {
		t.Run(testCase.name, func(t *testing.T) {
			if findings := policyCheckWithoutPanic(t, rule, newRuleInput(build([]string{testCase.shows}, testCase.input))); len(findings) != 0 {
				t.Errorf("expected shows %q to pass, got %+v", testCase.shows, findings)
			}
		})
	}
}

// T2: L0-13 failure_route refuses impossible routes, failure steps on success path and free text on_fail.
func TestFailureRouteRule(t *testing.T) {
	rule := lintrules.NewFailureRouteRule()
	if rule.ID() != "L0-13" || lintrules.FailureRouteRuleID != "L0-13" {
		t.Fatalf("rule id = %s", rule.ID())
	}
	base := func() *designmodels.WorkflowSpec {
		return targetSpec(&designmodels.WorkflowSpec{
			Version: 1, ID: "x", Intent: ".forge/intent.yaml", Trigger: designmodels.SpecTrigger{Type: "manual"},
			Nodes: []designmodels.SpecNode{
				{ID: "send", Kind: designmodels.NodeKindAction, OnFail: "route(log_failure)"},
				{ID: "log_failure", Kind: designmodels.NodeKindAction},
			},
			Edges: [][2]string{{"send", "log_failure"}},
		})
	}
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(base())); len(findings) == 0 || findings[0].Severity != designmodels.LintSeverityError {
		t.Errorf("failure step on the success path must be refused, got %+v", findings)
	}
	noEdge := base()
	noEdge.Edges = nil
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(noEdge)); len(findings) == 0 {
		t.Errorf("failure route without an edge can never run and must be refused, got %+v", findings)
	}
	good := &designmodels.WorkflowSpec{
		Version: 1, ID: "x", Intent: ".forge/intent.yaml", Trigger: designmodels.SpecTrigger{Type: "manual"},
		Nodes: []designmodels.SpecNode{
			{ID: "send", Kind: designmodels.NodeKindAction, OnFail: "route(log_failure)"},
			{ID: "log_failure", Kind: designmodels.NodeKindAction},
			{ID: "record", Kind: designmodels.NodeKindAction},
		},
		Edges: [][2]string{{"send", "record"}, {"send", "log_failure"}},
	}
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(targetSpec(good))); len(findings) != 0 {
		t.Errorf("route on a non-success edge must pass, got %+v", findings)
	}
	freeText := testutil.LintLinearSpec()
	freeText.Nodes[1].OnFail = "tell the owner"
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(targetSpec(freeText))); len(findings) == 0 || findings[0].Severity != designmodels.LintSeverityError {
		t.Errorf("free-text on_fail must fail lint, got %+v", findings)
	}
}

// T2: L0-14 test_data refuses missing good/bad examples and unsafe fixture paths.
func TestTestDataRuleRefusesMissingExamplesAndBadPath(t *testing.T) {
	rule := lintrules.NewTestDataRule()
	if rule.ID() != "L0-14" || lintrules.TestDataRuleID != "L0-14" {
		t.Fatalf("rule id = %s", rule.ID())
	}
	check := func(verify designmodels.NodeVerify) []designmodels.LintFinding {
		spec := targetSpec(&designmodels.WorkflowSpec{
			Version: 1, ID: "x", Intent: ".forge/intent.yaml", Trigger: designmodels.SpecTrigger{Type: "manual"},
			Nodes: []designmodels.SpecNode{{ID: "check_step", Kind: designmodels.NodeKindCheck, Rules: []string{"ok"}, Verify: verify}},
		})
		return policyCheckWithoutPanic(t, rule, newRuleInput(spec))
	}
	if findings := check(designmodels.NodeVerify{}); len(findings) != 2 || findings[0].Severity != designmodels.LintSeverityError {
		t.Errorf("missing good and bad examples must give two errors, got %+v", findings)
	}
	if findings := check(designmodels.NodeVerify{Fixtures: []string{"good"}, Mutants: []string{"../outside.json"}}); len(findings) == 0 || findings[0].Severity != designmodels.LintSeverityError {
		t.Errorf("a path nobody creates must be refused, got %+v", findings)
	}
	if findings := check(designmodels.NodeVerify{Fixtures: []string{"good"}, Mutants: []string{"bad"}}); len(findings) != 0 {
		t.Errorf("good and bad examples must pass, got %+v", findings)
	}
}

// T2: L0-15 trigger_output refuses fields the runtime does not give.
func TestTriggerOutputRuleRefusesInventedTriggerFields(t *testing.T) {
	rule := lintrules.NewTriggerOutputRule()
	if rule.ID() != "L0-15" || lintrules.TriggerOutputRuleID != "L0-15" {
		t.Fatalf("rule id = %s", rule.ID())
	}
	build := func(properties map[string]designmodels.JSONSchemaSubset) *designmodels.WorkflowSpec {
		return targetSpec(&designmodels.WorkflowSpec{
			Version: 1, ID: "x", Intent: ".forge/intent.yaml", Trigger: designmodels.SpecTrigger{Type: "manual"},
			Schemas: map[string]designmodels.JSONSchemaSubset{"TriggerOut": {Type: "object", Properties: properties}},
			Nodes:   []designmodels.SpecNode{{ID: "trigger", Kind: designmodels.NodeKindTrigger, Out: designmodels.NodeOutput{Schema: "TriggerOut"}}},
		})
	}
	bad := build(map[string]designmodels.JSONSchemaSubset{"fired_at": {Type: "string"}, "news": {Type: "string"}})
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(bad)); len(findings) == 0 || findings[0].Severity != designmodels.LintSeverityError || !strings.Contains(findings[0].Message, "news") {
		t.Errorf("invented trigger field must be refused, got %+v", findings)
	}
	good := build(map[string]designmodels.JSONSchemaSubset{"fired_at": {Type: "string"}, "run_id": {Type: "string"}, "run_date": {Type: "string"}, "window_start": {Type: "string"}, "window_end": {Type: "string"}})
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(good)); len(findings) != 0 {
		t.Errorf("the five runtime trigger fields must pass, got %+v", findings)
	}
}

// T2: L0-16 truthful_effects uses the block catalogue.
func TestTruthfulEffectsRuleUsesTheBlockCatalogue(t *testing.T) {
	rule := lintrules.NewTruthfulEffectsRule()
	if rule.ID() != "L0-16" || lintrules.TruthfulEffectsRuleID != "L0-16" {
		t.Fatalf("rule id = %s", rule.ID())
	}
	spec := targetSpec(&designmodels.WorkflowSpec{
		Version: 1, ID: "x", Intent: ".forge/intent.yaml", Trigger: designmodels.SpecTrigger{Type: "manual"},
		Nodes: []designmodels.SpecNode{{ID: "log_failure", Kind: designmodels.NodeKindAction, Block: "log.write", Effects: designmodels.NodeEffectNone, Settings: map[string]any{"message": "failed"}}},
	})
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(spec)); len(findings) == 0 || findings[0].Severity != designmodels.LintSeverityError || !strings.Contains(findings[0].Message, "write") {
		t.Errorf("effects none on log.write must be refused with the block effect, got %+v", findings)
	}
	spec.Nodes[0].Effects = designmodels.NodeEffectWrite
	if findings := policyCheckWithoutPanic(t, rule, newRuleInput(spec)); len(findings) != 0 {
		t.Errorf("truthful effects must pass, got %+v", findings)
	}
}

// T2: L0-02 rejects reading an optional field without default, accepts `?`.
func TestBindingsRuleOptionalReadWithoutDefaultIsAnError(t *testing.T) {
	spec := targetSpec(testutil.LintLinearSpec())
	spec.Nodes[2].In = map[string]string{"text": "draft.out.link"}
	findings := policyCheckWithoutPanic(t, lintrules.NewBindingsRule(), types.LintInput{Spec: spec})
	if len(findings) != 1 || findings[0].Severity != designmodels.LintSeverityError || !strings.Contains(findings[0].Message, "?") {
		t.Errorf("optional field without ? must be an error with fix, got %+v", findings)
	}
	oldSpec := testutil.LintLinearSpec()
	oldSpec.Nodes[2].In = map[string]string{"text": "draft.out.link"}
	oldFindings := policyCheckWithoutPanic(t, lintrules.NewBindingsRule(), types.LintInput{Spec: oldSpec})
	if len(oldFindings) != 1 || oldFindings[0].Severity != designmodels.LintSeverityWarning {
		t.Errorf("old spec optional field without ? must warn, got %+v", oldFindings)
	}
	spec.Nodes[2].In["text"] = "draft.out.link?"
	if findings := policyCheckWithoutPanic(t, lintrules.NewBindingsRule(), types.LintInput{Spec: spec}); len(findings) != 0 {
		t.Errorf("optional binding ? must pass, got %+v", findings)
	}
}
