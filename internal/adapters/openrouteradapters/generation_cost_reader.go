package openrouteradapters

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"

	"harness_cli/internal/types"
)

// Address and limits of the generation records.
const (
	// generationPath answers with the record of one call to a model, or 404 while the record does not exist yet.
	generationPath         = "/v1/generation?id="
	generationMaxBodyBytes = 1 << 20
	// GenerationCostRetryInterval is the pause before the reader asks for the missing records again.
	GenerationCostRetryInterval = 2 * time.Second
	// GenerationCostRequestLimit is the longest time for one answer, so a request without one does not stop the others.
	GenerationCostRequestLimit = 3 * time.Second
)

type generationCostReader struct {
	apiBaseURL    string
	apiKey        types.OpenRouterAPIKeySource
	httpClient    *http.Client
	retryInterval time.Duration
	requestLimit  time.Duration
}

// NewGenerationCostReader builds a reader of OpenRouter's cost records. Production passes the address
// of the chat calls and the two constants above; tests pass a local test server and short times. The key is sent in a header to apiBaseURL only.
func NewGenerationCostReader(apiBaseURL string, apiKey types.OpenRouterAPIKeySource, retryInterval time.Duration, requestLimit time.Duration) types.GenerationCostReader {
	return &generationCostReader{
		apiBaseURL:    apiBaseURL,
		apiKey:        apiKey,
		httpClient:    &http.Client{CheckRedirect: refuseRedirects}, // the context limits the time
		retryInterval: retryInterval,
		requestLimit:  requestLimit,
	}
}

// generationAnswer is the part of a record Forge reads. The native counts are the provider's own, which are billed.
type generationAnswer struct {
	Data struct {
		TotalCost        *float64 `json:"total_cost"` // US dollars, the search fee included
		PaidWithOwnKey   bool     `json:"is_byok"`    // then total_cost is not the whole cost
		PromptTokens     int      `json:"native_tokens_prompt"`
		CachedTokens     int      `json:"native_tokens_cached"` // part of the prompt tokens
		CompletionTokens int      `json:"native_tokens_completion"`
		WebSearchEngine  string   `json:"web_search_engine"` // blank for a call without a web search
	} `json:"data"`
}

// ReadGenerationCosts returns the real cost of every call whose record it could read. It asks for all missing records,
// pauses, and asks again until the wait limit. It stops at once when ctx ends. A missing record is not an error.
func (reader *generationCostReader) ReadGenerationCosts(ctx context.Context, calls []types.HelperCall, waitLimit time.Duration) types.GenerationCostLookup {
	lookup := types.GenerationCostLookup{}
	if len(calls) == 0 {
		return lookup
	}
	apiKey, err := reader.apiKey()
	if err != nil {
		return lookup
	}
	waitContext, stopWaiting := context.WithTimeout(ctx, waitLimit)
	defer stopWaiting()
	missingCalls := calls
	for {
		var costs []types.ReportedCost
		costs, missingCalls = reader.askOnce(waitContext, apiKey, missingCalls, min(reader.requestLimit, waitLimit/2))
		lookup.Costs = append(lookup.Costs, costs...)
		if len(missingCalls) == 0 || waitContext.Err() != nil {
			break
		}
		pause, endPause := context.WithTimeout(waitContext, min(reader.retryInterval, waitLimit/2))
		<-pause.Done() // the pause is over, or the wait ended
		endPause()
	}
	lookup.RanOutOfTime = len(missingCalls) > 0 && ctx.Err() == nil
	return lookup
}

// askOnce asks for the record of every call once. It returns the costs it found and the calls to ask for again; a call
// that OpenRouter refused, or whose record has no usable cost, is in neither list.
func (reader *generationCostReader) askOnce(ctx context.Context, apiKey string, calls []types.HelperCall, requestLimit time.Duration) ([]types.ReportedCost, []types.HelperCall) {
	costs := []types.ReportedCost{}
	missingCalls := []types.HelperCall{}
	for _, call := range calls {
		requestContext, endRequest := context.WithTimeout(ctx, requestLimit)
		answer, statusCode := reader.readRecord(requestContext, apiKey, call.GenerationID)
		endRequest()
		if isWorthAskingAgain(statusCode) {
			missingCalls = append(missingCalls, call)
			continue
		}
		if cost, usable := reportedCostOf(call, answer); statusCode == http.StatusOK && usable {
			costs = append(costs, cost)
		}
	}
	return costs, missingCalls
}

// readRecord sends one request and returns the record and the HTTP status. The status is 0 when no answer,
// or only a part of it, came back.
func (reader *generationCostReader) readRecord(ctx context.Context, apiKey string, generationID string) (generationAnswer, int) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, reader.apiBaseURL+generationPath+url.QueryEscape(generationID), http.NoBody)
	if err != nil {
		return generationAnswer{}, http.StatusBadRequest
	}
	request.Header.Set(AuthorizationHeader, bearerPrefix+apiKey)
	response, err := reader.httpClient.Do(request)
	if err != nil {
		return generationAnswer{}, 0
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return generationAnswer{}, response.StatusCode
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, generationMaxBodyBytes))
	if err != nil {
		return generationAnswer{}, 0
	}
	var answer generationAnswer
	if json.Unmarshal(body, &answer) != nil {
		return generationAnswer{}, http.StatusUnprocessableEntity // asking again does not help
	}
	return answer, http.StatusOK
}

// isWorthAskingAgain reports whether a record can still come: it does not exist yet, or OpenRouter could not answer.
func isWorthAskingAgain(statusCode int) bool {
	return statusCode == 0 || statusCode == http.StatusNotFound || statusCode == http.StatusTooManyRequests || statusCode >= http.StatusInternalServerError
}

// reportedCostOf turns a record into a cost under the model id the SDK uses; OpenRouter's record has a dated one. It
// reports false for a record without a cost, for a call paid with the user's own provider key, and for odd numbers.
func reportedCostOf(call types.HelperCall, answer generationAnswer) (types.ReportedCost, bool) {
	record := answer.Data
	uncachedTokens := record.PromptTokens - record.CachedTokens
	if record.TotalCost == nil || *record.TotalCost < 0 || record.PaidWithOwnKey {
		return types.ReportedCost{}, false
	}
	if uncachedTokens < 0 || record.CachedTokens < 0 || record.CompletionTokens < 0 {
		return types.ReportedCost{}, false
	}
	cost := types.ReportedCost{
		Model:           call.Model,
		InputTokens:     uncachedTokens,
		OutputTokens:    record.CompletionTokens,
		CacheReadTokens: record.CachedTokens,
		CostUSD:         *record.TotalCost,
	}
	if record.WebSearchEngine != "" {
		cost.WebSearchRequests = 1
	}
	return cost, true
}
