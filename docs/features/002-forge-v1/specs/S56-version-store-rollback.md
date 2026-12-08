# S56 · Immutable version store, promotion rule, history and rollback

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 7 · **Depends on:** S05, S14, S21, S52
- **Requirements covered:** REQ-C07
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §8.1 says every deployed workflow has exactly one live version, and that version is immutable: "nothing edits
v1.2 in place". PRD §8.2 says a new version goes live only if it is at least as good as the live one on every eval
metric, passes every regression test and survives its canary runs, and that "rolling back is a pointer swap, not a
rebuild". PRD §8.3 asks for `forge history`, a timeline that links each version to its spec diff, its verify report
and the trigger that caused it. Today Forge has no version store at all: the only stored file is `state.json`
(`internal/repositories/project_repository.go:14`), and 06-contracts.md §2 only reserves `versions/<semver>/…` and
`versions/live.json` for this spec. Without it, the update flow (S63) has nowhere to put a candidate, no rule to
decide promotion, and no way back when a canary trips.

This spec adds the store (one folder per version, written once, `meta.json` last), the live pointer, a pure
promotion rule, the `VersionService` (record, promote, history, rollback) and the `forge history` and
`forge rollback [--to vX.Y.Z]` commands.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `ParseWorkflowVersion(text)` gets `v<major>.<minor>.<patch>` with each part a decimal of 1–6 digits and no leading zero (except `0` itself) THE SYSTEM SHALL return the three numbers; for any other text (no `v`, two or four parts, leading zeros, signs, spaces, pre-release or build suffixes) it SHALL return `ErrInvalidInput` field `version` (exit 2). |
| R02 | WHEN two versions are compared THE SYSTEM SHALL order them by major, then minor, then patch as numbers, so `v1.10.0` is newer than `v1.9.0`. |
| R03 | WHEN `NextWorkflowVersion(highest, bump)` is called with bump `major`, `minor` or `patch` THE SYSTEM SHALL return the result of S52's `NextVersion(FormatWorkflowVersion(highest), bump)` parsed with `ParseWorkflowVersion` (so `major` → `major+1.0.0`, `minor` → `major.minor+1.0`, `patch` → `major.minor.patch+1`); IF the bump is `initial`, `none` or unknown THEN it SHALL return `ErrInvalidInput` field `bump` without calling S52. S56 has no bump arithmetic of its own. |
| R04 | WHEN `RecordVersion` is called on a store with no version in `versions/index.json` THE SYSTEM SHALL require bump `initial` and trigger kind `initial` and record `v1.0.0`; IF the bump or the trigger kind is not `initial` THEN it SHALL return `ErrInvalidInput` field `bump` or `trigger` (exit 2) and write nothing. |
| R05 | WHEN `RecordVersion` is called on a store that already has a version THE SYSTEM SHALL require bump `major`, `minor` or `patch` and a trigger kind `user_request`, `monitor_alert` or `research_expiry`, and SHALL record `NextWorkflowVersion(highest number in the index, bump)`; IF bump or trigger kind is `initial` or unknown THEN it SHALL return `ErrInvalidInput` (exit 2) and write nothing. |
| R06 | IF the trigger detail is longer than 500 characters or holds a control character (anything below U+0020, or U+007F) THEN `RecordVersion` SHALL return `ErrInvalidInput` field `trigger.detail` (exit 2); IF the spec path breaks the S05 path rules (blank, absolute, a `..` segment, not `.yaml`/`.yml`) or the report path is blank, absolute, has a `..` segment or does not end in `.json` THEN it SHALL return `ErrInvalidInput` field `spec_path` or `report_path` (exit 2). An empty spec path means `spec.yaml`. |
| R07 | WHEN `RecordVersion` runs THE SYSTEM SHALL copy, byte for byte, the spec (FORGE_DIR), the verify report (FORGE_DIR), `forge.lock` (project root, only when it exists) and every file directly inside the project's `prompts/` folder into `versions/<version>/` as `spec.yaml`, `report.json`, `forge.lock` and `prompts/<name>`. |
| R08 | IF the spec file or the report file does not exist THEN `RecordVersion` SHALL return `ErrVersionSourceNotFound` (exit 3) naming that path; IF reading any source fails THEN it SHALL log at error level and return `ErrLoadingVersionSource` (exit 1) keeping the cause. |
| R09 | WHEN the copies are written THE SYSTEM SHALL decode the stored `report.json` with `ReportRepository.FindReport`, and IF it cannot be decoded or `FindReport` returns `ErrUnsupportedReportVersion` THEN return `ErrVersionSourceInvalid` (exit 2); IF its verdict is not `pass` or `pass_with_warnings` THEN return `ErrVersionNotVerified` (exit 5) naming the verdict. |
| R10 | WHEN the copies are written THE SYSTEM SHALL load the stored `spec.yaml` with `SpecService.GetSpec` and hash it with `SpecService.SpecHash`; IF that hash differs from the report's `spec_hash` THEN it SHALL return `ErrVersionReportMismatch` (exit 5); spec errors from `GetSpec` and `SpecHash` SHALL be returned unchanged. |
| R11 | WHEN a live version exists at record time THE SYSTEM SHALL set `parent_version` to it, compute the spec diff from the parent's stored spec to the new stored spec with the S52 differ, and save it as `versions/<version>/diff.json`; WHEN no version is live THE SYSTEM SHALL leave `parent_version` empty and write no diff. |
| R12 | WHEN every check passes THE SYSTEM SHALL first add the version to `versions/index.json` and then write `versions/<version>/meta.json` as the last file, holding the version, parent, bump, trigger, spec hash, lock hash (`""` without a lock), verdict, the sorted list of stored files with each file's SHA-256, a content hash over that list, and the creation time from the clock. |
| R13 | IF `versions/<version>/meta.json` already exists for the number about to be recorded THEN `RecordVersion` SHALL return `ErrVersionAlreadyExists` (exit 4) and change no file. |
| R14 | IF any write to the version store fails THEN THE SYSTEM SHALL log at error level and return `ErrSavingVersion` (exit 1) keeping the cause, and a version without `meta.json` SHALL never be listed as complete, promoted or rolled back to. |
| R15 | IF `versions/index.json`, `versions/live.json` or a `meta.json` cannot be decoded or has a `schema_version` other than 1 THEN THE SYSTEM SHALL return `ErrVersionStoreCorrupt` (exit 1) naming the file; IF reading one fails in storage THEN `ErrLoadingVersionStore` (exit 1). A missing `index.json` means no versions; a missing `live.json` means no live version. |
| R16 | WHEN `CanPromote(candidate, live)` is called THE SYSTEM SHALL return a `PromotionDecision` whose `Allowed` is true only when no rule of §4.5 fails, and whose `Reasons` list every failing rule in the §4.5 order; it SHALL read no file and use no clock. |
| R17 | WHEN `CanPromote` compares metrics THE SYSTEM SHALL compare, for every L1 node id present in both reports, every metric of §4.5's compared list present in the live report, treat higher as better, skip live values `n/a` and `0/0`, and report `metric_missing` when the candidate lacks the metric or has `n/a`, `metric_not_comparable` when either value does not parse in the metric's form, and `metric_regressed` when the candidate value is lower. |
| R18 | WHEN `CanPromote` checks L4 THE SYSTEM SHALL report `criterion_regressed` for every success criterion whose live status is `pass` and whose candidate status is not `pass` (missing counts as not `pass`). |
| R19 | WHEN `CanPromote` checks the evidence THE SYSTEM SHALL report `regression_evidence_invalid` when a regression count is negative or passed exceeds run, `regression_tests_failed` when passed is below run, `canary_not_configured` when required canary runs are below 1, `canary_monitor_tripped` when a monitor tripped, and `canary_incomplete` when succeeded runs are below the required runs. |
| R20 | WHEN `Promote(request)` is called for a complete version newer than the live one (or with no live version) and `CanPromote` allows it, given the candidate's stored `report.json` with the request evidence and the live version's stored `report.json` (nil when nothing is live), THE SYSTEM SHALL verify the version's files against `meta.json` and then rewrite `versions/live.json` with the new live version and one appended change of kind `promote`, and return the decision. |
| R21 | IF `Promote` is refused by the rule THEN THE SYSTEM SHALL return the decision together with `ErrPromotionRefused` (exit 6) listing the reason rules, and SHALL not change `live.json`. IF the version is unknown → `ErrVersionNotFound` (3); incomplete → `ErrVersionIncomplete` (3); already live → `ErrVersionAlreadyLive` (4); not newer than live → `ErrVersionNotNewer` (4). |
| R22 | WHEN `Rollback` is called without a target THE SYSTEM SHALL choose the newest version that is lower than the live version and appears as `to_version` in a change of `live.json`; IF there is none THEN it SHALL return `ErrNoEarlierVersion` (exit 3). |
| R23 | WHEN `Rollback` is called with a target THE SYSTEM SHALL parse it (R01) and IF it is unknown return `ErrVersionNotFound` (3), IF incomplete `ErrVersionIncomplete` (3), IF it is the live version `ErrVersionAlreadyLive` (4), and IF it was never live `ErrVersionNeverLive` (exit 5). |
| R24 | IF no version is live THEN `Rollback` SHALL return `ErrNoLiveVersion` (exit 3). |
| R25 | WHEN the rollback target is chosen THE SYSTEM SHALL verify every file listed in its `meta.json` exists and has the recorded SHA-256, and IF one is missing or differs return `ErrVersionCorrupt` (exit 1) naming the file and leave `live.json` unchanged. |
| R26 | WHEN the target passes the check THE SYSTEM SHALL rewrite `versions/live.json` atomically with the target as live and one appended change of kind `rollback` holding from, to, cause (`user` or `monitor_trip`), note and time; IF the cause is not one of the two or the note breaks the R06 detail rules THEN it SHALL return `ErrInvalidInput` (2). No file under `versions/<semver>/` SHALL be written by a rollback. |
| R27 | WHEN `History()` is called THE SYSTEM SHALL return every indexed version newest first, each with status `live`, `retired` (was live before), `candidate` (never live) or `incomplete` (no `meta.json`), its creation time, bump, trigger, parent, verdict, and the locations of its spec diff and report. |
| R28 | WHEN the user runs `forge history` THE SYSTEM SHALL print the §4.7 timeline to stdout and exit 0, print `No versions recorded yet.` when the store is empty, and return typed service errors unchanged so they print once. |
| R29 | WHEN the user runs `forge rollback` or `forge rollback --to vX.Y.Z` THE SYSTEM SHALL call `Rollback` with cause `user` and print `Rolled back: <to> is live again (was <from>).` followed by the line `The deployed schedule still runs the installed project; forge update installs <to> into it.` and exit 0; positional arguments SHALL give `ErrInvalidInput` field `arguments` (exit 2). |
| R30 | THE SYSTEM SHALL log record, promote and rollback at info level with version numbers only, and SHALL never log the trigger detail or the rollback note. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Versions are written once. A version is complete when its `meta.json` exists; `meta.json` is always the last file written. Nothing in S56 rewrites a file under a complete `versions/<semver>/`. | PRD §8.1 ("Nothing edits v1.2 in place"); 06-contracts.md §2; research.md item 3 |
| D02 | `versions/index.json` lists every number handed out. `ListFiles` only lists files directly in a folder, so folders cannot be enumerated; the index is the list. It is saved before `meta.json`, so a crash leaves at worst an indexed version marked `incomplete`, and numbers are never reused. | 06-contracts.md §5 S02 (`ListFiles` non-recursive); 05-architecture.md §7 (fail closed) |
| D03 | The live pointer is `versions/live.json`, one small file rewritten whole with the atomic `WriteFile`. It keeps the list of every change (promote, rollback), which is also how "was ever live" is known. Rollback writes only this file. | PRD §8.2 ("rolling back is a pointer swap"); 06-contracts.md §2; `internal/storage/local_file_store.go:39-51` |
| D04 | Semantic versions are `vMAJOR.MINOR.PATCH`, strict: no leading zeros, numeric ordering, no pre-release or build parts; each part ≤ 6 digits so it fits an `int` everywhere. | 06-contracts.md §8; research.md item 1 (semver.org) |
| D05 | The caller gives the bump (`major|minor|patch`); S56 does not classify changes. S52 computes the bump from the diff (SPEC-NOTES S52) and S63 passes it. The first version is always `v1.0.0` with bump and trigger `initial`. | PRD §8.2 table, §8.3 ("v1.0 deployed"); 02-requirements.md REQ-C07 (S52 owns diff/impact) |
| D06 | Trigger kinds are `initial`, `user_request`, `monitor_alert`, `research_expiry`, plus a free-text detail of at most 500 characters with no control characters. The detail is untrusted text: stored as data, never logged, printed as plain text. | PRD §8.2 (three sources of change); 05-architecture.md §8 (untrusted text is data) |
| D07 | Every check runs on the stored copy, not on the working files: the report verdict and the spec hash are read from `versions/<v>/report.json` and `versions/<v>/spec.yaml`. A working file that changes during recording can therefore never produce a version whose report and spec disagree. | PRD §8.1 (each run pinned to the spec hash); S05 §4.5 (`GetSpec` takes any FORGE_DIR path) |
| D08 | Only versions whose stored report verdict is `pass` or `pass_with_warnings` can be recorded. `blocked`, `fail` and `error` reports are refused with exit 5, like the `verify_thresholds` gate. | S21 R-verdicts (S21-verification-report-model.md:88-92); 06-contracts.md §3 (exit 5 = gate not passed) |
| D09 | `CanPromote` is a pure package-level function in `promotion_rule.go`; the service method only delegates. It returns every failing reason, not just the first, so S63 can print all of them. | PRD §8.2 promotion rule; research.md item 2 (analysis gates promotion; adopt pure decision) |
| D10 | "Every eval metric" means the named quality metrics from S40 (`schema_valid`, `rubric_pass`, `consistency_k<k>`, `downstream_fit`, `held_out_rubric_pass`), S41 (`allowlist_ok`, `step_cap_ok`, `no_repeated_calls`, `outcome_pass`, `useful_steps`) and S42 (`tests`, a fraction). Counts and costs (`cases`, `samples`, `tool_calls`, `waste_steps`, `judge_cost_usd`, `judge_fell_back`…) are not quality and are not compared. All compared metrics are higher-is-better. | S40-llm-node-evals.md:216-227; S41-agent-node-trajectory-evals.md:178-181; S42-l1-test-runner.md:145 |
| D11 | Nodes present in only one report are not compared: scoped re-verify runs L1 only for impacted nodes, so an unimpacted node has no fresh metrics. | PRD §8.2 ("Only these get L1/L2 re-runs"); §9 Q04 |
| D12 | No tolerance: a candidate metric equal to live passes; any lower value fails. Fractions are compared exactly by cross-multiplication. | PRD §8.2 ("at least as good … on every eval metric"); research.md item 2 (reject failureLimit tolerance) |
| D13 | Canary evidence with fewer than 1 required run is refused (`canary_not_configured`): the PRD says every version "survives its canary runs". | PRD §8.2; 05-architecture.md §8 (fail closed); §9 Q02 |
| D14 | Default rollback target is the newest ever-live version lower than the live one. This never toggles: two rollbacks in a row go v1.3 → v1.2 → v1.1. `--to` may name any ever-live version, also a newer one (rolling forward to a version that passed promotion before). | PRD §8.2 ("back to v1.2"); §9 Q05 |
| D15 | Before a pointer moves to a version (promote or rollback), every file listed in its `meta.json` is re-hashed; a tampered or missing file stops the swap with exit 1. | 05-architecture.md §8 (fail closed); PRD §8.1 (runs can be replayed and explained) |
| D16 | The spec diff is produced by S52's `SpecDiffService.Diff` through a one-method port `VersionSpecDiffer` defined here, so tests use a tiny fake. It is saved as indented JSON of `models.SpecDiff`. | 06-contracts.md §5 (`SpecDiffService.Diff(old, new) models.SpecDiff`); .claude/rules/simple-code.md (interfaces at seams) |
| D17 | Input structs (`RecordVersionRequest`, `PromoteRequest`, `RollbackRequest`) live in `internal/services/version_service.go` and their shape checks are service guards, because this row owns no `requests` file. | 08-workflow.md:81 (Owns); S14 precedent (REFINEMENTS.md S14: "shape checks are service guards") |
| D18 | Commands print plain text from the returned values; there is no `--json` and no DTO, because this row owns no `dtos`/`mappers` file. | 08-workflow.md:81; S34 precedent (REFINEMENTS.md S34: "no --json; no DTO owned"); §9 Q03 |
| D19 | No methods take a `context.Context`: every operation is a handful of small local file reads and writes. | `internal/services/project_service.go:23-29` (same shape) |
| D20 | Hashes are 64-character lowercase hex SHA-256 without a prefix, like S05 `SpecHash`. The content hash is SHA-256 over the lines `<sha256>  <path>\n` of the sorted file list (the `sha256sum` line format). | S05-workflow-spec.md:33 (R16); REFINEMENTS.md S05 review flag (bare hex) |
| D21 | One bump routine: `NextWorkflowVersion` calls S52's `NextVersion` (a pure method; `NewSpecDiffService()` has no dependencies) instead of a second copy of the semver bump rules. The strict format is the same in both specs (6-digit parts, no suffix, `ErrInvalidInput` fields `version`/`bump`). | AGENTS.md §5 ("no second way"); S52 §4.1, R17–R18 |
| D22 | A rollback moves only `versions/live.json`. Production runs from the project folder, pinned by S51's `deployment.json` spec hash, and never read `live.json` (S51 D19). So a rollback does not change what the scheduler runs until S63 installs the target. The command says so, so the user is not told that production changed when it did not. | S51 D19, R20; S63 §8 (specs/S63-update-flow.md:580-581); 05-architecture.md §8 (fail closed) |

