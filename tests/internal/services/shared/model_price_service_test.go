package shared_test

import (
	"context"
	"errors"
	"io/fs"
	"sync"
	"testing"
	"time"

	"harness_cli/internal/assets"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// fakeModelPriceFetcher answers with a fixed list or error and counts its calls.
type fakeModelPriceFetcher struct {
	prices []types.ModelListPrice
	err    error
	calls  int
}

// FetchModelPrices returns the fixed answer.
func (fetcher *fakeModelPriceFetcher) FetchModelPrices(context.Context) ([]types.ModelListPrice, error) {
	fetcher.calls++
	return fetcher.prices, fetcher.err
}

// modelPriceTestNow is the clock of the price service tests.
var modelPriceTestNow = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

// newTestModelPriceService builds the service on a memory store, the fake fetcher and the real embedded Claude list.
func newTestModelPriceService(t *testing.T, fileStore types.FileStore, fetcher types.ModelPriceFetcher) types.ModelPriceService {
	t.Helper()
	repository := sharedrepositories.NewModelPriceRepository(fileStore)
	service, err := shared.NewModelPriceService(fetcher, repository, assets.ModelPricesJSON, func() time.Time { return modelPriceTestNow }, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("NewModelPriceService: %v", err)
	}
	return service
}

// seedModelPrices saves a list fetched the given time ago.
func seedModelPrices(t *testing.T, fileStore types.FileStore, age time.Duration, prices ...types.ModelListPrice) {
	t.Helper()
	list := types.ModelPriceList{FetchedAt: modelPriceTestNow.Add(-age), Models: prices}
	if err := sharedrepositories.NewModelPriceRepository(fileStore).SaveModelPrices(list); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

func oldQwenPrice() types.ModelListPrice {
	return types.ModelListPrice{Model: "qwen/qwen4-35b-a3b", InputPerMillionUSD: 0.5, OutputPerMillionUSD: 1, Source: "openrouter_list_price"}
}

// T5: a refresh saves the fetched list with today's date, and the lookup then finds it.
func TestRefreshModelPricesSavesTheListAndTheLookupFindsIt(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	fetcher := &fakeModelPriceFetcher{prices: []types.ModelListPrice{oldQwenPrice()}}
	service := newTestModelPriceService(t, fileStore, fetcher)

	err := service.RefreshModelPrices(context.Background())

	if err != nil {
		t.Fatalf("RefreshModelPrices: %v", err)
	}
	saved, findError := sharedrepositories.NewModelPriceRepository(fileStore).FindModelPrices()
	if findError != nil || !saved.FetchedAt.Equal(modelPriceTestNow) || len(saved.Models) != 1 {
		t.Errorf("expected the list saved with today's date, got %+v (%v)", saved, findError)
	}
	price, found := service.FindModelPrice("qwen/qwen4-35b-a3b")
	if !found || price.InputPerMillionUSD != 0.5 || price.Source != "openrouter_list_price" {
		t.Errorf("expected the fetched Qwen price, got %+v (%v)", price, found)
	}
}

// T5: refresh only when the saved list is older than 7 days, or there is none.
func TestRefreshModelPricesIfStaleFetchesOnlyAfterSevenDays(t *testing.T) {
	testCases := []struct {
		name          string
		seeded        bool
		age           time.Duration
		expectedCalls int
	}{
		{name: "no list yet", seeded: false, expectedCalls: 1},
		{name: "six days old", seeded: true, age: 6 * 24 * time.Hour, expectedCalls: 0},
		{name: "exactly seven days old", seeded: true, age: 7 * 24 * time.Hour, expectedCalls: 0},
		{name: "eight days old", seeded: true, age: 8 * 24 * time.Hour, expectedCalls: 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if testCase.seeded {
				seedModelPrices(t, fileStore, testCase.age, oldQwenPrice())
			}
			fetcher := &fakeModelPriceFetcher{prices: []types.ModelListPrice{oldQwenPrice()}}
			service := newTestModelPriceService(t, fileStore, fetcher)

			err := service.RefreshModelPricesIfStale(context.Background())

			if err != nil || fetcher.calls != testCase.expectedCalls {
				t.Errorf("expected %d fetches and no error, got %d and %v", testCase.expectedCalls, fetcher.calls, err)
			}
		})
	}
}

// T5: a failed fetch returns the error and keeps the old list and its date.
func TestRefreshModelPricesKeepsTheOldListWhenTheFetchFails(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, 30*24*time.Hour, oldQwenPrice())
	fetcher := &fakeModelPriceFetcher{err: errors.New("connection refused")}
	service := newTestModelPriceService(t, fileStore, fetcher)

	err := service.RefreshModelPrices(context.Background())

	if err == nil {
		t.Fatal("expected the fetch error")
	}
	saved, findError := sharedrepositories.NewModelPriceRepository(fileStore).FindModelPrices()
	if findError != nil || len(saved.Models) != 1 || !saved.FetchedAt.Equal(modelPriceTestNow.Add(-30*24*time.Hour)) {
		t.Errorf("expected the old list kept, got %+v (%v)", saved, findError)
	}
	if _, found := service.FindModelPrice("qwen/qwen4-35b-a3b"); !found {
		t.Error("expected the old price still found")
	}
}

