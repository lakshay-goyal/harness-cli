package shared

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"sync"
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

// The notices about a model. Each one names the model and the date of the list.
const (
	unknownModelNoticeFormat = "%s is not in OpenRouter's model list of %s. Check the spelling."
	noToolsModelNoticeFormat = "OpenRouter's model list of %s names no tool support for %s. Forge needs a model that can use tools."
)

// modelSuffixSeparator starts the variant of a model id, such as ":nitro".
const modelSuffixSeparator = ":"

// errEmptyModelPriceList is the cause when the download returned no prices at all.
var errEmptyModelPriceList = errors.New("the downloaded price list is empty")

// errModelPriceListTooSmall is the cause when the download has far fewer models than the saved list.
var errModelPriceListTooSmall = errors.New("the downloaded price list has far fewer models than the saved one")

// modelPriceService is the default ModelPriceCatalog. The list for prices is read once, when the service is built, and
// replaced by a refresh. A person can type /login while a turn runs, so a refresh can happen next to a lookup: read the
// list only with currentList, and replace it only with useList.
type modelPriceService struct {
	fetcher         types.ModelPriceFetcher
	repository      types.ModelPriceRepository
	claudePrices    sharedmodels.PriceTable
	listMutex       sync.RWMutex // guards openRouterList (ADR 0005)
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

// currentList returns the list in use. A list is never changed after it is in use, so the caller may read it without
// the lock.
func (service *modelPriceService) currentList() types.ModelPriceList {
	service.listMutex.RLock()
	defer service.listMutex.RUnlock()
	return service.openRouterList
}

// useList puts a new list in the place of the old one.
func (service *modelPriceService) useList(newList types.ModelPriceList) {
	service.listMutex.Lock()
	defer service.listMutex.Unlock()
	service.openRouterList = newList
}

// FindModelPrice looks in the OpenRouter list first, then in the embedded Claude list. Both lists are compared by
// OpenRouter id, so claude-opus-5-5 and anthropic/claude-opus-5.5 are the same model.
func (service *modelPriceService) FindModelPrice(model string) (types.ModelListPrice, bool) {
	realModel, isAlias := service.claudePrices.Aliases[model]
	if isAlias {
		model = realModel
	}
	openRouterModel := openrouteradapters.ToOpenRouterModel(model)
	openRouterList := service.currentList()
	for _, price := range openRouterList.Models {
		if price.Model == openRouterModel && !price.HasNoPrice {
			price.Source = types.CostSourceOpenRouterListPrice
			price.PricesAsOf = openRouterList.FetchedAt.UTC().Format(costPriceDateLayout)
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

// ModelNotice says that the saved list does not name the model, or names it without tool support. It reads the list from
// the disk, because a person may ask while a login downloads a new one.
func (service *modelPriceService) ModelNotice(model string) string {
	// 1. Without a list with facts Forge knows nothing. A list that an older Forge saved has only prices.
	savedList := service.savedListOrEmpty()
	model = strings.TrimSpace(model)
	if model == "" || !listHasModelFacts(savedList) {
		return ""
	}
	listDate := savedList.FetchedAt.UTC().Format(costPriceDateLayout)

	// 2. Find the model. OpenRouter also accepts suffixes such as ":nitro" that its list does not name.
	openRouterModel := openrouteradapters.ToOpenRouterModel(model)
	listedModel, isListed := findListedModel(savedList, openRouterModel)
	if !isListed {
		modelWithoutSuffix, _, _ := strings.Cut(openRouterModel, modelSuffixSeparator)
		listedModel, isListed = findListedModel(savedList, modelWithoutSuffix)
	}

	// 3. Say what may be wrong.
	if !isListed {
		return fmt.Sprintf(unknownModelNoticeFormat, model, listDate)
	}
	if listedModel.ToolSupport == types.ToolSupportNo {
		return fmt.Sprintf(noToolsModelNoticeFormat, listDate, model)
	}
	return ""
}

// listHasModelFacts reports whether any model of the list says whether it supports tools.
func listHasModelFacts(list types.ModelPriceList) bool {
	for _, listedModel := range list.Models {
		if listedModel.ToolSupport != "" {
			return true
		}
	}
	return false
}

// findListedModel returns the entry with exactly this OpenRouter id.
func findListedModel(list types.ModelPriceList, openRouterModel string) (types.ModelListPrice, bool) {
	for _, listedModel := range list.Models {
		if listedModel.Model == openRouterModel {
			return listedModel, true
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
	pricedModelCount := countModelsWithPrice(prices)
	if pricedModelCount == 0 {
		return sharederrors.NewErrRefreshingModelPrices(errEmptyModelPriceList)
	}
	oldList := service.currentList()
	savedModelCount := countModelsWithPrice(oldList.Models)
	if service.savedListIsRecent(oldList) && float64(pricedModelCount) < float64(savedModelCount)*modelPricesMinimumShare {
		return sharederrors.NewErrRefreshingModelPrices(errModelPriceListTooSmall)
	}
	newList := types.ModelPriceList{FetchedAt: service.currentTime().UTC(), Models: prices}
	if err := service.repository.SaveModelPrices(newList); err != nil {
		return sharederrors.NewErrRefreshingModelPrices(err)
	}
	service.useList(newList)
	return nil
}

// countModelsWithPrice counts the models that have a usable price.
func countModelsWithPrice(models []types.ModelListPrice) int {
	count := 0
	for _, listedModel := range models {
		if !listedModel.HasNoPrice {
			count++
		}
	}
	return count
}

// savedListIsRecent reports whether the saved list is at most 30 days old (D81). An older list, or one dated in the
// future, is no reason to refuse a new list.
func (service *modelPriceService) savedListIsRecent(savedList types.ModelPriceList) bool {
	listAge := service.currentTime().Sub(savedList.FetchedAt)
	return listAge >= 0 && listAge <= modelPricesShrinkCheckMaxAge
}

// RefreshModelPricesIfStale downloads the list when there is none or the saved one is older than 7 days.
func (service *modelPriceService) RefreshModelPricesIfStale(ctx context.Context) error {
	savedList := service.currentList()
	listIsEmpty := len(savedList.Models) == 0
	listAge := service.currentTime().Sub(savedList.FetchedAt)
	listIsFromTheFuture := listAge < 0 // a wrong clock when it was saved must not block every refresh
	if !listIsEmpty && !listIsFromTheFuture && listAge <= modelPricesMaxAge {
		return nil
	}
	return service.RefreshModelPrices(ctx)
}

// HighestPricePerMillionUSD returns the highest input, output or cache price of both lists.
func (service *modelPriceService) HighestPricePerMillionUSD() float64 {
	highestPrice := 0.0
	for _, price := range service.currentList().Models {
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
