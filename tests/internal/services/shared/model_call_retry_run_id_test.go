package shared_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// retryRunIDPattern is the run id rule of the core adapter and the sidecar hosts.
var retryRunIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// retryRunIDAlreadyRunning is the error the core returns when the host refuses a run id it is still winding down.
const retryRunIDAlreadyRunning = "the sidecar call agent.run failed with code -32602: invalid params: run_id is already running"

// retryRunIDHostCore acts like the sidecar host: a run Forge stopped at the time limit is still winding down on the
// host, so a new agent.run with the same run id is refused with "run_id is already running".
type retryRunIDHostCore struct {
	requests    []types.AgentRunRequest
	windingDown map[string]bool
	answers     []types.AgentRunResult
}

func newRetryRunIDHostCore(answers ...types.AgentRunResult) *retryRunIDHostCore {
	return &retryRunIDHostCore{windingDown: map[string]bool{}, answers: answers}
}

func (core *retryRunIDHostCore) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	emitRetryRunEvent(sink, coreadapters.EventRunIDOf(request), eventadapters.EventTypeRunStarted)
	if core.windingDown[request.RunID] {
		return types.AgentRunResult{StopReason: coreadapters.StopReasonError}, errors.New(retryRunIDAlreadyRunning)
	}
	callIndex := len(core.requests) - 1
	if callIndex < len(core.answers) {
		return core.answers[callIndex], nil
	}
	if callIndex == 0 {
		<-ctx.Done()
		core.windingDown[request.RunID] = true
		return types.AgentRunResult{StopReason: coreadapters.StopReasonAborted}, ctx.Err()
	}
	emitRetryRunEvent(sink, coreadapters.EventRunIDOf(request), eventadapters.EventTypeRunFinished)
	return types.AgentRunResult{StopReason: coreadapters.StopReasonCompleted, SessionID: "sess-retry", Usage: types.Usage{Model: request.Model}}, nil
}

// emitRetryRunEvent sends one core event the way the real core does: under the request's event run id.
func emitRetryRunEvent(sink types.EventSink, eventRunID string, eventType string) {
	if sink != nil {
		_ = sink.Emit(types.Event{RunID: eventRunID, Type: eventType, Data: []byte("{}")})
	}
}

func (core *retryRunIDHostCore) Fork(context.Context, string) (string, error) { return "", nil }

// requireDistinctValidRunIDs fails the test when two requests share a run id or a run id breaks the core's rule.
func requireDistinctValidRunIDs(t *testing.T, runIDs []string) {
	t.Helper()
	seen := map[string]bool{}
	for _, runID := range runIDs {
		if seen[runID] {
			t.Errorf("run id %q was sent twice; every retry needs its own run id (all: %q)", runID, runIDs)
		}
		seen[runID] = true
		if !retryRunIDPattern.MatchString(runID) {
			t.Errorf("run id %q does not match the run id rule %s", runID, retryRunIDPattern)
		}
	}
}

// coreRunIDsOf lists the run id of every core request, in order.
func coreRunIDsOf(requests []types.AgentRunRequest) []string {
	runIDs := []string{}
	for _, request := range requests {
		runIDs = append(runIDs, request.RunID)
	}
	return runIDs
}

// modelCallRunIDsOf lists the run id of every model_call event.
func modelCallRunIDsOf(sink *testutil.RecordingEventSink) []string {
	runIDs := []string{}
	for _, event := range sink.Events {
		if event.Type == eventadapters.EventTypeModelCall {
			runIDs = append(runIDs, event.RunID)
		}
	}
	return runIDs
}

// The time-limit retry is a new host run, so it must not reuse the run id the host is still winding down.
func TestRunModelCallTimeLimitRetryRunsUnderItsOwnRunID(t *testing.T) {
	core := newRetryRunIDHostCore()
	sink := &testutil.RecordingEventSink{}
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 20*time.Millisecond)
	request := types.AgentRunRequest{RunID: "intake-complexity-facts-1", Model: "m", ThinkingLevel: "off", Prompt: "facts"}

	_, err := shared.RunModelCall(ctx, core, request, types.ModelRoleInterviewer, shared.ThinkingTaskPlanDesign, sink,
		testutil.FixedClock(), nil, testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the smaller retry to run under a new run id and succeed, got %v", err)
	}
	if len(core.requests) != 2 {
		t.Fatalf("expected the time-limited call and one smaller retry, got %d calls", len(core.requests))
	}
	requireDistinctValidRunIDs(t, coreRunIDsOf(core.requests))
	if core.requests[1].RunID != "intake-complexity-facts-1-retry-smaller" {
		t.Errorf("retry run id = %q, want the original id plus -retry-smaller", core.requests[1].RunID)
	}
	if got := modelCallRunIDsOf(sink); len(got) != 1 || got[0] != request.RunID {
		t.Errorf("model_call events keyed by %q, want one event keyed by the original run id %q", got, request.RunID)
	}
}

