package verify_test

import (
	"testing"

	verify "harness_cli/internal/services/verify"
)

// T05 (R18; spec E15, edge case E07): another try may start while tries are left and at least 1000 tokens remain;
// tries are checked first. The builder's token budget is the smaller of the profile budget and what remains.
func TestFixTryAllowedStopsOnTriesAndTokens(t *testing.T) {
	triesCases := []struct {
		name               string
		budget             verify.FixBudget
		usage              verify.FixBudgetUsage
		expectedAllowed    bool
		expectedStopReason string
	}{
		{name: "first try", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{}, expectedAllowed: true},
		{name: "one try left", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 2, TokensUsed: 10000}, expectedAllowed: true},
		{name: "no tries left", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 3, TokensUsed: 16540}, expectedStopReason: "tries_exhausted"},
		{name: "zero tries", budget: verify.FixBudget{MaxTries: 0, TokenBudget: 200000}, usage: verify.FixBudgetUsage{}, expectedStopReason: "tries_exhausted"},
		{name: "exactly 1000 tokens left", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 1, TokensUsed: 199000}, expectedAllowed: true},
		{name: "999 tokens left", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 1, TokensUsed: 199001}, expectedStopReason: "token_budget_exhausted"},
		{name: "500 tokens left", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 1, TokensUsed: 199500}, expectedStopReason: "token_budget_exhausted"},
		{name: "infra reruns do not count", budget: verify.FixBudget{MaxTries: 1, TokenBudget: 200000}, usage: verify.FixBudgetUsage{InfraReruns: 2}, expectedAllowed: true},
		{name: "both spent reports tries", budget: verify.FixBudget{MaxTries: 2, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 2, TokensUsed: 199999}, expectedStopReason: "tries_exhausted"},
	}
	for _, testCase := range triesCases {
		t.Run(testCase.name, func(t *testing.T) {
			allowed, stopReason := verify.FixTryAllowed(testCase.budget, testCase.usage)

			if allowed != testCase.expectedAllowed || stopReason != testCase.expectedStopReason {
				t.Errorf("expected (%v, %q), got (%v, %q)", testCase.expectedAllowed, testCase.expectedStopReason, allowed, stopReason)
			}
		})
	}

	tokenCases := []struct {
		name          string
		budget        verify.FixBudget
		usage         verify.FixBudgetUsage
		profileBudget int
		expected      int
	}{
		{name: "remaining is smaller", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{}, profileBudget: 300000, expected: 200000},
		{name: "remaining after a try", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 1, TokensUsed: 150000}, profileBudget: 300000, expected: 50000},
		{name: "profile is smaller", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 1, TokensUsed: 5321}, profileBudget: 1500, expected: 1500},
		{name: "exactly 1000 left", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 1, TokensUsed: 199000}, profileBudget: 300000, expected: 1000},
		{name: "profile without a budget gets what remains", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 1, TokensUsed: 150000}, profileBudget: 0, expected: 50000},
		{name: "negative profile budget gets what remains", budget: verify.FixBudget{MaxTries: 3, TokenBudget: 200000}, usage: verify.FixBudgetUsage{TriesUsed: 1, TokensUsed: 150000}, profileBudget: -5, expected: 50000},
	}
	for _, testCase := range tokenCases {
		t.Run("tokens "+testCase.name, func(t *testing.T) {
			tokens := verify.FixTokensForTry(testCase.budget, testCase.usage, testCase.profileBudget)

			if tokens != testCase.expected {
				t.Errorf("expected %d tokens, got %d", testCase.expected, tokens)
			}
		})
	}
	if verify.MinFixTokensPerTry != 1000 || verify.FixInfraRetryLimit != 2 {
		t.Errorf("expected MinFixTokensPerTry 1000 and FixInfraRetryLimit 2, got %d and %d", verify.MinFixTokensPerTry, verify.FixInfraRetryLimit)
	}
}

// T40 (R10, R18; edge case E08): a builder that used more tokens than it was given leaves no negative budget:
// the next try is refused for tokens and its token budget is 0.
func TestFixBudgetNeverGoesNegativeWhenTheBuilderOverspends(t *testing.T) {
	budget := verify.FixBudget{MaxTries: 3, TokenBudget: 200000}
	usage := verify.FixBudgetUsage{TriesUsed: 1, TokensUsed: 250000}

	allowed, stopReason := verify.FixTryAllowed(budget, usage)
	tokens := verify.FixTokensForTry(budget, usage, 300000)
	reason := verify.FixBlockedReason(stopReason, budget, usage, verify.FixTarget{Layer: "L1", NodeID: "draft", NodeKind: "llm"}, "")

	if allowed || stopReason != "token_budget_exhausted" {
		t.Errorf("expected (false, token_budget_exhausted), got (%v, %q)", allowed, stopReason)
	}
	if tokens != 0 {
		t.Errorf("expected 0 tokens, never a negative budget, got %d", tokens)
	}
	if reason != "250000 of 200000 tokens used; node draft still fails L1" {
		t.Errorf("unexpected reason %q", reason)
	}
}

// T06 (R19; §4.6): the report's sentence for each stop reason.
func TestFixBlockedReasonWritesOneSentencePerStopReason(t *testing.T) {
	budget := verify.FixBudget{MaxTries: 3, TokenBudget: 200000}
	draftTarget := verify.FixTarget{Layer: "L1", NodeID: "draft", NodeKind: "llm"}
	lintReason := "L0 lint failed; fix spec.yaml (forge design), the builder cannot"
	testCases := []struct {
		name             string
		stopReason       string
		usage            verify.FixBudgetUsage
		target           verify.FixTarget
		notFixableReason string
		expected         string
	}{
		{name: "tries", stopReason: "tries_exhausted", usage: verify.FixBudgetUsage{TriesUsed: 3, TokensUsed: 16540}, target: draftTarget, expected: "3 of 3 tries used; node draft still fails L1"},
		{name: "tokens", stopReason: "token_budget_exhausted", usage: verify.FixBudgetUsage{TriesUsed: 1, TokensUsed: 199500}, target: draftTarget, expected: "199500 of 200000 tokens used; node draft still fails L1"},
		{name: "tokens on L2", stopReason: "token_budget_exhausted", usage: verify.FixBudgetUsage{TriesUsed: 2, TokensUsed: 199999}, target: verify.FixTarget{Layer: "L2", NodeID: "guard", NodeKind: "check"}, expected: "199999 of 200000 tokens used; node guard still fails L2"},
		{name: "repeated", stopReason: "repeated_fix", usage: verify.FixBudgetUsage{TriesUsed: 2, TokensUsed: 9000}, target: draftTarget, expected: "the builder repeated an earlier body for node draft"},
		{name: "not fixable", stopReason: "not_fixable", usage: verify.FixBudgetUsage{}, target: verify.FixTarget{Layer: "L0"}, notFixableReason: lintReason, expected: lintReason},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			reason := verify.FixBlockedReason(testCase.stopReason, budget, testCase.usage, testCase.target, testCase.notFixableReason)

			if reason != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, reason)
			}
		})
	}
}
