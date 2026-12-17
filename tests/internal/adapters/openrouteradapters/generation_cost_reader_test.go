package openrouteradapters_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	openrouteradapters "harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/types"
)

const generationTestKey = "sk-or-test"

// searchRecordBody is a trimmed record of a web search helper: 4,000 input tokens, 1,000 of them from the cache.
const searchRecordBody = `{"data":{"id":"gen-1","model":"qwen/qwen4-35b-a3b-20260826","total_cost":0.0073,"is_byok":false,
 "native_tokens_prompt":4000,"native_tokens_completion":200,"native_tokens_cached":1000,"web_search_engine":"exa","num_search_results":5}}`

// generationAnswer is one answer of the fake server.
type generationAnswer struct {
	status int
	body   string
}

// generationServer answers the records in order and repeats the last answer. It keeps every request it got.
type generationServer struct {
	answers  []generationAnswer
	mutex    sync.Mutex // a request that was given up can still be running when the test reads the list
	requests []*http.Request
}

// keepRequest adds one request and returns how many came before it.
func (server *generationServer) keepRequest(request *http.Request) int {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.requests = append(server.requests, request)
	return len(server.requests) - 1
}

// requestsSoFar returns the requests the server got.
func (server *generationServer) requestsSoFar() []*http.Request {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return server.requests
}

// testWaitLimit is the longest wait of these tests.
const testWaitLimit = 300 * time.Millisecond

// newGenerationReader starts the server and returns a reader that asks every 10 ms.
func newGenerationReader(t *testing.T, server *generationServer, apiKey types.OpenRouterAPIKeySource) types.GenerationCostReader {
	t.Helper()
	testServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		answer := server.answers[min(server.keepRequest(request), len(server.answers)-1)]
		if answer.status == http.StatusFound {
			writer.Header().Set("Location", "/elsewhere")
		}
		writer.WriteHeader(answer.status)
		_, _ = writer.Write([]byte(answer.body))
	}))
	t.Cleanup(testServer.Close)
	return openrouteradapters.NewGenerationCostReader(testServer.URL, apiKey, 10*time.Millisecond, 10*time.Second)
}

func savedGenerationTestKey() (string, error) { return generationTestKey, nil }

var oneHelperCall = []types.HelperCall{{GenerationID: "gen-1", Model: "qwen/qwen4-35b-a3b"}}

// V02: the record has the real cost of a helper call, the search fee included. The key is only in the header.
func TestReadGenerationCostsReturnsTheRecordedCost(t *testing.T) {
	server := &generationServer{answers: []generationAnswer{{http.StatusOK, searchRecordBody}}}
	reader := newGenerationReader(t, server, savedGenerationTestKey)

	costs := reader.ReadGenerationCosts(context.Background(), oneHelperCall, testWaitLimit).Costs

	expected := []types.ReportedCost{{Model: "qwen/qwen4-35b-a3b", InputTokens: 3000, OutputTokens: 200, CacheReadTokens: 1000, WebSearchRequests: 1, CostUSD: 0.0073}}
	if !reflect.DeepEqual(costs, expected) {
		t.Errorf("expected %+v, got %+v", expected, costs)
	}
	request := server.requestsSoFar()[0]
	if request.URL.Path != "/v1/generation" || request.URL.Query().Get("id") != "gen-1" || request.Header.Get("Authorization") != "Bearer "+generationTestKey {
		t.Errorf("unexpected request %s with header %q", request.URL, request.Header.Get("Authorization"))
	}
	if strings.Contains(request.URL.String(), generationTestKey) {
		t.Error("the key must not be in the address")
	}
}

// V02: records appear some seconds after the call, so the reader asks again.
func TestReadGenerationCostsWaitsForALateRecord(t *testing.T) {
	server := &generationServer{answers: []generationAnswer{{http.StatusNotFound, `{}`}, {http.StatusBadGateway, ``}, {http.StatusOK, searchRecordBody}}}
	reader := newGenerationReader(t, server, savedGenerationTestKey)

	costs := reader.ReadGenerationCosts(context.Background(), oneHelperCall, testWaitLimit).Costs

	if len(costs) != 1 || len(server.requestsSoFar()) != 3 {
		t.Errorf("expected one cost after 3 requests, got %+v after %d", costs, len(server.requestsSoFar()))
	}
}

