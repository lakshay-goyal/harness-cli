package shared

import (
	"encoding/json"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// SplitRunTime divides the time of one run into waiting for the user and working. A blank run id includes every
// event. The total is the time of the run's last event; the waiting is the sum of its ended waiting_for_user events.
func SplitRunTime(events []types.Event, runID string) types.RunTimeSplit {
	split := types.RunTimeSplit{}
	for _, event := range events {
		if runID != "" && event.RunID != runID {
			continue
		}
		split.TotalMS = max(split.TotalMS, event.ElapsedMS)
		split.WaitingMS += waitedMillisecondsOf(event)
	}
	split.WorkingMS = max(0, split.TotalMS-split.WaitingMS)
	return split
}

// waitedMillisecondsOf returns how long a waiting_for_user event says the user took, and 0 for every other event.
func waitedMillisecondsOf(event types.Event) int64 {
	if event.Type != eventadapters.EventTypeWaitingForUser {
		return 0
	}
	var waiting types.WaitingForUserData
	if err := json.Unmarshal(event.Data, &waiting); err != nil || waiting.State != eventadapters.WaitingStateEnded {
		return 0
	}
	return waiting.WaitedMS
}
