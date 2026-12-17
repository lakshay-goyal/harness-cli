# Second review of slice 3 (3620dce..924e435): 0 blockers, 2 majors, 6 minors

Copies and probes: `/private/tmp/claude-501/s/280198371554/scratchpad/review-03-2/`. No real failure is hidden by the new excuse.

| Id | Severity | Place | Problem | Fix |
|---|---|---|---|---|
| R01a | major | `simulation_service.go:521,715`, `secret_hiding_reader.go:58` | Whole values are hidden before starts. With the values `live` and `sk-live-51Habc...` a cut text keeps most of the key: `sk-[REDACTED]-51Habcdef` | Starts first, then whole values. Test with two values, also one value that is the start of another |
| R01b | major | `agent_file_tools.go:307,449` | `read_project_file` and `grep_project` never hide starts | One shared helper in `secret_redaction.go` (starts, then values), used in every place |
| R02 | major | `simulation_window_test.go:24` | 15 runs for a schedule with one; the layer fails and no test notices. A wrong count would fail every monthly workflow | One planned run; `runs_succeed` and `no_lost_items` must pass. Add a monthly shadow run |
| R03 | minor | `run_simulation_honest.test.ts:655`, `ledger_assertions.go:442` | A wrapped injected error passes in TypeScript and fails in Go | TypeScript adds the fault's text to the message when it is missing; Go test |
| R04 | minor | `run_simulation.ts:627` | A timeout at an unsafe write and then a kill fails a correct workflow. Rare: write is the first call and the seed is at or above the run count | Slice 14 (D68) |
| R05 | minor | TypeScript excuses | 6 mutations survive: key, `unresolved` reason, cause chain of the kill, starts in `summary.Error` and `fault.message`, backslash guard | Add cases |
| R06 | minor | `simulation_service.go:427`, `run_simulation.ts:677,700` | `WindowMoved` is never read; the search for the unresolved error is written twice | Show or remove it; one helper |
| R07 | minor | `S44-l3-simulation-service.md:53,61` | Rules are missing: moved window, D57, faults off, count comparison, hiding starts | Add |
| R08 | minor | cut after a backslash, in an emoji, in `ä` form | A start can be left over. Very rare | Note in the helper's comment |
| R09 | minor | `simulation_service_test.go:518` | `if testCase.name == ...` | A `request` field in the table: `SimulateRequest{Window: "1h", ExplicitWindow: true, Seed: 1}` |

## Re-check of c7f95ceb: R01 to R03 and R05 closed, 1 new major, 1 minor to fix

| Id | Severity | Place | Problem | Fix |
|---|---|---|---|---|
| N01 | major | `live_probe_service.go:171`, `simulation_service.go:502-511,690-692`, `secret_hiding_reader.go:48-51` | `HideSecrets` also masks names that nobody cut: with the value `github_pat_...`, the connector `github` is masked, the probe fails with `bad_report`, and `read_sheets` becomes `read_[REDACTED]` | Complete texts (JSON before parsing, names, codes, keys): `RedactSecretValues` only. Texts that can be cut: `HideSecrets`. A start of only lower-case letters is an ordinary word and stays (D72) |
| N02 | minor | `run_simulation.ts:658` | "(caused by: ...)" comes after the cut, so a key start is no longer at the end | Fault text first, cut message last |
| N03 | minor | a step that wraps the deliberate stop in its own error | Fails with exit 4. Rare, documented in S44 | Accepted |

## Re-check of 835a90b6: N01 and N02 closed, 1 major (tests only), 4 minors

| Id | Severity | Place | Problem | Fix |
|---|---|---|---|---|
| P01 | major | `live_probe_service.go:173`, `simulation_service.go:507,509-511,691-693`, `secret_hiding_reader.go:49-52` | No test fails when these lines use `HideSecrets` again | Probe test with `X_API_TOKEN=google-sheets-key-Ab12`; names with a sign for the other lines |
| P02 | minor | `ledger_assertions.go:582,632` | A key is shortened to 15 characters before hiding. Older than this slice | Hide whole values first, then shorten |
| P03 | minor | `secret_redaction.go:98` | A long start of only lower-case letters stays visible (15 of 16 characters of a Gmail app password) | D79 |
| P04 | minor | `HideSecrets` | A name with a sign at the end of a text can still be masked when a value starts with it | Accepted: only shown text, never a check |
| P05 | minor | `S44-l3-simulation-service.md:65,75` | Old message form and old helper rule | Correct |
