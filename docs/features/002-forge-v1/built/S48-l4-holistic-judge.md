# S48 built: L4 holistic judge

`HolisticJudgeService.JudgeSimulation` asks an isolated judge (S18 `JudgeAdapter`: codex first, a fresh-context core
judge as fallback) whether one completed simulation meets the user's Intent Contract. The judge sees only the intent,
the gaps the user adopted and the simulation output; it answers per success criterion, lists unstated expectation
risks and rates every output. Forge checks the answer against a strict shape, retries infrastructure failures, turns
the verdict into the L4 layer part, compares it with human labels and saves a record of every run. There is **no
command**: `forge verify` (S54) calls it. The service and repository are **not wired** yet: wire-wave-6 (S53) builds
them in `internal/app/app.go` (spec §8), and wire-wave-7 (S61) adds the e2e row T22.

## Service API
| method | returns | notes |
|---|---|---|
| `JudgeSimulation(ctx, simulationRunID)` | `HolisticJudgeOutcome{Layer, FellBack, ModelFamily, Attempts, RecordPath, Usage}` | the story function |
| `JudgeWorkflow(ctx, simulationRunID)` | `models.LayerResult` | `JudgeSimulation(...).Layer`, same error |
| `ParseHolisticVerdict(verdictJSON, criterionIDs, outputIDs)` | `HolisticVerdict` | the §4.5 rules; criteria in intent order |

Errors: 2 bad run id (`ErrInvalidInput{run_id}`) · 3 no `summary.json` (`ErrSimulationOutputNotFound`), intent missing ·
5 simulation not completed (`ErrSimulationNotCompleted`) · 1 unreadable simulation line or a summary of another run
(S44 `ErrSimulationOutputUnreadable`), raw read error (`ErrLoadingSimulationOutput`), gaps errors, record save failed
(`ErrSavingHolisticJudgeRecord`) · a judge error that is not infra comes back unchanged · `ctx.Err()` on cancel.

`ErrLoadingSimulationOutput` names the run folder (`could not load sim/<id>/: <cause>`), not a file: the S44 reader
does not say which of `summary.json`, `ledger.jsonl` and `transcript.jsonl` failed.

## Files, by layer
| layer | file | what |
|---|---|---|
| errors | `internal/apperrors/holistic_judge_errors.go` | the four §4.8 errors (Owns extension Q01) |
| asset | `internal/assets/rubrics/holistic.md`, `internal/assets/schemas/holistic_verdict.schema.json`, `internal/assets/holistic_judge_assets.go` | the rubric and the strict verdict schema, embedded |
| repository | `internal/repositories/holistic_judge_repository.go` | `SaveVerdictRecord` writes `judge/holistic/<id>.json` atomically; raw store error (Owns extension Q01) |
| service | `internal/services/holistic_judge_service.go` | interface, types, `JudgeSimulation` story, loading, materials (`buildJudgeMaterials`, `selectLedgerLines`, `ledgerOutput`, `transcriptExcerpt`, `adoptedGaps`), retries, layer mapping, agreement, record, logging |
| service | `internal/services/holistic_judge_service_guards.go` | `guardSimulationCanBeJudged`, retry classification, `ParseHolisticVerdict` and its rule checks |

Spec §5 listed `judge_materials.go` and `holistic_judge_service_verdict.go` as separate files; they are merged into the
two files above (beginner-first rule, D39). Every §4 name and signature is kept.

## Rules worth knowing
- Order: run id → `ctx` → intent → `research/gaps.json` → `FindOutputs` (S44 reader, the only simulation reader) →
  completed summary of this run → human labels → no criteria? (`unknown`, one note, no judge, no record) → materials →
  judge → layer → record → one `holistic judge finished` info line. A call that stops early (after the run id
  is checked) logs the same line with `judge_run_id=""`, `attempts=0` and `status` set to the error code, or
  `cancelled`.
- Materials never hold labels, builder sessions, events or profiles. At most 200 ledger entries (labelled
  `ledger:<n>` first, then lines `1 + i*total/200`), entries over 4096 bytes truncated on a UTF-8 boundary, the first
  50 failures, the first 100 faults/kills/restarts/approvals/failed fires in `seq` order. JSON without HTML escaping.
- Up to 3 attempts with one judge run id. Exit-9 judge errors, `ErrPreparingJudge` and invalid verdicts are retried
  (a warning per failed attempt); `ErrJudgeUnavailable` / `ErrNoJudgeAvailable` are not. With no valid verdict the
  layer and every criterion are `error_infra` with a nil error — never pass, never fail.
- Layer status is `CombineCheckStatuses` of the criterion verdicts plus `warn` when a risk is listed. A non-pass
  criterion note is its evidence, cut to 300 runes with `…`. Notes follow §4.6: risks, fallback, ledger sample,
  missing gaps, agreement.
- Agreement: first label per output the judge rated; share of matches rounded half up to 2 decimals with integers
  (0.875 → 0.88, 0.285 → 0.29); nil when nothing was compared.
- A record is saved after every run with at least one attempt (`judged`, `error_infra`, `error`, `cancelled`);
  running again overwrites it. When the judge already failed or was cancelled, a failed save is logged and the
  original error is returned; otherwise the save error is returned.

## Data on disk
`.forge/judge/holistic/<simulation run id>.json`: two-space JSON ending in a newline, keys `schema_version`,
`simulation_run_id`, `judge_run_id`, `workflow`, `rubric_sha256`, `materials_sha256`, `status`, `model_family`,
`fell_back`, `attempts[{attempt, outcome, error}]`, `verdict` (accepted verdict or `null`), `agreement` (2×2 counts +
`value` or `null`), `usage`, `judged_at` (UTC). Read only: `intent.yaml`, `research/gaps.json`,
`sim/<id>/{summary.json,ledger.jsonl,transcript.jsonl}`.

## How to try it
No command yet. Run the unit tests:
```bash
go test -run 'Holistic|JudgeMaterials|JudgeSimulation|JudgeWorkflow|LedgerLines|LedgerOutput|TranscriptExcerpt|JudgeHuman|SaveVerdictRecord' ./internal/services/... ./internal/repositories/...
```

## Checks
All 26 written manifest rows except T22 are green; T22 is an e2e row handed to wire-wave-7. T06's `markup is not
HTML-escaped` subtest now checks for the escaped forms `&lt;`, `&amp;` and `&gt;` (review F01). Review F02–F04 added
cases to T14 (cancelled after an invalid verdict), T16 (each cell of the 2×2 table) and T20 (summary line on an
early stop).

`make verify` exits 0 on this branch:

| check | result |
|---|---|
| fmt-check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test-race | passed |
| test-e2e | passed |
| test-sidecars | passed (TypeScript 288 pass, 4 skipped, 0 fail; Python 243 passed, 1 skipped) |
| test-runtime | passed (647 pass, 0 fail) |
| cover | passed (92.1%, minimum 60%) |
| lint | NOT RUN (golangci-lint is not installed) |