// T5: an empty fetched list is not saved over a good one.
func TestRefreshModelPricesNeverSavesAnEmptyList(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, 30*24*time.Hour, oldQwenPrice())
	service := newTestModelPriceService(t, fileStore, &fakeModelPriceFetcher{prices: nil})

	err := service.RefreshModelPrices(context.Background())

	if err == nil {
		t.Fatal("expected an error for an empty list")
	}
	if saved, _ := sharedrepositories.NewModelPriceRepository(fileStore).FindModelPrices(); len(saved.Models) != 1 {
		t.Errorf("expected the old list kept, got %+v", saved)
	}
}

// T5: the OpenRouter list comes first; Forge ids are mapped to OpenRouter ids; the embedded Claude list is the fallback
// for Claude ids only; anything else is not found.
func TestFindModelPriceOrdersOpenRouterThenEmbeddedClaude(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, time.Hour, types.ModelListPrice{Model: "anthropic/claude-opus-5.5", InputPerMillionUSD: 3, OutputPerMillionUSD: 15, Source: "openrouter_list_price"})
	service := newTestModelPriceService(t, fileStore, &fakeModelPriceFetcher{})

	listed, listedFound := service.FindModelPrice("claude-opus-5-5")
	embedded, embeddedFound := service.FindModelPrice("claude-sonnet-5-5")
	_, strangerFound := service.FindModelPrice("mystery/model")

	if !listedFound || listed.InputPerMillionUSD != 3 || listed.Source != "openrouter_list_price" {
		t.Errorf("expected the OpenRouter price for the Forge id, got %+v (%v)", listed, listedFound)
	}
	if !embeddedFound || embedded.InputPerMillionUSD != 2 || embedded.Source != "claude_list_price" {
		t.Errorf("expected the embedded Claude price, got %+v (%v)", embedded, embeddedFound)
	}
	if strangerFound {
		t.Error("expected an unlisted non-Claude model not found")
	}
}

// T5: with no saved file the lookup still works for Claude ids, and a corrupt embedded table is refused at build time.
func TestModelPriceServiceWorksWithoutASavedListAndRejectsABadEmbeddedTable(t *testing.T) {
	service := newTestModelPriceService(t, storage.NewMemoryFileStore(), &fakeModelPriceFetcher{})

	price, found := service.FindModelPrice("claude-haiku-5-5")
	_, err := shared.NewModelPriceService(&fakeModelPriceFetcher{}, sharedrepositories.NewModelPriceRepository(storage.NewMemoryFileStore()), []byte("{"), func() time.Time { return modelPriceTestNow }, testutil.DiscardLogger())

	if !found || price.Source != "claude_list_price" {
		t.Errorf("expected the embedded Haiku price, got %+v (%v)", price, found)
	}
	if err == nil {
		t.Error("expected an error for a bad embedded table")
	}
	if _, readError := sharedrepositories.NewModelPriceRepository(storage.NewMemoryFileStore()).FindModelPrices(); !errors.Is(readError, fs.ErrNotExist) {
		t.Errorf("expected no file written, got %v", readError)
	}
}

