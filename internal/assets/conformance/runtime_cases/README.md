# Runtime cases

One small JSON file is one scenario that the TypeScript runtime and the Python runtime (python, crewai and langgraph)
must both get right in the same way. The TypeScript test (`internal/assets/typescript/tests/runtime_cases/`) and the
Python test (`internal/assets/python/tests/test_runtime_cases.py`) read every file here. `make test-runtime` runs both.

The real runtime code runs. Only the connectors, the model, the node bodies and the clock are fakes that answer from the case.

## Files

- `index.json`: the list of case files and their count. Both runners check that the folder, the list and the count agree.
- `format.json`: every field a case may hold. A field that is not listed makes a runner fail, so a case that only one runtime reads cannot slip in.
- `<id>.json`: one case. The file name is its `id`.

## A case

```json
{
  "schema_version": 1,
  "id": "route-success-never-runs-the-failure-step",
  "about": "One sentence for a reader.",
  "workflow": { "trigger": {}, "notify_target": "", "secrets": [], "schemas": {}, "nodes": [], "edges": [] },
  "answers": { "connectors": {}, "steps": {}, "models": {} },
  "parallel_runs": false,
  "runs": []
}
```

- `workflow.nodes` is in run order. A node has `id`, `kind` and the fields of the runtime's node definition:
  `effects` (default `none`), `connector`, `operation`, `inputs`, `idempotency_key`, `replay` (default `safe`),
  `retries` (how many tries after the first, default 0, no waiting), `on_fail`, `output_schema`, `human`, `timeout_ms`, `model`,
  `block` and `settings` (a node with a block runs the real block, not a fake).
- An input is a binding: `{"node": "fetch", "field": "items"}`. `"optional": true` is a binding that ends in `?`: it gives null when the field is absent.
- `workflow.schemas` holds the JSON Schemas that `output_schema` names. `workflow.secrets` names environment variables whose values must never reach a log line.
- `notify_target` is `""`, `"chat:#ops"` (a connector, the notice is the call `chat.notify`) or `"log:"` (the built-in log target).

## What the fakes answer

`answers` lists, for each fake, the answers in the order of the calls. The last answer repeats. The count of calls
goes on across the runs of a case, also across a kill.

| Fake | Key | Call name in `calls` |
|---|---|---|
| connector operation | `answers.connectors["news.list"]` | `news.list` |
| body of an agent, transform, check or branch node | `answers.steps["summarise"]` | `step:summarise` |
| model of an llm node (`returns` is `{"text": "...", "json": {...}}`) | `answers.models["draft"]` | `model:draft` |

An answer is exactly one of:

- `{"returns": <json>}`
- `{"fails": {"code": "x", "message": "y"}}` a step or model that fails with that code; `{"fails": {"status": 503}}` a connector that answers with that HTTP status
- `{"kill": true}` the process dies at this call, before it answers (exit code 137, no cleanup)

A step also receives its resolved inputs, and the case can compare them (`calls[].input`).

## Runs

A run is one process. A case with several runs starts them one after the other on the same state folder, so a run
can resume an earlier one (same `run_id`) or follow it (new `run_id`). `parallel_runs: true` starts them all at once.

- `now` is the fake clock at the start of the run (the clock moves only when the runtime sleeps).
- `environment` sets environment variables for the process.
- `before` lists operations on the state folder before the process starts. A path is relative to the state folder; `{run_id}` is the run's id.
  Operations: `approve`, `reject` (decide the pending approval of a human node), `delete_file`, `edit_file`
  (replace text), `truncate_file`, `write_file`, `edit_approval_payload` (set a value inside the saved payload), `remove_approval_hash`.
- `expect` (all fields optional):
  - `status`: `succeeded`, `failed`, `waiting_approval` or `killed`; `failed_node`, `error_code`: from the run summary.
  - `throws`: the runtime refuses to run at all with a typed error (`code`, and every text in `message_contains`).
  - `ran`, `skipped`: the steps that ran or were skipped in this process, in order (steps loaded from disk are not in `ran`).
  - `calls`: every call of a fake in this process, in order: `target`, and optionally `input` (equal) or `input_contains` (texts in the compact JSON of the input).
  - `outputs`: `runs/<run_id>/outputs/<node>.json` holds exactly this JSON. `outputs_contain`: the file holds at least these fields. `missing_outputs`: no such file.
  - `span_outputs`, `span_outputs_contain`: the output in the trace span (`runs/<run_id>/trace.jsonl`) of a step that ran in this process: equal, or at least these fields.
  - `output_hashes_match_files`: `runs/<run_id>/run.json` has `output_hashes` (node to SHA-256 of the file's bytes) and every output file matches it.
  - `approval_payload`: the saved approval entry of a node holds this payload; `approval_hash_valid`: its `payload_sha256` is the SHA-256 of the canonical JSON of the payload (keys sorted, no spaces).
  - `files`: for a path: `exists`, `lines` (non-empty lines), `contains`, `not_contains`.

## Adding a field

Add it to `format.json`, make both runners understand it (each runner checks that it knows exactly the fields of `format.json`), then use it in a case.
