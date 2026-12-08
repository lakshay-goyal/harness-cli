# S05 · Workflow spec

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 1 · **Depends on:** S02
- **Requirements covered:** REQ-F04
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
The Workflow Spec is the source of truth for build, verify and deploy (PRD §7.2, 06-contracts.md §2 `spec.yaml`), but
Forge has no model, file format, schema or checks for it. Today the only model is `ProjectState`
(`internal/models/project_state.go:27-34`), the only repository writes JSON (`internal/repositories/project_repository.go:36-57`),
and YAML support arrives with S02 (decisions.md D01). REQ-F04 asks for node contracts, effects, reliability policy and verify
blocks, with a published JSON Schema. Later specs need a stable content hash (S21 `VerifyReport.SpecHash`, S34
`CompileResult.SpecHash`) and shared test data (S12, S23 lint rules, S52 diff). This spec adds the model, the YAML repository,
structural validation, the canonical hash, the embedded JSON Schema, test data, and `forge spec show|validate|schema`.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the repository loads `x_posting_valid.yaml` (§4.6) THE SYSTEM SHALL return a `WorkflowSpec` holding every value of the file: 6 nodes in file order, 5 edges, 3 schemas, 2 secrets, trigger with `cron` and `tz`, and every node field of §4.1. |
| R02 | WHEN `SaveSpec(path, spec)` saves a spec THE SYSTEM SHALL write it with one atomic `FileStore.WriteFile` call as two-space-indented YAML in §4.1 field order, and loading that file SHALL return a spec equal to the one saved. |
| R03 | IF the spec file does not exist THEN `GetSpec`, `DescribeSpec` and `ValidateSpec` SHALL return `ErrSpecNotFound` (exit 3) naming the location, and SHALL not create any file. |
| R04 | IF checking for or reading the spec file fails in storage THEN THE SYSTEM SHALL log the failure at error level and return `ErrLoadingSpec` (exit 1) that keeps the cause. |
| R05 | IF the file is empty or only comments, is not YAML, has an unknown or duplicate key, has a value of the wrong type (including an edge that is not a two-item list), or holds more than one YAML document THEN THE SYSTEM SHALL return `ErrSpecMalformed` (exit 2) whose message names the location and the decoder's reason with its YAML line when the decoder gives one. |
| R06 | IF `FileStore.WriteFile` fails during `SaveSpec` THEN THE SYSTEM SHALL return that storage error unchanged and leave the previous file bytes as they were. |
| R07 | WHEN `ValidateSpec` or `CheckSpec` runs THE SYSTEM SHALL check every rule of §4.4, return every problem found in the §4.4 order with its `Path` and `Message`, and return no problems for `x_posting_valid.yaml`, `x_posting_valid_reordered.yaml`, `x_posting_v2_linkedin.yaml` and every `lint_*.yaml` file. |
| R08 | IF `ValidateSpec` finds one or more problems THEN THE SYSTEM SHALL return the problems together with `ErrSpecInvalid` (exit 2) carrying the problem count. |
| R09 | IF `version` is not 1, `id` is not a simple name of at most 60 characters, `intent` is blank, or the trigger breaks rows W04–W08 THEN THE SYSTEM SHALL report the matching §4.4 problem. |
| R10 | IF there are no nodes, or a node id does not match `^[a-z][a-z0-9_]*$` or repeats an earlier id, or a node's kind, effects or replay is not a known value THEN THE SYSTEM SHALL report the matching problem. |
| R11 | IF a node lacks a field its kind requires (action: `uses` and `effects`; llm: `prompt` and `out.schema`; agent: `tools`, `step_cap ≥ 1` and `effects`; check: `rules`; human: `human.channel`) THEN THE SYSTEM SHALL report one problem per missing field. |
| R12 | IF an `in` key is not an ASCII identifier, or an `in` value is not `<node>.out` or `<node>.out.<field>[.<field>…]`, or names a node that does not exist, or `out.schema` names a schema not in `schemas` THEN THE SYSTEM SHALL report the matching problem. |
| R13 | IF `retry.max` is negative, `retry.backoff` is not `exponential`, `fixed` or `none`, `rate_limit` is not `research://claims/C<n>`, a `timeout` or `human.timeout` is not a positive Go duration, a `covers` entry is not `SC<n>`, `step_cap` or `verify.k` is negative, a `verify.thresholds` key is not an ASCII identifier or its value is outside 0..1, or `on_fail: route(<x>)` names a node that does not exist THEN THE SYSTEM SHALL report the matching problem. |
| R14 | IF a schema name or property name is not an ASCII identifier, a schema type is unknown, a `required` name is not in `properties`, `items` is used on a non-array type, or `minLength`/`maxLength` is negative or `minLength > maxLength` THEN THE SYSTEM SHALL report the matching problem. |
| R15 | IF an edge endpoint names a node that does not exist, or an entry of `secrets`, `data_egress`, `tools`, `rules` or any `verify` list is blank THEN THE SYSTEM SHALL report the matching problem. |
| R16 | WHEN `SpecHash` hashes a spec THE SYSTEM SHALL return the 64-character lowercase hex SHA-256 of its Forge canonical JSON (§4.3); the result SHALL be equal for `x_posting_valid.yaml` and `x_posting_valid_reordered.yaml` and SHALL change when any value changes. |
| R17 | IF the spec cannot be encoded as canonical JSON THEN `SpecHash` and `DescribeSpec` SHALL return `ErrSpecUnhashable` (exit 2). |
| R18 | THE SYSTEM SHALL embed `internal/assets/schemas/workflow-spec.schema.json` as `assets.WorkflowSpecSchemaJSON`: JSON Schema 2020-12, `$id` `urn:forge:schema:workflow-spec:1`, `additionalProperties: false` on every object, with property names and enums equal to §4.1. |
| R19 | WHEN the user runs `forge spec schema` THE SYSTEM SHALL print `assets.WorkflowSpecSchemaJSON` byte for byte to stdout and exit 0, with or without a project. |
| R20 | WHEN the user runs `forge spec show [--file <path>]` THE SYSTEM SHALL print the §4.7 text block for the spec (default path `spec.yaml`) without validating it and exit 0; WITH `--json` it SHALL print only the indented JSON of `dtos.SpecDTO` (lists are `[]`, never `null`). |
| R21 | WHEN the user runs `forge spec validate [--file <path>]` on a valid spec THE SYSTEM SHALL print `Spec is valid: <path> (content hash <hash>).` and exit 0; IF it has problems THEN THE SYSTEM SHALL print one `<path>: <message>` line per problem to stdout and exit 2 with `Error: <ErrSpecInvalid message>` on stderr. |
| R22 | IF `--file` is blank after trimming, absolute, contains a `..` segment, or does not end in `.yaml` or `.yml` THEN THE SYSTEM SHALL return `ErrInvalidInput` field `file` (exit 2) before reading any file. |
| R23 | IF a `forge spec` sub-command gets a positional argument THEN THE SYSTEM SHALL exit 2 with `ErrInvalidInput` field `arguments`; typed service errors SHALL be returned unchanged so `Execute` prints them once. |
| R24 | WHEN a command prints text that came from the spec file THE SYSTEM SHALL replace every control character (Unicode category Cc) with `?`. |
| R25 | THE SYSTEM SHALL ship the 25 files of §4.6 under `internal/testutil/testdata/specs/` and expose them through `testutil.SpecTestdata`, and each `broken_*.yaml` SHALL produce exactly the result §4.6 lists. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | `spec.yaml` is YAML read and written only in `internal/repositories` with `gopkg.in/yaml.v3`; models carry `yaml` and `json` tags. | decisions.md D01; 05-architecture.md §7 |
| D02 | Strict decoding through S02's shared codec `decodeYAMLStrict` (known fields only, exactly one document, empty input is malformed, duplicate keys and alias bombs malformed); writing through `encodeYAML` (2-space indent). Edges are two-item lists (`[2]string` checks length). A typo like `effect:` must fail loudly instead of being dropped. No second yaml.v3 decoder is written here. | S02 §4.5, R12–R14; .work/S05/research.md R5 |
| D03 | Edges are written only as two-item lists, not the PRD's arrow text; one way to write a thing. | 06-contracts.md §5 S05 (`Edges [][2]string`); AGENTS.md §5; Q01 |
| D04 | The model refines 06-contracts §5 S05 with fields the PRD §7.2 example uses: `trigger.tz`, `on_error.notify`, check `rules` and `on_fail`, `human.{when,channel,timeout}`, `verify.{eval_set,rubric,thresholds,contract_tests}`, `retry.{on,max,backoff,respect_retry_after}`, and the JSON-Schema subset of `schemas`. `NodeVerify.Evals` keeps its Go name and uses YAML key `eval_set`. | PRD §7.2 (architecture.html:504-552); 06-contracts.md §5 S05 |
| D05 | Hash = SHA-256 of Forge canonical JSON (marshal → decode into `any` with `UseNumber` → encode with `SetEscapeHTML(false)` → strip the final newline), 64 lowercase hex, no prefix. Same recipe as S04's `IntentHash`. | .work/S05/research.md R1, R2; PRD §10.6 (bare hex); Q10 |
| D06 | Every user-chosen map key (`in`, `schemas`, schema `properties`, `thresholds`) must be an ASCII identifier, so Go's byte-order key sort equals RFC 8785's order and the hash is portable. | .work/S05/research.md R1 |
| D07 | Validation is structural only. Graph rules (cycles, reachability, upstream bindings, field existence), policy rules (idempotency on external writes, human gates, secret literals, claims, coverage, egress) are lint (S12, S23). Every `lint_*.yaml` file must pass S05 validation so lint specs can test their rule alone. | 08-workflow.md rows S12, S23; SPEC-NOTES S05 |
| D08 | A missing file is exit 3, storage failure exit 1, malformed file exit 2, invalid spec exit 2, bad `--file` exit 2. | 06-contracts.md §3; `internal/apperrors/project_errors.go:22-73` |
| D09 | The repository marks decode failures with its own `repositories.SpecDecodeError`; the service maps it to `ErrSpecMalformed` with `errors.As`. | `internal/repositories/project_repository.go:44-57` (raw errors); S04-intent-contract.md D05 (same pattern); Q08 |
| D10 | The `--file` path guard lives in the service (`guardSpecPath`) because S05 owns no `internal/requests/` file; `LocalFileStore` does not check containment. | 08-workflow.md row S05 (Owns); `internal/storage/local_file_store.go:67-69`; Q06, Q09 |
| D11 | `ValidateSpec` returns problems plus `ErrSpecInvalid`, so `validate` calls one service method and still exits 2. | 06-contracts.md §5 S05; .claude/rules/go-layers.md (`cli` calls one service method) |
| D12 | Cron and time-zone text are checked for shape only (5 fields; `tz` loads with `time.LoadLocation`, not `Local`, no `${`). S10 parses cron (same wave). | 08-workflow.md row S10; .work/S04/research.md R1; Q07 |
| D13 | `retry.backoff` is `exponential`, `fixed` or `none`; timeouts are Go durations > 0; `on_fail` is free text except `route(<node id>)`. | .work/S05/cases.md Q03–Q05 (safe defaults) |
| D14 | The JSON Schema is the published contract for editors and tools; the Go rules of §4.4 are the source of truth; a drift test checks names and enums. | REQ-F04 ("JSON Schema published"); .work/S05/research.md R3, R4 |
| D15 | Commands are constructors that take `services.SpecService`; `forge spec` is a parent with `show`, `validate`, `schema`; wiring registers it (S11). | decisions.md D05; 05-architecture.md §3.4 |
| D16 | Printed text replaces control characters with `?`. | 05-architecture.md §8.2; S03-phase-state-machine.md E20 |
| D17 | S05 defines its own `models.SpecValidationProblem{Path, Message}` instead of S04's `ValidationProblem`, and `ValidateSpec` returns `[]models.SpecValidationProblem`. S04 is in the same wave, so S05 cannot use its type. This overrides the `06-contracts.md` §5 S05 line "`models.ValidationProblem` — defined by S04, reused by S05" (Q13). | SPEC-NOTES S05 ("Own SpecValidationProblem type (S04 same wave)"); 05-architecture.md §3.1 and REVIEWER-BRIEF (no dependency inside a wave) |

