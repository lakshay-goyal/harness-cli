# Slice 3: honest simulation result

Ledger: S06-015, S06-042 to S06-048, S06-085, S06-089, S06-104. Spec: S06 Part B, "Part 2". Depends on nothing.

## Facts
- `internal/assets/typescript/runtime/sim/run_simulation.ts`: the summary always gets `completed` and exit 0 (`:411`), also the
  `simulation_finished` event (`:799`); abort is `:863`, exit codes `:100`, printed line `completedLine` `:266`. Types:
  `simulation_types.ts:140-164` (`FireFailure`, status). `run.failures`, `run.firesSucceeded` hold the counts.
- Go: `internal/services/simulate/simulation_service.go`: exit constants `:44`, `judgeHarnessRun` `:365`,
  `describeSimulationHarnessProblem` `:391`, `describeSummaryProblem` `:451`, `buildAssertionLayer` `:471`.
  `ledger_assertions.go:372` `evaluateBuiltInAssertions` (3 checks). Constants: `verifymodels/simulation.go:49`, summary `:85`.
- The text reaches the user through `simulatemappers/simulation_mapper.go:43,63` and `simulate_command.go:100,155`.
- There is no Python simulation. That is part 5 of S06 (slice 18), not here.

## Behaviour
1. New built-in check `runs_succeed`: every planned run without an injected fault must succeed. A run with an injected fault
   may fail, as today. A run that waits for approval is counted separately, and in a simulation waiting is also a failure.
2. When planned runs failed, the generated project writes `status: "failed"` in summary and event, and exits 4. Exit 1 stays
   "aborted", 2 stays "refused". Both sides change in this slice.
3. Go maps exit 4 to a normal failure of the phase (not `error_infra`), and evaluates the summary. A summary `failed` with
   exit 0, or `completed` with exit 4, is a harness problem. A summary that says `completed` while its failures show a failed
   planned run still fails `runs_succeed` (Go does not trust the label).
4. Message: "Failed: 0 of 24 runs worked. First problem: step `fetch_news`: <error code>: <text>." Equal failures (same step,
   code and text) are grouped: "24 runs failed for the same reason".
5. No phase, status or bench output calls such a simulation passed. The simulate command exits with the existing failed-phase code.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | TypeScript: a workflow whose steps always fail: exit 4, `failed`, "0 of 24" |
| T2 | TypeScript: failures only in runs with injected faults: exit 0, `completed` |
| T3 | TypeScript: an unanswered approval: counted apart, exit 4 |
| T4 | Go: exit 4 with a matching summary fails the phase, names step, code and text, groups equal failures; two reasons give two groups |
| T5 | Go: label and exit code disagree: harness problem. `completed` with failed planned runs: failed check |
| T6 | Go: exit 1 and 2 as before. Command output shows "0 of 24" and the exit code |

The test in `run_simulation.test.ts:457-466` asserts that failing runs give exit 0. The spec reverses that rule, so this test is
rewritten to the new rule, not removed.

## Out of scope
Runtime fixes (slice 14), proof runs and `--proof` (slice 18), Python.