// modelWithoutAPrice is a model OpenRouter lists without a usable price, like openrouter/auto.
func modelWithoutAPrice() types.ModelListPrice {
	return types.ModelListPrice{Model: "openrouter/auto", HasNoPrice: true, ContextWindowTokens: 2000000, ToolSupport: types.ToolSupportYes}
}

// CO-3: a price answer carries the window and the tool support, also after the list was saved and loaded again.
func TestFindModelPriceReturnsTheWindowAndTheToolSupport(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	price := oldQwenPrice()
	price.ContextWindowTokens = 32000
	price.ToolSupport = types.ToolSupportNo
	seedModelPrices(t, fileStore, time.Hour, price)

	found, isPriced := newTestModelPriceService(t, fileStore, nil).FindModelPrice("qwen/qwen4-35b-a3b")

	if !isPriced || found.ContextWindowTokens != 32000 || found.ToolSupport != types.ToolSupportNo {
		t.Errorf("expected the window 32000 and no tool support, got %+v (%v)", found, isPriced)
	}
}

// CF-4: a list saved by an older Forge has only prices. It still loads, and its missing facts are unknown.
func TestAnOldSavedListLoadsWithUnknownFacts(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	oldList := `{"fetched_at":"2026-12-09T09:00:00Z","models":[{"model":"qwen/qwen4-35b-a3b","input_per_million_usd":0.5,"output_per_million_usd":1,"cache_read_per_million_usd":0,"cache_write_per_million_usd":0,"source":"openrouter_list_price"}]}`
	if err := fileStore.WriteFile(sharedrepositories.ModelPricesFileName, []byte(oldList)); err != nil {
		t.Fatal(err)
	}
	service := newTestModelPriceService(t, fileStore, nil)

	price, isPriced := service.FindModelPrice("qwen/qwen4-35b-a3b")

	if !isPriced || price.InputPerMillionUSD != 0.5 || price.ContextWindowTokens != 0 || price.ToolSupport != "" {
		t.Errorf("expected the price with unknown facts, got %+v (%v)", price, isPriced)
	}
	if notice := service.ModelNotice("no/such-model"); notice != "" {
		t.Errorf("expected no notice from a list without facts, got %q", notice)
	}
}

// CF-4: a model without a price gives no price and does not change the highest price, but it is a known model.
func TestAModelWithoutAPriceIsKnownButHasNoPrice(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, time.Hour, oldQwenPrice(), modelWithoutAPrice())
	withUnpriced := newTestModelPriceService(t, fileStore, nil).(types.ModelPriceCatalog)
	pricedOnlyStore := storage.NewMemoryFileStore()
	seedModelPrices(t, pricedOnlyStore, time.Hour, oldQwenPrice())
	pricedOnly := newTestModelPriceService(t, pricedOnlyStore, nil).(types.ModelPriceCatalog)

	_, isPriced := withUnpriced.FindModelPrice("openrouter/auto")

	if isPriced {
		t.Error("expected no price for a model without one")
	}
	if withUnpriced.HighestPricePerMillionUSD() != pricedOnly.HighestPricePerMillionUSD() {
		t.Error("expected the highest price unchanged by a model without a price")
	}
	if notice := withUnpriced.ModelNotice("openrouter/auto"); notice != "" {
		t.Errorf("expected no notice for a listed model, got %q", notice)
	}
}