// The off->low retry and its smaller time-limit retry each run under a run id of their own.
func TestRunModelCallOffRefusalAndTimeLimitRetriesUseDistinctRunIDs(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	core := &slice27BlockingByLevelCore{blockLow: true}
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 15*time.Millisecond)
	request := types.AgentRunRequest{RunID: "run-off", Model: "m", ThinkingLevel: "off", Prompt: "go"}

	_, _ = shared.RunModelCall(ctx, core, request, types.ModelRoleInterviewer, shared.ThinkingTaskPlanDesign,
		&testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService, testutil.DiscardLogger())

	want := []string{"run-off", "run-off-retry-low", "run-off-retry-low-retry-smaller"}
	if got := coreRunIDsOf(core.requests); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("run ids = %q, want %q", got, want)
	}
	requireDistinctValidRunIDs(t, coreRunIDsOf(core.requests))
}

// The answer-size retry of a too-long structured answer is a new run with its own run id.
func TestRunModelCallAnswerSizeRetryRunsUnderItsOwnRunID(t *testing.T) {
	long := `{"text":"` + strings.Repeat("x", 7000) + `"}`
	core := newRetryRunIDHostCore(
		types.AgentRunResult{StructuredOutputJSON: []byte(long), StopReason: coreadapters.StopReasonCompleted},
		types.AgentRunResult{StructuredOutputJSON: []byte(`{"text":"short"}`), StopReason: coreadapters.StopReasonCompleted},
	)

	_, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-json", Model: "m", Prompt: "write JSON"},
		"build", "", &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("RunModelCall: %v", err)
	}
	if len(core.requests) != 2 {
		t.Fatalf("expected one answer-size retry, got %d calls", len(core.requests))
	}
	requireDistinctValidRunIDs(t, coreRunIDsOf(core.requests))
}

// Judge retries (smaller task after a time limit, and off->low) also run under run ids of their own.
func TestThinkingFallbackJudgeRetriesUseDistinctRunIDs(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 15*time.Millisecond)
	timeLimitJudge := &slice27BlockingJudge{}
	refusingJudge := &slice27BlockingLowJudge{}

	_, err := shared.NewThinkingFallbackJudge(timeLimitJudge, "m", &testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService,
		testutil.DiscardLogger()).Judge(ctx, types.JudgeRequest{RunID: "run-judge", Model: "m", ThinkingLevel: "low"})
	_, _ = shared.NewThinkingFallbackJudge(refusingJudge, "m", &testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService,
		testutil.DiscardLogger()).Judge(ctx, types.JudgeRequest{RunID: "run-judge-off", Model: "m", ThinkingLevel: "off"})

	if err != nil {
		t.Fatalf("expected the smaller judge retry to succeed, got %v", err)
	}
	if len(timeLimitJudge.requests) != 2 || timeLimitJudge.requests[1].RunID != "run-judge-retry-smaller" {
		t.Errorf("judge time-limit retry requests = %+v, want a second call under run-judge-retry-smaller", timeLimitJudge.requests)
	}
	refusedRunIDs := []string{}
	for _, request := range refusingJudge.requests {
		refusedRunIDs = append(refusedRunIDs, request.RunID)
	}
	want := []string{"run-judge-off", "run-judge-off-retry-low", "run-judge-off-retry-low-retry-smaller"}
	if strings.Join(refusedRunIDs, ",") != strings.Join(want, ",") {
		t.Errorf("judge run ids = %q, want %q", refusedRunIDs, want)
	}
}

// RetryRunIdentifier adds the suffix, keeps the result within the 100-character run id rule, and keeps blank blank.
func TestRetryRunIdentifierStaysWithinTheRunIDRule(t *testing.T) {
	longRunID := "a" + strings.Repeat("b", 99)
	testCases := []struct {
		name   string
		runID  string
		suffix string
		want   string
	}{
		{name: "short id gets the suffix", runID: "run-1", suffix: "-retry-smaller", want: "run-1-retry-smaller"},
		{name: "longest id is cut so the suffix fits", runID: longRunID, suffix: "-retry-low", want: shared.RetryRunIdentifier(longRunID, "-retry-low")},
		{name: "blank id stays blank", runID: "", suffix: "-retry-low", want: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := shared.RetryRunIdentifier(testCase.runID, testCase.suffix)

			if got != testCase.want {
				t.Errorf("RetryRunIdentifier(%q, %q) = %q, want %q", testCase.runID, testCase.suffix, got, testCase.want)
			}
			if len(testCase.runID) == 100 && (len(got) != 100 || !strings.HasSuffix(got, testCase.suffix) || !strings.HasPrefix(got, testCase.runID[:50])) {
				t.Errorf("long id retry = %q, want 100 characters keeping the start of the id and the whole suffix", got)
			}
			if got != "" && !retryRunIDPattern.MatchString(got) {
				t.Errorf("retry run id %q (%d chars) breaks the run id rule", got, len(got))
			}
		})
	}
}

