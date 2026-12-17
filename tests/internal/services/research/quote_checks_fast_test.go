package research_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	research "harness_cli/internal/services/research"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// fastQuoteEventSink records every event from the quote verifier from any worker.
type fastQuoteEventSink struct {
	mutex  sync.Mutex
	events []types.Event
}

func (sink *fastQuoteEventSink) Emit(event types.Event) error {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	sink.events = append(sink.events, event)
	return nil
}

func (sink *fastQuoteEventSink) snapshot() []types.Event {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	return append([]types.Event{}, sink.events...)
}

// fastQuoteRig is a real quote verifier with a fake fetcher, a scripted judge, a recording sink and a log buffer.
type fastQuoteRig struct {
	fileStore types.FileStore
	fetcher   *quoteVerifierFakeFetcher
	judge     types.JudgeAdapter
	events    *fastQuoteEventSink
	logOutput *bytes.Buffer
	service   types.QuoteVerifierService
}

func newFastQuoteRig(fileStore types.FileStore, judge types.JudgeAdapter, settings types.QuoteVerifierSettings, clock func() time.Time) *fastQuoteRig {
	rig := &fastQuoteRig{
		fileStore: fileStore,
		fetcher:   newQuoteVerifierFakeFetcher(),
		judge:     judge,
		events:    &fastQuoteEventSink{},
		logOutput: &bytes.Buffer{},
	}
	if settings.HelperModel == "" {
		settings.HelperModel = quoteVerifierHelperModel
	}
	logger := slog.New(slog.NewJSONHandler(rig.logOutput, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rig.service = research.NewQuoteVerifierService(
		researchrepositories.NewResearchRepository(fileStore),
		researchrepositories.NewPageCacheRepository(fileStore),
		rig.fetcher,
		webadapters.NewTextExtractor(nil),
		judge,
		rig.events,
		settings,
		logger,
		clock,
	)
	return rig
}

// fastSingleVerdict is a valid one-fact verdict.
func fastSingleVerdict(verdict string) types.JudgeResult {
	return types.JudgeResult{VerdictJSON: json.RawMessage(`{"verdict":"` + verdict + `","reason":"checked"}`), ModelFamily: "codex"}
}

// fastBatchVerdict builds a valid batch verdict.
func fastBatchVerdict(ids []string, verdict string) types.JudgeResult {
	type item struct {
		ID      string `json:"id"`
		Verdict string `json:"verdict"`
		Reason  string `json:"reason"`
	}
	items := []item{}
	for _, id := range ids {
		items = append(items, item{ID: id, Verdict: verdict, Reason: "checked"})
	}
	data, _ := json.Marshal(map[string]any{"verdicts": items})
	return types.JudgeResult{VerdictJSON: data, ModelFamily: "codex"}
}

// fastBatchIDs reads the fact ids of a batch request, or nil for a one-fact request.
func fastBatchIDs(request types.JudgeRequest) []string {
	var materials struct {
		Facts []struct {
			ID string `json:"id"`
		} `json:"facts"`
	}
	if err := json.Unmarshal(request.MaterialsJSON, &materials); err != nil || len(materials.Facts) == 0 {
		return nil
	}
	ids := []string{}
	for _, fact := range materials.Facts {
		ids = append(ids, fact.ID)
	}
	return ids
}

// fastClaim builds one claim with a fact and meaning.
func fastClaim(identifier string, fact string, meaning string, level string, sources ...researchmodels.ClaimSource) researchmodels.Claim {
	return researchmodels.Claim{
		ID: identifier, Facet: researchmodels.ClaimFacetBestPractice, Fact: fact, Meaning: meaning,
		Level: level, Sources: sources, Confidence: researchmodels.ClaimConfidenceLow, AppliesTo: []string{"draft"},
	}
}

// fastMustClaim builds one must claim whose fact is not a number.
func fastMustClaim(identifier string, fact string, sources ...researchmodels.ClaimSource) researchmodels.Claim {
	return fastClaim(identifier, fact, "advice for this project", researchmodels.ClaimLevelMust, sources...)
}

// fastPrimarySource builds one primary https source.
func fastPrimarySource(pageURL string, quote string) researchmodels.ClaimSource {
	source := quoteVerifierSource(pageURL, quote)
	source.Primary = true
	return source
}

// fastNumberedClaims returns count must claims with different facts, all citing the same page and quote.
func fastNumberedClaims(count int) []researchmodels.Claim {
	claims := []researchmodels.Claim{}
	for number := 1; number <= count; number++ {
		claims = append(claims, fastMustClaim(fmt.Sprintf("C%d", number),
			fmt.Sprintf("Requirement number %d applies to every sender", number),
			fastPrimarySource(quoteVerifierGuideURL, quoteVerifierQuote)))
	}
	return claims
}

// T1: only fact is checked; meaning is advice and never enters the judge.
func TestSlice13FactIsCheckedAndMeaningIsIgnored(t *testing.T) {
	judge := &quoteVerifierRecordingJudge{answers: []quoteVerifierJudgeAnswer{{verdictJSON: quoteVerifierSupportsVerdict}}}
	rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claim := fastMustClaim("C1", "Bulk senders must support one-click unsubscribe", fastPrimarySource(quoteVerifierGuideURL, quoteVerifierQuote))
	claim.Meaning = "For this project, send at most 50 emails per hour and use one-click links."

	results, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{claim})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(judge.requests) != 1 {
		t.Fatalf("expected one judge call, got %d", len(judge.requests))
	}
	materials := quoteVerifierDecodeMaterials(t, judge.requests[0].MaterialsJSON)
	if materials.Claim != claim.Fact {
		t.Errorf("expected only the fact in the judge materials, got %q", materials.Claim)
	}
	if strings.Contains(materials.Claim, "50 emails") || strings.Contains(materials.Claim, "one-click links") {
		t.Errorf("meaning must never reach the judge, got %q", materials.Claim)
	}
	if results[0].Status != researchmodels.ClaimStatusVerified {
		t.Errorf("expected verified, got %s", results[0].Status)
	}

	t.Run("a number in meaning does not trigger the judge", func(t *testing.T) {
		judge := &quoteVerifierRecordingJudge{}
		rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
		page := "Senders prefer plain text messages today"
		rig.fetcher.addPage(quoteVerifierGuideURL, page)
		claim := fastClaim("C1", "Senders prefer plain text", "Send 50 emails per hour", researchmodels.ClaimLevelShould,
			quoteVerifierSource(quoteVerifierGuideURL, "Senders prefer plain text"))

		results, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{claim})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(judge.requests) != 0 {
			t.Errorf("expected no judge call, got %d", len(judge.requests))
		}
		if results[0].Status != researchmodels.ClaimStatusQuoteChecked {
			t.Errorf("expected quote_checked, got %s", results[0].Status)
		}
	})
}

