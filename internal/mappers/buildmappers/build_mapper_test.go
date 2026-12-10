package buildmappers

import (
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models"
)

// buildMapperSpecHash is the 64-hex spec hash of the mapper fixture.
var buildMapperSpecHash = "3fa9c1d2e4b5" + strings.Repeat("0", 52)

// buildMapperResult is a stopped build: draft built at $0.4213, guard failed L1 with text that holds control
// characters and unicode, three nodes not started.
func buildMapperResult() models.BuildResult {
	return models.BuildResult{
		Workflow: "x-scheduled-posts\x1b",
		SpecHash: buildMapperSpecHash,
		Status:   models.BuildStatusFailed,
		Nodes: []models.NodeBuildRecord{
			{NodeID: "next_post", Kind: models.NodeKindAction, Action: models.NodeBuildTemplated, L1Status: models.CheckStatusPass},
			{NodeID: "draft", Kind: models.NodeKindLLM, Action: models.NodeBuildBuilt, BuilderRuns: 1, CostUSD: 0.4213, Files: []string{"prompts/draft.md", "src/nodes/draft/body.ts"}},
			{
				NodeID: "guard", Kind: models.NodeKindCheck, Action: models.NodeBuildBuilt, BuilderRuns: 1, CostUSD: 0.31, L1Status: models.CheckStatusFail,
				Failures: []models.CheckFailure{{Assertion: "mutant duplicate_post\x1b[31m is rejected", Message: "guard returned ok\nfor “café”", NodeID: "guard"}},
			},
			{NodeID: "approve", Kind: models.NodeKindHuman, Action: models.NodeBuildNotStarted},
			{NodeID: "publish", Kind: models.NodeKindAction, Action: models.NodeBuildNotStarted},
			{NodeID: "record", Kind: models.NodeKindStore, Action: models.NodeBuildNotStarted},
		},
		FailedNodeID:   "guard",
		TemplatedFiles: 48,
		LLMFiles:       3,
		TestFiles:      []string{"tests/nodes/guard.test.ts", "tests/nodes/next_post.test.ts"},
		BuilderRuns:    2,
		CostUSD:        0.7313,
		GateApproved:   false,
	}
}

// T22 (R27, E26; finder E45, E48): costs print with two decimals (0.4213 → "0.42"); failures are joined as
// "<assertion>: <message>"; control characters become "?" and unicode is kept; the hash stays whole; every node has a
// non-nil failures list.
func TestBuildMapperFormatsCostAndCleansText(t *testing.T) {
	result := buildMapperResult()

	buildDTO := ToBuildDTO(result)

	if buildDTO.Workflow != "x-scheduled-posts?" || buildDTO.SpecHash != buildMapperSpecHash || buildDTO.Status != "failed" {
		t.Errorf("unexpected header %+v", buildDTO)
	}
	if buildDTO.CostUSD != "0.73" || buildDTO.BuilderRuns != 2 || buildDTO.TestFiles != 2 || buildDTO.TemplatedFiles != 48 || buildDTO.LLMFiles != 3 {
		t.Errorf("unexpected totals %+v", buildDTO)
	}
	if buildDTO.FailedNodeID != "guard" || buildDTO.GateApproved {
		t.Errorf("unexpected failed node or gate %+v", buildDTO)
	}
	if len(buildDTO.Nodes) != 6 {
		t.Fatalf("expected six nodes, got %d", len(buildDTO.Nodes))
	}
	draftDTO := buildDTO.Nodes[1]
	if draftDTO.NodeID != "draft" || draftDTO.Kind != "llm" || draftDTO.Action != "built" || draftDTO.CostUSD != "0.42" || draftDTO.BuilderRuns != 1 || draftDTO.L1Status != "" {
		t.Errorf("unexpected draft %+v", draftDTO)
	}
	expectedFailures := []string{"mutant duplicate_post?[31m is rejected: guard returned ok?for “café”"}
	if !reflect.DeepEqual(buildDTO.Nodes[2].Failures, expectedFailures) || buildDTO.Nodes[2].L1Status != "fail" {
		t.Errorf("expected failures %q, got %q (L1 %q)", expectedFailures, buildDTO.Nodes[2].Failures, buildDTO.Nodes[2].L1Status)
	}
	if buildDTO.Nodes[0].CostUSD != "0.00" || buildDTO.Nodes[3].Action != "not_started" {
		t.Errorf("unexpected templated or not started node %+v %+v", buildDTO.Nodes[0], buildDTO.Nodes[3])
	}
	for _, nodeDTO := range buildDTO.Nodes {
		if nodeDTO.Failures == nil {
			t.Errorf("node %s: failures must be an empty list, not nil", nodeDTO.NodeID)
		}
	}
}
