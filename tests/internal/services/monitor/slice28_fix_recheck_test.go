package monitor_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/types"
)

// Fix blocker 1: claim recheck uses the SDK WebSearch/WebFetch fallback, aligned with its prompt and no executor.
func TestSlice28FixClaimRecheckUsesSDKFallbackWithMatchingPrompt(t *testing.T) {
	claim := claimRecheckTestDueClaim("C7", claimRecheckTestOldText)
	fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claim}, nil)
	if _, err := fixture.service().RecheckClaims(t.Context(), types.ClaimRecheckRequest{}); err != nil {
		t.Fatalf("recheck failed: %v", err)
	}
	request := fixture.core.requests[0]
	if request.ToolExecutor != nil {
		t.Error("expected no custom ToolExecutor on the SDK fallback path")
	}
	if strings.Join(request.AllowedTools, ",") != "WebSearch,WebFetch" {
		t.Errorf("expected SDK WebSearch/WebFetch tools, got %v", request.AllowedTools)
	}
	if !strings.Contains(request.Prompt, "Use WebSearch to find sources and WebFetch to read them") || strings.Contains(request.Prompt, "search_web") {
		t.Errorf("expected prompt aligned with SDK tools, got:\n%s", request.Prompt)
	}
}
