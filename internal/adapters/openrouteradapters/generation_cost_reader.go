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
	// GenerationCostWaitLimit is the longest wait for all records of a run. They appear 6 to 11 seconds late.
	GenerationCostWaitLimit = 15 * time.Second
	// GenerationCostRetryInterval is the pause before the reader asks for a missing record again.
	GenerationCostRetryInterval = 2 * time.Second
)

type generationCostReader struct {
	apiBaseURL    string
	apiKey        types.OpenRouterAPIKeySource
	httpClient    *http.Client
	waitLimit     time.Duration
	retryInterval time.Duration
}

// NewGenerationCostReader builds a reader of OpenRouter's cost records. Production passes the address
// of the chat calls and the two constants above; tests pass a local test server and short times. The key is sent in a header to apiBaseURL only.
func NewGenerationCostReader(apiBaseURL string, apiKey types.OpenRouterAPIKeySource, waitLimit time.Duration, retryInterval time.Duration) types.GenerationCostReader {
	return &generationCostReader{
		apiBaseURL:    apiBaseURL,
		apiKey:        apiKey,
		httpClient:    &http.Client{CheckRedirect: refuseRedirects}, // the context limits the time
		waitLimit:     waitLimit,
		retryInterval: retryInterval,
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

// ReadGenerationCosts returns the real cost of every call whose record it could read, in the order of the calls. It
// waits for late records until the wait limit, and stops at once when ctx ends. A missing record is not an error.
func (reader *generationCostReader) ReadGenerationCosts(ctx context.Context, calls []types.HelperCall) []types.ReportedCost {
	costs := []types.ReportedCost{}
	if len(calls) == 0 {
		return costs
	}
	apiKey, err := reader.apiKey()
	if err != nil {
		return costs
	}
	waitContext, stopWaiting := context.WithTimeout(ctx, reader.waitLimit)
	defer stopWaiting()
	for _, call := range calls {
		// The oldest call is first, so while its record is missing the later ones are missing too.
		answer, found := reader.waitForRecord(waitContext, apiKey, call.GenerationID)
		if cost, usable := reportedCostOf(call, answer); found && usable {
			costs = append(costs, cost)
		}
	}
	return costs
}

// waitForRecord asks for one record again and again until it exists, OpenRouter refuses, or the time is over.
func (reader *generationCostReader) waitForRecord(ctx context.Context, apiKey string, generationID string) (generationAnswer, bool) {
	for ctx.Err() == nil {
		answer, statusCode := reader.readRecord(ctx, apiKey, generationID)
		if statusCode == http.StatusOK {
			return answer, true
		}
		if !isWorthAskingAgain(statusCode) {
			return generationAnswer{}, false
		}
		pause, endPause := context.WithTimeout(ctx, reader.retryInterval)
		<-pause.Done() // the pause is over, or ctx ended
		endPause()
	}
	return generationAnswer{}, false
}

// readRecord sends one request and returns the record and the HTTP status. The status is 0 when nothing came back.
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
	var answer generationAnswer
	if response.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(response.Body, generationMaxBodyBytes)).Decode(&answer) != nil {
		return generationAnswer{}, http.StatusUnprocessableEntity // asking again does not help
	}
	return answer, response.StatusCode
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