## 4. Contracts
The only place in this spec where signatures, formats and exit codes are defined. It refines 06-contracts.md §5 S05.

### 4.1 Models
```go
// internal/models/spec_validation_problem.go
type SpecValidationProblem struct {
    Path    string `json:"path" yaml:"path"`       // e.g. "nodes[2].effects"
    Message string `json:"message" yaml:"message"`
}

// internal/models/workflow_spec.go
const CurrentWorkflowSpecVersion = 1
const DefaultSpecPath = "spec.yaml"
const (
    NodeKindTrigger = "trigger"; NodeKindAction = "action"; NodeKindLLM = "llm"; NodeKindAgent = "agent"
    NodeKindTransform = "transform"; NodeKindCheck = "check"; NodeKindBranch = "branch"; NodeKindMap = "map"
    NodeKindWait = "wait"; NodeKindHuman = "human"; NodeKindStore = "store"
)
const ( NodeEffectNone = "none"; NodeEffectRead = "read"; NodeEffectWrite = "write"; NodeEffectExternalWrite = "external_write" )
const ( NodeReplaySafe = "safe"; NodeReplayUnsafe = "unsafe" )
const ( RetryBackoffExponential = "exponential"; RetryBackoffFixed = "fixed"; RetryBackoffNone = "none" )
const ( SpecTriggerSchedule = "schedule"; SpecTriggerWebhook = "webhook"; SpecTriggerPoll = "poll"; SpecTriggerManual = "manual" )

type WorkflowSpec struct {
    Version int                         `yaml:"version" json:"version"`
    ID      string                      `yaml:"id" json:"id"`
    Intent  string                      `yaml:"intent" json:"intent"`
    Trigger SpecTrigger                 `yaml:"trigger" json:"trigger"`
    Schemas map[string]JSONSchemaSubset `yaml:"schemas,omitempty" json:"schemas,omitempty"`
    Secrets []string                    `yaml:"secrets,omitempty" json:"secrets,omitempty"` // env names only (§14)
    Nodes   []SpecNode                  `yaml:"nodes" json:"nodes"`
    Edges   [][2]string                 `yaml:"edges,omitempty" json:"edges,omitempty"`     // [from, to]
    OnError *SpecErrorPolicy            `yaml:"on_error,omitempty" json:"on_error,omitempty"`
}
type SpecTrigger struct {
    Type     string `yaml:"type" json:"type"`
    Cron     string `yaml:"cron,omitempty" json:"cron,omitempty"`
    Every    string `yaml:"every,omitempty" json:"every,omitempty"`
    Timezone string `yaml:"tz,omitempty" json:"tz,omitempty"`
}
type SpecErrorPolicy struct { Notify string `yaml:"notify,omitempty" json:"notify,omitempty"` }
type SpecNode struct {
    ID             string            `yaml:"id" json:"id"`
    Kind           string            `yaml:"kind" json:"kind"`
    Uses           string            `yaml:"uses,omitempty" json:"uses,omitempty"`
    Effects        string            `yaml:"effects,omitempty" json:"effects,omitempty"`
    Model          string            `yaml:"model,omitempty" json:"model,omitempty"`
    Prompt         string            `yaml:"prompt,omitempty" json:"prompt,omitempty"`
    In             map[string]string `yaml:"in,omitempty" json:"in,omitempty"` // input → "node.out" or "node.out.field"
    Out            NodeOutput        `yaml:"out,omitempty" json:"out,omitempty"`
    Rules          []string          `yaml:"rules,omitempty" json:"rules,omitempty"`
    OnFail         string            `yaml:"on_fail,omitempty" json:"on_fail,omitempty"`
    Human          *HumanGate        `yaml:"human,omitempty" json:"human,omitempty"`
    IdempotencyKey string            `yaml:"idempotency_key,omitempty" json:"idempotency_key,omitempty"`
    Replay         string            `yaml:"replay,omitempty" json:"replay,omitempty"`
    Retry          *RetryPolicy      `yaml:"retry,omitempty" json:"retry,omitempty"`
    RateLimit      string            `yaml:"rate_limit,omitempty" json:"rate_limit,omitempty"` // research://claims/Cnn
    Timeout        string            `yaml:"timeout,omitempty" json:"timeout,omitempty"`
    Tools          []string          `yaml:"tools,omitempty" json:"tools,omitempty"`
    StepCap        int               `yaml:"step_cap,omitempty" json:"step_cap,omitempty"`
    DataEgress     []string          `yaml:"data_egress,omitempty" json:"data_egress,omitempty"`
    Covers         []string          `yaml:"covers,omitempty" json:"covers,omitempty"` // SC ids
    Verify         NodeVerify        `yaml:"verify,omitempty" json:"verify,omitempty"`
}
type NodeOutput struct { Schema string `yaml:"schema,omitempty" json:"schema,omitempty"` }
type HumanGate struct {
    When    string `yaml:"when,omitempty" json:"when,omitempty"`
    Channel string `yaml:"channel,omitempty" json:"channel,omitempty"`
    Timeout string `yaml:"timeout,omitempty" json:"timeout,omitempty"`
}
type RetryPolicy struct {
    On                []string `yaml:"on,omitempty" json:"on,omitempty"` // "429", "5xx", "timeout"
    Max               int      `yaml:"max,omitempty" json:"max,omitempty"`
    Backoff           string   `yaml:"backoff,omitempty" json:"backoff,omitempty"`
    RespectRetryAfter bool     `yaml:"respect_retry_after,omitempty" json:"respect_retry_after,omitempty"`
}
type NodeVerify struct {
    Fixtures      []string           `yaml:"fixtures,omitempty" json:"fixtures,omitempty"`
    Assert        []string           `yaml:"assert,omitempty" json:"assert,omitempty"`
    Evals         string             `yaml:"eval_set,omitempty" json:"eval_set,omitempty"`
    Rubric        string             `yaml:"rubric,omitempty" json:"rubric,omitempty"`
    Thresholds    map[string]float64 `yaml:"thresholds,omitempty" json:"thresholds,omitempty"`
    ContractTests []string           `yaml:"contract_tests,omitempty" json:"contract_tests,omitempty"`
    Mutants       []string           `yaml:"mutants,omitempty" json:"mutants,omitempty"`
    K             int                `yaml:"k,omitempty" json:"k,omitempty"`
}
// JSONSchemaSubset is the part of JSON Schema a node contract may use.
type JSONSchemaSubset struct {
    Type        string                      `yaml:"type" json:"type"` // object array string number integer boolean null
    Description string                      `yaml:"description,omitempty" json:"description,omitempty"`
    Properties  map[string]JSONSchemaSubset `yaml:"properties,omitempty" json:"properties,omitempty"`
    Required    []string                    `yaml:"required,omitempty" json:"required,omitempty"`
    Items       *JSONSchemaSubset           `yaml:"items,omitempty" json:"items,omitempty"`
    Enum        []string                    `yaml:"enum,omitempty" json:"enum,omitempty"`
    Format      string                      `yaml:"format,omitempty" json:"format,omitempty"`
    MinLength   *int                        `yaml:"minLength,omitempty" json:"minLength,omitempty"`
    MaxLength   *int                        `yaml:"maxLength,omitempty" json:"maxLength,omitempty"`
}
// SpecDescription is what `forge spec show` needs.
type SpecDescription struct { Spec *WorkflowSpec; Path, Location, ContentHash string }
```