// T1: old claims.jsonl lines with "claim" still read as facts; the schema asks for fact and meaning.
func TestSlice13OldClaimLineMigratesToFactAndSchemaHasTwoFields(t *testing.T) {
	store := storage.NewMemoryFileStore()
	oldLine := `{"id":"C1","facet":"platform","claim":"Old fact text","level":"must","sources":[{"url":"https://example.com/a","quote":"Old fact text","retrieved":"2026-11-27"}],"corroboration":0,"confidence":"low","applies_to":["draft"],"schema_version":1}` + "\n"
	if err := store.WriteFile(researchrepositories.ResearchClaimsFile, []byte(oldLine)); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	claims, err := researchrepositories.NewResearchRepository(store).FindClaims()

	if err != nil {
		t.Fatalf("expected old line to load, got %v", err)
	}
	if len(claims) != 1 || claims[0].Fact != "Old fact text" || claims[0].Meaning != "" {
		t.Fatalf("expected old claim text as fact and empty meaning, got %+v", claims)
	}
	if claims[0].SchemaVersion != researchmodels.CurrentClaimSchemaVersion {
		t.Errorf("expected migrated version %d, got %d", researchmodels.CurrentClaimSchemaVersion, claims[0].SchemaVersion)
	}
	schema := string(assets.FacetClaimsSchemaJSON)
	for _, expected := range []string{`"fact"`, `"meaning"`} {
		if !strings.Contains(schema, expected) {
			t.Errorf("expected the facet schema to contain %s, got %s", expected, schema)
		}
	}
	for _, expected := range []string{"fact", "meaning"} {
		if !strings.Contains(schema, `"`+expected+`"`) {
			t.Errorf("expected the facet schema to contain %s", expected)
		}
	}
}

