//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// liveEventsOfPipeline decodes every line of the project's events.jsonl, in file order.
func liveEventsOfPipeline(t *testing.T, workingDirectory string) []types.Event {
	t.Helper()

	events := []types.Event{}
	for lineIndex, line := range bytes.Split(bytes.TrimSpace(readForgeFile(t, workingDirectory, "events.jsonl")), []byte("\n")) {
		var event types.Event
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatalf("line %d of events.jsonl is not an event: %v\n%s", lineIndex+1, err, line)
		}
		events = append(events, event)
	}
	return events
}

// liveEventsDecode decodes the data of one event into target.
func liveEventsDecode(t *testing.T, event types.Event, target any) {
	t.Helper()

	if err := json.Unmarshal(event.Data, target); err != nil {
		t.Fatalf("the data of event %d (%s) does not decode: %v\n%s", event.Seq, event.Type, err, event.Data)
	}
}

// Feature 012 slice 2a (T1 to T5): one forge new run leaves a complete event log. Every line has the next number, each
// phase says that it started and passed, research says how far it is while topics still run, and the judge's calls are there.
func TestNewWritesACompleteEventLog(t *testing.T) {
	workingDirectory := t.TempDir()
	waveNineRunFullPipeline(t, workingDirectory)

	events := liveEventsOfPipeline(t, workingDirectory)

	liveEventsCheckNumbers(t, events)
	liveEventsCheckPhases(t, events)
	liveEventsCheckResearchIsLive(t, events)
	liveEventsCheckJudgeCalls(t, events)
}

// liveEventsCheckNumbers checks version 2 and a seq of 1, 2, 3 … without a gap or a repeat.
func liveEventsCheckNumbers(t *testing.T, events []types.Event) {
	t.Helper()

	for index, event := range events {
		if event.Seq != int64(index+1) || event.SchemaVersion != 2 {
			t.Fatalf("line %d: expected seq %d and version 2, got seq %d and version %d", index+1, index+1, event.Seq, event.SchemaVersion)
		}
	}
}

// liveEventsCheckPhases checks that each phase of the pipeline has one start and one passed end.
func liveEventsCheckPhases(t *testing.T, events []types.Event) {
	t.Helper()

	started, passed := map[string]int{}, map[string]int{}
	for _, event := range events {
		switch event.Type {
		case eventadapters.EventTypePhaseStarted:
			started[event.Phase]++
		case eventadapters.EventTypePhaseFinished:
			var finished types.PhaseFinishedData
			liveEventsDecode(t, event, &finished)
			if finished.Phase != event.Phase || finished.Result != eventadapters.PhaseResultPassed {
				t.Errorf("event %d: expected phase %s to pass, got %+v", event.Seq, event.Phase, finished)
			}
			passed[event.Phase]++
		}
	}
	for _, phase := range []string{"intake", "research", "design", "build", "verify", "simulate"} {
		if started[phase] != 1 || passed[phase] != 1 {
			t.Errorf("phase %s: expected one start and one passed end, got %d and %d", phase, started[phase], passed[phase])
		}
	}
}

// liveEventsCheckResearchIsLive checks that the first research topic's progress is in the log before the last topic
// ended. The focused researcher may report its own progress first; the six-topic facet fallback reports these topics.
func liveEventsCheckResearchIsLive(t *testing.T, events []types.Event) {
	t.Helper()

	firstProgress, lastTopicFinished := int64(0), int64(0)
	for _, event := range events {
		if event.Phase != "research" {
			continue
		}
		if event.Type == eventadapters.EventTypeProgress && firstProgress == 0 {
			var progress types.ProgressData
			liveEventsDecode(t, event, &progress)
			if progress.Label != "research topics" {
				continue
			}
			if progress.Done != 1 || progress.Total != len(waveNineFacets) {
				t.Errorf("expected 1 of %d topics, got %+v", len(waveNineFacets), progress)
			}
			firstProgress = event.Seq
		}
		if event.Type == eventadapters.EventTypeRunFinished && liveEventsIsTopicRun(t, event) {
			lastTopicFinished = event.Seq
		}
	}
	if firstProgress == 0 || firstProgress > lastTopicFinished {
		t.Errorf("expected the first progress before the last topic ended, got seq %d and %d", firstProgress, lastTopicFinished)
	}
}

// liveEventsIsTopicRun reports whether a run_finished event ends one research topic, by its scripted session.
func liveEventsIsTopicRun(t *testing.T, event types.Event) bool {
	t.Helper()

	var finished types.RunFinishedData
	liveEventsDecode(t, event, &finished)
	return strings.HasPrefix(finished.SessionID, "sess-facet-")
}

// liveEventsCheckJudgeCalls checks that the judges left model calls with a role and an unknown cost, never a $0 one.
func liveEventsCheckJudgeCalls(t *testing.T, events []types.Event) {
	t.Helper()

	rolesSeen := map[string]bool{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeModelCall {
			continue
		}
		var call types.ModelCallData
		liveEventsDecode(t, event, &call)
		rolesSeen[call.Role] = true
		if call.CostUSD != nil && *call.CostUSD == 0 {
			t.Errorf("event %d: an unknown cost must be null, got 0", event.Seq)
		}
	}
	for _, role := range []string{types.ModelRoleQuoteVerifier, types.ModelRoleSpecReview, types.ModelRoleInterviewer, types.ModelRoleGapAnalysis} {
		if !rolesSeen[role] {
			t.Errorf("expected a model_call of the role %q, got roles %v", role, rolesSeen)
		}
	}
}
