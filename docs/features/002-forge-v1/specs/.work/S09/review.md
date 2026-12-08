# S09 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R10, §4.8 | The typed remote errors kept only method and message, so `error.data` was lost. S15 R14/D12 and S16 D09 put the partial `AgentRunResult` in `data` for -32002/-32003/-32004, and S17 D09 reads it through `ErrorData() json.RawMessage` (S17 Q08). Without it, failed runs lose their session id and cost. | Fixed: `ErrSidecarRunAborted`, `ErrSidecarUpstream`, `ErrSidecarBudgetExceeded`, `ErrSidecarCallFailed` gain `Data json.RawMessage` and `ErrorData() json.RawMessage` (raw bytes, nil when absent, never in `Error()` or logs). R10, §4.8, new E31, T16 updated. |
| F02 | major | R18, §4.7, T01 | `loadSidecarConfigWith` took its own `lookupEnvironment` and parsed the duration itself, instead of S02's shared readers (S02 §4.6, D13; REFINEMENTS REVIEW FLAG line 39). | Fixed: reads `FORGE_SIDECAR_HOME` with `readEnvOrDefault` and the timeout with `readDurationEnvOrDefault`; the injection keeps only `executablePath`, `isDirectory`, `workingDirectory`; tests use `t.Setenv`. R18, E27 and T02 now name S02's exact reason `must be a positive duration such as 30s` (coordinator item R1). |
| F03 | major | D10 | Wire names (`output_schema_json`, `structured_output_json`) differ from S07's json tags (`output_schema`, `structured_output`), and neither spec said so. | Fixed: D10 now states the difference and that S17 owns the wire structs and maps (S07 D02, S17 D12). S07 D02 got the matching note. |
| F04 | minor | §9 Q05 | Said `-race` is not in `make verify`; S02 R21/D20 adds `make test-race` to `verify`. | Fixed: Q05 marked resolved by S02. |
| F05 | minor | D12 | The `sidecar` package logs (stderr at debug, protocol warnings at warn) although logging is a services job. | Kept: 05-architecture.md §4 asks for stderr forwarding at debug; the logger is injected through `ProcessSpec.Logger`, params/results are never logged. |
| F06 | minor | §4.8 | `ExitStatus` field type not given. | Kept for the writer: use `int` (`-1` when killed by a signal). |

Checks done: methods, params and error codes match 06-contracts §6 (no -32005); exit codes 1/2/9/10 match §3; env vars match §4; concurrency (one reader goroutine, write mutex, pending-map mutex, per-call channel) matches ADR 0005 as S01 D06 lists it; package holds no agent/claim knowledge (wire structs left to S17); `gate.decide_tool_call` result `allow, capture, rule, reason` matches S08 §4.2; hosts deny on gate timeout/error (§4.1, transcripts 03/04). §5 files inside S09 Owns (+ built doc). Every requirement has a test row; every error path has one.

Cross-spec: S17 must update Q08 / D09 to say S09 now provides `ErrorData()` on the four remote errors (no longer "until S09 adds it").

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| transcript 06 method (R-major cross-spec) | §4.1, §4.6, D15, E32, T24 | `06_capability_not_supported.json` now sends the reserved `test.not_a_capability` (no host announces it; hosts answer -32001, an explicit exception to "unknown methods are -32601"). S31's Python `text.extract` no longer breaks S16 T24. E26 (Go client refusing a call missing from capabilities) still uses `text.extract` against a host without it, which stays valid. |
| optional agent fields (docs, minor) | §4.2 | `agent.fork` lists optional `working_directory`; a note says `working_directory`, `max_turns`, `token_budget` are optional on `agent.run`/`agent.fork` (matches S15/S16). |

VERDICT: pass