### 4.2 `spec.yaml` and the repository
The format is the file `x_posting_valid.yaml` of §4.6 (the PRD §7.2 example plus the §8.2 six-node list). It differs from the
PRD text only where the PRD text is a template or shorthand: `tz: ${user.timezone}` → `tz: Europe/London`; the arrow edge list
→ two-item lists; the elided nodes (`…`) written out; `schemas` and `secrets` declared so bindings and references resolve.
A short excerpt:
```yaml
version: 1
id: x-scheduled-posts
intent: .forge/intent.yaml
trigger: { type: schedule, cron: "0 9,13,18 * * 1-5", tz: Europe/London }
nodes:
  - id: publish
    kind: action
    uses: mcp:x/create_post
    effects: external_write
    in: { text: draft.out.text, link: draft.out.link }
    out: { schema: PostResult }
    idempotency_key: "sha256(next_post.out.row_id)"
    replay: unsafe
    retry: { "on": ["429", "5xx"], max: 3, backoff: exponential, respect_retry_after: true }
    rate_limit: research://claims/C7
    timeout: 30s
    covers: [SC1, SC2]
    verify: { contract_tests: [success, 401_reauth, 429_backoff, timeout_no_double_post] }
edges:
  - [approve, publish]
```
```go
// internal/repositories/spec_repository.go
type SpecRepository interface {
    SaveSpec(path string, spec *models.WorkflowSpec) error
    FindSpec(path string) (*models.WorkflowSpec, error) // fs.ErrNotExist when missing; *SpecDecodeError when malformed
    SpecExists(path string) (bool, error)
    StorageLocation(path string) string                // fileStore.RootDirectory() + "/" + path
}
func NewSpecRepository(fileStore storage.FileStore) SpecRepository
// SpecDecodeError says a spec file is not a valid spec document.
type SpecDecodeError struct { Path string; Err error }
func (decodeError *SpecDecodeError) Error() string // "<path>: <reason>"
func (decodeError *SpecDecodeError) Unwrap() error
```
Decode reasons: `errors.Is(err, ErrEmptyYAMLDocument)` (S02) → `the file is empty`; `errors.Is(err, ErrMultipleYAMLDocuments)` (S02) →
`<path> must hold exactly one YAML document`; otherwise the yaml.v3 message from `decodeYAMLStrict` (it carries `line N`). The codec error
stays the `Err` cause. The repository never validates values.

