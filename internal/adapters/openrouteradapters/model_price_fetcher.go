package openrouteradapters

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"harness_cli/internal/types"
)

// Address and limits of the price list.
const (
	// modelListPath answers with every model, its prices and its abilities. It is public: no key is needed or sent.
	modelListPath         = "/v1/models"
	modelListTimeout      = 15 * time.Second
	modelListMaxBodyBytes = 32 << 20
	tokensPerPricedUnit   = 1000000.0 // a list price is for one million tokens
	modelListStatusPrefix = "OpenRouter answered the price list request with HTTP "
	priceTextBits         = 64
	// toolsParameterName is in supported_parameters of a model that can call tools.
	toolsParameterName = "tools"
)

// errNoUsableModelPrices is returned when the answer holds no model with a usable price.
var errNoUsableModelPrices = errors.New("the OpenRouter price list has no usable prices")

// ModelListStatusError is returned when OpenRouter answers the price list request with a status other than 200.
type ModelListStatusError struct {
	StatusCode int
}

func (e *ModelListStatusError) Error() string {
	return modelListStatusPrefix + strconv.Itoa(e.StatusCode)
}

type modelPriceFetcher struct {
	apiBaseURL string
	httpClient *http.Client
}

// NewModelPriceFetcher builds a fetcher that calls apiBaseURL + "/v1/models". Production passes the OpenRouter
// address; tests pass the address of a local test server.
func NewModelPriceFetcher(apiBaseURL string) types.ModelPriceFetcher {
	return &modelPriceFetcher{
		apiBaseURL: apiBaseURL,
		httpClient: &http.Client{Timeout: modelListTimeout, CheckRedirect: refuseRedirects},
	}
}

// modelListAnswer is the part of the answer Forge reads.
type modelListAnswer struct {
	Data []modelListEntry `json:"data"`
}

// modelListEntry is one model. OpenRouter sends prices as text, in US dollars per token.
type modelListEntry struct {
	ID      string `json:"id"`
	Pricing struct {
		Prompt          string `json:"prompt"`
		Completion      string `json:"completion"`
		InputCacheRead  string `json:"input_cache_read"`
		InputCacheWrite string `json:"input_cache_write"`
		WebSearch       string `json:"web_search"` // US dollars per search
	} `json:"pricing"`
	ContextLength int `json:"context_length"`
	TopProvider   struct {
		ContextLength int `json:"context_length"` // the window of the provider that answers most calls
	} `json:"top_provider"`
	SupportedParameters []string `json:"supported_parameters"`
}

// FetchModelPrices sends GET /v1/models without a key and returns every model. A list without one usable price is an error.
func (fetcher *modelPriceFetcher) FetchModelPrices(ctx context.Context) ([]types.ModelListPrice, error) {
	// 1. Ask for the list. Nothing about the user or the project goes out.
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, fetcher.apiBaseURL+modelListPath, http.NoBody)
	if err != nil {
		return nil, err
	}
	response, err := fetcher.httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, &ModelListStatusError{StatusCode: response.StatusCode}
	}

	// 2. Read the models.
	var answer modelListAnswer
	if err := json.NewDecoder(io.LimitReader(response.Body, modelListMaxBodyBytes)).Decode(&answer); err != nil {
		return nil, err
	}

	// 3. Keep every model with an id, and count the ones with a usable price.
	prices := []types.ModelListPrice{}
	pricedModelCount := 0
	for _, entry := range answer.Data {
		if entry.ID == "" {
			continue
		}
		price := listedModelOf(entry)
		if !price.HasNoPrice {
			pricedModelCount++
		}
		prices = append(prices, price)
	}
	if pricedModelCount == 0 {
		return nil, errNoUsableModelPrices
	}
	return prices, nil
}

// listedModelOf turns one entry into a model with its price, its window and its tool support. A model without a usable
// price is marked, because Forge still wants to know that it exists.
func listedModelOf(entry modelListEntry) types.ModelListPrice {
	listedModel, hasPrice := listPriceOf(entry)
	if !hasPrice {
		listedModel = types.ModelListPrice{Model: entry.ID, HasNoPrice: true}
	}
	listedModel.ContextWindowTokens = contextWindowOf(entry)
	listedModel.ToolSupport = toolSupportOf(entry)
	return listedModel
}

// contextWindowOf returns how many tokens fit in one call: the main provider's window, else the model's own, else 0.
func contextWindowOf(entry modelListEntry) int {
	if entry.TopProvider.ContextLength > 0 {
		return entry.TopProvider.ContextLength
	}
	return max(entry.ContextLength, 0)
}

// toolSupportOf says whether the model can call tools. A list that names no parameters at all says nothing about it.
func toolSupportOf(entry modelListEntry) string {
	if entry.SupportedParameters == nil {
		return ""
	}
	if slices.Contains(entry.SupportedParameters, toolsParameterName) {
		return types.ToolSupportYes
	}
	return types.ToolSupportNo
}

// listPriceOf turns one entry into a price per million tokens. It reports false when the input price or the output
// price is missing or unusable (openrouter/auto sends -1). A missing cache price is the input price, so
// cached tokens are never counted as free.
func listPriceOf(entry modelListEntry) (types.ModelListPrice, bool) {
	inputPrice, hasInputPrice := pricePerMillion(entry.Pricing.Prompt)
	outputPrice, hasOutputPrice := pricePerMillion(entry.Pricing.Completion)
	if !hasInputPrice || !hasOutputPrice {
		return types.ModelListPrice{}, false
	}
	cacheReadPrice, hasCacheReadPrice := pricePerMillion(entry.Pricing.InputCacheRead)
	if !hasCacheReadPrice {
		cacheReadPrice = inputPrice
	}
	cacheWritePrice, hasCacheWritePrice := pricePerMillion(entry.Pricing.InputCacheWrite)
	if !hasCacheWritePrice {
		cacheWritePrice = inputPrice
	}
	webSearchPrice, _ := usablePrice(entry.Pricing.WebSearch) // 0 when the model has no search of its own
	return types.ModelListPrice{
		Model:                   entry.ID,
		InputPerMillionUSD:      inputPrice,
		OutputPerMillionUSD:     outputPrice,
		CacheReadPerMillionUSD:  cacheReadPrice,
		CacheWritePerMillionUSD: cacheWritePrice,
		WebSearchUSD:            webSearchPrice,
		Source:                  types.CostSourceOpenRouterListPrice,
	}, true
}

// pricePerMillion reads a price per token and returns it per million tokens; false for text that is not a price.
func pricePerMillion(pricePerTokenText string) (float64, bool) {
	pricePerToken, isUsable := usablePrice(pricePerTokenText)
	return pricePerToken * tokensPerPricedUnit, isUsable
}

// usablePrice reads a price in US dollars; false, with 0, for text that is not a price.
func usablePrice(priceText string) (float64, bool) {
	priceUSD, err := strconv.ParseFloat(priceText, priceTextBits)
	if err != nil || math.IsNaN(priceUSD) || math.IsInf(priceUSD, 0) || priceUSD < 0 {
		return 0, false
	}
	return priceUSD, true
}
