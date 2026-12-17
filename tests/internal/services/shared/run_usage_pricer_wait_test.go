package shared_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"harness_cli/internal/logger"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// newWaitingPricer builds a pricer whose reader and event sink the test can look into.
func newWaitingPricer(t *testing.T, reader types.GenerationCostReader, eventSink types.EventSink) types.RunUsagePricer {
	t.Helper()
	sessionRepository := sharedrepositories.NewSessionRepository(storage.NewMemoryFileStore())
	return shared.NewRunUsagePricer(newTestRunCostService(t, qwenListPrice()), sessionRepository, reader, eventSink, testutil.DiscardLogger(), testutil.FixedClock())
}

// usageWithHelperCall is a run with one helper call.
func usageWithHelperCall() types.Usage {
	return types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(1000, 0)}, HelperCalls: []types.HelperCall{{GenerationID: "gen-1", Model: "qwen/qwen4-35b-a3b"}}}
}

// D98 (3): the first lookup may wait 15 seconds. After one that ran out of time the next ones wait 2 seconds, until one
// finds a cost again. A refused lookup says nothing about the time.
func TestPriceReportedUsageWaitsLessAfterALookupThatRanOutOfTime(t *testing.T) {
	reader := &fakeGenerationCostReader{}
	pricer := newWaitingPricer(t, reader, &testutil.RecordingEventSink{})
	found := []types.ReportedCost{helperCost(1000, 0, 0.1)}
	lookups := []types.GenerationCostLookup{
		{Costs: found}, {RanOutOfTime: true}, {RanOutOfTime: true}, {}, {Costs: found, RanOutOfTime: true}, {Costs: found}, {},
	}

	for _, lookup := range lookups {
		reader.costs, reader.ranOutOfTime = lookup.Costs, lookup.RanOutOfTime
		pricer.PriceReportedUsage(context.Background(), usageWithHelperCall(), "")
	}

	long, short := 15*time.Second, 2*time.Second
	if expected := []time.Duration{long, long, short, short, short, short, long}; !reflect.DeepEqual(reader.waitLimits, expected) {
		t.Errorf("expected the limits %v, got %v", expected, reader.waitLimits)
	}
}

// D98 (3): the user reads once why Forge waits, and not at all when there is nothing to wait for.
func TestPriceReportedUsageTellsTheUserOnceThatItWaits(t *testing.T) {
	eventSink := &testutil.RecordingEventSink{}
	pricer := newWaitingPricer(t, &fakeGenerationCostReader{}, eventSink)

	pricer.PriceReportedUsage(context.Background(), types.Usage{SessionModels: []types.SessionModelUsage{qwenTokens(1000, 0)}}, "")
	if len(eventSink.Events) != 0 {
		t.Errorf("expected no message for a run without helper calls, got %+v", eventSink.Events)
	}
	pricer.PriceReportedUsage(context.Background(), usageWithHelperCall(), "")
	pricer.PriceReportedUsage(context.Background(), usageWithHelperCall(), "")

	if len(eventSink.Events) != 1 {
		t.Fatalf("expected one message, got %+v", eventSink.Events)
	}
	var notice types.AssistantTextData
	if err := json.Unmarshal(eventSink.Events[0].Data, &notice); err != nil {
		t.Fatalf("read the message: %v", err)
	}
	if !notice.Notice || !strings.Contains(notice.Text, "waiting") || !strings.Contains(notice.Text, "real cost") || eventSink.Events[0].RunID == "" {
		t.Errorf("expected a message of Forge itself about the wait, got %+v", eventSink.Events[0])
	}
}

// D103 (F01): Ctrl-C while Forge waits for the costs reaches the lookup, so the wait ends at once.
func TestPriceReportedUsagePassesAnAbortToTheLookup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &fakeGenerationCostReader{duringLookup: cancel}

	newWaitingPricer(t, reader, &testutil.RecordingEventSink{}).PriceReportedUsage(ctx, usageWithHelperCall(), "")

	if !errors.Is(reader.contextError, context.Canceled) {
		t.Errorf("expected the lookup to see the abort, got %v", reader.contextError)
	}
}

// D103 (F02): a run that the user stopped does not wait, so Forge does not say that it waits. The run is an estimate, and
// the message still comes before the first real wait.
func TestPriceReportedUsageDoesNotWaitAfterAnAbort(t *testing.T) {
	reader := &fakeGenerationCostReader{}
	eventSink := &testutil.RecordingEventSink{}
	pricer := newWaitingPricer(t, reader, eventSink)
	stoppedContext, cancel := context.WithCancel(context.Background())
	cancel()

	priced := pricer.PriceReportedUsage(stoppedContext, usageWithHelperCall(), "")

	if len(eventSink.Events) != 0 || len(reader.askedCalls) != 0 {
		t.Errorf("expected no message and no lookup, got %+v and %+v", eventSink.Events, reader.askedCalls)
	}
	if priced.CostSource != types.CostSourceOpenRouterListPrice {
		t.Errorf("expected an estimate, got %q", priced.CostSource)
	}
	pricer.PriceReportedUsage(context.Background(), usageWithHelperCall(), "")
	if len(eventSink.Events) != 1 {
		t.Errorf("expected the message before the first wait, got %+v", eventSink.Events)
	}
}

// A message that cannot be saved is logged, and the run is priced all the same.
func TestPriceReportedUsageGoesOnWhenTheMessageCannotBeSent(t *testing.T) {
	var logBuffer bytes.Buffer
	sessionRepository := sharedrepositories.NewSessionRepository(storage.NewMemoryFileStore())
	pricer := shared.NewRunUsagePricer(newTestRunCostService(t, qwenListPrice()), sessionRepository, &fakeGenerationCostReader{},
		&testutil.RecordingEventSink{FailOnCall: 1}, logger.NewWithWriter(&logBuffer, "warn"), testutil.FixedClock())

	priced := pricer.PriceReportedUsage(context.Background(), usageWithHelperCall(), "")

	requireCostClose(t, "run cost", 0.0001, priced.CostUSD)
	if !strings.Contains(logBuffer.String(), "could not tell the user") {
		t.Errorf("expected a warning, got %q", logBuffer.String())
	}
}

// slowGenerationCostReader always runs out of time. It keeps nothing, so runs can use it at the same time.
type slowGenerationCostReader struct{}

// ReadGenerationCosts finds nothing.
func (slowGenerationCostReader) ReadGenerationCosts(context.Context, []types.HelperCall, time.Duration) types.GenerationCostLookup {
	return types.GenerationCostLookup{RanOutOfTime: true}
}

// Runs that end at the same time share the message and the limit (checked by go test -race).
func TestPriceReportedUsageIsSafeForRunsAtTheSameTime(t *testing.T) {
	eventSink := &testutil.RecordingEventSink{}
	pricer := newWaitingPricer(t, slowGenerationCostReader{}, eventSink)
	var waitGroup sync.WaitGroup
	for range 8 {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			pricer.PriceReportedUsage(context.Background(), usageWithHelperCall(), "")
		}()
	}
	waitGroup.Wait()

	if len(eventSink.Events) != 1 {
		t.Errorf("expected one message, got %d", len(eventSink.Events))
	}
}
