# S16 self-review (against .claude/agents/spec-reviewer.md and 05/06/08)

Fixed:
- major: spec pointed at S15 (same wave) for the request example, gate example and error table → all inlined.
- major: research R3 said 16 MiB + fatal overrun; S09 fixed 8 MiB and transcript 07 requires keep-serving → D14 records the change.
- minor: T17 referenced S15 §4.8 → §4.9 of this spec.

Checked, no problem:
- Wire names follow S09 §4.2; no allowed_tools, permission_mode default, setting_sources [], Bash/Agent rejected (S08 D12/D19).
- capabilities.py registry exists so S31 adds one entry (08-workflow.md:54); text.extract → -32001 until then (transcript 06).
- Only sidecars/python/** + built note; no Makefile; no e2e written (handed to S20 wave_02_e2e_test.go).
- T13 uses importorskip: reported as skipped/NOT RUN, never passed (AGENTS.md §8.5).
Left open: Q01 num_turns not on the wire; Q05 interpreter choice for S17.
