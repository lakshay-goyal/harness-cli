# S15 review (fresh context)

Checked against 05 §3/§4/§6/§8, 06-contracts §6, 08-workflow S15 row (wave 2, deps S07 and S09 in wave 1, Owns
`sidecars/typescript/**`), REFINEMENTS S15/S16, and the wire facts in S09 §4.1–§4.6 (envelope, hello first, 8 MiB,
5 s gate, 2 s shutdown, error codes, transcript 02 params, `ErrorData()`), S08 (8-tool catalog, decision fields),
S07 §4.3 (event types and payload field names) and S17 §4 (`omitempty` on `max_turns`/`token_budget`).
Event types and payloads match S07 exactly. §5 stays inside Owns (+ built note).
Known items: S09 does expose `error.data` (`ErrorData()`, S09 §4.6 errors table), so that is resolved. No goroutine rule applies (TS).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | block | §4.4 types and validation, §4.5, R19 | The host required `working_directory`, `max_turns` and `token_budget`, but S09 §4.2 marks them optional, and S09 transcript 02 sends `agent.run` with only `run_id, phase, profile_name, prompt, model`. The host would answer -32602, so R27/T24 (replay every transcript) could never pass. S17 also omits `max_turns`/`token_budget` when 0 (`omitempty`). | Only the five S09-bold fields are required. `max_turns` and `token_budget` are absent or > 0 (absent: no `maxTurns`, no host budget), and `working_directory` is absent, `""` or absolute (absent: no `cwd`). §4.5 sets `maxTurns` and `cwd` only when given. R19 applies only when a budget is given. E14 and T09 add the five-field request. |
| F02 | minor | R18 | S09 makes `capture` a required result field. The host treats a missing `capture` as false, so `{allow:true}` alone is allowed. This is harmless (an explicit allow) but looser than the schema. S16 R18 is the same. | Left, to keep both hosts identical. A future tightening must change S15 and S16 together. |
| F03 | minor | §4.8 step 2 | "Their `rule` is `sidecar_fail_closed`", but the host never sends a rule (the `gate_decision` payload is `{tool_name, decision, reason}`, and S08 has no such constant). | Left; it is internal wording only. |
| F04 | minor | R21 | `agent.fork` accepts an optional `working_directory`, which is not in S09 §4.2's params. It is allowed (params ignore unknown keys), and S17 D18 does not send it. | cross-spec: S09 may list `working_directory` as an optional `agent.fork` param in `agent.fork.params.schema.json` (docs only). |
| F05 | minor | Q01 | `num_turns` is not on the wire, so S07's `AgentRunResult.NumTurns` stays 0 through sidecars. | Left open (owned by S09's result schema). |
| F06 | major | §4.8 step 1, D21 | §4.8 applied the 32 KiB input cap to the gate request (`input_json`), contradicting E43 ("gate still gets the full input") and S16 D20. A large `Write` would reach S08 without `file_path` and always be denied, and the two hosts would behave differently. | The cap now applies only to the `tool_call` event; the gate always gets the full input (D21 and §4.8 reworded). |

VERDICT: pass
