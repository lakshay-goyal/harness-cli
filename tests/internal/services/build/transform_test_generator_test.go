package build_test

import (
	"reflect"
	"testing"

	build "harness_cli/internal/services/build"

	"harness_cli/internal/models/designmodels"
)

// testGenerationTransformSpec returns a spec where the transform "shape" reads fetch.out.items (an array of integers).
func testGenerationTransformSpec(verify designmodels.NodeVerify) *designmodels.WorkflowSpec {
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		{ID: "fetch", Kind: designmodels.NodeKindAction, Uses: "mcp:sheets/read_rows", Effects: designmodels.NodeEffectRead, Out: designmodels.NodeOutput{Schema: "Rows"}},
		{ID: "shape", Kind: designmodels.NodeKindTransform, In: map[string]string{"items": "fetch.out.items"}, Verify: verify},
	}, [][2]string{{"fetch", "shape"}})
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{
		"Rows": {Type: "object", Required: []string{"items"}, Properties: map[string]designmodels.JSONSchemaSubset{
			"items": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "integer"}},
		}},
	}
	return spec
}

// testGenerationCaseStub is the §4.4 case stub: two-space JSON, inputs and expected null, trailing newline.
func testGenerationCaseStub(nodeIdentifier string, name string) string {
	return "{\n  \"schema_version\": 1,\n  \"node_id\": \"" + nodeIdentifier + "\",\n  \"name\": \"" + name + "\",\n  \"inputs\": null,\n  \"expected\": null\n}\n"
}

// testGenerationMutantStub is the §4.4 mutant stub: two-space JSON, inputs null, trailing newline.
func testGenerationMutantStub(nodeIdentifier string, name string) string {
	return "{\n  \"schema_version\": 1,\n  \"node_id\": \"" + nodeIdentifier + "\",\n  \"name\": \"" + name + "\",\n  \"inputs\": null\n}\n"
}

// T05 (R08, R14, R15, E24, E35): a transform plan has 50 property runs, the bound input schemas, one case per
// fixture name with a case stub, and only the out. asserts; an assert that only looks like ledger: (other case,
// leading space) is not left out but fails closed.
func TestTransformTestGeneratorBuildsCasesAndPropertyPlan(t *testing.T) {
	spec := testGenerationTransformSpec(designmodels.NodeVerify{
		Fixtures: []string{"two_rows"},
		Assert:   []string{"ledger: at most 3 per day", "out.count == 2", "Ledger: at most 1", " ledger: spaced"},
	})
	generator := testGenerationGeneratorFor(t, designmodels.NodeKindTransform)

	plan, stubs := generator.BuildPlan(spec.Nodes[1], spec)

	if plan.Kind != designmodels.NodeKindTransform || plan.NodeID != "shape" || plan.PropertyRuns != 50 {
		t.Errorf("expected a transform plan with 50 property runs, got %+v", plan)
	}
	expectedFixtures := []build.PlanFixture{{Name: "two_rows", Path: "tests/fixtures/shape/cases/two_rows.json"}}
	if !reflect.DeepEqual(plan.Fixtures, expectedFixtures) {
		t.Errorf("expected cases %+v, got %+v", expectedFixtures, plan.Fixtures)
	}
	itemsSchema := spec.Schemas["Rows"].Properties["items"]
	if len(plan.InputSchemas) != 1 || !reflect.DeepEqual(testGenerationDecodeRaw(t, plan.InputSchemas["items"]), testGenerationSchemaJSON(t, itemsSchema)) {
		t.Errorf("expected items bound to Rows.items, got %v", plan.InputSchemas)
	}
	expectedStubs := []build.FixtureStub{{Path: "tests/fixtures/shape/cases/two_rows.json", Content: []byte(testGenerationCaseStub("shape", "two_rows"))}}
	if !reflect.DeepEqual(stubs, expectedStubs) {
		t.Errorf("expected the case stub %q, got %+v", testGenerationCaseStub("shape", "two_rows"), stubs)
	}
	testGenerationExpectAsserts(t, plan.Asserts, []build.PlanAssert{
		{Text: "out.count == 2"},
		{Text: "Ledger: at most 1", Problem: testGenerationAssertProblem},
		{Text: " ledger: spaced", Problem: testGenerationAssertProblem},
	})
	if plan.Mutants == nil || len(plan.Mutants) != 0 || plan.Trigger != nil {
		t.Errorf("expected no mutants and no trigger, got %+v", plan)
	}
}

// testGenerationExpectAsserts compares the text and problem of each assert, in order.
func testGenerationExpectAsserts(t *testing.T, actual []build.PlanAssert, expected []build.PlanAssert) {
	t.Helper()

	if len(actual) != len(expected) {
		t.Fatalf("expected %d asserts, got %+v", len(expected), actual)
	}
	for index := range expected {
		if actual[index].Text != expected[index].Text || actual[index].Problem != expected[index].Problem {
			t.Errorf("assert %d: expected text %q problem %q, got %q and %q", index, expected[index].Text, expected[index].Problem, actual[index].Text, actual[index].Problem)
		}
	}
}
