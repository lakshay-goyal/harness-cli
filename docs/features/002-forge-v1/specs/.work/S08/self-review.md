# S08 self-review (against .claude/agents/spec-reviewer.md, 05, 06, 08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §4.2 | `GatePhaseDeploy` duplicated `models.PhaseDeploy` (project_state.go:23) — "no second way" | removed; D17 says compare with `string(models.PhaseDeploy)` — fixed |
| F02 | minor | §3 D17 | `ResolveExistingPath` does filesystem reads in `services` | justified in D17 (Owns has no storage file; metadata only); injected so tests fake it |
| F03 | minor | §3 D06 | wording did not match §4.4 table | rewritten to match the table — fixed |
| F04 | minor | §6 E06 | stray "?" in case text | fixed |
Checked: every file in §5 is inside the Owns cell; no hot-spot file touched; depends only on S02 seams named in 06-contracts §5 S02
(ListFiles) and S02's yaml codec (Q08); 06-contracts S08 names kept (AgentProfile fields, ToolCallRequest, ToolCallDecision,
ProfileRepository.FindProfile/ListProfiles, ToolGateService.DecideToolCall) — only fields/methods added; satisfies S17 ToolCallDecider;
every decision has a source or is in §9; every R in §7; error paths have rows (T04, T05, T10–T15, T19, T21, T22); SDK names cited from
official docs. Wire names (`input_json`, `rule`) must match S09's schema — S09 written by the same writer next.
VERDICT: pass (after fixes; check_spec re-run ok)
