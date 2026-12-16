# Review of slice 3 (e9f1652..3620dce): 1 blocker, 2 majors, 5 minors. Not fixed yet.

Worktree `../harness-cli-worktrees/012-03-honest-simulation`. Probes: `/private/tmp/claude-501/s/280198371554/scratchpad/` (`ts/runtime/sim/probe_*.test.ts`, `probe_test.go`, `overlay.json`).

| Id | Severity | Place | Problem | Fix |
|---|---|---|---|---|
| F01 | blocker | `run_simulation.ts:668,679,751`, `ledger_assertions.go:429` | An injected timeout on a write with `replay: unsafe` ends in the same correct stop as D41, but is counted as a real failure. Hourly workflows fail for seeds 1 to 10 | Extend the D41 excuse to timeouts on both sides (D57). One TypeScript and one Go test |
| F02 | major | `ledger_assertions.go:409`, `verify_service.go:646`, `pipeline_service.go:496` | A monthly schedule has no run in the fixed 7 days: "0 of 0 runs worked", verify cannot pass | D58 |
| F03 | major | `run_simulation.ts:846`, `run_workflow.ts:239`, `secret_hiding_reader.go:26` | TypeScript cuts text (300, 500) before Go hides `.env` values, so the start of a key survives and can reach the judge prompt | Also hide a text that ends in the first 6 or more characters of a secret. Test at both cuts |
| F04 | minor | `ledger_assertions.go:622,646` | A doctored summary can disagree with the transcript or the planned count | Compare both |
| F05 | minor | `ledger_assertions.go:429` | With faults off, a failure labelled as fault-caused is excused | Excuse nothing when faults are off |
| F06 | minor | `run_simulation.ts:668` | A wrapped injected error (`cause`) counts as real in TypeScript, not in Go | Follow the `cause` chain |
| F07 | minor | built notes S35:18, S44:4 | Old rule in the text | Use the D34 wording |
| F08 | minor | `simulate_command.go:93`, `run_simulation.test.ts:420,813,934,1085,1108` | Long comment line, old wording | Reword |
