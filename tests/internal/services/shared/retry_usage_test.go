package shared_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// The usage of the first attempt and of the attempt after it, and what both together must show (013 CB-3, SR-4).
var (
	firstAttemptUsage  = types.Usage{Model: "m", InputTokens: 12000, OutputTokens: 1000, CostUSD: 0.40}
	secondAttemptUsage = types.Usage{Model: "m", InputTokens: 1000, OutputTokens: 500, CostUSD: 0.10}
)

const (
	bothAttemptsInputTokens  = 13000
	bothAttemptsOutputTokens = 1500
	bothAttemptsCostUSD      = 0.50
)

// requireUsageOfBothAttempts fails the test when the tokens or the cost of one attempt are missing.
func requireUsageOfBothAttempts(t *testing.T, usage types.Usage) {
	t.Helper()
	if usage.InputTokens != bothAttemptsInputTokens || usage.OutputTokens != bothAttemptsOutputTokens || usage.CostUSD != bothAttemptsCostUSD {
		t.Errorf("expected the usage of both attempts, got %d in, %d out, $%.2f", usage.InputTokens, usage.OutputTokens, usage.CostUSD)
	}
}

// requireOneModelCallWithBothAttempts fails the test unless there is one model_call event with both attempts in it.
func requireOneModelCallWithBothAttempts(t *testing.T, sink *testutil.RecordingEventSink) {
	t.Helper()
	calls := []types.ModelCallData{}
	for _, event := range sink.Events {
		if event.Type != eventadapters.EventTypeModelCall {
			continue
		}
		var call types.ModelCallData
		if err := json.Unmarshal(event.Data, &call); err != nil {
			t.Fatalf("model_call event cannot be read: %v", err)
		}
		calls = append(calls, call)
	}
	if len(calls) != 1 || calls[0].InputTokens != bothAttemptsInputTokens || calls[0].OutputTokens != bothAttemptsOutputTokens {
		t.Errorf("expected one model_call event with both attempts, got %+v", calls)
	}
}

// timeLimitedCore reaches the time limit on its first run and reports its usage. Its second run ends with secondError.
type timeLimitedCore struct {
	runs        int
	requests    []types.AgentRunRequest
	secondError error
}

func (core *timeLimitedCore) Run(ctx context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
	core.runs++
	core.requests = append(core.requests, request)
	if core.runs == 1 {
		<-ctx.Done()
		return types.AgentRunResult{StopReason: coreadapters.StopReasonAborted, Usage: firstAttemptUsage}, ctx.Err()
	}
	return types.AgentRunResult{StopReason: coreadapters.StopReasonCompleted, FinalText: "short answer", Usage: secondAttemptUsage}, core.secondError
}

func (core *timeLimitedCore) Fork(context.Context, string) (string, error) { return "", nil }

// 013 CB-3: a call that reached the time limit was paid for, also when the smaller try after it fails.
func TestRunModelCallAddsTheUsageOfTheAttemptThatReachedTheTimeLimit(t *testing.T) {
	for _, secondError := range []error{nil, sharederrors.NewErrCoreUpstream("503 overloaded"), context.Canceled} {
		core := &timeLimitedCore{secondError: secondError}
		sink := &testutil.RecordingEventSink{}
		ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 10*time.Millisecond)

		result, err := shared.RunModelCall(ctx, core, types.AgentRunRequest{RunID: "run-1", Model: "m"}, types.ModelRoleFixLoop,
			shared.ThinkingTaskSmallFunction, sink, testutil.FixedClock(), nil, testutil.DiscardLogger())

		if !errors.Is(err, secondError) {
			t.Fatalf("expected %v, got %v", secondError, err)
		}
		requireUsageOfBothAttempts(t, result.Usage)
		requireOneModelCallWithBothAttempts(t, sink)
	}
}