## 4. Contracts

### 4.1 Store layout (all paths relative to FORGE_DIR)
```
versions/index.json                 numbers handed out (VersionIndex)
versions/live.json                  live pointer + change log (LiveVersionPointer); missing = nothing live
versions/v1.3.0/spec.yaml           byte copy of the spec
versions/v1.3.0/report.json         byte copy of the verify report
versions/v1.3.0/forge.lock          byte copy of <project root>/forge.lock (only when it exists)
versions/v1.3.0/prompts/draft.md    byte copy of every file directly in <project root>/prompts/
versions/v1.3.0/diff.json           S52 spec diff from the parent (only when a parent exists)
versions/v1.3.0/meta.json           written last (WorkflowVersionMeta)
```
Write order in `RecordVersion`: copies → checks on the copies → `diff.json` → `index.json` → `meta.json`.

### 4.2 Models (`internal/models/workflow_version.go`, copies `internal/models/project_state.go`)
```go
// CurrentVersionStoreSchemaVersion is the schema_version of index.json, live.json and meta.json.
const CurrentVersionStoreSchemaVersion = 1

// Bumps (D05).
const (
    WorkflowVersionBumpInitial = "initial"
    WorkflowVersionBumpMajor   = "major"
    WorkflowVersionBumpMinor   = "minor"
    WorkflowVersionBumpPatch   = "patch"
)

// Trigger kinds (D06).
const (
    VersionTriggerInitial        = "initial"
    VersionTriggerUserRequest    = "user_request"
    VersionTriggerMonitorAlert   = "monitor_alert"
    VersionTriggerResearchExpiry = "research_expiry"
)

// Live pointer change kinds and rollback causes.
const (
    LiveVersionChangePromote  = "promote"
    LiveVersionChangeRollback = "rollback"
    RollbackCauseUser         = "user"
    RollbackCauseMonitorTrip  = "monitor_trip"
)

// History statuses (R27).
const (
    VersionStatusLive       = "live"
    VersionStatusRetired    = "retired"
    VersionStatusCandidate  = "candidate"
    VersionStatusIncomplete = "incomplete"
)

// WorkflowVersionNumber is a parsed vMAJOR.MINOR.PATCH.
type WorkflowVersionNumber struct {
    Major int
    Minor int
    Patch int
}

// VersionTrigger is what caused a version: a kind and the text that came with it.
type VersionTrigger struct {
    Kind   string `json:"kind"`
    Detail string `json:"detail,omitempty"`
}

// VersionFileRecord is one stored file of a version and its SHA-256.
type VersionFileRecord struct {
    Path   string `json:"path"`   // relative to versions/<version>/, e.g. "prompts/draft.md"
    SHA256 string `json:"sha256"` // 64 lowercase hex
}

// WorkflowVersionMeta is versions/<version>/meta.json, written last.
type WorkflowVersionMeta struct {
    SchemaVersion int                 `json:"schema_version"`
    Version       string              `json:"version"`
    ParentVersion string              `json:"parent_version,omitempty"`
    Bump          string              `json:"bump"`
    Trigger       VersionTrigger      `json:"trigger"`
    SpecHash      string              `json:"spec_hash"`
    LockHash      string              `json:"lock_hash"` // "" when there was no forge.lock
    Verdict       string              `json:"verdict"`
    Files         []VersionFileRecord `json:"files"` // sorted by Path
    ContentHash   string              `json:"content_hash"`
    CreatedAt     time.Time           `json:"created_at"`
}

// VersionIndexEntry is one number handed out.
type VersionIndexEntry struct {
    Version    string    `json:"version"`
    RecordedAt time.Time `json:"recorded_at"`
}

// VersionIndex is versions/index.json.
type VersionIndex struct {
    SchemaVersion int                 `json:"schema_version"`
    Versions      []VersionIndexEntry `json:"versions"` // in the order handed out
}

// LiveVersionChange is one move of the live pointer.
type LiveVersionChange struct {
    At          time.Time `json:"at"`
    Kind        string    `json:"kind"`                   // promote | rollback
    FromVersion string    `json:"from_version,omitempty"` // "" for the first promote
    ToVersion   string    `json:"to_version"`
    Cause       string    `json:"cause,omitempty"`        // rollback only: user | monitor_trip
    Note        string    `json:"note,omitempty"`         // rollback only, untrusted text
}

// LiveVersionPointer is versions/live.json.
type LiveVersionPointer struct {
    SchemaVersion int                 `json:"schema_version"`
    LiveVersion   string              `json:"live_version"`
    UpdatedAt     time.Time           `json:"updated_at"`
    Changes       []LiveVersionChange `json:"changes"`
}

// VersionSourceFile is one file read for a new version (never saved as JSON).
type VersionSourceFile struct {
    Path string // relative to versions/<version>/
    Data []byte
}

// VersionHistoryEntry is one line of forge history.
type VersionHistoryEntry struct {
    Version        string
    Status         string // live | retired | candidate | incomplete
    CreatedAt      time.Time
    Bump           string
    Trigger        VersionTrigger
    ParentVersion  string
    Verdict        string
    ReportLocation string // "" for incomplete versions
    DiffLocation   string // "" when there is no diff.json
}

// VersionHistory is the whole timeline, newest first.
type VersionHistory struct {
    LiveVersion string
    Entries     []VersionHistoryEntry
}

// PromotionEvidence is what the update flow (S63) measured outside the report.
type PromotionEvidence struct {
    RegressionTestsRun    int
    RegressionTestsPassed int
    CanaryRunsRequired    int
    CanaryRunsSucceeded   int
    MonitorTripped        bool
}

// PromotionCandidate is the candidate's stored report plus its evidence.
type PromotionCandidate struct {
    Version  string
    Report   *VerifyReport
    Evidence PromotionEvidence
}

// PromotionReason is one failed promotion rule.
type PromotionReason struct {
    Rule   string // one of the PromotionRule… constants
    NodeID string // set for metric rules
    Metric string // metric name, or the criterion id for criterion_regressed
    Detail string // e.g. "candidate 0.88 < live 0.92"
}

// PromotionDecision is the answer of CanPromote.
type PromotionDecision struct {
    Allowed bool
    Reasons []PromotionReason
}

// Promotion rule ids, in evaluation order (§4.5).
const (
    PromotionRuleCandidateReportMissing   = "candidate_report_missing"
    PromotionRuleCandidateNotVerified     = "candidate_not_verified"
    PromotionRuleMetricMissing            = "metric_missing"
    PromotionRuleMetricNotComparable      = "metric_not_comparable"
    PromotionRuleMetricRegressed          = "metric_regressed"
    PromotionRuleCriterionRegressed       = "criterion_regressed"
    PromotionRuleRegressionEvidenceInvalid = "regression_evidence_invalid"
    PromotionRuleRegressionTestsFailed    = "regression_tests_failed"
    PromotionRuleCanaryNotConfigured      = "canary_not_configured"
    PromotionRuleCanaryMonitorTripped     = "canary_monitor_tripped"
    PromotionRuleCanaryIncomplete         = "canary_incomplete"
)
```