// V02: without a usable record there is no cost, and never an error: the caller keeps its estimate.
func TestReadGenerationCostsWithoutAUsableRecordReturnsNothing(t *testing.T) {
	noKey := func() (string, error) { return "", errors.New("no key") }
	testCases := []struct {
		name             string
		answer           generationAnswer
		apiKey           types.OpenRouterAPIKeySource
		calls            []types.HelperCall
		expectedRequests int // -1: more than one
	}{
		{name: "the record never appears", answer: generationAnswer{http.StatusNotFound, `{}`}, calls: oneHelperCall, expectedRequests: -1},
		{name: "the key is refused", answer: generationAnswer{http.StatusUnauthorized, `{}`}, calls: oneHelperCall, expectedRequests: 1},
		{name: "a redirect is not followed", answer: generationAnswer{http.StatusFound, ``}, calls: oneHelperCall, expectedRequests: 1},
		{name: "not JSON", answer: generationAnswer{http.StatusOK, `odd`}, calls: oneHelperCall, expectedRequests: 1},
		{name: "a record without a cost", answer: generationAnswer{http.StatusOK, `{"data":{"id":"gen-1"}}`}, calls: oneHelperCall, expectedRequests: 1},
		{name: "a call with the user's own provider key", answer: generationAnswer{http.StatusOK, `{"data":{"total_cost":0.1,"is_byok":true}}`}, calls: oneHelperCall, expectedRequests: 1},
		{name: "negative tokens", answer: generationAnswer{http.StatusOK, `{"data":{"total_cost":0.1,"native_tokens_prompt":1,"native_tokens_cached":2}}`}, calls: oneHelperCall, expectedRequests: 1},
		{name: "no key", answer: generationAnswer{http.StatusOK, searchRecordBody}, apiKey: noKey, calls: oneHelperCall},
		{name: "no helper calls", answer: generationAnswer{http.StatusOK, searchRecordBody}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			server := &generationServer{answers: []generationAnswer{testCase.answer}}
			apiKey := testCase.apiKey
			if apiKey == nil {
				apiKey = savedGenerationTestKey
			}

			startedAt := time.Now()

			lookup := newGenerationReader(t, server, apiKey).ReadGenerationCosts(context.Background(), testCase.calls, testWaitLimit)

			if waited := time.Since(startedAt); waited > 3*time.Second {
				t.Errorf("expected at most the wait limit of 300 ms, it took %s", waited)
			}
			if len(lookup.Costs) != 0 {
				t.Errorf("expected no cost, got %+v", lookup.Costs)
			}
			if lookup.RanOutOfTime != (testCase.expectedRequests == -1) {
				t.Errorf("only a record that never appears runs out of time, got %v", lookup.RanOutOfTime)
			}
			if requests := len(server.requestsSoFar()); requests != testCase.expectedRequests && (testCase.expectedRequests != -1 || requests < 2) {
				t.Errorf("expected %d requests, got %d", testCase.expectedRequests, requests)
			}
		})
	}
}

// V02: the wait ends as soon as the user stops Forge, and the costs found so far are kept.
func TestReadGenerationCostsStopsWaitingOnAnAbort(t *testing.T) {
	server := &generationServer{answers: []generationAnswer{{http.StatusOK, searchRecordBody}, {http.StatusNotFound, `{}`}}}
	testServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		answer := server.answers[min(server.keepRequest(request), 1)]
		writer.WriteHeader(answer.status)
		_, _ = writer.Write([]byte(answer.body))
	}))
	defer testServer.Close()
	reader := openrouteradapters.NewGenerationCostReader(testServer.URL, savedGenerationTestKey, time.Minute, time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond) // stands in for the user's Ctrl+C
	defer cancel()
	startedAt := time.Now()

	lookup := reader.ReadGenerationCosts(ctx, []types.HelperCall{oneHelperCall[0], {GenerationID: "gen-2", Model: "m"}, {GenerationID: "gen-3", Model: "m"}}, time.Minute)

	if waited := time.Since(startedAt); waited > 5*time.Second {
		t.Errorf("expected the wait to stop at once, it took %s", waited)
	}
	if len(lookup.Costs) != 1 || len(server.requestsSoFar()) != 3 {
		t.Errorf("expected the first cost and one request for every call, got %+v after %d requests", lookup.Costs, len(server.requestsSoFar()))
	}
	if lookup.RanOutOfTime {
		t.Error("a stop by the user is not a lookup that ran out of time")
	}
}

