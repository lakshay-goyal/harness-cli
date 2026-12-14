package build_test

import (
	"testing"

	build "harness_cli/internal/services/build"

	"harness_cli/internal/models/designmodels"
)

// testGenerationGuardNode returns the PRD guard check node with these verify entries.
func testGenerationGuardNode(fixtures []string, mutants []string) designmodels.SpecNode {
	return designmodels.SpecNode{
		ID: "guard", Kind: designmodels.NodeKindCheck, OnFail: "stop",
		In:     map[string]string{"row": "next_post.out"},
		Verify: designmodels.NodeVerify{Fixtures: fixtures, Mutants: mutants},
	}
}

// testGenerationStubsByPath indexes stubs by path, failing on a path that appears twice.
func testGenerationStubsByPath(t *testing.T, stubs []build.FixtureStub) map[string]string {
	t.Helper()

	stubContents := map[string]string{}
	for _, stub := range stubs {
		if _, seen := stubContents[stub.Path]; seen {
			t.Errorf("expected each stub once, got %s twice", stub.Path)
		}
		stubContents[stub.Path] = string(stub.Content)
	}
	return stubContents
}

// T06 (R16, R05, §4.2, §4.4): the PRD guard plan equals the §4.2 example byte for byte, a stub is built for every
// case and mutant name with the §4.4 bytes, and a check without mutants has "mutants":[].
func TestCheckTestGeneratorWritesStubsForCasesAndMutants(t *testing.T) {
	spec := newXPostingCompileSpec()
	generator := testGenerationGeneratorFor(t, designmodels.NodeKindCheck)

	plan, stubs := generator.BuildPlan(testGenerationGuardNode([]string{"fresh_post"}, []string{"duplicate_post", "dead_link"}), spec)
	emptyPlan, emptyStubs := generator.BuildPlan(testGenerationGuardNode(nil, nil), spec)

	expectedPlan := `{"schema_version":1,"node_id":"guard","kind":"check","asserts":[],` +
		`"fixtures":[{"name":"fresh_post","path":"tests/fixtures/guard/cases/fresh_post.json","problem":""}],` +
		`"mutants":[{"name":"duplicate_post","path":"tests/fixtures/guard/mutants/duplicate_post.json","problem":""},` +
		`{"name":"dead_link","path":"tests/fixtures/guard/mutants/dead_link.json","problem":""}],` +
		`"input_schemas":{},"property_runs":0,"trigger":null}`
	if planJSON := testGenerationPlanJSON(t, plan); planJSON != expectedPlan {
		t.Errorf("expected the §4.2 example plan\n%s\ngot\n%s", expectedPlan, planJSON)
	}
	expectedStubs := map[string]string{
		"tests/fixtures/guard/cases/fresh_post.json":       testGenerationCaseStub("guard", "fresh_post"),
		"tests/fixtures/guard/mutants/duplicate_post.json": testGenerationMutantStub("guard", "duplicate_post"),
		"tests/fixtures/guard/mutants/dead_link.json":      testGenerationMutantStub("guard", "dead_link"),
	}
	stubContents := testGenerationStubsByPath(t, stubs)
	if len(stubContents) != len(expectedStubs) {
		t.Errorf("expected %d stubs, got %v", len(expectedStubs), stubContents)
	}
	for path, expectedContent := range expectedStubs {
		if stubContents[path] != expectedContent {
			t.Errorf("stub %s: expected %q, got %q", path, expectedContent, stubContents[path])
		}
	}
	expectedEmptyPlan := `{"schema_version":1,"node_id":"guard","kind":"check","asserts":[],"fixtures":[],"mutants":[],"input_schemas":{},"property_runs":0,"trigger":null}`
	if planJSON := testGenerationPlanJSON(t, emptyPlan); planJSON != expectedEmptyPlan || len(emptyStubs) != 0 {
		t.Errorf("expected %s and no stubs, got %s and %+v", expectedEmptyPlan, planJSON, emptyStubs)
	}
}

// T36 (R05, R07, E10): a path entry is used as given and never stubbed, for check cases, check mutants and
// transform cases; an unsafe entry gets no stub either.
func TestTestGeneratorsNeverStubPathOrUnsafeEntries(t *testing.T) {
	checkGenerator := testGenerationGeneratorFor(t, designmodels.NodeKindCheck)
	transformGenerator := testGenerationGeneratorFor(t, designmodels.NodeKindTransform)
	checkNode := testGenerationGuardNode([]string{"tests/fixtures/guard/cases/real.json", "../x"}, []string{"tests/fixtures/guard/mutants/known.json", "a b"})
	transformSpec := testGenerationTransformSpec(designmodels.NodeVerify{Fixtures: []string{"tests/fixtures/shape/cases/real.json", "/etc/x.json"}})

	checkPlan, checkStubs := checkGenerator.BuildPlan(checkNode, newXPostingCompileSpec())
	transformPlan, transformStubs := transformGenerator.BuildPlan(transformSpec.Nodes[1], transformSpec)

	if len(checkStubs) != 0 || len(transformStubs) != 0 {
		t.Errorf("expected no stubs for path or unsafe entries, got %+v and %+v", checkStubs, transformStubs)
	}
	if len(checkPlan.Fixtures) != 2 || checkPlan.Fixtures[0].Path != "tests/fixtures/guard/cases/real.json" || checkPlan.Fixtures[1].Problem == "" {
		t.Errorf("expected the path case kept and the unsafe case with a problem, got %+v", checkPlan.Fixtures)
	}
	if len(checkPlan.Mutants) != 2 || checkPlan.Mutants[0].Path != "tests/fixtures/guard/mutants/known.json" || checkPlan.Mutants[1].Problem == "" {
		t.Errorf("expected the path mutant kept and the unsafe mutant with a problem, got %+v", checkPlan.Mutants)
	}
	if len(transformPlan.Fixtures) != 2 || transformPlan.Fixtures[0].Path != "tests/fixtures/shape/cases/real.json" || transformPlan.Fixtures[1].Problem == "" {
		t.Errorf("expected the transform path case kept and the unsafe case with a problem, got %+v", transformPlan.Fixtures)
	}
}
