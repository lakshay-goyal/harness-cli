# S62 built: Fix loop

`forge verify` can now hand a failing run to the builder for repair. When verify fails (verdict `fail`), the fix
loop picks the lowest failing node, gives the builder only the allowlisted evidence, writes the new body with S46's
writer, re-runs the failed layer and then the original request. It stops on a pass, or with a blocked report
`reports/blocked-<UTC>.json` and exit 7 when the tries or tokens run out, the builder repeats a body, or the
failure cannot be fixed by the builder.

## What was built
- Command flag `forge verify --fix-budget <n>` (0–10; not set = `FORGE_FIX_MAX_TRIES`). Two constructors:
  `newVerifyCommand(verifyService)` (S54 behaviour; `--fix-budget` above 0 is exit 2 `the fix loop is not
  available in this build`) and `newVerifyCommandWithFixLoop(verifyService, fixLoopService)`. Not registered yet:
  wire-wave-8 (S68) builds the service and registers the fix-loop constructor.
- `FixLoopService` with `RunFixLoop` (the feature function) and `VerifyUntilGreen` (configured tries; for S69).
  `NewFixLoopService(FixLoopDependencies, FixLoopSettings)` returns `ErrFixMisconfigured` naming the first nil
  dependency or a bad setting (relative project folder, tries outside 0–10, token budget outside 1000–10000000).
- `FixLoopRequest` (with `Validate`), `FixLoopOutcome`, `UseConfiguredFixTries`.
- Pure rules: `PickFixTarget`, `FixEvidenceFor`, `FixAttemptNotes`, `FixBodyHash`, `SummarizeBodyChange`,
  `FixTryAllowed`, `FixTokensForTry`, `FixBlockedReason`, `FixInfraRetryLimit` (2), `MinFixTokensPerTry` (1000).
- `config.LoadFixConfig()` for `FORGE_FIX_MAX_TRIES` (default 3, 0–10) and `FORGE_FIX_TOKEN_BUDGET`
  (default 200000, 1000–10000000).
- Four typed errors: `ErrFixBudgetExhausted` (7), `ErrFixBuilderUnavailable` (9), `ErrSavingBlockedReport` (1),
  `ErrFixMisconfigured` (1).

## Files by layer
| layer | file | what |
|---|---|---|
| config | `internal/config/fix_config.go` | env names, defaults, limits, `FixConfig`, `LoadFixConfig` |
| model | `internal/models/blocked_report.go` | `BlockedReport`, `FixAttempt`, `FixDiffSummary`, stop reasons, try outcomes |
| errors | `internal/apperrors/fix_errors.go` | the four errors of §4.8 |
| repository | `internal/repositories/blocked_report_repository.go` | `BlockedReportRepository.SaveBlockedReport` (Owns extension, §9 Q05) |
| service | `internal/services/fix_loop_service.go` | interface, request, outcome, dependencies, constructor, `RunFixLoop` and below it each step: verify with infra re-runs, load inputs, one try, builder run, answer check, write and re-verify, record, save blocked |
| service | `internal/services/fix_loop_service_guards.go` | `FixLoopRequest.Validate`, wiring checks, `FixTarget` + `PickFixTarget`, evidence, hashes, line diff, error classifiers |
| service | `internal/services/fix_budget.go` | `FixBudget`, `FixBudgetUsage`, the budget rules and the blocked sentence |
| command | `internal/cli/verify_command.go` | `--fix-budget`, both constructors, the fix and blocked lines |

Spec §5 also lists `fix_loop_service_try.go`, `fix_loop_service_target.go` and `fix_loop_service_evidence.go`.
D39 puts a feature's service code in its service file plus its guards file, so they are merged there. Every §4 name
and signature is unchanged.

## Rules
- **Start.** `FixLoopRequest.Validate` checks S54's request and the tries (0–10 or `UseConfiguredFixTries`), then
  verify runs once with the request unchanged.