// D98 (4): the first call never gets a record. The others are asked for in the same round, so each still gets its cost.
func TestReadGenerationCostsAsksForEveryCallWhileOneIsMissing(t *testing.T) {
	testCases := []struct {
		name        string
		answerFirst func(writer http.ResponseWriter, request *http.Request)
	}{
		{name: "no record", answerFirst: func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(http.StatusNotFound) }},
		{name: "OpenRouter does not answer", answerFirst: func(_ http.ResponseWriter, request *http.Request) { <-request.Context().Done() }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Query().Get("id") == "gen-missing" {
					testCase.answerFirst(writer, request)
					return
				}
				_, _ = writer.Write([]byte(searchRecordBody))
			}))
			defer testServer.Close()
			reader := openrouteradapters.NewGenerationCostReader(testServer.URL, savedGenerationTestKey, 10*time.Millisecond, 100*time.Millisecond)
			calls := []types.HelperCall{{GenerationID: "gen-missing", Model: "m/lost"}, {GenerationID: "gen-2", Model: "m/two"}, {GenerationID: "gen-3", Model: "m/three"}}

			lookup := reader.ReadGenerationCosts(context.Background(), calls, 2*time.Second)

			if len(lookup.Costs) != 2 || lookup.Costs[0].Model != "m/two" || lookup.Costs[1].Model != "m/three" || !lookup.RanOutOfTime {
				t.Errorf("expected the costs of the second and third call, got %+v", lookup)
			}
		})
	}
}

// D98 (3): a short wait still asks more than once, although the pause between two questions is as long as the wait.
func TestReadGenerationCostsAsksTwiceInAShortWait(t *testing.T) {
	server := &generationServer{answers: []generationAnswer{{http.StatusNotFound, `{}`}, {http.StatusOK, searchRecordBody}}}
	testServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		answer := server.answers[min(server.keepRequest(request), 1)]
		writer.WriteHeader(answer.status)
		_, _ = writer.Write([]byte(answer.body))
	}))
	defer testServer.Close()
	reader := openrouteradapters.NewGenerationCostReader(testServer.URL, savedGenerationTestKey, time.Second, 10*time.Second)

	lookup := reader.ReadGenerationCosts(context.Background(), oneHelperCall, time.Second)

	if len(lookup.Costs) != 1 || lookup.RanOutOfTime {
		t.Errorf("expected the cost from the second question, got %+v", lookup)
	}
}

// breakGenerationAnswer sends the first half of a record and then closes the connection.
func breakGenerationAnswer(writer http.ResponseWriter, _ *http.Request) {
	_, _ = writer.Write([]byte(searchRecordBody[:len(searchRecordBody)/2]))
	_ = http.NewResponseController(writer).Flush()
	panic(http.ErrAbortHandler)
}

// stallGenerationAnswer sends the first half of a record and then nothing more.
func stallGenerationAnswer(writer http.ResponseWriter, request *http.Request) {
	_, _ = writer.Write([]byte(searchRecordBody[:len(searchRecordBody)/2]))
	_ = http.NewResponseController(writer).Flush()
	<-request.Context().Done()
}

// D103 (F03 and the limit of one request): the first answer does not come, or only a part of it. One request may use half
// of the wait at most, although the reader allows 10 seconds for it, so the second question still gets the cost.
func TestReadGenerationCostsAsksAgainAfterAnAnswerThatDidNotCome(t *testing.T) {
	testCases := []struct {
		name        string
		answerFirst http.HandlerFunc
	}{
		{name: "no answer", answerFirst: func(_ http.ResponseWriter, request *http.Request) { <-request.Context().Done() }},
		{name: "the answer stops in the middle", answerFirst: stallGenerationAnswer},
		{name: "the connection breaks in the middle", answerFirst: breakGenerationAnswer},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			server := &generationServer{}
			testServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if server.keepRequest(request) == 0 {
					testCase.answerFirst(writer, request)
					return
				}
				_, _ = writer.Write([]byte(searchRecordBody))
			}))
			defer testServer.Close()
			reader := openrouteradapters.NewGenerationCostReader(testServer.URL, savedGenerationTestKey, 10*time.Millisecond, 10*time.Second)

			lookup := reader.ReadGenerationCosts(context.Background(), oneHelperCall, 2*time.Second)

			if len(lookup.Costs) != 1 || lookup.RanOutOfTime || len(server.requestsSoFar()) != 2 {
				t.Errorf("expected the cost from the second question, got %+v after %d requests", lookup, len(server.requestsSoFar()))
			}
		})
	}
}
