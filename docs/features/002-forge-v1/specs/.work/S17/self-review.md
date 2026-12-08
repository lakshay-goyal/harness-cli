# S17 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §4.1 | 06-contracts §5 S17 constructor takes a running client; impossible with S09 Start(handlers) | D01 + Q05: SidecarStarter param, name/decider kept; orchestrator updates 06 |
| F02 | major | §2/§4.3 | AgentRunRequest has no phase but hosts and gate require it | D03/§4.4 profile→phase, no deploy; Q01 |
| F03 | major | §2 | coordinator facts: hosts send no usage/run_started/run_finished, partial result in error.data, gate_decision from hosts, launch commands, absolute working_directory | R12/R13/R18/R19, D05/D07/D09/D15/D18, §4.5, §4.6, E20/E21, T16/T17, Q07/Q08 updated |
| F04 | minor | E08/R23 | unclear wording | rewritten |
| F05 | minor | T33 | goroutines in a test | needed for -race; D13 cites decisions.md D06 |
Owns check: only internal/adapters/{sidecar_core_adapter,core_adapter_factory}* + built doc. No hot spot edited. Depends only on S07/S08/S09 (wave 1) §4 names; S15/S16 facts used only as host contract assumptions (Q07).
check_spec re-run after fixes: ok.
