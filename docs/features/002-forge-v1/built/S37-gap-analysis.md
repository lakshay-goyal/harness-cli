# S37 · Gap analysis: what was built

`forge gaps` turns the verified research claims into a reference workflow (what an expert would build) and a list of
gaps between it and the user's request, tagged must, should or could. `forge gaps decide` asks the user to adopt,
reject or defer each gap and records the research gate `gaps_acknowledged`. A must gap that is rejected without an
explicit override blocks the build (exit 7); an override is written to `audit.jsonl`.

## Commands
| command | flags | exit codes |
|---|---|---|
| `forge gaps` | `--json`, `--refresh` | 0, 1 (run/output/save failure), 3 (no intent, no reference.json), 5 (intake not passed), 7 (no verified claims), 9/10 (inner adapter codes) |
| `forge gaps decide` | `--answers <file>` (S19 JSON/YAML answer file) | 0, 1, 2 (bad or missing answer, bad answer file), 3 (no gaps.json, answer file missing), 4 (already decided), 7 (must gap rejected), 10 (input closed) |

Both are built by `newGapsCommand(gapService)`, which adds `decide` itself. Wiring is left to wire-wave-5 (S45):
build `services.NewGapService(services.GapDependencies{PhaseService, IntentService, ResearchRepository, ProfileService,
CoreAdapter, EventSink: eventLogService}, services.GapSettings{WorkingDirectory: <project dir>}, logger, clock)` in
`app.go` and register `newGapsCommand(gapService)` on the root. The e2e rows T35–T36 go with it.

## Files by layer
| layer | file |
|---|---|
| errors | `internal/apperrors/gap_errors.go`: `ErrNoVerifiedClaims` (7), `ErrGapAnalysisFailed` (inner exit code, else 1), `ErrGapOutputInvalid` (1), `ErrMustGapRejected` (7), `ErrGapsAlreadyDecided` (4) |
| asset | `internal/assets/schemas/reference_and_gaps.schema.json` (draft-07, closed objects), `internal/assets/gap_schema_assets.go` (`ReferenceAndGapsSchemaJSON`) |
| service | `internal/services/gap_service.go`: `GapService`, `GapAnalysis`, `GapDependencies`, `GapSettings`, `NewGapService`; feature 1 `runGapAnalysis` (behind `AnalyzeGaps` and `LoadOrAnalyzeGaps`) and feature 2 `DecideGaps`, each followed by its helpers in call order. `gap_service_guards.go`: verified claims, steps left, gaps left to decide, answer is an option, reject reason. `brief_renderer.go`: `renderGapBrief`, `escapeGapBriefText` |
| dto | `internal/dtos/gap_dto.go`: `GapAnalysisDTO`, `ReferenceStepDTO`, `GapDTO`, `GapCountsDTO`, `GapDecisionCountsDTO` (the R25 line of `decide`; not part of the `--json` output) |
| mapper | `internal/mappers/gap_mapper.go`: `ToGapAnalysisDTO`, `ToGapDecisionCountsDTO`, `sanitizeGapText` |
| command | `internal/cli/gaps_command.go`: `newGapsCommand`, `newGapsDecideCommand` |

## Rules
- Analysis order: start (or resume) research → keep claims that are `verified` and not stale (none: block research
  with `no verified claims to build the reference workflow from`, exit 7, no agent call) → intent → one researcher call
  (no tools, no write paths, the strict schema, the injected event sink, 10-minute default timeout) → strict decode
  (`DisallowUnknownFields`, nothing after the object) → every schema rule again in Go, first broken path reported →
  drop citations of claims that are not verified, dedupe and sort ids by number, drop steps and gaps with no citation
  (no step left: `no step cites a verified claim`) → number steps 1… and gaps G1… (must, should, could) → a
  `gaps_refreshed` audit entry when decided gaps are discarded → save `reference.json`, `brief.md`, then `gaps.json`.
- The request and the claims enter the prompt only as `json.Marshal` output inside `<user_request>` and
  `<verified_claims>` blocks, after a line saying the text is data.
- `forge gaps` with a saved `gaps.json` and no `--refresh` only reads files and the state: no agent call, no write.
- Decide: load `gaps.json` (missing: exit 3) → read the state; research passed with nothing open → exit 4 and no
  change → start or resume research → "Adopt all <n> gaps?" when two or more are open → otherwise each open gap
  (pending, or must rejected without override), must first: `adopt`/`reject` for must, plus `defer` for should and
  could, no default, `adopt` recommended → a reject asks `<id>_reason` (trimmed, 1–500 characters) and, for a must
  gap, `<id>_override` (default no; yes writes `gap_override` to the audit log before the save) → `gaps.json` is saved
  after every decision → re-render `brief.md` → gate approved and research passed, or gate rejected, research blocked
  and `ErrMustGapRejected`.
- An answer outside the options is `ErrInvalidInput` for the question id (exit 2); a prompter error is returned unchanged.
- `brief.md` escapes every untrusted text (`&`, `<`, `>`, `|`, newlines and tabs to a space, control characters
  removed, 500 characters). Terminal and JSON output strip control characters from every model text.
- Logs carry counts and run ids only, never claim, prompt or reason text.
- `GapAnalysis` has one field more than the §4.1 contract: `ResearchPassed` (true when the research phase has
  passed). `LoadOrAnalyzeGaps` fills it from the state, and the command uses it for the §4.7 last line:
  `Research passed.` when no gap is pending and research has passed, else `Next: forge gaps decide`.
- In the text output the `practice:` line is indented by the width of its own row start, so it stays under
  `request:` for decisions longer than `pending` and ids from `G10` on; the §4.7 example is unchanged.

## Data on disk
- `.forge/research/reference.json`, `brief.md`, `gaps.json` (S06 formats).
- `.forge/state.json`: research phase status and the `gaps_acknowledged` gate (notes like
  `adopted 1, rejected 1, deferred 1, overrides 1`, `no gaps`, `must gap G1 rejected without override`).
- `.forge/audit.jsonl`: `gap_override` and `gaps_refreshed` entries, plus the S03 gate and block lines.

## How to try it
`go test ./internal/apperrors/ ./internal/services/ ./internal/mappers/ ./internal/cli/ -run 'Gap|Gaps|RenderGapBrief|EscapeGapBriefText|SanitizeGapText|RefreshOver'`

After wiring (S45): `forge gaps` (analyses once research has verified claims), then
`forge gaps decide --answers answers.json` with answers such as `{"schema_version":1,"answers":{"adopt_all":"yes"}}`.

## Checks
`make verify` (2026-12-09, after the review fixes) exited 0:
- fmt-check: passed
- vet (also with `-tags e2e`): passed
- build: passed
- test: passed
- test-race: passed
- test-e2e: passed (the existing suite; S37 adds no e2e test)
- test-sidecars: passed (TypeScript; Python 243 passed, 1 skipped)
- test-runtime: passed
- cover: passed, total 91.8% (minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)
- T35, T36 (e2e rows): NOT RUN here, handed to wire-wave-5 (S45)
