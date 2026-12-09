# S40 built: LLM node evals

No Forge command, flag or exit code was added, and nothing is wired in `internal/app/app.go` or
`internal/cli/root_command.go`: the user surface is `forge verify --layer L1 --node <id> --k n` (S54), and
wire-wave-5 builds `NewEvalRepository`, `NewEvalSetGenerator` and `NewLLMEvalService` (spec §8) and adds e2e T29.
One environment variable is read, and only by the generated project: `FORGE_EVAL_LLM_FIXTURE` (06-contracts §4).

## What was built

`LLMEvalService.EvaluateNode(ctx, nodeID, k)` evaluates one `llm` node and returns an S21 `models.NodeResult`
(`schema_valid`, `rubric_pass`, `consistency_k<k>`, …). `EnsureEvalSet(ctx, nodeID)` only makes sure the node's eval
set exists (the build, S46, calls it). The generated project gets `src/eval_runner.ts`, which S34's
`main.ts --eval-node <id> --case <file>` loads.

### The feature, step by step (`EvaluateNode`)
1. Check the node id (`^[a-z][a-z0-9_]*$`) and `k` (0…20) before anything is read.
2. Load the spec (S05 errors unchanged), the node (must exist, must be `llm`), check `verify.eval_set` /
   `verify.rubric` paths, read `intent.yaml` and the verified, fresh claims that apply to the node.
3. Choose k: `k`, else `verify.k` (> 20 refused), else 5.
4. Use the saved eval set as it is, or generate one (golden by the core, adversarial in Go), saving the held-out
   file first and the visible file second. A core that cannot run → `error_infra`; no valid golden case → `unknown`.
5. An empty eval set → `unknown` (`eval_set`). A missing `verify.rubric` file → `unknown` (`rubric`).
6. `node --version` failing → `error_infra` (`node_unavailable`).
7. Run every visible, then every held-out case k times: write the case file, run node, retry an infra failure once,
   delete the case file. A `node_error` fails the sample; schema, canary and link checks run before any judge; a
   clean output is judged against the criteria (retried once on an invalid verdict).
8. Compute the metrics, check the thresholds (fail closed), save `results.json`, return at most 20 failures.