### 4.3 File examples
`versions/v1.3.0/meta.json`:
```json
{
  "schema_version": 1,
  "version": "v1.3.0",
  "parent_version": "v1.2.0",
  "bump": "minor",
  "trigger": { "kind": "monitor_alert", "detail": "voice score drifting" },
  "spec_hash": "3f1c0e8a9b7d6c5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b9c8d7e6f5a4b3c2d1e",
  "lock_hash": "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90",
  "verdict": "pass_with_warnings",
  "files": [
    { "path": "diff.json",        "sha256": "0d4c…(64 hex)" },
    { "path": "forge.lock",       "sha256": "a1b2…(64 hex)" },
    { "path": "prompts/draft.md", "sha256": "77e1…(64 hex)" },
    { "path": "report.json",      "sha256": "c9a0…(64 hex)" },
    { "path": "spec.yaml",        "sha256": "5b2e…(64 hex)" }
  ],
  "content_hash": "e3b0…(64 hex)",
  "created_at": "2026-11-28T09:00:00Z"
}
```
(`…(64 hex)` stands for a full 64-character hash in a real file.)

`versions/index.json`:
```json
{ "schema_version": 1, "versions": [
  { "version": "v1.0.0", "recorded_at": "2026-11-01T09:00:00Z" },
  { "version": "v1.1.0", "recorded_at": "2026-11-10T09:00:00Z" },
  { "version": "v1.2.0", "recorded_at": "2026-11-20T09:00:00Z" },
  { "version": "v1.3.0", "recorded_at": "2026-11-28T09:00:00Z" } ] }
```
`versions/live.json` after promoting v1.3.0 and rolling back:
```json
{ "schema_version": 1, "live_version": "v1.2.0", "updated_at": "2026-11-29T13:05:00Z", "changes": [
  { "at": "2026-11-01T10:00:00Z", "kind": "promote", "to_version": "v1.0.0" },
  { "at": "2026-11-10T10:00:00Z", "kind": "promote", "from_version": "v1.0.0", "to_version": "v1.1.0" },
  { "at": "2026-11-20T10:00:00Z", "kind": "promote", "from_version": "v1.1.0", "to_version": "v1.2.0" },
  { "at": "2026-11-28T10:00:00Z", "kind": "promote", "from_version": "v1.2.0", "to_version": "v1.3.0" },
  { "at": "2026-11-29T13:05:00Z", "kind": "rollback", "from_version": "v1.3.0", "to_version": "v1.2.0",
    "cause": "monitor_trip", "note": "canary success rate 0.60 < 0.95" } ] }
```

