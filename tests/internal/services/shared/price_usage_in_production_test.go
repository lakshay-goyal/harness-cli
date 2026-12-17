package shared_test

import (
	"testing"

	"harness_cli/internal/models/deploymodels"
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