### 4.3 Hash
`SpecHash(spec)`: `json.Marshal(spec)` → decode into `any` with `json.Decoder.UseNumber` → encode with `json.NewEncoder` and
`SetEscapeHTML(false)` → strip the final `\n` → `sha256.Sum256` → `hex.EncodeToString`. Map keys come out byte-sorted; struct
order does not matter; `1.0` and `1` encode the same; a missing and an empty list hash the same (`omitempty`). This is
"Forge canonical JSON" (RFC 8785 shape; differs only in escaping U+2028/U+2029; .work/S05/research.md R1–R2).

### 4.4 Validation rules (order of checking = order of problems)
Header and trigger first, then `schemas` (names sorted), then `secrets`, then each node in file order (rows W12–W33 in row
order), then `edges`. A node with an unknown kind skips W15–W19. Map keys are visited in sorted order so output is stable.

| row | path | problem when | message |
|---|---|---|---|
| W01 | `version` | ≠ 1 | `unsupported spec version <n> (this Forge reads version 1)` |
| W02 | `id` | not `^[a-z0-9][a-z0-9-]*$` or > 60 characters | `id must be lowercase letters, digits and dashes, at most 60 characters` |
| W03 | `intent` | blank | `intent is required (the path of intent.yaml)` |
| W04 | `trigger.type` | not schedule/webhook/poll/manual | `trigger type must be one of schedule, webhook, poll, manual` |
| W05 | `trigger` | schedule without exactly one of `cron`/`every` | `a schedule trigger needs exactly one of cron or every` |
| W06 | `trigger` | poll without `every` or with `cron`; webhook/manual with `cron` or `every` | `a <type> trigger <needs every / takes no cron or every>` |
| W07 | `trigger.cron` | set and not 5 space-separated fields | `cron must have 5 fields (minute hour day month weekday)` |
| W08 | `trigger.tz` | set and (`Local`, contains `${`, or `time.LoadLocation` fails) | `tz must be an IANA time zone such as Europe/London` |
| W09 | `schemas.<name>` / `…properties.<name>` | name not `^[A-Za-z_][A-Za-z0-9_]*$` | `schema and property names must be ASCII identifiers` |
| W10 | `schemas.<name>.type` (and nested) | not object/array/string/number/integer/boolean/null | `type must be one of object, array, string, number, integer, boolean, null` |
| W11 | `schemas.<name>.required[i]` / `.items` / `.minLength` | required name not in properties; items on non-array; negative length; min > max | `required field "<f>" is not in properties` / `items is only for arrays` / `lengths must be 0 or more and minLength ≤ maxLength` |
| W12 | `secrets[i]` | blank | `secret name is empty` |
| W13 | `nodes` | empty | `at least one node is required` |
| W14 | `nodes[i].id` | not `^[a-z][a-z0-9_]*$`; or repeats an earlier id | `node id must match [a-z][a-z0-9_]*` / `node id "<id>" is used twice` |
| W15 | `nodes[i].kind` | unknown | `kind must be one of trigger, action, llm, agent, transform, check, branch, map, wait, human, store` |
| W16 | `nodes[i].effects` | set and unknown; or blank on action/agent | `effects must be one of none, read, write, external_write` / `an <kind> node needs effects` |
| W17 | `nodes[i].uses` | action and blank | `an action node needs uses` |
| W18 | `nodes[i].prompt` / `nodes[i].out.schema` | llm and blank | `an llm node needs a prompt` / `an llm node needs out.schema` |
| W19 | `nodes[i].tools` / `nodes[i].step_cap` / `nodes[i].rules` / `nodes[i].human.channel` | agent without tools or step_cap < 1; check without rules; human without `human.channel` | `an agent node needs tools` / `an agent node needs step_cap of at least 1` / `a check node needs rules` / `a human node needs human.channel` |
| W20 | `nodes[i].in.<key>` | key not an ASCII identifier | `input names must be ASCII identifiers` |
| W21 | `nodes[i].in.<key>` | value not `^[a-z][a-z0-9_]*\.out(\.[A-Za-z_][A-Za-z0-9_]*)*$` | `binding must look like <node>.out or <node>.out.<field>` |
| W22 | `nodes[i].in.<key>` | well-formed, node does not exist | `binding names unknown node "<id>"` |
| W23 | `nodes[i].out.schema` | set and not in `schemas` | `schema "<name>" is not defined in schemas` |
| W24 | `nodes[i].replay` | set and not safe/unsafe | `replay must be safe or unsafe` |
| W25 | `nodes[i].retry.max` / `.backoff` / `.on[j]` | max < 0; backoff set and unknown; blank entry | `retry max cannot be negative` / `backoff must be one of exponential, fixed, none` / `retry event is empty` |
| W26 | `nodes[i].rate_limit` | set and not `^research://claims/C[1-9][0-9]*$` | `rate_limit must cite a research claim like research://claims/C7` |
| W27 | `nodes[i].timeout` / `nodes[i].human.timeout` | set and not a Go duration > 0 | `timeout must be a duration such as 30s or 4h` |
| W28 | `nodes[i].covers[j]` | not `^SC[1-9][0-9]*$` | `covers must list success criteria like SC1` |
| W29 | `nodes[i].on_fail` | `route(<x>)` and `<x>` is not a node id | `on_fail routes to unknown node "<x>"` |
| W30 | `nodes[i].step_cap` / `nodes[i].verify.k` | negative | `<field> cannot be negative` |
| W31 | `nodes[i].verify.thresholds.<key>` | key not an ASCII identifier; value NaN or outside 0..1 | `threshold names must be ASCII identifiers` / `threshold must be between 0 and 1` |
| W32 | `nodes[i].tools[j]` / `rules[j]` / `data_egress[j]` / `verify.<list>[j]` | blank | `entry is empty` |
| W33 | `edges[i][0]` / `edges[i][1]` | names a node that does not exist | `edge names unknown node "<id>"` |