// 013 CB-3: the smaller try after the time limit may use only the tokens the first attempt left.
func TestRunModelCallRetryGetsOnlyTheTokensThatAreLeft(t *testing.T) {
	testCases := []struct {
		name                 string
		tokenBudget          int
		expectedTokenBudgets []int
	}{
		{name: "some tokens are left", tokenBudget: 20000, expectedTokenBudgets: []int{20000, 7000}},
		{name: "no token is left", tokenBudget: 13000, expectedTokenBudgets: []int{13000}},
		{name: "a call without a token budget", tokenBudget: 0, expectedTokenBudgets: []int{0, 0}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			core := &timeLimitedCore{}
			ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 10*time.Millisecond)

			result, err := shared.RunModelCall(ctx, core, types.AgentRunRequest{RunID: "run-1", Model: "m", TokenBudget: testCase.tokenBudget},
				types.ModelRoleFixLoop, shared.ThinkingTaskSmallFunction, &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, testutil.DiscardLogger())

			tokenBudgets := []int{}
			for _, request := range core.requests {
				tokenBudgets = append(tokenBudgets, request.TokenBudget)
			}
			if !slices.Equal(tokenBudgets, testCase.expectedTokenBudgets) {
				t.Errorf("expected the token budgets %v, got %v", testCase.expectedTokenBudgets, tokenBudgets)
			}
			var limitError *sharederrors.ErrThinkingLimitReached
			stoppedAtTheLimit := errors.As(err, &limitError)
			noRetry := len(testCase.expectedTokenBudgets) == 1
			if stoppedAtTheLimit != noRetry || (noRetry && result.Usage.InputTokens != firstAttemptUsage.InputTokens) {
				t.Errorf("expected the limit error with the first usage only without a retry, got %v and %+v", err, result.Usage)
			}
		})
	}
}

// timeLimitedJudge reaches the time limit on its first call and reports its usage. Its second call ends with secondError.
type timeLimitedJudge struct {
	calls       int
	secondError error
}

func (judge *timeLimitedJudge) Judge(ctx context.Context, _ types.JudgeRequest) (types.JudgeResult, error) {
	judge.calls++
	if judge.calls == 1 {
		<-ctx.Done()
		return types.JudgeResult{Usage: firstAttemptUsage}, ctx.Err()
	}
	return types.JudgeResult{VerdictJSON: json.RawMessage(`{"score":2}`), Usage: secondAttemptUsage}, judge.secondError
}

// 013 CB-3: the judge keeps the usage of the attempt that reached the time limit too.
func TestThinkingFallbackJudgeAddsTheUsageOfTheAttemptThatReachedTheTimeLimit(t *testing.T) {
	for _, secondError := range []error{nil, sharederrors.NewErrCoreUpstream("503 overloaded"), context.Canceled} {
		sink := &testutil.RecordingEventSink{}
		judge := shared.NewThinkingFallbackJudge(&timeLimitedJudge{secondError: secondError}, "m", sink, testutil.FixedClock(),
			nil, testutil.DiscardLogger())
		ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 10*time.Millisecond)

		result, err := judge.Judge(ctx, types.JudgeRequest{RunID: "run-1", Role: types.ModelRoleQuoteVerifier, ThinkingLevel: "medium"})

		if !errors.Is(err, secondError) {
			t.Fatalf("expected %v, got %v", secondError, err)
		}
		requireUsageOfBothAttempts(t, result.Usage)
		requireOneModelCallWithBothAttempts(t, sink)
	}
}

// toolLimitedCore stops at its turn limit on the first run. Its last answer turn ends with lastError.
type toolLimitedCore struct {
	requests  []types.AgentRunRequest
	lastError error
}

func (core *toolLimitedCore) Run(_ context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	if len(core.requests) == 1 {
		return types.AgentRunResult{SessionID: "session-1", StopReason: coreadapters.StopReasonMaxTurns, Usage: firstAttemptUsage}, nil
	}
	return types.AgentRunResult{SessionID: "session-1", StopReason: coreadapters.StopReasonCompleted, FinalText: "last answer", Usage: secondAttemptUsage}, core.lastError
}

func (core *toolLimitedCore) Fork(context.Context, string) (string, error) { return "", nil }

// 013 SR-4: the last answer turn adds the usage of the main run to its own, also when it fails.
func TestLastAnswerTurnAddsTheUsageOfTheMainRun(t *testing.T) {
	for _, lastError := range []error{nil, sharederrors.NewErrCoreUpstream("402 insufficient credits")} {
		core := &toolLimitedCore{lastError: lastError}
		request := types.AgentRunRequest{RunID: "run-1", Model: "m", ToolBudget: shared.NewToolBudget(toolBudgetOptions())}

		result, err := shared.NewToolLimitCoreAdapter(core).Run(context.Background(), request, &lastTurnSink{})

		if !errors.Is(err, lastError) {
			t.Fatalf("expected %v, got %v", lastError, err)
		}
		requireUsageOfBothAttempts(t, result.Usage)
	}
}

