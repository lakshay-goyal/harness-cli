# S16 review (fresh context)

Checked against 05 §3/§4/§6/§8, 06-contracts §6, 08-workflow S16 row (wave 2, deps S07 and S09 in wave 1, Owns
`sidecars/python/**`), REFINEMENTS S15/S16, S09 §4.1–§4.6 wire facts (incl. transcript 02 params and `ErrorData()`), S08
(8 tools, decision fields), S07 §4.3 events, S17 §4 (`omitempty` on `max_turns`/`token_budget`, D18), and S01 D06 (ADR 0005).
Behaviour matches S15 point by point (codes, messages, stop reasons, gate flow, caps, `schema_version` on events).
§5 stays inside Owns (+ built note).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | block | §4.4 types and validation, §4.3 `QueryOptions`/`UsageTracker`, §4.6, R19 | Same as S15 F01. The host required `working_directory`, `max_turns` and `token_budget`, which S09 marks optional and transcript 02 omits, so R27/T24 could not pass, and S17 (`omitempty`) would get -32602 whenever a limit is 0. | Only the five S09-bold fields are required. `max_turns` and `token_budget` are absent or > 0, and `working_directory` is absent, `""` or absolute. `QueryOptions.max_turns`/`cwd` and `UsageTracker(token_budget)` accept `None` (no host budget), and §4.6 sets `max_turns`/`cwd` only when given. E14 and T11 add the five-field request. |
| F02 | minor | R18 | As S15 F02: a missing `capture` counts as false (S09 marks it required). This is harmless and identical in both hosts. | Left, to keep the hosts identical. |
| F03 | minor | D15, D16 | The host uses asyncio tasks (one per run or fork) and cancellation. ADR 0005 (S01 D06) is Go-only and does not mention host-side concurrency. That is acceptable, since the protocol needs abort while a run waits. | cross-spec (optional): S01 could add one ADR 0005 line saying the sidecar hosts' own event loops (Node, asyncio) are outside its Go scope. |
| F04 | minor | §4.9 | "rule `sidecar_fail_closed`" is internal only and never reaches the wire (the `gate_decision` payload has no rule). | Left. |
| F05 | minor | R21 | Optional `working_directory` on `agent.fork` is not in S09 §4.2 (allowed as an extra param; S17 does not send it). | Same cross-spec note as S15 F04 (S09 docs). |

Cross-check with S15: S16 D20 (the gate gets the full tool input) contradicted S15 §4.8, which applied the 32 KiB cap to `input_json`.
S16 is right, because S08 reads `file_path` from the input. S15 was fixed in this pass (S15 review F06).

VERDICT: pass