### 4.4 Semver helpers (`internal/services/version_service_semver.go`)
```go
// ParseWorkflowVersion reads "v1.2.3" strictly (R01). Errors are ErrInvalidInput field "version".
func ParseWorkflowVersion(text string) (models.WorkflowVersionNumber, error)
// FormatWorkflowVersion writes "v<major>.<minor>.<patch>".
func FormatWorkflowVersion(number models.WorkflowVersionNumber) string
// CompareWorkflowVersions returns -1, 0 or 1 (R02).
func CompareWorkflowVersions(left models.WorkflowVersionNumber, right models.WorkflowVersionNumber) int
// NextWorkflowVersion applies a major, minor or patch bump through S52's NextVersion (R03, D21). Other bumps return ErrInvalidInput field "bump".
func NextWorkflowVersion(highest models.WorkflowVersionNumber, bump string) (models.WorkflowVersionNumber, error)

const maxVersionPartDigits = 6
```

### 4.5 Promotion rule (`internal/services/promotion_rule.go`)
```go
// CanPromote decides whether a candidate may replace the live version (PRD §8.2). Pure: no I/O, no clock.
// live is nil when nothing is live yet; then only the candidate and evidence rules run.
func CanPromote(candidate models.PromotionCandidate, live *models.VerifyReport) models.PromotionDecision

// isPromotionRateMetric reports whether a metric is a rate in [0, 1] that the rule compares:
// schema_valid, rubric_pass, downstream_fit, held_out_rubric_pass, allowlist_ok, step_cap_ok,
// no_repeated_calls, outcome_pass, useful_steps, and every name starting with "consistency_k".
// It is a plain switch plus one strings.HasPrefix check, so there is no package-level list.
func isPromotionRateMetric(metricName string) bool

const promotionRateMetricPrefix = "consistency_k" // consistency_k3, consistency_k5 …
const promotionFractionMetricName = "tests"      // "a/b", 0 <= a <= b, b > 0
```

Rules, evaluated in this order; every failing rule adds one `PromotionReason`:

| # | rule | fails when |
|---|---|---|
| 1 | `candidate_report_missing` | `candidate.Report == nil` (then rules 2–6 are skipped) |
| 2 | `candidate_not_verified` | candidate verdict is not `pass` or `pass_with_warnings` |
| 3–5 | `metric_missing` · `metric_not_comparable` · `metric_regressed` | per node id present in the L1 `Nodes` of both reports (live order sorted by node id), per compared metric present in the live node (sorted by name): live `n/a` or `0/0` → skip; candidate missing, `n/a` or `0/0` → `metric_missing`; either value not parseable in its form (rate: `strconv.ParseFloat`, finite, 0 ≤ x ≤ 1; fraction: two non-negative integers, a ≤ b, b > 0) → `metric_not_comparable`; candidate < live → `metric_regressed` with detail `candidate <c> < live <l>` |
| 6 | `criterion_regressed` | per L4 criterion (live order sorted by id) with live status `pass`: candidate has no criterion with that id, or its status is not `pass` |
| 7 | `regression_evidence_invalid` | `RegressionTestsRun < 0`, `RegressionTestsPassed < 0` or passed > run (then rule 8 is skipped) |
| 8 | `regression_tests_failed` | passed < run |
| 9 | `canary_not_configured` | `CanaryRunsRequired < 1` (then rule 11 is skipped) |
| 10 | `canary_monitor_tripped` | `MonitorTripped` |
| 11 | `canary_incomplete` | `CanaryRunsSucceeded < CanaryRunsRequired` |

When `live` is nil, or a report has no `L1` or `L4` layer, rules 3–6 have nothing to compare and do not fail.
`Allowed` is `len(Reasons) == 0`.

### 4.6 Repository (`internal/repositories/version_repository.go`, copies `internal/repositories/project_repository.go`)
```go
const (
    versionsDirectory       = "versions"
    versionIndexFileName    = "versions/index.json"
    liveVersionFileName     = "versions/live.json"
    versionMetaFileName     = "meta.json"
    versionSpecFileName     = "spec.yaml"
    versionReportFileName   = "report.json"
    versionLockFileName     = "forge.lock"
    versionDiffFileName     = "diff.json"
    versionPromptsDirectory = "prompts"
    projectLockFileName     = "forge.lock" // in the project root
    projectPromptsDirectory = "prompts"    // in the project root
)

// VersionRepository reads the working files a version is made from and keeps the version store.
// Raw store and decode errors are returned unchanged; fs.ErrNotExist marks a missing file.
type VersionRepository interface {
    ReadSpecSource(specPath string) ([]byte, error)          // FORGE_DIR
    ReadReportSource(reportPath string) ([]byte, error)      // FORGE_DIR
    ReadLockSource() (data []byte, found bool, err error)    // project root forge.lock; missing → nil, false, nil
    ReadPromptSources() ([]models.VersionSourceFile, error)  // project root prompts/*, Path "prompts/<name>"; missing folder → empty
    WriteVersionFile(version string, relativePath string, data []byte) error
    ReadVersionFile(version string, relativePath string) ([]byte, error)
    SaveVersionDiff(version string, diff models.SpecDiff) error              // diff.json, two-space indented JSON
    VersionMetaExists(version string) (bool, error)
    FindVersionMeta(version string) (*models.WorkflowVersionMeta, error)     // missing → fs.ErrNotExist
    SaveVersionMeta(meta *models.WorkflowVersionMeta) error                  // versions/<meta.Version>/meta.json
    FindVersionIndex() (*models.VersionIndex, error)                         // missing → &VersionIndex{SchemaVersion: 1}
    SaveVersionIndex(index *models.VersionIndex) error
    FindLivePointer() (*models.LiveVersionPointer, error)                    // missing → nil, nil
    SaveLivePointer(pointer *models.LiveVersionPointer) error
    VersionFilePath(version string, relativePath string) string             // "versions/<version>/<relativePath>"
    StorageLocation(relativePath string) string                             // forge store root + "/" + relativePath
}

// NewVersionRepository keeps versions in the FORGE_DIR store and reads forge.lock and prompts/ from the project store.
func NewVersionRepository(forgeFileStore storage.FileStore, projectFileStore storage.FileStore) VersionRepository

// VersionDecodeError marks a JSON decode failure of index.json, live.json or meta.json.
type VersionDecodeError struct { Path string; Err error } // Error(), Unwrap()
```
JSON is written with `json.MarshalIndent(value, "", "  ")` and decoded with `json.Unmarshal`; the repository checks
nothing else. The service checks `schema_version` (R15) and turns `*VersionDecodeError` into `ErrVersionStoreCorrupt`
with `errors.As`.

### 4.7 Service (`internal/services/version_service.go`, `version_service_guards.go`, `version_service_semver.go`, `version_service_integrity.go`)
```go
// VersionSpecDiffer is the part of S52's SpecDiffService that S56 needs (D16).
type VersionSpecDiffer interface {
    Diff(oldSpec *models.WorkflowSpec, newSpec *models.WorkflowSpec) models.SpecDiff // exactly S52 §4.1
}

// RecordVersionRequest asks for a new immutable version.
type RecordVersionRequest struct {
    SpecPath   string // FORGE_DIR-relative; "" = models.DefaultSpecPath
    ReportPath string // FORGE_DIR-relative, e.g. "reports/verify-2026-11-28T09-00.json"
    Bump       string // initial | major | minor | patch
    Trigger    models.VersionTrigger
}

// PromoteRequest asks to make a recorded version live.
type PromoteRequest struct {
    Version  string
    Evidence models.PromotionEvidence
}

// RollbackRequest asks to move the live pointer back. ToVersion "" = default target (D14).
type RollbackRequest struct {
    ToVersion string
    Cause     string // user | monitor_trip
    Note      string // optional, ≤ 500 characters, no control characters
}

// VersionService keeps the immutable versions and the live pointer.
type VersionService interface {
    RecordVersion(request RecordVersionRequest) (*models.WorkflowVersionMeta, error)
    Promote(request PromoteRequest) (models.PromotionDecision, error)
    CanPromote(candidate models.PromotionCandidate, live *models.VerifyReport) models.PromotionDecision // delegates to CanPromote
    History() (models.VersionHistory, error)
    Rollback(request RollbackRequest) (models.LiveVersionChange, error)
}

func NewVersionService(
    versionRepository repositories.VersionRepository,
    specService SpecService,                      // S05
    reportRepository repositories.ReportRepository, // S21, on the FORGE_DIR store
    specDiffer VersionSpecDiffer,                 // S52 SpecDiffService
    logger *slog.Logger,
    currentTime func() time.Time,
) VersionService

const maxVersionTextLength = 500 // trigger detail and rollback note
```
`version_service_integrity.go` holds `sha256Hex(data []byte) string`, `contentHash(files []models.VersionFileRecord) string`
and `(service *versionService) verifyVersionFiles(meta *models.WorkflowVersionMeta) error` (D15, R25).

