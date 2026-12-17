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
`internal/services/build/install_progress.go` may wait on one `time.Ticker` and one context with `select`, next to a
running install, so that an install of several minutes says every 15 seconds that it still runs. It starts no goroutine
itself: the install and the watch are two tasks of `RunBounded`, and the watch ends when the install does. Reason: the
process runner blocks until the program ends, so nothing else could print in between (feature 012, finding V10).

## Amendment 2026-12-17 (feature 012, D98)
`shared.runUsagePricer` may own one `sync.Mutex`. It guards two flags of this process: whether the user was told about
the wait for the real cost, and whether the last lookup ran out of time. Agent runs can end at the same time
(`RunBounded`), so both are read and written by several goroutines. The pricer starts no goroutine and has no channel.
No lock is held while waiting. Ratified by coordinator decision 2026-12-17 (D103), slice 1b review F06.
