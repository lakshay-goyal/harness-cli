package verify_test

import (
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/verify"
	"harness_cli/internal/storage"
)

// The trial run: an n8n product (no L1, no node test files) failed L0-07 "no test in the test index" for every
// criterion, so verify could never pass. Its block nodes are tested by their blocks' shared cases; code.custom is not.
func TestN8nBlockNodesAreTestedByTheirBlockSharedCases(t *testing.T) {
	verifyBlock := designmodels.NodeVerify{Assert: []string{"out.items != null"}}
	spec := &designmodels.WorkflowSpec{
		Target: &sharedmodels.ProductTarget{Framework: "n8n"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Covers: []string{"SC3"}, Verify: verifyBlock},
			{ID: "fetch_items", Kind: designmodels.NodeKindAction, Block: "http.read_each", Covers: []string{"SC1"}, Verify: verifyBlock},
			{ID: "build_report", Kind: designmodels.NodeKindTransform, Block: "code.custom", Covers: []string{"SC4"}, Verify: verifyBlock},
			{ID: "save_report", Kind: designmodels.NodeKindAction, Block: "file.write", Covers: []string{"SC2"}, Verify: verifyBlock},
		},
	}

	index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(storage.NewMemoryFileStore(), verify.NewNoTrajectorySource()), true)

	if err != nil {
		t.Fatalf("BuildLintTestIndex: %v", err)
	}
	for _, criterion := range []string{"SC1", "SC2", "SC3"} {
		if len(index[criterion]) == 0 {
			t.Errorf("%s has no test, want the block's shared cases counted (index %v)", criterion, index)
		}
	}
	if len(index["SC4"]) != 0 {
		t.Errorf("SC4 is covered only by code.custom, whose generic cases do not test the node's code: %v", index["SC4"])
	}
	spec.Target.Framework = "typescript"
	typescriptIndex, _, _ := verify.BuildLintTestIndex(spec, lintIndexEvidence(storage.NewMemoryFileStore(), verify.NewNoTrajectorySource()), true)
	if len(typescriptIndex["SC1"]) != 0 {
		t.Errorf("a TypeScript product still needs its node test files: %v", typescriptIndex)
	}
}
