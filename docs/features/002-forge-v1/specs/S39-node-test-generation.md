# S39 · Node test generation

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 5 · **Depends on:** S05, S34 (and, through S34, the earlier-wave contracts of S10, S26, S27)
- **Requirements covered:** REQ-F07
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §10.2 (00-prd.md:606-627) and the node-kinds table (00-prd.md:213-222) say every node is verified at L1. Actions
get a schema contract, error paths (401, 403, 404, 429 with Retry-After, 5xx, timeout, malformed body) and an
idempotency test with a fault injected after the effect. Transforms get unit and property tests, and checks get
mutation tests with known-bad inputs. Human gates get payload, timeout and reject paths, and triggers get fake-clock
tests across time zone, DST and month boundaries. Today nothing writes these tests. Only `init`, `status` and
`version` exist (06-context.md "Entry and wiring"). S34 compiles a project with `src/nodes/<id>/node.ts`, but it leaves
`tests/nodes/` empty (S34 §8: "Node tests, fixtures … S39"). S27 leaves the fixture location open ("S39 decides where
fixture files live", S27 §4.5). Without this spec, the build gate "all L1 tests generated" (PRD §8 phase 3) cannot hold,
and S42 has nothing to run.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | IF `GenerateNodeTests(spec, out)` gets a nil spec or a nil store THEN THE SYSTEM SHALL return `ErrInvalidInput` with field `spec` or `out` (exit 2) and write nothing. |
| R02 | WHEN `GenerateNodeTests` runs THE SYSTEM SHALL build one test plan for every node whose kind has a generator (`action`, `transform`, `check`, `human`, `trigger`, `store`, `wait`, `map`), in spec node order. It SHALL write nothing for `llm`, `agent` and `branch` nodes (§8). It SHALL also build a workflow-trigger plan when the spec has no `trigger` node and its trigger type is `schedule` or `poll`. |
| R03 | WHEN a plan is rendered THE SYSTEM SHALL turn the kind's template into `tests/nodes/<node id>.test.ts` (the workflow-trigger plan into `tests/nodes/_trigger.test.ts`) with S34's path rule (`outputPathFor`: `NODE_ID` replaced, `.tmpl` stripped). It SHALL copy every support file under `support/` verbatim to `tests/nodes/support/`. |
| R04 | WHEN every file is rendered THE SYSTEM SHALL first check that no two outputs share a path, and only then write. Test files and support files are always overwritten (they are templated, never hand-edited). IF any template fails to render or two outputs share a path THEN it SHALL return `ErrRenderingTemplate` (exit 1) and write nothing. |
| R05 | WHEN a plan needs a fixture stub (§4.4) THE SYSTEM SHALL write it only when `out.FileExists` reports it absent, and SHALL never overwrite an existing fixture. |
| R06 | WHEN the files are written THE SYSTEM SHALL return every path the node test suite uses (tests, support files and fixture stubs, whether written now or kept), sorted in byte order, and log `node tests generated` with the node count, the file count and the kept-stub count. |
| R07 | WHEN a `verify.fixtures` or `verify.mutants` entry is read THE SYSTEM SHALL resolve it by the §4.4 rule. A bare name (`^[a-z0-9][a-z0-9_-]{0,63}$`) maps to `tests/fixtures/<node id>/<folder>/<name>.json`. A path must be relative and clean, start with `tests/fixtures/`, end in `.json`, and have no `..` segment. Any other entry SHALL become a plan fixture with a `problem` text, and the generated test for it SHALL fail with that text. No file is written for it. |
| R08 | WHEN a `verify.assert` entry starts with `ledger:` THE SYSTEM SHALL leave it out of the plan (S44 R24 checks it at L3 over the simulation ledger). WHEN any other `verify.assert` entry is read THE SYSTEM SHALL parse it with the §4.5 grammar (`out[.field]* (==│!=) <literal>`). IF it does not parse THEN the plan SHALL keep the text with the problem `assertion is not supported: use out.<field> == <value> or !=`, and the generated test SHALL fail with it, never skip it. |
| R09 | WHEN an `action` node test runs THE SYSTEM SHALL build a test context (§4.6) with a `VirtualClock` at `2027-01-04T09:00:00Z`, a fresh temporary state folder and a connector registry that returns only S27 fixture clients for `definition.connector`. Live connector loaders are never imported (D05). |
| R10 | WHEN the action contract test runs THE SYSTEM SHALL answer the call with a value made from the node's output schema (`sampleFromSchema`). It SHALL check that the call used `definition.operation` and that the node output equals that value and validates against `schemas[definition.output_schema]` (when set). For a write it SHALL also check that the connector received the resolved inputs as its payload and an idempotency key of 64 lowercase hex characters (S34's key rule; no `sha256:` prefix). |
| R11 | WHEN the action error-path tests run THE SYSTEM SHALL run one test per failure (`401`, `403`, `404`, `429` with `retry_after_seconds: 2`, `503`, `timeout`, `malformed`), each followed by a success fixture. It SHALL assert the outcome that `expectedErrorPathOutcome` (§4.7) computes from `definition.retry`, `definition.effects` and `definition.replay`: the error class and status, the number of connector calls, and, when Retry-After is honoured, a virtual-clock advance of at least 2000 ms. A promise that resolves when the table says it must reject (a silent skip) SHALL fail the test. |
| R12 | WHEN an action node writes (`effects` `write` or `external_write`) THE SYSTEM SHALL generate an idempotency test that runs the node twice in `simulate` mode with the same inputs and run id over one idempotency store and one ledger, and SHALL assert exactly one ledger entry for the node. |
| R13 | WHEN an action node writes THE SYSTEM SHALL also generate a fault-after-effect test whose effect gate throws a `TimeoutError` after the first effect has been recorded. It SHALL run the node twice. For `replay: unsafe` it SHALL assert exactly one ledger entry and an `IdempotencyError` with reason `unresolved`. For `replay: safe` it SHALL assert that every ledger entry of the node carries the same idempotency key (S27 R11 replays under the same key). |
| R14 | WHEN a `transform` node has fixture cases THE SYSTEM SHALL run the node once per case file (`{inputs, expected}`) and assert the output equals `expected` when `expected` is not null, and every parsed `verify.assert` holds on the output. IF a case file is missing, or its `inputs` is not a JSON object (the stub's `null`, an array, or any other value) THEN that case's test SHALL fail naming the file. |
| R15 | WHEN a `transform` node test runs THE SYSTEM SHALL run 50 seeded property runs (`createSeededRandom(seedFromText(node id))`), with inputs made by `randomFromSchema` from each input's bound schema. It SHALL assert three things: the output is the same on a second call with a deep copy of the inputs, the inputs are not changed, and the output validates against the output schema when one is set. A failure message SHALL name the seed, the run number and the inputs as JSON. |
| R16 | WHEN a `check` node test runs THE SYSTEM SHALL run every known-good case (`verify.fixtures`) and assert it passes. It SHALL run every known-bad input (`verify.mutants`) and assert it is caught (the result has `passed: false`, or the run throws `WorkflowError` with code `check_failed`), and report `caught <n>/<total>` with `t.diagnostic`. IF the node declares no mutants THEN the generated test SHALL fail with `check node <id> declares no known-bad inputs (verify.mutants); a guard that catches nothing fails verification`. IF a mutant or case file is missing, or its `inputs` is not a JSON object (`null` from the stub, an array, or any other value) THEN its test SHALL fail naming the file. |
| R17 | WHEN a `human` node test runs THE SYSTEM SHALL assert, in live mode against a temporary approvals folder, four things. A first run throws `WorkflowError` `awaiting_approval` and records a pending approval whose payload equals the resolved inputs. A rejected decision makes the next run throw `approval_rejected`. A run after the virtual clock passes `definition.human.timeout_ms` with no decision throws `approval_rejected`. An approved decision returns the inputs. IF `definition.human` or its `timeout_ms` is missing or not above 0 THEN the test SHALL fail with `human node <id> has no timeout; the timeout path must exist`. |
| R18 | WHEN a trigger plan is built for a `schedule` or `poll` trigger THE SYSTEM SHALL compute in Go, with `cron.Parse`, `cron.LoadZone` and `cron.NextFireTimes`, the expected fire times of these windows in reference year 2027: each UTC-offset change of the zone (36 hours either side), `2027-01-31` to `2027-02-02`, `2027-02-27` to `2027-03-02` and `2027-12-31` to `2028-01-02` (local midnights). Each window stores its count and its first 50 instants (RFC 3339 UTC). IF the expression or zone cannot be used, or the zone is blank, THEN the plan SHALL carry the problem text and its test SHALL fail with it. |
| R19 | WHEN a trigger test runs THE SYSTEM SHALL assert that `workflow.trigger` from `src/workflow.ts` has the plan's expression and time zone. For each window it SHALL assert that S26's `nextFireTimes(parseSchedule(expression), zone, from, until)` has the expected count, is strictly increasing, and starts with the expected instants. When the spec has a trigger node, it SHALL also assert that `run` returns `fired_at` equal to a `VirtualClock` set to the first expected instant. |
| R20 | WHEN a `store` node test runs THE SYSTEM SHALL assert that a second run with the same inputs over a new context and the same state folder returns `seen: true` (it survives a restart), and that a run with other inputs and another run id returns `seen: false`. WHEN a `wait` node test runs it SHALL assert that the virtual clock moved by exactly `definition.timeout_ms` (a missing `timeout_ms` fails). WHEN a `map` node test runs it SHALL assert that 2 items pass and 1001 items throw `WorkflowError` `fan_out_too_large`. |
| R21 | THE SYSTEM SHALL make generated tests and support files use only Node type-strippable syntax (no `enum`, `namespace`, parameter properties or decorators), relative imports ending in `.ts`, `import type` for type-only imports, and only `node:` built-ins plus project files. Nothing may import `connectors.ts`, `createMcpConnectorClient` or `createAnthropicLlmClient`. |
| R22 | WHEN `GenerateNodeTests` runs twice on the same spec and store THE SYSTEM SHALL write byte-identical files. The plan JSON SHALL come from `json.Marshal` of structs in fixed field order, with empty lists as `[]`. |
| R23 | IF a `FileExists` or `WriteFile` call fails THEN THE SYSTEM SHALL return `ErrWritingCompiledProject` (exit 1) naming the path, and log the failure with the path and error code only. |
| R24 | WHEN the service is built THE SYSTEM SHALL parse every embedded `.tmpl` with delimiters `<%` `%>` and `missingkey=error`, and IF one fails THEN `NewTestGenerationService` SHALL return `ErrRenderingTemplate` naming it. |
| R25 | THE SYSTEM SHALL export `NodeKindsWithTestFiles()`, returning exactly the kinds of R02 in the §4.1 order, and the set of generator `Kind()` values SHALL equal it, so other specs (S46 `NodeKindHasL1Tests`) can reuse one list. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Go writes one plan JSON per node. The TypeScript templates are three import lines and one `describe…Node(plan, …)` call. All test logic lives in verbatim support files. This is the same split S34 uses (definition JSON plus verbatim `src/forge/*.ts`). | S34-ts-compiler-scaffold.md:235-320 (§4.6); AGENTS.md §5 ("there is no second way") |
| D02 | Path rule and stub rule are S34's: `NODE_ID` segments, `.tmpl` stripped, stubs written only when absent. S39 calls S34's unexported `outputPathFor` (same package). It renders with its own `text/template` set using S34's delimiters, because S34's `templateRenderer` is bound to `nodeTemplateData`. | S34 R08, R09, §4.4; coordinator note 2026-11-28 |
| D03 | Errors reuse S34's `ErrRenderingTemplate` and `ErrWritingCompiledProject` (exit 1), because S39 owns no apperrors file. Bad fixture or assert entries never make Go errors. They become failing tests (fail closed, visible in L1). | 08-workflow.md:62 Owns; S34 §4.2; 05-architecture.md §8.1 |
| D04 | Error-path tests run the real wrapper in `live` mode against S27 fixture clients, so the retry → idempotency → gate → connector chain really runs. Idempotency tests run in `simulate` mode and count ledger entries (the PRD's "stub ledger"). | PRD §10.2 action rows; S34 R27-R29; S27 §4.3 (simulate writes the ledger and never calls the connector) |
| D05 | The test connector registry only hands out fixture clients, and tests never import live loaders. A Go test scans the output for the forbidden imports. | 05-architecture.md §8.4 (no live external write before deploy); S27 §4.5 |
| D06 | The expected error-path outcome is a fixed table over the declared policy (§4.7). It is the composition S34 R28 and S27 R10–R12 define: 4xx releases the key and is not retried, while 5xx or a timeout leaves the key begun, so an unsafe write is never repeated. | S26 R18 (retryable errors); S27 R10–R12; S34 R28 |
| D07 | Check mutation tests need 100% of known-bad inputs caught and every known-good case passing. Zero mutants fail. | PRD §10.2 check row ("catches 100%"; "a guard that catches nothing fails"); `.work/S39/research.md` R2 |
| D08 | Known-bad and known-good inputs live in `tests/fixtures/<node>/mutants/<name>.json` and `tests/fixtures/<node>/cases/<name>.json`. S39 writes stubs with `"inputs": null`, so the tests fail until the user fills them (S46 D15: the builder does not write fixtures). `null` is deliberate, not `{}` or `[]`: a filled file holds a JSON object, the `Record<string, unknown>` that S34's `run(context, inputs)` takes, while `{}` would run the node with no inputs and could pass or be "caught" by accident. Action recordings live in `tests/fixtures/<node>/recorded/<name>.json` in S27's `ConnectorFixtureFile` format and are never stubbed. | 06-contracts.md §7 (`tests/fixtures/… S39`); S27 §4.5 ("S39 decides where fixture files live") |
| D09 | Property tests use S26's seeded random, run 50 times, and print the seed, run number and input on failure. No fast-check. | `.work/S39/research.md` R3; WRITER-BRIEF §4 (zero npm deps in tests) |
| D10 | Trigger expectations are computed by Go's `internal/cron` (S10) and checked against TS `cron.ts` (S26). This is a differential test over DST and month windows in a fixed reference year (2027), so the generated files do not change with the date. | PRD §10.2 trigger row; S10 §4 (`NextFireTimes`, `(from, until]`); S26 passes S10's `cron_cases.json` (REFINEMENTS.md S10) |
| D11 | Generated TS uses only erasable syntax and `.ts` import specifiers. | `.work/S39/research.md` R1; S34 T23 |
| D12 | `llm` and `agent` nodes get eval and trajectory tests from S40 and S41, and `branch` path coverage comes from S43 (edges). S39 writes no file for them. | 08-workflow.md W5 row (S40, S41, S43); PRD node-kinds table ("branch: path coverage") |
| D13 | Asserts support only `out.<path> ==│!= <literal>`, the form of the PRD example. Anything else fails closed. | PRD 00-prd.md:211 (`"out.status == 'queued'"`); 05-architecture.md §8.1 |
| D14 | The service has no logger output of plan content. It logs only counts, paths and error codes. | `.claude/rules/simple-code.md`; 05-architecture.md §8.3 |
| D15 | The list of kinds with a test file is exported as a function, not a package variable, so no caller can change it (no global mutable state). S46 can build `NodeKindHasL1Tests` on it instead of keeping its own copy. | simple-code.md (no global mutable state); cross-spec S39 (optional) |

## 4. Contracts

### 4.1 Service: `internal/services/test_generation_service.go` (+ `_guards.go`, `_render.go`)
```go
// TestGenerationService writes the L1 node tests of a workflow spec into a compiled project (PRD §10.2).
type TestGenerationService interface {
    // GenerateNodeTests writes tests/nodes/*.test.ts, tests/nodes/support/*.ts and fixture stubs into out
    // (the store rooted at the compiled project folder, the same store S34 compiled into) and returns every path the
    // suite uses, relative to that root with "/" separators, sorted in byte order. Safe to call again (R05, R22).
    // Errors: ErrInvalidInput (2), ErrRenderingTemplate (1), ErrWritingCompiledProject (1); nothing else.
    GenerateNodeTests(spec *models.WorkflowSpec, out storage.FileStore) ([]string, error)
}

// NewTestGenerationService parses the embedded templates once.
func NewTestGenerationService(templateFiles fs.FS, logger *slog.Logger) (TestGenerationService, error)

// NodeKindsWithTestFiles returns the node kinds that get a tests/nodes/<id>.test.ts file, in this fixed order:
// action transform check human trigger store wait map (R02, R25). It returns a new slice on every call.
func NodeKindsWithTestFiles() []string

// nodeTestGenerator builds the plan of one node kind. One implementation per kind file.
type nodeTestGenerator interface {
    Kind() string
    BuildPlan(node models.SpecNode, spec *models.WorkflowSpec) (nodeTestPlan, []fixtureStub)
}
type fixtureStub struct { Path string; Content []byte }
```
Named constants: `nodeTestPlanSchemaVersion = 1`, `propertyRunCount = 50`, `triggerReferenceYear = 2027`,
`triggerWindowHalfWidth = 36 * time.Hour`, `maximumExpectedInstants = 50`, `maximumFixtureNameLength = 64`,
`workflowTriggerTestPath = "tests/nodes/_trigger.test.ts"`, `fixtureRoot = "tests/fixtures/"`,
`templateLeftDelimiter = "<%"`, `templateRightDelimiter = "%>"`.

Generators, one file each, each with `_test.go`:
`action_test_generator.go` · `transform_test_generator.go` · `check_test_generator.go` · `human_test_generator.go` ·
`trigger_test_generator.go` (node and workflow trigger; `findZoneOffsetChanges(location, year) []time.Time`,
`buildTriggerWindows(schedule, location) []triggerWindow`) · `control_test_generator.go` (`store`, `wait`, `map`). Shared helpers
in `test_generation_service_plans.go`: `resolveFixtureEntry(nodeID, folder, entry) planFixture`,
`parsePlanAssert(text) planAssert`, `boundInputSchemas(node, spec) map[string]json.RawMessage`.

### 4.2 Plan JSON (Go structs in `test_generation_service_plans.go`, field order = JSON order)
```go
type nodeTestPlan struct {
    SchemaVersion   int                        `json:"schema_version"`  // 1
    NodeID          string                     `json:"node_id"`
    Kind            string                     `json:"kind"`
    Asserts         []planAssert               `json:"asserts"`         // [] when none
    Fixtures        []planFixture              `json:"fixtures"`        // cases (transform/check) or recordings (action)
    Mutants         []planFixture              `json:"mutants"`         // check only, else []
    InputSchemas    map[string]json.RawMessage `json:"input_schemas"`   // transform only; JSON null = unknown schema
    PropertyRuns    int                        `json:"property_runs"`   // 50 for transform, else 0
    Trigger         *planTrigger               `json:"trigger"`         // trigger plans only, else null
}
type planAssert  struct { Text string `json:"text"`; Path []string `json:"path"`; Operator string `json:"operator"`; Value json.RawMessage `json:"value"`; Problem string `json:"problem"` }
type planFixture struct { Name string `json:"name"`; Path string `json:"path"`; Problem string `json:"problem"` }
type planTrigger struct { Type string `json:"type"`; Expression string `json:"expression"`; TimeZone string `json:"time_zone"`
    Windows []planWindow `json:"windows"`; Problem string `json:"problem"` }
type planWindow  struct { Label string `json:"label"`; From string `json:"from"`; Until string `json:"until"`
    ExpectedCount int `json:"expected_count"`; ExpectedFirst []string `json:"expected_first"` }
```
`InputSchemas[name]` is the JSON of the bound schema. For `node.out` it is the upstream node's `out.schema`, and for
`node.out.field` it is that property of the upstream schema. It is `null` when either is missing. Window labels look like
`offset change 2027-03-28T01:00:00Z`, `month 2027-01-31`, `month 2027-02-27` and `year 2027-12-31`.

Example plan for the PRD guard node:
```json
{"schema_version":1,"node_id":"guard","kind":"check","asserts":[],
 "fixtures":[{"name":"fresh_post","path":"tests/fixtures/guard/cases/fresh_post.json","problem":""}],
 "mutants":[{"name":"duplicate_post","path":"tests/fixtures/guard/mutants/duplicate_post.json","problem":""},
            {"name":"dead_link","path":"tests/fixtures/guard/mutants/dead_link.json","problem":""}],
 "input_schemas":{},"property_runs":0,"trigger":null}
```

### 4.3 Assets: `internal/assets/test_template_assets.go` and `internal/assets/typescript/tests/nodes/**`
```go
// NodeTestTemplateDirectory is the root of the node test templates inside NodeTestTemplateFiles.
const NodeTestTemplateDirectory = "typescript/tests/nodes"
//go:embed typescript/tests/nodes
var NodeTestTemplateFiles embed.FS
```
```
internal/assets/typescript/tests/nodes/
  kinds/<kind>/tests/nodes/NODE_ID.test.ts.tmpl     kind ∈ action transform check human trigger store wait map
  workflow_trigger/tests/nodes/_trigger.test.ts.tmpl
  support/tests/nodes/support/node_test_kit.ts       createTestContext, fixture loading, sampleFromSchema, randomFromSchema, validateAgainstSchema, checkPlanAsserts
  support/tests/nodes/support/action_tests.ts        describeActionNode, expectedErrorPathOutcome, FaultAfterEffectGate
  support/tests/nodes/support/transform_tests.ts     describeTransformNode
  support/tests/nodes/support/check_tests.ts         describeCheckNode
  support/tests/nodes/support/human_tests.ts         describeHumanNode
  support/tests/nodes/support/trigger_tests.ts       describeTriggerNode, describeWorkflowTrigger
  support/tests/nodes/support/control_tests.ts       describeStoreNode, describeWaitNode, describeMapNode
```
Template roots are `kinds/<kind>`, `workflow_trigger` and `support`. A file under `support/` ending `.test.ts` is never
copied. S39 adds no `*.test.ts` file anywhere under `internal/assets/typescript/tests/nodes/`: templates end in
`.test.ts.tmpl`, and the support modules import `src/` files that exist only in a compiled project, so `make test-runtime`
(S28 D07, every `*.test.ts` under `internal/assets/typescript`) finds nothing here; T23–T30 run them in a compiled project. Template data is `nodeTestTemplateData{NodeID, PlanJSON string}`.

`kinds/action/tests/nodes/NODE_ID.test.ts.tmpl` (exact; the other kinds differ only in the `describe…` name and its arguments):
```ts
// generated by forge (S39) from verify blocks; do not edit
import { describeActionNode } from "./support/action_tests.ts";
import * as nodeModule from "../../src/nodes/<% .NodeID %>/node.ts";
import { schemas } from "../../src/schemas.ts";
describeActionNode(<% .PlanJSON %>, nodeModule, schemas);
```
Arguments per kind: action/transform `(plan, nodeModule, schemas)` · check/human/store/wait/map `(plan, nodeModule)` ·
trigger `(plan, nodeModule, workflow.trigger)` with `import { workflow } from "../../src/workflow.ts";` ·
`_trigger.test.ts` `describeWorkflowTrigger(plan, workflow.trigger)`.

Support exports (TypeScript; types are erased):
```ts
export interface NodeTestPlan { schema_version: 1; node_id: string; kind: string; asserts: PlanAssert[]; fixtures: PlanFixture[];
  mutants: PlanFixture[]; input_schemas: Record<string, Record<string, unknown> | null>; property_runs: number; trigger: PlanTrigger | null }
export interface NodeModule { definition: NodeDefinition; run(context: NodeContext, inputs: Record<string, unknown>): Promise<unknown> }
export interface TestContextOptions { mode: "live" | "simulate"; runId?: string; stateDirectory?: string; clock?: VirtualClock;
  connector?: FixtureConnectorClient; effectGate?: EffectGate }
export interface TestContext { context: NodeContext; clock: VirtualClock; stateDirectory: string; outputs: Map<string, unknown>; inputs: Record<string, unknown> }
export const testStartInstant = "2027-01-04T09:00:00Z";
export const testRunId = "run-20270104T090000-0a0b0c";
export function createTestContext(definition: NodeDefinition, options: TestContextOptions): TestContext;
  // outputs: for every binding in definition.inputs and idempotency_key, outputs[node][field] = "sample-<node>-<field>"
  //   (whole output {sample: "<node>"} when no field); inputs = resolveInputs(definition, outputs) (S34)
export function sampleFromSchema(schema: Record<string, unknown> | undefined): unknown;   // §4.5 sample rules
export function randomFromSchema(schema: Record<string, unknown> | null, random: () => number): unknown;
export function validateAgainstSchema(value: unknown, schema: Record<string, unknown>): string[];   // problems, [] = valid
export function checkPlanAsserts(asserts: PlanAssert[], output: unknown): string[];               // failed assert texts
export function loadCaseFile(projectDirectory: string, fixture: PlanFixture): { inputs: Record<string, unknown>; expected: unknown };
  // throws Error naming the path when problem is set, the file is missing, or inputs is not a plain JSON object (null, array, string …)
export type FailureName = "401" | "403" | "404" | "429" | "503" | "timeout" | "malformed";
export interface ExpectedOutcome { resolves: boolean; errorName?: string; status?: number; idempotencyReason?: string; calls: number; minimumAdvanceMilliseconds: number }
export function expectedErrorPathOutcome(definition: NodeDefinition, failure: FailureName): ExpectedOutcome;   // §4.7
export class FaultAfterEffectGate extends EffectGate { /* perform: super.perform, then throws TimeoutError once */ }
export function describeActionNode(plan: NodeTestPlan, nodeModule: NodeModule, schemas: Record<string, Record<string, unknown>>): void;
// …describeTransformNode, describeCheckNode, describeHumanNode, describeTriggerNode, describeWorkflowTrigger, describeStoreNode, describeWaitNode, describeMapNode
```
Test names inside the suites are fixed: `contract: <operation> request and response` · `error path: 401` … `error path: malformed` ·
`idempotency: two runs, one effect` · `idempotency: fault after effect` · `case: <name>` · `property: deterministic, pure, schema-valid` ·
`mutant: <name> is caught` · `known good: <name> passes` · `human: payload, reject, timeout, approve` ·
`trigger: <window label>` · `store: survives restart, keys are unique` · `wait: honours timeout` · `map: fan-out is bounded`.

### 4.4 Fixture files (refines 06-contracts.md §7)
| path | format | written by | when |
|---|---|---|---|
| `tests/fixtures/<node>/cases/<name>.json` | `{"schema_version":1,"node_id","name","inputs","expected"}` | S39 stub | check/transform `verify.fixtures` names, only when absent |
| `tests/fixtures/<node>/mutants/<name>.json` | `{"schema_version":1,"node_id","name","inputs"}` | S39 stub | check `verify.mutants`, only when absent |
| `tests/fixtures/<node>/recorded/<name>.json` | S27 `ConnectorFixtureFile` | user or S46 | action `verify.fixtures`; never stubbed |

Stub (two-space JSON, trailing newline):
```json
{
  "schema_version": 1,
  "node_id": "guard",
  "name": "dead_link",
  "inputs": null
}
```
Resolution: a bare name goes to `<folder>` = `cases` (check, transform), `mutants`, or `recorded` (action). A path entry is
used as given (for an action, a path is a recording; for check/transform, a case). Problems:
`fixture "<entry>" must be a name ([a-z0-9_-], up to 64) or a path under tests/fixtures/ ending in .json`.

### 4.5 Assert grammar and sample values
Assert: `out` then zero or more `.<segment>` (`[A-Za-z_][A-Za-z0-9_]*`), spaces, `==` or `!=`, spaces, then a literal:
`'text'` (no `'` inside), a JSON number, `true`, `false` or `null`. The value is stored as JSON (`'queued'` → `"queued"`).
Paths that do not exist in the output compare as `undefined` (so `!=` holds and `==` fails).

`sampleFromSchema`: `string` → first `enum` value, else `"sample"` padded with `x` up to `minLength` and cut to `maxLength` ·
`number`/`integer` → `1` · `boolean` → `true` · `null` → `null` · `array` → `[sample(items)]` · `object` → every property in
byte order → sample · no schema → `{}`. `randomFromSchema` uses the same types with seeded choices: strings of 0–40 chars from
`a-z0-9 ` and one non-ASCII letter `é` (within min/max length), integers −1000…1000, arrays of 0–5 items, optional
properties present with probability ½, and a `null` schema → a random string.

### 4.6 Test context (all suites)
`createTestContext` builds `NodeContextOptions` (S34) with `runId` (`testRunId` unless given), the given mode, a
`VirtualClock(new Date(testStartInstant))`, `stateDirectory` = `fs.mkdtempSync(os.tmpdir() + "/forge-node-test-")` unless
given, `projectDirectory` = the folder two levels above `tests/nodes/support`, `version` `"node-test"`, an `llm` whose
`complete` throws `Error("node tests never call the LLM")`, a registry whose `get(name)` returns the given fixture client
only when `name === definition.connector` (otherwise it throws `WorkflowError("connector_not_configured", …)`), the
effect gate given, or a live gate over the fixture client, or a simulate gate with `simulationLedgerPath(stateDirectory, runId)`,
an `IdempotencyStore(idempotencyStorePath(stateDirectory), () => clock.now())`, `seedBase` = run id, and `traceFile` =
`<state>/trace.jsonl`. It then calls `createNodeContext(options, definition.id, outputs)`.

### 4.7 Error-path outcome table (`expectedErrorPathOutcome`)
`retryable(f)` = `isRetryableError(sampleErrorFor(f), definition.retry.retryOn) && definition.retry.maxRetries > 0`.
`write` = effects `write` or `external_write`.

| failure | not retryable | retryable, read or `replay: safe` write | retryable, `replay: unsafe` write |
|---|---|---|---|
| `401`, `403`, `404` | rejects `ConnectorError` with that status, 1 call | (never retryable by S26 R18) | — |
| `429` (Retry-After 2) | rejects `ConnectorError` 429, 1 call | resolves, 2 calls, advance ≥ 2000 ms when `respectRetryAfter` | resolves, 2 calls (4xx released the key, S27 R12) |
| `503` | rejects `ConnectorError` 503, 1 call | resolves, 2 calls | rejects `IdempotencyError` `unresolved`, 1 call |
| `timeout` | rejects `TimeoutError`, 1 call | resolves, 2 calls | rejects `IdempotencyError` `unresolved`, 1 call |
| `malformed` | rejects `MalformedResponseError`, 1 call | (never retryable) | — |

"Calls" counts `client.calls` entries for `definition.operation`.

No command, model, DTO or exit code is added. The Go errors are S34's: `ErrRenderingTemplate` and `ErrWritingCompiledProject`
(exit 1), and `ErrInvalidInput` (exit 2).

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/assets/typescript/tests/nodes/support/tests/nodes/support/*.ts | new | asset (TS) | §4.3 support modules, §4.5–§4.7 | S34 `internal/assets/typescript/project/src/forge/*.ts` style |
| 2 | internal/assets/typescript/tests/nodes/kinds/*/tests/nodes/NODE_ID.test.ts.tmpl, workflow_trigger/… | new | asset (TS) | §4.3 templates | S34 `typescript/nodes/<kind>/…/node.ts.tmpl` |
| 3 | internal/assets/test_template_assets.go | new | asset | `NodeTestTemplateFiles`, `NodeTestTemplateDirectory` | S34 `internal/assets/typescript_template_assets.go` |
| 4 | internal/services/test_generation_service_plans.go (+ `_test.go`) | new | service | plan structs, fixture rule, assert parser, input schemas | — |
| 5 | internal/services/{action,transform,check,human,trigger,control}_test_generator.go (+ `_test.go`) | new | service | one generator per kind | S34 `typescript_target_definitions.go` |
| 6 | internal/services/test_generation_service.go, `_guards.go`, `_render.go` | new | service | interface, constructor, `NodeKindsWithTestFiles`, `GenerateNodeTests`, render-then-write | internal/services/project_service.go; S34 `template_renderer.go` |
| 7 | internal/services/test_generation_service_test.go, `_golden_test.go`, `_node_test.go` | new | test | T01–T31 | S34 `typescript_target_golden_test.go`, `typescript_target_node_test.go` |
| 8 | internal/services/test_generation_service_golden/{x_posting,all_kinds}/** | new | test data | goldens + `files.txt`, refreshed with `-update` | S34 D17 |
| 9 | docs/features/002-forge-v1/built/S39-node-test-generation.md | new | docs | files, rules, fixture layout | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | nil spec / nil store | `ErrInvalidInput` `spec` / `out`, exit 2, nothing written |
| E02 | spec with only `llm` and `agent` nodes and a webhook trigger | only the support files; returned list = support paths |
| E03 | schedule trigger, no trigger node | `tests/nodes/_trigger.test.ts` written; a node named `trigger` would still get `tests/nodes/trigger.test.ts` (no clash: ids start with a letter) |
| E04 | fixture entries `../x`, `/etc/x.json`, `a b`, `tests/fixtures/x.csv`, a 65-character name | plan fixture with the §4.4 problem; the test fails with it; no file written |
| E05 | a case stub that already exists with real inputs | kept byte for byte; listed in the returned paths; counted as kept |
| E06 | `WriteFile` fails on the third file | `ErrWritingCompiledProject` naming that path, exit 1 |
| E07 | `FileExists` fails for a stub | `ErrWritingCompiledProject` naming the stub path |
| E08 | a template that does not parse (test with an in-memory `fstest.MapFS`) | `NewTestGenerationService` → `ErrRenderingTemplate` naming it |
| E09 | two outputs share a path (MapFS with a support file `NODE_ID.test.ts.tmpl` duplicate) | `ErrRenderingTemplate`; nothing written |
| E10 | check node with no `verify.mutants` | generated test fails with the R16 text |
| E11 | mutant file has `"inputs": null` | that mutant's test fails naming the file |
| E12 | guard body that passes everything | every `mutant:` test fails; diagnostic `caught 0/2` |
| E13 | guard body that rejects everything | `known good:` test fails |
| E14 | human node without `human.timeout` | the R17 timeout text failure |
| E15 | read action with `retry.on: ["5xx"]` | `429` → rejects after 1 call; `503` → resolves after 2 calls |
| E16 | `retry.max: 0` | every failure rejects after 1 call |
| E17 | unsafe external write, `503` then success | rejects `IdempotencyError` `unresolved`; connector called once (no double post) |
| E18 | safe write, timeout then success | resolves after 2 calls with the same idempotency key |
| E19 | wrapper that ignores Retry-After | `error path: 429` fails (advance < 2000 ms) |
| E20 | wrapper that swallows a 401 and returns `{}` | `error path: 401` fails ("expected a rejection") |
| E21 | Europe/London, `0 9,13,18 * * 1-5` | windows at 2027-03-28T01:00Z and 2027-10-31T01:00Z plus three month windows; counts from Go |
| E22 | zone `UTC` | no offset-change windows; three month windows |
| E23 | `every 5 minutes` | window counts in the hundreds; only the first 50 instants stored |
| E24 | trigger zone blank / expression unparseable | plan `problem` set; trigger test fails with it |
| E25 | `src/workflow.ts` trigger differs from the plan (spec changed without regenerating) | `trigger:` test fails naming both values |
| E26 | assert `out.count > 3` | unsupported problem; test fails with the R08 text |
| E27 | assert on an action with no recorded fixture | test `assert needs a recorded fixture: <text>` fails |
| E28 | transform body that sorts its input array in place | `property:` fails with seed, run and input JSON |
| E29 | transform body using `Math.random()` | `property:` fails (second call differs) |
| E30 | store node, second run same key | `seen: true`; other key and run id → `seen: false` |
| E31 | wait node with `timeout: 2h` | clock advanced by exactly 7 200 000 ms |
| E32 | map with 1001 items | `fan_out_too_large` |
| E33 | generator run twice | identical bytes for every file |
| E34 | node prompt or fixture name containing `</script>` or quotes | only inside JSON strings (`json.Marshal` escapes `<`, `>`) |
| E35 | `verify.assert: ["ledger: at most 3 per day", "out.status == 'queued'"]` | only the `out.` assert is in the plan; the `ledger:` one has no problem text and no test (S44 checks it) |
| E36 | case or mutant file with `"inputs": []` or `"inputs": "x"` | that test fails naming the file (not a JSON object) |

## 7. Test plan (TDD order)
Go tests use `storage.NewMemoryFileStore()`, `testutil.DiscardLogger()`, `testutil.FailingFileStore` and a small
`failOnPathFileStore` fake inside `test_generation_service_test.go`. The spec fixture is
`testutil.SpecTestdata(t, "x_posting_valid.yaml")` loaded through `repositories.NewSpecRepository`. The `all_kinds`
spec is built in `test_generation_service_golden_test.go` as a Go literal with one node of each generated kind plus `llm`
and `branch`. The real-node tests compile with S34's `NewTypeScriptTarget(assets.TypeScriptTemplateFiles,
assets.TypeScriptRuntimeFiles, specHash)` into `t.TempDir()` through a local file store, then call `GenerateNodeTests`,
write hand-made `body.ts` files for check and transform nodes, and run `node --test "tests/nodes/**/*.test.ts"` with
`os/exec`. They call `t.Skip("node ≥ 22.18 not available")` when Node is missing or too old, which counts as NOT RUN.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R07 | unit | TestResolveFixtureEntryMapsNamesAndRejectsUnsafePaths | internal/services/test_generation_service_plans_test.go | E04 table; name → folder per kind; path kept |
| T02 | R08 | unit | TestParsePlanAssertAcceptsTheSmallGrammarOnly | internal/services/test_generation_service_plans_test.go | `out.status == 'queued'`, `out != null`, `out.a.b != 3`; E26 |
| T03 | R15 | unit | TestBoundInputSchemasFollowsBindingsToUpstreamSchemas | internal/services/test_generation_service_plans_test.go | `node.out`, `node.out.field`, missing → null |
| T04 | R09, R10, R11, R12, R13 | unit | TestActionTestGeneratorBuildsPlanForReadsAndWrites | internal/services/action_test_generator_test.go | recordings resolved to `recorded/`; asserts kept; no stubs |
| T05 | R08, R14, R15 | unit | TestTransformTestGeneratorBuildsCasesAndPropertyPlan | internal/services/transform_test_generator_test.go | `property_runs` 50; input schemas; case stubs; E35 (`ledger:` assert left out of `asserts`) |
| T06 | R16 | unit | TestCheckTestGeneratorWritesStubsForCasesAndMutants | internal/services/check_test_generator_test.go | stub bytes equal §4.4; zero mutants → plan `mutants: []` |
| T07 | R17 | unit | TestHumanTestGeneratorBuildsPlan | internal/services/human_test_generator_test.go | kind, no fixtures |
| T08 | R18 | unit | TestTriggerWindowsCoverDstAndMonthBoundariesInLondon | internal/services/trigger_test_generator_test.go | E21: two offset windows with labels; counts equal `cron.CountFireTimes`; first instants |
| T09 | R18 | unit | TestTriggerWindowsForUtcAndFrequentSchedules | internal/services/trigger_test_generator_test.go | E22, E23 (≤ 50 stored) |
| T10 | R18 | unit | TestTriggerPlanCarriesProblemForBadZoneOrExpression | internal/services/trigger_test_generator_test.go | E24 |
| T11 | R20 | unit | TestControlTestGeneratorBuildsStoreWaitAndMapPlans | internal/services/control_test_generator_test.go | three kinds |
| T12 | R01 | unit | TestGenerateNodeTestsRejectsNilSpecOrStore | internal/services/test_generation_service_test.go | E01 |
| T13 | R02, R03, R06 | unit | TestGenerateNodeTestsWritesOneFilePerSupportedNodeAndReturnsSortedPaths | internal/services/test_generation_service_test.go | x_posting: action, check, human files; no llm file; support files; sorted list |
| T14 | R02 | unit | TestGenerateNodeTestsWritesWorkflowTriggerTestOnlyWithoutTriggerNode | internal/services/test_generation_service_test.go | E02, E03 |
| T15 | R05, R06 | unit | TestGenerateNodeTestsKeepsExistingFixtureStubs | internal/services/test_generation_service_test.go | E05; returned list still has it |
| T16 | R04, R24 | unit | TestGenerateNodeTestsFailsOnTemplateErrorsAndWritesNothing | internal/services/test_generation_service_test.go | E08, E09 with `fstest.MapFS`; store empty |
| T17 | R23 | unit | TestGenerateNodeTestsMapsStoreFailuresToWritingCompiledProject | internal/services/test_generation_service_test.go | E06, E07 table; exit 1; path named |
| T18 | R22 | unit | TestGenerateNodeTestsIsDeterministic | internal/services/test_generation_service_test.go | E33, E34 |
| T19 | R06 | unit | TestGenerateNodeTestsLogsCountsOnly | internal/services/test_generation_service_test.go | JSON log on a buffer: counts present; no plan text, no fixture names |
| T20 | R03, R22 | unit | TestNodeTestsMatchGoldenXPosting | internal/services/test_generation_service_golden_test.go | every output equals `test_generation_service_golden/x_posting/`; `files.txt`; `-update` rewrites |
| T21 | R02, R03, R22 | unit | TestNodeTestsMatchGoldenAllKinds | internal/services/test_generation_service_golden_test.go | eight generated kinds; `llm`/`branch` absent |
| T22 | R21 | unit | TestGeneratedNodeTestsUseOnlyStrippableSyntaxAndNoLiveConnectors | internal/services/test_generation_service_golden_test.go | scans goldens + embedded support: no `enum `, `namespace `, `@`, import without `.ts`, non-`node:` bare import, `connectors.ts`, `createMcpConnectorClient`, `createAnthropicLlmClient` |
| T23 | R09, R10, R11, R12, R13 | unit | TestGeneratedActionTestsPassOnTheCompiledWrapperWithRealNode | internal/services/test_generation_service_node_test.go | all_kinds: `node --test tests/nodes/<action>.test.ts` exit 0 for a read and an unsafe write |
| T24 | R11 | unit | TestGeneratedActionTestsCatchAWrapperThatSwallowsErrorsWithRealNode | internal/services/test_generation_service_node_test.go | E20: overwrite `src/forge/connector_errors.ts` in the temp copy so `callMapped` returns `{}`; exit ≠ 0, output names `error path: 401` |
| T25 | R14, R15 | unit | TestGeneratedTransformTestsPassAndCatchImpureBodiesWithRealNode | internal/services/test_generation_service_node_test.go | pure body passes; E28, E29 bodies fail with the seed in output |
| T26 | R16 | unit | TestGeneratedCheckTestsRequireEveryMutantCaughtWithRealNode | internal/services/test_generation_service_node_test.go | filled fixtures + real guard → pass; E36 fails naming the file; E10, E11, E12, E13 each fail with their text |
| T27 | R17 | unit | TestGeneratedHumanTestsExerciseRejectAndTimeoutWithRealNode | internal/services/test_generation_service_node_test.go | pass; E14 variant fails with its text |
| T28 | R18, R19 | unit | TestGeneratedTriggerTestsAgreeWithGoCronWithRealNode | internal/services/test_generation_service_node_test.go | London and UTC specs pass; E25 (edit `src/workflow.ts` trigger) fails |
| T29 | R20 | unit | TestGeneratedStoreWaitAndMapTestsPassWithRealNode | internal/services/test_generation_service_node_test.go | E30, E31, E32 |
| T30 | R08, R14 | unit | TestGeneratedAssertsFailClosedWithRealNode | internal/services/test_generation_service_node_test.go | E26, E27 fail with their texts; a true assert passes |
| T31 | R25 | unit | TestNodeKindsWithTestFilesMatchesTheGenerators | internal/services/test_generation_service_test.go | exact order of the eight kinds; equals the set of generator `Kind()` values; no `llm`, `agent`, `branch`; changing the returned slice does not change the next call |

No e2e row: this spec adds no command. S46 (`forge build`) calls `GenerateNodeTests`, and its e2e covers the files.

## 8. Out of scope
- Eval sets and runners for `llm` nodes (S40), trajectory tests for `agent` nodes (S41), and `branch` path coverage and edge tests (S43).
- Running the tests and turning results into `NodeResult`s (S42 L1 runner), and calling the generator from the build (S46).
- Filling the fixture stubs and recordings with real inputs: the user does it (S46 D15 and Q10; the builder profile has no `tests/fixtures/**` write access).
- A live read probe with the user's credentials (PRD §10.2, optional) (deploy-time, S51).
- Wiring: S45 builds `services.NewTestGenerationService(assets.NodeTestTemplateFiles, logger)` and passes it to S46. No command is registered.
- A re-auth notification on 401 (S55 monitors / failure policy). L1 only proves the 401 surfaces as a `ConnectorError` and is not retried.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should asserts support more operators (`<`, `>=`, `contains`)? | No. Only `==` and `!=` (D13). Others fail closed. |
| Q02 | The PRD example has `fixtures: [tests/fixtures/calendar.csv]` for a read action. Should non-JSON fixtures be converted? | No. An action fixture must be a JSON S27 recording. Anything else fails with the §4.4 text. |
| Q03 | Goldens normally live in `internal/services/testdata/golden/`, which is outside this row's Owns. | They live in `internal/services/test_generation_service_golden/` (inside Owns). The orchestrator may move them to `testdata/golden/node_tests/` by widening Owns. |
| Q04 | Should a check node with no known-good case fail? | No. It passes with the diagnostic `no known-good cases; a guard that rejects everything would not be caught`. Only zero mutants fail (PRD rule). |
| Q05 | Which year do trigger windows use? | 2027 (`triggerReferenceYear`), so goldens are stable. |
| Q06 | Should `GenerateNodeTests` read the intent for a blank trigger zone? | No. S34 already refuses a schedule without a zone. A blank zone shows up as a plan problem. |

## 10. Verification
```bash
gofmt -l internal/ && go vet ./...
go build ./...
go test ./internal/services/ -run 'Generator|ResolveFixture|ParsePlanAssert|BoundInputSchemas|TriggerWindows|TriggerPlan|GenerateNodeTests|NodeTestsMatchGolden|GeneratedNodeTests'
go test ./internal/services/ -run 'WithRealNode' -v   # T23–T30: SKIP when node ≥ 22.18 is missing → report NOT RUN
go test ./internal/services/ -run 'TestNodeTestsMatchGolden' -update   # only when goldens change on purpose
make test-runtime
make verify
```

## 11. Research notes
- Erasable TS syntax, `.ts` imports and `import type` in every generated file. See `.work/S39/research.md` R1.
- Mutation tests need known-good cases too, and zero mutants fail. See `.work/S39/research.md` R2.
- Seeded, reproducible property tests without fast-check. See `.work/S39/research.md` R3.