- **Only a fail is repaired.** A pass returns at once (0 tries). A blocked verdict, a missing input or any other
  error returns unchanged. Tries 0, or a fail without a report, returns S54's `ErrVerificationFailed` (exit 6).
- **Infrastructure.** `ErrVerificationInfrastructure`, a builder call error, an `error` stop or an unknown stop
  re-runs without using a try, at most 2 times in the whole loop; then exit 9 (`ErrVerificationInfrastructure`
  unchanged, or `ErrFixBuilderUnavailable`).
- **Target.** The first layer L0..L4 whose effective status is `fail`: L0 is never fixable; L1 first failing node;
  L2 first failing edge (node of its first failure with one, else `From`); L3 first named node's failures; L4 first
  covering node with a body, evidence `criterion <id>` + intent text. A node not in the spec or without a body
  blocks at once with `not_fixable`.
- **Try.** Before each try the tries and tokens are checked (tries first; fewer than 1000 tokens left stops). The
  builder gets S46's request (read-only tools, the node's own paths, `node_body` schema, fresh session) with
  `TokenBudget` = min(profile budget, tokens left; a profile budget ≤ 0 gets the tokens left) and `BuildNodePrompt` holding ≤ 10 failures (200/500 rune cuts)
  plus earlier tries' outcomes and the last answer problem. Tokens of every run count.
- **Answer.** `max_turns` / `budget` stops and invalid answers count a try and write nothing. Leading builder
  marker lines are dropped from the starting body and from the answer before hashing, diffing and writing (an answer
  that is only the marker is `invalid_answer`). An answer whose `FixBodyHash` matches the node's starting body or an
  earlier try for that node is `repeated_fix` and stops.
- **Write and re-verify.** The body is written with the spec-hash marker; verify re-runs with `TopLayer` = the
  target layer (skipped when it is the request's top layer), then the original request. The try is `passed`,
  `still_failing` (the target node still has a failing result in its layer of the newest report: its L1 node result,
  an L2 edge from it or naming it, an L3 failure naming it, an L4 criterion it covers) or `moved_on`.
- **Blocked.** The report is saved; on a full run one audit entry `fix_loop_blocked` (subject `verify`, by
  `forge`) is added, `BlockPhase` is never called (S54 already blocked the phase). Then `ErrFixBudgetExhausted`.
- **Cancel.** A done context (checked at the top of every loop pass, so a verify run that finished during a cancel
  never leads to a blocked report) or an `aborted` builder stop returns `ErrVerificationCancelled` (exit 10).
- **Run id.** A random source that fails is S46's `ErrPreparingBuild` (exit 1), not `ErrFixBuilderUnavailable`.
- **One range rule.** `services.ValidateFixTries` holds the `--fix-budget` range (0 to `config.MaxFixTriesLimit`)
  and its message; the command and `FixLoopRequest.Validate` both call it.
- **Logs.** One info line per try (node, layer, try, outcome, tokens), one warn line on a block (stop reason,
  report path), and one error line before every load, write or audit error is returned; never prompts, bodies or
  failure messages.
- **Output.** Text mode prints S54's report of the last run, then `fix loop: <used> of <max> tries used,
  <tokens> of <budget> tokens` when a try ran, then `blocked report: <path>` when one was saved. `--json` prints
  S54's JSON only.

## Data on disk
- Writes `reports/blocked-<UTC yyyy-mm-ddThh-mm>[-n].json` (2-space indent, final newline, `-2` … `-99`).
- Writes `src/nodes/<id>/body.ts` and, for llm nodes, `prompts/<id>.md` through S46's writer.
- Appends `fix_loop_blocked` to `.forge/audit.jsonl` on blocked full runs.

## How to try it
```bash
go test ./internal/config/... ./internal/apperrors/... ./internal/repositories/... ./internal/services/... \
  ./internal/cli/... -run 'Fix|Blocked|VerifyCommand|VerifyUntilGreen|PickFixTarget' -v
```
The flag reaches the binary once S68 wires `newVerifyCommandWithFixLoop`; the e2e rows T35 and T36 are handed to S68.
