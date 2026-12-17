package shared_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// qwenProjectionSpec is a daily workflow with one node on a Qwen model.
func qwenProjectionSpec() *designmodels.WorkflowSpec {
	node := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "qwen/qwen4-35b-a3b"}
	return costTestSpec(costTestDailyTrigger, node)
}

// T3: a projection at design time uses the same price list as a run, so a Qwen model has a price.
func TestProjectMonthlyCostPricesAQwenModelFromTheOpenRouterList(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, time.Hour, oldQwenPrice())
	modelPrices := newTestModelPriceService(t, fileStore, &fakeModelPriceFetcher{})
	service, err := shared.NewCostServiceWithModelPrices(assets.ModelPricesJSON, modelPrices, testutil.FixedClock())
	if err != nil {
		t.Fatalf("build the service: %v", err)
	}

	projection, err := service.ProjectMonthlyCost(qwenProjectionSpec(), testutil.NewJobSearchIntent())

	if err != nil || projection.TotalUSDPerMonth <= 0 {
		t.Fatalf("expected a cost above 0, got %+v (%v)", projection, err)
	}
	if !strings.Contains(strings.Join(projection.Assumptions, "\n"), "OpenRouter price list") {
		t.Errorf("expected an assumption that names the OpenRouter list, got %v", projection.Assumptions)
	}
}

// T3: the limit for tokens without a price uses the highest price of both lists.
func TestHighestPricePerMillionUSDLooksAtBothLists(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	claudeOnly := newTestModelPriceCatalog(t, fileStore).HighestPricePerMillionUSD()
	seedModelPrices(t, fileStore, time.Hour, types.ModelListPrice{Model: "costly/model", InputPerMillionUSD: 1, OutputPerMillionUSD: 900})

	withOpenRouter := newTestModelPriceCatalog(t, fileStore).HighestPricePerMillionUSD()

	if claudeOnly <= 0 || math.Abs(withOpenRouter-900) > 1e-9 {
		t.Errorf("expected a Claude price and then 900, got %v and %v", claudeOnly, withOpenRouter)
	}
}

// newTestModelPriceCatalog builds the price service with downloads off.
func newTestModelPriceCatalog(t *testing.T, fileStore types.FileStore) types.ModelPriceCatalog {
	t.Helper()
	catalog, err := shared.NewModelPriceService(nil, sharedrepositories.NewModelPriceRepository(fileStore), assets.ModelPricesJSON, testutil.FixedClock(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("build the catalog: %v", err)
	}
	return catalog
}

// M8: a price from the OpenRouter list shows the date of that list, not the date of the built-in table.
func TestProjectMonthlyCostShowsTheDateOfTheListThatPricedTheNodes(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, 5*24*time.Hour, oldQwenPrice()) // fetched on 2026-12-05
	modelPrices := newTestModelPriceService(t, fileStore, &fakeModelPriceFetcher{})
	service, err := shared.NewCostServiceWithModelPrices(assets.ModelPricesJSON, modelPrices, testutil.FixedClock())
	if err != nil {
		t.Fatalf("build the service: %v", err)
	}

	projection, err := service.ProjectMonthlyCost(qwenProjectionSpec(), testutil.NewJobSearchIntent())

	if err != nil || projection.PricesAsOf != "2026-12-05" {
		t.Errorf("expected prices as of 2026-12-05, got %q (%v)", projection.PricesAsOf, err)
	}
	if !strings.Contains(strings.Join(projection.Assumptions, "\n"), "list prices as of 2026-12-05") {
		t.Errorf("expected the assumption to name 2026-12-05, got %v", projection.Assumptions)
	}
}

// M8: a Claude model priced from the built-in table keeps the date of the table.
func TestProjectMonthlyCostKeepsTheTableDateForAClaudeNode(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, 5*24*time.Hour, oldQwenPrice())
	modelPrices := newTestModelPriceService(t, fileStore, &fakeModelPriceFetcher{})
	service, err := shared.NewCostServiceWithModelPrices(assets.ModelPricesJSON, modelPrices, testutil.FixedClock())
	if err != nil {
		t.Fatalf("build the service: %v", err)
	}
	node := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "claude-opus-5-5"}

	projection, err := service.ProjectMonthlyCost(costTestSpec(costTestDailyTrigger, node), testutil.NewJobSearchIntent())

	if err != nil || projection.PricesAsOf != "2026-11-03" {
		t.Errorf("expected prices as of 2026-11-03, got %q (%v)", projection.PricesAsOf, err)
	}
}
