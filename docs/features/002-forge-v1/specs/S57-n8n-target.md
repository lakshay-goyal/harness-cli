# S57 · n8n workflow JSON compile target

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 7 · **Depends on:** S05, S34
- **Requirements covered:** REQ-F14
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §8 (compile targets table) lists "n8n workflow JSON" for non-developers who want a visual editor and n8n's
connector library, and says "Pinned node data enables mocked runs". PRD §17 F14 makes n8n and Agent SDK targets a
"Should". S34 built `forge compile` with one target, `typescript`, behind the `CompileTarget` interface
(S34-ts-compiler-scaffold.md:146-149); `forge compile --target n8n` exits 2 with `unknown compile target "n8n"`
(S34 E01). 05-architecture.md §3 rule 7 says S57 adds the n8n target and wiring registers it.

This spec adds the `n8n` target. It turns a valid `WorkflowSpec` into an importable n8n workflow file, a second
copy with pinned data for mocked manual runs, and a compile report that says, node by node, what maps cleanly,
what the user must finish in the n8n editor, which credentials to create, and which Forge guarantees n8n does
not keep. Constructs n8n cannot express faithfully stop the compile with every reason listed.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `NewN8nTarget(nodeTypesJSON, hashSpec)` is called THE SYSTEM SHALL decode the node-type catalog (§4.3) and return a `CompileTarget` whose `Name()` is `n8n`; IF the JSON does not decode, its `schema_version` is not 1, or any of the nine required keys of §4.3 is missing or has a blank `type` or a `type_version` ≤ 0 THEN it SHALL return `ErrN8nNodeTypesInvalid` (exit 1) naming the problem. |
| R02 | WHEN `Compile(spec, intent, out)` finds unsupported constructs (§4.5) THE SYSTEM SHALL return `ErrN8nConstructsUnsupported` (exit 2) listing every problem in the §4.5 order, and SHALL write no file. |
| R03 | WHEN `Compile` succeeds THE SYSTEM SHALL write exactly `n8n/compile-report.json`, `n8n/workflow.json` and `n8n/workflow.mock.json`, in that (byte) order, each with one `out.WriteFile` call holding two-space-indented JSON and a final newline. |
| R04 | WHEN `Compile` succeeds THE SYSTEM SHALL return a `CompileResult` with `Target` `n8n`, `OutDirectory` = `out.RootDirectory()`, `Files` = the three paths in byte order, `TemplatedFiles` 3, `LLMFiles` 0, empty non-nil `LLMOwnedFiles` and `KeptFiles`, `SpecHash` from `hashSpec`, and `Checked` false. |
| R05 | IF `hashSpec` returns an error THEN `Compile` SHALL return it unchanged and write nothing; IF a write fails THEN it SHALL return `ErrWritingCompiledProject` (S34, exit 1) with that path, and the files already written stay. |
| R06 | WHEN the workflow is built THE SYSTEM SHALL set `name` to the spec id, add one n8n node per spec node (plus the trigger node and one chat-model sub-node per `llm` node), and give every node `id`, `name`, `type`, `typeVersion`, `position` and `parameters` (§4.2). |
| R07 | WHEN the spec has a node of kind `trigger` THE SYSTEM SHALL use it as the n8n trigger node with its spec id as name; otherwise it SHALL add a trigger node named `Trigger`. The trigger node's type and parameters SHALL follow the spec's top-level `trigger` (§4.4 rows 1–3). |
| R08 | WHEN the trigger time zone is known (spec `trigger.tz`, else the intent's `owner_timezone`) THE SYSTEM SHALL write it to `settings.timezone`; WHEN neither is set it SHALL leave it out and add the report note `no time zone in the spec or intent; n8n will use its instance time zone`. |
| R09 | WHEN each non-trigger node is mapped THE SYSTEM SHALL use the n8n node, parameters, credentials and status of its kind's row in §4.4. |
| R10 | WHEN an `action` node's connector (from `uses: mcp:<connector>/<operation>`) is in the catalog's `connectors` THE SYSTEM SHALL use that n8n node with an empty parameter object and a credential reference; otherwise it SHALL use the HTTP Request node with `method` `GET` (effects `none`/`read`/empty) or `POST` (`write`/`external_write`) and an empty `url`. |
| R11 | WHEN a node needs a credential THE SYSTEM SHALL reference it as `{"<credential type>": {"id": null, "name": "forge <connector>"}}` (`forge anthropic` for chat models) and list it once in the report's `credentials` with the sorted ids of the nodes that use it; THE SYSTEM SHALL never write a secret value, an `Authorization` header or a token into any output. |
| R12 | WHEN connections are built THE SYSTEM SHALL key them by source node name, put every spec edge `[from, to]` as `{"node": to, "type": "main", "index": 0}` in output 0 of `from` (in spec edge order, no duplicates), connect the trigger to every root (a non-trigger node with no incoming edge, in spec order), and connect each chat-model sub-node to its `llm` node with type `ai_languageModel`. |
| R13 | WHEN positions are assigned THE SYSTEM SHALL place each node at `[250 + 250·depth, 300 + 300·row]`, where depth is the longest path from the trigger (trigger 0) and row is the node's index among the nodes of that depth in spec order, and each chat-model sub-node at its `llm` node's position plus `[0, 150]`. |
| R14 | WHEN ids are assigned THE SYSTEM SHALL derive each node `id` (and the webhook trigger's `webhookId`) from SHA-256 of `forge-n8n:<spec id>:<node name>` (`forge-n8n-webhook:<spec id>`), formatted as lowercase `8-4-4-4-12` hex, so the same spec always gives the same ids. |
| R15 | WHEN `workflow.mock.json` is built THE SYSTEM SHALL equal `workflow.json` plus a `pinData` object with, for every n8n node except the trigger and the chat-model sub-nodes, one item `{"json": <sample>}` where the sample comes from the node's `out.schema` by the §4.6 rules; `workflow.json` SHALL have no `pinData` key. |
| R16 | WHEN a spec node sets `idempotency_key`, `retry`, `rate_limit` or `data_egress` THE SYSTEM SHALL add the matching §4.7 note to that node's report entry and to the n8n node's `notes`; and the report SHALL always carry the spec-level notes of §4.7 (verification, one per secret name). |
| R17 | WHEN a `check` or `transform` node is mapped THE SYSTEM SHALL write a Code node whose `jsCode` is the §4.4 stub that throws until the user writes the logic, with the node's rules embedded only as JSON string literals. |
| R18 | WHEN a `wait` node has a `timeout` that parses as a Go duration THE SYSTEM SHALL set `amount` and `unit` to the largest of `days`, `hours`, `minutes`, `seconds` that divides it exactly (status `mapped`); otherwise it SHALL set no parameters and status `needs_setup` with the note `set how long to wait in n8n`. |
| R19 | THE SYSTEM SHALL be deterministic: the same spec, intent and catalog SHALL give byte-identical files and an equal `CompileResult` on every run; no output SHALL contain a time, a random value or a machine path. |
| R20 | WHEN the golden tests run THE SYSTEM SHALL produce exactly the files under `internal/services/testdata/golden/n8n/<case>/` for the cases `x_posting` and `supported_kinds`, and `-update` (S34's test flag) SHALL rewrite them. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The target implements S34's `CompileTarget` unchanged and is registered by wiring. It needs no Node: S34's `CompileService` runs the Node check by target name only. | 06-contracts.md §5 (S26/S27/S34/S35 block); S34-ts-compiler-scaffold.md:75 (D16); 05-architecture.md §3 rule 7 |
| D02 | The target trusts S34's `CompileService` to reject missing, malformed or invalid specs before calling it, and only checks what is n8n-specific. | S34-ts-compiler-scaffold.md:26-27 (R05, R06) |
| D03 | Node shape mirrors n8n's `INode`: `id`, `name`, `type`, `typeVersion` (number), `position` (two numbers), `parameters`, optional `credentials`, `webhookId`, `notes`. | research.md item 3 (`packages/workflow/src/interfaces.ts`); item 2 (required node fields) |
| D04 | `connections` is keyed by source node **name**, each output a list of `{node, type, index}`. Node name = spec node id, unique by S05 and lowercase, so the added names `Trigger` and `<id> model` (capital letter / space) can never collide. | research.md items 2, 3; 06-contracts.md §8 (node ids `[a-z][a-z0-9_]*`) |
| D05 | Credentials are references by name with `id: null`; Forge never writes secret values. The report lists each credential the user must create. | research.md items 1, 3 (`INodeCredentialsDetails{id: string \| null, name}`); 05-architecture.md §8 (secrets are references); PRD §14 |
| D06 | Pinned data lives only in `workflow.mock.json`, as `pinData[<node name>] = [{"json": {…}}]`; the import file has none, so a live import never runs on samples. | PRD §8 ("Pinned node data enables mocked runs"); research.md item 3 (`IPinData`), item 2 (items wrapped under `json`) |
| D07 | n8n node type ids, type versions and credential types live in one embedded catalog `internal/assets/n8n/node_types.json`, each entry with its docs URL. Code never spells a type id. A correction is one asset edit plus `-update`. | research.md "Not verified" note; §9 Q01 |
| D08 | Unsupported constructs stop the compile and list every reason; nothing is written. A workflow that silently does the wrong thing is worse than no workflow. | 05-architecture.md §8 (fail closed); SPEC-NOTES S57 ("unsupported constructs reported") |
| D09 | `agent` nodes are unsupported here: agent-kind work compiles with S58's `agent-sdk` target. `branch` and `map` are unsupported: the spec has no per-edge condition and no item fan-out form n8n nodes can take without guessing. | 08-workflow.md:83 (S58 agent-sdk target); S34-ts-compiler-scaffold.md (map nodes don't fan out, REFINEMENTS S34); §9 Q04 |
| D10 | Only `cron` schedules compile; `every` and `poll` triggers are unsupported. | research.md item 2 + §4.4 row 1 (cron expression parameter); §9 Q05 |
| D11 | Steps n8n can run but Forge cannot fill in (connector operations, prompt text, check logic, data table, approval channel) compile to the right node with status `needs_setup` and an exact note. Code-node stubs throw, so an unfinished workflow fails loudly instead of passing data through. | 05-architecture.md §8 (fail closed); PRD §8 table (non-developers finish in the visual editor) |
| D12 | Forge guarantees that n8n does not keep (idempotency, retry policy, rate limits, egress) are written down per node, plus one spec-level note that Forge's L1–L4 verification covers the TypeScript target only. | PRD §8.1 (idempotency check so a retry never posts twice); research.md item 3 (retry field names not read → not guessed) |
| D13 | Rule text and prompt references are untrusted text; they reach the output only through `encoding/json` string encoding (also inside `jsCode`, as JSON string literals), never by string concatenation into code. | 05-architecture.md §8 (untrusted text is data); S34 E25 (JSON string literals in generated code) |
| D14 | All files are built in memory first, then written in byte order of path with `WriteFile`; a failed write returns S34's `ErrWritingCompiledProject`. | S34-ts-compiler-scaffold.md:33 (R12), :111 |
| D15 | Ids are SHA-256-derived UUID-shaped strings and positions come from the graph, so goldens are stable. | S34-ts-compiler-scaffold.md:35 (R14 deterministic) |
| D16 | Goldens live in `internal/services/testdata/golden/n8n/<case>/` and reuse S34's `-update` flag; this spec declares no second flag (two `flag.Bool("update")` in one test binary would panic). | S34-ts-compiler-scaffold.md:76 (D17); S39-node-test-generation.md:262 (reuses `-update`) |
| D17 | Typed errors live in `internal/apperrors/n8n_errors.go`. | 06-contracts.md §3 note; decisions.md D16 (implicit ownership, WRITER-BRIEF §7) |
| D18 | n8n treats a parameter string that starts with `=` as an expression and evaluates it when the workflow runs. Spec text that reaches `parameters` verbatim (`trigger.cron`, an llm node's `model`) is refused when it starts with `=` (§4.5), so untrusted text can never become an n8n expression. Every other parameter value starts with fixed Forge text or is a validated spec id. | 05-architecture.md §8 (untrusted text is data); n8n expression syntax (`={{ … }}`), §9 Q02 |

## 4. Contracts

### 4.1 Target (`internal/services/n8n_target.go`)
```go
// NewN8nTarget builds the n8n compile target from the embedded node-type catalog.
// hashSpec is S05's SpecService.SpecHash.
func NewN8nTarget(nodeTypesJSON []byte, hashSpec func(*models.WorkflowSpec) (string, error)) (CompileTarget, error)

type n8nTarget struct {
    catalog  models.N8nNodeTypeCatalog
    hashSpec func(*models.WorkflowSpec) (string, error)
}

func (target *n8nTarget) Name() string // models.CompileTargetN8n
func (target *n8nTarget) Compile(spec *models.WorkflowSpec, intent *models.IntentContract, out storage.FileStore) (models.CompileResult, error)

const (
    n8nReportPath       = "n8n/compile-report.json"
    n8nWorkflowPath     = "n8n/workflow.json"
    n8nMockWorkflowPath = "n8n/workflow.mock.json"
    n8nTriggerName      = "Trigger"
    n8nModelNameSuffix  = " model"
    n8nCredentialPrefix = "forge "
    n8nSampleMaxDepth   = 8
)
```
`internal/services/n8n_node_mapping.go` holds one function per kind (`mapN8nTrigger`, `mapN8nAction`,
`mapN8nLLM`, `mapN8nCodeStub`, `mapN8nWait`, `mapN8nHuman`, `mapN8nStore`) and `findN8nUnsupported`;
`n8n_node_mapping_layout.go` holds `buildN8nConnections`, `assignN8nPositions`, `n8nNodeID`;
`n8n_node_mapping_samples.go` holds `sampleFromSchema`. Each function ≤ 40 lines. `intent` may be nil.

### 4.2 Models (`internal/models/n8n_workflow.go`, copies `internal/models/project_state.go`)
```go
// CompileTargetN8n is the name of the n8n compile target.
const CompileTargetN8n = "n8n"

const CurrentN8nNodeTypeCatalogVersion = 1
const CurrentN8nCompileReportVersion = 1

// Report statuses.
const (
    N8nNodeStatusMapped     = "mapped"      // works as written
    N8nNodeStatusNeedsSetup = "needs_setup" // the user finishes it in the n8n editor
)

// Connection types.
const (
    N8nConnectionMain          = "main"
    N8nConnectionLanguageModel = "ai_languageModel"
)

// N8nWorkflow is the importable n8n workflow file.
type N8nWorkflow struct {
    Name        string                        `json:"name"`
    Nodes       []N8nNode                     `json:"nodes"`
    Connections map[string]N8nNodeConnections `json:"connections"`
    Settings    N8nSettings                   `json:"settings"`
    PinData     map[string][]N8nItem          `json:"pinData,omitempty"`
}

// N8nNode mirrors n8n's INode (the fields Forge sets).
type N8nNode struct {
    ID          string                            `json:"id"`
    Name        string                            `json:"name"`
    Type        string                            `json:"type"`
    TypeVersion float64                           `json:"typeVersion"`
    Position    [2]int                            `json:"position"`
    Parameters  map[string]any                    `json:"parameters"` // never nil: {} when empty
    Credentials map[string]N8nCredentialReference `json:"credentials,omitempty"`
    WebhookID   string                            `json:"webhookId,omitempty"`
    Notes       string                            `json:"notes,omitempty"`
}

// N8nNodeConnections maps a connection type ("main", "ai_languageModel") to outputs, each a list of targets.
type N8nNodeConnections map[string][][]N8nConnection

// N8nConnection is n8n's IConnection.
type N8nConnection struct {
    Node  string `json:"node"`
    Type  string `json:"type"`
    Index int    `json:"index"`
}

// N8nCredentialReference names a credential the user creates in n8n; ID is always nil (written as null).
type N8nCredentialReference struct {
    ID   *string `json:"id"`
    Name string  `json:"name"`
}

// N8nSettings is the workflow settings object.
type N8nSettings struct {
    Timezone string `json:"timezone,omitempty"`
}

// N8nItem is one pinned item.
type N8nItem struct {
    JSON map[string]any `json:"json"`
}

// N8nCompileReport is n8n/compile-report.json.
type N8nCompileReport struct {
    SchemaVersion int                 `json:"schema_version"`
    Target        string              `json:"target"`
    Workflow      string              `json:"workflow"`
    SpecHash      string              `json:"spec_hash"`
    Nodes         []N8nNodeReport     `json:"nodes"`       // trigger first, then spec order
    Credentials   []N8nCredentialNeed `json:"credentials"` // sorted by name; never nil
    Notes         []string            `json:"notes"`       // spec-level notes; never nil
}

// N8nNodeReport says how one spec node (or the synthesized trigger) was mapped.
type N8nNodeReport struct {
    NodeID  string   `json:"node_id"` // "Trigger" for the synthesized trigger
    Kind    string   `json:"kind"`
    N8nName string   `json:"n8n_name"`
    N8nType string   `json:"n8n_type"`
    Status  string   `json:"status"`
    Notes   []string `json:"notes"` // never nil
}

// N8nCredentialNeed is one credential the user must create in n8n.
type N8nCredentialNeed struct {
    Name   string   `json:"name"`
    Type   string   `json:"type"`
    UsedBy []string `json:"used_by"` // sorted n8n node names
}

// N8nNodeTypeCatalog is internal/assets/n8n/node_types.json.
type N8nNodeTypeCatalog struct {
    SchemaVersion int                             `json:"schema_version"`
    Nodes         map[string]N8nNodeType          `json:"nodes"`
    Connectors    map[string]N8nConnectorNodeType `json:"connectors"`
}

// N8nNodeType is one n8n node Forge emits.
type N8nNodeType struct {
    Type           string  `json:"type"`
    TypeVersion    float64 `json:"type_version"`
    CredentialType string  `json:"credential_type,omitempty"`
    Docs           string  `json:"docs"`
}

// N8nConnectorNodeType maps an MCP connector name to n8n's own node for that service.
type N8nConnectorNodeType struct {
    Type           string  `json:"type"`
    TypeVersion    float64 `json:"type_version"`
    CredentialType string  `json:"credential_type"`
    Docs           string  `json:"docs"`
}
```

### 4.3 Catalog asset (`internal/assets/n8n/node_types.json`, embedded by `internal/assets/n8n_assets.go`)
```go
// internal/assets/n8n_assets.go
//go:embed n8n/node_types.json
var N8nNodeTypesJSON []byte
```
Required `nodes` keys (R01): `schedule_trigger`, `webhook`, `manual_trigger`, `http_request`, `code`, `wait`,
`llm_chain`, `anthropic_chat_model`, `data_table`. Shipped content (values to confirm per §9 Q01):
```json
{
  "schema_version": 1,
  "nodes": {
    "schedule_trigger":     { "type": "n8n-nodes-base.scheduleTrigger", "type_version": 1.2, "docs": "https://docs.n8n.io/integrations/builtin/core-nodes/n8n-nodes-base.scheduletrigger/" },
    "webhook":              { "type": "n8n-nodes-base.webhook", "type_version": 2, "docs": "https://docs.n8n.io/integrations/builtin/core-nodes/n8n-nodes-base.webhook/" },
    "manual_trigger":       { "type": "n8n-nodes-base.manualTrigger", "type_version": 1, "docs": "https://docs.n8n.io/integrations/builtin/core-nodes/n8n-nodes-base.manualworkflowtrigger/" },
    "http_request":         { "type": "n8n-nodes-base.httpRequest", "type_version": 4.2, "docs": "https://docs.n8n.io/integrations/builtin/core-nodes/n8n-nodes-base.httprequest/" },
    "code":                 { "type": "n8n-nodes-base.code", "type_version": 2, "docs": "https://docs.n8n.io/integrations/builtin/core-nodes/n8n-nodes-base.code/" },
    "wait":                 { "type": "n8n-nodes-base.wait", "type_version": 1.1, "docs": "https://docs.n8n.io/integrations/builtin/core-nodes/n8n-nodes-base.wait/" },
    "llm_chain":            { "type": "@n8n/n8n-nodes-langchain.chainLlm", "type_version": 1.4, "docs": "https://docs.n8n.io/integrations/builtin/cluster-nodes/root-nodes/n8n-nodes-langchain.chainllm/" },
    "anthropic_chat_model": { "type": "@n8n/n8n-nodes-langchain.lmChatAnthropic", "type_version": 1.2, "credential_type": "anthropicApi", "docs": "https://docs.n8n.io/integrations/builtin/cluster-nodes/sub-nodes/n8n-nodes-langchain.lmchatanthropic/" },
    "data_table":           { "type": "n8n-nodes-base.dataTable", "type_version": 1, "docs": "https://docs.n8n.io/integrations/builtin/core-nodes/n8n-nodes-base.datatable/" }
  },
  "connectors": {
    "gmail":         { "type": "n8n-nodes-base.gmail", "type_version": 2.1, "credential_type": "gmailOAuth2", "docs": "https://docs.n8n.io/integrations/builtin/app-nodes/n8n-nodes-base.gmail/" },
    "google_sheets": { "type": "n8n-nodes-base.googleSheets", "type_version": 4.5, "credential_type": "googleSheetsOAuth2Api", "docs": "https://docs.n8n.io/integrations/builtin/app-nodes/n8n-nodes-base.googlesheets/" },
    "slack":         { "type": "n8n-nodes-base.slack", "type_version": 2.2, "credential_type": "slackApi", "docs": "https://docs.n8n.io/integrations/builtin/app-nodes/n8n-nodes-base.slack/" },
    "x":             { "type": "n8n-nodes-base.twitter", "type_version": 2, "credential_type": "twitterOAuth2Api", "docs": "https://docs.n8n.io/integrations/builtin/app-nodes/n8n-nodes-base.twitter/" }
  }
}
```
S64 (adopt) reuses this asset and the §4.4 table for the reverse mapping.

### 4.4 Mapping table
| # | spec construct | n8n node (catalog key) | parameters | credentials | status · note |
|---|---|---|---|---|---|
| 1 | trigger `schedule` with `cron` | `schedule_trigger` | `{"rule": {"interval": [{"field": "cronExpression", "expression": "<cron>"}]}}` | — | `mapped` |
| 2 | trigger `webhook` | `webhook` + `webhookId` (R14) | `{"path": "<spec id>", "httpMethod": "POST", "responseMode": "onReceived"}` | — | `mapped` · `n8n serves this path only while the workflow is active` |
| 3 | trigger `manual` | `manual_trigger` | `{}` | — | `mapped` |
| 4 | `action`, connector in `connectors` | that connector's node | `{}` | `{<credential_type>: {id: null, name: "forge <connector>"}}` | `needs_setup` · `choose the <operation> operation of <connector> in n8n` |
| 5 | `action`, other connector | `http_request` | `{"method": "GET"\|"POST", "url": ""}` (R10) | — | `needs_setup` · `set the URL and authentication for <connector>/<operation> in n8n` |
| 6 | `llm` | `llm_chain` named `<id>` + `anthropic_chat_model` named `<id> model` (R12) | chain `{"promptType": "define", "text": "Use the Forge prompt <prompt> here."}` (without `promptType` the chain reads `chatInput` from the previous node and ignores `text`); model `{"model": "<model>"}` or `{}` when no model | model: `{"anthropicApi": {id: null, name: "forge anthropic"}}` | `needs_setup` · `paste the prompt text of <prompt> into the node` (and `choose a model` when none) |
| 7 | `check`, `transform` | `code` | `{"jsCode": <stub>}` (below) | — | `needs_setup` · `write the <kind> logic in the Code node; it throws until you do` (+ check with `on_fail`: `on failure the spec says: <on_fail>`) |
| 8 | `wait` | `wait` | `{"amount": <n>, "unit": "days"\|"hours"\|"minutes"\|"seconds"}` (R18) | — | `mapped`, or `needs_setup` · `set how long to wait in n8n` |
| 9 | `human` | `wait` | `{"resume": "webhook"}` | — | `needs_setup` · `approval: send the resume URL to <channel or "the approver">; the spec allows <timeout or "no limit">` |
| 10 | `store` | `data_table` | `{}` | — | `needs_setup` · `choose the data table and the operation in n8n` |
| 11 | node of kind `trigger` | rows 1–3 by the top-level trigger | as rows 1–3 | — | as rows 1–3 |

Code-node stub (`<id>` is a spec id, so it is safe text; `<rules JSON>` is `json.Marshal` of the rules, `[]` when none):
```js
// Forge: write the <kind> logic of node "<id>" here (see spec.yaml).
const forgeRules = <rules JSON>;
throw new Error("Forge: node <id> is not implemented in n8n yet");
```

### 4.5 Unsupported constructs (exact problem text, R02 order: trigger, nodes in spec order, edges)
| construct | problem text |
|---|---|
| trigger `poll` | `trigger: poll triggers have no n8n form; use a schedule trigger and a read action` |
| trigger `schedule` with `every` | `trigger: n8n needs a cron schedule; write the trigger with cron instead of every` |
| `agent` node | `node "<id>" (agent): agent nodes compile with --target agent-sdk` |
| `branch` node | `node "<id>" (branch): branch conditions have no n8n form yet; use --target typescript` |
| `map` node | `node "<id>" (map): map nodes have no n8n form yet; use --target typescript` |
| `action` whose `uses` is not `mcp:<connector>/<operation>` | `node "<id>" (action): uses must look like mcp:<connector>/<operation>` |
| trigger `cron` that starts with `=` | `trigger: cron must not start with "="; n8n would run it as an expression` |
| `llm` node whose `model` starts with `=` | `node "<id>" (llm): model must not start with "="; n8n would run it as an expression` |
| edges with a cycle | `edges: the edges form a cycle through <ids in spec order, comma-separated>` |

`apperrors.ErrN8nConstructsUnsupported` message: `cannot compile to n8n: ` + the first 10 problems joined with `; `,
plus `; and <n> more` when there are more.

### 4.6 Pinned sample rules (`sampleFromSchema`)
`out.schema` names a key in `spec.schemas`. No schema, or an unknown name → `{}`. An `object` schema becomes the item
JSON; any other type becomes `{"value": <sample>}`. Samples: `object` → every property (encoding/json sorts keys);
`array` → one sample of `items` (`[]` without `items`); `string` → first `enum` value, else by `format`:
`date-time` `2027-01-01T09:00:00Z`, `date` `2027-01-01`, `uri` `https://example.com`, `email`
`person@example.com`, other `sample text`; `integer` → `1`; `number` → `1.5`; `boolean` → `true`; `null` → `null`.
Deeper than 8 levels → `null`.

### 4.7 Report notes (exact)
| when | note (node `notes` and report entry) |
|---|---|
| `idempotency_key` set | `idempotency key not enforced: n8n does not de-duplicate, so a retried execution can repeat this write` |
| `retry` set | `retry policy not carried over: set Retry On Fail in the node settings` |
| `rate_limit` set | `rate limit <ref> not enforced by n8n` |
| `data_egress` set | `data egress list not enforced by n8n: <hosts joined by ", ">` |

Spec-level `notes`, in this order: `Forge verification (L1-L4) covers the TypeScript target only; this n8n workflow
is not verified by Forge`; then per secret name in spec order `secret <NAME>: create an n8n credential for it;
Forge writes no secret values`; then the R08 time-zone note when it applies. The n8n node `notes` field is the
node's notes joined by `\n`, or absent when there are none.

### 4.8 Errors (`internal/apperrors/n8n_errors.go`, copies `internal/apperrors/project_errors.go`)
| error | fields | exit | code | message |
|---|---|---|---|---|
| `ErrN8nConstructsUnsupported` | Problems []string | 2 | `n8n_constructs_unsupported` | §4.5 |
| `ErrN8nNodeTypesInvalid` | Reason string | 1 | `n8n_node_types_invalid` | `the embedded n8n node-type catalog is broken: <reason>` |

Write failures reuse S34's `apperrors.NewErrWritingCompiledProject(path, err)`.

### 4.9 Example (abridged `n8n/workflow.json` for a webhook → llm → action spec `lead-reply`)
```json
{
  "name": "lead-reply",
  "nodes": [
    { "id": "5d0c2b1e-…", "name": "Trigger", "type": "n8n-nodes-base.webhook", "typeVersion": 2,
      "position": [250, 300], "parameters": { "httpMethod": "POST", "path": "lead-reply", "responseMode": "onReceived" },
      "webhookId": "9a41…" },
    { "id": "c3f7…", "name": "draft", "type": "@n8n/n8n-nodes-langchain.chainLlm", "typeVersion": 1.4,
      "position": [500, 300], "parameters": { "promptType": "define", "text": "Use the Forge prompt prompts/draft.md@3 here." } },
    { "id": "0be2…", "name": "draft model", "type": "@n8n/n8n-nodes-langchain.lmChatAnthropic", "typeVersion": 1.2,
      "position": [500, 450], "parameters": { "model": "claude-sonnet-5-5" },
      "credentials": { "anthropicApi": { "id": null, "name": "forge anthropic" } } },
    { "id": "77aa…", "name": "send", "type": "n8n-nodes-base.gmail", "typeVersion": 2.1,
      "position": [750, 300], "parameters": {},
      "credentials": { "gmailOAuth2": { "id": null, "name": "forge gmail" } },
      "notes": "idempotency key not enforced: n8n does not de-duplicate, so a retried execution can repeat this write" }
  ],
  "connections": {
    "Trigger": { "main": [[ { "node": "draft", "type": "main", "index": 0 } ]] },
    "draft": { "main": [[ { "node": "send", "type": "main", "index": 0 } ]] },
    "draft model": { "ai_languageModel": [[ { "node": "draft", "type": "ai_languageModel", "index": 0 } ]] }
  },
  "settings": { "timezone": "Europe/London" }
}
```
(`…` shortens the 36-character ids in this example only.) `workflow.mock.json` adds
`"pinData": { "draft": [ { "json": { … } } ], "send": [ { "json": { … } } ] }`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/n8n_workflow.go | new | model | §4.2 | internal/models/project_state.go |
| 2 | internal/apperrors/n8n_errors.go | new | errors | §4.8 | internal/apperrors/project_errors.go |
| 3 | internal/assets/n8n/node_types.json, internal/assets/n8n_assets.go | new | asset | §4.3 | S22 `assets.ModelPricesJSON` pattern |
| 4 | internal/services/n8n_node_mapping.go, n8n_node_mapping_layout.go, n8n_node_mapping_samples.go (+ `n8n_node_mapping_test.go`) | new | service | §4.4–4.7, R06–R18 | S34 `typescript_target_definitions.go` split |
| 5 | internal/services/n8n_target.go (+ `n8n_target_test.go`, `n8n_target_golden_test.go`) | new | service | §4.1, R01–R05, R19, R20 | S34 `typescript_target.go` |
| 6 | internal/services/testdata/golden/n8n/{x_posting,supported_kinds}/{compile-report.json,workflow.json,workflow.mock.json} | new | test data | written by `-update`, reviewed by hand | S34 golden folders |
| 7 | docs/features/002-forge-v1/built/S57-n8n-target.md | new | docs | mapping table, how to import, wiring needs | docs/features/001-project-init/ |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | Spec with an `agent` and a `map` node and a `poll` trigger | `ErrN8nConstructsUnsupported` exit 2 with 3 problems: trigger first, then agent, then map; no file in `out` |
| E02 | 12 unsupported problems | message lists 10, then `; and 2 more` |
| E03 | Edge cycle `a → b → a` | problem `edges: the edges form a cycle through a, b` |
| E04 | Spec has a `kind: trigger` node `start` | trigger node named `start`; no `Trigger` node; its edges kept; roots without incoming edges also connected from `start` with no duplicate |
| E05 | No `trigger.tz`, intent `owner_timezone` `America/New_York` | `settings.timezone` `America/New_York` |
| E06 | No tz anywhere, or `intent` nil | `settings` is `{}`; report note of R08 |
| E07 | `uses: mcp:x/create_post` | `n8n-nodes-base.twitter` from the catalog, credential `twitterOAuth2Api` named `forge x` |
| E08 | `uses: mcp:hubspot/create_contact`, effects `external_write` | HTTP Request with `{"method": "POST", "url": ""}`, no credentials |
| E09 | Two nodes use `mcp:google_sheets/…` | one credential need `forge google_sheets` with `used_by` both ids sorted |
| E10 | Check rule text `a "quote"\n*/ </script>` | appears only JSON-escaped inside `forgeRules`; golden proves it |
| E11 | Wait timeout `90m` / `2h` / `36h` / `45s` / `1h30m` | `90 minutes` / `2 hours` / `36 hours` / `45 seconds` / `90 minutes` |
| E12 | Wait timeout empty | parameters `{}`, `needs_setup`, note `set how long to wait in n8n` |
| E13 | `llm` without `model` | model sub-node parameters `{}` and extra note `choose a model in the model node` |
| E14 | `human` node with channel `slack` and timeout `4h` | Wait `{"resume": "webhook"}`; note names `slack` and `4h` |
| E15 | Node `out.schema` names an unknown schema | pinned item `{"json": {}}` |
| E16 | Self-referencing schema via `items` 10 levels deep | sample stops with `null` at depth 8 |
| E17 | Spec with no edges and three action nodes | all three are roots; trigger connects to each in spec order; rows 0, 1, 2 at depth 1 |
| E18 | Second write fails (failing store after one write) | `ErrWritingCompiledProject{Path: "n8n/workflow.json"}` exit 1; `compile-report.json` stays |
| E19 | Catalog missing `data_table` | `NewN8nTarget` → `ErrN8nNodeTypesInvalid` reason `nodes.data_table is missing` |
| E20 | Catalog `type_version` 0 | `ErrN8nNodeTypesInvalid` reason `nodes.code type_version must be above 0` |
| E21 | Compile twice into two memory stores | byte-identical files, equal `CompileResult` |
| E23 | `trigger.cron` `={{$env.X}} * * * *` (5 fields, passes S05 W07) or llm `model` `={{ $json.x }}` | `ErrN8nConstructsUnsupported` with the §4.5 `=` problem; nothing written |
| E22 | Spec `secrets: [X_API_TOKEN]` | report note for `X_API_TOKEN`; the string `X_API_TOKEN` appears in no workflow file |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestNewN8nTargetLoadsTheEmbeddedCatalog | internal/services/n8n_target_test.go | `assets.N8nNodeTypesJSON` decodes; `Name()` is `n8n`; every catalog `docs` starts with `https://docs.n8n.io/` |
| T02 | R01 | unit | TestNewN8nTargetRejectsBrokenCatalog | internal/services/n8n_target_test.go | table: not JSON, schema 2, E19, E20, blank type → `ErrN8nNodeTypesInvalid` exit 1 |
| T03 | R02 | unit | TestN8nCompileRefusesUnsupportedConstructsAndWritesNothing | internal/services/n8n_target_test.go | table over every §4.5 row; E01 order; E02 truncation; E23; memory store has no file |
| T04 | R07, R08 | unit | TestN8nTriggerFollowsTheTopLevelTrigger | internal/services/n8n_node_mapping_test.go | table: cron → schedule params, webhook → path/method/webhookId, manual → `{}`; E04, E05, E06 |
| T05 | R09, R10, R11 | unit | TestN8nActionUsesConnectorNodeOrHTTPRequest | internal/services/n8n_node_mapping_test.go | E07, E08, E09; GET for read; credential `id` encodes as `null` |
| T06 | R09, R11, R12 | unit | TestN8nLLMNodeGetsChainAndModelSubNode | internal/services/n8n_node_mapping_test.go | chain + `<id> model`, chain parameters `promptType` `define` and `text`, `ai_languageModel` connection, `forge anthropic` credential; E13 |
| T07 | R17, R16 | unit | TestN8nCodeStubEmbedsRulesAsJSONAndThrows | internal/services/n8n_node_mapping_test.go | E10; stub text exact; check `on_fail` note |
| T08 | R18, R09 | unit | TestN8nWaitAndHumanNodes | internal/services/n8n_node_mapping_test.go | table E11, E12, E14; store → data table `needs_setup` |
| T09 | R16 | unit | TestN8nReportCarriesNotCarriedGuaranteesAndSecrets | internal/services/n8n_node_mapping_test.go | each §4.7 node note; spec-level notes in order; E22 (secret name absent from workflow JSON) |
| T10 | R12, R13 | unit | TestN8nConnectionsAndPositionsFollowTheGraph | internal/services/n8n_node_mapping_test.go | edges by name in spec order, no duplicates; E17; depth = longest path; sub-node offset `[0, 150]` |
| T11 | R14 | unit | TestN8nNodeIDsAreStableUUIDShapedHashes | internal/services/n8n_node_mapping_test.go | format `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`; same input same id; different names differ |
| T12 | R15 | unit | TestN8nMockWorkflowPinsSampleDataForEveryStep | internal/services/n8n_node_mapping_test.go | table over §4.6 types and formats, E15, E16; no pin for trigger or sub-nodes; `workflow.json` has no `pinData` |
| T13 | R03, R04 | unit | TestN8nCompileWritesThreeFilesAndReturnsResult | internal/services/n8n_target_test.go | write order (recording store), indented + final newline, `CompileResult` fields of R04 |
| T14 | R05 | unit | TestN8nCompileReturnsHashAndWriteErrors | internal/services/n8n_target_test.go | hash error returned unchanged, nothing written; E18 |
| T15 | R19 | unit | TestN8nCompileIsDeterministic | internal/services/n8n_target_test.go | E21; no output contains the store's `RootDirectory()` text |
| T16 | R20, R06 | unit | TestN8nTargetMatchesGoldenXPosting | internal/services/n8n_target_golden_test.go | `x_posting_valid.yaml` (S05 fixture, decoded with `repositories.NewSpecRepository`) → files equal `golden/n8n/x_posting/`; `-update` rewrites |
| T17 | R20, R06 | unit | TestN8nTargetMatchesGoldenSupportedKinds | internal/services/n8n_target_golden_test.go | struct-literal spec `newN8nSupportedKindsSpec()` (webhook trigger; action ×2, llm, check, transform, wait, human, store) → `golden/n8n/supported_kinds/` |
| T18 | R03, R04 | e2e (handed to wire-wave-7) | TestCompileToN8nWritesImportableFiles | tests/e2e/wave_07_e2e_test.go | real binary: `forge compile --target n8n --out n8n-out` on the x-posting project exits 0, writes the three files, `workflow.json` parses as JSON with `nodes` and `connections`, and no `node` program is needed (PATH without node) |

## 8. Out of scope
- Deploying to an n8n instance or calling the n8n API (PRD line 143 deploy adapters; no live external writes,
  05-architecture.md §8). The user imports `workflow.json` by hand.
- Running or verifying the n8n workflow; L1–L4 apply to the TypeScript target (report note says so).
- Agent, branch and map nodes; `every`/`poll` triggers (§4.5).
- Importing n8n JSON back into a spec (S64 reuses the catalog and the §4.4 table).
- The `forge compile` command text for non-TypeScript targets (S34 owns the command and its output).
- Wiring (S61, wire-wave-7) must build `services.NewN8nTarget(assets.N8nNodeTypesJSON, specService.SpecHash)`,
  add it to the `targets` list of S34's `NewCompileService` next to the TypeScript target, and add T18.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | **UNVERIFIED:** are the node type ids (casing), type versions and credential types of §4.3 exact for current n8n? Review (2026-11-28, docs.n8n.io) confirmed only that the nodes exist: Schedule Trigger has a "Custom (Cron)" interval; Basic LLM Chain exists; the Data Table node exists (rows: insert, update, upsert, get, delete). The docs pages show no type ids, type versions or credential type names. | Values as listed, each with its docs URL, in one asset. Before the goldens are accepted, the builder imports `golden/n8n/supported_kinds/workflow.json` into a current n8n (or checks the n8n source `packages/nodes-base`) and corrects the asset; a correction is one asset edit plus `-update`. |
| Q02 | **UNVERIFIED:** are the internal parameter names of §4.4 exact (schedule `rule.interval[].field/expression`, wait `amount`/`unit`/`resume`, chain `promptType`/`text`, model `model` as a plain string at type version 1.2), plus the `ai_languageModel` connection type? Docs confirmed only the UI options behind them: the chain's prompt source is "Take from previous node automatically" or "Define below" (hence `promptType: "define"`), and the schedule trigger uses the workflow time zone, else the instance one (so `settings.timezone` is the right place). Webhook `path`/`httpMethod`/`responseMode` were seen in docs. | As listed; nodes other than triggers are `needs_setup`, so the user reviews them in the editor anyway. |
| Q03 | Which nodes should be pinned in the mock file? | Every node except the trigger and chat-model sub-nodes (D06). |
| Q04 | Should `branch` and `map` get an approximate form (IF node, Split Out)? | No; unsupported with a clear reason (D09). |
| Q05 | Should `every` be turned into a cron expression? | No; unsupported (D10). S10 could supply a conversion later. |

## 10. Verification
```bash
gofmt -l internal/ && go vet ./...
go build ./...
go test ./internal/services/ -run 'N8n'
go test ./internal/services/ -run 'TestN8nTargetMatchesGolden' -update   # only when goldens change on purpose; review the diff
make verify
```
T18 runs in `make test-e2e` only after S61 registers the target; until then it is NOT RUN. No Node or Python is
needed by any S57 test.

## 11. Research notes
- Credentials by name with `id: null`; no auth headers in parameters — `.work/S57/research.md` item 1.
- Connections keyed by node name; items wrapped under `json` — item 2.
- Go structs mirror n8n's `INode`, `IConnection`, `INodeCredentialsDetails`, `IPinData` — item 3.
- Retry fields not guessed; reported instead — item 3.
