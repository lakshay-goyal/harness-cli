package verify

import (
	"fmt"
	"sort"

	"harness_cli/internal/types"
)

// unfinishedRunReasonFormat says why a run with a half-written event counts as infra and runs again.
const unfinishedRunReasonFormat = "the event log .forge/%s ends with line %d that was never finished, so this run's " +
	"record may be missing an event; it is not scored and runs again"

// agentEvalEvents is the strict read of the event logs that the agent eval checks prove things with.
type agentEvalEvents struct {
	// events are every readable event, without the events of a run that may have lost one in the same log.
	events []types.Event
	// unfinishedRuns maps the id of every run that may have lost an event to the reason, for the infra result.
	unfinishedRuns map[string]string
}

// readRecordedAgentEvalEvents reads every event log strictly. A log that ends with an unfinished line may have lost the
// last event of a run, for example a failed outcome_check: that run's events in that log are left out, so the run is
// not counted as recorded (it runs again) and is never scored on the events that are left. When the half line names
// no run, every run of that log is treated so, because any of them may be the one. Events of the same run in another
// log (the run again) are kept.
func readRecordedAgentEvalEvents(eventRepository types.EventRepository) (agentEvalEvents, error) {
	eventLogs, err := eventRepository.ListEventLogs()
	if err != nil {
		return agentEvalEvents{}, err
	}
	result := agentEvalEvents{events: []types.Event{}, unfinishedRuns: map[string]string{}}
	for _, eventLog := range eventLogs {
		brokenRunIDs := runIDsThatMayMissAnEvent(eventLog)
		for runID := range brokenRunIDs {
			result.unfinishedRuns[runID] = fmt.Sprintf(unfinishedRunReasonFormat, eventLog.File, eventLog.UnfinishedLine)
		}
		for _, event := range eventLog.Events {
			if !brokenRunIDs[event.RunID] {
				result.events = append(result.events, event)
			}
		}
	}
	sortAgentEvalEventsByTime(result.events)
	return result, nil
}

// runIDsThatMayMissAnEvent returns the runs of a log that may have lost its unfinished last line: the run the line
// names, or every run of the log when the line was cut before its run id. A log that ends cleanly has none.
func runIDsThatMayMissAnEvent(eventLog types.EventLog) map[string]bool {
	runIDs := map[string]bool{}
	if eventLog.UnfinishedLine == 0 {
		return runIDs
	}
	if eventLog.UnfinishedRunID != "" {
		runIDs[eventLog.UnfinishedRunID] = true
		return runIDs
	}
	for _, event := range eventLog.Events {
		runIDs[event.RunID] = true
	}
	return runIDs
}

// sortAgentEvalEventsByTime puts the events of all logs in time order, as ListEvents does, when every event has a
// number; events of an older Forge keep the order of the logs.
func sortAgentEvalEventsByTime(events []types.Event) {
	if len(events) == 0 {
		return
	}
	for _, event := range events {
		if event.Seq <= 0 {
			return
		}
	}
	sort.SliceStable(events, func(first int, second int) bool {
		if events[first].At.Equal(events[second].At) {
			return events[first].Seq < events[second].Seq
		}
		return events[first].At.Before(events[second].At)
	})
}
