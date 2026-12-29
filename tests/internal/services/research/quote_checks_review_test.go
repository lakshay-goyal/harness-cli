package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	research "harness_cli/internal/services/research"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// fastContains reports whether the list holds text.
func fastContains(list []string, text string) bool {
	for _, item := range list {
		if item == text {
			return true
		}
	}
	return false
}

// T4 (review F02, blocker B1): a failed batch call is counted once, retried one fact at a time, and later batches still run.
func TestSlice13FailedBatchCountsOnceAndLaterBatchesStillRun(t *testing.T) {
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		ids := fastBatchIDs(request)
		if ids != nil {
			if fastContains(ids, "C1") {
				return types.JudgeResult{}, errors.New("the batch judge call failed")
			}
			return fastBatchVerdict(ids, "supports"), nil
		}
		return fastSingleVerdict("supports"), nil
	}}
	rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claims := fastNumberedClaims(25)

	results, err := rig.service.VerifyClaims(context.Background(), claims)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, result := range results {
		if result.Status != researchmodels.ClaimStatusVerified {
			t.Errorf("expected every claim verified after the one-by-one fallback, got %s (%s)", result.Status, result.UncheckedReason)
		}
	}
	requests := judge.requestSnapshot()
	batchCalls := 0
	sawLaterBatch := false
	for _, request := range requests {
		ids := fastBatchIDs(request)
		if ids == nil {
			continue
		}
		batchCalls++
		if fastContains(ids, "C25") {
			sawLaterBatch = true
		}
	}
	if batchCalls < 3 || !sawLaterBatch {
		t.Errorf("expected the later batches to run after one failed batch, got batch calls %d (later batch seen %v)", batchCalls, sawLaterBatch)
	}
	lines := quoteVerifierLogLines(t, rig.logOutput)
	if failures := quoteVerifierCountLines(lines, "INFO", "claim_id", "error_code"); failures != 1 {
		t.Errorf("expected one judge failure log for the one failed batch call, got %d", failures)
	}
}

// T3 (blocker B1, review F07): one bad fact in a batch does not taint the other facts.
func TestSlice13BatchCallFailureRetriesEachFactAndIsolatesOneBadFact(t *testing.T) {
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		if fastBatchIDs(request) != nil {
			return types.JudgeResult{}, errors.New("the batch judge call failed")
		}
		if strings.Contains(string(request.MaterialsJSON), "Bad fact marker") {
			return types.JudgeResult{}, errors.New("this fact is unsupported by the judge")
		}
		return fastSingleVerdict("supports"), nil
	}}
	rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claims := []researchmodels.Claim{
		fastMustClaim("C1", "Good fact one about senders", fastPrimarySource(quoteVerifierGuideURL, quoteVerifierQuote)),
		fastMustClaim("C2", "Bad fact marker about senders", fastPrimarySource(quoteVerifierGuideURL, quoteVerifierQuote)),
		fastMustClaim("C3", "Good fact two about senders", fastPrimarySource(quoteVerifierGuideURL, quoteVerifierQuote)),
	}

	results, err := rig.service.VerifyClaims(context.Background(), claims)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	quoteVerifierRequireStatusesAndReasons(t, results, "verified,unverified,verified", ",judge_error,")
	if len(judge.requestSnapshot()) != 4 {
		t.Errorf("expected one failed batch and three single retries, got %d calls", len(judge.requestSnapshot()))
	}
}

// T5 (validator minor): unchecked results drop stale checked time and unchecked reason.
func TestSlice13TimeoutClearsStaleCheckedFieldsAndWarns(t *testing.T) {
	store := storage.NewMemoryFileStore()
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		<-make(chan struct{})
		return types.JudgeResult{}, nil
	}}
	rig := newFastQuoteRig(store, judge, types.QuoteVerifierSettings{CheckTimeout: 40 * time.Millisecond}, testutil.FixedClock())
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claim := fastNumberedClaims(1)[0]
	oldCheckedAt := testutil.FixedTime.Add(-time.Hour)
	claim.CheckedAt = &oldCheckedAt
	claim.UncheckedReason = researchmodels.ClaimUncheckedReasonJudgeError

	results, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{claim})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if results[0].Status != researchmodels.ClaimStatusUnverified {
		t.Fatalf("expected unverified, got %s", results[0].Status)
	}
	if results[0].CheckedAt != nil || results[0].UncheckedReason != "" {
		t.Errorf("expected stale CheckedAt and UncheckedReason cleared, got %v and %q", results[0].CheckedAt, results[0].UncheckedReason)
	}
}

// slowFailWriteStore waits past the check limit, then fails the claims write.
type slowFailWriteStore struct {
	*storage.MemoryFileStore
	delay time.Duration
}