### 4.5 Service and errors
```go
// internal/services/spec_service.go
type SpecService interface {
    GetSpec(path string) (*models.WorkflowSpec, error)                    // ErrInvalidInput(file) | ErrSpecNotFound | ErrLoadingSpec | ErrSpecMalformed
    DescribeSpec(path string) (models.SpecDescription, error)              // as GetSpec, plus ErrSpecUnhashable
    ValidateSpec(path string) ([]models.SpecValidationProblem, error)      // as GetSpec; problems ⇒ ErrSpecInvalid
    CheckSpec(spec *models.WorkflowSpec) []models.SpecValidationProblem    // pure rule run (S38 checks variants before saving)
    SpecHash(spec *models.WorkflowSpec) (string, error)                    // ErrSpecUnhashable
    SchemaJSON() []byte                                                   // assets.WorkflowSpecSchemaJSON
}
func NewSpecService(specRepository repositories.SpecRepository, logger *slog.Logger) SpecService
// "" means models.DefaultSpecPath for GetSpec, DescribeSpec and ValidateSpec.
```
| error (`internal/apperrors/spec_errors.go`) | fields | exit | ErrorCode | message |
|---|---|---|---|---|
| `ErrSpecNotFound` | `Location` | 3 | `spec_not_found` | `no workflow spec at <location> (run "forge design" first)` |
| `ErrLoadingSpec` | `Err` (Unwrap) | 1 | `spec_load_failed` | `could not load the workflow spec: <err>` |
| `ErrSavingSpec` | `Err` (Unwrap) | 1 | `spec_save_failed` | `could not save the workflow spec: <err>` (used by S38) |
| `ErrSpecMalformed` | `Location`, `Err` (Unwrap) | 2 | `spec_malformed` | `the workflow spec at <location> is not valid YAML for this Forge: <err>` |
| `ErrSpecInvalid` | `Path`, `ProblemCount` | 2 | `spec_invalid` | `<path> has <n> problem(s); fix them and run "forge spec validate" again` |
| `ErrSpecUnhashable` | `Err` (Unwrap) | 2 | `spec_unhashable` | `could not compute the spec content hash: <err>` |
Bad `--file` uses the existing `apperrors.NewErrInvalidInput("file", <reason>)` (`internal/apperrors/validation_errors.go:12`).

### 4.6 Test data (`internal/testutil/testdata/specs/`, copied byte for byte from `docs/features/002-forge-v1/specs/.work/S05/appendix/testdata/`)
| file | change from `x_posting_valid.yaml` | expected result |
|---|---|---|
| `x_posting_valid.yaml` | — (PRD §7.2 + §8.2 six nodes) | loads; 0 problems |
| `x_posting_valid_reordered.yaml` | keys reordered, block/flow style changed, `schema_valid: 1` instead of `1.0` | 0 problems; same hash as valid |
| `x_posting_v2_linkedin.yaml` | PRD §8.2 change: draft prompt `@4`, new `publish_linkedin` external_write node | 0 problems; different hash (S52 input) |
| `broken_empty.yaml` | only a comment | `ErrSpecMalformed`, `the file is empty` |
| `broken_not_yaml.yaml` | unclosed flow sequence | `ErrSpecMalformed` with `line` |
| `broken_two_documents.yaml` | a second `---` document | `ErrSpecMalformed`, `exactly one YAML document` |
| `broken_unknown_field.yaml` | `effect: read` (typo) on the only node | `ErrSpecMalformed`, `field effect not found` |
| `broken_version.yaml` | `version: 2` | 1 problem: W01 |
| `broken_duplicate_node_id.yaml` | a 7th node with id `draft` | 1 problem: `nodes[6].id` W14 |
| `broken_unknown_kind.yaml` | `guard` kind `guardrail` | 1 problem: `nodes[2].kind` W15 |
| `broken_unknown_effect.yaml` | `next_post` effects `delete` | 1 problem: `nodes[0].effects` W16 |
| `broken_missing_kind_fields.yaml` | `draft` without prompt, `publish` without uses | 2 problems: `nodes[1].prompt` W18, `nodes[4].uses` W17 |
| `broken_bindings.yaml` | `draft.in.row: ghost.out`, `publish.in.text: draft.text` | 2 problems: `nodes[1].in.row` W22, `nodes[4].in.text` W21 |
| `broken_edge_unknown_node.yaml` | edge `[record, archive]` | 1 problem: `edges[5][1]` W33 |
| `broken_field_values.yaml` | trigger cron + every; `PostRow.status` type `text`; `rubric_pass: 1.5`; publish replay `maybe`, backoff `linear`, rate_limit `research://claims/x-post-limits`, timeout `soon`, covers `S1` | 8 problems in this order: `trigger` W05, `schemas.PostRow.properties.status.type` W10, `nodes[1].verify.thresholds.rubric_pass` W31, `nodes[4].replay` W24, `nodes[4].retry.backoff` W25, `nodes[4].rate_limit` W26, `nodes[4].timeout` W27, `nodes[4].covers[0]` W28 |
| `lint_l0_01_cycle.yaml` | edge `[record, next_post]` | 0 problems (S12 L0-01) |
| `lint_l0_01_unreachable.yaml` | extra node `archive` with no edges | 0 problems (S12 L0-01) |
| `lint_l0_02_binding_not_upstream.yaml` | `draft.in.row: publish.out` | 0 problems (S12 L0-02) |
| `lint_l0_02_unknown_field.yaml` | `publish.in.text: draft.out.body` | 0 problems (S12 L0-02) |
| `lint_l0_03_external_write_unprotected.yaml` | publish without idempotency_key, replay, retry | 0 problems (S23) |
| `lint_l0_04_missing_human_gate.yaml` | `approve` node removed | 0 problems (S23) |
| `lint_l0_05_literal_secret.yaml` | `secrets` holds an obviously fake key literal `sk-ant-FAKE-0000-NOT-A-REAL-KEY-0000` | 0 problems (S23 / S13) |
| `lint_l0_06_rate_limit_unknown_claim.yaml` | `rate_limit: research://claims/C99` | 0 problems (S23) |
| `lint_l0_07_criterion_uncovered.yaml` | `draft` without covers | 0 problems (S23) |
| `lint_l0_09_egress_undeclared.yaml` | publish without data_egress | 0 problems (S23) |
```go
// internal/testutil/spec_fakes.go
//go:embed testdata/specs/*.yaml
var specTestdataFiles embed.FS
// SpecTestdata returns one test-data file by name (for example "x_posting_valid.yaml"); a missing name fails the test.
func SpecTestdata(t *testing.T, fileName string) []byte
// NewMemoryStoreWithSpec returns a memory FileStore holding that test-data file at path.
func NewMemoryStoreWithSpec(t *testing.T, fileName string, path string) storage.FileStore
type UnreadableSpecFileStore struct { storage.FileStore } // SpecExists true, ReadFile → ErrDiskFull
```

