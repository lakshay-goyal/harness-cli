package research_test

import (
	"context"
	"testing"

	"harness_cli/internal/models/researchmodels"
	research "harness_cli/internal/services/research"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T2/S04-049: with read_page Go copies the quote itself, so a copied quote is quote_checked without the old
// page fetch and FindQuote check; old pages still use the old-style check.
func TestSlice28CopiedQuoteIsQuoteCheckedWithoutOldStylePageCheck(t *testing.T) {
	judge := &quoteVerifierRecordingJudge{}
	rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
	copied := fastClaim("C1", "CrewAI returns used tokens in token_usage", "read advice", researchmodels.ClaimLevelShould,
		researchmodels.ClaimSource{URL: quoteVerifierGuideURL, Quote: "CrewAI returns used tokens in the result token_usage field",
			Retrieved: "2026-12-18", Primary: true, QuoteCopied: true})
	copied.Sources[0].QuoteCopied = true

	results, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{copied})

	if err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if len(rig.fetcher.fetchedURLs) != 0 {
		t.Errorf("expected no old-style page fetch for a copied quote, got %v", rig.fetcher.fetchedURLs)
	}
	if len(judge.requests) != 0 {
		t.Errorf("expected no judge for a non-load-bearing copied quote, got %d", len(judge.requests))
	}
	if results[0].Status != researchmodels.ClaimStatusQuoteChecked {
		t.Errorf("expected quote_checked, got %s", results[0].Status)
	}

	mustClaim := fastMustClaim("C2", "CrewAI returns used tokens in token_usage",
		researchmodels.ClaimSource{URL: quoteVerifierGuideURL, Quote: "CrewAI returns used tokens in the result token_usage field",
			Retrieved: "2026-12-18", Primary: true, QuoteCopied: true})
	mustClaim.Sources[0].QuoteCopied = true
	judge.answers = []quoteVerifierJudgeAnswer{{verdictJSON: quoteVerifierSupportsVerdict}}
	mustResults, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{mustClaim})
	if err != nil {
		t.Fatalf("verify must failed: %v", err)
	}
	if len(rig.fetcher.fetchedURLs) != 0 {
		t.Errorf("expected no old-style page fetch for a copied must quote, got %v", rig.fetcher.fetchedURLs)
	}
	if len(judge.requests) != 1 {
		t.Errorf("expected the judge for a must copied quote, got %d calls", len(judge.requests))
	}
	if mustResults[0].Status != researchmodels.ClaimStatusVerified {
		t.Errorf("expected verified from judge, got %s", mustResults[0].Status)
	}

	oldClaim := fastClaim("C3", "Old page fact", "read advice", researchmodels.ClaimLevelShould,
		quoteVerifierSource(quoteVerifierGuideURL, quoteVerifierQuote))
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	oldResults, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{oldClaim})
	if err != nil {
		t.Fatalf("verify old failed: %v", err)
	}
	if len(rig.fetcher.fetchedURLs) == 0 {
		t.Errorf("expected old-style claims to still fetch the page")
	}
	if oldResults[0].Status != researchmodels.ClaimStatusQuoteChecked {
		t.Errorf("expected old-style quote_checked, got %s", oldResults[0].Status)
	}
	_ = research.SourceOutcomeQuoteChecked
}