### 4.8 Errors (`internal/apperrors/version_errors.go`, copies `internal/apperrors/project_errors.go`)
| error | fields | exit | code | message |
|---|---|---|---|---|
| `ErrVersionNotFound` | Version | 3 | `version_not_found` | `version <v> is not in the version store` |
| `ErrVersionIncomplete` | Version | 3 | `version_incomplete` | `version <v> was never finished (no meta.json); record a new version instead` |
| `ErrNoLiveVersion` | — | 3 | `no_live_version` | `no version is live yet, so there is nothing to roll back` |
| `ErrNoEarlierVersion` | LiveVersion | 3 | `no_earlier_live_version` | `no version older than <v> was ever live; nothing to roll back to` |
| `ErrVersionSourceNotFound` | Path | 3 | `version_source_not_found` | `cannot record a version: <path> does not exist` |
| `ErrVersionAlreadyExists` | Version | 4 | `version_already_exists` | `version <v> already exists and versions are never rewritten` |
| `ErrVersionAlreadyLive` | Version | 4 | `version_already_live` | `version <v> is already live` |
| `ErrVersionNotNewer` | Version, LiveVersion | 4 | `version_not_newer` | `version <v> is not newer than the live version <live>; use forge rollback to go back` |
| `ErrVersionNeverLive` | Version | 5 | `version_never_live` | `version <v> was never live; only versions that passed promotion can be rolled back to` |
| `ErrVersionNotVerified` | Verdict | 5 | `version_not_verified` | `the verify report verdict is <verdict>; only pass or pass_with_warnings can be recorded` |
| `ErrVersionReportMismatch` | SpecHash, ReportSpecHash | 5 | `version_report_mismatch` | `the verify report checked spec <short>, not this spec <short>; run forge verify again` |
| `ErrPromotionRefused` | Version, Rules []string | 6 | `promotion_refused` | `version <v> cannot be promoted: <rule>, <rule>, …` |
| `ErrVersionSourceInvalid` | Path, Err | 2 | `version_source_invalid` | `<path> is not a valid verify report: <cause>` |
| `ErrLoadingVersionSource` | Path, Err | 1 | `version_source_load_failed` | `could not read <path>: <cause>` |
| `ErrSavingVersion` | Version, Err | 1 | `version_save_failed` | `could not save version <v>: <cause>` |
| `ErrLoadingVersionStore` | Err | 1 | `version_store_load_failed` | `could not read the version store: <cause>` |
| `ErrVersionStoreCorrupt` | Path, Reason | 1 | `version_store_corrupt` | `the version store file <path> is damaged: <reason>` |
| `ErrVersionCorrupt` | Version, Path, Reason | 1 | `version_corrupt` | `version <v> is damaged: <path> <reason>; it cannot be made live` |

Each has `NewErr…`, `Error()`, `ExitCode()`, `ErrorCode()`; those with `Err` have `Unwrap()`. `<short>` is the
first 12 hex characters. Bad shapes use the existing `apperrors.NewErrInvalidInput(field, reason)`
(`internal/apperrors/validation_errors.go:12`).

### 4.9 Commands
| command | args | flags | output (stdout) | exit codes |
|---|---|---|---|---|
| `forge history` | none | none | §4.10 timeline, or `No versions recorded yet.` | 0; 1 (store damaged/unreadable); 2 (positional args) |
| `forge rollback` | none | `--to vX.Y.Z` (optional) | `Rolled back: v1.2.0 is live again (was v1.3.0).` | 0; 1 (`ErrVersionCorrupt`, store); 2 (bad `--to`, args); 3 (no live, no earlier, unknown, incomplete); 4 (already live); 5 (never live) |

```go
// internal/cli/history_command.go
func newHistoryCommand(versionService services.VersionService) *cobra.Command
// internal/cli/rollback_command.go
func newRollbackCommand(versionService services.VersionService) *cobra.Command
```
Both check `len(arguments) > 0` first in `RunE` and return `apperrors.NewErrInvalidInput("arguments", "forge <name> takes no arguments")`,
call one service method, print with `fmt.Fprintf(command.OutOrStdout(), …)` and return service errors unchanged.

### 4.10 `forge history` output
```
Live version: v1.2.0

v1.3.0  retired     2026-11-28 09:00 UTC  minor  monitor_alert    pass_with_warnings
        trigger:   voice score drifting
        parent:    v1.2.0
        spec diff: <forge dir>/versions/v1.3.0/diff.json
        report:    <forge dir>/versions/v1.3.0/report.json
v1.2.0  live        2026-11-20 09:00 UTC  patch  research_expiry  pass
        …
v1.0.0  retired     2026-11-01 09:00 UTC  initial initial         pass
        report:    <forge dir>/versions/v1.0.0/report.json
```
One header line (`Live version: <v>` or `Live version: none`), a blank line, then per entry: one summary line
(`%-7s %-11s %s  %-6s %-16s %s` of version, status, `2006-01-02 15:04 UTC`, bump, trigger kind, verdict) and indented
detail lines only for values that are set (`trigger:` detail, `parent:`, `spec diff:`, `report:`). An incomplete
entry prints `v1.4.0  incomplete` and no detail lines.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/workflow_version.go | new | model | §4.2 structs and constants | internal/models/project_state.go |
| 2 | internal/apperrors/version_errors.go | new | errors | §4.8 errors | internal/apperrors/project_errors.go |
| 3 | internal/repositories/version_repository.go | new | repository | §4.6 interface, constructor, `VersionDecodeError` | internal/repositories/project_repository.go |
| 4 | internal/repositories/version_repository_test.go | new | test | T05–T08 | internal/repositories/project_repository_test.go |
| 5 | internal/services/version_service_semver.go (+ `_test.go`) | new | service | §4.4, R01–R03 | internal/services/project_service_guards.go |
| 6 | internal/services/promotion_rule.go (+ `_test.go`) | new | service | §4.5, R16–R19 | internal/services/project_service_guards.go |
| 7 | internal/services/version_service.go, version_service_guards.go, version_service_integrity.go (+ `version_service_test.go`) | new | service | §4.7, R04–R15, R20–R27, R30 | internal/services/project_service.go, project_service_guards.go |
| 8 | internal/cli/history_command.go (+ `_test.go`) | new | command | §4.9–4.10, R28 | internal/cli/status_command.go |
| 9 | internal/cli/rollback_command.go (+ `_test.go`) | new | command | §4.9, R29 | internal/cli/init_command.go |
| 10 | docs/features/002-forge-v1/built/S56-version-store-rollback.md | new | docs | what was built, the store layout, wiring needs for S61 | docs/features/001-project-init/ |

