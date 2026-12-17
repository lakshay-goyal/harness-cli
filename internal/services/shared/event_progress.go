package shared

import (
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// EmitProgress sends one best-effort progress event when the sink and run id are present. Losing a progress event
// never stops the work, so its error is not returned.
func EmitProgress(sink types.EventSink, runID string, label string, done int, total int) {
	if sink == nil || strings.TrimSpace(runID) == "" {
		return
	}
	eventadapters.EmitBestEffort(sink, runID, eventadapters.EventTypeProgress, types.ProgressData{Label: label, Done: done, Total: total})
}
