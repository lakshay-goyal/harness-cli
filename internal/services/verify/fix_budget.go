package verify

import (
	"fmt"

	"harness_cli/internal/models/verifymodels"
)

// Limits of one fix loop that are not settings (S62 §4.5, §4.6).
const (
	// FixInfraRetryLimit is how many infrastructure errors (verify or builder) the whole loop re-runs without using a try.
	FixInfraRetryLimit = 2
	// MinFixTokensPerTry is the fewest remaining tokens a new try needs.
	MinFixTokensPerTry = 1000
)

// FixBudget is the budget of one loop.
type FixBudget struct {
	MaxTries    int
	TokenBudget int
}

// FixBudgetUsage is what the loop has spent.
type FixBudgetUsage struct {
	TriesUsed   int
	TokensUsed  int
	InfraReruns int
}

// FixTryAllowed says whether another try may start; when not, it returns the stop reason.
// Tries are checked before tokens; infrastructure re-runs never count.
func FixTryAllowed(budget FixBudget, usage FixBudgetUsage) (allowed bool, stopReason string) {
	if usage.TriesUsed >= budget.MaxTries {
		return false, verifymodels.BlockedStopTriesExhausted
	}
	if fixRemainingTokens(budget, usage) < MinFixTokensPerTry {
		return false, verifymodels.BlockedStopTokenBudgetExhausted
	}
	return true, ""
}

// FixTokensForTry is the builder token budget for the next try: the smaller of the profile's budget and what
// remains. It is never negative. A profile budget of 0 or less means "no budget of its own" and gets what remains;
// S08 refuses such a profile at load, so this only keeps a builder from ever being sent a budget of 0.
func FixTokensForTry(budget FixBudget, usage FixBudgetUsage, profileBudget int) int {
	remainingTokens := fixRemainingTokens(budget, usage)
	if profileBudget > 0 && profileBudget < remainingTokens {
		return profileBudget
	}
	return remainingTokens
}

// FixBlockedReason is the blocked report's sentence for a stop reason, e.g. "3 of 3 tries used; node draft still fails L1".
func FixBlockedReason(stopReason string, budget FixBudget, usage FixBudgetUsage, target FixTarget, notFixableReason string) string {
	switch stopReason {
	case verifymodels.BlockedStopTriesExhausted:
		return fmt.Sprintf("%d of %d tries used; node %s still fails %s", usage.TriesUsed, budget.MaxTries, target.NodeID, target.Layer)
	case verifymodels.BlockedStopTokenBudgetExhausted:
		return fmt.Sprintf("%d of %d tokens used; node %s still fails %s", usage.TokensUsed, budget.TokenBudget, target.NodeID, target.Layer)
	case verifymodels.BlockedStopRepeatedFix:
		return fmt.Sprintf("the builder repeated an earlier body for node %s", target.NodeID)
	}
	return notFixableReason
}

// fixRemainingTokens is the token budget minus the tokens used, never below 0 (a builder may overspend).
func fixRemainingTokens(budget FixBudget, usage FixBudgetUsage) int {
	remainingTokens := budget.TokenBudget - usage.TokensUsed
	if remainingTokens < 0 {
		return 0
	}
	return remainingTokens
}