`RecordVersion` happy path, in order (each step its own function of ≤ 40 lines): validate the request → load the
index and live pointer → allocate the number and guard `meta.json` absent → read the sources → write the copies →
check the stored report (R09) → check the stored spec hash (R10) → write `diff.json` (R11) → append to the index →
compute file hashes from the bytes written and save `meta.json` → log info → return the meta.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | Empty store, bump `minor` | `ErrInvalidInput{Field: "bump"}` exit 2, `versions/` untouched |
| E02 | Store has v1.0.0, bump `initial` | `ErrInvalidInput{Field: "bump"}` exit 2 |
| E03 | Highest indexed is `v1.9.4` (incomplete), bump `minor` | records `v1.10.0`; numbers are never reused |
| E04 | Trigger detail of 501 characters, or holding `\n` or `\x1b` | `ErrInvalidInput{Field: "trigger.detail"}` exit 2 |
| E05 | Report path `../reports/x.json` or `/tmp/x.json` | `ErrInvalidInput{Field: "report_path"}` exit 2, nothing read |
| E06 | `spec.yaml` missing | `ErrVersionSourceNotFound{Path: "spec.yaml"}` exit 3, no file written |
| E07 | Report file is not JSON | copies written, then `ErrVersionSourceInvalid` exit 2; index and meta not written; a retry reuses the number |
| E08 | Report verdict `blocked` | `ErrVersionNotVerified{Verdict: "blocked"}` exit 5; index and meta not written |
| E09 | Report `spec_hash` belongs to an older spec | `ErrVersionReportMismatch` exit 5; message shows both 12-hex prefixes |
| E10 | No `forge.lock` in the project root | recorded; `lock_hash` is `""`; no `forge.lock` in the version folder or in `files` |
| E11 | No `prompts/` folder | recorded with no `prompts/…` entries |
| E12 | Writing `meta.json` fails (disk full) | `ErrSavingVersion` exit 1; the version is in the index and `History` shows it `incomplete`; `Promote`/`Rollback` to it → `ErrVersionIncomplete` exit 3 |
| E13 | `index.json` is `{` | `ErrVersionStoreCorrupt{Path: "versions/index.json"}` exit 1 for every service method that reads it |
| E14 | `live.json` has `schema_version: 2` | `ErrVersionStoreCorrupt` exit 1, reason `schema_version 2 is not supported (want 1)` |
| E15 | `forge rollback` with nothing live | `Error: no version is live yet, so there is nothing to roll back` exit 3 |
| E16 | `forge rollback` when only v1.0.0 was ever live | `ErrNoEarlierVersion` exit 3 |
| E17 | Two rollbacks from v1.3.0 (v1.0–v1.3 all promoted) | first → v1.2.0, second → v1.1.0 (no toggling) |
| E18 | `--to v1.02.0`, `--to 1.2.0`, `--to v1.2` | `ErrInvalidInput{Field: "version"}` exit 2, nothing read beyond the request |
| E19 | `--to v1.3.0` where v1.3.0 was recorded but never promoted | `ErrVersionNeverLive` exit 5 |
| E20 | `--to` the live version | `ErrVersionAlreadyLive` exit 4 |
| E21 | Target's `spec.yaml` edited by hand after recording | `ErrVersionCorrupt{Path: "spec.yaml", Reason: "sha256 differs"}` exit 1; `live.json` unchanged |
| E22 | Target's `prompts/draft.md` deleted | `ErrVersionCorrupt{Reason: "is missing"}` exit 1 |
| E23 | Promote v1.2.0 while v1.3.0 is live | `ErrVersionNotNewer` exit 4 |
| E24 | Metric `rubric_pass` live `0.92`, candidate `0.92` | no reason (equal passes) |
| E25 | Metric `tests` live `5/6`, candidate `6/7` | passes (6·6 = 36 ≥ 5·7 = 35) |
| E26 | Metric `rubric_pass` live `0.92`, candidate `n/a` | `metric_missing` |
| E27 | Metric `rubric_pass` live `ninety` | `metric_not_comparable` |
| E28 | Metric `judge_cost_usd` higher in candidate, or `cases` lower | ignored (not a quality metric, D10) |
| E29 | Candidate report lacks node `draft` that live has | not compared (D11) |
| E30 | Evidence canary required 0 | `canary_not_configured`; not allowed |
| E31 | Evidence passed 5, run 3 | `regression_evidence_invalid` only (rule 8 skipped) |
| E32 | `forge history positional` | `ErrInvalidInput{Field: "arguments"}` exit 2 |
| E33 | Trigger detail or rollback note with any text | stored as given, never written to a log line (R30) |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestParseWorkflowVersionAcceptsOnlyStrictSemver | internal/services/version_service_semver_test.go | table: `v0.0.1`, `v1.10.0`, `v999999.0.0` ok; `1.2.3`, `v1.2`, `v1.2.3.4`, `v01.2.3`, `v1.2.3-rc1`, `v1.2.3+b`, ` v1.2.3`, `v-1.2.3`, `v1234567.0.0`, `` → `ErrInvalidInput{Field: "version"}` |
| T02 | R02 | unit | TestCompareWorkflowVersionsOrdersNumerically | internal/services/version_service_semver_test.go | table: v1.10.0 > v1.9.0; v2.0.0 > v1.99.99; equal → 0 |
| T03 | R03 | unit | TestNextWorkflowVersionAppliesEachBump | internal/services/version_service_semver_test.go | table: v1.2.3 + major/minor/patch → v2.0.0/v1.3.0/v1.2.4 (same as S52 `NextVersion`); v999999.0.0 + major → S52's `ErrInvalidInput` returned; `initial`, `none`, `huge` → `ErrInvalidInput{Field: "bump"}` |
| T04 | R16, R19 | unit | TestCanPromoteChecksEvidenceRules | internal/services/promotion_rule_test.go | table over §4.5 rules 7–11 incl. E30, E31; all good evidence + nil live → `Allowed` true, no reasons |
| T05 | R16, R17 | unit | TestCanPromoteComparesQualityMetricsOnly | internal/services/promotion_rule_test.go | table: E24–E29, lower `consistency_k5` → `metric_regressed` with detail `candidate 0.80 < live 0.86`; reasons sorted by node then metric |
| T06 | R16, R18 | unit | TestCanPromoteFlagsCriterionThatStoppedPassing | internal/services/promotion_rule_test.go | SC3 pass → warn and SC4 pass → missing both reported in id order; live warn → candidate fail not reported |
| T07 | R16 | unit | TestCanPromoteRefusesMissingOrUnverifiedReport | internal/services/promotion_rule_test.go | nil report → only `candidate_report_missing` + evidence rules; verdict `blocked` → `candidate_not_verified` |
| T08 | R15 | unit | TestVersionRepositoryRoundTripsIndexLiveAndMeta | internal/repositories/version_repository_test.go | §4.3 examples decode and re-encode equal; missing index → empty index; missing live → nil, nil; bad JSON → `*VersionDecodeError` with path |
| T09 | R07 | unit | TestVersionRepositoryReadsSourcesFromBothStores | internal/repositories/version_repository_test.go | spec/report from forge store, forge.lock and prompts from project store; missing lock → found false; missing prompts dir → empty; `*.tmp` not returned |
| T10 | R07 | unit | TestVersionRepositoryWritesVersionFilesUnderVersionFolder | internal/repositories/version_repository_test.go | `WriteVersionFile("v1.0.0", "prompts/draft.md", …)` lands at `versions/v1.0.0/prompts/draft.md`; `VersionFilePath` matches |
| T11 | R04, R07, R12 | unit | TestRecordFirstVersionStoresV100WithMetaLast | internal/services/version_service_test.go | memory stores with `x_posting_valid.yaml`, passing report, lock, `prompts/draft.md`: v1.0.0 folder holds byte-equal copies; meta has sorted files with correct sha256, content hash per D20, `FixedTime`; index has v1.0.0; a write-recording store wrapper shows `meta.json` written last |
| T12 | R04, R05 | unit | TestRecordVersionRejectsBumpAndTriggerThatDoNotFitTheStore | internal/services/version_service_test.go | table: E01, E02, trigger `initial` on non-empty, unknown bump/trigger → `ErrInvalidInput`; store unchanged |
| T13 | R05 | unit | TestRecordVersionNumbersFromHighestIndexedVersion | internal/services/version_service_test.go | index v1.0.0…v1.9.4 (last incomplete) + minor → v1.10.0 (E03) |
| T14 | R06 | unit | TestRecordVersionRejectsBadPathsAndTriggerText | internal/services/version_service_test.go | table: E04, E05, blank report path, spec path `spec.txt` → field named; nothing read (counting store) |
| T15 | R08 | unit | TestRecordVersionReportsMissingOrUnreadableSources | internal/services/version_service_test.go | table: no spec → `ErrVersionSourceNotFound{Path: "spec.yaml"}`; no report → path of report; failing project store on lock → `ErrLoadingVersionSource` exit 1 |
| T16 | R09 | unit | TestRecordVersionRefusesReportThatDidNotPass | internal/services/version_service_test.go | table: `fail`, `blocked`, `error` → `ErrVersionNotVerified` exit 5; bad JSON → `ErrVersionSourceInvalid` exit 2; index and meta absent afterwards |
| T17 | R10 | unit | TestRecordVersionRefusesReportForAnotherSpec | internal/services/version_service_test.go | report `spec_hash` of `x_posting_v2_linkedin.yaml` → `ErrVersionReportMismatch` exit 5 |
| T18 | R11 | unit | TestRecordVersionSavesDiffFromLiveParent | internal/services/version_service_test.go | live v1.0.0 + record minor → fake differ got v1.0.0 spec and new spec; `diff.json` exists and is listed in meta; parent `v1.0.0`; no live → no diff, parent empty |
| T19 | R13 | unit | TestRecordVersionNeverRewritesACompleteVersion | internal/services/version_service_test.go | `meta.json` of the allocated number pre-seeded → `ErrVersionAlreadyExists` exit 4; all bytes unchanged |
| T20 | R14 | unit | TestRecordVersionWriteFailureLeavesIncompleteVersion | internal/services/version_service_test.go | store failing only on `meta.json` → `ErrSavingVersion` exit 1; `History` shows `incomplete` (E12); failing on a copy → `ErrSavingVersion`, index unchanged |
| T21 | R15 | unit | TestVersionServiceRejectsDamagedStoreFiles | internal/services/version_service_test.go | table: E13, E14, damaged meta → `ErrVersionStoreCorrupt` naming the file; unreadable (`FailingFileStore`) → `ErrLoadingVersionStore` |
| T22 | R20 | unit | TestPromoteMovesLivePointerWhenRuleAllows | internal/services/version_service_test.go | v1.0.0 promote (no live) then v1.1.0 promote: `live.json` live v1.1.0 with two changes, from/to set, `FixedTime` |
| T23 | R21 | unit | TestPromoteRefusedByRuleKeepsLivePointer | internal/services/version_service_test.go | candidate rubric lower → decision returned with reasons and `ErrPromotionRefused` exit 6 listing `metric_regressed`; `live.json` bytes unchanged |
| T24 | R21 | unit | TestPromoteRejectsUnknownIncompleteLiveAndOlderVersions | internal/services/version_service_test.go | table: unknown → 3; incomplete → 3; already live → 4; E23 → 4 |
| T25 | R22, R26 | unit | TestRollbackWithoutTargetGoesToNewestEarlierLiveVersion | internal/services/version_service_test.go | E17 twice; change kind rollback, cause user; no file under `versions/v*/` written (write-recording store) |
| T26 | R22, R24 | unit | TestRollbackWithNothingToGoBackToReturnsNotFound | internal/services/version_service_test.go | E15 → `ErrNoLiveVersion`; E16 → `ErrNoEarlierVersion` |
| T27 | R23 | unit | TestRollbackToTargetChecksTheTarget | internal/services/version_service_test.go | table: E18, E19, E20, unknown → 3, incomplete → 3; roll forward to formerly-live newer version → ok (D14) |
| T28 | R25 | unit | TestRollbackRefusesTamperedVersion | internal/services/version_service_test.go | E21, E22 → `ErrVersionCorrupt` exit 1, `live.json` unchanged; same check refuses a tampered `Promote` |
| T29 | R26 | unit | TestRollbackRejectsUnknownCauseAndBadNote | internal/services/version_service_test.go | cause `cron`, note 501 chars, note with `\r` → `ErrInvalidInput`; cause `monitor_trip` stored |
| T30 | R27 | unit | TestHistoryListsVersionsNewestFirstWithStatus | internal/services/version_service_test.go | live, retired, candidate, incomplete statuses; locations from `StorageLocation`; empty store → no entries, live "" |
| T31 | R30 | unit | TestVersionServiceNeverLogsTriggerDetailOrNote | internal/services/version_service_test.go | `slog` JSON handler on a buffer: info lines carry `version`; buffer has no detail/note text |
| T32 | R28 | command | TestHistoryCommandPrintsTimeline | internal/cli/history_command_test.go | fake `VersionService` (in the test file) with §4.10 entries → exact stdout; empty → `No versions recorded yet.`; service `ErrVersionStoreCorrupt` → exit 1, message once on stderr; positional arg → exit 2 |
| T33 | R29 | command | TestRollbackCommandSwapsPointerAndPrints | internal/cli/rollback_command_test.go | no flag → request `{ToVersion: "", Cause: "user"}`; `--to v1.2.0` passed through; both output lines exact (D22); `ErrVersionNeverLive` → exit 5; positional arg → exit 2 |
| T34 | R04, R20, R22, R28, R29 | e2e (handed to wire-wave-7) | TestHistoryAndRollbackOnRealBinary | tests/e2e/wave_07_e2e_test.go | real binary in `t.TempDir()`: seed a store with two complete promoted versions (files written by the test as §4.3), `forge history` lists both, `forge rollback` exits 0 and `versions/live.json` names v1.0.0, second `forge rollback` exits 3 |