func (store *slowFailWriteStore) WriteFile(relativePath string, data []byte) error {
	if relativePath == researchrepositories.ResearchClaimsFile {
		time.Sleep(store.delay)
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// T5 (review F04): a save failure near the time limit is still returned, not swallowed as a timeout.
func TestSlice13SaveFailureAtTheTimeLimitIsNotSwallowed(t *testing.T) {
	store := &slowFailWriteStore{MemoryFileStore: storage.NewMemoryFileStore(), delay: 40 * time.Millisecond}
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		return fastSingleVerdict("supports"), nil
	}}
	rig := newFastQuoteRig(store, judge, types.QuoteVerifierSettings{CheckTimeout: 10 * time.Millisecond}, testutil.FixedClock())
	page := "Senders prefer plain text messages today"
	rig.fetcher.addPage(quoteVerifierGuideURL, page)
	claim := fastClaim("C1", "Senders prefer plain text", "advice", researchmodels.ClaimLevelShould,
		quoteVerifierSource(quoteVerifierGuideURL, "Senders prefer plain text"))

	_, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{claim})

	var savingError *researcherrors.ErrSavingResearch
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingResearch, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T2/F05: far-apart quote parts still match on one page, and the excerpt sent to the judge stays bounded.
func TestSlice13FarApartQuotePartsKeepTheExcerptBounded(t *testing.T) {
	page := "alpha beta " + strings.Repeat("filler words between the parts ", 2000) + " omega psi"
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		if ids := fastBatchIDs(request); ids != nil {
			return fastBatchVerdict(ids, "supports"), nil
		}
		return fastSingleVerdict("supports"), nil
	}}
	rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
	rig.fetcher.addPage(quoteVerifierGuideURL, page)
	claim := fastMustClaim("C1", "Alpha beta and omega psi apply", fastPrimarySource(quoteVerifierGuideURL, "alpha beta ... omega psi"))

	results, err := rig.service.VerifyClaims(context.Background(), []researchmodels.Claim{claim})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if results[0].Status != researchmodels.ClaimStatusVerified {
		t.Fatalf("expected the far-apart parts to match and verify, got %s", results[0].Status)
	}
	requests := judge.requestSnapshot()
	if len(requests) != 1 {
		t.Fatalf("expected one judge call, got %d", len(requests))
	}
	materials := quoteVerifierDecodeMaterials(t, requests[0].MaterialsJSON)
	if len(materials.PageExcerpt) > 4000 {
		t.Errorf("expected a bounded excerpt, got %d characters", len(materials.PageExcerpt))
	}
	if !strings.Contains(materials.PageExcerpt, "alpha beta") || !strings.Contains(materials.PageExcerpt, "omega psi") {
		t.Errorf("expected the excerpt to show both parts, got %q", materials.PageExcerpt)
	}
}

// T6 (review F03): judge progress pulses keep the event log alive while a judge call runs, with real non-stepping time.
func TestSlice13JudgeProgressPulsesDuringSlowJudgeCall(t *testing.T) {
	inner := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		time.Sleep(80 * time.Millisecond)
		if ids := fastBatchIDs(request); ids != nil {
			return fastBatchVerdict(ids, "supports"), nil
		}
		return fastSingleVerdict("supports"), nil
	}}
	store := storage.NewMemoryFileStore()
	clock := time.Now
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
		types.QuoteVerifierSettings{HelperModel: fixedHelperModel(quoteVerifierHelperModel), JudgePulseInterval: 10 * time.Millisecond},
		testutil.DiscardLogger(),
		clock,
	)
	fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claims := fastNumberedClaims(2)

	_, err := service.VerifyClaims(context.Background(), claims)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	events, err := eventRepository.ListEvents()
	if err != nil {
		t.Fatalf("expected a readable event log, got %v", err)
	}
	judgePulseCount := 0
	firstModelCallIndex := -1
	lastTime := time.Time{}
	seenTimes := map[int64]bool{}
	for index, event := range events {
		if event.Type == eventadapters.EventTypeModelCall && firstModelCallIndex < 0 {
			firstModelCallIndex = index
		}
		if event.Type == eventadapters.EventTypeProgress {
			var data types.ProgressData
			if err := json.Unmarshal(event.Data, &data); err == nil && data.Label == "quote judge" {
				judgePulseCount++
			}
		}
		if !lastTime.IsZero() && event.At.Sub(lastTime) > 15*time.Second {
			t.Errorf("expected no silence over 15 seconds, got gap %v", event.At.Sub(lastTime))
		}
		lastTime = event.At
		seenTimes[event.At.UnixNano()] = true
	}
	if judgePulseCount < 2 {
		t.Errorf("expected start and pulse progress events during the slow judge call, got %d", judgePulseCount)
	}
	if firstModelCallIndex < 0 {
		t.Fatal("expected a model_call event")
	}
	pulsesBeforeModelCall := 0
	for _, event := range events[:firstModelCallIndex] {
		if event.Type == eventadapters.EventTypeProgress {
			var data types.ProgressData
			if err := json.Unmarshal(event.Data, &data); err == nil && data.Label == "quote judge" {
				pulsesBeforeModelCall++
			}
		}
	}
	if pulsesBeforeModelCall == 0 {
		t.Error("expected at least one judge progress event before the model_call event")
	}
	if len(seenTimes) < 2 {
		t.Errorf("expected events at different times, got %d distinct times", len(seenTimes))
	}
}

