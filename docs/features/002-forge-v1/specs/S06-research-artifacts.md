# S06 · Research artifacts

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 1 · **Depends on:** S02
- **Requirements covered:** REQ-F02, REQ-F03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Research in Forge produces claims, not prose (PRD §9.2). Each claim is one line of `.forge/research/claims.jsonl`,
and the reference workflow and gap list built from those claims (PRD §9.3) are stored next to it. Today Forge has
one model (`internal/models/project_state.go:27-34`) and one repository (`internal/repositories/project_repository.go:18-25`).
It has no claim, gap or reference-workflow shape and no way to append a JSON line (`internal/storage/file_store.go:15-21`;
S02 adds `AppendFile`). Seven later specs read or write these files (`06-contracts.md` §2: S23, S30, S31, S33, S37, S38, S65).
So they need one binding data shape and one repository that never loses or silently skips a line.

This spec adds the models, the `ResearchRepository` and the research error types. It adds no service and no command.
Facet research (S30), quote checks (S31), gap analysis and the gap gate (S37) build on it.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `AppendClaims(claims)` is called with one or more claims THE SYSTEM SHALL encode each claim as one JSON line ending in `\n`, with `schema_version` set to 1 and `&`, `<`, `>` not escaped, and append all lines to `research/claims.jsonl` with **one** `FileStore.AppendFile` call, keeping every existing line. |
| R02 | WHEN `AppendClaims` is called with an empty or nil list THE SYSTEM SHALL write nothing, not create the file, and return nil. |
| R03 | IF `AppendFile` fails THEN `AppendClaims` SHALL return that raw error, so the caller can wrap it. |
| R04 | WHEN `FindClaims()` is called and `research/claims.jsonl` exists THE SYSTEM SHALL return every claim in file order. It SHALL ignore only the empty piece after the final `\n`, accept `\r\n` line ends, and return a claim whose line has no `schema_version` with `SchemaVersion` 1. |
| R05 | WHEN `FindClaims()` is called and the file does not exist THE SYSTEM SHALL return an empty, non-nil list and no error. |
| R06 | IF a claims line is blank, is not valid JSON, is not a JSON object (including `null`), has a blank `id`, or has a negative or fractional `schema_version` THEN `FindClaims` SHALL return `ErrResearchFileCorrupt` naming `research/claims.jsonl` and the 1-based line number, and return no claims. It SHALL never skip a bad line. |
| R07 | IF a claims line has `schema_version` greater than 1 THEN `FindClaims` SHALL return `ErrUnsupportedResearchVersion` with the file name, the line number, the found version and 1. |
| R08 | IF reading a research file fails for any reason other than "does not exist" THEN the repository SHALL return the raw error. |
| R09 | WHEN `ReplaceClaims(claims)` is called THE SYSTEM SHALL encode every claim as in R01 and write all lines with **one** atomic `FileStore.WriteFile`. An empty or nil list SHALL write an empty file. IF encoding or writing fails THEN it SHALL return the raw error and leave the previous file unchanged. |
| R10 | WHEN the PRD §9.2 example line (`testutil.PRDExampleClaimLine`) is decoded into a `Claim` and encoded again by the repository's line encoder with `SchemaVersion` 0 THE SYSTEM SHALL produce exactly the same bytes plus the `\n`. |
| R11 | WHEN `SaveReference(reference)` is called THE SYSTEM SHALL write `research/reference.json` atomically as 2-space-indented JSON ending in `\n`, with `schema_version` 1 and `steps` written as `[]` when nil, without changing the caller's value. `FindReference()` SHALL return the saved value. |
| R12 | WHEN `SaveGaps(gapList)` is called THE SYSTEM SHALL write `research/gaps.json` the same way (`schema_version` 1, `gaps` as `[]` when nil, caller's value unchanged). `FindGaps()` SHALL return the saved value. |
| R13 | IF `research/reference.json` or `research/gaps.json` does not exist THEN `FindReference` / `FindGaps` SHALL return an error that matches `fs.ErrNotExist` (checked with `errors.Is`). |
| R14 | IF `reference.json` or `gaps.json` is not valid JSON, is not a JSON object, or has a `schema_version` that is missing, zero, negative or fractional THEN the find SHALL return `ErrResearchFileCorrupt` naming the file with line number 0. IF the version is greater than 1 THEN it SHALL return `ErrUnsupportedResearchVersion`. |
| R15 | IF `SaveReference` or `SaveGaps` is called with nil THEN it SHALL return `ErrInvalidInput` (field `reference` or `gap_list`, reason `is required`) and write nothing. |
| R16 | WHEN `SaveBrief(markdown)` is called THE SYSTEM SHALL write the bytes unchanged to `research/brief.md` with one atomic `WriteFile`. |
| R17 | IF `WriteFile` fails in `SaveReference`, `SaveGaps` or `SaveBrief` THEN the repository SHALL return the raw error and the previous file SHALL stay as it was. |
| R18 | THE SYSTEM SHALL give every research error an `Error()` message, an `ExitCode()` and an `ErrorCode()` as listed in §4.4, and every wrapping error SHALL implement `Unwrap()`. |
| R19 | WHEN a test calls the `testutil` research builders THE SYSTEM SHALL return claims, gaps and a reference workflow that save and load through the repository without change. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Names and fields are exactly the `06-contracts.md` §5 S06 block. This spec adds json tags, a `SchemaVersion` field on `Claim` and `ReferenceWorkflow`, named enum constants, file-name constants and the typed errors. | 06-contracts.md §5 S06 (owner refines) |
| D02 | Enum fields stay `string` (as the contract says), with named constants for every allowed value. The repository does not reject unknown enum values; the writing services (S30, S31, S37) own them. | 06-contracts.md §5 S06; `.claude/rules/go-layers.md` (repositories: no validation) |
| D03 | Claims are appended with one `AppendFile` call per `AppendClaims` call, so a batch is all-or-nothing on disk. Every other research write is one atomic `WriteFile`. | 05-architecture.md §7; 06-contracts.md §5 S02 (`AppendFile` "no partial line on error"); `internal/storage/local_file_store.go:39` |
| D04 | `FindClaims` reads the whole file with `ReadFile` and splits on `\n`. It does not use `bufio.Scanner`, whose 64 KiB token limit would stop on a long quote. | https://pkg.go.dev/bufio#Scanner (research.md #2) |
| D05 | A blank line in the middle of `claims.jsonl` is corrupt. Only the empty piece after the final `\n` is ignored. `\r\n` is accepted because JSON ignores the `\r`. | https://jsonlines.org/ (research.md #1); SPEC-NOTES "never skip" |
| D06 | Lines and files are encoded with `json.Encoder` and `SetEscapeHTML(false)`, so URLs with `&` stay readable and lines round-trip byte for byte. `Encode` adds the `\n` that ends a JSONL line. | https://pkg.go.dev/encoding/json#Encoder.SetEscapeHTML (research.md #3) |
| D07 | `Claim` field order follows the PRD §9.2 example line, and fields that the example does not have (`status`, `checked_at`, `stale`, `schema_version`, source `primary`) use `omitempty`. That is what makes R10 hold. | PRD §9.2 example line (00-prd.md:573-576) |
| D08 | Each claim line carries `schema_version`; a missing one is read as 1, because the PRD §9.2 example line has none. `reference.json` and `gaps.json` are written only by Forge, so a missing version there is corrupt. A version above 1 is unsupported (upgrade Forge). | 05-architecture.md §7 ("every stored format has schema_version"); PRD §9.2; S03 spec D05 (missing version is corrupt) |
| D09 | The repository returns byte-classification errors (`ErrResearchFileCorrupt`, `ErrUnsupportedResearchVersion`) and otherwise raw errors. Services wrap raw errors in `ErrSavingResearch` / `ErrLoadingResearch` and map `fs.ErrNotExist` to `ErrResearchArtifactNotFound`, and they log. | S03 spec §4.6 (specs/S03-phase-state-machine.md:299); `internal/repositories/project_repository.go:44-45`; `.claude/rules/errors-and-validation.md` |
| D10 | A missing `claims.jsonl` means "no claims yet" (empty list). A missing `reference.json` or `gaps.json` is `fs.ErrNotExist`, because a phase that needs them must not run on nothing. | 05-architecture.md §8.1 (fail closed); S03 spec R22 (missing audit file = empty list) |
| D11 | Corrupt and unsupported-version errors use exit 1; "not found" uses exit 3. | 06-contracts.md §3 rows 1 and 3 |
| D12 | Repository failure fakes live in the test file and embed `*storage.MemoryFileStore`; shared sample data lives in `internal/testutil/research_fakes.go`. | 05-architecture.md §3.6; S03 spec §5 row 16 |

## 4. Contracts

### 4.1 Models

```go
// internal/models/claim.go
package models

import "time"

// CurrentClaimSchemaVersion is the version of one line of research/claims.jsonl.
// Bump it (and add a migration) whenever the shape of Claim changes.
const CurrentClaimSchemaVersion = 1

// The research facets a claim can come from (PRD §9.1).
const (
    ClaimFacetBestPractice = "best_practice"
    ClaimFacetPlatform     = "platform"
    ClaimFacetLegal        = "legal"
    ClaimFacetFailureModes = "failure_modes"
    ClaimFacetPriorArt     = "prior_art"
    ClaimFacetBenchmarks   = "benchmarks"
)

// How strongly a claim binds the design.
const (
    ClaimLevelMust   = "must"
    ClaimLevelShould = "should"
    ClaimLevelCould  = "could"
    ClaimLevelInfo   = "info"
)

// How sure research is about a claim.
const (
    ClaimConfidenceHigh   = "high"
    ClaimConfidenceMedium = "medium"
    ClaimConfidenceLow    = "low"
)

// Where a claim is in quote checking (S31 sets it).
const (
    ClaimStatusUnverified   = "unverified"
    ClaimStatusVerified     = "verified"
    ClaimStatusSingleSource = "single_source"
    ClaimStatusRejected     = "rejected"
)

// Claim is one cited statement from research: one line of research/claims.jsonl.
// Field order matches the PRD §9.2 example line so that line round-trips byte for byte.
type Claim struct {
    ID            string        `json:"id"` // C1, C2, …
    Facet         string        `json:"facet"`
    Claim         string        `json:"claim"`
    Level         string        `json:"level"`
    Sources       []ClaimSource `json:"sources"`
    Corroboration int           `json:"corroboration"`
    Confidence    string        `json:"confidence"`
    AppliesTo     []string      `json:"applies_to"`
    Status        string        `json:"status,omitempty"`
    CheckedAt     *time.Time    `json:"checked_at,omitempty"`
    Stale         bool          `json:"stale,omitempty"`
    SchemaVersion int           `json:"schema_version,omitempty"`
}

// ClaimSource is one page that backs a claim, with the exact quote taken from it.
type ClaimSource struct {
    URL       string `json:"url"`
    Quote     string `json:"quote"`
    Retrieved string `json:"retrieved"`           // YYYY-MM-DD
    Published string `json:"published,omitempty"` // YYYY-MM-DD or YYYY-MM
    Primary   bool   `json:"primary,omitempty"`   // official docs or the statute itself
}
```

```go
// internal/models/reference_workflow.go
package models

// CurrentReferenceWorkflowSchemaVersion is the version of research/reference.json.
const CurrentReferenceWorkflowSchemaVersion = 1

// ReferenceWorkflow is the expert-grade process research drafts, as ordered steps (PRD §9.3).
type ReferenceWorkflow struct {
    SchemaVersion int             `json:"schema_version"`
    Steps         []ReferenceStep `json:"steps"`
}

// ReferenceStep is one step of the reference workflow and the claims behind it.
type ReferenceStep struct {
    Order    int      `json:"order"`
    Text     string   `json:"text"`
    ClaimIDs []string `json:"claim_ids"`
}
```

```go
// internal/models/gap.go
package models

// CurrentGapListSchemaVersion is the version of research/gaps.json.
const CurrentGapListSchemaVersion = 1

// How serious a gap is (PRD §9.3).
const (
    GapSeverityMust   = "must"   // legal, terms of service or data-loss risk
    GapSeverityShould = "should" // quality or reliability
    GapSeverityCould  = "could"  // nice to have
)

// What the user decided about a gap.
const (
    GapDecisionPending  = "pending"
    GapDecisionAdopted  = "adopted"
    GapDecisionRejected = "rejected"
    GapDecisionDeferred = "deferred"
)

// Gap is one difference between what the user asked for and what practice says.
type Gap struct {
    ID           string   `json:"id"` // G1, G2, …
    Severity     string   `json:"severity"`
    RequestSays  string   `json:"request_says"`
    PracticeSays string   `json:"practice_says"`
    ClaimIDs     []string `json:"claim_ids"`
    Decision     string   `json:"decision"`
    Reason       string   `json:"reason,omitempty"`
    Override     bool     `json:"override"`
}

// GapList is what Forge saves in research/gaps.json.
type GapList struct {
    SchemaVersion int   `json:"schema_version"`
    Gaps          []Gap `json:"gaps"`
}
```

### 4.2 Repository

```go
// internal/repositories/research_repository.go
package repositories

// Research file paths, relative to the forge folder (FORGE_DIR). Exported so services can name them in errors.
const (
    ResearchClaimsFile    = "research/claims.jsonl"
    ResearchReferenceFile = "research/reference.json"
    ResearchGapsFile      = "research/gaps.json"
    ResearchBriefFile     = "research/brief.md"
)

// ResearchRepository saves and loads the research artifacts in .forge/research/.
type ResearchRepository interface {
    AppendClaims(claims []models.Claim) error
    FindClaims() ([]models.Claim, error)
    ReplaceClaims(claims []models.Claim) error
    SaveReference(reference *models.ReferenceWorkflow) error
    FindReference() (*models.ReferenceWorkflow, error)
    SaveGaps(gapList *models.GapList) error
    FindGaps() (*models.GapList, error)
    SaveBrief(markdown []byte) error
}

// NewResearchRepository creates a ResearchRepository on top of any FileStore.
func NewResearchRepository(fileStore storage.FileStore) ResearchRepository
```

Private helpers (one job each, ≤ 40 lines): `encodeClaimLine(claim models.Claim) ([]byte, error)` (Encoder, `SetEscapeHTML(false)`,
writes the claim as given), `encodeClaimLines(claims []models.Claim) ([]byte, error)` (copies each claim, sets
`SchemaVersion = models.CurrentClaimSchemaVersion`, joins the lines), `decodeClaimLine(lineNumber int, line []byte) (models.Claim, error)`
(R06/R07 classification), `encodePrettyJSON(value any) ([]byte, error)` (Encoder, `SetIndent("", "  ")`, `SetEscapeHTML(false)`),
and `checkFileSchemaVersion(fileName string, version int) error` (R14). `FindReference` and `FindGaps` decode straight into the
model. A fractional version is caught because `json.Unmarshal` refuses `1.5` for an `int` field, and that error becomes
`ErrResearchFileCorrupt` (`cannot decode: …`). A `null` file decodes to the zero value, so its version 0 gives `schema_version is missing`.
`decodeClaimLine` checks `bytes.TrimSpace(line)`: empty → `line is blank`; exactly `null` → `not a JSON object`; then decodes.

Save behaviour: `SaveReference` and `SaveGaps` copy the value (`copied := *reference`), set the copy's `SchemaVersion` to the current
version and turn a nil list into an empty one, then encode and `WriteFile`. The caller's value is never changed.

### 4.3 File formats

`research/claims.jsonl`, one claim per line (the second line shows every optional field):
```json
{"id":"C14","facet":"platform","claim":"Bulk senders to Gmail must support one-click unsubscribe","level":"must","sources":[{"url":"https://example.com/sender-guidelines?lang=en&section=unsubscribe","quote":"Bulk senders must support one-click unsubscribe","retrieved":"2026-11-27","published":"2023-10"}],"corroboration":2,"confidence":"high","applies_to":["draft","send"],"schema_version":1}
{"id":"C15","facet":"legal","claim":"Commercial email must include a postal address","level":"must","sources":[{"url":"https://example.com/statute","quote":"must include the sender's valid physical postal address","retrieved":"2026-11-27","primary":true}],"corroboration":1,"confidence":"high","applies_to":["draft"],"status":"verified","checked_at":"2026-11-28T09:00:00Z","schema_version":1}
```

`research/reference.json`:
```json
{
  "schema_version": 1,
  "steps": [
    { "order": 1, "text": "Collect leads from the CRM", "claim_ids": ["C3"] },
    { "order": 2, "text": "Draft a personalised email per lead", "claim_ids": ["C14", "C15"] }
  ]
}
```

`research/gaps.json`:
```json
{
  "schema_version": 1,
  "gaps": [
    { "id": "G1", "severity": "must", "request_says": "send to everyone at once",
      "practice_says": "bulk senders must offer one-click unsubscribe", "claim_ids": ["C14"],
      "decision": "rejected", "reason": "internal list only", "override": true }
  ]
}
```

`research/brief.md`: Markdown bytes as S37 renders them; the repository stores them unchanged.

### 4.4 Errors (`internal/apperrors/research_errors.go`)
| error (fields) | constructor | exit | ErrorCode | example message |
|---|---|---|---|---|
| `ErrResearchFileCorrupt{FileName string; LineNumber int; Reason string; Err error}` | `NewErrResearchFileCorrupt(fileName string, lineNumber int, reason string, err error)` | 1 | `research_file_corrupt` | `research/claims.jsonl line 3 is corrupt: cannot decode: <cause>` · with line 0: `research/gaps.json is corrupt: schema_version is missing` |
| `ErrUnsupportedResearchVersion{FileName string; LineNumber int; FoundVersion, SupportedVersion int}` | `NewErrUnsupportedResearchVersion(fileName string, lineNumber, foundVersion, supportedVersion int)` | 1 | `research_version_unsupported` | `research/gaps.json has schema_version 2, but this forge reads up to 1 (upgrade forge)` |
| `ErrResearchArtifactNotFound{FileName string}` | `NewErrResearchArtifactNotFound(fileName string)` | 3 | `research_artifact_not_found` | `no research/reference.json yet (run "forge research" first)` |
| `ErrSavingResearch{FileName string; Err error}` | `NewErrSavingResearch(fileName string, err error)` | 1 | `research_save_failed` | `could not save research/claims.jsonl: disk full` |
| `ErrLoadingResearch{FileName string; Err error}` | `NewErrLoadingResearch(fileName string, err error)` | 1 | `research_load_failed` | `could not load research/claims.jsonl: <cause>` |

`ErrResearchFileCorrupt`, `ErrSavingResearch` and `ErrLoadingResearch` implement `Unwrap()` (`ErrResearchFileCorrupt` returns `Err`,
which may be nil). The repository returns only the first two of this table; services in S30, S31, S37 and S65 use the other three.
`ErrInvalidInput` (exit 2, `internal/apperrors/validation_errors.go:6`) is reused for R15.

Corrupt reasons used (exact text): `line is blank`, `cannot decode: <cause>`, `not a JSON object`, `id is missing`,
`schema_version is negative`, `schema_version is missing`.

### 4.5 Test fixtures (`internal/testutil/research_fakes.go`)
```go
// PRDExampleClaimLine is the PRD §9.2 claim line with a fixture URL and quote (no trailing newline).
const PRDExampleClaimLine = `{"id":"C14","facet":"platform","claim":"Bulk senders to Gmail must support one-click unsubscribe","level":"must","sources":[{"url":"https://example.com/sender-guidelines?lang=en&section=unsubscribe","quote":"Bulk senders must support one-click unsubscribe","retrieved":"2026-11-27","published":"2023-10"}],"corroboration":2,"confidence":"high","applies_to":["draft","send"]}`

// NewTestClaim returns a verified claim with one primary source, checked at FixedTime.
func NewTestClaim(identifier string, facet string, level string) models.Claim
// NewTestGap returns a gap that cites claim C1.
func NewTestGap(identifier string, severity string, decision string) models.Gap
// NewTestGapList returns a version-1 gap list holding the given gaps in order.
func NewTestGapList(gaps []models.Gap) *models.GapList
// NewTestReferenceWorkflow returns a version-1 reference workflow with two steps that cite C1 and C2.
func NewTestReferenceWorkflow() *models.ReferenceWorkflow
```
Fixture URLs use `example.com`; they are not real citations.

No command, flag, environment variable or exit code is added.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/models/claim.go` | new | model | `Claim`, `ClaimSource`, version + enum constants (§4.1) | `internal/models/project_state.go` |
| 2 | `internal/models/reference_workflow.go` | new | model | `ReferenceWorkflow`, `ReferenceStep`, version constant | `internal/models/project_state.go` |
| 3 | `internal/models/gap.go` | new | model | `Gap`, `GapList`, version + enum constants | `internal/models/project_state.go` |
| 4 | `internal/apperrors/research_errors.go` | new | errors | the five errors of §4.4 | `internal/apperrors/project_errors.go` |
| 5 | `internal/testutil/research_fakes.go` | new | test helper | `PRDExampleClaimLine` and the four builders of §4.5 | `internal/testutil/testutil.go` |
| 6 | `internal/repositories/research_repository.go` | new | repository | interface, constructor, file constants, the eight methods and private helpers (§4.2) | `internal/repositories/project_repository.go` |
| 7 | `internal/repositories/research_repository_test.go` | new | test | repository rows of §7; fakes `appendFailingFileStore`, `writeFailingFileStore`, `readFailingFileStore` (each embeds `*storage.MemoryFileStore` and returns `testutil.ErrDiskFull` from one method) | `internal/repositories/project_repository_test.go` |
| 8 | `internal/repositories/research_repository_errors_test.go` | new | test | error-method rows of §7 (Q03) | `internal/apperrors/exit_codes_test.go` |
| 9 | `docs/features/002-forge-v1/built/S06-research-artifacts.md` | new | docs | what was built, files, test results | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `AppendClaims(nil)` or `AppendClaims([]models.Claim{})` | returns nil; no `AppendFile` call; `FileExists(research/claims.jsonl)` stays false |
| E02 | the same claim appended twice | both lines are kept; `FindClaims` returns two claims (id uniqueness is S30's job, Q02) |
| E03 | `AppendFile` fails | raw `testutil.ErrDiskFull` returned (`errors.Is`); the store holds the earlier lines only |
| E04 | file ends without a final `\n` | the last line is still read |
| E05 | file uses `\r\n` | every claim is read |
| E06 | blank or spaces-only line 2 of 3 | `ErrResearchFileCorrupt{research/claims.jsonl, 2, "line is blank"}`, exit 1, no claims |
| E07 | line 3 is `{"id":"C3",` (truncated by hand) | `ErrResearchFileCorrupt` line 3, reason starts `cannot decode:`, `Unwrap` gives the JSON error |
| E08 | line is `null`, `[]`, `"text"` or `7` | `null` → `not a JSON object`; the others fail to decode → `cannot decode: …`; exit 1 |
| E09 | line has `"id":""` or no `id` | `ErrResearchFileCorrupt`, reason `id is missing` |
| E10 | file starts with a UTF-8 byte order mark | line 1 is corrupt (`cannot decode: …`), per JSON Lines rules |
| E11 | claim line `"schema_version":2` | `ErrUnsupportedResearchVersion{research/claims.jsonl, line, 2, 1}`, exit 1 |
| E12 | claim line `"schema_version":-1` / `1.5` | `schema_version is negative` / `cannot decode: …`, exit 1 |
| E13 | claim line without `schema_version` (the PRD line) | read with `SchemaVersion` 1 |
| E14 | quote of 200 000 characters, with unicode (`é`, `—`, `日本`) | appended and read back unchanged (no 64 KiB limit) |
| E15 | source URL with `&`, `<`, `>` | written as raw characters, not `&` |
| E16 | `CheckedAt` = `testutil.FixedTime` | written `"2026-11-28T09:00:00Z"`, read back equal (`time.Time.Equal`) |
| E17 | `ReplaceClaims([]models.Claim{})` | `research/claims.jsonl` exists and is empty; `FindClaims` returns an empty list |
| E18 | `WriteFile` fails during `ReplaceClaims`, `SaveReference`, `SaveGaps` or `SaveBrief` | raw `ErrDiskFull`; the previous file bytes are unchanged |
| E19 | `gaps.json` has no `schema_version`, or `0` | `ErrResearchFileCorrupt{research/gaps.json, 0, "schema_version is missing"}` |
| E20 | `reference.json` has `"schema_version":3` | `ErrUnsupportedResearchVersion{research/reference.json, 0, 3, 1}` |
| E21 | `gaps.json` is `[]` or `{"schema_version":` | `ErrResearchFileCorrupt`, reason starts `cannot decode:` (an array cannot decode into the struct) |
| E22 | `SaveGaps(&models.GapList{})` (zero value) | file has `"schema_version": 1` and `"gaps": []`; the caller's `SchemaVersion` is still 0 |
| E23 | `SaveGaps(nil)` / `SaveReference(nil)` | `ErrInvalidInput` field `gap_list` / `reference`, exit 2; no file written (Q01) |
| E24 | `FindGaps` / `FindReference` before anything was saved | error with `errors.Is(err, fs.ErrNotExist)` |
| E25 | read fails with a disk error | raw `ErrDiskFull` from every find method |
| E26 | unknown field in a claim line (`"extra":1`) | ignored, the claim is read (Q04) |

## 7. Test plan (TDD order)
All repository tests use `storage.NewMemoryFileStore()` and the builders from `internal/testutil/research_fakes.go`.
Table-driven where a row lists three or more cases.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R18 | unit | TestResearchErrorsReportTheirExitAndErrorCodes | internal/repositories/research_repository_errors_test.go | table over the five errors: `apperrors.ExitCodeFor` gives 1/1/3/1/1, `ErrorCode()` matches §4.4, messages match §4.4 examples (line and line-0 forms) |
| T02 | R18 | unit | TestWrappingResearchErrorsUnwrapToTheirCause | internal/repositories/research_repository_errors_test.go | `errors.Is(err, testutil.ErrDiskFull)` for corrupt, saving and loading errors |
| T03 | R10 | unit | TestPRDExampleClaimLineRoundTripsByteForByte | internal/repositories/research_repository_test.go | decode `PRDExampleClaimLine`, `encodeClaimLine` → identical bytes + `\n`; `&` not escaped (E15) |
| T04 | R01, R04 | unit | TestAppendClaimsThenFindClaimsReturnsThemInOrder | internal/repositories/research_repository_test.go | two appends of 2 and 1 claims → 3 claims in order, each with `SchemaVersion` 1, every stored line ends in `\n` |
| T05 | R01 | unit | TestAppendClaimsWritesAllLinesInOneAppend | internal/repositories/research_repository_test.go | a counting fake (embeds the memory store) sees exactly one `AppendFile` call for three claims |
| T06 | R02 | unit | TestAppendClaimsWithNoClaimsWritesNothing | internal/repositories/research_repository_test.go | nil and empty list → nil, file does not exist (E01) |
| T07 | R03 | unit | TestAppendClaimsReturnsTheStorageErrorWhenAppendFails | internal/repositories/research_repository_test.go | `appendFailingFileStore` → `errors.Is(err, testutil.ErrDiskFull)`; earlier content unchanged (E03) |
| T08 | R05 | unit | TestFindClaimsWithoutAFileReturnsAnEmptyList | internal/repositories/research_repository_test.go | non-nil, length 0, nil error |
| T09 | R04 | unit | TestFindClaimsReadsTheAcceptedLineShapes | internal/repositories/research_repository_test.go | table: no final newline (E04), `\r\n` (E05), PRD line without version → 1 (E13), unknown field (E26), duplicate ids kept (E02) |
| T10 | R06 | unit | TestFindClaimsRejectsACorruptLineWithItsLineNumber | internal/repositories/research_repository_test.go | table E06–E10, E12: `errors.As` → `ErrResearchFileCorrupt`, right `LineNumber` and reason prefix, nil claims, exit 1 |
| T11 | R07 | unit | TestFindClaimsRejectsANewerClaimVersion | internal/repositories/research_repository_test.go | E11 fields and exit 1 |
| T12 | R04 | unit | TestClaimsWithLongUnicodeQuotesAndTimesRoundTrip | internal/repositories/research_repository_test.go | 200 000-character unicode quote and `CheckedAt` = FixedTime come back equal (E14, E16) |
| T13 | R09 | unit | TestReplaceClaimsOverwritesTheWholeFile | internal/repositories/research_repository_test.go | 3 appended, replace with 1 → `FindClaims` returns only that one; empty replace → empty file (E17) |
| T14 | R09, R17 | unit | TestResearchWritesKeepThePreviousFileWhenWriteFails | internal/repositories/research_repository_test.go | table over `ReplaceClaims`, `SaveReference`, `SaveGaps`, `SaveBrief` with `writeFailingFileStore`: raw `ErrDiskFull`, earlier bytes unchanged (E18) |
| T15 | R11 | unit | TestSaveReferenceThenFindReferenceReturnsTheSameSteps | internal/repositories/research_repository_test.go | steps and claim ids equal; stored bytes are 2-space indented, end in `\n`, have `"schema_version": 1` |
| T16 | R12 | unit | TestSaveGapsThenFindGapsReturnsTheSameDecisions | internal/repositories/research_repository_test.go | every `Gap` field equal, including `Override` and `Reason` |
| T17 | R11, R12 | unit | TestSaveResearchFilesWritesVersionAndEmptyListsWithoutChangingTheCaller | internal/repositories/research_repository_test.go | zero-value `GapList` and `ReferenceWorkflow` → `[]` lists and version 1 on disk; caller's `SchemaVersion` still 0 (E22) |
| T18 | R13 | unit | TestFindReferenceAndGapsWithoutAFileReturnNotExist | internal/repositories/research_repository_test.go | `errors.Is(err, fs.ErrNotExist)` for both (E24) |
| T19 | R14 | unit | TestFindGapsAndReferenceRejectCorruptOrNewerFiles | internal/repositories/research_repository_test.go | table E19, E20, E21, fractional version, `null` file: right error type, `LineNumber` 0, versions |
| T20 | R15 | unit | TestSaveGapsAndReferenceWithNilReturnInvalidInput | internal/repositories/research_repository_test.go | `ErrInvalidInput` with the right field, exit 2, no file (E23) |
| T21 | R16 | unit | TestSaveBriefStoresTheMarkdownUnchanged | internal/repositories/research_repository_test.go | bytes equal, including unicode and a trailing newline |
| T22 | R08 | unit | TestResearchFindsReturnTheStorageErrorWhenReadFails | internal/repositories/research_repository_test.go | table over the three finds with `readFailingFileStore`: `errors.Is(err, testutil.ErrDiskFull)` (E25) |
| T23 | R19 | unit | TestResearchTestBuildersRoundTripThroughTheRepository | internal/repositories/research_repository_test.go | `NewTestClaim`, `NewTestGapList(NewTestGap…)`, `NewTestReferenceWorkflow` save and load equal |

There is no command in this spec, so there is no command test and no e2e row.

## 8. Out of scope
- Running facets, budgets, `facets.json` (S30); quote fetch, match and support judging, page cache (S31).
- Staleness and the 12-month recency rule (S65 sets `Stale`, `CheckedAt`); load-bearing rules and `research://claims/…` binding lint (S23).
- Building the reference workflow, gap analysis, the `gaps_acknowledged` gate, the rejected-must guard and the override audit entry (S37, S03).
- Rendering `brief.md` (S37) and the `forge gaps`, `forge claims`, `forge research` commands (S37, S65, S69).
- Claim id assignment and uniqueness (S30 / S31).
- Wiring: the wiring spec builds `repositories.NewResearchRepository(application fileStore)` once in `internal/app/app.go` and passes
  it to `ResearchFacetService` (S30), `QuoteVerifierService` (S31), `GapService` (S37) and later research readers. This spec does not edit `app.go`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | What should `SaveReference(nil)` / `SaveGaps(nil)` do? | Return `ErrInvalidInput` (field `reference` / `gap_list`) and write nothing, instead of panicking or writing `null` (R15). |
| Q02 | Should the repository reject a claim whose id is already in the file? | No. It keeps both lines; id assignment and uniqueness belong to S30/S31 (E02). |
| Q03 | `08-workflow.md` Owns lists `research_errors.go` but no `research_errors_test.go`. Where do error tests go? | In `internal/repositories/research_repository_errors_test.go`, which matches the owned `research_repository*` pattern (T01, T02). |
| Q04 | Is an unknown field in a claim line corrupt? | No. It is ignored (`encoding/json` default), so a newer Forge's optional field does not break an older reader of the same version (E26). |

## 10. Verification
```bash
gofmt -l internal/
go build ./... && go vet ./...
go test ./internal/repositories/... ./internal/models/... ./internal/apperrors/... ./internal/testutil/...
go test -run 'Research|Claim|PRDExample' -v ./internal/repositories/...
make verify
```

## 11. Research notes
Details are in `.work/S06/research.md`.
- JSON Lines rules (final `\n`, blank lines invalid) → D05, E04–E06.
- `bufio.Scanner` 64 KiB limit avoided by reading the whole file → D04, E14.
- `SetEscapeHTML(false)` so URLs stay readable and the PRD line round-trips → D06, T03.