// 013 SR-4: the last answer turn may use only the tokens the main run left.
func TestLastAnswerTurnGetsOnlyTheTokensThatAreLeft(t *testing.T) {
	testCases := []struct {
		name                string
		tokenBudget         int
		expectedRuns        int
		expectedBudgetOfEnd int
	}{
		{name: "some tokens are left", tokenBudget: 20000, expectedRuns: 2, expectedBudgetOfEnd: 7000},
		{name: "no token is left", tokenBudget: 13000, expectedRuns: 1, expectedBudgetOfEnd: 13000},
		{name: "a run without a token budget", tokenBudget: 0, expectedRuns: 2, expectedBudgetOfEnd: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			core := &toolLimitedCore{}
			request := types.AgentRunRequest{RunID: "run-1", Model: "m", TokenBudget: testCase.tokenBudget,
				ToolBudget: shared.NewToolBudget(toolBudgetOptions())}

			result, err := shared.NewToolLimitCoreAdapter(core).Run(context.Background(), request, &lastTurnSink{})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(core.requests) != testCase.expectedRuns {
				t.Fatalf("expected %d runs, got %d", testCase.expectedRuns, len(core.requests))
			}
			if budget := core.requests[len(core.requests)-1].TokenBudget; budget != testCase.expectedBudgetOfEnd {
				t.Errorf("expected a token budget of %d for the last run, got %d", testCase.expectedBudgetOfEnd, budget)
			}
			if testCase.expectedRuns == 1 && (result.StopReason != coreadapters.StopReasonMaxTurns || result.Usage.InputTokens != firstAttemptUsage.InputTokens) {
				t.Errorf("expected the main run's own result, got %+v", result)
			}
		})
	}
}

// scriptedAttempt is what one attempt of an attemptsCore returns. A slow attempt waits for the time limit first.
type scriptedAttempt struct {
	usage      types.Usage
	isSlow     bool
	structured string
	stopReason string // completed when blank
}

// attemptsCore answers its runs with the scripted attempts, in order.
type attemptsCore struct {
	attempts []scriptedAttempt
	requests []types.AgentRunRequest
}

func (core *attemptsCore) Run(ctx context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
	attempt := core.attempts[len(core.requests)]
	core.requests = append(core.requests, request)
	if attempt.isSlow {
		<-ctx.Done()
		return types.AgentRunResult{StopReason: coreadapters.StopReasonAborted, Usage: attempt.usage}, ctx.Err()
	}
	stopReason := attempt.stopReason
	if stopReason == "" {
		stopReason = coreadapters.StopReasonCompleted
	}
	return types.AgentRunResult{StopReason: stopReason, StructuredOutputJSON: json.RawMessage(attempt.structured), Usage: attempt.usage}, nil
}

func (core *attemptsCore) Fork(context.Context, string) (string, error) { return "", nil }

// tokenBudgets lists the token budget of every run.
func (core *attemptsCore) tokenBudgets() []int {
	budgets := []int{}
	for _, request := range core.requests {
		budgets = append(budgets, request.TokenBudget)
	}
	return budgets
}

// 013: tokens with a known price are not counted as tokens of unknown cost, whichever attempt had no price.
func TestRunModelCallCountsOnlyTheTokensWithoutAPriceAsUnknown(t *testing.T) {
	priced := types.Usage{Model: "m", InputTokens: 4000, OutputTokens: 1000, CostUSD: 0.05, CostSource: types.CostSourceOpenRouterCost}
	unpricedWithoutTokens := types.Usage{Model: "m", CostSource: types.CostSourceUnknown}
	unpricedWithTokens := types.Usage{Model: "m", InputTokens: 300, CostSource: types.CostSourceUnknown}
	testCases := []struct {
		name            string
		first           types.Usage
		second          types.Usage
		expectedUnknown int
	}{
		{name: "the first attempt has no price and no token", first: unpricedWithoutTokens, second: priced, expectedUnknown: 0},
		{name: "the retry has no price and no token", first: priced, second: unpricedWithoutTokens, expectedUnknown: 0},
		{name: "the first attempt has tokens without a price", first: unpricedWithTokens, second: priced, expectedUnknown: 300},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			core := &attemptsCore{attempts: []scriptedAttempt{{usage: testCase.first, isSlow: true}, {usage: testCase.second, structured: `{"ok":true}`}}}
			ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 10*time.Millisecond)

			result, err := shared.RunModelCall(ctx, core, types.AgentRunRequest{RunID: "run-1", Model: "m"}, types.ModelRoleFixLoop,
				shared.ThinkingTaskSmallFunction, &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, testutil.DiscardLogger())

			if err != nil {
				t.Fatalf("expected the retry to succeed, got %v", err)
			}
			if result.Usage.CostUSD != 0.05 || !shared.CostQualityOf(result.Usage).HasUnknownCost {
				t.Errorf("expected $0.05 plus an unknown part, got %+v", result.Usage)
			}
			if unknownTokens := shared.UnknownCostTokensOf(result.Usage); unknownTokens != testCase.expectedUnknown {
				t.Errorf("expected %d tokens of unknown cost, got %d", testCase.expectedUnknown, unknownTokens)
			}
		})
	}
}

