package heartbeat_test

import (
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Feature 012, slice 2b, row T8 (S08-029, S08-072, S08-077). This package needs names that do not exist yet:
//   - shared.NewHeartbeat(now) returning types.Heartbeat, with Start(label), NoteEvent(event), Stop() and Due()
//   - types.HeartbeatBeat{Label, ElapsedSeconds}
//   - shared.HeartbeatInterval (15 s), shared.HeartbeatPhrase ("Still working") and shared.HeartbeatText(beat)
// The heartbeat is a plain object the caller asks "is a beat due?" on every tick. It starts no goroutine (ADR 0005).

// fakeClock is a clock the test moves by hand.
type fakeClock struct{ current time.Time }

func newFakeClock() *fakeClock                   { return &fakeClock{current: testutil.FixedTime} }
func (clock *fakeClock) now() time.Time          { return clock.current }
func (clock *fakeClock) advance(d time.Duration) { clock.current = clock.current.Add(d) }

// silentSeconds moves the clock one second at a time and counts the beats that were due.
func silentSeconds(clock *fakeClock, heartbeat types.Heartbeat, seconds int) []types.HeartbeatBeat {
	beats := []types.HeartbeatBeat{}
	for second := 0; second < seconds; second++ {
		clock.advance(time.Second)
		if beat, isDue := heartbeat.Due(); isDue {
			beats = append(beats, beat)
		}
	}
	return beats
}

func eventOf(t *testing.T, eventType string, payload any) types.Event {
	t.Helper()
	event, err := eventadapters.NewEvent("run-1", eventType, payload)
	if err != nil {
		t.Fatal(err)
	}
	return event
}

// T8: the interval is 15 seconds.
func TestTheHeartbeatIntervalIsFifteenSeconds(t *testing.T) {
	if shared.HeartbeatInterval != 15*time.Second {
		t.Errorf("expected 15 s, got %v", shared.HeartbeatInterval)
	}
}

// T8 (S08-072): a call that is silent for 30 seconds gives at least one heartbeat, with the label and the elapsed time.
func TestThirtySilentSecondsGiveAHeartbeatWithTheLabelAndTheTime(t *testing.T) {
	clock := newFakeClock()
	heartbeat := shared.NewHeartbeat(clock.now)
	heartbeat.Start("planning the design")

	beats := silentSeconds(clock, heartbeat, 30)

	if len(beats) < 1 {
		t.Fatal("expected at least one heartbeat in 30 silent seconds")
	}
	if beats[0].Label != "planning the design" || beats[0].ElapsedSeconds < 15 {
		t.Errorf("expected the label and at least 15 s, got %+v", beats[0])
	}
}

// T8: nothing comes before 15 silent seconds, and then one every 15 seconds.
func TestTheHeartbeatComesAfterFifteenSecondsAndThenEveryFifteenSeconds(t *testing.T) {
	clock := newFakeClock()
	heartbeat := shared.NewHeartbeat(clock.now)
	heartbeat.Start("working")

	earlyBeats := silentSeconds(clock, heartbeat, 14)
	laterBeats := silentSeconds(clock, heartbeat, 46) // 60 seconds in total

	if len(earlyBeats) != 0 {
		t.Errorf("expected no beat before 15 s, got %v", earlyBeats)
	}
	if len(laterBeats) != 4 {
		t.Errorf("expected 4 beats in 60 s (at 15, 30, 45 and 60), got %d", len(laterBeats))
	}
}

// T8: an event resets the silent time and sets the label from the event.
func TestAnEventResetsTheSilentTimeAndSetsTheLabel(t *testing.T) {
	clock := newFakeClock()
	heartbeat := shared.NewHeartbeat(clock.now)
	heartbeat.Start("working")
	silentSeconds(clock, heartbeat, 10)
	heartbeat.NoteEvent(eventOf(t, eventadapters.EventTypeProgress, types.ProgressData{Label: "reading pages", Done: 2, Total: 6}))

	beatsInFourteenSeconds := silentSeconds(clock, heartbeat, 14)
	beatsAfterwards := silentSeconds(clock, heartbeat, 1)

	if len(beatsInFourteenSeconds) != 0 {
		t.Errorf("expected no beat 14 s after the event, got %v", beatsInFourteenSeconds)
	}
	if len(beatsAfterwards) != 1 || !strings.Contains(beatsAfterwards[0].Label, "reading pages") {
		t.Errorf("expected one beat with the label of the event, got %v", beatsAfterwards)
	}
}

// T8: while Forge waits for the user there is no heartbeat; after the answer the silent time starts again.
func TestThereIsNoHeartbeatWhileWaitingForTheUser(t *testing.T) {
	clock := newFakeClock()
	heartbeat := shared.NewHeartbeat(clock.now)
	heartbeat.Start("working")
	heartbeat.NoteEvent(eventOf(t, eventadapters.EventTypeWaitingForUser, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateStarted}))

	beatsWhileWaiting := silentSeconds(clock, heartbeat, 120)
	heartbeat.NoteEvent(eventOf(t, eventadapters.EventTypeWaitingForUser, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateEnded, Result: eventadapters.WaitResultAnswered, WaitedMS: 120000}))
	beatsRightAfter := silentSeconds(clock, heartbeat, 14)
	beatsLater := silentSeconds(clock, heartbeat, 1)

	if len(beatsWhileWaiting) != 0 {
		t.Errorf("expected no beat while waiting, got %d", len(beatsWhileWaiting))
	}
	if len(beatsRightAfter) != 0 || len(beatsLater) != 1 {
		t.Errorf("expected the silent time to start at the answer: got %d beats at 14 s and %d at 15 s", len(beatsRightAfter), len(beatsLater))
	}
}

