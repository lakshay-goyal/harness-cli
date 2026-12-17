package design_test

import (
	"context"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// M6: variant.json keeps the cost marks of every forked run of the variant, the repair included.
func TestProposeVariantsKeepsTheCostMarksOfTheProposalRuns(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies[designmodels.VariantLetterB] = []designCoreReply{{
		structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) { proposal.Title = "" }),
		sessionID:        "sess-b-attempt-1",
		costSource:       types.CostSourceUnknown,
	}}
	harness.coreAdapter.replies["b-repair"] = []designCoreReply{{
		structuredOutput: designTestValidProposalJSON(t, designmodels.VariantLetterB),
		costSource:       types.CostSourceOpenRouterListPrice,
	}}

	_, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	record, err := harness.variantRepository().FindVariantRecord(designmodels.VariantLetterB)
	requireNoError(t, err, "FindVariantRecord")
	if !record.HasUnknownCost || !record.CostIsEstimate {
		t.Errorf("expected the unknown and the estimate mark of the two runs, got %+v", record.CostQuality)
	}
	recordA, err := harness.variantRepository().FindVariantRecord(designmodels.VariantLetterA)
	requireNoError(t, err, "FindVariantRecord a")
	if recordA.HasUnknownCost {
		t.Errorf("expected variant a, with no unknown run, to have no unknown mark, got %+v", recordA.CostQuality)
	}
}