// CF-4: the notice names an unknown model and a model without tool support, and is blank when all is well.
func TestModelNoticeNamesAnUnknownModelAndMissingToolSupport(t *testing.T) {
	withTools := oldQwenPrice()
	withTools.ToolSupport = types.ToolSupportYes
	withoutTools := types.ModelListPrice{Model: "vendor/no-tools", InputPerMillionUSD: 1, OutputPerMillionUSD: 1, ToolSupport: types.ToolSupportNo}
	claude := types.ModelListPrice{Model: "anthropic/claude-opus-5.5", InputPerMillionUSD: 1, OutputPerMillionUSD: 1, ToolSupport: types.ToolSupportYes}
	unknownSupport := types.ModelListPrice{Model: "vendor/unknown-support", InputPerMillionUSD: 1, OutputPerMillionUSD: 1}
	testCases := []struct {
		name           string
		model          string
		expectedNotice string
	}{
		{name: "known with tools", model: "qwen/qwen4-35b-a3b"},
		{name: "Forge's own id of a Claude model", model: "claude-opus-5-5"},
		{name: "a routing suffix of a known model", model: "qwen/qwen4-35b-a3b:nitro"},
		{name: "tool support not said", model: "vendor/unknown-support"},
		{name: "blank keeps the default", model: " "},
		{name: "misspelled", model: "qwen/qwen4-35b-a3",
			expectedNotice: "qwen/qwen4-35b-a3 is not in OpenRouter's model list of 2026-12-10. Check the spelling."},
		{name: "no tools", model: "vendor/no-tools",
			expectedNotice: "OpenRouter's model list of 2026-12-10 names no tool support for vendor/no-tools. Forge needs a model that can use tools."},
	}
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, time.Hour, withTools, withoutTools, claude, unknownSupport)
	service := newTestModelPriceService(t, fileStore, nil)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if notice := service.ModelNotice(testCase.model); notice != testCase.expectedNotice {
				t.Errorf("expected notice %q, got %q", testCase.expectedNotice, notice)
			}
		})
	}
}

// CF-4: without a saved list Forge knows nothing about any model, so it stays silent.
func TestModelNoticeIsBlankWithoutASavedList(t *testing.T) {
	service := newTestModelPriceService(t, storage.NewMemoryFileStore(), nil)

	if notice := service.ModelNotice("no/such-model"); notice != "" {
		t.Errorf("expected no notice, got %q", notice)
	}
}

// CF-4: only models with a price count against a broken answer, so a list that lost its prices never replaces a good one.
func TestRefreshModelPricesRefusesAListThatLostItsPrices(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedModelPrices(t, fileStore, time.Hour, modelPriceListOf(10)...)
	brokenList := modelPriceListOf(10)
	for index := 1; index < len(brokenList); index++ {
		brokenList[index].HasNoPrice = true
	}
	service := newTestModelPriceService(t, fileStore, &fakeModelPriceFetcher{prices: brokenList})

	err := service.RefreshModelPrices(context.Background())

	if err == nil {
		t.Fatal("expected an error for a list that lost most of its prices")
	}
}

// A person can type /login while a turn runs, so a refresh can run next to the lookups of the turn. go test -race checks
// that this is safe; without -race the test still checks that no lookup misses a model.
func TestAPriceRefreshIsSafeNextToTheLookupsOfATurn(t *testing.T) {
	fetcher := &fakeModelPriceFetcher{prices: []types.ModelListPrice{oldQwenPrice()}}
	service := newTestModelPriceService(t, storage.NewMemoryFileStore(), fetcher).(types.ModelPriceCatalog)
	if err := service.RefreshModelPrices(context.Background()); err != nil {
		t.Fatal(err)
	}
	var waitGroup sync.WaitGroup
	waitGroup.Add(1)
	go func() {
		defer waitGroup.Done()
		for range 50 {
			if err := service.RefreshModelPrices(context.Background()); err != nil {
				t.Errorf("RefreshModelPrices: %v", err)
			}
		}
	}()

	for range 50 {
		if _, found := service.FindModelPrice("qwen/qwen4-35b-a3b"); !found {
			t.Error("a lookup during a refresh did not find the model")
		}
		if service.HighestPricePerMillionUSD() <= 0 {
			t.Error("a lookup during a refresh found no prices")
		}
		if err := service.RefreshModelPricesIfStale(context.Background()); err != nil {
			t.Errorf("RefreshModelPricesIfStale: %v", err)
		}
	}
	waitGroup.Wait()
}