// T2: quote parts may be in any order, a missing part fails, short parts are exact, scores stay visible.
func TestSlice13FindQuoteAnyOrderShortPartsExactAndScoreKept(t *testing.T) {
	page := research.NormalizeForMatching("alpha beta gamma delta epsilon zeta eta theta")

	found, score, start, end := research.FindQuote(page, research.NormalizeForMatching("epsilon zeta ... alpha beta"))
	if !found || score != 1 {
		t.Fatalf("expected out-of-order parts to match exactly, got found=%v score=%v", found, score)
	}
	if matched := page[start:end]; matched != "alpha beta gamma delta epsilon zeta" {
		t.Errorf("expected the span from the first part to the last, got %q", matched)
	}

	if found, _, _, _ := research.FindQuote(page, research.NormalizeForMatching("epsilon zeta ... missing part here")); found {
		t.Error("expected a missing part to fail")
	}

	found, _, _, _ = research.FindQuote(research.NormalizeForMatching("alpha beta gamma delta"), research.NormalizeForMatching("alpha beta ... gamma delta"))
	if !found {
		t.Error("expected exact short parts to match")
	}
	found, _, _, _ = research.FindQuote(research.NormalizeForMatching("alpha beta gamma delta"), research.NormalizeForMatching("alpha bat ... gamma delta"))
	if found {
		t.Error("expected a part under four words to need an exact match")
	}

	weakPage := research.NormalizeForMatching(quoteMatchingPage)
	weakQuote := research.NormalizeForMatching("quick brown fox jumps over the lazy cat near the")
	found, score, _, _ = research.FindQuote(weakPage, weakQuote)
	if !found || score != 0.9 {
		t.Errorf("expected a weak fuzzy match with score 0.9, got found=%v score=%v", found, score)
	}

	t.Run("every part must be on the same page", func(t *testing.T) {
		pageOne := research.NormalizeForMatching("alpha beta gamma")
		pageTwo := research.NormalizeForMatching("delta epsilon zeta")
		quote := research.NormalizeForMatching("alpha beta ... delta epsilon")
		if found, _, _, _ := research.FindQuote(pageOne, quote); found {
			t.Error("expected a part missing from the first page to fail")
		}
		if found, _, _, _ := research.FindQuote(pageTwo, quote); found {
			t.Error("expected a part missing from the second page to fail")
		}
	})
}

// T3: the judge only runs for must facts and facts with numbers; other found quotes are quote_checked.
func TestSlice13JudgeOnlyMustAndNumericFactsAndQuoteCheckedIsWeaker(t *testing.T) {
	t.Run("not must and no number is quote_checked without the judge", func(t *testing.T) {
		judge := &quoteVerifierRecordingJudge{}
		rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
		page := "Senders prefer plain text messages today"
		rig.fetcher.addPage(quoteVerifierGuideURL, page)
		claim := fastClaim("C1", "Senders prefer plain text", "advice", researchmodels.ClaimLevelShould,
			quoteVerifierSource(quoteVerifierGuideURL, "Senders prefer plain text"))

		results, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{claim})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(judge.requests) != 0 {
			t.Errorf("expected no judge call, got %d", len(judge.requests))
		}
		if results[0].Status != researchmodels.ClaimStatusQuoteChecked {
			t.Errorf("expected quote_checked, got %s", results[0].Status)
		}
	})

	t.Run("a numeric non-must fact is judged", func(t *testing.T) {
		judge := &quoteVerifierRecordingJudge{answers: []quoteVerifierJudgeAnswer{{verdictJSON: quoteVerifierSupportsVerdict}}}
		rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
		page := "Senders may send 50 messages per hour"
		rig.fetcher.addPage(quoteVerifierGuideURL, page)
		claim := fastClaim("C1", "Senders may send 50 messages per hour", "advice", researchmodels.ClaimLevelShould,
			fastPrimarySource(quoteVerifierGuideURL, "Senders may send 50 messages per hour"))

		results, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{claim})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(judge.requests) != 1 || results[0].Status != researchmodels.ClaimStatusVerified {
			t.Errorf("expected one judge call and verified, got %d calls and %s", len(judge.requests), results[0].Status)
		}
	})

	t.Run("a must fact the judge refuses is never verified", func(t *testing.T) {
		judge := &quoteVerifierRecordingJudge{answers: []quoteVerifierJudgeAnswer{{verdictJSON: `{"verdict":"does_not_support","reason":"weaker"}`}}}
		rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
		rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
		claim := fastMustClaim("C1", "Bulk senders must support one-click unsubscribe", quoteVerifierSource(quoteVerifierGuideURL, quoteVerifierQuote))

		results, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{claim})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if results[0].Status != researchmodels.ClaimStatusUnverified {
			t.Errorf("expected unverified, got %s", results[0].Status)
		}
	})

	t.Run("quote_checked status table", func(t *testing.T) {
		quoteChecked := types.SourceCheck{URL: "https://a.com/page", Domain: "a.com", Outcome: research.SourceOutcomeQuoteChecked}
		status, confidence, corroboration := research.DecideClaimStatus(false, []types.SourceCheck{quoteChecked}, false)
		if status != researchmodels.ClaimStatusQuoteChecked || confidence != researchmodels.ClaimConfidenceLow || corroboration != 1 {
			t.Errorf("expected quote_checked/low/1, got %s/%s/%d", status, confidence, corroboration)
		}
		status, _, corroboration = research.DecideClaimStatus(true, []types.SourceCheck{quoteChecked}, false)
		if status == researchmodels.ClaimStatusVerified || status == researchmodels.ClaimStatusSingleSource || status == researchmodels.ClaimStatusQuoteChecked {
			t.Errorf("quote_checked must not satisfy a load-bearing claim, got %s with corroboration %d", status, corroboration)
		}
		unverified := types.SourceCheck{URL: "https://a.com/page", Domain: "a.com", Outcome: research.SourceOutcomeFetchFailed}
		status, _, _ = research.DecideClaimStatus(false, []types.SourceCheck{unverified}, false)
		if status == researchmodels.ClaimStatusVerified {
			t.Error("an unverified source must never verify a claim")
		}
	})
}