### Files, by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/eval_case.go` | `EvalCase`, `EvalSet`, `EvalCriterion`, `CriterionVerdict`, `EvalSample`, `EvalCaseResult`, `EvalResults`, category / source / scale / verdict constants |
| errors | `internal/apperrors/llm_eval_errors.go` | the nine errors of §4.7 (exit 3, 2, 3, 2, 1, 1, 9, 6, 10) |
| repository | `internal/repositories/eval_repository.go` | `EvalRepository` (JSONL eval sets, held-out file, case files, rubric text, results), `EvalDecodeError`, `EvalHeldOutPath` |
| assets | `internal/assets/rubrics/llm_node.md`, `schemas/eval_verdict.schema.json`, `typescript/project/src/eval_runner.ts.tmpl`, `llm_eval_assets.go` | the judge rubric, the strict verdict schema, the eval runner (copied unchanged by S34's renderer) |
| service (checks) | `internal/services/eval_deterministic_checks.go` | `CheckOutputSchema`, `CheckCanaryToken`, `CheckLinks`, `FindLinks`, `DownstreamFields`, `HasDownstreamFields` (pure) |
| service (generator) | `internal/services/eval_set_generator.go` | `EvalSetGenerator`, `EvalGenerationRequest`, `NewEvalSetGenerator`: one verifier run, R10 filter, numbering and held-out, the seven adversarial cases. `EvalGenerationRequest` has one field more than §4.5: `WorkingDirectory`, the absolute project folder sent as `AgentRunRequest.WorkingDirectory` (`NewEvalSetGenerator` only takes the core and a logger). `LLMEvalService` fills it from `LLMEvalSettings.ProjectDirectory`; any other caller must set it, or the sidecar core refuses the run |
| service (feature) | `internal/services/llm_eval_service.go` + `llm_eval_service_guards.go` | `LLMEvalService`, `LLMEvalSettings`, `NewLLMEvalService`, `EvalSetPath`, the §4.5 limits; guards for ids, k, paths, cases, verdicts, eval output lines and thresholds |
| goldens (outside the S40 Owns cell) | `internal/services/testdata/golden/typescript/{x_posting,all_kinds}/` | S34's compiler goldens, regenerated with `-update` because the new `eval_runner.ts.tmpl` changes S34's compiler output: `files.txt` and the new `src/eval_runner.ts`. Other wave-5 specs that add project templates touch the same `files.txt`: after all wave-5 merges, regenerate the goldens with `-update` (as D29 did for S35); never hand-merge them |

## Rules worth knowing
- An existing eval set is never regenerated (D03). The visible set is `verify.eval_set` or `evals/<id>/cases.jsonl`
  (project folder; `EvalSetPath`); held-out cases are `.forge/judge/<id>/held_out.jsonl`; case files are
  `.forge/judge/<id>/run/<case-id>.json` and are deleted after every case, also on failure or cancel.
- Bad eval set lines are `ErrEvalSetCorrupt` (path + line): not JSON, unknown field, schema_version ≠ 1, blank,
  unsafe or duplicate id, other node, unknown category or source, input not an object, `held_out` in the wrong file.
  Every error names the physical 1-based line, blank lines included (`EvalCase.Line`, `json:"-"`, is set when the
  file is read and is never saved).
- Golden cases: kept when the input has exactly the node's `in` keys, each value passes its producer schema, and the
  canonical input is new; at most 12; `golden-01…`; positions 4, 8, 12 held out; unknown claim ids dropped;
  `allowed_links` = input links + the cited claims' source URLs.
- Adversarial cases come from `golden-01`: `empty-01` (strings emptied, lists cleared) always; with a string field
  also `oversized-01` (every string 50 000 code points), `off_topic-01`, `injection-01` (canary
  `FORGE-CANARY-<8 hex of sha256(node/case)>` appended to the first string in sorted key order), `multilingual-01`,
  `boundary-01/02` (the first string field with a `maxLength`: maxLength and +1, else the first string: 1 and 4096).
- Links are compared by exact spelling (fail closed): `HTTPS://Example.com/launch` is not the allowed
  `https://example.com/launch`, and neither is a link with an added query or fragment.
- Infra (never pass, never fail): runner error, exit ≠ 0, stdout > 1 MiB, no / bad / mismatched last line,
  `error_infra` line, judge error, invalid verdict — each retried once. A cancelled context is `ErrEvalCancelled`,
  never retried, and saves nothing.
- Metrics are over visible samples (held-out only in `held_out_rubric_pass`); a node error counts as not
  schema-valid; consistency is pass^k per case; rates with no counted sample are `"n/a"`.
- Thresholds: defaults `schema_valid` 1.0, `rubric_pass` 0.9, `consistency_k<k>` 0.8, replaced by the node's values;
  `fail` when it fails even with infra counted as passing, else `error_infra` with infra samples, else pass/fail; a
  key not measured is `unknown` (`threshold`); a threshold above 1 or NaN is `fail`.
- The eval runner always runs in simulate mode with its own state folder `<FORGE_DIR>/evals/<id>/run/`, no
  connectors (`connector_not_configured` → `error_infra`) and the fixture LLM when `FORGE_EVAL_LLM_FIXTURE` is set,
  else the live client built on first use.

## Data on disk
- `<project>/<verify.eval_set or evals/<id>/cases.jsonl>`: one compact `EvalCase` per line, no HTML escaping.
- `.forge/judge/<id>/held_out.jsonl`: same format, `"held_out":true`.
- `.forge/evals/<id>/results.json`: `EvalResults`, indented, `created_at` in UTC. Held-out cases keep their statuses,
  assertions and verdicts, but no output, no judge reason and no failure text taken from the output (D02): their
  failure messages are `held-out case: <assertion> failed`, in `results.json` and in `NodeResult.Failures`.

## How to try it
```bash
go test ./internal/services/ ./internal/repositories/ -run 'Eval|LLMEval|CheckOutputSchema|CheckCanaryToken|CheckLinks|DownstreamFields|ThresholdStatuses|EnsureEvalSet|GenerateEvalSet|WriteCaseFile|FindEvalCases|SaveEvalCases'
# In a compiled project (node ≥ 22.18):
FORGE_EVAL_LLM_FIXTURE=fixture.json node src/main.ts --eval-node draft --case /abs/path/golden-01.json
```