// Readers list core events by the run id they started with, so a retry's events stay under that id.
func TestRunModelCallRetryEventsAreSavedUnderTheOriginalRunID(t *testing.T) {
	core := newRetryRunIDHostCore()
	sink := &testutil.RecordingEventSink{}
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 20*time.Millisecond)
	request := types.AgentRunRequest{RunID: "research-facet-1", Model: "m", ThinkingLevel: "off", Prompt: "facts"}

	_, err := shared.RunModelCall(ctx, core, request, types.ModelRoleInterviewer, shared.ThinkingTaskPlanDesign, sink,
		testutil.FixedClock(), nil, testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("RunModelCall: %v", err)
	}
	startedUnderOriginal, finishedUnderOriginal := 0, 0
	for _, event := range sink.Events {
		if event.RunID != request.RunID {
			continue
		}
		if event.Type == eventadapters.EventTypeRunStarted {
			startedUnderOriginal++
		}
		if event.Type == eventadapters.EventTypeRunFinished {
			finishedUnderOriginal++
		}
	}
	if startedUnderOriginal != 2 || finishedUnderOriginal != 1 {
		t.Errorf("under %q: run_started=%d (want 2: first try and retry), run_finished=%d (want 1: the retry); events=%+v",
			request.RunID, startedUnderOriginal, finishedUnderOriginal, sink.Events)
	}
	for _, event := range sink.Events {
		if strings.Contains(event.RunID, "-retry-") {
			t.Errorf("event %s saved under the retry run id %q", event.Type, event.RunID)
		}
	}
	if core.requests[1].EventRunID != request.RunID {
		t.Errorf("retry EventRunID = %q, want %q", core.requests[1].EventRunID, request.RunID)
	}
}

// Chained retries (off->low, then smaller) keep the first run id as their event run id.
func TestChainedRetriesKeepTheFirstEventRunID(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	core := &slice27BlockingByLevelCore{blockLow: true}
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 15*time.Millisecond)

	_, _ = shared.RunModelCall(ctx, core, types.AgentRunRequest{RunID: "run-off", Model: "m", ThinkingLevel: "off", Prompt: "go"},
		types.ModelRoleInterviewer, shared.ThinkingTaskPlanDesign, &testutil.RecordingEventSink{}, testutil.FixedClock(),
		phaseService, testutil.DiscardLogger())

	if len(core.requests) != 3 {
		t.Fatalf("expected three calls, got %d", len(core.requests))
	}
	for index, request := range core.requests[1:] {
		if request.EventRunID != "run-off" {
			t.Errorf("retry %d EventRunID = %q, want run-off", index+1, request.EventRunID)
		}
	}
}

// Judge retries carry the first run id as their event run id too.
func TestJudgeRetriesKeepTheFirstEventRunID(t *testing.T) {
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 15*time.Millisecond)
	timeLimitJudge := &slice27BlockingJudge{}
	phaseService, _ := newSharedTestPhaseService(t)

	_, _ = shared.NewThinkingFallbackJudge(timeLimitJudge, "m", &testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService,
		testutil.DiscardLogger()).Judge(ctx, types.JudgeRequest{RunID: "run-judge", Model: "m", ThinkingLevel: "low"})

	if len(timeLimitJudge.requests) != 2 || timeLimitJudge.requests[1].EventRunID != "run-judge" {
		t.Errorf("judge retry requests = %+v, want the retry's EventRunID to be run-judge", timeLimitJudge.requests)
	}
}

// Cutting a long id must not make two different retries share a run id, even when the same suffix is chained twice.
func TestRetryRunIdentifierGivesDistinctIDsForChainedRetriesOfALongID(t *testing.T) {
	longRunID := "a" + strings.Repeat("b", 99)
	const smaller = "-retry-smaller"
	const low = "-retry-low"

	smallerOnce := shared.RetryRunIdentifier(longRunID, smaller)
	smallerTwice := shared.RetryRunIdentifier(smallerOnce, smaller)
	lowThenSmaller := shared.RetryRunIdentifier(shared.RetryRunIdentifier(longRunID, low), smaller)
	lowOnly := shared.RetryRunIdentifier(longRunID, low)

	all := []string{longRunID, smallerOnce, smallerTwice, lowThenSmaller, lowOnly}
	requireDistinctValidRunIDs(t, all)
	if !strings.HasSuffix(smallerTwice, smaller) || !strings.HasSuffix(lowOnly, low) {
		t.Errorf("retry ids must keep their whole suffix: %q, %q", smallerTwice, lowOnly)
	}
	if shared.RetryRunIdentifier(longRunID, smaller) != smallerOnce {
		t.Errorf("the same retry must get the same id every time")
	}
}
