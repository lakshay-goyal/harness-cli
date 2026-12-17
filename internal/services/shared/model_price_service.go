package shared

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"time"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// modelPricesMaxAge is how old the downloaded price list may be before a session downloads it again.
const modelPricesMaxAge = 7 * 24 * time.Hour

// modelPricesMinimumShare is how much of the saved list a new list must keep. A list that lost more than half of its
// models is probably a broken answer, so it never replaces a good one.
const modelPricesMinimumShare = 0.5

// modelPricesShrinkCheckMaxAge is how old the saved list may be for the "much smaller" check to apply (D81).
const modelPricesShrinkCheckMaxAge = 30 * 24 * time.Hour

// errEmptyModelPriceList is the cause when the download returned no prices at all.
var errEmptyModelPriceList = errors.New("the downloaded price list is empty")

// errModelPriceListTooSmall is the cause when the download has far fewer models than the saved list.
var errModelPriceListTooSmall = errors.New("the downloaded price list has far fewer models than the saved one")

// modelPriceService is the default ModelPriceCatalog. The list is read once, when the service is built, and
// replaced by a refresh. Login and the start of a session refresh it before any agent runs, so a refresh never
// happens at the same time as a lookup.
type modelPriceService struct {
	fetcher         types.ModelPriceFetcher
	repository      types.ModelPriceRepository
	claudePrices    sharedmodels.PriceTable
	openRouterList  types.ModelPriceList
	currentTime     func() time.Time
	logger          *slog.Logger
	downloadsAreOff bool
}

// NewModelPriceService builds the service on the saved price list and the embedded Claude price table. A nil fetcher
// turns downloads off.
func NewModelPriceService(
	fetcher types.ModelPriceFetcher,
	repository types.ModelPriceRepository,
	claudePricingJSON []byte,
	currentTime func() time.Time,
	logger *slog.Logger,
) (types.ModelPriceCatalog, error) {
	claudePrices, err := decodePriceTable(claudePricingJSON)
	if err != nil {
		return nil, err
	}
	if err := guardPriceTable(claudePrices); err != nil {
		return nil, err
	}
	service := &modelPriceService{
		fetcher:         fetcher,
		repository:      repository,
		claudePrices:    claudePrices,
		currentTime:     currentTime,
		logger:          logger,
		downloadsAreOff: fetcher == nil,
	}
	service.openRouterList = service.savedListOrEmpty()
	return service, nil
}

// FindModelPrice looks in the OpenRouter list first, then in the embedded Claude list. Both lists are compared by
// OpenRouter id, so claude-opus-5-5 and anthropic/claude-opus-5.5 are the same model.
func (service *modelPriceService) FindModelPrice(model string) (types.ModelListPrice, bool) {
	realModel, isAlias := service.claudePrices.Aliases[model]
	if isAlias {
		model = realModel
	}
	openRouterModel := openrouteradapters.ToOpenRouterModel(model)
	for _, price := range service.openRouterList.Models {
		if price.Model == openRouterModel {
			price.Source = types.CostSourceOpenRouterListPrice
			price.PricesAsOf = service.openRouterList.FetchedAt.UTC().Format(costPriceDateLayout)
			return price, true
		}
	}
	for _, claudePrice := range service.claudePrices.Models {
		if openrouteradapters.ToOpenRouterModel(claudePrice.Model) == openRouterModel {
			price := claudeListPrice(claudePrice)
			price.PricesAsOf = service.claudePrices.PricesAsOf
			return price, true
		}
	}
	return types.ModelListPrice{}, false
}

// RefreshModelPrices downloads the list and saves it. When any step fails the old list stays, on disk and in use.
func (service *modelPriceService) RefreshModelPrices(ctx context.Context) error {
	if service.downloadsAreOff {
		return nil
	}
	prices, err := service.fetcher.FetchModelPrices(ctx)
	if err != nil {
		return sharederrors.NewErrRefreshingModelPrices(err)
	}
	if len(prices) == 0 {
		return sharederrors.NewErrRefreshingModelPrices(errEmptyModelPriceList)
	}
	if service.savedListIsRecent() && float64(len(prices)) < float64(len(service.openRouterList.Models))*modelPricesMinimumShare {
		return sharederrors.NewErrRefreshingModelPrices(errModelPriceListTooSmall)
	}
	newList := types.ModelPriceList{FetchedAt: service.currentTime().UTC(), Models: prices}
	if err := service.repository.SaveModelPrices(newList); err != nil {
		return sharederrors.NewErrRefreshingModelPrices(err)
	}
	service.openRouterList = newList
	return nil
}

// savedListIsRecent reports whether the saved list is at most 30 days old (D81). An older list, or one dated in the
// future, is no reason to refuse a new list.
func (service *modelPriceService) savedListIsRecent() bool {
	listAge := service.currentTime().Sub(service.openRouterList.FetchedAt)
	return listAge >= 0 && listAge <= modelPricesShrinkCheckMaxAge
}

// RefreshModelPricesIfStale downloads the list when there is none or the saved one is older than 7 days.
func (service *modelPriceService) RefreshModelPricesIfStale(ctx context.Context) error {
	listIsEmpty := len(service.openRouterList.Models) == 0
	listAge := service.currentTime().Sub(service.openRouterList.FetchedAt)
	listIsFromTheFuture := listAge < 0 // a wrong clock when it was saved must not block every refresh
	if !listIsEmpty && !listIsFromTheFuture && listAge <= modelPricesMaxAge {
		return nil
	}
	return service.RefreshModelPrices(ctx)
}

// HighestPricePerMillionUSD returns the highest input, output or cache price of both lists.
func (service *modelPriceService) HighestPricePerMillionUSD() float64 {
	highestPrice := 0.0
	for _, price := range service.openRouterList.Models {
		highestPrice = max(highestPrice, HighestPriceOf(price))
	}
	for _, claudePrice := range service.claudePrices.Models {
		highestPrice = max(highestPrice, HighestPriceOf(claudeListPrice(claudePrice)))
	}
	return highestPrice
}

// savedListOrEmpty reads the saved list. A missing file is normal before the first login; a broken file is logged
// and treated as missing, so the next refresh replaces it.
func (service *modelPriceService) savedListOrEmpty() types.ModelPriceList {
	savedList, err := service.repository.FindModelPrices()
	if err == nil {
		return savedList
	}
	if !errors.Is(err, fs.ErrNotExist) {
		service.logger.Warn("the saved model price list cannot be read; it is ignored", "error", err)
	}
	return types.ModelPriceList{}
}