### 4.7 Commands, DTO and mapper
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge spec` | — | — | Cobra help listing `show`, `validate`, `schema` | 0 |
| `forge spec show` | none | `--file string` (default `spec.yaml`), `--json` | text block below, or `dtos.SpecDTO` JSON | 0, 1, 2, 3 |
| `forge spec validate` | none | `--file string` (default `spec.yaml`) | `Spec is valid: <path> (content hash <hash>).` or `<path>: <message>` lines | 0, 1, 2, 3 |
| `forge spec schema` | none | — | the embedded JSON Schema, unchanged | 0, 2 |

`show` text (labels padded to 10 columns; one line per node: two spaces, id, kind, effects or `none`, then `uses` when set):
```
Spec:     /work/.forge/spec.yaml
ID:       x-scheduled-posts (version 1)
Intent:   .forge/intent.yaml
Trigger:  schedule 0 9,13,18 * * 1-5 (Europe/London)
Nodes:    6
  next_post action read mcp:google-sheets/read_rows
  draft llm none
  guard check none
  approve human none
  publish action external_write mcp:x/create_post
  record action write mcp:google-sheets/update_row
Edges:    5
Hash:     <64 hex>
```
```go
// internal/dtos/spec_dto.go
type SpecDTO struct {
    Location        string        `json:"location"`
    Path            string        `json:"path"`
    ID              string        `json:"id"`
    Version         int           `json:"version"`
    Intent          string        `json:"intent"`
    TriggerType     string        `json:"trigger_type"`
    TriggerCron     string        `json:"trigger_cron"`
    TriggerEvery    string        `json:"trigger_every"`
    TriggerTimezone string        `json:"trigger_tz"`
    Nodes           []SpecNodeDTO `json:"nodes"`
    Edges           [][2]string   `json:"edges"`
    Secrets         []string      `json:"secrets"` // names only, never values
    ContentHash     string        `json:"content_hash"`
}
type SpecNodeDTO struct { ID, Kind, Effects, Uses string }          // json: id, kind, effects ("none" when blank), uses
type SpecValidationProblemDTO struct { Path, Message string }      // json: path, message
// internal/mappers/spec_mapper.go
func ToSpecDTO(description models.SpecDescription) dtos.SpecDTO
func ToSpecValidationProblemDTOs(problems []models.SpecValidationProblem) []dtos.SpecValidationProblemDTO
// private: specPrintableText (Cc → "?")
// internal/cli/spec_command.go
func newSpecCommand(specService services.SpecService) *cobra.Command // parent; adds show, validate, schema
// internal/assets/workflow_spec_schema_assets.go
//go:embed schemas/workflow-spec.schema.json
var WorkflowSpecSchemaJSON []byte // copied from .work/S05/appendix/workflow-spec.schema.json
```

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/spec_validation_problem.go | new | model | `SpecValidationProblem` | internal/models/project_state.go |
| 2 | internal/models/workflow_spec.go | new | model | §4.1 structs and constants | internal/models/project_state.go |
| 3 | internal/apperrors/spec_errors.go | new | errors | six errors of §4.5 | internal/apperrors/project_errors.go |
| 4 | internal/assets/schemas/workflow-spec.schema.json | new | asset | copy of `.work/S05/appendix/workflow-spec.schema.json` | — |
| 5 | internal/assets/workflow_spec_schema_assets.go | new | asset | `//go:embed` → `WorkflowSpecSchemaJSON` | — |
| 6 | internal/testutil/testdata/specs/*.yaml | new | test data | the 25 files of §4.6, byte for byte | `.work/S05/appendix/testdata/` |
| 7 | internal/testutil/spec_fakes.go | new | test helper | `SpecTestdata`, `NewMemoryStoreWithSpec`, `UnreadableSpecFileStore` | internal/testutil/testutil.go |
| 8 | internal/repositories/spec_repository.go | new | repository | §4.2 strict decode with S02's `decodeYAMLStrict`, write with `encodeYAML`, `SpecDecodeError` | internal/repositories/project_repository.go, internal/repositories/yaml_codec.go (S02) |
| 9 | internal/services/spec_service_hash.go | new | service | `SpecHash`, `canonicalSpecJSON` (§4.3) | — |
| 10 | internal/services/spec_service_rules.go | new | service | W01–W11 header/trigger/schema rules | internal/services/project_service_guards.go |
| 11 | internal/services/spec_service_node_rules.go | new | service | W12–W33 node, list and edge rules (each ≤ 40 lines) | internal/services/project_service_guards.go |
| 12 | internal/services/spec_service_guards.go | new | service | `guardSpecPath`, `guardSpecExists`, `loadSpec` (maps errors, logs) | internal/services/project_service_guards.go |
| 13 | internal/services/spec_service.go | new | service | interface, constructor, six methods; logs `spec validated` with `path` and `problems` at info | internal/services/project_service.go |
| 14 | internal/dtos/spec_dto.go | new | dto | §4.7 DTOs | internal/dtos/project_status_dto.go |
| 15 | internal/mappers/spec_mapper.go | new | mapper | `ToSpecDTO`, `ToSpecValidationProblemDTOs`, `specPrintableText`, non-nil lists | internal/mappers/project_mapper.go |
| 16 | internal/cli/spec_command.go | new | cli | parent + `show`, `validate`, `schema`; `requireNoSpecArguments` → `ErrInvalidInput{Field: "arguments"}` | internal/cli/init_command.go, status_command.go |
| 17 | tests (rows of §7) | new | tests | `internal/repositories/spec_repository_test.go`, `internal/services/spec_service*_test.go`, `internal/mappers/spec_mapper_test.go`, `internal/cli/spec_command_test.go` | internal/services/project_service_test.go |
| 18 | docs/features/002-forge-v1/built/S05-workflow-spec.md | new | docs | what was built, by layer | docs/features/001-project-init/ |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | no `spec.yaml` | `show`/`validate` exit 3, `Error: no workflow spec at …/spec.yaml (run "forge design" first)`; nothing created |
| E02 | empty or comment-only file | exit 2 `spec_malformed`, `the file is empty` |
| E03 | typo `effect:` | exit 2, reason has `line N: field effect not found` |
| E04 | duplicate key `version` | exit 2, `already defined at line N` |
| E05 | edge `[a, b, c]` or `[a]` | exit 2, `want 2 elements` |
| E06 | second `---` document | exit 2 |
| E07 | `nodes: [~]` (a null node) | loads; W14 `node id must match …` and W15 at `nodes[0]` |
| E08 | `version: 2` | not malformed: one problem W01, exit 2 |
| E09 | unknown kind plus missing prompt | only W15 for that node (kind rules skipped) |
| E10 | `retry: { on: [429] }` (number) | decodes to `"429"`; same hash as `"429"` |
| E11 | `thresholds: { schema_valid: .nan }` | W31; `show` exits 2 `spec_unhashable` |
| E12 | unicode in a prompt path or `when` text | allowed and printed unchanged; non-ASCII `in` key → W20 |
| E13 | `\x1b` inside `uses` | printed as `?` in text and JSON |
| E14 | `--file ../outside.yaml`, `/tmp/spec.yaml`, `spec.json`, `"  "` | exit 2 `invalid file: …`; no read happens |
| E15 | `--file "variants/a/spec.yaml"` and `--file "my specs/spec.yml"` | accepted; read from the forge folder |
| E16 | `forge spec show extra` | exit 2 `invalid arguments: forge spec show takes no arguments` |
| E17 | `forge spec schema` with no project | exit 0, schema bytes printed |
| E18 | `validate` run twice | same output and exit code; file never written |
| E19 | storage read fails after the file exists | exit 1 `spec_load_failed`, logged, cause `testutil.ErrDiskFull` |
| E20 | `SaveSpec` with a failing `WriteFile` | returns `testutil.ErrDiskFull`; earlier bytes unchanged |
| E21 | `schemas: { "Post Row": … }` | W09 at `schemas.Post Row` |
| E22 | same spec, keys reordered, comments, `1.0` vs `1` | same `SpecHash` |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R25 | unit | TestSpecTestdataHasEveryFileOfTheTable | internal/services/spec_service_testdata_test.go | the 25 names of §4.6 load through `testutil.SpecTestdata` |
| T02 | R01 | unit | TestFindSpecReadsTheXPostingExample | internal/repositories/spec_repository_test.go | node ids/kinds in order, publish retry/replay/rate_limit/timeout, draft thresholds and k, trigger tz, 3 schemas, 5 edges |
| T03 | R02 | unit | TestSaveSpecThenFindSpecReturnsTheSameSpec | internal/repositories/spec_repository_test.go | round trip of the valid and v2 files; written YAML has `edges:` as two-item lists |
| T04 | R05 | unit | TestFindSpecRejectsMalformedFiles | internal/repositories/spec_repository_test.go | table: four `broken_*` malformed files of §4.6 + E04, E05 → `*repositories.SpecDecodeError` with the reason |
| T05 | R06 | unit | TestSaveSpecReturnsTheStorageErrorAndKeepsTheOldFile | internal/repositories/spec_repository_test.go | E20 |
| T06 | R16 | unit | TestSpecHashIsTheSameForTheReorderedExample | internal/services/spec_service_hash_test.go | valid vs reordered equal; 64 lowercase hex; E10 |
| T07 | R16 | unit | TestSpecHashChangesWhenAnyValueChanges | internal/services/spec_service_hash_test.go | table: a node id, an edge, a threshold, a schema maxLength, v2 file → different hashes |
| T08 | R17 | unit | TestSpecHashReturnsUnhashableForNaNThreshold | internal/services/spec_service_hash_test.go | E11 → `ErrSpecUnhashable`, exit 2 |
| T09 | R07 | unit | TestCheckSpecAcceptsTheValidAndLintFixtures | internal/services/spec_service_rules_test.go | table over the 3 valid and 10 `lint_*` files → 0 problems |
| T10 | R09 | unit | TestCheckSpecReportsHeaderAndTriggerProblems | internal/services/spec_service_rules_test.go | table W01–W08 incl. `broken_version.yaml` |
| T11 | R14 | unit | TestCheckSpecReportsSchemaProblems | internal/services/spec_service_rules_test.go | table W09–W11 incl. E21 |
| T12 | R10 | unit | TestCheckSpecReportsNodeIdKindAndEffectProblems | internal/services/spec_service_rules_test.go | W13–W16 incl. duplicate id, unknown kind, unknown effect files, E07, E09 |
| T13 | R11 | unit | TestCheckSpecReportsMissingFieldsPerKind | internal/services/spec_service_rules_test.go | table over action, llm, agent, check, human + `broken_missing_kind_fields.yaml` |
| T14 | R12 | unit | TestCheckSpecReportsBindingAndOutputProblems | internal/services/spec_service_rules_test.go | W20–W23 incl. `broken_bindings.yaml`, E12 |
| T15 | R13 | unit | TestCheckSpecReportsReliabilityAndVerifyProblems | internal/services/spec_service_rules_test.go | W24–W31; `broken_field_values.yaml` gives exactly the 8 problems of §4.6 in order |
| T16 | R15 | unit | TestCheckSpecReportsEdgeAndBlankListProblems | internal/services/spec_service_rules_test.go | W12, W32, W33 incl. `broken_edge_unknown_node.yaml` |
| T17 | R07, R08 | unit | TestValidateSpecReturnsProblemsWithInvalidError | internal/services/spec_service_test.go | valid → nil, nil; `broken_missing_kind_fields.yaml` → 2 problems + `ErrSpecInvalid{ProblemCount: 2}`, exit 2 |
| T18 | R03 | unit | TestSpecServiceReturnsNotFoundWhenThereIsNoSpec | internal/services/spec_service_test.go | Get/Describe/Validate → exit 3; store still empty |
| T19 | R04 | unit | TestSpecServiceReturnsLoadingErrorWhenStorageFails | internal/services/spec_service_test.go | `UnreadableSpecFileStore` → `ErrLoadingSpec`, `errors.Is(err, testutil.ErrDiskFull)` |
| T20 | R05 | unit | TestSpecServiceReturnsMalformedForBadYAML | internal/services/spec_service_test.go | `broken_unknown_field.yaml` → `ErrSpecMalformed`, exit 2, message has location and `line` |
| T21 | R22 | unit | TestSpecServiceRejectsUnsafeFilePaths | internal/services/spec_service_test.go | E14 table → `ErrInvalidInput` field `file`; E15 accepted; `""` means `spec.yaml` |
| T22 | R18 | unit | TestWorkflowSpecSchemaMatchesTheModel | internal/services/spec_service_schema_test.go | parses; `$schema` 2020-12; `$id`; node property names, kind/effects/replay/backoff/trigger enums equal hand-written §4.1 lists; every object has `additionalProperties: false` |
| T23 | R24 | unit | TestToSpecDTOReplacesControlCharacters | internal/mappers/spec_mapper_test.go | E13; blank effects → `none`; nil lists → `[]` |
| T24 | R20 | command | TestSpecShowPrintsTheSpec | internal/cli/spec_command_test.go | §4.7 block for the valid file; `--json` unmarshals into `dtos.SpecDTO` with 6 nodes, stderr empty |
| T25 | R21 | command | TestSpecValidatePrintsOKOrProblems | internal/cli/spec_command_test.go | valid → OK line, exit 0; `broken_bindings.yaml` via `--file` → 2 lines, exit 2; E18 |
| T26 | R19 | command | TestSpecSchemaPrintsTheEmbeddedSchema | internal/cli/spec_command_test.go | stdout equals `assets.WorkflowSpecSchemaJSON` on an empty store (E17) |
| T27 | R22, R23, R03, R05 | command | TestSpecCommandsExitCodesOnErrors | internal/cli/spec_command_test.go | table: no file → 3; malformed → 2; `--file ../x.yaml` → 2; extra argument → 2 (E16); unreadable → 1 |
| T28 | R20, R21 | e2e (handed to wire-wave-1) | TestUserCanShowAndValidateTheXPostingSpec | tests/e2e/wave_01_e2e_test.go (S11) | real binary: copy `x_posting_valid.yaml` to `FORGE_DIR/spec.yaml`; `spec show` exit 0 lists 6 nodes; `spec validate` exit 0; bytes unchanged |
| T29 | R19, R21 | e2e (handed to wire-wave-1) | TestSpecSchemaAndValidateExitCodesWithTheRealBinary | tests/e2e/wave_01_e2e_test.go (S11) | `spec schema` output parses as JSON; `spec validate --file broken.yaml` exit 2; no spec → exit 3 |

## 8. Out of scope
- Wiring (S11, wire-wave-1): build `repositories.NewSpecRepository(fileStore)` and `services.NewSpecService(specRepository, appLogger)`
  in `internal/app/app.go`, expose `SpecService services.SpecService` on `App`, and register `newSpecCommand(application.SpecService)`
  in `internal/cli/root_command.go`. S11 also adds rows T28–T29.
- Graph and policy lint rules (S12, S23), cost rules (S22), design variants and their review (S38, S32), spec diff (S52).
- Parsing cron and `every` text (S10); resolving `intent:` or `prompt:` paths; checking that `uses` names a real connector.
- Validating files against the JSON Schema at run time (no schema validator in the standard library; ADR 0002).
- Merging `SpecValidationProblem` with S04's `ValidationProblem` (a later spec may alias them).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Accept the PRD's arrow edges (`next_post→draft`) too? | No: two-item lists only (D03). |
| Q02 | Do branch, map, wait, store, trigger and transform nodes need kind-specific fields in v1? | None beyond the common fields; their verify blocks carry the tests. |
| Q03 | What grammar does `on_fail` have? | Free text, except `route(<node id>)` whose target must exist (W29). |
| Q04 | Which `retry.backoff` values exist? | `exponential`, `fixed`, `none`. |
| Q05 | What format do timeouts use? | Go durations > 0 (`30s`, `4h`). |
| Q06 | May `--file` point outside the forge folder? | No (R22); variants live in `variants/<x>/spec.yaml` inside it. |
| Q07 | Should S05 parse cron and check `tz` deeply? | Shape only (W07, W08); S10 owns cron. |
| Q08 | Typed apperror from the repository, or a repository-local decode error? | `SpecDecodeError` in repositories (D09), like S04's `IntentDecodeError`. |
| Q09 | Where does the `--file` shape check live without a request file? | In the service guard `guardSpecPath` (D10). |
| Q10 | Hash text format? | 64 lowercase hex, no prefix (D05). |
| Q11 | Should `secrets` entries be checked as env names (`^[A-Z][A-Z0-9_]*$`)? | Not in S05: a literal secret is S23's L0-05 lint, and its fixture must pass S05 validation. |
| Q12 | The top-level `trigger` is not a node; does S12 L0-01 expect a `kind: trigger` node? | S05 keeps the PRD shape (no trigger node in the example); S12 treats nodes without incoming edges as fed by the trigger. |
| Q13 | `06-contracts.md` §5 S05 still says `ValidateSpec(path) ([]models.ValidationProblem, error)` with S04's type. | S05 uses `SpecValidationProblem` (D17); the contracts row is stale and is corrected by the RFC/closeout pass (06 files are not edited by specs). S04 Q09 already notes a later alias. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
go test -run 'Spec' ./internal/...
make verify
```

## 11. Research notes
See `.work/S05/research.md`.
- Canonical JSON follows the RFC 8785 shape with Go's encoder; ASCII map keys keep the sort order portable (R1, R2 → D05, D06).
- `$schema` 2020-12, URN `$id`, `$defs`, `additionalProperties: false` (R3, R4 → D14).
- yaml.v3 `KnownFields(true)`, one-document check, empty input and `[2]string` length check (R5 → D02).
- Arrow edges rejected to keep one way to write edges (Q01).
