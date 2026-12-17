package design_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T1: HumanGate carries the approval policy and what the person sees.
func TestHumanGateHasPolicyAndShowsInSchemaAndDiff(t *testing.T) {
	if designmodels.HumanGatePolicyEveryRun != "every_run" || designmodels.HumanGatePolicyFirstRuns != "first_runs" {
		t.Fatal("expected the two policy values every_run and first_runs")
	}
	var schema map[string]any
	if err := json.Unmarshal(assets.WorkflowSpecSchemaJSON, &schema); err != nil {
		t.Fatal(err)
	}
	defs := schema["$defs"].(map[string]any)
	human := defs["human"].(map[string]any)
	properties := human["properties"].(map[string]any)
	if _, found := properties["policy"]; !found {
		t.Errorf("expected human.policy in the spec schema")
	}
	if _, found := properties["shows"]; !found {
		t.Errorf("expected human.shows in the spec schema")
	}
	oldSpec := testutil.LintLinearSpec()
	oldSpec.Nodes = append(oldSpec.Nodes, designmodels.SpecNode{ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "email"}})
	oldSpec.Edges = append(oldSpec.Edges, [2]string{"publish", "approve"})
	newSpec := *oldSpec
	newSpec.Nodes = append([]designmodels.SpecNode{}, oldSpec.Nodes...)
	newSpec.Nodes[3].Human = &designmodels.HumanGate{Channel: "email", Policy: "every_run", Shows: []string{"draft.out.text"}}
	diff := design.NewSpecDiffService().Diff(oldSpec, &newSpec)
	foundPolicy := false
	for _, nodeChange := range diff.ChangedNodes {
		if nodeChange.NodeID != "approve" {
			continue
		}
		for _, field := range nodeChange.Fields {
			if field.Path == "human.policy" || field.Path == "human.shows" {
				foundPolicy = true
			}
		}
	}
	if !foundPolicy {
		t.Errorf("expected human.policy/human.shows in the diff, got %+v", diff.ChangedNodes)
	}
}

// T1: L1 refuses first_runs; L2 accepts it; old specs missing policy warn at L2 and error at L1.
func TestApprovalPolicyLintLevels(t *testing.T) {
	inputOf := func(autonomy intakemodels.AutonomyLevel, policy string, hasTarget bool) types.LintInput {
		spec := &designmodels.WorkflowSpec{
			Version: 1, ID: "policy", Intent: ".forge/intent.yaml",
			Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
			Nodes: []designmodels.SpecNode{
				{ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "email", When: "run_index < 3", Policy: policy}},
				{ID: "publish", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite},
			},
			Edges: [][2]string{{"approve", "publish"}},
		}
		if hasTarget {
			spec.Target = &sharedmodels.ProductTarget{Framework: "typescript"}
		}
		intent := testutil.NewXPostingIntent()
		intent.Autonomy = autonomy
		return types.LintInput{Spec: spec, Intent: intent}
	}
	rule := lintrules.NewAutonomyGateRule()
	check := func(autonomy intakemodels.AutonomyLevel, policy string, hasTarget bool) []designmodels.LintFinding {
		return rule.Check(inputOf(autonomy, policy, hasTarget))
	}
	if findings := check("L1", "first_runs", true); len(findings) == 0 || findings[0].Severity != designmodels.LintSeverityError {
		t.Errorf("L1 with first_runs must be an error, got %+v", findings)
	}
	if findings := check("L2", "first_runs", true); len(findings) != 0 {
		t.Errorf("L2 with first_runs must pass, got %+v", findings)
	}
	if findings := check("L2", "every_run", true); len(findings) != 0 {
		t.Errorf("L2 with every_run must pass, got %+v", findings)
	}
	oldL2 := check("L2", "", false)
	if len(oldL2) == 0 || oldL2[0].Severity != designmodels.LintSeverityWarning {
		t.Errorf("old spec missing policy at L2 must warn, got %+v", oldL2)
	}
	newL1 := check("L1", "", true)
	if len(newL1) == 0 || newL1[0].Severity != designmodels.LintSeverityError {
		t.Errorf("new spec missing policy at L1 must error, got %+v", newL1)
	}
	for _, findings := range [][]designmodels.LintFinding{oldL2, newL1} {
		for _, finding := range findings {
			if finding.RuleID != "L0-04" || !strings.Contains(finding.Message, "policy") {
				t.Errorf("expected L0-04 policy finding with fix, got %+v", finding)
			}
		}
	}
}

// T1: the design service fills a missing policy from the signed level before saving.
func TestDesignServiceFillsMissingApprovalPolicy(t *testing.T) {
	for _, testCase := range []struct {
		autonomy intakemodels.AutonomyLevel
		want     string
	}{{intakemodels.AutonomyApproveEach, "every_run"}, {intakemodels.AutonomyApproveFirstRuns, "first_runs"}} {
		harness := newDesignTestHarness(t)
		intent := testutil.NewXPostingIntent()
		intent.Autonomy = testCase.autonomy
		if err := intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent); err != nil {
			t.Fatal(err)
		}
		spec := designTestSpec(t, designmodels.VariantLetterA)
		for index := range spec.Nodes {
			if spec.Nodes[index].Kind == designmodels.NodeKindHuman && spec.Nodes[index].Human != nil {
				spec.Nodes[index].Human.Policy = ""
			}
		}
		harness.coreAdapter.defaultProposals[designmodels.VariantLetterA] = designTestProposalJSON(t, designmodels.VariantProposal{
			SchemaVersion: 1, Variant: "a", Style: "simplest", Title: "t", Summary: "s", Tradeoffs: []string{"x"}, Spec: spec,
		})
		_, err := harness.newService().ProposeVariants(context.Background(), 1)
		if err != nil {
			t.Fatal(err)
		}
		record, err := harness.variantRepository().FindVariantRecord("a")
		if err != nil {
			t.Fatal(err)
		}
		saved, err := designrepositories.NewSpecRepository(harness.memoryStore).FindSpec(record.SpecPath)
		if err != nil {
			t.Fatal(err)
		}
		policy := ""
		for _, node := range saved.Nodes {
			if node.Human != nil {
				policy = node.Human.Policy
			}
		}
		if policy != testCase.want {
			t.Errorf("%s: expected missing policy to become %q, got %q", testCase.autonomy, testCase.want, policy)
		}
	}
}
