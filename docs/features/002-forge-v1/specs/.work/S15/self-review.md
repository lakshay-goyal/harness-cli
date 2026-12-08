# S15 self-review (against .claude/agents/spec-reviewer.md and 05/06/08)

Fixed:
- major: R16 sent -32003 for aborted runs whose SDK threw (contradicted R14/D12 and transcript 05) → R16 now uses the R14 codes; abort reasons defined in §4.3.
- major: gate timeout and shutdown wait were not injectable, so T15/T21 would need 5 s / 1 s real waits → constructor params added.
- minor: T08 crash scenario was not reachable (runAgent never rejects) → `version` getter throws during hello.
- minor: T24 skip rule unclear → skipped transcripts are named, never silently passed.
- minor: T28 pointed at forge_e2e_test.go (hot spot) → wave_02_e2e_test.go owned by S20.

Checked, no problem:
- Wire names follow S09 §4.2 (output_schema_json, structured_output_json, input_json, phase, run_id); S07 json tags differ (output_schema / structured_output) — the S17 adapter maps; recorded in final report.
- No allowedTools, permissionMode default, settingSources [], Bash/Agent rejected (S08 D12, D19).
- Only sidecars/typescript/** + built note changed; no Makefile/app.go/root_command.go.
- Every decision has a source; every R has a T row; no e2e written (handed to S20).
Known risk left open: Q01 num_turns not on the wire; phase in gate params relies on Forge filling agent.run phase.
