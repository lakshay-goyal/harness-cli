# S07 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major (also coordinator, R1) | §2 R02, §4.6, E15–E17, T05–T06 | `core_config.go` added its own private `readTrimmedEnvOrDefault` and trimmed values, instead of S02's shared readers (S02 §4.6 `readEnvOrDefault`, `readChoiceEnvOrDefault`); a second env reader in package `config` breaks "one way" and REFINEMENTS REVIEW FLAG (line 39). | Fixed: R02 and §4.6 now use `readChoiceEnvOrDefault(CoreEnvName, DefaultCore, allowedCores)` and `readEnvOrDefault`; no private reader; values are not trimmed (same as S02); blank script check uses `strings.TrimSpace`. E15/E17 and T05/T06 updated to match. |
| F02 | major | §3 D02 | D02 said the sidecar receives these json tags (`output_schema`, `structured_output`), but S09 D10 puts `_json` names on the wire and S17 D12 maps them. Readers of S07 would build the wrong wire. | Fixed: D02 now says S07's tags are for scripts and `.forge/` files; the wire uses S09's `_json` names and S17 maps (cites S09 D10, S17 D12). |
| F03 | minor | §9 Q06 | The scripted adapters' mutex was "should be listed in ADR 0005". | Resolved: S01 D06 / §4.1 row 3 names "the scripted adapters' use-counter `sync.Mutex`" and S01 T02 checks it. Q06 updated; REFINEMENTS flag line 36 is closed. |
| F04 | major (coordinator, R1) | §9 Q08, §4.7, T16 | `AddBuildCost` lost-update risk under parallel runs was left open; T16 also shared one non-thread-safe `RecordingEventSink` across `RunBounded` workers (a `-race` failure). | Fixed: Q08 closed by S03 D23 (PhaseService and EventLogService used by one goroutine at a time; fan-out buffers events per worker and forwards after `RunBounded`); §4.7 says so; T16 gives each worker its own sink. |
| F05 | minor | §7 T33 | e2e row lives in `tests/e2e/wave_01_e2e_test.go`, not owned. | Kept: explicitly handed to wire-wave-1 (S11), per 05-architecture §3.3. |
| F06 | minor | §7 T16 | Adapter test (package `adapters_test`) uses `services.RunBounded`; `services` imports `adapters`. | No cycle: external `_test` package may import both. Kept. |

Checks done: names vs 06-contracts §5 S07 (match + D01 refinements); env vars match 06-contracts §4; exit codes 2/9/1/3 match §3; S02 names used (`AppendFile`, `RunBounded`, `ErrDiskFull`, `FixedClock`, `DiscardLogger`, config readers) exist; S03 `AddBuildCost(costUSD float64) error` matches S03 §4; §5 files all inside S07 Owns (+ built doc); concurrency only in `internal/adapters` (ADR 0005); logging only in `EventLogService`; adapters import stdlib + internal only (T02); every requirement and error path has a test row. Safety: redactor before store, marker on broken redaction, session id pattern stops path escape, judge adapter has no session access.

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| outcome_check event type (R10 cross-spec) | R16, §4.3, §4.5, D23, E38, E39, T03, T07, T34 | Added `EventTypeOutcomeCheck = "outcome_check"` as the twelfth type and `OutcomeCheckPayload{Assertion, Passed, Message}` (json `assertion`, `passed`, `message`, the names S54 §4.4 uses). Scripts may not contain it (§4.5 rule, D23). R16/T03 now say twelve; T34 proves `Emit` accepts it. |
| S02 env readers and Q08 (R1 cross-spec) | R02, §4.6, §4.7, Q08 | Checked only: already applied (`readChoiceEnvOrDefault` for `FORGE_CORE`; Q08 resolved by S03 D23). No change. |

VERDICT: pass
