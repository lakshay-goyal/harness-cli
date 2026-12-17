package openrouteradapters_test

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	openrouteradapters "harness_cli/internal/adapters/openrouteradapters"
)

// F04: a model that names no cache prices is priced with its input price, so cached tokens are never free.
func TestFetchModelPricesUsesTheInputPriceWhenTheCachePricesAreMissing(t *testing.T) {
	var seenRequest http.Request
	body := `{"data":[{"id":"plain/model","pricing":{"prompt":"0.000002","completion":"0.000008"}}]}`
	server := newModelListServer(t, http.StatusOK, body, &seenRequest)
	fetcher := openrouteradapters.NewModelPriceFetcher(server.URL)

	prices, err := fetcher.FetchModelPrices(context.Background())

	if err != nil || len(prices) != 1 {
		t.Fatalf("expected one price, got %+v (%v)", prices, err)
	}
	if math.Abs(prices[0].CacheReadPerMillionUSD-2) > 1e-9 || math.Abs(prices[0].CacheWritePerMillionUSD-2) > 1e-9 {
		t.Errorf("expected both cache prices to be the input price 2, got %+v", prices[0])
	}
}

// M10: a redirect is refused, so the request never leaves for another address.
func TestFetchModelPricesRefusesARedirect(t *testing.T) {
	targetWasAsked := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { targetWasAsked = true }))
	t.Cleanup(target.Close)
	redirecting := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, target.URL+"/v1/models", http.StatusFound)
	}))
	t.Cleanup(redirecting.Close)
	fetcher := openrouteradapters.NewModelPriceFetcher(redirecting.URL)

	prices, err := fetcher.FetchModelPrices(context.Background())

	if err == nil || prices != nil {
		t.Errorf("expected an error and no prices, got %v and %v", prices, err)
	}
	if targetWasAsked {
		t.Error("expected the redirect target never to be asked")
	}
}
