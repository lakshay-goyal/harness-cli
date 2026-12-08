# S84 self-review
- Every R01-R14 appears in §7 (T01-T18); error paths E06-E10, E16-E19 have rows.
- Owns respected: only lint_test_index* and spec_lint_service_inputs* (new file _testindex); no S12/S23/S47 file changed.
- Open risk: Q01 (llm/agent/branch coverage), Q02 (empty list vs absent key in S23), Q03 (stale detection).
- check_spec: ok.
## Revision 1
- Q01 closed: llm (eval set), agent (trajectories), branch (all outgoing edge tests) count as tested; id stays L1:<node> to match S47.
- New constructor deps: EvalRepository (S40), AgentTrajectorySource (S41). Header Depends adds S40, S41, S43 (Q07).
- Fail closed kept: no artifact => empty list reported; unreadable => error; edge cases E22-E33, tests T03a-T03d added.
- check_spec: ok.
