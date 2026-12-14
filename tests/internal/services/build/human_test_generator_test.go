package build_test

import (
	"testing"

	"harness_cli/internal/models/designmodels"
)

// T07 (R17): a human plan names the node and kind, has no fixtures, mutants, asserts, input schemas, property runs
// or trigger, and needs no stub; the timeout check happens in the generated test (R17), so a missing timeout still
// builds the same plan.
func TestHumanTestGeneratorBuildsPlan(t *testing.T) {
	spec := newXPostingCompileSpec()
	humanNode := spec.Nodes[3]
	humanNodeWithoutTimeout := designmodels.SpecNode{ID: "approve", Kind: designmodels.NodeKindHuman, In: map[string]string{"draft": "draft.out"}}
	generator := testGenerationGeneratorFor(t, designmodels.NodeKindHuman)

	plan, stubs := generator.BuildPlan(humanNode, spec)
	planWithoutTimeout, stubsWithoutTimeout := generator.BuildPlan(humanNodeWithoutTimeout, spec)

	expectedPlan := `{"schema_version":1,"node_id":"approve","kind":"human","asserts":[],"fixtures":[],"mutants":[],"input_schemas":{},"property_runs":0,"trigger":null}`
	if planJSON := testGenerationPlanJSON(t, plan); planJSON != expectedPlan {
		t.Errorf("expected %s, got %s", expectedPlan, planJSON)
	}
	if planJSON := testGenerationPlanJSON(t, planWithoutTimeout); planJSON != expectedPlan {
		t.Errorf("expected the same plan without a timeout, got %s", planJSON)
	}
	if len(stubs) != 0 || len(stubsWithoutTimeout) != 0 {
		t.Errorf("expected no stubs, got %+v and %+v", stubs, stubsWithoutTimeout)
	}
}
