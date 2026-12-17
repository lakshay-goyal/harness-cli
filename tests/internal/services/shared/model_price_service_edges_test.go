package shared_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// modelPriceListOf returns a list of the given size with made-up model ids.
func modelPriceListOf(size int) []types.ModelListPrice {
	prices := []types.ModelListPrice{}
	for index := 0; index < size; index++ {
		prices = append(prices, types.ModelListPrice{Model: fmt.Sprintf("vendor/model-%d", index), InputPerMillionUSD: 1, OutputPerMillionUSD: 2, Source: "openrouter_list_price"})
	}
	return prices
}

// M3: a saved list dated in the future is stale, so a refresh is not blocked forever.
func TestRefreshModelPricesIfStaleFetchesWhenTheSavedDateIsInTheFuture(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, -48*time.Hour, oldQwenPrice())
	fetcher := &fakeModelPriceFetcher{prices: []types.ModelListPrice{oldQwenPrice()}}
	service := newTestModelPriceService(t, fileStore, fetcher)

	err := service.RefreshModelPricesIfStale(context.Background())

	if err != nil || fetcher.calls != 1 {
		t.Errorf("expected one fetch and no error, got %d and %v", fetcher.calls, err)
	}
}

// M3: an answer with far fewer models than the saved list does not replace it.
func TestRefreshModelPricesRefusesAListThatIsMuchSmaller(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, 30*24*time.Hour, modelPriceListOf(10)...)
	service := newTestModelPriceService(t, fileStore, &fakeModelPriceFetcher{prices: modelPriceListOf(1)})

	err := service.RefreshModelPrices(context.Background())

	if err == nil {
		t.Fatal("expected an error for a list that lost most of its models")
	}
	saved, findError := sharedrepositories.NewModelPriceRepository(fileStore).FindModelPrices()
	if findError != nil || len(saved.Models) != 10 {
		t.Errorf("expected the old list of 10 kept, got %d models (%v)", len(saved.Models), findError)
	}
}

// M3: a list that is a bit smaller is accepted.
func TestRefreshModelPricesAcceptsAListThatIsSlightlySmaller(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, 30*24*time.Hour, modelPriceListOf(10)...)
	service := newTestModelPriceService(t, fileStore, &fakeModelPriceFetcher{prices: modelPriceListOf(8)})

	err := service.RefreshModelPrices(context.Background())

	saved, _ := sharedrepositories.NewModelPriceRepository(fileStore).FindModelPrices()
	if err != nil || len(saved.Models) != 8 {
		t.Errorf("expected the list of 8 saved, got %d models (%v)", len(saved.Models), err)
	}
}

// M10: without a fetcher downloads are off: a refresh does nothing, keeps the saved list and is not an error.
func TestRefreshModelPricesDoesNothingWithoutAFetcher(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, 30*24*time.Hour, oldQwenPrice())
	service := newTestModelPriceService(t, fileStore, nil)

	refreshError := service.RefreshModelPrices(context.Background())
	staleError := service.RefreshModelPricesIfStale(context.Background())

	if refreshError != nil || staleError != nil {
		t.Errorf("expected no errors, got %v and %v", refreshError, staleError)
	}
	if _, found := service.FindModelPrice("qwen/qwen4-35b-a3b"); !found {
		t.Error("expected the saved price still found")
	}
}

// D81 (M3): the rule against a much smaller list holds only while the saved list is at most 30 days old.
func TestRefreshModelPricesTakesASmallerListWhenTheSavedListIsOlderThanThirtyDays(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, 31*24*time.Hour, modelPriceListOf(10)...)
	service := newTestModelPriceService(t, fileStore, &fakeModelPriceFetcher{prices: modelPriceListOf(1)})

	err := service.RefreshModelPrices(context.Background())

	saved, _ := sharedrepositories.NewModelPriceRepository(fileStore).FindModelPrices()
	if err != nil || len(saved.Models) != 1 {
		t.Errorf("expected the new list of 1 saved, got %d models (%v)", len(saved.Models), err)
	}
}
