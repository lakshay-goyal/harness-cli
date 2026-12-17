# Slice 14: the same correct behaviour in both runtimes

Ledger: S06-016, 020 to 022, 024 to 034, 036 to 041, 086, 092 to 095, 106. Spec: S06 Part B part 1, Tests. Decisions: D42, D45, D68, D82, D117.
Base: the integration branch at the start (slices 1, 3, 4, 8 are in). Slice 6 is merged in before the gate: it also changes the Python
`entrypoint.py`, `errors.py`, the orchestrators and `compile-target/python/target.go`. Two parts, each with its own review and merge:
**14a** both runtimes (all ledger rows) · **14b** simulation and cost leftovers (D42, D68, D82).

## Facts (TS = internal/assets/typescript/project/src/forge, PY = internal/assets/python/project/common/forge_runtime; check the lines again)
- Reach: TS + `internal/assets/typescript/runtime` is the typescript product. PY is python, crewai and langgraph; langgraph builds its own
  graph on `WorkflowRun`, the others call `run_workflow_once`. agent-sdk (`run_agent.ts`) and n8n have their own engine.
- Trigger: `runTriggerNode` (TS run_node.ts:135) and `run_trigger_node` (PY run_node.py:114) return only `fired_at`. No step output is
  checked against its schema at run time. The generated trigger test repeats the code's own shape (`trigger_tests.ts`).
- Routes: only `check` nodes route. `openedSuccessors` (TS run_workflow.ts:201), `_opened_successors` (PY run_workflow.py:130). On success a
  node opens ALL its edges, so `log_failure` runs after a good `send_email`. The loop stops at the first error.
- Bindings: `readBinding` (TS run_node.ts:54), `_read_binding` (PY run_node.py:38) know no `?`.
- Failure notice: `notifyFailure` (TS run_workflow.ts:239), `_notify_failure` (PY run_workflow.py:149) know only `connector:`.
- Outputs live in memory only, so a resumed run starts again at the first step.
- Approval: `runHumanNode` (TS run_node.ts:226), `run_human_node` (PY run_node.py:189) save the step's inputs, without a hash.
- Shared cases: only `internal/assets/conformance/cron_cases.json` (read by TS). `make test-runtime` runs `node --test "**/*.test.ts"` and
  pytest. Templates (`*.test.ts.tmpl`) run only inside a product. Goldens: `tests/internal/services/build/testdata/golden/{typescript,agentsdk,n8n}`.
- A product carries a copy of its runtime. A fix reaches it only with the next build.

## 14a: behaviour, in both runtimes in the same change
1. Cases as JSON in `internal/assets/conformance/runtime_cases/`: small workflow, input, what each fake answers, expected order of steps, outputs,
   files and end. One TS test and one pytest read every file; a file that only one side can read fails. langgraph and crewai run them too.
2. Trigger gives `fired_at`, `run_id`, `run_date` (the workflow's time zone), `window_start`, `window_end`. The window starts at the end of the last
   run that succeeded, or one interval before `fired_at`. A resumed run keeps its first values. `TriggerOutput` is a published schema.
3. Every step output is checked against its schema; a wrong shape fails at that step and names the field.
4. `route(x)` for every step kind. On an error: save `{error_code, message, failed_node}` as that step's error output, open only the edge to `x`, and end
   the run as `failed` with the FIRST error, also when `x` fails too. On success the edge to `x` never opens. A step reachable both ways
   runs when its normal edge opens. Retries come first; the route opens once, after the last try. A budget stop or a cancel opens no route.
5. A binding that ends in `?` gives null when the field is absent. All others fail as today. The lint check of bindings knows the form.
6. Target `log:` appends one line (time, run id, step, error code, message without secrets) to `logs/failures.log`.
7. Each output goes to `runs/<run-id>/outputs/<node>.json`, atomic, with its hash in the run's own record. Resume loads finished steps and goes on after
   them. Missing file: the step runs again, but a write step never writes twice (idempotency store). Edited file: refused with a typed
   error that names the file. `runs/` and `logs/` stay out of git.
8. The approval holds the payload that the sending step will use, with its SHA-256. A different payload at the send stops with
   `approval_mismatch`, and nothing is sent. Old approval files without a hash are not accepted for a send; the text says approve again.
9. Lint (D45, D117): typescript, python, crewai and langgraph obey `stop` and `route`. n8n and agent-sdk give a warning that names the step
   until slices 19 and 22 wire it.

## 14b: leftovers
D42a a restarted run reads the same fixture row again, so a double post is found. D42b a fault that also hits the failure notice does not fail a
healthy workflow. D68 a write that timed out in an unknown state is carried to the next attempt. D82 merged calls of one model keep the "unknown" cost mark.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Runner of the shared cases in TS and Python; both count the same number of files |
| T2 | Trigger: five fields, time zone over midnight and a clock change, first run, after a failed run, after a good run, resumed |
| T3 | Wrong output shape fails at its source, for each step kind |
| T4 | Routes: success never runs `log_failure`; failure runs it exactly once; `x` fails too; retries; budget stop; cancel; check nodes as before |
| T5 | Optional binding: absent, null, present; a normal one still fails |
| T6 | `log:` writes one line, also from two processes, without a secret |
| T7 | Kill after each step, resume: finished steps are not called again (the news step after approval), no write twice; edited and missing file |
| T8 | Approve, change the saved payload, resume: `approval_mismatch`, nothing sent. Approved payload equals sent payload |
| T9 | Rendered products: typescript, python, crewai and langgraph run the cases; goldens updated only where the runtime changed |
| T10 | Lint: route on a non-check step per framework; `?` in a binding |

## Out of scope
L0-15 itself (25), intake words for `log:` (24), the n8n and Agent SDK engines (19, 22), whole-run proofs (18), cleaning old runs (31).