// fastJudge is a concurrent-safe scripted judge for batching and timeout tests.
type fastJudge struct {
	mutex     sync.Mutex
	requests  []types.JudgeRequest
	active    int
	maxActive int
	// answer returns the result for one request; callIndex is 1-based.
	answer func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error)
}

func (judge *fastJudge) Judge(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	judge.mutex.Lock()
	judge.requests = append(judge.requests, request)
	callIndex := len(judge.requests)
	judge.active++
	if judge.active > judge.maxActive {
		judge.maxActive = judge.active
	}
	judge.mutex.Unlock()

	defer func() {
		judge.mutex.Lock()
		judge.active--
		judge.mutex.Unlock()
	}()
	return judge.answer(ctx, request, callIndex)
}

func (judge *fastJudge) requestSnapshot() []types.JudgeRequest {
	judge.mutex.Lock()
	defer judge.mutex.Unlock()
	return append([]types.JudgeRequest{}, judge.requests...)
}

// fastSupportsJudge answers a batch with supports for every requested id and a single request with supports.
func fastSupportsJudge() *fastJudge {
	return &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		if ids := fastBatchIDs(request); ids != nil {
			return fastBatchVerdict(ids, "supports"), nil
		}
		return fastSingleVerdict("supports"), nil
	}}
}

// T4: batches of at most 10 facts, at most 3 concurrent calls, and missing/extra ids retried one by one.
func TestSlice13BatchJudgeSendsUpToTenFactsAndRunsAtMostThreeCalls(t *testing.T) {
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		time.Sleep(20 * time.Millisecond)
		if ids := fastBatchIDs(request); ids != nil {
			return fastBatchVerdict(ids, "supports"), nil
		}
		return fastSingleVerdict("supports"), nil
	}}
	rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claims := fastNumberedClaims(65)

	results, err := rig.service.VerifyClaims(context.Background(), claims)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(results) != len(claims) {
		t.Fatalf("expected %d results, got %d", len(claims), len(results))
	}
	for _, result := range results {
		if result.Status != researchmodels.ClaimStatusVerified {
			t.Errorf("expected every claim verified, got %s", result.Status)
		}
	}
	requests := judge.requestSnapshot()
	if len(requests) != 7 {
		t.Fatalf("expected 7 judge calls for 65 facts in batches of 10, got %d", len(requests))
	}
	for index, request := range requests[:6] {
		if ids := fastBatchIDs(request); len(ids) != 10 {
			t.Errorf("batch %d: expected 10 facts, got %d", index+1, len(ids))
		}
	}
	if ids := fastBatchIDs(requests[6]); len(ids) != 5 {
		t.Errorf("last batch: expected 5 facts, got %d", len(ids))
	}
	if judge.maxActive > 3 {
		t.Errorf("expected at most 3 judge calls at once, got %d", judge.maxActive)
	}
	if judge.maxActive < 2 {
		t.Errorf("expected batching to run calls concurrently, max was %d", judge.maxActive)
	}
}

