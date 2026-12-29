package research_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	research "harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

type cacheSecretRedactor struct{}

func (cacheSecretRedactor) RedactText(text string) string {
	return shared.RedactText(text, shared.NewSecretScanner())
}

// T5 (S08: secrets never in cache): a secret on a fetched page is removed before the page text is cached.
func TestPageCacheNeverStoresASecret(t *testing.T) {
	store := storage.NewMemoryFileStore()
	rig := newQuoteVerifierRig(store)
	secret := "sk-ant-api03-" + strings.Repeat("a1B2", 10)
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText+"\nkey "+secret)
	rig.service = research.NewQuoteVerifierService(
		researchrepositories.NewResearchRepository(store),
		researchrepositories.NewPageCacheRepository(store),
		rig.fetcher,
		webadapters.NewTextExtractor(nil),
		rig.judge,
		nil,
		types.QuoteVerifierSettings{HelperModel: fixedHelperModel(quoteVerifierHelperModel), Redactor: cacheSecretRedactor{}},
		slog.New(slog.NewTextHandler(rig.logOutput, nil)),
		testutil.FixedClock(),
	)
	claim := quoteVerifierClaim("C1", "Bulk senders must support one-click unsubscribe", quoteVerifierSource(quoteVerifierGuideURL, quoteVerifierQuote))
	if _, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{claim}); err != nil {
		t.Fatalf("VerifyClaims: %v", err)
	}
	cacheFiles, err := store.ListFiles("cache/pages")
	if err != nil || len(cacheFiles) == 0 {
		t.Fatalf("expected cached page files, got %v (%v)", cacheFiles, err)
	}
	for _, path := range cacheFiles {
		data, _ := store.ReadFile(path)
		if strings.Contains(string(data), secret) {
			t.Errorf("cache file %s holds the secret", path)
		}
	}
}
