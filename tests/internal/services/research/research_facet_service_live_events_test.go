package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	research "harness_cli/internal/services/research"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
)

// T2: research events reach the shared sink while the worker still runs (feature 012, slice 2).

// blockingFacetCore lets some facets send one event and then wait, so a test can look at the sink while they wait.
type blockingFacetCore struct {
	blockedFacets map[string]bool
	release       chan struct{}
	mutex         sync.Mutex
	returned      map[string]bool
}

// Run sends one event of the facet, waits when the facet is blocked, then answers with one valid claim.
func (core *blockingFacetCore) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	facet := researchFacetFromPrompt(request.Prompt)
	if err := researchFacetEmitEvents(sink, request.RunID, facet, 1); err != nil {
		return types.AgentRunResult{}, err
	}
	if core.blockedFacets[facet] {
		select {
		case <-core.release:
		case <-ctx.Done():
			return types.AgentRunResult{}, ctx.Err()
		}
	}
	core.mutex.Lock()
	core.returned[facet] = true
	core.mutex.Unlock()
	return researchFacetResult(facet, facetFakeAnswer{structuredOutput: researchFacetValidOutput(facet, 1)}), nil
}

// Fork is never used by the research facet service.
func (core *blockingFacetCore) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", errors.New("the research facet service never forks a session")
}

// hasReturned says whether the facet's worker already finished.
func (core *blockingFacetCore) hasReturned(facet string) bool {
	core.mutex.Lock()
	defer core.mutex.Unlock()
	return core.returned[facet]
}

// facetsWithEvents returns the facets that have an event in the sink right now.
func facetsWithEvents(t *testing.T, sink *recordingFacetSink) map[string]bool {
	t.Helper()
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	facets := map[string]bool{}
	for _, event := range sink.events {
		facets[researchFacetEventFacet(t, event)] = true
	}
	return facets
}