func TestSlice13BatchMissingOrExtraIDsAreRefusedAndRetriedOneByOne(t *testing.T) {
	testCases := []struct {
		name      string
		breakFunc func(ids []string) types.JudgeResult
	}{
		{"missing id", func(ids []string) types.JudgeResult { return fastBatchVerdict(ids[:len(ids)-1], "supports") }},
		{"extra id", func(ids []string) types.JudgeResult {
			extra := append(append([]string{}, ids...), "C999")
			return fastBatchVerdict(extra, "supports")
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
				if ids := fastBatchIDs(request); ids != nil {
					return testCase.breakFunc(ids), nil
				}
				return fastSingleVerdict("supports"), nil
			}}
			rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
			rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
			claims := fastNumberedClaims(3)

			results, err := rig.service.VerifyClaims(context.Background(), claims)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			for _, result := range results {
				if result.Status != researchmodels.ClaimStatusVerified {
					t.Errorf("expected every retried claim verified, got %s", result.Status)
				}
			}
			requests := judge.requestSnapshot()
			if len(requests) != 1+len(claims) {
				t.Fatalf("expected one batch call and %d single retries, got %d calls", len(claims), len(requests))
			}
			for _, request := range requests[1:] {
				if ids := fastBatchIDs(request); ids != nil {
					t.Errorf("expected one-by-one retries in single format, got batch ids %v", ids)
				}
			}
		})
	}
}

// T4: after each batch the checked claims are saved, so a stop keeps everything already checked.
func TestSlice13SavesClaimsAfterEachBatchBeforeAStop(t *testing.T) {
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	seenSaved := make(chan struct{}, 1)
	store := storage.NewMemoryFileStore()
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		ids := fastBatchIDs(request)
		if len(ids) > 0 && ids[0] == "C1" {
			return fastBatchVerdict(ids, "supports"), nil
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			claims, err := researchrepositories.NewResearchRepository(store).FindClaims()
			if err == nil && len(claims) >= 10 {
				select {
				case seenSaved <- struct{}{}:
				default:
				}
				cancel()
				return types.JudgeResult{}, context.Canceled
			}
			time.Sleep(2 * time.Millisecond)
		}
		return types.JudgeResult{}, context.Canceled
	}}
	rig := newFastQuoteRig(store, judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claims := fastNumberedClaims(25)

	_, err := rig.service.VerifyClaims(cancelContext, claims)

	if err == nil || !strings.Contains(err.Error(), "cancel") {
		t.Fatalf("expected a cancellation error, got %v", err)
	}
	<-seenSaved
	saved := quoteVerifierSavedClaims(t, store)
	if len(saved) < 10 {
		t.Fatalf("expected the completed first batch saved, got %d claims", len(saved))
	}
	savedIDs := map[string]bool{}
	for _, claim := range saved {
		savedIDs[claim.ID] = true
	}
	if !savedIDs["C1"] {
		t.Error("expected the claims of the finished batch to be saved")
	}
	if savedIDs["C11"] {
		t.Error("expected claims of a stopped batch not to be saved")
	}
}

