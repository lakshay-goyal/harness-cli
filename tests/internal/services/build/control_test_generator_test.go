package build_test

import (
	"testing"

	"harness_cli/internal/models/designmodels"
)

// T11 (R20): store, wait and map nodes each get a plan of their own kind with empty lists and no stubs.
func TestControlTestGeneratorBuildsStoreWaitAndMapPlans(t *testing.T) {
	spec := newAllKindsCompileSpec()
	testCases := []struct {
		name         string
		node         designmodels.SpecNode
		expectedPlan string
		expectedKind string
	}{
		{
			name:         "store",
			node:         designmodels.SpecNode{ID: "remember", Kind: designmodels.NodeKindStore, IdempotencyKey: "sha256(run_id, shape.out)", In: map[string]string{"shape": "shape.out"}},
			expectedKind: designmodels.NodeKindStore,
			expectedPlan: `{"schema_version":1,"node_id":"remember","kind":"store","asserts":[],"fixtures":[],"mutants":[],"input_schemas":{},"property_runs":0,"trigger":null}`,
		},
		{
			name:         "wait",
			node:         designmodels.SpecNode{ID: "pause", Kind: designmodels.NodeKindWait, Timeout: "2h", In: map[string]string{"items": "each.out"}},
			expectedKind: designmodels.NodeKindWait,
			expectedPlan: `{"schema_version":1,"node_id":"pause","kind":"wait","asserts":[],"fixtures":[],"mutants":[],"input_schemas":{},"property_runs":0,"trigger":null}`,
		},
		{
			name:         "map",
			node:         designmodels.SpecNode{ID: "each", Kind: designmodels.NodeKindMap, In: map[string]string{"items": "shape.out.items"}},
			expectedKind: designmodels.NodeKindMap,
			expectedPlan: `{"schema_version":1,"node_id":"each","kind":"map","asserts":[],"fixtures":[],"mutants":[],"input_schemas":{},"property_runs":0,"trigger":null}`,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			generator := testGenerationGeneratorFor(t, testCase.expectedKind)

			plan, stubs := generator.BuildPlan(testCase.node, spec)

			if planJSON := testGenerationPlanJSON(t, plan); planJSON != testCase.expectedPlan {
				t.Errorf("expected %s, got %s", testCase.expectedPlan, planJSON)
			}
			if len(stubs) != 0 {
				t.Errorf("expected no stubs, got %+v", stubs)
			}
		})
	}
}
