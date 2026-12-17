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