// T5: the 3-minute limit ends a hanging judge, keeps checked claims saved and tells the user how many are unverified.
func TestSlice13TimeLimitEndsHangingJudgeAndTellsHowManyUnverified(t *testing.T) {
	store := storage.NewMemoryFileStore()
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		ids := fastBatchIDs(request)
		if len(ids) > 0 && ids[0] == "C1" {
			return fastBatchVerdict(ids, "supports"), nil
		}
		<-ctx.Done()
		return types.JudgeResult{}, ctx.Err()
	}}
	rig := newFastQuoteRig(store, judge, types.QuoteVerifierSettings{CheckTimeout: 120 * time.Millisecond}, testutil.FixedClock())
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claims := fastNumberedClaims(25)

	results, err := rig.service.VerifyClaims(context.Background(), claims)

	if err != nil {
		t.Fatalf("expected a timed-out check to return nil error, got %v", err)
	}
	if len(results) != len(claims) {
		t.Fatalf("expected %d results, got %d", len(claims), len(results))
	}
	verified := 0
	unverified := 0
	for _, result := range results {
		switch result.Status {
		case researchmodels.ClaimStatusVerified:
			verified++
		case researchmodels.ClaimStatusUnverified:
			unverified++
		}
	}
	if verified == 0 || unverified == 0 {
		t.Fatalf("expected some checked claims and some unverified claims, got verified=%d unverified=%d", verified, unverified)
	}
	saved := quoteVerifierSavedClaims(t, store)
	if len(saved) != verified {
		t.Errorf("expected %d checked claims saved, got %d", verified, len(saved))
	}
	events := rig.events.snapshot()
	foundNotice := ""
	for _, event := range events {
		if event.Type != eventadapters.EventTypeAssistantText {
			continue
		}
		var data types.AssistantTextData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			continue
		}
		if data.Notice && strings.Contains(data.Text, "unverified") {
			foundNotice = data.Text
		}
	}
	if foundNotice == "" {
		t.Fatalf("expected a user notice about the unverified claims, got events %+v", events)
	}
	if !strings.Contains(foundNotice, fmt.Sprintf("%d", unverified)) {
		t.Errorf("expected the notice %q to name %d unverified claims", foundNotice, unverified)
	}
}

// T6: quote workers emit progress and the judge adapter keeps its model_call events, with distinct event times.
func TestSlice13QuoteWorkersEmitProgressAndJudgeEventsWithDifferentTimes(t *testing.T) {
	inner := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		time.Sleep(5 * time.Millisecond)
		if ids := fastBatchIDs(request); ids != nil {
			return fastBatchVerdict(ids, "supports"), nil
		}
		return fastSingleVerdict("supports"), nil
	}}
	store := storage.NewMemoryFileStore()
	stepClock := &fastStepClock{start: testutil.FixedTime, step: time.Second}
	clock := func() time.Time { return stepClock.next() }
	eventRepository := sharedrepositories.NewEventRepository(store)
	eventLog := shared.NewEventLogService(eventRepository, sharedrepositories.NewSessionRepository(store),
		&testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor(),
		sharedrepositories.NewEventTextRepository(store), testutil.DiscardLogger(), clock)
	judge := judgeadapters.NewEventEmittingJudgeAdapter(inner, eventadapters.ModelProviderScripted, eventLog, clock)
	fetcher := newQuoteVerifierFakeFetcher()
	service := research.NewQuoteVerifierService(
		researchrepositories.NewResearchRepository(store),
		researchrepositories.NewPageCacheRepository(store),
		fetcher,
		webadapters.NewTextExtractor(nil),
		judge,
		eventLog,
		types.QuoteVerifierSettings{HelperModel: quoteVerifierHelperModel},
		testutil.DiscardLogger(),
		clock,
	)
	fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claims := fastNumberedClaims(12)

	_, err := service.VerifyClaims(context.Background(), claims)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	events, err := eventRepository.ListEvents()
	if err != nil {
		t.Fatalf("expected a readable event log, got %v", err)
	}
	progressCount := 0
	modelCallCount := 0
	lastTime := time.Time{}
	seenTimes := map[int64]bool{}
	for _, event := range events {
		switch event.Type {
		case eventadapters.EventTypeProgress:
			progressCount++
		case eventadapters.EventTypeModelCall:
			modelCallCount++
		}
		if event.At.IsZero() {
			t.Errorf("expected every event to carry a time: %+v", event)
			continue
		}
		if !lastTime.IsZero() && event.At.Sub(lastTime) > 15*time.Second {
			t.Errorf("expected no silence over 15 seconds, got gap %v", event.At.Sub(lastTime))
		}
		lastTime = event.At
		seenTimes[event.At.UnixNano()] = true
	}
	if progressCount < len(claims) {
		t.Errorf("expected progress events for the quote checks, got %d", progressCount)
	}
	if modelCallCount != 2 {
		t.Errorf("expected both judge model_call events kept, got %d", modelCallCount)
	}
	if len(seenTimes) < 2 {
		t.Errorf("expected events at different times, got %d distinct times", len(seenTimes))
	}
	_ = assets.QuoteSupportRubric
}

// fastStepClock returns a different time on every read.
type fastStepClock struct {
	mutex sync.Mutex
	start time.Time
	step  time.Duration
	reads int
}

func (clock *fastStepClock) next() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.reads++
	return clock.start.Add(time.Duration(clock.reads-1) * clock.step)
}
