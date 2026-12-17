# 0005 · Concurrency only in three places

- **Status:** accepted
- **Date:** 2026-11-28
- **Sources:** `decisions.md D06`

## Context
`AGENTS.md` bans goroutines, channels and `sync` unless a spec says why. The sidecar client needs a reader
goroutine, and research facets and per-node checks are too slow if run one after another.

## Decision
Goroutines, channels and `sync` are allowed only in the places in this table. Each goroutine is cancelled
through `context.Context`. The `MemoryFileStore` mutex stays. A reviewer rejects any other use.

| place | goroutines | channels | sync | owner spec |
|---|---|---|---|---|
| `internal/sidecar` client | one reader goroutine per process | one buffered channel per pending call | one write mutex, one pending-call-map mutex | S09 |
| scripted core and judge adapters in `internal/adapters` | none | none | a use-counter `sync.Mutex` | S07 |
| sidecar core adapter in `internal/adapters` | none extra (process pipes only) | none | `startMutex` and `stateMutex` | S17 |
| `services.RunBounded` | one per task | a buffered slot channel | a `sync.WaitGroup` | S02 |
| `MemoryFileStore` (existing) | none | none | its mutex | existing |

Scope: this ADR governs Go code only. The sidecar hosts' own concurrency (the Node event loop in S15,
Python `asyncio` in S16) is outside its scope.

## Options considered
| Option | Good | Bad |
|---|---|---|
| sequential everywhere | simplest code | research facets and per-node L1 runs are too slow |
| free goroutines | fast | races and unreadable code |
| bounded, named places | fast where needed, easy to review | a reviewer must check the list |

## Consequences
- `go test -race` must pass in `internal/sidecar`, `internal/adapters` and `internal/services`.
- Reviewers reject goroutines, channels or `sync` anywhere else.

## Amendment 2026-12-09
`internal/sidecar/client.go` may own one done-signal channel, `readerDone`. It is closed exactly once, when the
stdout reader goroutine exits, so `Close` can wait for the reader before it returns. It carries no data and is
never sent on. Reason: a closed-when-done channel is the plainest Go way to say "the reader goroutine has
finished", and decision D06 already allows goroutines in `internal/sidecar`, cancelled through context. This
adds no other channel kind to the table above.

## Amendment 2026-12-09 (tests)
A `_test.go` file may start goroutines and use `sync.WaitGroup` for one race check of the code it tests, run
with `go test -race`. Production code stays limited to the table above. First user: `internal/logger`
(`TestRedactingLoggerIsSafeForConcurrentUse`, S13). Reason: the redacting log handler is shared by every
part of the process, and only real concurrent calls let the race detector prove it safe. Ratified by
orchestrator decision 2026-12-09 (D44), S13 review F04.

## Amendment 2026-12-17
Two more mutexes are allowed (feature 012, slice 2). Neither adds a goroutine or a channel.

- `EventLogService.emitMutex` in `internal/services/shared`. Parallel research workers now send their events at once
  instead of keeping them until the end. One lock around "find the last number, write the line" keeps `seq` rising in
  the order of the lines.
- `finishedFacetCounter.mutex` in `internal/services/research`. The workers count the finished topics together, so
  each progress event has its own number.

The lock works inside one process. Two Forge processes that write in the same project at the very same moment can
still give two events the same `seq`.

One done-signal channel is allowed as well: `SessionModel.turnEnded` in `internal/cli/agentcommands` (ADR 0009 allows
channels there). It is closed exactly once, when the goroutine of a turn ended. `forge` waits for it at most five seconds
when the user quits during a turn, so that a cancelled phase still gets its `phase_finished` event.

## Amendment 2026-12-17 (lock between processes)
Parallel Forge processes in one project lost Codex calls in `state.json`, because each one read the file, changed it and
wrote it (feature 012, decision D102). Every change of `state.json` now runs inside `LockingFileStore.WithLock`:

- `LocalFileStore` holds a lock of the operating system (`flock`) on the `.forge` folder itself. It needs no lock file,
  and the system gives it back when the process ends, also when it is killed. It exists on unix systems only; on other
  systems the action runs without a lock.
- `MemoryFileStore.changeMutex` is the same lock for tests. It is not the store's own mutex, because the action reads and
  writes files itself.

`NewLockedPhaseService` and the install step of `forge update` are the only users. The event log is not locked between
processes, so a `seq` can still repeat.

The wait for this lock ends after 10 seconds (`storage.LockWaitLimit`, D114) with `ErrProjectBusy`. `lockFile` tries,
sleeps 20 ms and tries again, so it needs no goroutine. `lockedPhaseService.waitingMutex` is one more allowed mutex: it
guards the counts that wait, because research workers can count at the same time.

`internal/services/build/install_progress.go` may wait on one `time.Ticker` and one context with `select`, next to a
running install, so that an install of several minutes says every 15 seconds that it still runs. It starts no goroutine
itself: the install and the watch are two tasks of `RunBounded`, and the watch ends when the install does. Reason: the
process runner blocks until the program ends, so nothing else could print in between (feature 012, finding V10).

## Amendment 2026-12-17 (feature 012, D98)
`shared.runUsagePricer` may own one `sync.Mutex`. It guards two flags of this process: whether the user was told about
the wait for the real cost, and whether the last lookup ran out of time. Agent runs can end at the same time
(`RunBounded`), so both are read and written by several goroutines. The pricer starts no goroutine and has no channel.
No lock is held while waiting. Ratified by coordinator decision 2026-12-17 (D103), slice 1b review F06.

## Amendment 2026-12-17 (feature 012, slice 2b: heartbeat)

- `shared.heartbeat` owns one `sync.Mutex`. The event listener updates the label and silent time while the
  ticker asks whether a beat is due, so the two calls cannot race.
- `sharedcommands.WatchHeartbeat` runs one ticker goroutine per watched session or internal command, cancelled by
  the command context or its stop function, with one stop channel and one done channel. `forge -p` and a long
  internal command use it to print a heartbeat after 15 silent seconds.
- `agentcommands.printObserver` owns one `sync.Mutex`, so a heartbeat printed by the ticker and a streamed line
  printed by the turn are never written out of order.

## Amendment 2026-12-17 (feature 012, slice 13: judge calls pulse while waiting)

`quoteVerifierService.callJudge` may start one goroutine per active judge call, with one buffered result channel.
The number of active calls is bounded to 3 by `shared.RunBounded` (`quoteCheckWorkerLimit`). The waiting worker
(itself a `RunBounded` task) selects on the result channel, the context, and a ticker that sends a progress event
every 10 seconds (under the 15-second silence limit). The goroutine is cancelled through the context. A judge
that ignores its context can leave at most three goroutines waiting until the process ends; the check still ends
at the context limit. No other goroutines or channels are added.
