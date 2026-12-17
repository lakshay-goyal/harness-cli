package openrouteradapters_test

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	openrouteradapters "harness_cli/internal/adapters/openrouteradapters"
)

// modelListBody is a trimmed answer of GET /v1/models. Prices are USD per token, as text.
const modelListBody = `{"data":[
 {"id":"qwen/qwen4-35b-a3b","pricing":{"prompt":"0.0000001","completion":"0.0000004","input_cache_read":"0.00000001"}},
 {"id":"anthropic/claude-opus-5.5","pricing":{"prompt":"0.000004","completion":"0.00002","input_cache_read":"0.0000002","input_cache_write":"0.000005","web_search":"0.01"}},
 {"id":"openrouter/auto","pricing":{"prompt":"-1","completion":"-1"}},
 {"id":"broken/model","pricing":{"prompt":"free","completion":"0.1"}},
 {"id":"no/pricing"}
]}`

// newModelListServer answers every request with the status and body, and keeps the last request.
func newModelListServer(t *testing.T, statusCode int, body string, seenRequest *http.Request) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		*seenRequest = *request.Clone(request.Context())
		writer.WriteHeader(statusCode)
		_, _ = writer.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

// T5: the request is a plain GET /v1/models with no key, no cookie, no query and no body.
func TestFetchModelPricesSendsNoKeyAndNoProjectData(t *testing.T) {
	var seenRequest http.Request
	server := newModelListServer(t, http.StatusOK, modelListBody, &seenRequest)
	fetcher := openrouteradapters.NewModelPriceFetcher(server.URL)

	_, err := fetcher.FetchModelPrices(context.Background())

	if err != nil {
		t.Fatalf("FetchModelPrices: %v", err)
	}
	if seenRequest.Method != http.MethodGet || seenRequest.URL.Path != "/v1/models" || seenRequest.URL.RawQuery != "" {
		t.Errorf("expected GET /v1/models with no query, got %s %s?%s", seenRequest.Method, seenRequest.URL.Path, seenRequest.URL.RawQuery)
	}
	if seenRequest.Header.Get("Authorization") != "" || seenRequest.Header.Get("Cookie") != "" {
		t.Errorf("expected no credentials, got %v", seenRequest.Header)
	}
	if seenRequest.ContentLength > 0 {
		t.Errorf("expected no body, got %d bytes", seenRequest.ContentLength)
	}
}

// T5: prices are turned from USD per token into USD per million tokens; ids without a usable price are left out.
func TestFetchModelPricesReadsPerMillionPricesAndSkipsUnusableEntries(t *testing.T) {
	var seenRequest http.Request
	server := newModelListServer(t, http.StatusOK, modelListBody, &seenRequest)
	fetcher := openrouteradapters.NewModelPriceFetcher(server.URL)

	prices, err := fetcher.FetchModelPrices(context.Background())

	if err != nil {
		t.Fatalf("FetchModelPrices: %v", err)
	}
	if len(prices) != 2 {
		t.Fatalf("expected 2 usable prices, got %+v", prices)
	}
	qwen := prices[0]
	if qwen.Model != "qwen/qwen4-35b-a3b" || qwen.Source != "openrouter_list_price" {
		t.Errorf("unexpected first entry %+v", qwen)
	}
	if math.Abs(qwen.InputPerMillionUSD-0.10) > 1e-9 || math.Abs(qwen.OutputPerMillionUSD-0.40) > 1e-9 || math.Abs(qwen.CacheReadPerMillionUSD-0.01) > 1e-9 {
		t.Errorf("expected 0.10 / 0.40 / 0.01 per million, got %+v", qwen)
	}
	if math.Abs(prices[1].CacheWritePerMillionUSD-5) > 1e-9 {
		t.Errorf("expected cache write 5 per million, got %+v", prices[1])
	}
	if qwen.WebSearchUSD != 0 || prices[1].WebSearchUSD != 0.01 {
		t.Errorf("expected a search fee of $0.01 for the second model only, got %v and %v", qwen.WebSearchUSD, prices[1].WebSearchUSD)
	}
}

// T5: a bad status, a body that is not JSON, and an empty list are errors, so the old list is kept by the caller.
func TestFetchModelPricesReportsFailures(t *testing.T) {
	testCases := []struct {
		name       string
		statusCode int
		body       string
	}{
		{name: "server error", statusCode: http.StatusInternalServerError, body: `{"error":"down"}`},
		{name: "not json", statusCode: http.StatusOK, body: `<html>`},
		{name: "no models", statusCode: http.StatusOK, body: `{"data":[]}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var seenRequest http.Request
			server := newModelListServer(t, testCase.statusCode, testCase.body, &seenRequest)
			fetcher := openrouteradapters.NewModelPriceFetcher(server.URL)

			prices, err := fetcher.FetchModelPrices(context.Background())

			if err == nil || prices != nil {
				t.Errorf("expected an error and no prices, got %v and %v", prices, err)
			}
		})
	}
}

// T5: an unreachable server is an error.
func TestFetchModelPricesReportsAnUnreachableServer(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	address := server.URL
	server.Close()
	fetcher := openrouteradapters.NewModelPriceFetcher(address)

	_, err := fetcher.FetchModelPrices(context.Background())

	if err == nil {
		t.Fatal("expected an error")
	}
}
