# S04 · Intent contract

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 1 · **Depends on:** S02
- **Requirements covered:** REQ-F01, REQ-SAFE07
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge has no Intent Contract today. The only stored model is `ProjectState` (`internal/models/project_state.go:27-34`),
the only repository writes `state.json` as JSON (`internal/repositories/project_repository.go:15,36-57`), and there is no
`internal/assets/` package and no YAML codec yet (06-context.md "Build and checks": `go.mod:5` Cobra only; yaml.v3 arrives
with S02, decisions.md D01). Every later phase reads `intent.yaml` (06-contracts.md §2), intake (S29) must end in a valid
contract whose every success criterion is testable (PRD §7.1, REQ-F01), and autonomy must follow PRD §14 (L3 is not allowed
for irreversible financial actions, REQ-SAFE07). This spec adds the model, the YAML repository, the published JSON Schema,
the semantic validation, the canonical content hash that S29 signs, and `forge intent show|validate`.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the repository loads an `intent.yaml` written in the PRD §7.1 form (one-key `inputs`/`outputs` entries, flow mappings, `check: judge(<rubric>)`) THE SYSTEM SHALL return an `IntentContract` whose fields hold exactly the values of the file, with the judge shorthand split into `Check: "judge"` and `Rubric: "<rubric>"` (§4.2). |
| R02 | WHEN `SaveIntent` saves a contract THE SYSTEM SHALL write `intent.yaml` with one atomic `FileStore.WriteFile` call in the §4.2 written form (two-space indent, one-key sources, long-form checks), and loading that file SHALL return a contract equal to the one saved. |
| R03 | IF `intent.yaml` does not exist THEN `GetIntent`, `DescribeIntent` and `ValidateIntent` SHALL return `ErrIntentNotFound` (exit 3) naming the file location, and SHALL not create any file. |
| R04 | IF checking for or reading `intent.yaml` fails in storage THEN THE SYSTEM SHALL log the failure at error level and return `ErrLoadingIntent` (exit 1) that keeps the cause (`errors.Is` finds it). |
| R05 | IF the file is empty or only comments, is not YAML, has an unknown or duplicate key, has a value of the wrong type, holds more than one YAML document, has an `inputs`/`outputs` entry that is not a one-key mapping whose value is text or a mapping, or gives two different rubrics for one criterion THEN THE SYSTEM SHALL return `ErrIntentMalformed` (exit 2) whose message names the file and the decoder's reason (with the YAML line when the decoder gives one). |
| R06 | IF `FileStore.WriteFile` fails during `SaveIntent` THEN THE SYSTEM SHALL return that storage error unchanged and leave the previous file bytes as they were. |
| R07 | WHEN `ValidateIntent` runs on a contract THE SYSTEM SHALL check every rule of §4.4, return every problem found (not only the first) in the §4.4 order with its `Path` and `Message`, and return no problems and no error for the PRD §7.1 job-search fixture. |
| R08 | IF `ValidateIntent` finds one or more problems THEN THE SYSTEM SHALL return the problems together with `ErrIntentInvalid` (exit 2) carrying the problem count. |
| R09 | IF `schema_version` is not 1, `goal` is blank, or `owner_timezone` is blank, `Local`, contains `${`, or is not a time zone `time.LoadLocation` knows THEN THE SYSTEM SHALL report the §4.4 problem for that path. |
| R10 | IF `trigger.type` is not `schedule`, `webhook`, `poll` or `manual`, or the `every`/`cron` fields do not match the type (§4.4 rows V05–V07) THEN THE SYSTEM SHALL report the matching problem. |
| R11 | IF an `inputs` or `outputs` entry has a name outside `^[a-z][a-z0-9_]*$`, repeats a name earlier in the same list, or has neither or both of a text value and settings THEN THE SYSTEM SHALL report the matching problem. |
| R12 | IF `autonomy` is not one of `L0`, `L1`, `L2`, `L3`, or `canary_runs` is negative, or `autonomy` is `L2` and `canary_runs` is less than 1 THEN THE SYSTEM SHALL report the matching problem. |
| R13 | IF `autonomy` is `L3` and any `irreversible_actions` entry has `financial: true`, or `autonomy` is `L3` and no assumption with slot `irreversible_actions` and `assumed: false` exists THEN THE SYSTEM SHALL report the matching problem at path `autonomy`. |
| R14 | IF a `constraints` entry or an `irreversible_actions[i].action` is blank THEN THE SYSTEM SHALL report the matching problem. |
| R15 | IF there is no success criterion, or a criterion's id does not match `^SC[1-9][0-9]*$` or repeats an earlier id, or its text is blank, or its check is not `deterministic`, `judge` or `simulated-clock`, or a `judge` check has a blank rubric, or a non-judge check has a rubric, or a rubric is absolute or contains `..` THEN THE SYSTEM SHALL report the matching problem. |
| R16 | IF `budget.llm_usd_per_month` is not a finite number greater than 0, or `failure_policy.notify` is blank, or `failure_policy.on` is empty or has an entry outside `^[a-z0-9_]+$` THEN THE SYSTEM SHALL report the matching problem. |
| R17 | IF an assumption's slot is outside `^[a-z][a-z0-9_]*$` or repeats an earlier slot THEN THE SYSTEM SHALL report the matching problem. |
| R18 | WHILE the contract has a `signature` THE SYSTEM SHALL report a problem when `signed_by` is blank, `signed_at` is zero, `content_hash` is not 64 lowercase hex characters, or `content_hash` differs from `IntentHash` of the contract. |
| R19 | WHEN `IntentHash` hashes a contract THE SYSTEM SHALL return the 64-character lowercase hex SHA-256 of the Forge canonical JSON of the contract with `Signature` removed (§4.3); the result SHALL be the same for any YAML key order, comments, flow or block style and short or long check form, and SHALL change when any field value outside `signature` changes. |
| R20 | IF the contract cannot be encoded as canonical JSON (for example a `.nan` inside source settings) THEN `IntentHash` and `DescribeIntent` SHALL return `ErrIntentUnhashable` (exit 2) and `ValidateIntent` SHALL report it as the problem at path `(intent)`. |
| R21 | THE SYSTEM SHALL embed `internal/assets/schemas/intent.schema.json` as `assets.IntentSchemaJSON`: valid JSON Schema 2020-12 with `$id` `urn:forge:schema:intent:1`, `additionalProperties: false` on every object, and property names, required fields and enums equal to §4.1 and §4.4. |
| R22 | WHEN the user runs `forge intent show` THE SYSTEM SHALL print the §4.6 text block for the saved contract to stdout and exit 0, without validating it. |
| R23 | WHEN the user runs `forge intent show --json` THE SYSTEM SHALL print only the indented JSON of `dtos.IntentDTO` to stdout (lists are `[]`, never `null`) and exit 0. |
| R24 | WHEN the user runs `forge intent validate` on a valid contract THE SYSTEM SHALL print `Intent contract is valid (content hash <hash>).` and exit 0; IF it has problems THEN THE SYSTEM SHALL print one `<path>: <message>` line per problem to stdout, and exit 2 with `Error: <ErrIntentInvalid message>` on stderr. |
| R25 | IF `forge intent show` or `forge intent validate` gets a positional argument THEN THE SYSTEM SHALL exit 2 with `ErrInvalidInput` field `arguments`; IF the service returns a typed error THEN the command SHALL return it unchanged so `Execute` prints it once with its exit code. |
| R26 | WHEN a command prints text that came from `intent.yaml` THE SYSTEM SHALL replace every control character (Unicode category Cc, including ESC and newline inside a value) with `?`. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | `intent.yaml` is YAML read and written only in `internal/repositories` with `gopkg.in/yaml.v3`; models carry `yaml` and `json` tags. | decisions.md D01; 05-architecture.md §7 |
| D02 | Decoding is strict through S02's shared codec: `decodeYAMLStrict` (known fields only, exactly one document → `ErrMultipleYAMLDocuments`, empty or comment-only input → `ErrEmptyYAMLDocument`, duplicate keys and alias bombs rejected) and `encodeYAML` (2-space indent) for writing. The repository wraps every codec error in `IntentDecodeError`. No second yaml.v3 decoder is written here. | S02 §4.5, R12–R14; .work/S05/research.md R5 (yaml.v3 behaviour) |
| D03 | The repository accepts the PRD §7.1 short forms (one-key `inputs`/`outputs` entries; `check: judge(<rubric>)`) so the PRD example round-trips, and always writes checks in long form (`check: judge` + `rubric:`). One written form keeps diffs stable. | PRD §7.1; SPEC-NOTES S04 ("§7.1 job-search example round-trips") |
| D04 | A missing file is exit 3, a storage failure exit 1, a malformed file exit 2, an invalid contract exit 2. | 06-contracts.md §3 (codes 1, 2, 3); `internal/apperrors/project_errors.go:22-73` |
| D05 | The repository marks decode failures with its own `repositories.IntentDecodeError` (raw cause kept, no logging, no apperrors import); the service turns it into `ErrIntentMalformed` with `errors.As`. Only the repository knows whether a failure came from storage or from decoding. | `internal/repositories/project_repository.go:44-57` (repositories return raw errors); .claude/rules/go-layers.md; Q07 |
| D06 | `ValidateIntent` returns `([]models.ValidationProblem, error)`; with problems the error is `ErrIntentInvalid`, so the command calls one service method and still exits 2. | 06-contracts.md §5 S04 (signature); .claude/rules/go-layers.md (`cli` calls one service method) |
| D07 | Content hash = SHA-256 of Forge canonical JSON (marshal → decode into `any` → encode with `SetEscapeHTML(false)` → strip trailing newline), 64 lowercase hex, no prefix, `Signature` excluded. Same recipe as S05's `SpecHash`. | 06-contracts.md §5 S04 (`sha256 of canonical intent without Signature`); .work/S05/research.md R1, R2; `.work/S05/cases.md` Q10 |
| D08 | `owner_timezone` must load with `time.LoadLocation` and must not be `""` or `Local` (those hide the owner's zone). | .work/S04/research.md R1 |
| D09 | L2 needs `canary_runs ≥ 1` (the "first N runs"). | PRD §14 "L2 approve the first N runs"; SPEC-NOTES S04 |
| D10 | L3 is refused when an irreversible action is marked `financial: true`, and also when the user never answered the `irreversible_actions` slot (no assumption with that slot and `assumed: false`): unknown is not pass. | PRD §14 (L3 "Not allowed for irreversible financial actions in v1"); 05-architecture.md §8.1; S25 §4.3 slot id `irreversible_actions`; .work/S04/research.md R3; Q03 |
| D11 | The contract gains `irreversible_actions: [{action, financial}]` (refines 06-contracts §5 S04) so the L3 rule has data to check. | PRD §8 phase 0 ("irreversible actions"), §14 |
| D12 | The regulated-domain autonomy cap (§14 "require L1") is S24's `CheckIntentAutonomy` (exit 8), not a validation rule here; `regulated_domain` and `recipe_id` values are not checked by S04. | S24-use-policy-classifier.md R (CheckIntentAutonomy, `ErrRegulatedAutonomyTooHigh`); 08-workflow.md row S14; Q06 |
| D13 | S04 checks schedule text only for shape (`every` not blank; `cron` has 5 space-separated fields). Full parsing belongs to S10 (same wave, so S04 cannot depend on it). | S25 §4.4 note; 08-workflow.md row S10 (wave 1); Q04 |
| D14 | `success_criteria` ids are `SC1…` and unique; `judge` needs a rubric; a rubric is a relative path without `..` (it is later opened by judges, PRD §10.5). | 06-contracts.md §8; PRD §7.1 ("either a deterministic check or a judge rubric"); 05-architecture.md §8.2 |
| D15 | The published JSON Schema is for editors and tools; the Go rules in §4.4 are the source of truth; a test keeps names, required fields and enums in step. | .work/S04/research.md R2; .work/S05/research.md R3, R4 |
| D16 | Commands are constructors that take `services.IntentService`; `forge intent` is a parent with `show` and `validate`; wiring registers it (S11). | decisions.md D05; 05-architecture.md §3.4 |
| D17 | Printed text replaces control characters with `?`, in both text and `--json` output. | 05-architecture.md §8.2 (untrusted text is data); S03-phase-state-machine.md E20 (same rule for `status`) |
| D18 | Budget is required and > 0; failure policy needs `notify` and at least one `on` event (a failure that notifies nobody is silent). | PRD §7.1 example; PRD §11 ("LLM cost against budget", "auth expiry"); 05-architecture.md §8.1; Q01, Q02 |

## 4. Contracts
The only place in this spec where signatures, formats and exit codes are defined. It refines 06-contracts.md §5 S04.

### 4.1 Models
```go
// internal/models/validation_problem.go
// ValidationProblem is one rule a stored artifact breaks. Path is like "success_criteria[2].rubric".
type ValidationProblem struct {
    Path    string `json:"path" yaml:"path"`
    Message string `json:"message" yaml:"message"`
}

// internal/models/intent_contract.go
const CurrentIntentSchemaVersion = 1

type AutonomyLevel string
const (
    AutonomyDraftOnly        AutonomyLevel = "L0" // outputs go to a review folder
    AutonomyApproveEach      AutonomyLevel = "L1" // approve every external effect
    AutonomyApproveFirstRuns AutonomyLevel = "L2" // approve the first canary_runs runs, then auto
    AutonomyAutomatic        AutonomyLevel = "L3" // fully automatic with monitors and a kill switch
)
const (
    IntentTriggerSchedule = "schedule"
    IntentTriggerWebhook  = "webhook"
    IntentTriggerPoll     = "poll"
    IntentTriggerManual   = "manual"
)
const (
    CriterionCheckDeterministic  = "deterministic"
    CriterionCheckJudge          = "judge"
    CriterionCheckSimulatedClock = "simulated-clock"
)
// IrreversibleActionsSlot is the assumption slot that records the user's answer about irreversible actions (S25).
const IrreversibleActionsSlot = "irreversible_actions"

type IntentContract struct {
    SchemaVersion       int                  `yaml:"schema_version" json:"schema_version"`
    Goal                string               `yaml:"goal" json:"goal"`
    OwnerTimezone       string               `yaml:"owner_timezone" json:"owner_timezone"`
    Trigger             IntentTrigger        `yaml:"trigger" json:"trigger"`
    Inputs              []NamedSource        `yaml:"-" json:"inputs,omitempty"`  // written by the repository in one-key form
    Outputs             []NamedSource        `yaml:"-" json:"outputs,omitempty"` // written by the repository in one-key form
    Autonomy            AutonomyLevel        `yaml:"autonomy" json:"autonomy"`
    CanaryRuns          int                  `yaml:"canary_runs,omitempty" json:"canary_runs,omitempty"`
    IrreversibleActions []IrreversibleAction `yaml:"irreversible_actions,omitempty" json:"irreversible_actions,omitempty"`
    Constraints         []string             `yaml:"constraints,omitempty" json:"constraints,omitempty"`
    SuccessCriteria     []SuccessCriterion   `yaml:"success_criteria" json:"success_criteria"`
    Budget              IntentBudget         `yaml:"budget" json:"budget"`
    FailurePolicy       FailurePolicy        `yaml:"failure_policy" json:"failure_policy"`
    Assumptions         []Assumption         `yaml:"assumptions,omitempty" json:"assumptions,omitempty"`
    RegulatedDomain     string               `yaml:"regulated_domain,omitempty" json:"regulated_domain,omitempty"`
    RecipeID            string               `yaml:"recipe_id,omitempty" json:"recipe_id,omitempty"`
    Signature           *IntentSignature     `yaml:"signature,omitempty" json:"signature,omitempty"`
}
type IntentTrigger struct {
    Type  string `yaml:"type" json:"type"`
    Every string `yaml:"every,omitempty" json:"every,omitempty"`
    Cron  string `yaml:"cron,omitempty" json:"cron,omitempty"`
}
// NamedSource is one input or output: a name plus either a text value (a URI or a description) or settings.
type NamedSource struct {
    Name     string         `yaml:"-" json:"name"`
    Value    string         `yaml:"-" json:"value,omitempty"`
    Settings map[string]any `yaml:"-" json:"settings,omitempty"` // values as yaml.v3 decodes them: text, numbers, booleans, lists, mappings
}
type IrreversibleAction struct {
    Action    string `yaml:"action" json:"action"`
    Financial bool   `yaml:"financial" json:"financial"`
}
type SuccessCriterion struct {
    ID     string `yaml:"id" json:"id"`
    Text   string `yaml:"text" json:"text"`
    Check  string `yaml:"check" json:"check"`
    Rubric string `yaml:"rubric,omitempty" json:"rubric,omitempty"`
}
type IntentBudget struct {
    LLMUSDPerMonth float64 `yaml:"llm_usd_per_month" json:"llm_usd_per_month"`
}
type FailurePolicy struct {
    Notify string   `yaml:"notify" json:"notify"`
    On     []string `yaml:"on" json:"on"`
}
type Assumption struct {
    Slot    string `yaml:"slot" json:"slot"`
    Value   string `yaml:"value" json:"value"`
    Assumed bool   `yaml:"assumed" json:"assumed"`
}
type IntentSignature struct {
    SignedBy    string    `yaml:"signed_by" json:"signed_by"`
    SignedAt    time.Time `yaml:"signed_at" json:"signed_at"`
    ContentHash string    `yaml:"content_hash" json:"content_hash"`
}
// IntentDescription is what `forge intent show` needs: the contract, where it lives and its content hash.
type IntentDescription struct {
    Intent           *IntentContract
    Location         string
    ContentHash      string
    SignatureMatches bool // true only when Signature is set and its ContentHash equals ContentHash
}
```

### 4.2 `intent.yaml` (06-contracts §2) and the repository
Read form (the PRD §7.1 fixture, exported as `testutil.JobSearchIntentYAML`):
```yaml
schema_version: 1
goal: "Apply to remote senior backend roles that fit me, with tailored materials"
owner_timezone: Europe/Berlin
trigger: { type: schedule, every: "weekday 08:00" }
inputs:
  - resume: file://resume.pdf
  - preferences: { roles: [backend, platform], seniority: senior, remote: required, min_salary: ask }
outputs:
  - tracker: google_sheets://Job Search/Applications
  - drafts: per-job tailored resume + cover letter (markdown)
autonomy: L1 # L0 draft-only · L1 approve each send · L2 approve first N · L3 auto + monitors
constraints:
  - never submit an application without my approval
  - max 10 new matches per day
  - only use sources whose terms allow automated access
success_criteria:
  - { id: SC1, text: "≥80% of surfaced jobs match all hard preferences", check: deterministic }
  - { id: SC2, text: "no job is surfaced twice", check: deterministic }
  - { id: SC3, text: "cover letters cite 2+ specifics from the posting", check: judge(rubric/cover-letter.md) }
  - { id: SC4, text: "daily digest arrives by 08:30 local", check: simulated-clock }
budget: { llm_usd_per_month: 15 }
failure_policy: { notify: email, on: [auth_error, 3_consecutive_failures] }
```
It differs from the PRD text only where the PRD text is not valid YAML or is a template: `schema_version: 1` added,
`${user.timezone}` replaced by `Europe/Berlin`, and the `success_criteria` lines written as flow mappings.

Written form (what `SaveIntent` produces for SC3, plus the optional blocks S25/S29 add):
```yaml
success_criteria:
  - id: SC3
    text: cover letters cite 2+ specifics from the posting
    check: judge
    rubric: rubric/cover-letter.md
irreversible_actions:
  - action: submit an application
    financial: false
assumptions:
  - slot: irreversible_actions
    value: submitting an application
    assumed: false
signature:
  signed_by: user
  signed_at: 2026-11-28T09:00:00Z
  content_hash: 5d2c0e…(64 lowercase hex)
```
```go
// internal/repositories/intent_repository.go
const intentFileName = "intent.yaml"
type IntentRepository interface {
    SaveIntent(intent *models.IntentContract) error
    FindIntent() (*models.IntentContract, error) // fs.ErrNotExist when missing; *IntentDecodeError when malformed
    IntentExists() (bool, error)
    StorageLocation() string // fileStore.RootDirectory() + "/intent.yaml"
}
func NewIntentRepository(fileStore storage.FileStore) IntentRepository
// IntentDecodeError says intent.yaml is not a valid intent document. Err is the decoder's or converter's reason.
type IntentDecodeError struct { Err error }
func (decodeError *IntentDecodeError) Error() string // "intent.yaml: " + Err.Error()
func (decodeError *IntentDecodeError) Unwrap() error
// private: intentFileDocument { models.IntentContract `yaml:",inline"`; Inputs, Outputs []map[string]any `yaml:"…,omitempty"` }
// private: decodeIntentDocument, toNamedSources, fromNamedSources, splitJudgeShorthand (`^judge\((.*)\)$`)
```
Conversion rules: an `inputs`/`outputs` entry must have exactly one key; a text value becomes `Value`; a mapping value becomes
`Settings`; a null, list, number or boolean value is a decode error (`inputs[1]: the value of "resume" must be text or a mapping`).
`check: judge(x)` with no `rubric` gives `Check: judge, Rubric: x`; with `rubric: x` it is the same; with a different rubric it is a
decode error (`success_criteria[2]: check names rubric "x" but rubric is "y"`). Saving a `NamedSource` with both `Value` and
`Settings` returns a plain error (`outputs[0] "drafts" has both a value and settings`) and writes nothing.

### 4.3 Hash
`IntentHash(intent)`: copy the struct, set `Signature = nil`, `json.Marshal`, decode into `any` with `UseNumber`, encode with
`json.NewEncoder` + `SetEscapeHTML(false)`, strip the final `\n`, `sha256.Sum256`, `hex.EncodeToString`. Map keys come out
sorted by byte order; `omitempty` makes a missing list and an empty list hash the same.

### 4.4 Validation rules (order of checking = order of problems)
| row | path | problem when | message |
|---|---|---|---|
| V01 | `schema_version` | ≠ 1 | `unsupported version <n> (this Forge reads version 1)` |
| V02 | `goal` | blank after trim | `goal is required` |
| V03 | `owner_timezone` | blank, `Local`, contains `${`, or `time.LoadLocation` fails | `owner_timezone must be an IANA time zone such as Europe/Berlin, got "<v>"` |
| V04 | `trigger.type` | not schedule/webhook/poll/manual | `trigger type must be one of schedule, webhook, poll, manual` |
| V05 | `trigger` | schedule without exactly one of `every`/`cron` | `a schedule trigger needs exactly one of every or cron` |
| V06 | `trigger.cron` | set and not 5 space-separated fields | `cron must have 5 fields (minute hour day month weekday)` |
| V07 | `trigger` | poll without `every`, or poll with `cron`, or webhook/manual with `every` or `cron` | `a <type> trigger <needs every / takes no every or cron>` |
| V08 | `inputs[i].name` / `outputs[i].name` | outside `^[a-z][a-z0-9_]*$` | `name must be lowercase letters, digits and _ and start with a letter` |
| V09 | same | repeats a name earlier in the same list | `name "<n>" is used twice` |
| V10 | `inputs[i]` / `outputs[i]` | neither or both of value/settings | `give either a value or settings` |
| V11 | `autonomy` | not L0–L3 | `autonomy must be one of L0, L1, L2, L3` |
| V12 | `canary_runs` | < 0 | `canary_runs cannot be negative` |
| V13 | `canary_runs` | autonomy L2 and < 1 | `autonomy L2 needs canary_runs of at least 1` |
| V14 | `autonomy` | L3 and an irreversible action has `financial: true` | `L3 is not allowed for irreversible financial actions ("<action>"); use L1 or L2` |
| V15 | `autonomy` | L3 and no assumption `{slot: irreversible_actions, assumed: false}` | `L3 needs the user's answer about irreversible actions` |
| V16 | `irreversible_actions[i].action` | blank | `action is required` |
| V17 | `constraints[i]` | blank | `constraint is empty` |
| V18 | `success_criteria` | empty | `at least one success criterion is required` |
| V19 | `success_criteria[i].id` | outside `^SC[1-9][0-9]*$` | `id must look like SC1` |
| V20 | same | repeats an earlier id | `id "<id>" is used twice` |
| V21 | `success_criteria[i].text` | blank | `text is required` |
| V22 | `success_criteria[i].check` | not deterministic/judge/simulated-clock | `check must be one of deterministic, judge, simulated-clock` |
| V23 | `success_criteria[i].rubric` | judge and blank | `a judge check needs a rubric` |
| V24 | same | not judge and set | `only judge checks take a rubric` |
| V25 | same | absolute, or contains `..` | `rubric must be a relative path inside the project` |
| V26 | `budget.llm_usd_per_month` | NaN, infinite, or ≤ 0 | `budget must be a number greater than 0` |
| V27 | `failure_policy.notify` | blank | `failure_policy needs a notify channel` |
| V28 | `failure_policy.on` | empty | `failure_policy needs at least one event` |
| V29 | `failure_policy.on[i]` | outside `^[a-z0-9_]+$` | `event must be lowercase letters, digits and _` |
| V30 | `assumptions[i].slot` | outside `^[a-z][a-z0-9_]*$` | `slot must be lowercase letters, digits and _ and start with a letter` |
| V31 | same | repeats an earlier slot | `slot "<s>" is recorded twice` |
| V32 | `(intent)` | `IntentHash` fails | `cannot compute the content hash: <reason>` |
| V33 | `signature.signed_by` | signature set, blank | `signed_by is required` |
| V34 | `signature.signed_at` | signature set, zero time | `signed_at is required` |
| V35 | `signature.content_hash` | signature set, not 64 lowercase hex | `content_hash must be 64 lowercase hex characters` |
| V36 | `signature.content_hash` | signature set, well-formed, ≠ `IntentHash` | `the intent changed after it was signed; sign it again` |

Each row is one small function in `intent_service_rules.go` (≤ 40 lines, ≤ 2 nesting levels); a criterion with several
problems gets one problem per failing row.

### 4.5 Service and errors
```go
// internal/services/intent_service.go
type IntentService interface {
    GetIntent() (*models.IntentContract, error)                      // ErrIntentNotFound | ErrLoadingIntent | ErrIntentMalformed
    DescribeIntent() (models.IntentDescription, error)              // as GetIntent, plus ErrIntentUnhashable
    ValidateIntent() ([]models.ValidationProblem, error)            // as GetIntent; problems ⇒ ErrIntentInvalid
    CheckIntent(intent *models.IntentContract) []models.ValidationProblem // pure rule run, for S29 before saving
    IntentHash(intent *models.IntentContract) (string, error)       // ErrIntentUnhashable
}
func NewIntentService(intentRepository repositories.IntentRepository, logger *slog.Logger) IntentService
```
| error (`internal/apperrors/intent_errors.go`) | fields | exit | ErrorCode | message |
|---|---|---|---|---|
| `ErrIntentNotFound` | `Location` | 3 | `intent_not_found` | `no intent contract at <location> (run "forge intake" first)` |
| `ErrLoadingIntent` | `Err` (Unwrap) | 1 | `intent_load_failed` | `could not load the intent contract: <err>` |
| `ErrSavingIntent` | `Err` (Unwrap) | 1 | `intent_save_failed` | `could not save the intent contract: <err>` (used by S29) |
| `ErrIntentMalformed` | `Location`, `Err` (Unwrap) | 2 | `intent_malformed` | `the intent contract at <location> is not valid YAML for this Forge: <err>` |
| `ErrIntentInvalid` | `ProblemCount` | 2 | `intent_invalid` | `the intent contract has <n> problem(s); fix them and run "forge intent validate" again` |
| `ErrIntentUnhashable` | `Err` (Unwrap) | 2 | `intent_unhashable` | `could not compute the intent content hash: <err>` |

### 4.6 Commands, DTO and mapper
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge intent` | — | — | Cobra help listing `show`, `validate` | 0 |
| `forge intent show` | none | `--json` | text block below, or `dtos.IntentDTO` JSON | 0, 1, 2, 3 |
| `forge intent validate` | none | — | `Intent contract is valid (content hash <hash>).` or `<path>: <message>` lines | 0, 1, 2, 3 |

`show` text (labels padded to 10 columns; `Trigger:` is the type then `every` or `cron` when set; budget printed with `%g`):
```
Intent:   /work/.forge/intent.yaml
Goal:     Apply to remote senior backend roles that fit me, with tailored materials
Timezone: Europe/Berlin
Trigger:  schedule weekday 08:00
Autonomy: L1 (canary runs: 0)
Inputs:   resume, preferences
Outputs:  tracker, drafts
Budget:   15 USD per month
Criteria: 4
  SC1 deterministic ≥80% of surfaced jobs match all hard preferences
  SC2 deterministic no job is surfaced twice
  SC3 judge (rubric/cover-letter.md) cover letters cite 2+ specifics from the posting
  SC4 simulated-clock daily digest arrives by 08:30 local
Signed:   no
Hash:     <64 hex>
```
`Signed:` is `no`, `yes, by <signed_by> at <RFC 3339 UTC>`, or that text plus ` (changed since signing)` when `SignatureMatches` is false.
```go
// internal/dtos/intent_dto.go
type IntentDTO struct {
    Location         string                  `json:"location"`
    Goal             string                  `json:"goal"`
    OwnerTimezone    string                  `json:"owner_timezone"`
    TriggerType      string                  `json:"trigger_type"`
    TriggerEvery     string                  `json:"trigger_every"`
    TriggerCron      string                  `json:"trigger_cron"`
    Autonomy         string                  `json:"autonomy"`
    CanaryRuns       int                     `json:"canary_runs"`
    Inputs           []string                `json:"inputs"`  // names only
    Outputs          []string                `json:"outputs"` // names only
    Constraints      []string                `json:"constraints"`
    BudgetUSDPerMonth float64                `json:"budget_llm_usd_per_month"`
    SuccessCriteria  []SuccessCriterionDTO   `json:"success_criteria"`
    Signed           bool                    `json:"signed"`
    SignedBy         string                  `json:"signed_by"`
    SignedAt         string                  `json:"signed_at"` // RFC 3339 UTC, "" when unsigned
    SignatureMatches bool                    `json:"signature_matches"`
    ContentHash      string                  `json:"content_hash"`
}
type SuccessCriterionDTO struct { ID, Text, Check, Rubric string } // json: id, text, check, rubric
type ValidationProblemDTO struct { Path, Message string }          // json: path, message
// internal/mappers/intent_mapper.go
func ToIntentDTO(description models.IntentDescription) dtos.IntentDTO
func ToValidationProblemDTOs(problems []models.ValidationProblem) []dtos.ValidationProblemDTO
// internal/cli/intent_command.go
func newIntentCommand(intentService services.IntentService) *cobra.Command // parent; adds show + validate
// internal/assets/intent_schema_assets.go
//go:embed schemas/intent.schema.json
var IntentSchemaJSON []byte
// internal/testutil/intent_fakes.go
const JobSearchIntentYAML = "…" // §4.2 read form, byte for byte
func NewJobSearchIntent() *models.IntentContract // the same contract as a struct, for later specs' tests
type UnreadableIntentFileStore struct { storage.FileStore } // FileExists true for intent.yaml, ReadFile → ErrDiskFull
```

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/validation_problem.go | new | model | `ValidationProblem` | internal/models/project_state.go |
| 2 | internal/models/intent_contract.go | new | model | §4.1 structs and constants | internal/models/project_state.go |
| 3 | internal/apperrors/intent_errors.go | new | errors | six errors of §4.5 | internal/apperrors/project_errors.go |
| 4 | internal/assets/schemas/intent.schema.json | new | asset | JSON Schema 2020-12 of §4.1/§4.4 (one-key sources: `minProperties: 1, maxProperties: 1`, `propertyNames` pattern) | .work/S05/appendix/workflow-spec.schema.json (style) |
| 5 | internal/assets/intent_schema_assets.go | new | asset | `//go:embed` → `IntentSchemaJSON` | — |
| 6 | internal/repositories/intent_repository.go | new | repository | §4.2: strict decode with S02's `decodeYAMLStrict`, short-form conversion, written form with `encodeYAML`, `IntentDecodeError` | internal/repositories/project_repository.go, internal/repositories/yaml_codec.go (S02) |
| 7 | internal/services/intent_service_hash.go | new | service | `IntentHash`, `canonicalIntentJSON` (§4.3) | — |
| 8 | internal/services/intent_service_rules.go | new | service | V01–V36 as small functions + `checkIntentRules(intent, hash, hashErr)` | internal/services/project_service_guards.go |
| 9 | internal/services/intent_service_guards.go | new | service | `guardIntentExists`, `loadIntent` (maps not-found / decode / storage errors, logs) | internal/services/project_service_guards.go |
| 10 | internal/services/intent_service.go | new | service | interface, constructor, five methods; logs `intent validated` with `problems` count at info | internal/services/project_service.go |
| 11 | internal/dtos/intent_dto.go | new | dto | §4.6 DTOs | internal/dtos/project_status_dto.go |
| 12 | internal/mappers/intent_mapper.go | new | mapper | `ToIntentDTO`, `ToValidationProblemDTOs`, `intentPrintableText` (Cc → `?`), non-nil lists | internal/mappers/project_mapper.go |
| 13 | internal/testutil/intent_fakes.go | new | test helper | §4.6 fixture, builder, unreadable store | internal/testutil/testutil.go |
| 14 | internal/cli/intent_command.go | new | cli | parent + `show` + `validate`; `requireNoIntentArguments` returns `ErrInvalidInput{Field: "arguments"}` | internal/cli/init_command.go, status_command.go |
| 15 | tests (rows of §7) | new | tests | `internal/repositories/intent_repository_test.go`, `internal/services/intent_service*_test.go`, `internal/mappers/intent_mapper_test.go`, `internal/cli/intent_command_test.go` | internal/services/project_service_test.go |
| 16 | docs/features/002-forge-v1/built/S04-intent-contract.md | new | docs | what was built, by layer | docs/features/001-project-init/ |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | no `intent.yaml` | `show`/`validate` exit 3, stderr `Error: no intent contract at memory://…/intent.yaml (run "forge intake" first)`, no file created |
| E02 | file is empty or only `# comment` | exit 2 `intent_malformed`, reason `the file is empty` |
| E03 | typo key `autonmy: L1` | exit 2, reason has `line N: field autonmy not found` |
| E04 | `goal:` given twice | exit 2, reason has `already defined at line N` |
| E05 | a second `---` document | exit 2, reason `intent.yaml must hold exactly one YAML document` |
| E06 | tab-indented YAML | exit 2 with the yaml.v3 line message |
| E07 | `inputs: [{resume: file://a, cv: file://b}]` (two keys) | exit 2, `inputs[0]: each entry needs exactly one name` |
| E08 | `- resume:` (null value) or `- tags: [a, b]` | exit 2, `the value of "<name>" must be text or a mapping` |
| E09 | `check: judge(rubric/a.md)` and `rubric: rubric/b.md` | exit 2 (malformed, two rubrics); with `rubric: rubric/a.md` it loads fine |
| E10 | `check: judge()` | loads with blank rubric; validate reports V23 |
| E11 | `schema_version` missing (0) or `2` | loads; validate reports V01 `unsupported version 0`/`2`; exit 2 |
| E12 | `owner_timezone: ${user.timezone}`, `Local`, `""`, `Mars/Olympus` | V03 for each; `UTC` and `America/New_York` pass |
| E13 | `trigger: {type: schedule}` / both `every` and `cron` / `cron: "0 8 * *"` | V05 / V05 / V06 |
| E14 | autonomy `L2`, `canary_runs` missing | V13 |
| E15 | autonomy `L3`, `irreversible_actions: [{action: pay invoice, financial: true}]`, answered assumption | exactly one problem: V14 |
| E16 | autonomy `L3`, no assumptions | V15; with `{slot: irreversible_actions, assumed: true}` (a default, not an answer) still V15 |
| E17 | autonomy `l1` (lower case) or `L4` | V11 |
| E18 | criteria `SC1`, `SC1`, `sc3`, `SC0` | V20 at index 1, V19 at index 2 and 3 |
| E19 | rubric `/etc/passwd` or `../judge/x.md` | V25 |
| E20 | `budget: {llm_usd_per_month: .nan}` or `0` | V26 |
| E21 | `.nan` inside an input's settings | `validate` reports V32 `(intent)`; `show` exits 2 `intent_unhashable` |
| E22 | signed, then the goal edited by hand | `validate` reports V36; `show` prints `Signed: yes, by user at … (changed since signing)` |
| E23 | goal contains `\x1b[31m` | printed as `?[31m` in text and JSON |
| E24 | unicode goal `Bewerbungen für Köln ✓` | printed unchanged; hash stable across load/save |
| E25 | same file with keys reordered, comments added, flow instead of block, long-form check | same `IntentHash` |
| E26 | `forge intent show extra` | exit 2, `Error: invalid arguments: forge intent show takes no arguments` |
| E27 | `validate` run twice | same stdout, same exit code; the file is never written |
| E28 | storage read fails after the file exists | exit 1 `intent_load_failed`, error logged, cause is `testutil.ErrDiskFull` |
| E29 | `SaveIntent` on a store whose `WriteFile` fails | returns `testutil.ErrDiskFull`; earlier bytes unchanged |
| E30 | `NamedSource` with both value and settings saved | `SaveIntent` returns an error naming the entry; nothing written |
| E31 | `FORGE_DIR` with spaces | location printed as given; nothing in S04 splits paths |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestFindIntentReadsThePRDJobSearchExample | internal/repositories/intent_repository_test.go | every field of `testutil.JobSearchIntentYAML` equals `testutil.NewJobSearchIntent()`; SC3 split into judge + rubric; `preferences` settings hold the list `[backend platform]` |
| T02 | R02 | unit | TestSaveIntentThenFindIntentReturnsTheSameContract | internal/repositories/intent_repository_test.go | round trip incl. irreversible actions, assumptions, signature; written bytes contain `check: judge` and `rubric:` and `- resume: file://resume.pdf` |
| T03 | R05 | unit | TestFindIntentRejectsMalformedFiles | internal/repositories/intent_repository_test.go | table E02–E09: error is `*repositories.IntentDecodeError` with the listed reason |
| T04 | R06 | unit | TestSaveIntentReturnsTheStorageErrorAndKeepsTheOldFile | internal/repositories/intent_repository_test.go | fake store whose WriteFile fails → `errors.Is(err, testutil.ErrDiskFull)`; E30 writes nothing |
| T05 | R19 | unit | TestIntentHashIsTheSameForEquivalentFiles | internal/services/intent_service_hash_test.go | E25 variants and E24 give one hash; 64 lowercase hex; signature changes do not change it |
| T06 | R19 | unit | TestIntentHashChangesWhenAnyFieldChanges | internal/services/intent_service_hash_test.go | table: goal, autonomy, one criterion text, a settings value, an assumption → different hash each |
| T07 | R20 | unit | TestIntentHashReturnsUnhashableForNaNSettings | internal/services/intent_service_hash_test.go | `ErrIntentUnhashable`, exit 2 |
| T08 | R07 | unit | TestValidateIntentAcceptsTheJobSearchExample | internal/services/intent_service_test.go | no problems, nil error |
| T09 | R09, R10 | unit | TestCheckIntentReportsHeaderAndTriggerProblems | internal/services/intent_service_rules_test.go | table V01–V07 incl. E11–E13 → exact path + message |
| T10 | R11 | unit | TestCheckIntentReportsNamedSourceProblems | internal/services/intent_service_rules_test.go | table V08–V10 for inputs and outputs |
| T11 | R12 | unit | TestCheckIntentReportsAutonomyAndCanaryProblems | internal/services/intent_service_rules_test.go | table V11–V13, E14, E17; L0, L1, L2 with 3 canary runs pass |
| T12 | R13 | unit | TestCheckIntentRefusesL3ForIrreversibleFinancialActions | internal/services/intent_service_rules_test.go | E15, E16; L3 with an answered assumption and only non-financial actions passes |
| T13 | R14 | unit | TestCheckIntentReportsBlankConstraintsAndActions | internal/services/intent_service_rules_test.go | V16, V17 |
| T14 | R15 | unit | TestCheckIntentReportsUntestableSuccessCriteria | internal/services/intent_service_rules_test.go | table V18–V25 incl. E10, E18, E19 |
| T15 | R16 | unit | TestCheckIntentReportsBudgetAndFailurePolicyProblems | internal/services/intent_service_rules_test.go | V26–V29 incl. E20 |
| T16 | R17 | unit | TestCheckIntentReportsBadAssumptionSlots | internal/services/intent_service_rules_test.go | V30, V31 |
| T17 | R18, R20 | unit | TestCheckIntentReportsSignatureProblems | internal/services/intent_service_rules_test.go | V32–V36 incl. E21, E22; a correct signature passes |
| T18 | R07, R08 | unit | TestValidateIntentReturnsEveryProblemInOrderWithInvalidError | internal/services/intent_service_test.go | a file breaking V02, V11, V23 → three problems in that order + `ErrIntentInvalid{ProblemCount: 3}`, exit 2 |
| T19 | R03 | unit | TestIntentServiceReturnsNotFoundWhenThereIsNoIntent | internal/services/intent_service_test.go | Get/Describe/Validate → `ErrIntentNotFound`, exit 3; memory store has no file after |
| T20 | R04 | unit | TestIntentServiceReturnsLoadingErrorWhenStorageFails | internal/services/intent_service_test.go | `UnreadableIntentFileStore` → `ErrLoadingIntent`, exit 1, `errors.Is(err, testutil.ErrDiskFull)` |
| T21 | R05 | unit | TestIntentServiceReturnsMalformedForBadYAML | internal/services/intent_service_test.go | E03 → `ErrIntentMalformed`, exit 2, message has location and line |
| T22 | R20 | unit | TestDescribeIntentReturnsHashAndSignatureMatch | internal/services/intent_service_test.go | unsigned → `SignatureMatches` false + hash; signed correctly → true; E21 → `ErrIntentUnhashable` |
| T23 | R21 | unit | TestIntentSchemaMatchesTheModel | internal/services/intent_service_schema_test.go | `IntentSchemaJSON` parses; `$schema` 2020-12; `$id` `urn:forge:schema:intent:1`; top-level property names, `required`, autonomy/check/trigger enums equal hand-written lists from §4.1; every object has `additionalProperties: false` |
| T24 | R26 | unit | TestToIntentDTOReplacesControlCharacters | internal/mappers/intent_mapper_test.go | E23; E24 unchanged; nil lists → `[]` |
| T25 | R22 | command | TestIntentShowPrintsTheContract | internal/cli/intent_command_test.go | §4.6 block for the fixture via `runCommandForTest`; exit 0 |
| T26 | R23 | command | TestIntentShowJSONPrintsOnlyTheDTO | internal/cli/intent_command_test.go | stdout unmarshals into `dtos.IntentDTO`; `inputs` `["resume","preferences"]`; stderr empty |
| T27 | R24 | command | TestIntentValidatePrintsOKOrProblems | internal/cli/intent_command_test.go | valid → OK line with hash, exit 0; broken → problem lines on stdout, `Error: the intent contract has 2 problem(s)…` on stderr, exit 2; E27 |
| T28 | R25, R03, R05 | command | TestIntentCommandsExitCodesOnErrors | internal/cli/intent_command_test.go | table: no file → 3; malformed → 2; extra argument → 2 (E26); unreadable → 1 |
| T29 | R22, R24 | e2e (handed to wire-wave-1) | TestUserCanShowAndValidateAHandWrittenIntent | tests/e2e/wave_01_e2e_test.go (S11) | real binary: write the fixture into `FORGE_DIR/intent.yaml`; `intent show` exit 0 with `Autonomy: L1`; `intent validate` exit 0; file bytes unchanged |
| T30 | R03, R08 | e2e (handed to wire-wave-1) | TestIntentValidateExitCodesWithTheRealBinary | tests/e2e/wave_01_e2e_test.go (S11) | no file → exit 3; L3 with a financial irreversible action → exit 2 and the V14 line on stdout |

## 8. Out of scope
- Wiring (S11, wire-wave-1): build `repositories.NewIntentRepository(fileStore)` and
  `services.NewIntentService(intentRepository, appLogger)` in `internal/app/app.go`, expose `IntentService services.IntentService`
  on `App`, and register `newIntentCommand(application.IntentService)` in `internal/cli/root_command.go`. S29's
  `forge intent sign` is added later with `intentCommand.AddCommand(…)` by its wiring spec. S11 also adds rows T29–T30.
- Writing the intent from an interview, criterion rewriting and signing (S25, S29). S29 sets `Signature` with `IntentHash`,
  checks `CheckIntent` first, and wraps save failures in `ErrSavingIntent`.
- The regulated-domain autonomy cap (S24 `CheckIntentAutonomy`, exit 8) and use-policy refusal (S24).
- Full schedule parsing and time-zone data embedding (S10, S22); lint rules that compare the intent with the spec
  (S23 L0-04 autonomy gate, S23 L0-07 traceability).
- Checking `recipe_id` and `regulated_domain` values (S14, S24); limits on text length (S29 owns the interview).
- Validating files against the JSON Schema at run time (no schema validator in the standard library; ADR 0002).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Is `budget.llm_usd_per_month` required, and may it be 0? | Required and > 0 (V26), so S22/S55 always have a budget to compare against. |
| Q02 | Is `failure_policy` required? | Yes: `notify` and at least one `on` event (V27–V28). |
| Q03 | How does S04 know an L3 user really answered the irreversible-actions question? | It needs an assumption `{slot: irreversible_actions, assumed: false}` (V15); S29 also turns that answer into `irreversible_actions` entries. |
| Q04 | Should S04 parse `every` and `cron` text? | No: shape only (V05–V07); S10 parses, and S22/S11 may add a lint or validation call once S10 exists. |
| Q05 | Should Forge embed `time/tzdata` so `owner_timezone` checks work on hosts without zoneinfo? | Not in S04; S10 decides for cron, and S04 uses whatever `time.LoadLocation` finds. |
| Q06 | Which values may `recipe_id` and `regulated_domain` hold? | Not checked here (S14, S24 own them). |
| Q07 | Typed apperror from the repository, or a repository-local decode error? | Repository-local `IntentDecodeError`, mapped by the service (D05); S05 does the same with `SpecDecodeError`. |
| Q08 | Must `outputs` have at least one entry? | No rule in S04 (the PRD does not say); S23's traceability lint can flag a workflow with no outputs. |
| Q09 | `models.ValidationProblem` (S04) and `models.SpecValidationProblem` (S05) have the same fields. | Both exist in wave 1 (06-contracts §5 S05); a later spec may make one an alias of the other. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
go test -run 'Intent' ./internal/...
make verify
```

## 11. Research notes
See `.work/S04/research.md`.
- `time.LoadLocation` accepts `""` and `Local`; S04 rejects both so the owner's zone is always named (R1 → D08).
- One-key source entries are described in the schema with `minProperties`/`maxProperties: 1` and `propertyNames` (R2 → D15).
- Autonomy research: full autonomy relies on upfront constraints, so L3 needs an explicit answer about irreversible actions (R3 → D10).
- Canonical JSON and strict YAML decoding reuse the S05 findings (RFC 8785 shape, yaml.v3 `KnownFields`) (D02, D07).
