package sharedcommands

import (
	"context"
	"io"
	"sync"
	"time"

	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// heartbeatPollInterval is how often a heartbeat asks whether 15 silent seconds passed.
const heartbeatPollInterval = time.Second

// HeartbeatPrinter prints heartbeat lines to one output, one at a time.
type HeartbeatPrinter struct {
	Heartbeat types.Heartbeat
	Output    io.Writer
	mutex     sync.Mutex
}

// Beat asks the heartbeat and prints one line when a beat is due.
func (printer *HeartbeatPrinter) Beat() {
	beat, isDue := printer.Heartbeat.Due()
	if isDue {
		printer.Print(beat)
	}
}

// Print writes one heartbeat line.
func (printer *HeartbeatPrinter) Print(beat types.HeartbeatBeat) {
	printer.mutex.Lock()
	defer printer.mutex.Unlock()
	_, _ = io.WriteString(printer.Output, shared.HeartbeatText(beat)+"\n")
}

// WatchHeartbeat calls onBeat for every heartbeat while ctx runs. ticks may be given by tests; nil uses a real
// one-second ticker. The returned stop function stops the watch and waits for it.
func WatchHeartbeat(ctx context.Context, heartbeat types.Heartbeat, ticks <-chan time.Time, onBeat func(types.HeartbeatBeat)) func() {
	stopChannel := make(chan struct{})
	stopped := make(chan struct{})
	var ticker *time.Ticker
	if ticks == nil {
		ticker = time.NewTicker(heartbeatPollInterval)
		ticks = ticker.C
	}
	go func() {
		defer close(stopped)
		if ticker != nil {
			defer ticker.Stop()
		}
		watchTicks(ctx, heartbeat, ticks, stopChannel, onBeat)
	}()
	return func() {
		close(stopChannel)
		<-stopped
	}
}

// watchTicks waits for a tick or the stop signal and calls onBeat when the heartbeat is due.
func watchTicks(ctx context.Context, heartbeat types.Heartbeat, ticks <-chan time.Time, stop <-chan struct{}, onBeat func(types.HeartbeatBeat)) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-stop:
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
			if beat, isDue := heartbeat.Due(); isDue {
				onBeat(beat)
			}
		}
	}
}

// StartCommandHeartbeat watches the event log for a long internal command and prints a heartbeat to output after
// 15 silent seconds. The returned stop function ends the watch.
func StartCommandHeartbeat(ctx context.Context, clock func() time.Time, observer types.ObservedEventLogService, output io.Writer) func() {
	heartbeat := shared.NewHeartbeat(clock)
	heartbeat.Start("working")
	observer.SetListener(func(event types.Event) { heartbeat.NoteEvent(event) })
	printer := &HeartbeatPrinter{Heartbeat: heartbeat, Output: output}
	stopWatching := WatchHeartbeat(ctx, heartbeat, nil, printer.Print)
	return func() {
		stopWatching()
		heartbeat.Stop()
		observer.SetListener(nil)
	}
}
