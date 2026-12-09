# S30 research-facets: what was built

No command is added. S30 adds one service, `ResearchFacetService`, that S69's `forge research` / `forge new` will call.
It runs the six PRD §9.1 research facets in parallel (one researcher agent call each), keeps a durable progress file so a
crash only re-runs unfinished facets, and appends the accepted claims to `research/claims.jsonl` as `unverified`.
Wiring is left to S36 (wire-wave-4), as spec §8 says.

## Files by layer
- `internal/models/facet_progress.go`: `CurrentFacetProgressSchemaVersion` (1), the six `FacetStatus…` constants,
  `ResearchFacetNames()` (PRD order), `FacetStatuses()`, `FacetProgress`, `FacetRecord`, `FacetOutput`.
- `internal/apperrors/research_run_errors.go`: `ErrResearchIntentNotSigned` (5), `ErrResearchProfileUnsafe` (1),
  `ErrFacetProgressForOtherIntent` (4), `ErrResearchFacetsFailed` (7), `ErrResearchCancelled` (10),
  `ErrFacetProgressCorrupt` (1), `ErrUnsupportedFacetProgressVersion` (1), `ErrSavingFacetProgress` (1),
  `ErrLoadingFacetProgress` (1), `ErrResearchInternal` (1).
- `internal/assets/schemas/facet_claims.schema.json` + `internal/assets/research_schema_assets.go`:
  `assets.FacetClaimsSchemaJSON`, the draft-07 output schema sent with every facet call (closed objects, `pattern` not `format`).
- `internal/repositories/facet_progress_repository.go`: `FacetProgressFile`, `FacetOutputDirectory`,
  `FacetProgressRepository` (`FindFacetProgress`, `SaveFacetProgress`, `FindFacetOutput`, `SaveFacetOutput`,
  `DeleteFacetProgress`), `NewFacetProgressRepository`. Strict decoding, version check, facet-name check before any path is built.
- `internal/services/research_facet_service.go`: constants, `ResearchFacetService`, `ResearchFacetDependencies`,
  `ResearchFacetSettings`, `NewResearchFacetService`, the feature function `RunFacets` (13 steps, spec §4.3), `ResetFacets`,
  then the helpers in call order: finish an interrupted append, mark staged facets, plan runs (run id, prompt, request),
  the workers (`facetRun`, `facetRunResult`, `facetEventBuffer`, `runFacetWorkers`), record results, forward events,
  append staged claims (`nextClaimNumber`, `toFacetClaims`), log results.
- `internal/services/research_facet_service_guards.go`: `guardResearchIntentSigned`, `loadResearcherProfile`,
  `guardResearcherProfileSafe`, `loadOrStartFacetProgress` (+ the six-records-in-order check),
  `guardFacetRunsSucceeded` (step 11), `guardAllFacetsStagedOrAppended` (step 12, D06) and the §4.5 output rules (`decodeFacetClaimsOutput`, `checkFacetClaimsOutput`).
  Spec §5 listed `_progress.go`, `_workers.go`, `_output.go` and `_prompts.go`; they are merged into these two files
  (D39, "Features read like a story"). Every §4 name and signature is kept.

## Rules
- Before any research file is touched: the intent must be signed, its hash must equal `Signature.ContentHash`, and the
  last `intent_signed` gate decision must be `approved` (exit 5). Lookup errors from `IntentHash` / `CurrentState` and
  S08 profile errors are returned unchanged.
- The researcher profile must allow `WebSearch` and `WebFetch`, every write-allowlist entry must start with
  `.forge/research/` and hold no `..`, and the token budget (`FacetTokenBudget`, or the profile's when 0) must be above 0 (exit 1).
- Each facet request: profile `researcher`, its model, system prompt and `MaxTurns`, its allowed tools without `Write`,
  `Edit`, `NotebookEdit`, its allowlist, the token budget above, `assets.FacetClaimsSchemaJSON`, a run id
  `run-<UTC yyyymmddThhmmss>-<6 hex>`, the settings' working directory, and a per-facet deadline (`FacetCallTimeout`,
  20 minutes when 0 or less).
- The prompt (§4.6) puts the intent fields in one `<intent_data>…</intent_data>` line made by `json.Marshal`, which
  escapes `<`, so intent text cannot close the block.
- Concurrency is only `RunBounded` (limit 6) with one shared worker context. Each worker writes only its own result,
  event buffer (at most 2000 events; the rest are counted and logged once as Warn `facet events dropped`) and staged file.
  Events reach the `EventSink` after the fan-out, in facet order.
- A run is accepted only with no error, stop reason `completed`, non-empty output and every §4.5 rule passing. Failure
  codes: `adapter_error` (first 200 runes), `max_turns` / `budget` / `aborted` / `error`, `timeout`, `missing_output`,
  `invalid_output` (`<path>: <problem>`).
- A worker stopped by the shared context (Ctrl-C, parent deadline, or a sibling's staged-save failure) records nothing,
  so its facet goes back to `pending`. A staged-save failure cancels the siblings.
- Any other error `RunBounded` reports for a facet's task (for example `ErrNilTask`) marks that facet `failed` with
  `adapter_error`, so no facet goes back to `pending` without a reason.
- After the fan-out the error is picked in this order: `facets.json` save failure, sink error, cancelled (10),
  staged-save failure (1), failed facets (7, named in PRD order). Nothing is appended unless all six facets are staged
  or appended; otherwise `ErrResearchInternal` with reason `facets_not_staged` (exit 1).
- Claims get ids `C<n>` after the highest `C<digits>` id already in `claims.jsonl`, in facet order then output order.
  Forge sets facet, status `unverified`, corroboration 0, confidence `low`, schema version 1 and `retrieved` (today, UTC).
- Every failure is logged once with `logger.Error` and its error code; the success path logs one Info line per facet
  (`facet`, `run_id`, `status`, `claims`, `cost_usd`) and `research facets finished`. No intent, claim or quote text is logged.

## Data on disk (`.forge/research/`)
- `facets.json`: schema version, intent hash, created/updated times and six records (status, attempts, run id, session id,
  start/finish times, claim count, planned claim ids, cost, failure code and reason).
- `facet_outputs/<facet>.json`: the accepted claims of one facet run, without ids, with the run id that made them.
- `claims.jsonl`: written only through S06 `ResearchRepository.AppendClaims` (and emptied by `ResetFacets` via `ReplaceClaims`).

## Resume rules
- `appended` facets are skipped. An `appending` facet appends only its planned ids that are missing from `claims.jsonl`.
  Its staged file must exist (else `ErrLoadingFacetProgress`), name the facet, carry the record's run id and hold exactly
  as many claims as planned ids (else `ErrFacetProgressCorrupt`); `claims.jsonl` is not touched in either case.
- A `pending`, `running` or `failed` facet counts as `staged` without a new run when its staged file exists, names the
  facet and carries the record's own non-empty run id. Every other unfinished facet runs again with a new run id and one more attempt.
- `facets.json` is saved with the facets `running` before any run starts, `staged`/`failed`/`pending` after the fan-out,
  `appending` (with planned ids) before the append, and `appended` after it.
- Progress of another intent is a conflict (exit 4) until `ResetFacets` deletes `facets.json` and the staged outputs and empties `claims.jsonl`.
  A failed delete is `ErrSavingFacetProgress` naming `research/facets.json and research/facet_outputs`.

## How to try it
No command exists until S69. Run the tests:
`go test ./internal/repositories/ -run FacetProgress` and `go test -race ./internal/services/ -run 'Facet|ResearchRunID'`.
The e2e rows T25–T26 are handed to S69, which adds `forge research`.
