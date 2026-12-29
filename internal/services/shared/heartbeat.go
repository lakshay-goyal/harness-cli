package shared

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// HeartbeatInterval is how long Forge stays silent before it shows a heartbeat, and then again between beats.
const HeartbeatInterval = 15 * time.Second

// HeartbeatPhrase starts the line of a heartbeat.
const HeartbeatPhrase = "Still working"

// defaultHeartbeatLabel is shown when no event gave a label yet.
const defaultHeartbeatLabel = "working"

type heartbeat struct {
	// mutex guards the fields below, because an event may arrive while a ticker asks Due (ADR 0005, feature 012).
	mutex        sync.Mutex
	now          func() time.Time
	active       bool
	waiting      bool
	label        string
	lastActivity time.Time
	lastBeatAt   time.Time
}

// NewHeartbeat builds a heartbeat that reads the time from now.
func NewHeartbeat(now func() time.Time) types.Heartbeat {
	if now == nil {
		now = time.Now
	}
	return &heartbeat{now: now}
}

// Start begins a heartbeat with the given label.
func (heartbeat *heartbeat) Start(label string) {
	heartbeat.mutex.Lock()
	defer heartbeat.mutex.Unlock()
	now := heartbeat.now()
	heartbeat.active = true
	heartbeat.waiting = false
	heartbeat.label = labelOrWorking(label)
	heartbeat.lastActivity = now
	heartbeat.lastBeatAt = now
}

// NoteEvent resets the silent time, takes the label of a progress or phase event, and pauses while a question waits.
func (heartbeat *heartbeat) NoteEvent(event types.Event) {
	heartbeat.mutex.Lock()
	defer heartbeat.mutex.Unlock()
	if !heartbeat.active {
		return
	}
	switch event.Type {
	case eventadapters.EventTypeWaitingForUser:
		heartbeat.noteWaitingEvent(event.Data)
		return
	case eventadapters.EventTypeProgress:
		heartbeat.noteProgressLabel(event.Data)
	case eventadapters.EventTypePhaseStarted:
		heartbeat.notePhaseLabel(event.Data)
	case eventadapters.EventTypePhaseFinished:
		heartbeat.label = defaultHeartbeatLabel
	}
	heartbeat.touch()
}

// NoteActivity resets the silent time and keeps the label. A wait for the user goes on.
func (heartbeat *heartbeat) NoteActivity() {
	heartbeat.mutex.Lock()
	defer heartbeat.mutex.Unlock()
	if heartbeat.active {
		heartbeat.touch()
	}
}

// noteWaitingEvent pauses or resumes the heartbeat for a waiting question. The caller holds heartbeat.mutex.
func (heartbeat *heartbeat) noteWaitingEvent(data json.RawMessage) {
	var waiting types.WaitingForUserData
	if json.Unmarshal(data, &waiting) != nil {
		return
	}
	if waiting.State == eventadapters.WaitingStateStarted {
		heartbeat.waiting = true
		return
	}
	if waiting.State == eventadapters.WaitingStateEnded {
		heartbeat.waiting = false
		heartbeat.touch()
	}
}

// noteProgressLabel takes the label of a progress event. The caller holds heartbeat.mutex.
func (heartbeat *heartbeat) noteProgressLabel(data json.RawMessage) {
	var progress types.ProgressData
	if json.Unmarshal(data, &progress) == nil && strings.TrimSpace(progress.Label) != "" {
		heartbeat.label = progress.Label
	}
}

// notePhaseLabel takes the label of a phase start event. The caller holds heartbeat.mutex.
func (heartbeat *heartbeat) notePhaseLabel(data json.RawMessage) {
	var started types.PhaseStartedData
	if json.Unmarshal(data, &started) == nil && strings.TrimSpace(started.Phase) != "" {
		heartbeat.label = started.Phase
	}
}

// touch resets the silent time and the next beat. The caller holds heartbeat.mutex.
func (heartbeat *heartbeat) touch() {
	now := heartbeat.now()
	heartbeat.lastActivity = now
	heartbeat.lastBeatAt = now
}

// Stop ends the heartbeat. A stopped heartbeat is never due.
func (heartbeat *heartbeat) Stop() {
	heartbeat.mutex.Lock()
	defer heartbeat.mutex.Unlock()
	heartbeat.active = false
	heartbeat.waiting = false
}

// SetWaiting pauses the heartbeat while Forge waits for the user. When the wait ends, the silent time starts again.
func (heartbeat *heartbeat) SetWaiting(waiting bool) {
	heartbeat.mutex.Lock()
	defer heartbeat.mutex.Unlock()
	if !heartbeat.active {
		return
	}
	if waiting {
		heartbeat.waiting = true
		return
	}
	if !heartbeat.waiting {
		return
	}
	heartbeat.waiting = false
	now := heartbeat.now()
	heartbeat.lastActivity = now
	heartbeat.lastBeatAt = now
}

// Due returns a beat when the heartbeat is active, not waiting and at least 15 seconds passed since the last event.
func (heartbeat *heartbeat) Due() (types.HeartbeatBeat, bool) {
	heartbeat.mutex.Lock()
	defer heartbeat.mutex.Unlock()
	if !heartbeat.active || heartbeat.waiting {
		return types.HeartbeatBeat{}, false
	}
	now := heartbeat.now()
	if now.Sub(heartbeat.lastBeatAt) < HeartbeatInterval {
		return types.HeartbeatBeat{}, false
	}
	heartbeat.lastBeatAt = now
	elapsedSeconds := int64(now.Sub(heartbeat.lastActivity) / time.Second)
	return types.HeartbeatBeat{Label: labelOrWorking(heartbeat.label), ElapsedSeconds: elapsedSeconds}, true
}

// labelOrWorking returns label, or "working" when it is blank.
func labelOrWorking(label string) string {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return defaultHeartbeatLabel
	}
	return trimmed
}

// HeartbeatText writes one heartbeat as one line: the phrase, the label and the silent seconds.
func HeartbeatText(beat types.HeartbeatBeat) string {
	return fmt.Sprintf("%s: %s (%d s)", HeartbeatPhrase, labelOrWorking(beat.Label), beat.ElapsedSeconds)
}
