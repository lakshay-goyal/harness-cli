# S01 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §3 D06, §4.1 row 3, §4.3 | ADR 0005 listed only "one reader goroutine, one write mutex" for `internal/sidecar` and "process pipes" for `internal/adapters`. Later specs rely on ADR 0005 for more: S09 D07 (pending-call-map mutex, a buffered channel per pending call), S07 D20/Q06 (scripted adapters' use-counter `sync.Mutex`), S17 D13 (`startMutex`, `stateMutex`), S02 D09 (`RunBounded`: buffered slot channel + `sync.WaitGroup`). A reviewer applying ADR 0005 as written would reject S07/S09/S17. | D06 now names every allowed primitive with its owner spec; §4.1 row 3 requires a `place / goroutines / channels / sync / owner spec` table; the go-layers `sidecar` row names the pending-call mutex and per-call channels. |
| F02 | major | §7 T02, §10 DC02 | No check proved the ADR 0005 content, so F01 could regress silently. | T02 "proves" extended; DC02 gained a grep for `RunBounded`, `startMutex`, `stateMutex`, `scripted`, `pending-call`, `MemoryFileStore` in ADR 0005. |
| F03 | minor | §4.1 row 4 | "73 specs in sequence" is a count that will drift as specs are added/merged. | Left; harmless in an Options column. |
| F04 | minor | §9 Q03 | `.claude/rules/simple-code.md` still reads "except the existing `MemoryFileStore` mutex"; ADR 0005 is the "ADR explains why" exception, but a newcomer reads simple-code first. | Left open (not owned); closeout/docs pass may add a pointer to ADR 0005. |
| F05 | minor | §4.2 / Q06 | `make test-race` is not in 06-contracts §5 S02's Make list, only in S02 §4.9 (same wave). | Acceptable: S02 R21/D20 define it; Q06 already covers the drop-if-absent case. |

Checked and consistent: `runCommandForTest(t, command, standardInput, arguments...)` matches S02 §4 and 06-contracts §5; eight methods and error codes match 06-contracts §6; glossary Phase statuses match S03 `PhaseStatus`; owns cell (08-workflow) matches §5; docs only, no code, no hot-spot edits.

check_spec: ok

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| ADR 0005 scope (optional cross-spec) | D06, §4.1 row 3, T02, §10 check | ADR 0005 gets one scope line: it governs Go code only; the sidecar hosts' Node event loop (S15) and Python `asyncio` (S16) are outside it. T02 and the §10 grep list now check for `asyncio`. |

VERDICT: pass
