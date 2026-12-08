# S17 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §4.2, R23 | `registerRun` made the run visible to handlers before `Run` emitted `run_started` without `stateMutex`; a host `agent.event` naming the new run id could call the sink concurrently with `run_started`, breaking R23 ("no two sink calls for one run at once") and `go test -race`. | `run_started` is now emitted inside `registerRun` while `stateMutex` is held (§4.2 text, R23); new E47, covered by T32. |
| F02 | major | D09, Q08, T16 | (R2 cross-spec item) Q08 said S09 does not keep `error.data`; S09 R10/§4.8 now provides `Data` + `ErrorData()` on the four remote errors. | D09 cites S09 R10/§4.8; Q08 closed; T16 uses S09's real errors with `Data`; R18 maps the decoded `data` to session id, usage, final text and structured output; the data never enters `Error()` text or events beyond those fields. |
| F03 | minor | Q05 | 06-contracts.md §5 S17 already shows the `SidecarStarter` constructor (06-contracts.md:301). | Q05 closed. |
| F04 | minor | §3 | Decision ids are out of order (D15, D18, D16, D17). | Left: cosmetic. |
| C01 | check | D13 | ADR 0005 (S01 D06, §4.1 row 3, T02) names `startMutex` and `stateMutex`; S17 §4.1 uses exactly those names. | OK. |
| C02 | check | §4.3, §4.6 | Wire facts match S09 §4.2 (params/result names, `_json` suffix, `input_json`, optional target_path/effect_class), S15/S16 (hosts never send run_started/usage/run_finished, do send gate_decision, partial result in error.data for -32002/3/4, absolute working_directory, entry files `bin/forge-sidecar.mjs` and `forge_sidecar/__main__.py`, `.venv/bin/python` else `python3`), S08 (`ToolCallRequest`/`ToolCallDecision`, seven profiles, `AllowAllToolCallDecider`/`DenyAllToolCallDecider` in testutil) and S07 (`AgentRunRequest`, `Usage`, event data structs, `NewErrCoreUpstream`, `NewScriptedCoreAdapter`, `CoreConfig`). | OK. |
| C03 | check | §5 | Only files in the Owns cell `int/adapters/{sidecar_core_adapter,core_adapter_factory}*` plus the built/ doc. No errors file (D11). | OK. |
| C04 | check | safety | Fail closed: every gate decode/mismatch is a deny; no profile maps to `deploy`; host events are data, forbidden types rejected. | OK. |

VERDICT: pass
