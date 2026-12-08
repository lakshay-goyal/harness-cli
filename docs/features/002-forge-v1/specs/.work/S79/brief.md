# S79 brief · acceptance-labels-eval-cases

## Task row (08-workflow.md:106)
| S79 | acceptance-labels-eval-cases | REQ-C20 | S27, S35, S40, S44, S49, S53 | 12 | deep | Owns: `int/services/label_eval_case_service*`, `int/models/{eval_case,simulation}.go`, `int/repositories/{eval_repository,simulation_repository}*`, `int/assets/typescript/runtime/tracing*`, `int/assets/typescript/runtime/sim/**`, `int/cli/eval_labels_command*` |
Implicit (WRITER-BRIEF §7 / D16): `internal/apperrors/acceptance_labels_eval_cases_errors.go`, `*.test.ts` beside owned TS.

## REQ-C20 (02-requirements.md:80)
PRD §10.4 user acceptance sample, §8 phase 5 · The user's acceptance labels extend the eval set (thumbs-down with a reason
becomes a labelled example) · Labels mapped to eval cases of the node that produced the output, marked as user-labelled,
never duplicated · Mapping tests; idempotent re-run; held-out cases stay hidden from the builder.

## Gap brief (GAP-BRIEF.md:68-76)
- PRD :639 labeled data "calibrates the judge and extends the eval set"; :441 "those ratings become new golden examples".
- S49 D11/Q01 (S49:63, :355-359, :369): no file records a node's input. S49 §8 mapping proposal: id
  `acceptance-<run>-<sample>`, source `user_example`, golden (representative) / boundary (edge), expectation
  `User accepted this output.` / `User rejected this output: <reason>`, input = producing node's input.
- First make the simulation record each node's input (sim only; TS tracing/sim + S44 model/reader), then map labels → S40
  eval cases idempotently, never duplicating, keeping held-out away from the builder (§10.5).
- Inputs may hold personal data: stay local in the forge folder, redacted for secrets (S13).
- Wave-12 rules (D28): may change earlier-spec files only when Owns lists them; extend, never rename; earlier tests change
  only where the expected value changes. Wiring is S85; e2e rows `e2e (handed to wire-wave-12)`.

## Decisions
- D27 (decisions.md:31): ten uncovered PRD statements → S74–S84 + S85 wiring; REQ-C20 → S79.
- D28 (decisions.md:32): S79 may change eval and simulation model/repository, TS tracing and sim.
- D16: implicit errors file / test.ts / assets file.

## Contracts rows used
- 06-contracts §2 :73 `judge/` held-out (judges only); :74 sim files S35 writes / S44 reads; :77 `acceptance/labels.jsonl`
  S49 → S40, S48 readers; :92 `evals/` in project root (S40).
- 06-contracts §3 exit codes 0,1,2,3,10. §1: no `forge eval` command exists yet (new: `forge eval labels`).
- S49 §4.1 AcceptanceLabel, §4.3 AcceptanceRepository.FindAcceptanceLabels; S40 §4.1 EvalCase, §4.2 EvalRepository;
  S44 §4.1 LedgerEntry/SimulationOutputs, §4.5 SimulationOutputReader; S27 §4.4 tracing; S35 §4.2 run dir; S34 D20
  (sim state dir = sim run dir); S05 SpecNode.In / Verify.Evals; S13 RedactText; S08 builder read_denylist.
