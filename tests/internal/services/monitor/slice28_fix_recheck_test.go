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

// Round 2 code-review minor 6: a custom-tools-only profile keeps custom tools and a matching prompt.
func TestSlice28Round2ClaimRecheckCustomToolsOnlyProfileKeepsMatchingToolsAndPrompt(t *testing.T) {
	claim := claimRecheckTestDueClaim("C7", claimRecheckTestOldText)
	fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claim}, nil)
	fixture.profiles.allowedTools = []string{"read_page", "search_web"}
	if _, err := fixture.service().RecheckClaims(t.Context(), types.ClaimRecheckRequest{}); err != nil {
		t.Fatalf("recheck failed: %v", err)
	}
	request := fixture.core.requests[0]
	if len(request.AllowedTools) == 0 {
		t.Fatal("expected custom tools kept for a custom-tools-only profile")
	}
	if !strings.Contains(request.Prompt, "search_web") || !strings.Contains(request.Prompt, "read_page") || strings.Contains(request.Prompt, "WebSearch") {
		t.Errorf("expected prompt aligned with custom tools, got tools=%v prompt:\n%s", request.AllowedTools, request.Prompt)
	}
}
