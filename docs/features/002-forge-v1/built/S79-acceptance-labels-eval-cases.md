# S79 · Acceptance labels become eval cases: what was built

In a simulation, the TypeScript runtime now records each node's input in a judge-only file. `forge eval labels`
then turns each acceptance label (S49) into an S40 eval case of the llm node behind the labelled output. Each case is
marked as user-labelled and never duplicated, held-out cases stay in the judge-only folder, and the command is safe
to run again.

## Command
`forge eval labels` takes no arguments and no flags. A positional argument or an unknown flag gives exit 2. It prints
one summary line, one line per changed node and one line per skipped label (spec §4.7):
```
eval labels: 7 labels read, 7 used · 2 added (1 held out) · 1 updated · 1 unchanged · 3 skipped
  draft: evals/draft/cases.jsonl +1 visible, 0 visible updated, +1 held out, 1 held out updated
  skipped run-20261130T000000-a1b2c3 S06: no_output
```
With no labels it prints `eval labels: no acceptance labels; nothing to add` and exits 0. Errors print nothing on
stdout, and the command exits with the error's code (1, 2, 3 or 10). The command is not registered in
`root_command.go` yet. The wire-wave-12 spec (S85) does that, and it also builds the service in `app.go`.

## Files by layer
- TS runtime: `internal/assets/typescript/runtime/tracing.ts`. `OpenSpan.inputs` and `Span.inputs` exist in memory
  only. `appendSpan` writes the trace line without `inputs`, then records the input when `run.json` says
  `simulate` and the trace path has one of the two simulation shapes. The file also adds `nodeInputsPathForTrace`,
  `nodeInputsPathForSharedTrace`, `buildNodeInputRecord`, `appendNodeInput` and `readNodeInputs`. `sim/**` has no
  production change.
- models: `internal/models/simulation.go` (`NodeInputRecord` and the inputs folder constants) and
  `internal/models/eval_case.go` (`EvalCase.Label`, `EvalCaseLabel`, the skip reasons and the result types).
- errors: `internal/apperrors/acceptance_labels_eval_cases_errors.go` (`ErrLoadingLabelEvalInputs` exit 1,
  `ErrSavingLabelEvalCases` exit 1, `ErrLabelEvalCasesCancelled` exit 10).
- repository: `internal/repositories/simulation_repository.go`. It adds `SimulationNodeInputReader`, `FindNodeInputs`
  and `NewSimulationNodeInputReader` on the S44 struct, and decodes lines strictly. `eval_repository.go` is
  unchanged: the `label` block round-trips through the model.
- service: `internal/services/label_eval_case_service.go`. The feature function is `ExtendEvalSets`, and the
  mapping and merge helpers sit below it (D39). `label_eval_case_service_guards.go` holds `guardLabelUsable`,
  `evalSetPathForNode`, `findTargetLLMNode` and `pickNodeInput`.
- cli: `internal/cli/eval_labels_command.go` (`newEvalCommand`, `newEvalLabelsCommand`).

## Rules
- Only each simulation run's newest acceptance session is used. Only `ledger:` labels with a node and a fire run
  id are used. The verdict must be pass or fail, and the kind must be representative or edge. Both run ids must
  pass `requests.ValidateSimulationRunID` before any file is read.
- The target is the producer when the producer is an llm node. Otherwise it is the nearest upstream level, through
  `in` bindings, that holds exactly one llm node.
- The input is the target's recorded input of that fire. Records with two different hashes are ambiguous. Records
  marked truncated or unserializable, and inputs that are not JSON objects, are skipped.
- The input is decoded with `UseNumber`. Every string value is redacted with `RedactText`, and the input is written
  as canonical JSON. The case id is `acceptance-` plus 12 hex characters of
  `sha256(node + "\n" + input)`. The case is held out when the digest's first byte is a multiple of 4.
- When several labels give the same case id, the latest `labeled_at` wins, then the higher session, then the
  later line. A stored case stays in its file and is updated in place only when it changed. A new case whose input
  an existing case already has is skipped as `duplicate_input`.
- A node with no visible eval set is skipped (`no_eval_set`), and the file is not created. Everything is planned
  before the first write. The cancel check comes before any write. Each file is written whole and only when it
  changed.
- Logs hold counts only: `simulation_runs`, `labels_read`, `labels_used`, `added`, `added_held_out`, `updated`,
  `unchanged`, `skipped`.

## Data on disk
- `.forge/judge/sim-inputs/<simulation-run-id>/<fire-run-id>/inputs.jsonl`: one `NodeInputRecord` per node per fire,
  written in simulate mode only. The builder profile cannot read it, because S08 denies `.forge/judge/**`.
- The visible eval set (`verify.eval_set` or `evals/<node>/cases.jsonl`) and `.forge/judge/<node>/held_out.jsonl`
  gain `acceptance-…` cases with `source: user_example` and a `label` block.

## How to try it
```bash
go test ./internal/repositories/... ./internal/services/... ./internal/cli/... -run 'NodeInputs|EvalRepository|ExtendEvalSets|CanonicalJSON|AcceptanceCaseIdentity|FindTargetLLMNode|PickNodeInput|BuildLabelledCase|EvalSetPathForNode|EvalLabels|EvalCommand'
node --test internal/assets/typescript/runtime/tracing_node_inputs.test.ts internal/assets/typescript/runtime/sim/node_inputs.test.ts
```
The end-to-end rows T38 and T39 belong to S85 (wire-wave-12).

## Deviations
- Spec §5 lists `_mapping.go` and `_merge.go`. Those helpers are merged into `label_eval_case_service.go` and
  `label_eval_case_service_guards.go` (D39). The tests keep their file names.
- `evalSetPathForNode` reuses S40's `EvalSetPath` for the default path. The §4.4 constants `defaultEvalSetFolder`
  and `defaultEvalSetFileName` would have been unused, so they were not added.
- `FindNodeInputs` also refuses a run id that would leave its folder (an `fs.PathError`, the same check S44 uses).
  Callers validate the ids first, so this check never fires in normal use.
- `nodeInputsPathForTrace` also requires the file name `trace.jsonl` and run-id-shaped folder names (fail closed).
- R03 and §4.1 assume one trace per fire at `<forge>/sim/<sim-run>/runs/<fire>/trace.jsonl` with `run.json` beside it.
  S34's `simulation_adapter.ts` really hands `runWorkflowOnce` one trace for every fire,
  `<forge>/sim/<sim-run>/trace.jsonl`, and writes `run.json` at `<forge>/sim/<sim-run>/runs/<fire>/run.json`. So
  `appendSpan` also accepts that shared shape: it reads `run.json` from `runRecordPath(dirname(trace), span.run_id)`
  and, when the mode is `simulate`, writes to `<forge>/judge/sim-inputs/<sim-run>/<span.run_id>/inputs.jsonl`
  (`nodeInputsPathForSharedTrace`). The per-fire shape still works. Every other shape writes nothing (fail closed).
  The input path is unchanged, so R06 and the Go reader are unchanged too (review F01). Tests: T05b in
  `sim/node_inputs.test.ts` runs `runSimulation` with a fake workflow that writes exactly where the adapter writes,
  and T44b in `tracing_node_inputs.test.ts` covers the shared shape. Both fail without the change.
- `evalSetPathForNode` copies S40's `eval_set` path check (`guardEvalNodePaths`, `llm_eval_service_guards.go:105`),
  because that guard lives outside this spec's Owns cell. A comment points to it. Left for the RFC: one exported
  eval-set path guard shared by S40, S79 and S84 (review F03).
