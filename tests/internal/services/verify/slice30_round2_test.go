package verify_test

import (
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/verify"
)

// Round 2 minor: the fix loop allows agent-sdk as a TypeScript/node_body project, while other frameworks stay blocked.
func TestSlice30Round2FixLoopAllowsAgentSDK(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk"}
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", true),
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	if err != nil {
		t.Fatalf("expected agent-sdk fix loop to repair, got %v", err)
	}
	if outcome.Blocked != nil {
		t.Fatalf("agent-sdk must not be blocked as an unsupported framework: %+v", outcome.Blocked)
	}
	if len(fixture.coreAdapter.requests) != 1 {
		t.Errorf("expected one builder repair call, got %d", len(fixture.coreAdapter.requests))
	}
}
