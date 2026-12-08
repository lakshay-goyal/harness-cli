# S09 self-review (against .claude/agents/spec-reviewer.md, 05, 06, 08)
| id | severity | section | problem | fix / note |
|---|---|---|---|---|
| F01 | minor | §3 D12 | logging inside internal/sidecar (not a service) | sourced: 05-architecture §4 requires stderr forwarding to Forge's logger; logger is injected via ProcessSpec, nil = discard |
| F02 | minor | §3 | research.md proposed -32005 for Go-side request timeout | dropped: handlers run inline on the reader goroutine (05 §6 "one reader goroutine"); the 5 s timeout is the host's (06 §6); codes stay exactly 06 §6 |
| F03 | minor | §4.2 | gate params schema must match S08 §4.2 (`input_json`, `rule`) | aligned (same writer); `run_id` added for S17 to bind the call to its run |
Checked: Owns only; no hot spots; 06-contracts §5 S09 names kept (Client.Call/Capabilities/Close, Handlers, Start, ProcessSpec) with
additions (Client.Hello, ProcessSpec.ShutdownGrace/MaxLineBytes/Logger); every R has a T row; every error path has a row; decisions sourced
(research URLs from research.md); no SDK names used (Go side is SDK-free); Go tests need no Node/Python (fake via TestHelperProcess).
VERDICT: pass (check_spec ok)