// T2 (S08-030): the event of worker A is in the sink while worker A is still blocked. A test that only looks after
// RunFacets returned proves nothing, because the old code also delivered every event by then.
func TestRunFacetsSendsWorkerEventsToTheSinkWhileTheWorkersStillRun(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	core := &blockingFacetCore{
		blockedFacets: map[string]bool{researchmodels.ClaimFacetBestPractice: true, researchmodels.ClaimFacetPlatform: true},
		release:       make(chan struct{}),
		returned:      map[string]bool{},
	}
	service := research.NewResearchFacetService(types.ResearchFacetDependencies{
		PhaseService: fixture.phase, IntentService: fixture.intentService, ProfileService: fixture.profiles, CoreAdapter: core,
		EventSink:               fixture.sink,
		ResearchRepository:      researchrepositories.NewResearchRepository(fixture.fileStore),
		FacetProgressRepository: researchrepositories.NewFacetProgressRepository(fixture.fileStore),
	}, fixture.settings, fixture.logger, fixture.clock)
	var releaseOnce sync.Once
	releaseWorkers := func() { releaseOnce.Do(func() { close(core.release) }) }
	defer releaseWorkers()
	finished := make(chan error, 1)
	go func() {
		_, err := service.RunFacets(context.Background(), researchFacetSignedIntent())
		finished <- err
	}()

	deadline := time.Now().Add(2 * time.Second)
	seen := map[string]bool{}
	for time.Now().Before(deadline) {
		seen = facetsWithEvents(t, fixture.sink)
		if seen[researchmodels.ClaimFacetBestPractice] && seen[researchmodels.ClaimFacetPlatform] {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if !seen[researchmodels.ClaimFacetBestPractice] || !seen[researchmodels.ClaimFacetPlatform] {
		t.Fatalf("expected the events of both blocked workers in the sink before they end, got %v", seen)
	}
	if core.hasReturned(researchmodels.ClaimFacetBestPractice) || core.hasReturned(researchmodels.ClaimFacetPlatform) {
		t.Fatal("the workers were meant to be blocked while the events were looked at")
	}
	releaseWorkers()
	select {
	case err := <-finished:
		if err != nil {
			t.Errorf("expected no error after the release, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunFacets did not return after the release")
	}
}

// T2 (S08-014): the buffer and its cap are gone: a worker that sends 2500 events has all 2500 in the sink,
// in its own order, and no "facet events dropped" warning is logged.
func TestRunFacetsKeepsEveryWorkerEventAndLogsNoDroppedWarning(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fixture.core.answers[researchmodels.ClaimFacetLegal] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(researchmodels.ClaimFacetLegal, 1), eventCount: 2500}

	_, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	legalTexts := []string{}
	for _, event := range fixture.sink.events {
		if researchFacetEventFacet(t, event) == researchmodels.ClaimFacetLegal {
			var data types.AssistantTextData
			if err := json.Unmarshal(event.Data, &data); err != nil {
				t.Fatalf("event data is not assistant text: %s", event.Data)
			}
			legalTexts = append(legalTexts, data.Text)
		}
	}
	if len(legalTexts) != 2500 {
		t.Fatalf("expected all 2500 events of legal in the sink, got %d", len(legalTexts))
	}
	if legalTexts[0] != "legal event 1" || legalTexts[2499] != "legal event 2500" {
		t.Errorf("expected the events of one worker in the order sent, got %q ... %q", legalTexts[0], legalTexts[2499])
	}
	if count := researchFacetCountLogLines(researchFacetLogLines(t, fixture.logBuffer), "WARN", "facet events dropped"); count != 0 {
		t.Errorf("expected no dropped-events warning, got %d", count)
	}
}

// D91 point 5: losing every progress event stops nothing: all claims are there, and the log has one warning, not six.
func TestRunFacetsSucceedsWithOneWarningWhenEveryProgressEventIsLost(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fixture.sink.progressError = sharederrors.NewErrSavingEvent(testutil.ErrDiskFull)

	claims, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected research to succeed without progress events, got %v", err)
	}
	if len(claims) != 12 {
		t.Errorf("expected the two claims of each of the six facets, got %d", len(claims))
	}
	lines := researchFacetLogLines(t, fixture.logBuffer)
	if count := researchFacetCountLogLines(lines, "WARN", "some research progress events could not be saved"); count != 1 {
		t.Errorf("expected exactly one warning about lost progress events, got %d", count)
	}
}

// S08-014: a lost event of a worker's agent still stops research: the sink error comes back unchanged and no claim is saved.
func TestRunFacetsReturnsASinkFailureUnchangedAndSavesNoClaims(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	sinkError := sharederrors.NewErrSavingEvent(testutil.ErrDiskFull)
	fixture.sink.failOnCall = 2
	fixture.sink.failError = sinkError
	for _, facet := range researchFacetTestOrder() {
		fixture.core.answers[facet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(facet, 1), eventCount: 2}
	}

	_, err := fixture.runFacets()

	if !errors.Is(err, sinkError) || err.Error() != sinkError.Error() {
		t.Fatalf("expected the sink error unchanged, got %v", err)
	}
	if researchFacetFileExists(t, fixture.memoryStore, researchFacetClaimsPath) {
		t.Error("expected no claims after a sink failure")
	}
}

// S08-014, D102: the claims that cost money are not lost with the event. facets.json says "staged" for every topic, so
// the next `forge research` goes on from there without a new run.
func TestRunFacetsKeepsEveryTopicStagedAfterASinkFailure(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fixture.sink.failOnCall = 2
	fixture.sink.failError = sharederrors.NewErrSavingEvent(testutil.ErrDiskFull)
	for _, facet := range researchFacetTestOrder() {
		fixture.core.answers[facet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(facet, 1), eventCount: 2}
	}

	if _, err := fixture.runFacets(); err == nil {
		t.Fatal("expected the failed event write to stop research")
	}

	progress, err := researchFacetReadProgress(fixture.memoryStore)
	if err != nil {
		t.Fatalf("expected facets.json after the failure, got %v", err)
	}
	for _, facet := range researchFacetTestOrder() {
		researchFacetRequireStatus(t, progress, facet, researchmodels.FacetStatusStaged)
	}
}
