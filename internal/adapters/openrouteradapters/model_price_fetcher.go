package openrouteradapters

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"harness_cli/internal/types"
)

// Address and limits of the price list.
const (
	// modelListPath answers with every model and its prices. It is public: no key is needed or sent.
	modelListPath         = "/v1/models"
	modelListTimeout      = 15 * time.Second
	modelListMaxBodyBytes = 32 << 20
	tokensPerPricedUnit   = 1000000.0 // a list price is for one million tokens
	modelListStatusPrefix = "OpenRouter answered the price list request with HTTP "
	priceTextBits         = 64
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
}

// FetchModelPrices sends GET /v1/models without a key and returns the models that have a usable price.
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

	// 3. Keep the models with a usable price.
	prices := []types.ModelListPrice{}
	for _, entry := range answer.Data {
		price, usable := listPriceOf(entry)
		if usable {
			prices = append(prices, price)
		}
	}
	if len(prices) == 0 {
		return nil, errNoUsableModelPrices
	}
	return prices, nil
}

// listPriceOf turns one entry into a price per million tokens. It reports false when the id, the input price or the
// output price is missing or unusable (openrouter/auto sends -1). A missing cache price is the input price, so
// cached tokens are never counted as free.
func listPriceOf(entry modelListEntry) (types.ModelListPrice, bool) {
	inputPrice, hasInputPrice := pricePerMillion(entry.Pricing.Prompt)
	outputPrice, hasOutputPrice := pricePerMillion(entry.Pricing.Completion)
	if entry.ID == "" || !hasInputPrice || !hasOutputPrice {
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
