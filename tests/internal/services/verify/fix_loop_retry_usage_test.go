package verify_test

import (
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/verify"
)

// 013 CB-3: a builder call that reached the time limit counts against the token budget too, so the fix loop stops at
// its budget and does not pass it by a whole run.
func TestRunFixLoopCountsTheTokensOfACallThatReachedTheTimeLimit(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
	)
	stoppedAtTheTimeLimit := fixLoopCoreAnswer{err: sharederrors.NewErrThinkingLimitReached("small_function", 90),
		inputTokens: 190000, outputTokens: 500}
	smallerTry := fixLoopDraftAnswer(t, "1")
	smallerTry.inputTokens = 8900
	smallerTry.outputTokens = 100
	fixture.queueBuilder(stoppedAtTheTimeLimit, smallerTry)

	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTokenBudgetExhausted)
	if outcome.TokensUsed != 199500 || outcome.TriesUsed != 1 {
		t.Errorf("expected one try with the 199500 tokens of both calls, got %d tries and %d tokens", outcome.TriesUsed, outcome.TokensUsed)
	}
}
