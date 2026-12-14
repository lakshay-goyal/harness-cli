package build_test

import (
	"reflect"
	"testing"

	build "harness_cli/internal/services/build"

	"harness_cli/internal/models/designmodels"
)

// T04 (R09, R10, R11, R12, R13, R07, R08): an action plan resolves recordings to recorded/, keeps a path entry as
// given, keeps the out. asserts (not ledger:), has no mutants, no input schemas, no property runs, no trigger, and
// the action generator never writes a fixture stub.
func TestActionTestGeneratorBuildsPlanForReadsAndWrites(t *testing.T) {
	spec := newXPostingCompileSpec()
	writeNode := newPublishCompileNode()
	writeNode.Verify = designmodels.NodeVerify{
		Fixtures: []string{"posted_ok", "tests/fixtures/shared/x_ok.json"},
		Assert:   []string{"out.post_id != null", "ledger: at most 3 per day"},
	}
	generator := testGenerationGeneratorFor(t, designmodels.NodeKindAction)

	writePlan, writeStubs := generator.BuildPlan(writeNode, spec)
	readPlan, readStubs := generator.BuildPlan(spec.Nodes[0], spec)

	expectedFixtures := []build.PlanFixture{
		{Name: "posted_ok", Path: "tests/fixtures/publish/recorded/posted_ok.json"},
		{Name: "x_ok", Path: "tests/fixtures/shared/x_ok.json"},
	}
	if !reflect.DeepEqual(writePlan.Fixtures, expectedFixtures) {
		t.Errorf("expected recordings %+v, got %+v", expectedFixtures, writePlan.Fixtures)
	}
	if len(writePlan.Asserts) != 1 || writePlan.Asserts[0].Text != "out.post_id != null" || writePlan.Asserts[0].Problem != "" {
		t.Errorf("expected only the out. assert, parsed, got %+v", writePlan.Asserts)
	}
	if writePlan.SchemaVersion != 1 || writePlan.NodeID != "publish" || writePlan.Kind != designmodels.NodeKindAction {
		t.Errorf("unexpected plan header %+v", writePlan)
	}
	if len(writeStubs) != 0 || len(readStubs) != 0 {
		t.Errorf("expected no stubs for action recordings, got %+v and %+v", writeStubs, readStubs)
	}
	expectedReadPlan := `{"schema_version":1,"node_id":"next_post","kind":"action","asserts":[],"fixtures":[],"mutants":[],"input_schemas":{},"property_runs":0,"trigger":null}`
	if planJSON := testGenerationPlanJSON(t, readPlan); planJSON != expectedReadPlan {
		t.Errorf("expected the read plan %s, got %s", expectedReadPlan, planJSON)
	}
	if writePlan.Mutants == nil || len(writePlan.Mutants) != 0 || writePlan.PropertyRuns != 0 || writePlan.Trigger != nil {
		t.Errorf("expected no mutants, property runs or trigger, got %+v", writePlan)
	}
}
