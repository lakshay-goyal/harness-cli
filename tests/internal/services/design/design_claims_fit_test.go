package design_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/shared"
)

// longResearchClaim is one claim of about 160 tokens, the size deep research saves.
func longResearchClaim(id string, level string, status string) researchmodels.Claim {
	return researchmodels.Claim{ID: id, Facet: researchmodels.ClaimFacetPlatform, Level: level, Status: status,
		Fact: strings.Repeat("fact words ", 12), Meaning: strings.Repeat("meaning ", 10), Confidence: researchmodels.ClaimConfidenceLow,
		Sources: []researchmodels.ClaimSource{{URL: "https://docs.example.com/some/long/page", Quote: strings.Repeat("quoted text ", 15), Retrieved: "2026-12-01"}}}
}

// 013 PQ-3: long research answers can give more claims than the design prompt holds. The architect then gets the most
// important claims that fit, not none of them.
func TestDesignPromptKeepsTheMostImportantClaimsThatFit(t *testing.T) {
	harness := newDesignTestHarness(t)
	claims := []researchmodels.Claim{longResearchClaim("C500", researchmodels.ClaimLevelMust, researchmodels.ClaimStatusRejected)}
	for number := 200; number < 300; number++ {
		claims = append(claims, longResearchClaim(fmt.Sprintf("C%d", number), researchmodels.ClaimLevelInfo, ""))
	}
	claims = append(claims, longResearchClaim("C400", researchmodels.ClaimLevelShould, ""), longResearchClaim("C300", researchmodels.ClaimLevelMust, ""))
	requireNoError(t, researchrepositories.NewResearchRepository(harness.memoryStore).AppendClaims(claims), "AppendClaims")

	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	requireNoError(t, err, "ProposeVariants")

	prompt := harness.coreAdapter.requests[1].Prompt
	if tokens := shared.EstimatePromptTokens(prompt); tokens > shared.PromptTokenLimitDesign {
		t.Errorf("expected at most %d tokens, got %d", shared.PromptTokenLimitDesign, tokens)
	}
	for _, claimID := range []string{"C300", "C400", "C200"} {
		if !strings.Contains(prompt, `"id":"`+claimID+`"`) {
			t.Errorf("expected claim %s in the prompt", claimID)
		}
	}
	for _, claimID := range []string{"C299", "C500"} {
		if strings.Contains(prompt, `"id":"`+claimID+`"`) {
			t.Errorf("expected claim %s to be left out", claimID)
		}
	}
	if logText := harness.logBuffer.String(); !strings.Contains(logText, "some research claims do not fit") {
		t.Errorf("expected a log line about the claims left out, got %s", logText)
	}
}

// 013 PQ-3: the lint rules are needed less than any claim. When the prompt fits without them, no claim is left out.
func TestDesignPromptDropsTheLintRulesBeforeAnyClaim(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintRules = slices.Repeat(harness.lintRules, 300)
	claims := []researchmodels.Claim{}
	for number := 200; number < 270; number++ {
		claims = append(claims, longResearchClaim(fmt.Sprintf("C%d", number), researchmodels.ClaimLevelMust, ""))
	}
	requireNoError(t, researchrepositories.NewResearchRepository(harness.memoryStore).AppendClaims(claims), "AppendClaims")

	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	requireNoError(t, err, "ProposeVariants")

	prompt := harness.coreAdapter.requests[1].Prompt
	for _, claim := range claims {
		if !strings.Contains(prompt, `"id":"`+claim.ID+`"`) {
			t.Errorf("expected claim %s in the prompt", claim.ID)
		}
	}
	if strings.Contains(prompt, `<data name="lint_rules">`) {
		t.Error("expected the lint rules to be dropped")
	}
	logText := harness.logBuffer.String()
	if !strings.Contains(logText, `"block":"lint_rules"`) || strings.Contains(logText, "some research claims do not fit") {
		t.Errorf("expected only the lint rules to be logged as dropped, got %s", logText)
	}
}

// 013 PQ-3: claims that fit are all sent, in the order research saved them.
func TestDesignPromptKeepsTheOrderOfClaimsThatFit(t *testing.T) {
	harness := newDesignTestHarness(t)
	claims := []researchmodels.Claim{longResearchClaim("C200", researchmodels.ClaimLevelInfo, ""), longResearchClaim("C300", researchmodels.ClaimLevelMust, "")}
	requireNoError(t, researchrepositories.NewResearchRepository(harness.memoryStore).AppendClaims(claims), "AppendClaims")

	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	requireNoError(t, err, "ProposeVariants")

	prompt := harness.coreAdapter.requests[1].Prompt
	infoClaim, mustClaim := strings.Index(prompt, `"id":"C200"`), strings.Index(prompt, `"id":"C300"`)
	if infoClaim < 0 || mustClaim < infoClaim {
		t.Errorf("expected C200 before C300, got positions %d and %d", infoClaim, mustClaim)
	}
}
