# S80 · Data handling disclosure

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 12 · **Depends on:** S05, S23, S38, S51
- **Requirements covered:** REQ-SAFE08
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §14 (00-prd.md:812-814) says the user's data "stays local unless a target requires otherwise, and Forge says so at
design time. LLM nodes declare which fields leave the machine." Today only half of that exists. S23 rule L0-09
(`specs/S23-lint-policy-rules.md:35`, R18) makes every `llm`, `agent`, connector or external-write node declare
`data_egress` hosts. But nobody tells the user. `forge design` and `forge design pick` (S38, `specs/S38-design-variants.md:405`)
show score, cost, approvals, lint and review, and nothing about where data goes. The pick question (S38 §4.7) shows no data
line. Nothing is recorded with the picked variant, so the choice the user made cannot be looked at later. REQ-SAFE08
(02-requirements.md:54) asks for a data-handling summary at the design gate, recorded with the picked variant, with
undeclared egress called out.

S38's service files are not in this spec's Owns cell except the pick helper file, and S38 R24 fixes the commands to one
service call each. So S80 does not edit `design_service.go`. It wraps `services.DesignService` in a decorator (the shape
S65 uses for deploy, `specs/S65-research-staleness.md:252`). The decorator shows the summary inside the pick question,
blocks a pick whose summary has undeclared egress, and records the summary before the pick runs.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN a spec is summarized THE SYSTEM SHALL produce one data flow per node that sends data off the machine, in spec node order. A node sends data when it is an `llm` node, an `agent` node, has `effects: external_write`, or has a non-blank `uses`. The reason is the first that applies, in this order: `it is an llm node`, `it is an agent node`, `it makes an external write`, `it calls a connector` (the order and words of S23 `egressReason`). |
| R02 | THE SYSTEM SHALL give each flow a category: `model_provider` for `llm` and `agent` nodes, `target` for an external write that is not an llm or agent node, `connector` for a node that only calls a connector. |
| R03 | THE SYSTEM SHALL list the fields of a flow as the node's non-blank `in` bindings (the values, such as `research.out.claims`), trimmed, without duplicates, ordered by the input name. IF a node has no bound input THEN its field list SHALL be empty and the text SHALL say `none bound`. |
| R04 | THE SYSTEM SHALL list the hosts of a flow as the node's non-blank `data_egress` entries, trimmed, without duplicates, in spec order. A flow with no host is `declared: false`. |
| R05 | WHEN a node that is not covered by R01 has a non-blank `data_egress` entry THE SYSTEM SHALL still show it as a flow with category `declared` and reason `it declares data_egress`, because data can leave through it. |
| R06 | THE SYSTEM SHALL list the id of every flow with `declared: false` in `undeclared_node_ids` (node order). THE SYSTEM SHALL set `stays_local` true only when the summary has no flow. |
| R07 | THE SYSTEM SHALL build a summary only from node ids, kinds, `model`, `uses`, `effects`, `in` bindings and `data_egress`. It SHALL never read or copy `prompt` or `rules` text. The function SHALL be pure: it SHALL not change the spec and SHALL return the same summary for the same spec. |
| R08 | WHEN `DescribeVariant(letter)` is called THE SYSTEM SHALL load `variants/<x>/variant.json` and `variants/<x>/spec.yaml`, compute the spec hash with `SpecService.SpecHash`, compare it with the record's `spec_hash`, and return a `DataHandlingRecord` (variant, style, spec hash, clock time, summary) without writing any file. |
| R09 | IF the variant record or spec is missing THEN `DescribeVariant` SHALL return S38's `ErrVariantNotFound` (exit 3). IF the hash differs THEN it SHALL return S38's `ErrVariantChanged` (exit 4). IF a load fails otherwise THEN it SHALL return S38's `ErrLoadingVariant` (exit 1). Errors that already carry an exit code SHALL be returned unchanged. |
| R10 | WHEN `RunDesignDisclosed(ctx, count, prompter)` is called with a prompter THE SYSTEM SHALL wrap it so that the S38 pick question (id `design.pick_variant`) reaches the user with one extra phrase ` · data: <short text>` at the end of every option's `Description`. The short text is `stays local`, or `<n> node(s) send data out (<hosts>)`, and when the variant has undeclared nodes it is `UNDECLARED: <node ids>`. The wrapper SHALL copy the question and never change the caller's value. |
| R11 | WHEN the wrapped prompter gets any other question THE SYSTEM SHALL pass it on unchanged. WHEN the prompter is nil THE SYSTEM SHALL pass nil on. A prompter error SHALL be returned unchanged. IF `DescribeVariant` fails for an option THEN the wrapper SHALL return that error and SHALL not ask. |
| R12 | WHEN the user has answered the pick question THE SYSTEM SHALL describe the answered variant, refuse it if it has undeclared nodes (R14), keep the previous record and save the new one (R15 steps 4–5), and only then return the answer. |
| R13 | WHEN `RunDesignDisclosed` returns THE SYSTEM SHALL return the S38 outcome plus one summary per variant in the outcome (letter order), built from the variant specs in the outcome. IF the inner call returned an error THEN the partial summaries SHALL still be returned together with that error, unchanged, and IF the wrapped prompter saved a record during this call and the outcome has no picked letter THEN THE SYSTEM SHALL first restore the previous record as R15 step 7 says. |
| R14 | IF the variant to pick has any undeclared node THEN `PickVariant` and the wrapped prompter SHALL return `ErrDataHandlingUndeclared` (exit 6), naming the variant and the node ids, SHALL write no file and SHALL not call the inner service. This is the fail-closed rule. It is a second line of defence behind L0-09 and S38 D08. |
| R15 | WHEN `PickVariantDisclosed(letter)` is called THE SYSTEM SHALL do these steps in order: (1) IF the letter is not `a`, `b` or `c` THEN return the inner `PickVariant` result unchanged (S38 owns that message); (2) `DescribeVariant`; (3) the undeclared guard (R14); (4) load the previous record with `FindDataHandling` (missing or `ErrDataHandlingFileCorrupt` = no previous record; any other load error SHALL return `ErrLoadingDataHandling` (exit 1) with nothing written and the inner service not called); (5) save the new `data_handling.json` through the repository; (6) call the inner `PickVariant`; (7) IF the inner pick fails THEN restore the previous record (`SaveDataHandling(previous)`, or `DeleteDataHandling()` when there was none) and return the inner error unchanged. IF the save of step 5 fails THEN it SHALL return `ErrSavingDataHandling` (exit 1) and SHALL not call the inner service. IF the restore of step 7 fails THEN it SHALL log a warning and still return the inner error unchanged; the record left then names a spec that is not `spec.yaml`, so R17 rejects it (fail closed). A failed pick SHALL therefore never replace the record of the spec that is really picked (E08, E23). |
| R16 | THE SYSTEM SHALL pass `ProposeVariants` and `DiffVariants` to the inner service unchanged, and `RunDesign` and `PickVariant` through R10 to R15 so that every caller of the decorator (the commands and the S69 pipeline) gets the same disclosure and guard. |
| R17 | WHEN `FindRecordedDataHandling()` is called THE SYSTEM SHALL load `data_handling.json`, load `spec.yaml`, and return the record only when the record's `spec_hash` equals the hash of `spec.yaml`. IF the record is missing THEN it SHALL return `ErrDataHandlingNotRecorded` (exit 3). IF the spec file is missing THEN it SHALL return `ErrDataHandlingNotRecorded` too. IF the hashes differ THEN it SHALL return `ErrDataHandlingStale` (exit 4). IF loading the record fails otherwise THEN it SHALL return `ErrLoadingDataHandling` (exit 1); IF loading or hashing `spec.yaml` fails otherwise THEN it SHALL return the S05 error unchanged (malformed exit 2, load failure exit 1, unhashable exit 2). A record never says that the pick finished; the gate in `state.json` says that. |
| R18 | THE SYSTEM SHALL store `data_handling.json` as two-space-indented JSON through one atomic `FileStore.WriteFile`. Loading SHALL reject unknown fields, trailing data and a `schema_version` other than 1 with `*apperrors.ErrDataHandlingFileCorrupt` (exit 2). A missing file SHALL give an error for which `errors.Is(err, fs.ErrNotExist)` is true. |
| R19 | THE SYSTEM SHALL log with the logger only: variant letter, spec hash, node counts, undeclared counts and error codes. It SHALL never log node ids, hosts, bindings or any spec text. |
| R20 | WHEN a summary is shown in the terminal THE SYSTEM SHALL replace every control character (including newline and escape) in node ids, hosts and bindings with `?`. Spec text is user data and must not be able to rewrite the terminal. |
| R21 | WHEN `forge design` runs through the disclosing constructor THE SYSTEM SHALL print the S38 text unchanged, then a `data handling` block with one section per variant (§4.9), and with `--json` SHALL add a `data_handling` array to the S38 DTO. It SHALL make exactly one service call, `RunDesignDisclosed`, print the partial result before an error, and return the service error unchanged. |
| R22 | WHEN `forge design pick <x>` runs through the disclosing constructor THE SYSTEM SHALL make exactly one service call, `PickVariantDisclosed`, and print the S38 pick line, the line `data handling recorded → .forge/data_handling.json`, and the variant's section. Errors SHALL be returned unchanged. |
| R23 | WHEN `forge design data-handling` runs THE SYSTEM SHALL make exactly one service call, `FindRecordedDataHandling`, and print the recorded variant, a 12 hex spec hash prefix, the record time and the section. With `--json` it SHALL print the DTO. |
| R24 | THE SYSTEM SHALL keep S38's constructors `newDesignCommand`, `newDesignPickCommand` and `newDiffCommand` and their behaviour, so that S38's tests pass unchanged. The disclosing constructors are new and are the only ones S85 registers for `design`. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The summary shows hosts (what the spec declares) and fields (the node's bound inputs). A `data_egress` entry stays a host name. Field-level egress declarations are not added to the spec. | S23 Q02 and D14 (`specs/S23-lint-policy-rules.md:56,327`); S05 `SpecNode.In` (`specs/S05-workflow-spec.md:114`) |
| D02 | Undeclared egress blocks the pick. It does not only warn. Lint (L0-09) already fails such a variant, and S38 D08 makes a failed lint unpickable. S80 adds the same refusal in its own layer, so a stale or skipped lint file cannot let it through. | S23 R18; S38 D08; 05-architecture.md §8.1 (fail closed, unknown is not pass); research URL 3 in `.work/S80/research.md` |
| D03 | A node counts as leaving the machine by the same four reasons, in the same order, as S23 `egressReason`. The helper is re-written in the services package (the lint one is unexported) and a test compares them case by case. | `specs/S23-lint-policy-rules.md:109,283` |
| D04 | The disclosure is a decorator around `DesignService`, not an edit of S38's service files. | GAP-BRIEF rules (D28); S65 decorator shape `specs/S65-research-staleness.md:252`; 08-workflow.md:107 Owns (no `design_service.go`) |
| D05 | The summary is shown inside the pick question, because `RunDesign` asks the question inside S38. Printing it after `forge design` returns would come too late for the interactive pick. | S38 R18 and §4.7 (`specs/S38-design-variants.md:36,374`) |
| D06 | The record is written before the inner pick, so a picked spec never exists without its disclosure, and a failed record write stops the pick cleanly. A failed inner pick restores the previous record (or deletes the new one), because otherwise a failed re-pick (for example `forge design pick b` after the design phase completed with `a`) would overwrite the record of the spec that is really picked. If the restore itself fails, `FindRecordedDataHandling` still rejects the left-over record (stale) because it compares hashes with `spec.yaml`; when S38 saved `spec.yaml` but failed to complete the phase, the record matches `spec.yaml` and correctly describes it, and the gate in `state.json` (not this record) tells whether the pick finished. | S38 D13 (pick order and repair, `specs/S38-design-variants.md:61`); S03 R11 (gate needs a running phase); 05-architecture.md §7 (atomic writes), §8.1 (fail closed) |
| D07 | The record lives at `.forge/data_handling.json`, one file for the picked variant, with schema version 1. | 06-contracts.md §2 file table (refined; the orchestrator lists the file) |
| D08 | The statement "stays local" covers only what the spec says. At design time the compile target is not chosen, and the deploy target in v1 is `local-cron`. The summary names no target. | 06-contracts.md:27,33; PRD §14 |
| D09 | A node with a `data_egress` entry that no rule requires is still shown, as category `declared`. | R05; research URL 1 (disclose every recipient) |
| D10 | Hosts and fields shown to the user have control characters replaced. | 05-architecture.md §8.2 (untrusted text is data); S38 D17 |
| D11 | Variant load errors reuse S38's typed errors. S80 adds only data-handling errors. | S38 §4.8 (`specs/S38-design-variants.md:385`); D16 in decisions.md (typed errors only in apperrors) |
| D12 | Fields are listed, never values. The summary has no run data. | PRD §14; research URL 2 (data minimization: show what is sent, not the data) |

## 4. Contracts

### 4.1 Models: `internal/models/data_handling.go`
```go
// CurrentDataHandlingSchemaVersion is the version of .forge/data_handling.json.
const CurrentDataHandlingSchemaVersion = 1

// Destination categories of one data flow.
const (
    DataDestinationModelProvider = "model_provider"
    DataDestinationTarget        = "target"
    DataDestinationConnector     = "connector"
    DataDestinationDeclared      = "declared"
)

// DataFlow describes one node that sends data off the machine.
type DataFlow struct {
    NodeID   string   `json:"node_id"`
    NodeKind string   `json:"node_kind"`
    Category string   `json:"category"` // one of the DataDestination constants
    Reason   string   `json:"reason"`   // "it is an llm node" | "it is an agent node" | "it makes an external write" | "it calls a connector" | "it declares data_egress"
    Model    string   `json:"model"`    // node.model, may be ""
    Uses     string   `json:"uses"`     // connector id, may be ""
    Fields   []string `json:"fields"`   // in bindings ordered by input name, never nil
    Hosts    []string `json:"hosts"`    // data_egress entries, never nil
    Declared bool     `json:"declared"` // true when Hosts is not empty
}

// DataHandlingSummary is what one spec does with the user's data.
type DataHandlingSummary struct {
    StaysLocal        bool       `json:"stays_local"`
    Flows             []DataFlow `json:"flows"`               // spec node order, never nil
    UndeclaredNodeIDs []string   `json:"undeclared_node_ids"` // never nil
    Hosts             []string   `json:"hosts"`               // every declared host once, sorted, never nil
}

// DataHandlingRecord is .forge/data_handling.json.
type DataHandlingRecord struct {
    SchemaVersion int                 `json:"schema_version"`
    Variant       string              `json:"variant"`
    Style         string              `json:"style"`
    SpecHash      string              `json:"spec_hash"` // S05 SpecHash of the variant spec, 64 hex
    RecordedAt    time.Time           `json:"recorded_at"`
    Summary       DataHandlingSummary `json:"summary"`
}

// VariantDataHandling is the summary of one variant of a design run.
type VariantDataHandling struct {
    Letter  string              `json:"letter"`
    Style   string              `json:"style"`
    Summary DataHandlingSummary `json:"summary"`
}

// DisclosedDesignOutcome is the S38 outcome plus a data-handling summary per variant.
type DisclosedDesignOutcome struct {
    DesignOutcome DesignOutcome         `json:"outcome"`
    DataHandling  []VariantDataHandling `json:"data_handling"` // letter order, never nil
}
```
Example `.forge/data_handling.json`:
```json
{
  "schema_version": 1,
  "variant": "b",
  "style": "balanced",
  "spec_hash": "3f1c0d4e9a1b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f9012a3b4c5d6",
  "recorded_at": "2026-12-09T09:00:00Z",
  "summary": {
    "stays_local": false,
    "flows": [
      {"node_id": "draft", "node_kind": "llm", "category": "model_provider", "reason": "it is an llm node",
       "model": "claude-sonnet-4-5", "uses": "", "fields": ["research.out.claims"],
       "hosts": ["api.anthropic.com"], "declared": true},
      {"node_id": "post", "node_kind": "action", "category": "target", "reason": "it makes an external write",
       "model": "", "uses": "x-api", "fields": ["draft.out.text"], "hosts": ["api.x.com"], "declared": true}
    ],
    "undeclared_node_ids": [],
    "hosts": ["api.anthropic.com", "api.x.com"]
  }
}
```

### 4.2 Errors: `internal/apperrors/data_handling_disclosure_errors.go` (D16 implicit ownership)
| error | fields | exit | code | message |
|---|---|---|---|---|
| `ErrDataHandlingUndeclared` | `Letter`, `NodeIDs []string` | 6 | `data_handling_undeclared` | `variant "c" cannot be picked: node(s) send data off the machine without declaring where (send, notify); add data_egress to the spec` |
| `ErrDataHandlingNotRecorded` | none | 3 | `data_handling_not_recorded` | `no data-handling record for the picked spec; run forge design pick first` |
| `ErrDataHandlingStale` | `RecordedHash`, `SpecHash` | 4 | `data_handling_stale` | `the data-handling record does not match spec.yaml; run forge design pick again` |
| `ErrDataHandlingFileCorrupt` | `Path`, `Reason`, `Err` (Unwrap, may be nil) | 2 | `data_handling_file_corrupt` | `data_handling.json cannot be used: unsupported schema_version 2; run forge design pick again` |
| `ErrLoadingDataHandling` | `Err` (Unwrap) | 1 | `data_handling_load_failed` | `cannot read data_handling.json: <err>` |
| `ErrSavingDataHandling` | `Err` (Unwrap) | 1 | `data_handling_save_failed` | `cannot save data_handling.json: <err>` |

Each has `NewErrXxx(...)`, `Error()`, `ExitCode()`, `ErrorCode()`. The node ids in the message are joined with `, ` and
shown with control characters replaced (R20, the constructor does it).

### 4.3 Repository: `internal/repositories/data_handling_repository.go` (Owns by D31)
```go
const dataHandlingFileName = "data_handling.json"

// DataHandlingRepository loads and saves the data-handling record of the picked variant.
type DataHandlingRepository interface {
    SaveDataHandling(record *models.DataHandlingRecord) error
    FindDataHandling() (*models.DataHandlingRecord, error) // fs.ErrNotExist when missing; *apperrors.ErrDataHandlingFileCorrupt when unusable
    DeleteDataHandling() error                             // FileStore.DeleteFile; a missing file is not an error (S02)
}
func NewDataHandlingRepository(fileStore storage.FileStore) DataHandlingRepository
```
No logging, no decisions. It copies S38's `VariantRepository` JSON helpers (strict decode, trailing-data check).

### 4.4 Services: `internal/services/data_handling_summary*.go`
```go
// DataHandlingSummaryService builds and records data-handling summaries.
type DataHandlingSummaryService interface {
    SummarizeSpec(spec *models.WorkflowSpec) models.DataHandlingSummary                  // pure (R07)
    DescribeVariant(letter string) (models.DataHandlingRecord, error)                    // R08, R09; writes nothing
    SaveRecord(record models.DataHandlingRecord) error                                   // ErrSavingDataHandling
    FindRecorded() (models.DataHandlingRecord, error)                                    // R17
}
type DataHandlingSummaryServiceDependencies struct {
    SpecRepository         repositories.SpecRepository
    SpecService            SpecService
    VariantRepository      repositories.VariantRepository
    DataHandlingRepository repositories.DataHandlingRepository
    Logger                 *slog.Logger
    Clock                  func() time.Time
}
func NewDataHandlingSummaryService(dependencies DataHandlingSummaryServiceDependencies) DataHandlingSummaryService

// DisclosingDesignService is the S38 DesignService plus the data-handling calls.
type DisclosingDesignService interface {
    DesignService
    RunDesignDisclosed(ctx context.Context, count int, prompter Prompter) (models.DisclosedDesignOutcome, error)
    PickVariantDisclosed(letter string) (models.DataHandlingRecord, error)
    FindRecordedDataHandling() (models.DataHandlingRecord, error)
}
type DisclosingDesignServiceDependencies struct {
    Inner        DesignService
    DataHandling DataHandlingSummaryService
    Logger       *slog.Logger
}
func NewDisclosingDesignService(dependencies DisclosingDesignServiceDependencies) DisclosingDesignService
```
Constants: `dataHandlingRecordPath = ".forge/data_handling.json"` (for display), `maximumHostsInShortText = 3`,
`dataSeparatorText = " · data: "`, `controlCharacterReplacement = "?"`. `pickQuestionIdentifier` is S38's constant in the same package.

File split (each function ≤ 40 lines, ≤ 2 levels of `if`):
- `data_handling_summary.go`: `summarizeSpec`, `buildDataFlow`, `leaveReason`, `categoryForNode`, `bindingFields`, `cleanHosts`, `allHosts`.
- `data_handling_summary_service.go`: interface, dependencies, constructor, `DescribeVariant`, `SaveRecord`, `FindRecorded`.
- `data_handling_summary_text.go`: `shortDataText` (R10), `replaceControlCharacters` (R20).
- `data_handling_summary_design_service.go`: `disclosingDesignService` methods (R13 to R16), `guardDeclared`.
- `data_handling_summary_prompter.go`: `disclosingPrompter` (R10 to R12), `describeOptions`. The prompter keeps the previous record it replaced (and whether one existed) so `RunDesignDisclosed` can restore it (R13); `restorePreviousRecord` is shared with `PickVariantDisclosed` (R15 step 7).

Short text rules (R10): no flows → `stays local`. Undeclared nodes → `UNDECLARED: ` + ids joined `, `. Otherwise
`<n> node(s) send data out (<hosts>)` where hosts are the sorted unique hosts, at most `maximumHostsInShortText`, then `, +<k> more`.
`<n> node(s)` is `1 node sends` or `<n> nodes send`: the text is `1 node sends data out (api.x.com)` or `2 nodes send data out (…)`.

### 4.5 DTOs and mappers
```go
// internal/dtos/design_dto.go (new types added; S38 types unchanged)
type DataFlowDTO struct {
    NodeID       string   `json:"node_id"`
    NodeKind     string   `json:"node_kind"`
    Category     string   `json:"category"`
    CategoryText string   `json:"category_text"` // "model provider" | "target" | "target via x-api" | "connector x-api" | "declared"
    Hosts        []string `json:"hosts"`
    Fields       []string `json:"fields"`
    Declared     bool     `json:"declared"`
}
type DataHandlingDTO struct {
    Variant           string        `json:"variant"`
    Style             string        `json:"style"`
    StaysLocal        bool          `json:"stays_local"`
    Headline          string        `json:"headline"`
    Flows             []DataFlowDTO `json:"flows"`
    UndeclaredNodeIDs []string      `json:"undeclared_node_ids"`
    SpecHash          string        `json:"spec_hash,omitempty"`
    RecordedAt        string        `json:"recorded_at,omitempty"` // RFC 3339 UTC
}
type DisclosedDesignResultDTO struct {
    DesignResultDTO
    DataHandling []DataHandlingDTO `json:"data_handling"`
    RecordedPath string            `json:"recorded_path"` // ".forge/data_handling.json" when a variant was picked, else ""
}
type DisclosedPickResultDTO struct {
    PickResultDTO
    DataHandling DataHandlingDTO `json:"data_handling"`
    RecordedPath string          `json:"recorded_path"`
}

// internal/mappers/design_mapper_data_handling.go
func ToDataHandlingDTO(letter string, style string, summary models.DataHandlingSummary) dtos.DataHandlingDTO
func ToDataHandlingRecordDTO(record models.DataHandlingRecord) dtos.DataHandlingDTO // adds SpecHash (full) and RecordedAt
func ToDisclosedDesignResultDTO(outcome models.DisclosedDesignOutcome) dtos.DisclosedDesignResultDTO
func ToDisclosedPickResultDTO(record models.DataHandlingRecord) dtos.DisclosedPickResultDTO
```
Mapper texts: `Headline` is `no data leaves this machine`, or `1 node sends data out` / `<n> nodes send data out`, followed by
` · UNDECLARED: <ids>` when there are undeclared nodes. All strings that come from the spec go through
`replaceControlCharacters` (R20) in the mapper, so the DTO and the JSON output are safe too.

### 4.6 Commands (`internal/cli/design_command_data_handling.go`)
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge design` (disclosing) | none | as S38: `--variants`, `--answers`, `--no-pick`, `--json` | S38 text, then the data handling block | 0, 1, 2, 3, 4, 5, 6, 9, 10 |
| `forge design pick` (disclosing) | exactly 1: `a`, `b`, `c` | `--json` | pick line, record line, section | 0, 1, 2, 3, 4, 5, 6 |
| `forge design data-handling` | none | `--json` | the recorded section | 0, 1, 2, 3, 4 |

```go
func newDisclosedDesignCommand(designService services.DisclosingDesignService) *cobra.Command     // adds newDisclosedDesignPickCommand and newDesignDataHandlingCommand
func newDisclosedDesignPickCommand(designService services.DisclosingDesignService) *cobra.Command
func newDesignDataHandlingCommand(designService services.DisclosingDesignService) *cobra.Command
```
`design_command.go` is refactored only to share its flag setup (`addDesignFlags`, `chooseDesignPrompter`) with the new constructors.
The S38 constructors keep their signatures and their output.

### 4.7 Terminal text
`forge design` prints the S38 lines first, including the `picked:` or `pick one with:` line. The data handling block
comes last:
```
data handling
  a conservative: no data leaves this machine
  b balanced: 2 nodes send data out
    draft (llm, model provider) -> api.anthropic.com · fields: research.out.claims
    post (action, target via x-api) -> api.x.com · fields: draft.out.text
  c autonomous: 1 node sends data out · UNDECLARED: notify
    notify (action, connector mailer) -> UNDECLARED · fields: none bound
```
Node line: `    <id> (<kind>, <category text>) -> <hosts joined by ", " or UNDECLARED> · fields: <fields joined by ", " or none bound>`.
`forge design pick b`:
```
picked variant b → .forge/spec.yaml (gate variant_picked approved)
data handling recorded → .forge/data_handling.json
data handling
  b balanced: 2 nodes send data out
    draft (llm, model provider) -> api.anthropic.com · fields: research.out.claims
    post (action, target via x-api) -> api.x.com · fields: draft.out.text
```
`forge design data-handling`:
```
data handling · variant b (balanced) · spec 3f1c0d4e9a1b · recorded 2026-12-09T09:00:00Z
  b balanced: 2 nodes send data out
    draft (llm, model provider) -> api.anthropic.com · fields: research.out.claims
    post (action, target via x-api) -> api.x.com · fields: draft.out.text
```
Pick question option (S38 §4.7 with R10): `Description` = S38's text + ` · data: 2 nodes send data out (api.anthropic.com, api.x.com)`.

## 5. Changes in build order
Files are inside the Owns cell of 08-workflow.md:107 unless a row says otherwise. `design_service_pick*` is not changed (D04, D05).
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/data_handling.go | new | model | §4.1 | internal/models/project_state.go |
| 2 | internal/apperrors/data_handling_disclosure_errors.go | new | errors | §4.2 (implicit ownership, D16) | internal/apperrors/project_errors.go |
| 3 | internal/repositories/data_handling_repository.go (+ `_test.go`) | new (Owns by D31, Q01) | repository | §4.3 | S38 `variant_repository.go` |
| 4 | internal/services/data_handling_summary.go | new | service | pure summary builder (R01 to R07) | — |
| 5 | internal/services/data_handling_summary_text.go | new | service | short text, control characters | — |
| 6 | internal/services/data_handling_summary_service.go | new | service | `DescribeVariant`, `SaveRecord`, `FindRecorded` | internal/services/project_service.go |
| 7 | internal/services/data_handling_summary_prompter.go | new | service | wrapped prompter | S19 `Prompter` port |
| 8 | internal/services/data_handling_summary_design_service.go | new | service | the decorator | S65 `NewClaimCheckedDeployService` |
| 9 | internal/services/data_handling_summary*_test.go | new | test | T04 to T28 | internal/services/project_service_test.go |
| 10 | internal/dtos/design_dto.go | changed | dto | add §4.5 types | internal/dtos/project_status_dto.go |
| 11 | internal/mappers/design_mapper_data_handling.go (+ `_test.go`) | new | mapper | §4.5 | internal/mappers/project_mapper.go |
| 12 | internal/cli/design_command.go | changed | command | extract `addDesignFlags`, `chooseDesignPrompter` only | itself |
| 13 | internal/cli/design_command_data_handling.go (+ `_test.go`) | new | command | §4.6, §4.7 | internal/cli/init_command.go |
| 14 | docs/features/002-forge-v1/built/S80-data-handling-disclosure.md | new | docs | commands, files, rules | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | spec with only trigger, transform and human nodes | `stays_local: true`, no flows, headline `no data leaves this machine`, short text `stays local` |
| E02 | `llm` node with `in` empty and one host | one flow, fields `[]`, text `fields: none bound` |
| E03 | `llm` node with no `data_egress` | flow `declared: false`, id in `undeclared_node_ids`, text `-> UNDECLARED` |
| E04 | `action` with `uses: x-api` and `effects: external_write` | category `target`, reason `it makes an external write`, text `target via x-api` |
| E05 | `action` with `uses` and `effects: read` | category `connector`, reason `it calls a connector` |
| E06 | `transform` node with `data_egress: [a.example.com]` | flow with category `declared` (R05) |
| E07 | the same host on two nodes | each flow keeps it; summary `hosts` lists it once, sorted |
| E08 | save worked, inner `PickVariant` fails (for example lint failed, exit 6, or the gate cannot be recorded) | the inner error is returned unchanged; the previous `data_handling.json` is restored byte for byte, or the new one deleted when there was none; if that restore fails a warning is logged and `FindRecordedDataHandling` returns `ErrDataHandlingStale` or `ErrDataHandlingNotRecorded` |
| E09 | picked variant has an undeclared node but lint file says passed | `ErrDataHandlingUndeclared` exit 6; no file written; inner not called |
| E10 | `PickVariant("z")` | no file read; the inner service's `ErrInvalidInput` field `variant` (exit 2) is returned |
| E11 | variant spec changed after S38 recorded its hash | `ErrVariantChanged` exit 4 from `DescribeVariant`; nothing written |
| E12 | `variants/b/variant.json` missing | `ErrVariantNotFound` exit 3 |
| E13 | `data_handling.json` has `schema_version` 2, an unknown field, or a trailing `{}` | `ErrDataHandlingFileCorrupt` exit 2 with the path and reason |
| E14 | the record write fails (failing store) | `ErrSavingDataHandling` exit 1; inner not called; no pick |
| E15 | node id contains `\u001b[31m` or a newline | terminal text and DTO show `?` for each control character; the saved JSON keeps the original value |
| E16 | `RunDesign` with nil prompter (`--no-pick`) | nothing asked; summaries still returned and printed |
| E17 | prompter error `ErrPromptInputClosed` (exit 10) | returned unchanged; partial summaries printed; no record written |
| E18 | the answer is `c`, which has undeclared nodes | the wrapper returns `ErrDataHandlingUndeclared`; S38 treats it as a prompter error (outcome returned, phase stays running) |
| E19 | `forge design data-handling` before any pick | `ErrDataHandlingNotRecorded` exit 3 |
| E20 | `spec.yaml` changed by `forge update` after the pick | `ErrDataHandlingStale` exit 4 |
| E21 | question id is not `design.pick_variant` | question passed on unchanged |
| E22 | the same `in` binding is bound by two inputs | listed once |
| E23 | `a` picked and recorded, design complete; then `forge design pick b` fails in S38 (phase not running) | record of `a` is back in place; `forge design data-handling` still shows `a` |
| E24 | previous `data_handling.json` cannot be read (I/O error) before a pick | `ErrLoadingDataHandling` exit 1; nothing written; inner not called |
| E25 | `spec.yaml` malformed when `forge design data-handling` runs | S05 `ErrSpecMalformed` unchanged, exit 2 |

## 7. Test plan (TDD order)
Repository tests run on `storage.NewMemoryFileStore()`. Services use real S05 and S38 repositories on one memory store, a
real `SpecService`, `testutil.FixedClock()`, a discard logger, and fakes in the test file (`fakeInnerDesignService`,
`fakePrompter`). Table-driven where there are 3 or more cases. No mocking library.
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R18 | unit | TestDataHandlingRepositorySaveThenFindReturnsEqualRecord | internal/repositories/data_handling_repository_test.go | round trip, two-space indent |
| T02 | R18 | unit | TestDataHandlingRepositoryRejectsUnknownFieldsTrailingDataAndOtherVersions | internal/repositories/data_handling_repository_test.go | E13 table, exit 2 |
| T03 | R18, R15 | unit | TestDataHandlingRepositoryMissingFileIsNotExistAndDeleteRemovesIt | internal/repositories/data_handling_repository_test.go | `fs.ErrNotExist`; `DeleteDataHandling` removes the file and is a no-op when it is missing |
| T04 | R01, R02 | unit | TestSummarizeSpecFindsEveryNodeThatLeavesTheMachineWithTheRightCategory | internal/services/data_handling_summary_test.go | table: llm, agent, external write, connector, human and transform nodes (E01, E04, E05) |
| T05 | R01 | unit | TestSummarizeSpecUsesTheSameReasonsAsTheL0DataEgressRule | internal/services/data_handling_summary_test.go | each S23 E35 case gives the same reason text as `lintrules` (D03) |
| T06 | R03 | unit | TestSummarizeSpecListsBoundInputsOrderedByInputName | internal/services/data_handling_summary_test.go | fields order, no duplicates, blank skipped (E02, E22) |
| T07 | R04, R06 | unit | TestSummarizeSpecCleansHostsAndListsUndeclaredNodes | internal/services/data_handling_summary_test.go | trim, dedupe, undeclared ids (E03, E07) |
| T08 | R05 | unit | TestSummarizeSpecShowsADeclaredHostOnANodeNoRuleRequires | internal/services/data_handling_summary_test.go | E06 |
| T09 | R06 | unit | TestSummarizeSpecOfALocalSpecStaysLocal | internal/services/data_handling_summary_test.go | E01: `stays_local`, empty non-nil slices |
| T10 | R07 | unit | TestSummarizeSpecIsPureAndNeverCopiesPromptText | internal/services/data_handling_summary_test.go | input spec equal after call; marshalled summary holds no prompt text; two calls equal |
| T11 | R08 | unit | TestDescribeVariantBuildsARecordWithoutWritingAFile | internal/services/data_handling_summary_service_test.go | hash, style, clock time; store has no `data_handling.json` |
| T12 | R09 | unit | TestDescribeVariantReturnsTheVariantErrors | internal/services/data_handling_summary_service_test.go | E11 exit 4, E12 exit 3, load failure exit 1 |
| T13 | R17 | unit | TestFindRecordedReturnsTheRecordForTheCurrentSpec | internal/services/data_handling_summary_service_test.go | matching hash |
| T14 | R17 | unit | TestFindRecordedRejectsMissingStaleAndCorruptRecords | internal/services/data_handling_summary_service_test.go | E19 exit 3, E20 exit 4, E13 exit 2, missing `spec.yaml` exit 3, record load failure exit 1, E25 exit 2 |
| T15 | R10, R11 | unit | TestRunDesignDisclosedAddsDataTextToPickOptionsWithoutChangingTheCallersQuestion | internal/services/data_handling_summary_design_service_test.go | exact option text; original question unchanged |
| T16 | R11 | unit | TestRunDesignDisclosedPassesOtherQuestionsAndANilPrompterThrough | internal/services/data_handling_summary_design_service_test.go | E16, E21; prompter error unchanged (E17) |
| T17 | R11 | unit | TestRunDesignDisclosedDoesNotAskWhenAnOptionCannotBeDescribed | internal/services/data_handling_summary_design_service_test.go | fake prompter never called |
| T18 | R12 | unit | TestRunDesignDisclosedRecordsTheAnsweredVariantBeforeReturningTheAnswer | internal/services/data_handling_summary_design_service_test.go | file exists when the prompter returns to the inner fake |
| T19 | R12, R14 | unit | TestRunDesignDisclosedRefusesAnAnswerWithUndeclaredNodes | internal/services/data_handling_summary_design_service_test.go | E18 exit 6, no file |
| T20 | R13 | unit | TestRunDesignDisclosedReturnsSummariesInLetterOrderEvenWhenTheInnerCallFails | internal/services/data_handling_summary_design_service_test.go | partial result plus unchanged error; when the wrapper saved a record and the inner pick then failed, the previous record is restored (or the new one deleted) |
| T21 | R14, R15 | unit | TestPickVariantWithUndeclaredNodesReturnsDataHandlingUndeclaredAndWritesNothing | internal/services/data_handling_summary_design_service_test.go | E09: exit 6, inner not called, no file |
| T22 | R15 | unit | TestPickVariantRecordsThenCallsTheInnerPickInThatOrder | internal/services/data_handling_summary_design_service_test.go | fake inner sees the file already written |
| T23 | R15 | unit | TestPickVariantWhenTheInnerPickFailsRestoresThePreviousRecordAndReturnsTheInnerError | internal/services/data_handling_summary_design_service_test.go | E08, E23: previous record bytes back; no previous → file deleted; restore failure (failing store on the second write) → warning logged, inner error unchanged; E24 load failure exit 1, inner not called |
| T24 | R15 | unit | TestPickVariantWhenTheRecordCannotBeSavedReturnsSavingErrorAndSkipsThePick | internal/services/data_handling_summary_design_service_test.go | E14 with `testutil` failing store, exit 1 |
| T25 | R15 | unit | TestPickVariantWithABadLetterIsLeftToTheInnerService | internal/services/data_handling_summary_design_service_test.go | E10: no file access, inner error returned |
| T26 | R16 | unit | TestDisclosingServiceForwardsProposeAndDiffUnchanged | internal/services/data_handling_summary_design_service_test.go | arguments and results equal |
| T27 | R19 | unit | TestDisclosingServiceLogsOnlyLettersHashesAndCounts | internal/services/data_handling_summary_design_service_test.go | log buffer holds no node id, host or binding |
| T28 | R20 | unit | TestShownTextReplacesControlCharacters | internal/services/data_handling_summary_text_test.go | E15: escape and newline become `?` |
| T29 | R20 | unit | TestToDataHandlingDTOReplacesControlCharactersAndBuildsTheHeadline | internal/mappers/design_mapper_data_handling_test.go | E15; headline texts for 0, 1, 2 nodes and undeclared |
| T30 | R21 | unit | TestToDisclosedDesignResultDTOKeepsTheS38FieldsAndAddsDataHandling | internal/mappers/design_mapper_data_handling_test.go | embedded S38 JSON unchanged; `recorded_path` only when picked |
| T31 | R22, R23 | unit | TestToDisclosedPickResultDTOAndRecordDTOCarryHashAndTime | internal/mappers/design_mapper_data_handling_test.go | fields and RFC 3339 time |
| T32 | R21 | command | TestDisclosedDesignCommandPrintsTheDataHandlingBlockAfterTheS38Text | internal/cli/design_command_data_handling_test.go | exact §4.7 text; one `RunDesignDisclosed` call |
| T33 | R21 | command | TestDisclosedDesignCommandJsonAddsDataHandlingAndPrintsPartialResultOnError | internal/cli/design_command_data_handling_test.go | `--json`; error exit code kept |
| T34 | R22 | command | TestDisclosedDesignPickPrintsTheRecordLineAndTheSection | internal/cli/design_command_data_handling_test.go | exact text; exit 6 for undeclared |
| T35 | R23 | command | TestDesignDataHandlingCommandPrintsTheRecordedSection | internal/cli/design_command_data_handling_test.go | text and `--json`; exits 3 and 4 |
| T36 | R24 | command | TestS38DesignConstructorsStillBehaveAsBefore | internal/cli/design_command_data_handling_test.go | the S38 constructors with a plain fake print no data handling block; S38's own tests stay green |
| T37 | R10, R12, R21 | e2e (handed to wire-wave-12) | TestDesignShowsDataHandlingAndRecordsThePickedVariant | tests/e2e/wave_12_e2e_test.go | S45's scripted core and judge setup; `forge design --answers` picks `b`; stdout has a `data handling` block; `.forge/data_handling.json` exists and its `spec_hash` equals the hash of `.forge/spec.yaml` |
| T38 | R23, R17 | e2e (handed to wire-wave-12) | TestDesignDataHandlingCommandShowsTheRecordAndDetectsAChangedSpec | tests/e2e/wave_12_e2e_test.go | after T37, `forge design data-handling` exit 0; edit `spec.yaml`; exit 4 |
| T39 | R14, R22 | e2e (handed to wire-wave-12) | TestDesignPickRefusesAVariantWhoseLlmNodeDeclaresNoEgress | tests/e2e/wave_12_e2e_test.go | script makes variant `c` an llm node without `data_egress`; `forge design pick c` exit 6 and no `data_handling.json` |

Coverage check by requirement: R01 T04 T05 · R02 T04 · R03 T06 · R04 T07 · R05 T08 · R06 T07 T09 · R07 T10 · R08 T11 · R09 T12 · R10 T15 T37 · R11 T15 T16 T17 · R12 T18 T19 T37 · R13 T20 · R14 T19 T21 T39 · R15 T03 T21 T22 T23 T24 T25 · R16 T26 · R17 T13 T14 T38 · R18 T01 T02 T03 · R19 T27 · R20 T28 T29 · R21 T30 T32 T33 · R22 T31 T34 · R23 T31 T35 T38 · R24 T36.

## 8. Out of scope
- Registering anything (wire-wave-12, S85). S85 must:
  - build `repositories.NewDataHandlingRepository(forgeFileStore)`;
  - build `services.NewDataHandlingSummaryService(...)` with the S05 spec repository and service, the S38 variant repository, that repository, the logger and `time.Now`;
  - build `services.NewDisclosingDesignService(services.DisclosingDesignServiceDependencies{Inner: designService, DataHandling: dataHandlingSummaryService, Logger: logger})`;
  - register `newDisclosedDesignCommand(disclosingDesignService)` **instead of** `newDesignCommand(designService)` (both would claim `design`);
  - pass `disclosingDesignService` (it is also a `DesignService`) to `newDiffCommand` and to the S69 pipeline, so `forge new` gets the same disclosure and guard;
  - add the e2e rows T37 to T39 to `tests/e2e/wave_12_e2e_test.go` and list `.forge/data_handling.json` in the file table of 06-contracts.md §2.
  This decorator has no order relation with the deploy decorators (S65, S77, S81), because it wraps `DesignService`, not `DeployService`.
- Declaring individual fields in `data_egress`, or changing L0-09 (S23 owns it).
- Redaction or tokenization of fields at run time (research URL 2). This spec only discloses.
- Naming the compile or deploy target in the summary (D08), and judging whether a host is trustworthy.
- Showing the summary in the HTML report (S50) and in `forge update` (S63).
- Changing `design_service.go`, `design_service_pick.go` or any S38 test.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | The record needs a repository, but 08-workflow.md:107 listed no `internal/repositories/` file for S80. May S80 add `data_handling_repository.go` and its test? | Resolved: yes, decisions.md D31 added `int/repositories/data_handling_repository*` to the S80 Owns cell. |
| Q02 | Should undeclared egress block the pick or only warn? | Block (D02). Lint L0-09 and S38 D08 already block it, so this adds no new product behaviour. |
| Q03 | Should `data_egress` hold field names too? | No (D01, S23 Q02). Fields come from the node's bound inputs. A node whose prompt text uses data without a binding is not detected. |
| Q04 | Should the summary name the deploy or compile target and say whether it keeps data local? | No (D08). The target is not chosen at design time. The summary says only what the spec declares. |
| Q05 | Is a short `data:` phrase in the pick question acceptable, or should the question show the full block? | The short phrase (R10). The full block follows right after the table, and `forge design data-handling` shows it again. |
| Q06 | Should S63 `forge update` show a changed summary when the spec changes? | Out of scope (§8). `forge design data-handling` reports `stale` (exit 4) after a spec change. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/models/... ./internal/apperrors/... ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/dtos/... ./internal/cli/...
make verify
# real-binary rows T37 to T39 run in wire-wave-12:
make test-e2e
```
No TypeScript or Python is touched, so `make test-sidecars` and `make test-runtime` are not needed.

## 11. Research notes
- Disclose every recipient of data, and show unknown ones as such (EDPB LLM guidance): D09, R05, undeclared marking. `.work/S80/research.md` 1.
- Show exactly which inputs go to the model, as data minimization needs (OWASP LLM02, Android guidance): R03, D12. `.work/S80/research.md` 2.
- Stop before data leaves, not after (OWASP LLM02:2026): R14 fail-closed guard before the pick. `.work/S80/research.md` 3.
