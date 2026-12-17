package build_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/types"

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
func testGenerationStubsByPath(t *testing.T, stubs []types.FixtureStub) map[string]string {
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

// testGenerationDecodeFixture decodes one generated fixture JSON, failing the test when it is not an object.
func testGenerationDecodeFixture(t *testing.T, content string) map[string]any {
	t.Helper()
	decoded := map[string]any{}
	if err := json.Unmarshal([]byte(content), &decoded); err != nil {
		t.Fatalf("expected fixture JSON, got %q: %v", content, err)
	}
	if decoded["origin"] != "generated" {
		t.Errorf("expected origin generated, got %v in %s", decoded["origin"], content)
	}
	if _, isObject := decoded["inputs"].(map[string]any); !isObject {
		t.Errorf("expected filled inputs object, got %v in %s", decoded["inputs"], content)
	}
	return decoded
}

// T06/S06-107/T1 (R16, R05, §4.2, §4.4): the PRD guard plan keeps fixture order, and generated check examples
// are filled case and mutant files carrying origin generated. A check with nothing declared also gets one good
// case and Go-made bad examples.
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
	stubContents := testGenerationStubsByPath(t, stubs)
	if len(stubContents) != 3 {
		t.Fatalf("expected 3 generated fixture files, got %v", stubContents)
	}
	caseFixture := testGenerationDecodeFixture(t, stubContents["tests/fixtures/guard/cases/fresh_post.json"])
	if caseFixture["name"] != "fresh_post" || caseFixture["expected"] != nil {
		t.Errorf("expected the filled fresh_post case, got %v", caseFixture)
	}
	duplicate := testGenerationDecodeFixture(t, stubContents["tests/fixtures/guard/mutants/duplicate_post.json"])
	deadLink := testGenerationDecodeFixture(t, stubContents["tests/fixtures/guard/mutants/dead_link.json"])
	duplicateRow := duplicate["inputs"].(map[string]any)["row"].(map[string]any)
	deadRow := deadLink["inputs"].(map[string]any)["row"].(map[string]any)
	if duplicateRow["status"] != "posted" {
		t.Errorf("expected duplicate_post to change status to posted, got %v", duplicateRow)
	}
	if !strings.Contains(deadRow["link"].(string), ".invalid") {
		t.Errorf("expected dead_link to use a .invalid link, got %v", deadRow)
	}
	expectedEmptyPlan := `{"schema_version":1,"node_id":"guard","kind":"check","asserts":[],` +
		`"fixtures":[{"name":"good_example","path":"tests/fixtures/guard/cases/good_example.json","problem":""}],` +
		`"mutants":[{"name":"missing_required_field","path":"tests/fixtures/guard/mutants/missing_required_field.json","problem":""},` +
		`{"name":"old_date","path":"tests/fixtures/guard/mutants/old_date.json","problem":""},` +
		`{"name":"changed_value","path":"tests/fixtures/guard/mutants/changed_value.json","problem":""},` +
		`{"name":"wrong_status","path":"tests/fixtures/guard/mutants/wrong_status.json","problem":""},` +
		`{"name":"dead_link","path":"tests/fixtures/guard/mutants/dead_link.json","problem":""},` +
		`{"name":"banned_term","path":"tests/fixtures/guard/mutants/banned_term.json","problem":""}],` +
		`"input_schemas":{},"property_runs":0,"trigger":null}`
	if planJSON := testGenerationPlanJSON(t, emptyPlan); planJSON != expectedEmptyPlan || len(emptyStubs) != len(emptyPlan.Fixtures)+len(emptyPlan.Mutants) {
		t.Errorf("expected %s and one file per entry, got %s and %+v", expectedEmptyPlan, planJSON, emptyStubs)
	}
	for path, content := range testGenerationStubsByPath(t, emptyStubs) {
		if _, isObject := testGenerationDecodeFixture(t, content)["inputs"].(map[string]any); !isObject {
			t.Errorf("expected filled inputs in %s", path)
		}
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

	checkByPath := testGenerationStubsByPath(t, checkStubs)
	if len(checkByPath) != 2 || checkByPath["tests/fixtures/guard/cases/real.json"] == "" || checkByPath["tests/fixtures/guard/mutants/known.json"] == "" {
		t.Errorf("expected generated files for the two safe check paths only, got %v", checkByPath)
	}
	if len(transformStubs) != 0 {
		t.Errorf("expected no transform stubs for path or unsafe entries, got %+v", transformStubs)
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
