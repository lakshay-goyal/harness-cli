package shared_test

import (
	"testing"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// fixedPriceCostService says that every usage costs $42, so a test sees who asked it.
type fixedPriceCostService struct {
	types.CostService
}

// PriceUsage returns $42 for every usage.
func (service fixedPriceCostService) PriceUsage(types.Usage) (float64, error) {
	return 42, nil
}

// D78: PriceUsage is the one function that prices a model's tokens: for agent runs and for the spans of a product.
func TestRunsAndSpansArePricedWithPriceUsage(t *testing.T) {
	costService := fixedPriceCostService{CostService: newTestCostService(t, qwenListPrice())}
	usage := types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(1000, 0)}}
	span := deploymodels.TraceSpan{CostSource: types.CostSourceUnknown, ModelCalls: []deploymodels.ModelCall{{Model: "qwen/qwen4-35b-a3b", InputTokens: 1000}}}

	requireCostClose(t, "the run cost", 42, shared.NewRunCostService(costService).PriceRun(usage, nil).CostUSD)
	requireCostClose(t, "the span cost", 42, shared.PriceSpan(span, costService).CostUSD)
}

// D78: the monthly projection does not calculate a price of its own either. 10 runs a month with one llm call, or with
// an agent of 3 steps, at $42 for every usage.
func TestTheMonthlyProjectionIsPricedWithPriceUsage(t *testing.T) {
	costService := fixedPriceCostService{CostService: newTestCostService(t, qwenListPrice())}
	nodes := map[string]designmodels.SpecNode{
		"llm":   {ID: "sort", Kind: designmodels.NodeKindLLM, Model: "qwen/qwen4-35b-a3b"},
		"agent": {ID: "sort", Kind: designmodels.NodeKindAgent, Model: "qwen/qwen4-35b-a3b", StepCap: 3},
	}
	expectedUSD := map[string]float64{"llm": 420, "agent": 1260}
	for kind, node := range nodes {
		monthlyUSD, _, err := shared.PriceNodeForMonth(node, "sort", 10, sharedmodels.PriceTable{}, costService)
		if err != nil {
			t.Fatalf("price the %s node: %v", kind, err)
		}
		requireCostClose(t, "the "+kind+" node", expectedUSD[kind], monthlyUSD)
	}
}