## 8. Out of scope
- Classifying a change into major/minor/patch, impact analysis and the re-verify plan (S52).
- Running shadow, canary and monitors, deciding when to call `Promote` or an automatic `Rollback` with cause
  `monitor_trip` (S63 update flow, S51 canary, S55 monitors). S56 only offers the methods.
- Pinning each production run to the live version's files. S51's runner does not read `versions/live.json`: runs use the
  project folder, pinned by `deployment.json`'s `spec_hash` (S51 D19), and S63's install stage keeps that folder equal
  to the deployed version. A rollback does not recompile the project, touch the deployed crontab/launchd entry or rewrite
  `spec.yaml` (D22). Installing the rolled-back version into production is S63's job; S63 starts every update from the
  live version's stored `spec.yaml`.
- Recording the first version after the first deploy (S69 pipeline or the wiring spec calls `RecordVersion` +
  `Promote`).
- Pruning old versions, locks against two Forge processes writing at once, `--json` output.
- Redacting secrets in trigger details (they come from Forge's own callers; S13 redaction applies to logs, which never
  hold them, R30).
- Wiring (S61, wire-wave-7) must: build `repositories.NewVersionRepository(app.FileStore, app.ProjectFileStore)`,
  `services.NewVersionService(versionRepository, specService, repositories.NewReportRepository(app.FileStore),
  specDiffService, logger, time.Now)`, store it as `App.VersionService`, register
  `newHistoryCommand(app.VersionService)` and `newRollbackCommand(app.VersionService)` in `root_command.go`, and add T34.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Does S52's `SpecDiffService.Diff` take `*models.WorkflowSpec` pointers? | Resolved: yes. S52 §4.1 fixes `Diff(oldSpec, newSpec *models.WorkflowSpec) models.SpecDiff`, and the port matches it exactly. |
| Q02 | May a version be promoted with no canary runs (for example a patch-level config tweak)? | No: required < 1 is `canary_not_configured` (D13). |
| Q03 | Should `forge history` have `--json` and a DTO? | Text only (D18); a later spec that owns `dtos/version_dto.go` can add it. |
| Q04 | Should a node that disappears from the candidate (removed or not re-verified) block promotion? | Not compared (D11); S63's re-verify plan decides what is fresh. |
| Q05 | May `--to` move forward to a newer, formerly-live version? | Yes, if it was live before and its files check out (D14). |
| Q06 | Is the live report "the live version's stored `report.json`" even when that report came from a scoped re-verify? | Yes; metrics missing from it are simply not compared. |

## 10. Verification
```bash
gofmt -l internal/ && go vet ./...
go build ./...
go test ./internal/services/ -run 'Version|Promot|CanPromote'
go test ./internal/repositories/ -run Version
go test ./internal/cli/ -run 'History|Rollback'
make verify
```
T34 runs in `make test-e2e` only after S61 wires the commands; until then it is NOT RUN.

## 11. Research notes
- Strict semver parsing and numeric ordering (`v1.10.0 > v1.9.0`) — `.work/S56/research.md` item 1.
- Promotion as a pure analysis that lists every failure; no failure tolerance; rollback is a pointer change — item 2.
- Atomic whole-file pointer rewrite, `meta.json` written last — item 3.