// T8: a cancelled question also ends the wait.
func TestACancelledQuestionEndsTheWaitToo(t *testing.T) {
	clock := newFakeClock()
	heartbeat := shared.NewHeartbeat(clock.now)
	heartbeat.Start("working")
	heartbeat.NoteEvent(eventOf(t, eventadapters.EventTypeWaitingForUser, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateStarted}))
	heartbeat.NoteEvent(eventOf(t, eventadapters.EventTypeWaitingForUser, types.WaitingForUserData{QuestionID: "q1", State: eventadapters.WaitingStateEnded, Result: eventadapters.WaitResultCancelled}))

	beats := silentSeconds(clock, heartbeat, 15)

	if len(beats) != 1 {
		t.Errorf("expected a beat 15 s after the cancel, got %d", len(beats))
	}
}

// T8: after Stop (the end, a cancel or an error) there is no heartbeat, and Start begins again.
func TestThereIsNoHeartbeatAfterStop(t *testing.T) {
	clock := newFakeClock()
	heartbeat := shared.NewHeartbeat(clock.now)
	heartbeat.Start("working")
	silentSeconds(clock, heartbeat, 5)
	heartbeat.Stop()

	beatsAfterStop := silentSeconds(clock, heartbeat, 60)
	heartbeat.Start("next call")
	beatsAfterStart := silentSeconds(clock, heartbeat, 15)

	if len(beatsAfterStop) != 0 {
		t.Errorf("expected no beat after Stop, got %d", len(beatsAfterStop))
	}
	if len(beatsAfterStart) != 1 || beatsAfterStart[0].Label != "next call" {
		t.Errorf("expected a beat for the next call, got %v", beatsAfterStart)
	}
}

// T8: before Start there is nothing to report.
func TestThereIsNoHeartbeatBeforeStart(t *testing.T) {
	clock := newFakeClock()
	heartbeat := shared.NewHeartbeat(clock.now)

	beats := silentSeconds(clock, heartbeat, 60)

	if len(beats) != 0 {
		t.Errorf("expected no beat before Start, got %d", len(beats))
	}
}

// T8: the text of a beat names the phrase, the label and the seconds.
func TestTheHeartbeatTextHasThePhraseTheLabelAndTheSeconds(t *testing.T) {
	text := shared.HeartbeatText(types.HeartbeatBeat{Label: "reading pages", ElapsedSeconds: 30})

	for _, want := range []string{shared.HeartbeatPhrase, "reading pages", "30 s"} {
		if !strings.Contains(text, want) {
			t.Errorf("expected %q in %q", want, text)
		}
	}
	if strings.ContainsAny(text, "\n\r") {
		t.Errorf("expected one line, got %q", text)
	}
}

// TU-6: streamed text is activity. It resets the silent time and keeps the label; silence after it gives a heartbeat.
func TestNoteActivityResetsTheSilentTimeAndKeepsTheLabel(t *testing.T) {
	clock := newFakeClock()
	heartbeat := shared.NewHeartbeat(clock.now)
	heartbeat.Start("planning the design")

	beatsWhileStreaming := []types.HeartbeatBeat{}
	for second := 0; second < 60; second++ {
		beatsWhileStreaming = append(beatsWhileStreaming, silentSeconds(clock, heartbeat, 1)...)
		heartbeat.NoteActivity()
	}
	beatsAfterwards := silentSeconds(clock, heartbeat, 15)

	if len(beatsWhileStreaming) != 0 {
		t.Errorf("expected no heartbeat in 60 seconds of steady text, got %+v", beatsWhileStreaming)
	}
	if len(beatsAfterwards) != 1 || beatsAfterwards[0].Label != "planning the design" || beatsAfterwards[0].ElapsedSeconds != 15 {
		t.Errorf("expected one heartbeat with the old label after 15 silent seconds, got %+v", beatsAfterwards)
	}
}

// TU-6: activity never ends a wait for the user and never wakes a stopped heartbeat.
func TestNoteActivityDoesNotEndAWaitOrAStop(t *testing.T) {
	clock := newFakeClock()
	waiting := shared.NewHeartbeat(clock.now)
	waiting.Start("asking")
	waiting.SetWaiting(true)
	stopped := shared.NewHeartbeat(clock.now)
	stopped.Start("working")
	stopped.Stop()

	waiting.NoteActivity()
	stopped.NoteActivity()

	if beats := silentSeconds(clock, waiting, 30); len(beats) != 0 {
		t.Errorf("expected no heartbeat while waiting for the user, got %+v", beats)
	}
	if beats := silentSeconds(clock, stopped, 30); len(beats) != 0 {
		t.Errorf("expected no heartbeat after Stop, got %+v", beats)
	}
}