// 013: the mark survives saving, and a usage saved without it by an older Forge still counts all its tokens.
func TestUnknownCostTokensOfASavedUsage(t *testing.T) {
	testCases := []struct {
		name           string
		saved          string
		expectedTokens int
	}{
		{name: "an older usage without the mark", saved: `{"input_tokens":4000,"output_tokens":1000,"cost_source":"unknown"}`, expectedTokens: 5000},
		{name: "an older usage with counted tokens", saved: `{"input_tokens":4000,"cost_source":"unknown","unknown_cost_tokens":70}`, expectedTokens: 70},
		{name: "a usage that knows it has none", saved: `{"input_tokens":4000,"cost_source":"unknown","unknown_cost_tokens_known":true}`, expectedTokens: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var usage types.Usage
			if err := json.Unmarshal([]byte(testCase.saved), &usage); err != nil {
				t.Fatalf("the saved usage cannot be read: %v", err)
			}
			if tokens := shared.UnknownCostTokensOf(usage); tokens != testCase.expectedTokens {
				t.Errorf("expected %d tokens of unknown cost, got %d", testCase.expectedTokens, tokens)
			}
		})
	}
}

// 013 PQ-3: a long JSON answer starts no other call, also when it came from the smaller try after the time limit.
func TestALongStructuredAnswerStartsNoOtherCall(t *testing.T) {
	longAnswer := longStructuredAnswer()
	slow := scriptedAttempt{usage: firstAttemptUsage, isSlow: true}
	long := scriptedAttempt{usage: secondAttemptUsage, structured: longAnswer}
	short := scriptedAttempt{usage: secondAttemptUsage, structured: `{"text":"short"}`}
	testCases := []struct {
		name            string
		attempts        []scriptedAttempt
		expectedBudgets []int
		expectedCostUSD float64
	}{
		{name: "the first call gives the long answer", attempts: []scriptedAttempt{long, short}, expectedBudgets: []int{20000}, expectedCostUSD: 0.10},
		{name: "the smaller try gives the long answer", attempts: []scriptedAttempt{slow, long, short}, expectedBudgets: []int{20000, 7000}, expectedCostUSD: bothAttemptsCostUSD},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			core := &attemptsCore{attempts: testCase.attempts}
			ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 10*time.Millisecond)

			result, err := shared.RunModelCall(ctx, core, types.AgentRunRequest{RunID: "run-1", Model: "m", TokenBudget: 20000},
				types.ModelRoleFixLoop, shared.ThinkingTaskSmallFunction, &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, testutil.DiscardLogger())

			requireNoError(t, err, "RunModelCall")
			if !slices.Equal(core.tokenBudgets(), testCase.expectedBudgets) {
				t.Errorf("expected the token budgets %v, got %v", testCase.expectedBudgets, core.tokenBudgets())
			}
			if result.StopReason != coreadapters.StopReasonCompleted || string(result.StructuredOutputJSON) != longAnswer {
				t.Errorf("expected the long answer whole, got %.30q", result.StructuredOutputJSON)
			}
			if result.Usage.CostUSD != testCase.expectedCostUSD {
				t.Errorf("expected the cost $%.2f, got $%.2f", testCase.expectedCostUSD, result.Usage.CostUSD)
			}
		})
	}
}

// 012 slice 30: a smaller try that only thinks until its output limit ends the call with the thinking limit error.
func TestRunModelCallReturnsThoughtTooLongOfTheSmallerTry(t *testing.T) {
	core := &attemptsCore{attempts: []scriptedAttempt{{usage: firstAttemptUsage, isSlow: true}, {usage: secondAttemptUsage, stopReason: coreadapters.StopReasonLength}}}
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 10*time.Millisecond)

	result, err := shared.RunModelCall(ctx, core, types.AgentRunRequest{RunID: "run-1", Model: "m"},
		types.ModelRoleFixLoop, shared.ThinkingTaskSmallFunction, &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, testutil.DiscardLogger())

	var limitError *sharederrors.ErrThinkingLimitReached
	if !errors.As(err, &limitError) || !limitError.ThoughtTooLong {
		t.Fatalf("expected the thought-too-long error, got %T %v", err, err)
	}
	requireUsageOfBothAttempts(t, result.Usage)
}