// T5 (validator minor): a judge that ignores its context still ends at the limit and pulses progress while waiting.
func TestSlice13JudgeIgnoringContextEndsAtTheTimeLimit(t *testing.T) {
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		time.Sleep(600 * time.Millisecond)
		return fastSingleVerdict("supports"), nil
	}}
	rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{
		CheckTimeout: 50 * time.Millisecond, JudgePulseInterval: 10 * time.Millisecond,
	}, time.Now)
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claims := fastNumberedClaims(2)

	startedAt := time.Now()
	results, err := rig.service.VerifyClaims(context.Background(), claims)
	elapsed := time.Since(startedAt)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if elapsed > 400*time.Millisecond {
		t.Errorf("expected the limit to end a judge that ignores its context in under 400ms, took %v", elapsed)
	}
	for _, result := range results {
		if result.Status != researchmodels.ClaimStatusUnverified {
			t.Errorf("expected unverified, got %s", result.Status)
		}
	}
	events := rig.events.snapshot()
	pulses := 0
	for _, event := range events {
		if event.Type != eventadapters.EventTypeProgress {
			continue
		}
		var data types.ProgressData
		if err := json.Unmarshal(event.Data, &data); err == nil && data.Label == "quote judge" {
			pulses++
		}
	}
	if pulses < 2 {
		t.Errorf("expected judge progress pulses while waiting, got %d", pulses)
	}
}

// T5: the exported default limit is three minutes and the default pulse interval is under 15 seconds.
func TestSlice13DefaultLimitsAreDocumented(t *testing.T) {
	if research.DefaultQuoteCheckTimeout != 3*time.Minute {
		t.Errorf("expected the default check timeout to be 3 minutes, got %v", research.DefaultQuoteCheckTimeout)
	}
	if research.DefaultQuoteJudgePulseInterval >= 15*time.Second || research.DefaultQuoteJudgePulseInterval <= 0 {
		t.Errorf("expected the default judge pulse interval to be under 15 seconds, got %v", research.DefaultQuoteJudgePulseInterval)
	}
}

// T4 (review F02): a failed batch followed by a later batch keeps the later batch running.
func TestSlice13FailedBatchFollowedByLaterBatchKeepsRunning(t *testing.T) {
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		ids := fastBatchIDs(request)
		if ids != nil && fastContains(ids, "C1") {
			return types.JudgeResult{}, errors.New("judge batch failed")
		}
		if ids != nil {
			return fastBatchVerdict(ids, "supports"), nil
		}
		return fastSingleVerdict("supports"), nil
	}}
	rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claims := fastNumberedClaims(12)

	results, err := rig.service.VerifyClaims(context.Background(), claims)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, result := range results {
		if result.Status != researchmodels.ClaimStatusVerified {
			t.Errorf("expected verified, got %s", result.Status)
		}
	}
	sawSecondBatch := false
	for _, request := range judge.requestSnapshot() {
		if ids := fastBatchIDs(request); fastContains(ids, "C12") {
			sawSecondBatch = true
		}
	}
	if !sawSecondBatch {
		t.Error("expected the second batch to be judged after the first batch failed")
	}
}

// T3 (review F02): claims skipped after the judge stop are not logged as malformed judge answers.
func TestSlice13StoppedJudgeDoesNotLogSkippedItemsAsMalformed(t *testing.T) {
	judge := &fastJudge{answer: func(ctx context.Context, request types.JudgeRequest, callIndex int) (types.JudgeResult, error) {
		return types.JudgeResult{VerdictJSON: []byte("{}"), ModelFamily: "codex"}, nil
	}}
	rig := newFastQuoteRig(storage.NewMemoryFileStore(), judge, types.QuoteVerifierSettings{}, testutil.FixedClock())
	rig.fetcher.addPage(quoteVerifierGuideURL, quoteVerifierPageText)
	claims := fastNumberedClaims(10)

	results, err := rig.service.VerifyClaims(context.Background(), claims)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, result := range results {
		if result.Status != researchmodels.ClaimStatusUnverified || result.UncheckedReason != researchmodels.ClaimUncheckedReasonJudgeError {
			t.Errorf("expected unverified with judge_error, got %s/%q", result.Status, result.UncheckedReason)
		}
	}
	lines := quoteVerifierLogLines(t, rig.logOutput)
	malformed := quoteVerifierCountLines(lines, "INFO", "claim_id", "error_code")
	if malformed != 3 {
		t.Errorf("expected exactly 3 failed-call log lines (one batch and two retries), got %d", malformed)
	}
	for _, line := range lines {
		if line["msg"] == "quote judge failed" && line["error_code"] == "judge_verdict_malformed" && line["claim_id"] == "C4" {
			t.Error("expected a skipped claim C4 never to be logged as a malformed judge answer")
		}
	}
}
