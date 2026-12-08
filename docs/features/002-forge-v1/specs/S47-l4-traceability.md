# S47 · L4 traceability matrix and gap re-check

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 6 · **Depends on:** S04, S05, S06, S21
- **Requirements covered:** REQ-F08
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §10.4 asks L4 to answer "does it meet the user's expectation?" with a traceability matrix: every success
criterion SC1…SCn maps to the tests and judges covering it, with a status, and `unknown` is never a pass. It also asks
for a gap re-check: every research gap the user adopted must be visibly implemented ("a node exists, and a test
exercises it"), and an adopted gap with no implementation fails L4. Today Forge has none of this: the repo holds only
the `project` domain (`06-context.md`; `internal/services/project_service.go:24-51`), and S21 defined only the matrix
*shape* (`TraceabilityMatrix`, `TracedCriterion`, `CoverRef`) and the per-criterion aggregation, leaving "building the
traceability matrix and `traceability.json` load/save" to this spec (S21 §8). `forge verify` (S54) needs one service
that builds the matrix from the intent and the spec, scores it from the evidence of the lower layers and the holistic
judge, re-checks adopted gaps, saves `.forge/traceability.json` (06-contracts.md §2) and hands back the L4
traceability result, failing closed.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `BuildMatrix(ctx)` is called THE SYSTEM SHALL load the intent with `IntentService.GetIntent()` and the spec with `SpecService.GetSpec("")`, build one `TracedCriterion` per intent success criterion in intent order (`ID`, `Text` copied byte for byte), save the matrix to `traceability.json` with `schema_version` 1, and return it. |
| R02 | WHEN covers are built for a criterion THE SYSTEM SHALL add, in this order: one `node` cover per spec node (spec order) whose `covers` lists the criterion id, with status `pass` (the node exists); one `test` cover `L1:<node id>` per such node whose `verify` block is not empty; one `test` cover `L3:simulation` when the criterion's `check` is `deterministic` or `simulated-clock`; and one `judge` cover `L4:holistic_judge` for every criterion. A node that lists the same criterion twice SHALL add its covers once. |
| R03 | WHEN `BuildMatrix` builds covers THE SYSTEM SHALL set every `test` and `judge` cover status, and so every criterion status, to `unknown`, because no evidence exists yet. |
| R04 | WHEN `ScoreMatrix(ctx, evidence)` is called THE SYSTEM SHALL rebuild the covers from the current intent and spec exactly as R01–R02, then set each `L1:<node id>` cover from the first `evidence.NodeTests.Nodes` entry with that id, the `L3:simulation` cover from `EffectiveLayerStatus(*evidence.Simulation)`, and the `L4:holistic_judge` cover from the first `evidence.Judge.Criteria` entry with the criterion id, each through `NormalizeCheckStatus`. |
| R05 | IF the evidence layer for a cover is nil, has no entry for the id, or gives `skipped` THEN THE SYSTEM SHALL set that cover to `unknown` (missing or skipped evidence is never a pass). |
| R06 | WHEN a criterion's covers are scored THE SYSTEM SHALL set its status to `AggregateCriterionStatus(criterion)` (S21); IF the criterion has no `L1:` test cover THEN THE SYSTEM SHALL combine that status with `unknown`, so a criterion with no node test never passes (PRD §10.1 "at least one node and one test"). |
| R07 | WHEN a criterion's status is not `pass` THE SYSTEM SHALL give its `CriterionResult` exactly one note, chosen by the first matching rule of §4.4. |
| R08 | WHEN `ScoreMatrix` runs THE SYSTEM SHALL load the gap list with `ResearchRepository.FindGaps()` and add one `GapCheck` per gap whose decision is `adopted` or `pending`, in gap-list order; `rejected` and `deferred` gaps SHALL be left out. |
| R09 | WHEN an adopted gap is checked THE SYSTEM SHALL find its implementing nodes: spec nodes (spec order) whose `rate_limit` equals `research://claims/<id>`, or one of whose `rules` contains `research://claims/<id>` not followed by a letter or digit, for any of the gap's `claim_ids`. |
| R10 | IF an adopted gap has no `claim_ids`, or no implementing node, or no implementing node with a non-empty `verify` block THEN its `GapCheck` SHALL be `fail` with the §4.4 note; OTHERWISE its status SHALL be `CombineCheckStatuses` of the `L1:` statuses (R04, R05) of its implementing nodes that have a `verify` block. |
| R11 | WHEN a gap's decision is `pending` THE SYSTEM SHALL record its `GapCheck` as `unknown` with the note `gap <id> is still pending a decision`. |
| R12 | IF `FindGaps` returns an error matching `fs.ErrNotExist` THEN THE SYSTEM SHALL add no gap checks, add the note `research/gaps.json is missing, so adopted gaps were not re-checked`, and count that note as `warn`. |
| R13 | WHEN a spec node's `covers` names an id that is not a success criterion of the intent THE SYSTEM SHALL add the note `node <node id> covers <id>, which the intent does not define` once per node and id, and count it as `warn`. |
| R14 | WHEN `ScoreMatrix` finishes THE SYSTEM SHALL save the scored matrix and return a `TraceabilityOutcome` whose `Layer` has `Criteria` (one `CriterionResult` per criterion, intent order), `Notes` (gap notes in gap order, then R12 and R13 notes) and `Status` = `CombineCheckStatuses` of every criterion status, every gap-check status and `warn` for each R12/R13 note; IF the intent has no success criteria THEN `Status` SHALL be `unknown` and `Notes` SHALL start with `the intent has no success criteria, so nothing can be traced`. |
| R15 | IF `GetIntent` or `GetSpec` returns an error THEN THE SYSTEM SHALL return it unchanged (it already carries an exit code) and save nothing. |
| R16 | IF `FindGaps` returns `ErrResearchFileCorrupt` or `ErrUnsupportedResearchVersion` THEN THE SYSTEM SHALL return it unchanged; IF it returns any other error that is not `fs.ErrNotExist` THEN THE SYSTEM SHALL return `ErrLoadingResearch` naming `research/gaps.json`; in both cases it SHALL save nothing. |
| R17 | IF saving `traceability.json` fails THEN THE SYSTEM SHALL log the failure at error level and return `ErrSavingTraceability` (exit 1), and the previous file SHALL stay as it was. |
| R18 | IF `ctx` is already done when `BuildMatrix` or `ScoreMatrix` starts THEN THE SYSTEM SHALL return `ctx.Err()` and load and save nothing. |
| R19 | WHEN `SaveMatrix(matrix)` is called THE SYSTEM SHALL write `traceability.json` as two-space indented JSON with a final newline through `FileStore.WriteFile`, writing `covers` as `[]` when nil and leaving the caller's value unchanged; IF `matrix` is nil THEN it SHALL return `ErrInvalidInput` (field `matrix`, reason `is required`) and write nothing; IF the write fails THEN it SHALL return the raw error. |
| R20 | WHEN `FindMatrix()` is called THE SYSTEM SHALL return the saved matrix; IF the file is missing THEN it SHALL return an error matching `fs.ErrNotExist`; IF it is not a JSON object or its `schema_version` is missing, zero, negative or fractional THEN `ErrTraceabilityFileCorrupt`; IF the version is greater than 1 THEN `ErrUnsupportedTraceabilityVersion`. |
| R21 | WHEN `BuildMatrix` or `ScoreMatrix` succeeds THE SYSTEM SHALL log one info line `traceability matrix saved` with `criteria`, `status` and `gap_checks` attributes; the repository SHALL never log. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Keep `TraceabilityService.BuildMatrix(ctx) (*models.TraceabilityMatrix, error)` exactly; add `ScoreMatrix(ctx, TraceabilityEvidence) (TraceabilityOutcome, error)` because a matrix status needs the lower layers' and the judge's results, which `BuildMatrix` has no way to receive. | 06-contracts.md §5 "Later services"; PRD §10.4 |
| D02 | The models (`TraceabilityMatrix`, `TracedCriterion`, `CoverRef`, `CoverKind*`, `CriterionResult`, `LayerResult`) and the aggregation helpers come from S21 unchanged; S47 adds no model fields. Gap checks, which have no model slot, live in a services struct and in `LayerResult.Notes`. | S21 §4.1, §4.3; 08-workflow.md:70 (Owns has no models) |
| D03 | Node covers say only "the node exists" and are `pass`; they never make a criterion pass (S21 `AggregateCriterionStatus` ignores them). | S21 D08; PRD §10.4 |
| D04 | A test cover is `L1:<node id>` for each covering node with a non-empty `verify` block (fixtures, assert, eval_set, rubric, contract_tests or mutants); the L1 node status is its evidence. | S23 D12 (`S23-lint-policy-rules.md:54`); PRD §7.2 "The verify block is what makes per-node verification possible" |
| D05 | Ledger assertions are evidence through one `L3:simulation` test cover for `deterministic` and `simulated-clock` criteria; its status is the L3 layer's effective status. | PRD §10.3 "Ledger assertions"; PRD §5 SC4 `simulated-clock` (`00-prd.md:194`); SPEC-NOTES S47 |
| D06 | Every criterion gets one `L4:holistic_judge` judge cover, because the holistic judge answers per criterion. | PRD §10.4 "It answers per criterion" |
| D07 | Missing, skipped or unrecognised evidence is `unknown`; a criterion without a node test is at best `unknown`. | PRD §10.4 "Unknown is never counted as a pass"; 05-architecture.md §8.1; https://dev.to/agentdev9/i-built-an-ai-dev-harness-that-isnt-allowed-to-trust-itself-then-i-checked-the-part-doing-the-298a (research.md #3) |
| D08 | An adopted gap is implemented by the nodes that cite one of its claims as `research://claims/<id>` in `rate_limit` or `rules`; it is exercised when such a node has a `verify` block and that node's L1 result passes. | PRD §10.4 gap re-check; S38 R25 (`S38-design-variants.md:43`); S05 `rate_limit` format (`S05-workflow-spec.md:122`) |
| D09 | Orphan covers (a node covering an undefined criterion) are reported as a `warn` note, not dropped. | https://swehb.nasa.gov/display/SWEHBVB/SWE-059+-+Bidirectional+Traceability+Between+Software+Requirements+and+Software+Design (research.md #1) |
| D10 | `ScoreMatrix` rebuilds the covers from the current spec every time instead of reading the saved file, so the matrix never goes stale after a spec change. | https://swehb.nasa.gov/x/7QL7 (research.md #2) |
| D11 | The repository returns byte-classification errors (`ErrTraceabilityFileCorrupt`, `ErrUnsupportedTraceabilityVersion`) and otherwise raw errors; the service wraps, decides and logs. | S06 D09 (`S06-research-artifacts.md:51`); `internal/repositories/project_repository.go:46-57` |
| D12 | Errors for this domain go to a new `internal/apperrors/traceability_errors.go`, which needs an Owns extension (Q01). | 06-contracts.md §3 ("Each domain's errors live in `internal/apperrors/<domain>_errors.go`"); REFINEMENTS S22 fix |
| D13 | Intent, spec and research errors already carry exit codes (S04 §4, S05 §4, S06 §4) and are returned unchanged. | S04-intent-contract.md:291-305; S05-workflow-spec.md:261-274; S06-research-artifacts.md:270-274 |

## 4. Contracts

### 4.1 Repository (`internal/repositories/traceability_repository.go`)
```go
package repositories

// TraceabilityFile is the matrix path, relative to the forge folder (FORGE_DIR).
const TraceabilityFile = "traceability.json"

// TraceabilityRepository saves the traceability matrix and finds it again.
type TraceabilityRepository interface {
	SaveMatrix(matrix *models.TraceabilityMatrix) error
	FindMatrix() (*models.TraceabilityMatrix, error) // fs.ErrNotExist | ErrTraceabilityFileCorrupt | ErrUnsupportedTraceabilityVersion
}

// NewTraceabilityRepository creates a TraceabilityRepository on the FORGE_DIR file store.
func NewTraceabilityRepository(fileStore storage.FileStore) TraceabilityRepository
```
Private helpers (one job each): `encodeTraceabilityMatrix(matrix) ([]byte, error)` (copies the criteria, sets nil
`Covers` to `[]`, nil `Criteria` to `[]`, `json.MarshalIndent` two spaces, appends `\n`), `decodeTraceabilityMatrix(data) (*models.TraceabilityMatrix, error)`
(first decodes into `map[string]json.RawMessage` to require an object, then into the model; checks `schema_version`
is a whole number ≥ 1 by decoding it as `json.Number`).

### 4.2 `traceability.json` (example after `ScoreMatrix`)
```json
{
  "schema_version": 1,
  "criteria": [
    {
      "id": "SC1",
      "text": "no post is published twice",
      "covers": [
        { "kind": "node", "id": "publish", "status": "pass" },
        { "kind": "test", "id": "L1:publish", "status": "pass" },
        { "kind": "test", "id": "L3:simulation", "status": "pass" },
        { "kind": "judge", "id": "L4:holistic_judge", "status": "pass" }
      ],
      "status": "pass"
    },
    {
      "id": "SC2",
      "text": "drafts keep a professional tone",
      "covers": [
        { "kind": "node", "id": "draft", "status": "pass" },
        { "kind": "test", "id": "L1:draft", "status": "pass" },
        { "kind": "judge", "id": "L4:holistic_judge", "status": "warn" }
      ],
      "status": "warn"
    },
    {
      "id": "SC3",
      "text": "posts go out by 09:05 local time",
      "covers": [
        { "kind": "test", "id": "L3:simulation", "status": "pass" },
        { "kind": "judge", "id": "L4:holistic_judge", "status": "pass" }
      ],
      "status": "unknown"
    }
  ]
}
```
SC1 is `deterministic`, SC2 `judge`, SC3 `simulated-clock` with no covering node. After `BuildMatrix` the same file
has every `test`/`judge` cover and every criterion at `unknown` (node covers stay `pass`).

### 4.3 Service (`internal/services/traceability_service.go`, `traceability_service_covers.go`, `traceability_service_gaps.go`)
```go
package services

// Cover ids the matrix uses. S48 and S54 can name them.
const (
	NodeTestCoverPrefix  = "L1:"                // + node id
	SimulationCoverID    = "L3:simulation"
	HolisticJudgeCoverID = "L4:holistic_judge"
	claimReferencePrefix = "research://claims/" // S05 rate_limit format
)

// TraceabilityService builds, scores and saves the L4 traceability matrix (PRD §10.4).
type TraceabilityService interface {
	// BuildMatrix builds the matrix from the intent and the spec with no evidence (all unknown) and saves it.
	BuildMatrix(ctx context.Context) (*models.TraceabilityMatrix, error)
	// ScoreMatrix rebuilds the matrix, scores it from the evidence, re-checks adopted gaps, saves it and returns the result.
	ScoreMatrix(ctx context.Context, evidence TraceabilityEvidence) (TraceabilityOutcome, error)
}

// TraceabilityEvidence is what the lower layers and the holistic judge found. A nil layer was not run.
type TraceabilityEvidence struct {
	NodeTests  *models.LayerResult // L1 (S42): Nodes
	Simulation *models.LayerResult // L3 (S44)
	Judge      *models.LayerResult // holistic judge (S48): Criteria
}

// GapCheck is the L4 re-check of one adopted or pending research gap.
type GapCheck struct {
	GapID   string
	Status  models.CheckStatus
	NodeIDs []string // implementing nodes, spec order; empty when none
	Note    string   // empty when Status is pass
}

// TraceabilityOutcome is the scored matrix, the gap checks and the L4 traceability layer part.
type TraceabilityOutcome struct {
	Matrix    *models.TraceabilityMatrix
	GapChecks []GapCheck
	Layer     models.LayerResult // Status, Criteria, Notes only
}

// NewTraceabilityService builds the service. It needs no clock: the matrix holds no time.
func NewTraceabilityService(
	intentService IntentService,
	specService SpecService,
	researchRepository repositories.ResearchRepository,
	traceabilityRepository repositories.TraceabilityRepository,
	logger *slog.Logger,
) TraceabilityService
```
Private helpers (≤ 40 lines each): `buildTracedCriteria(intent, spec) []models.TracedCriterion` and
`orphanCoverNotes(intent, spec) []string` (covers file); `scoreCriterion(criterion, check, evidence) (models.TracedCriterion, models.CriterionResult)`,
`nodeTestStatus(nodeID, evidence)`, `simulationStatus(evidence)`, `judgeCriterion(criterionID, evidence) (models.CheckStatus, string)`,
`unknownWhenSkipped(status)`; `checkGaps(gapList, spec, evidence) []GapCheck`, `implementingNodes(gap, spec) []models.SpecNode`,
`citesClaim(text, claimID string) bool`, `hasVerifyBlock(node models.SpecNode) bool` (gaps file); `loadGapList() (*models.GapList, bool, error)`
(the bool is false when the file is missing).

### 4.4 Notes (exact text)
Criterion note (first matching rule; `<id>` is the criterion id):

| # | condition | note |
|---|---|---|
| 1 | judge cover status is not `pass` and the judge gave a non-empty note | the judge's note, as given |
| 2 | no `node` cover | `no node covers <id>` |
| 3 | no `L1:` test cover | `no node test covers <id>` |
| 4 | some cover is `fail` | `<cover id> failed` (first failing cover in cover order) |
| 5 | some cover is `error_infra` | `<cover id> could not run` (first such cover) |
| 6 | some cover is `unknown` | `no evidence from <cover id>` (first such cover) |
| 7 | otherwise (some cover `warn`) | `<cover id> passed with warnings` (first such cover) |

Gap note (`<g>` gap id, claim list joined with `, `, node list joined with `, `):

| status | note |
|---|---|
| fail, no claim ids | `adopted gap <g> cites no claim, so no node can be traced to it` |
| fail, no implementing node | `adopted gap <g> is not implemented: no node cites research://claims/<C…> (<claims>)` — the reference shows the first claim |
| fail, no verify block | `adopted gap <g> is implemented by <nodes> but no test exercises it` |
| fail / error_infra / unknown / warn from L1 | `adopted gap <g>: the node tests of <nodes> are <status>` |
| pending | `gap <g> is still pending a decision` |

### 4.5 Errors (`internal/apperrors/traceability_errors.go`, Owns extension Q01)
| error | constructor | exit | error code | message |
|---|---|---|---|---|
| `ErrTraceabilityFileCorrupt{Reason string; Err error}` | `NewErrTraceabilityFileCorrupt(reason string, err error)` | 1 | `traceability_file_corrupt` | `traceability.json is corrupt: schema_version is missing` |
| `ErrUnsupportedTraceabilityVersion{Found, Supported int}` | `NewErrUnsupportedTraceabilityVersion(found, supported int)` | 1 | `traceability_version_unsupported` | `traceability.json has schema_version 2; this forge reads version 1` |
| `ErrSavingTraceability{Err error}` | `NewErrSavingTraceability(err error)` | 1 | `traceability_save_failed` | `could not save the traceability matrix: disk full` |

`ErrTraceabilityFileCorrupt` and `ErrSavingTraceability` implement `Unwrap()`. Reused: `apperrors.ErrInvalidInput`
(exit 2), S06 `ErrResearchFileCorrupt`, `ErrUnsupportedResearchVersion`, `NewErrLoadingResearch(repositories.ResearchGapsFile, err)` (exit 1),
and every S04/S05 load error unchanged.

### 4.6 Commands
None. `forge verify` (S54) calls `BuildMatrix` after build and `ScoreMatrix` in L4; `forge report` (S50) reads the
layer result from the verify report.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/apperrors/traceability_errors.go | new | errors | §4.5 (Owns extension, Q01) | internal/apperrors/project_errors.go |
| 2 | internal/repositories/traceability_repository.go | new | repository | §4.1 save/find, R19, R20 | internal/repositories/project_repository.go |
| 3 | internal/repositories/traceability_repository_test.go | new | test | T01–T04 | internal/repositories/project_repository_test.go |
| 4 | internal/services/traceability_service_covers.go | new | service | cover building, orphan notes, scoring, criterion notes (R02–R07, R13) | internal/services/project_service_guards.go |
| 5 | internal/services/traceability_service_gaps.go | new | service | gap re-check (R08–R12) | internal/services/project_service_guards.go |
| 6 | internal/services/traceability_service.go | new | service | interface, structs, constructor, `BuildMatrix`, `ScoreMatrix`, errors, logging (R01, R14–R18, R21) | internal/services/project_service.go |
| 7 | internal/services/traceability_service_test.go | new | test | T05–T11, T15–T19 and the in-file fixtures | internal/services/project_service_test.go |
| 8 | internal/services/traceability_service_gaps_test.go | new | test | T12–T14 | internal/services/project_service_test.go |
| 9 | docs/features/002-forge-v1/built/S47-l4-traceability.md | new | docs | what was built, checks run | docs/features/001-project-init/ |

Test fixtures live in `traceability_service_test.go`: `newTraceabilityTestIntent()` (SC1 deterministic, SC2 judge,
SC3 simulated-clock), `newTraceabilityTestSpec()` (nodes `fetch`, `draft` covers SC2 with `rubric`, `publish` covers SC1
with `contract_tests` and `rate_limit: research://claims/C7`, `notify` covers SC1 with an empty verify),
`newTraceabilityTestService(t, store)` (real S04/S05/S06/S47 repositories and services on `storage.NewMemoryFileStore()`,
`testutil.DiscardLogger()`), `passingEvidence()` and `writeFailingFileStore` (reads from a memory store, every
`WriteFile` returns `testutil.ErrDiskFull`).

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | intent with zero success criteria | matrix `criteria: []` saved; layer `unknown`, first note `the intent has no success criteria, so nothing can be traced` |
| E02 | criterion covered by no node (SC3 in §4.2) | covers `L3:simulation` + judge only; status `unknown`, note `no node covers SC3` even when both pass |
| E03 | criterion covered only by `notify` (empty verify) | node cover only, no `L1:` cover; status at best `unknown`, note `no node test covers SC…` |
| E04 | `covers: [SC1, SC1]` on one node | one node cover and one `L1:` cover for that node |
| E05 | `covers: [SC9]` with no SC9 in intent | note `node publish covers SC9, which the intent does not define`; layer at least `warn` |
| E06 | `evidence.NodeTests` nil | every `L1:` cover `unknown`; criteria `unknown` with note `no evidence from L1:<node>` |
| E07 | L1 node result `skipped` | cover `unknown` (not ignored) |
| E08 | node id listed twice in L1 results | first entry wins |
| E09 | L1 status text not known (`"great"`) | `NormalizeCheckStatus` → `unknown` |
| E10 | judge has no entry for SC2 | judge cover `unknown`; SC2 `unknown` |
| E11 | judge SC2 `warn`, note `2/12 drafts use slang` | SC2 `warn`, note copied exactly |
| E12 | L1 `error_infra` on `publish` | SC1 `error_infra`, note `L1:publish could not run`; never `fail` or `pass` |
| E13 | adopted gap cites `C1`; a node rule says `research://claims/C12` | not implementing (`C12` starts with `C1` but continues with a digit) |
| E14 | adopted gap with `claim_ids: []` | `fail`, `adopted gap G1 cites no claim, so no node can be traced to it` |
| E15 | adopted gap cited only by `notify` (empty verify) | `fail`, `… is implemented by notify but no test exercises it` |
| E16 | adopted gap cited by `publish` whose L1 is `pass` | gap `pass`, empty note; `NodeIDs` `[publish]` |
| E17 | gap `rejected` or `deferred` | no gap check |
| E18 | gap `pending` | `unknown`, `gap G3 is still pending a decision` |
| E19 | `research/gaps.json` missing | no gap checks; note `research/gaps.json is missing, so adopted gaps were not re-checked`; layer at least `warn` |
| E20 | `gaps.json` corrupt / version 2 | S06 error returned unchanged (exit 1); `traceability.json` not written |
| E21 | store read of `gaps.json` fails with a raw error | `ErrLoadingResearch` naming `research/gaps.json`, exit 1 |
| E22 | `intent.yaml` missing / spec missing | `ErrIntentNotFound` (exit 3) / `ErrSpecNotFound` (exit 3) unchanged; nothing saved |
| E23 | write of `traceability.json` fails | `ErrSavingTraceability` exit 1; error log line; previous file bytes unchanged |
| E24 | `ctx` cancelled before the call | `context.Canceled`; no read, no write |
| E25 | `ScoreMatrix` twice with the same inputs | byte-identical `traceability.json` and equal outcomes (no time, no randomness) |
| E26 | criterion text with unicode (`“professional” tone — ✓`) | saved and returned byte for byte (`SetEscapeHTML` not needed: MarshalIndent output decodes to the same text) |
| E27 | `FindMatrix` on `[]`, `null`, `{bad`, `{"schema_version":0}`, `1.5`, `-1` | `ErrTraceabilityFileCorrupt` |
| E28 | `FindMatrix` on `{"schema_version":2,…}` | `ErrUnsupportedTraceabilityVersion{Found 2, Supported 1}` |
| E29 | `SaveMatrix(nil)` | `ErrInvalidInput{Field "matrix"}`, nothing written |
| E30 | L3 layer has status `pass` but a failed child | `EffectiveLayerStatus` → `fail`; `L3:simulation` `fail` |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R19 | unit | TestSaveMatrixThenFindMatrixReturnsTheSameMatrix | internal/repositories/traceability_repository_test.go | round trip of the §4.2 matrix; written bytes end with `\n`, use two-space indent, nil covers written `[]`; caller value unchanged; E26 |
| T02 | R19 | unit | TestSaveMatrixRejectsNilAndReturnsRawWriteErrors | internal/repositories/traceability_repository_test.go | E29; `testutil.FailingFileStore` → `testutil.ErrDiskFull` unchanged |
| T03 | R20 | unit | TestFindMatrixRejectsCorruptFiles | internal/repositories/traceability_repository_test.go | table E27 → `ErrTraceabilityFileCorrupt` (exit 1); missing file `errors.Is(err, fs.ErrNotExist)` |
| T04 | R20 | unit | TestFindMatrixRejectsNewerSchemaVersions | internal/repositories/traceability_repository_test.go | E28 with fields and exit 1 |
| T05 | R01, R02, R03, R21 | unit | TestBuildMatrixMapsEveryCriterionToItsNodesTestsAndJudgeAsUnknown | internal/services/traceability_service_test.go | covers and order of §4.2 at build time; all test/judge covers `unknown`; saved file equals the returned matrix; E04; info log line |
| T06 | R04, R06 | unit | TestScoreMatrixPassesACriterionOnlyWithPassingTestAndJudgeEvidence | internal/services/traceability_service_test.go | `passingEvidence()` → SC1 `pass`; outcome layer `Criteria` in intent order |
| T07 | R05 | unit | TestScoreMatrixTreatsMissingOrSkippedEvidenceAsUnknown | internal/services/traceability_service_test.go | table E06, E07, E08, E09, E10 |
| T08 | R06, R07 | unit | TestScoreMatrixNeverPassesACriterionWithoutANodeTest | internal/services/traceability_service_test.go | E02, E03 with all other evidence `pass` |
| T09 | R07 | unit | TestScoreMatrixChoosesOneNotePerCriterion | internal/services/traceability_service_test.go | table: each §4.4 criterion rule 1–7, E11, E12, E30 |
| T10 | R13 | unit | TestScoreMatrixReportsCoversOfUndefinedCriteriaAsWarnings | internal/services/traceability_service_test.go | E05 note text, layer status `warn` with otherwise passing evidence |
| T11 | R14 | unit | TestScoreMatrixWithoutCriteriaIsUnknownNeverPass | internal/services/traceability_service_test.go | E01 |
| T12 | R08, R09, R10 | unit | TestScoreMatrixFailsL4ForAnAdoptedGapWithoutAnImplementingTestedNode | internal/services/traceability_service_gaps_test.go | table E13, E14, E15, E16, plus L1 `fail` on the implementing node → gap `fail` and layer `fail` |
| T13 | R08, R11 | unit | TestScoreMatrixSkipsDecidedGapsAndHoldsPendingGapsAsUnknown | internal/services/traceability_service_gaps_test.go | E17, E18; layer `unknown` with a pending gap and passing criteria |
| T14 | R12, R16 | unit | TestScoreMatrixHandlesMissingAndUnreadableGapLists | internal/services/traceability_service_gaps_test.go | E19 (warn note), E20 (both S06 errors unchanged, no file), E21 (`ErrLoadingResearch`) |
| T15 | R15 | unit | TestBuildAndScoreMatrixReturnIntentAndSpecErrorsUnchanged | internal/services/traceability_service_test.go | E22 for both methods; `errors.As` to `*apperrors.ErrIntentNotFound` / `*apperrors.ErrSpecNotFound`; exit 3; no `traceability.json` |
| T16 | R17 | unit | TestScoreMatrixReturnsSavingErrorAndKeepsThePreviousFile | internal/services/traceability_service_test.go | E23 with `writeFailingFileStore`; exit 1; `errors.Is(err, testutil.ErrDiskFull)`; error log captured with a buffer handler |
| T17 | R18 | unit | TestBuildAndScoreMatrixStopWhenTheContextIsDone | internal/services/traceability_service_test.go | E24: counting store sees zero reads and writes |
| T18 | R14, R21 | unit | TestScoreMatrixIsRepeatableAndSavesWhatItReturns | internal/services/traceability_service_test.go | E25; saved file decodes to `outcome.Matrix`; log has `criteria`, `status`, `gap_checks` |
| T19 | R01, R04 | unit | TestScoreMatrixRebuildsCoversFromTheCurrentSpec | internal/services/traceability_service_test.go | build, then save a spec where `draft` no longer covers SC2; score shows no `draft` cover (D10) |
| T20 | R04, R14 | e2e (handed to wire-wave-7) | forge verify writes traceability.json with an L4 criteria list | tests/e2e/wave_07_e2e_test.go | with the scripted core and judge, `forge verify` on the x-posting fixture saves `.forge/traceability.json` (schema_version 1, one entry per criterion) and the report's L4 criteria match it; an intent criterion with no covering node shows `unknown` and the verdict is not `pass` |

## 8. Out of scope
- Running L1–L3 or the holistic judge, merging this layer part with the holistic judge (S48) and acceptance (S49)
  into the final L4 layer, and choosing the verdict: S54.
- Linking criteria to individual generated test files or individual ledger assertions (S39/S44 do not exist in the
  waves this spec may depend on); L2 edge tests as criterion evidence (Q04).
- Filling `LintInput.TestIndex` for L0-07 (S23 Q06): a later spec can derive it from `BuildMatrix`'s `L1:` covers.
- Any command or flag. HTML rendering of the matrix: S50.
- Wiring: wire-wave-6 (S53) builds `repositories.NewTraceabilityRepository(<FORGE_DIR FileStore>)` and
  `services.NewTraceabilityService(intentService, specService, researchRepository, traceabilityRepository, logger)`
  in `app.go` (no command to register). wire-wave-7 (S61) passes the service to S54's verify service and adds T20,
  because only `forge verify` reaches it from the real binary.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | The Owns cell has no `internal/apperrors/` file, but 06-contracts §3 puts every domain's errors there. | §5 row 1 adds `internal/apperrors/traceability_errors.go` (new file, no other spec writes it); the orchestrator should add it to S47's Owns, as for S22. |
| Q02 | If `research/gaps.json` is missing at L4, is that "no gaps" or a block? | A `warn` note (R12): visible, never a clean pass, and it does not block workflows adopted without research (S64). |
| Q03 | Should the spec get an explicit node → gap link (for example `implements: [G1]`)? | No new field (S05 owns the model); an adopted gap is traced through its claims cited in `rate_limit`/`rules` (D08), the convention S38 asks the architect to follow. |
| Q04 | Should L2 edge tests count as criterion evidence? | No; only `L1:` node tests, `L3:simulation` and the holistic judge. Edges are not linked to criteria in the spec. |
| Q05 | Should `deterministic` criteria also need the holistic judge's agreement? | Yes (D06): the judge answers every criterion, and a judge `fail` fails the criterion; a missing verdict makes it `unknown`. |
| Q06 | Gap checks have no slot in `TraceabilityMatrix`, so `traceability.json` does not store them. | They are returned in `TraceabilityOutcome.GapChecks` and as `LayerResult.Notes` (they reach the report); a later migration may add a `gaps` field to S21's model. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test -run 'Traceability|Matrix' ./internal/repositories/... ./internal/services/...
go test ./internal/...
make verify
```

## 11. Research notes
- Orphan covers are reported, not dropped (D09) · matrix rebuilt from the current spec every run (D10) · missing evidence is `unknown`, not zero (D07). Details in `.work/S47/research.md`.
