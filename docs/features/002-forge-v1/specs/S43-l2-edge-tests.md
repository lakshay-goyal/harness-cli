# S43 · L2 edge tests

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 5 · **Depends on:** S05, S21, S34
- **Requirements covered:** REQ-F07
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §10 puts "L2 Edge / integration: schema compatibility · data flow · property tests" between the per-node tests (L1)
and the simulation (L3). PRD §10.3 says: "the producer's real output is fed into the consumer for every edge, which
catches 'schema-compatible but semantically wrong' wiring." Today nothing checks edges at run time. L0-02 (S12 R14–R17)
only checks, statically, that a binding names a field that exists and has a type, because consumers declare no input
schema (S12 D05). The report model has an `Edges []EdgeResult` slot in the L2 `LayerResult` (06-contracts.md §5 S21),
and 06-contracts.md §7 reserves `tests/edges/<from>__<to>.test.ts` for this spec, but no code fills them
(06-context.md: the repo has only the `project` domain).

This spec adds `EdgeTestService` (06-contracts.md §5 "Later services"). For every edge it runs a Go schema-compatibility
check, then writes and runs a TypeScript edge test. The edge test runs the real producer node on seeded sample inputs,
checks that its real output matches the producer's declared schema (including the declared `format`, `enum` and length
rules), feeds that output into the real consumer node, and checks that the consumer accepts it and that the consumer's own
output matches its schema.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `RunEdgeTests(ctx)` is called THE SYSTEM SHALL load the spec at `settings.SpecPath` (`""` = `spec.yaml`) with `SpecService.GetSpec`, and IF that fails THEN return its error unchanged and write nothing. |
| R02 | WHEN the spec is loaded THE SYSTEM SHALL check each edge of `spec.Edges` once, in spec order (a repeated `[from, to]` pair is checked once), and return one `EdgeResult` per checked edge in that order. |
| R03 | IF the spec has no edges THEN THE SYSTEM SHALL return layer status `unknown` with the note `spec has no edges`, run no node and write no file. |
| R04 | WHEN `CheckEdgeCompatibility(spec, from, to)` runs THE SYSTEM SHALL collect the consumer's bindings that name the producer (`<from>.out` or `<from>.out.<field>…`), in input-name order; IF there are none THEN it SHALL mark the edge as a control edge with status `skipped`. |
| R05 | IF `from` or `to` is not a node of the spec, or `from` equals `to`, THEN `CheckEdgeCompatibility` SHALL return status `fail` with one failure naming the problem (`edge names unknown node "<id>"` or `edge connects "<id>" to itself`). |
| R06 | IF the producer declares no output schema, or its schema name is not in `spec.Schemas`, THEN `CheckEdgeCompatibility` SHALL return status `fail` with the failure `<from> declares no output schema` or `schema "<name>" of <from> is not declared`. |
| R07 | WHEN a binding has a field path THE SYSTEM SHALL resolve it step by step through `properties`; IF a step goes into a schema whose type is not `object`, a field is not in `properties`, or the final schema has no `type` THEN it SHALL add one `fail` failure for that binding (the first problem only): `<to>.<input> binds <binding>: <reason>`. |
| R08 | WHEN a binding resolves but a field on its path is not in its parent's `required` list THE SYSTEM SHALL add a `warn` failure `<to>.<input> binds <binding>: field "<field>" is optional, so <to> may receive no value`. |
| R09 | THE SYSTEM SHALL set the compatibility status to `CombineCheckStatuses` of `pass` and the binding statuses, and every compatibility failure SHALL have assertion `schema compatibility` and node id `<to>`. |
| R10 | IF the compatibility status of an edge is `fail` THEN THE SYSTEM SHALL not write or run its edge test, and the edge result SHALL carry the compatibility status and failures; IF the edge is a control edge THEN its result SHALL be `skipped` with no failures and THE SYSTEM SHALL add the note `edge <from> → <to> carries no data`. |
| R11 | WHEN at least one data edge passed compatibility (status `pass` or `warn`) THE SYSTEM SHALL call `EdgeTestFileRunner.CheckVersion` once before writing any file, and IF it fails (context not done) THEN every such edge SHALL get status `error_infra` with the failure `{assertion: "node is available", message: "node is not available: <error>", node_id: <to>}` and no file SHALL be written or run. |
| R12 | WHEN node is available THE SYSTEM SHALL write `tests/edges/edge_harness.ts` (the embedded `assets.EdgeHarnessTS`, byte for byte) once per run, and IF that write fails THEN every such edge SHALL get status `error_infra` with the failure message `cannot write the edge harness: <error>`. |
| R13 | WHEN an edge is tested THE SYSTEM SHALL write `tests/edges/<from>__<to>.test.ts` by replacing the one marker `/*FORGE_EDGE_CASE*/` in `assets.EdgeTestTemplate` with the edge case JSON of §4.3 (from `json.MarshalIndent`, so `<`, `>`, `&`, U+2028 and U+2029 are escaped), and IF that write fails THEN that edge SHALL get status `error_infra` with the failure message `cannot write <path>: <error>`. |
| R14 | WHEN the edge test file is written THE SYSTEM SHALL run it with `EdgeTestFileRunner.RunTestFile` and set the edge status to `CombineCheckStatuses` of the compatibility status and the run status, with the compatibility failures first and then the run failures, each run failure with an empty node id getting node id `<to>`. |
| R15 | THE SYSTEM SHALL set the layer status to `CombineCheckStatuses` of the edge statuses (skipped edges ignored, so a spec with only control edges is `unknown`), and add the notes `node <version>` (when node was checked) and `tested <n> data edges`. |
| R16 | IF the context is done before or during the run THEN THE SYSTEM SHALL return an empty `LayerResult` and the context's error unchanged. |
| R17 | WHEN an edge test runs (TypeScript, `checkEdgeSample`) THE SYSTEM SHALL, for each of `samples` samples (default 3: typical, minimal, maximal), build the producer's inputs from seeded samples of its own producers' schemas, run the producer through `src/main.ts --eval-node <from> --case <file>`, and fail the sample with `producer <from> failed on sample <i>: <message>` when the producer reports an error. |
| R18 | WHEN the producer returns an output THE SYSTEM SHALL validate it against the producer's output schema (type, `required`, `enum`, `minLength`, `maxLength`, `items`, `properties`, and `format` for `date-time`, `uri` and `email` only) and fail the sample with `producer <from> output does not match <schema>: <problems>` when any problem is found. |
| R19 | WHEN the producer's output is valid THE SYSTEM SHALL build the consumer's inputs (bindings to `<from>` take the real output selected by the path; bindings to other producers take seeded samples of their schemas), run the consumer the same way, fail the sample with `consumer <to> rejected the output of <from> on sample <i>: <message>` when it reports an error, and fail with `consumer <to> output does not match <schema>: <problems>` when its output does not validate. |
| R20 | IF `src/main.ts` cannot be started, exits with a code other than 0, exits without printing a result line, prints a last line that is not S40's eval node output (§4.4), prints status `error_infra`, or does not finish within 60 seconds THEN the sample SHALL fail with a message that starts with `[forge-infra]` (followed by S40's `infra_error` text when there is one), so S42's runner reports `error_infra`. |
| R21 | THE SYSTEM SHALL make samples deterministic: sample `i` of edge `<from>__<to>` uses `random.createSeededRandom(random.seedFromText("<from>__<to>:<i>"))`, where `random` is S26's `retry.ts` pair passed in by the generated test file (§4.3), so the harness itself imports no runtime module; the typical sample fills every property, the minimal sample omits every optional property and uses minimum lengths and empty arrays, and the maximal sample uses maximum lengths (or 64 characters when none is declared) and 3 array items; every generated value satisfies its schema. |
| R22 | THE SYSTEM SHALL treat spec text, sample values and node output as data only: they are JSON-encoded into the test file, passed to nodes through a case file, never evaluated as code, never logged by the Go service, and failure problems quote at most the first 200 characters of a value. |
| R23 | WHEN a run finishes THE SYSTEM SHALL log one `info` record `l2 edge tests finished` with the layer status and edge count, and one `warn` record per `error_infra` edge with its endpoints. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Two checks per edge: a cheap Go compatibility check first (static), then the TypeScript data-flow test only when the static check did not fail. A failed static check makes running code pointless. | PRD §10 ("cheap deterministic checks first"); PRD §10.3; .work/S43/research.md #2 |
| D02 | The Go check repeats the binding resolution of L0-02 per edge instead of calling S12's rule: L2 must stand on its own result in the report, and S12 §4 exports no resolver. The rules match S12 R14–R17 (unknown field and missing type fail, optional field warns). | S12 spec R14–R17, D05; 05-architecture.md §8.1 |
| D03 | An edge with no binding from producer to consumer is a control edge: `skipped` with a note. There is no data to feed. A spec whose edges are all control edges gives an L2 layer of `unknown`, never `pass`. | S21 §4.3 (`CombineCheckStatuses` ignores skipped; all skipped → unknown); 05-architecture.md §8.1; Q03 |
| D04 | "Real output" means the producer's own compiled code runs, through the node entry 06-contracts.md §7 already names: `src/main.ts --eval-node <id> --case <file>`. The harness never imports node modules itself, so the only S34 contract it needs is that entry. | 06-contracts.md §7; .work/S43/research.md #2 (verify against the real provider); Q01 |
| D05 | Sample inputs are generated from the upstream schemas (consumers have no input schema, S12 D05) and are seeded with S26's `createSeededRandom`/`seedFromText`, so a failing edge test fails the same way on every run. | S26 §4.4 (`retry.ts` exports); S12 D05; PRD §10 ("property tests") |
| D06 | Three samples per edge (typical, minimal, maximal) cover the boundary cases PRD §10.2 names for inputs (empty, boundary lengths) without a long run. | PRD §10.2 (eval set adversarial cases: empty, boundary lengths); Q04 |
| D07 | `format` is asserted only for `date-time`, `uri` and `email`; other formats are ignored. JSON Schema treats `format` as an annotation by default and relaxed validators ignore unknown formats. This is the "semantic where declared" check. | .work/S43/research.md #1 |
| D08 | Harness problems (eval entry missing, garbled result, timeout) use S42's `[forge-infra]` marker so they become `error_infra`, not `fail`. | 05-architecture.md §8.1; S42 spec D05 (`NodeTestInfraMarker`) |
| D09 | S43 runs test files through its own interface `EdgeTestFileRunner`, which S42's `*NodeTestFileRunner` satisfies. S42 is in the same wave, so S43 cannot import it; the wiring spec connects them. | 05-architecture.md §3.1, §3.3; S42 spec §4.2 |
| D10 | Edges run one after another (no `RunBounded`). ADR 0005 lists per-node L1 runs, not edges, as fan-out. | 05-architecture.md §6 |
| D11 | The generated test file is the fixed template plus one JSON literal (no `text/template`). JSON is a valid TypeScript expression and Go's encoder escapes `<`, `>`, `&`, U+2028 and U+2029, so spec text cannot break out of the literal. | `.claude/rules/simple-code.md` (stdlib, obvious code); 05-architecture.md §8.2 (text is data) |
| D12 | The service writes the two generated files with `projectFileStore.WriteFile` (atomic) and reads no model from them, so there is no repository. Write errors become `error_infra` data and never leak as raw storage errors. | 06-contracts.md §2 (S43 writes `tests/` in the project root); 06-contracts.md §5 S34 (`CompileTarget` writes through a FileStore); `.claude/rules/go-layers.md:14` |
| D13 | The harness never chooses the effect mode. It relies on S34's `--eval-node` entry running with the simulate effect gate, so no `external_write` reaches a live connector before deploy. | 05-architecture.md §8.4; 06-contracts.md §7 (`effect_gate.ts` simulate → ledger); Q02 |

## 4. Contracts
This section refines 06-contracts.md §5 ("Later services": `EdgeTestService`). Go names are in package `services`
unless marked. All unexported Go names of this spec start with `edge` or `schema`, so they cannot clash with S42's
names in the same package.

### 4.1 Service (`internal/services/edge_test_service.go`)
```go
// EdgeTestService runs the L2 edge tests of the workflow (PRD §10.3).
type EdgeTestService interface {
    // RunEdgeTests checks every edge of the spec and returns the L2 layer.
    // Errors: SpecService.GetSpec errors unchanged; ctx.Err() unchanged.
    RunEdgeTests(ctx context.Context) (models.LayerResult, error)
}

// EdgeTestFileRunner runs one TypeScript test file. S42's *NodeTestFileRunner satisfies it.
type EdgeTestFileRunner interface {
    CheckVersion(ctx context.Context) (string, error)
    RunTestFile(ctx context.Context, testFilePath string) (models.NodeResult, error)
}

// EdgeTestDirectory is where the edge tests are written, relative to the project root.
const EdgeTestDirectory = "tests/edges"
// EdgeHarnessFilePath is the shared harness every edge test imports.
const EdgeHarnessFilePath = "tests/edges/edge_harness.ts"
// DefaultEdgeSamples is how many seeded samples each edge test runs.
const DefaultEdgeSamples = 3
// CurrentEdgeCaseSchemaVersion is the version of the edge case JSON in a generated test file.
const CurrentEdgeCaseSchemaVersion = 1

// EdgeTestSettings are the knobs of the edge tests. Zero values mean the defaults.
type EdgeTestSettings struct {
    SpecPath       string // "" = models.DefaultSpecPath
    SamplesPerEdge int    // < 1 = DefaultEdgeSamples
}

// DefaultEdgeTestSettings returns the default settings.
func DefaultEdgeTestSettings() EdgeTestSettings

// EdgeTestFilePath returns "tests/edges/<from>__<to>.test.ts".
func EdgeTestFilePath(from string, to string) string

// NewEdgeTestService builds the L2 edge test service.
func NewEdgeTestService(
    specService SpecService,
    testFileRunner EdgeTestFileRunner,
    projectFileStore storage.FileStore,
    settings EdgeTestSettings,
    logger *slog.Logger,
) EdgeTestService
```

### 4.2 Compatibility (`internal/services/schema_compatibility.go`)
```go
// EdgeBinding is one consumer input bound to a producer's output.
type EdgeBinding struct {
    Input    string   `json:"input"`    // consumer input name
    Producer string   `json:"producer"` // producer node id
    Path     []string `json:"path"`     // fields after ".out"; empty = the whole output
}

// EdgeCompatibility is the static result for one edge.
type EdgeCompatibility struct {
    From, To    string
    DataEdge    bool          // at least one binding of To names From
    Bindings    []EdgeBinding // To's bindings that name From, in input-name order
    Status      models.CheckStatus
    Failures    []models.CheckFailure
}

// ParseOutputBinding splits "draft.out.text" into ("draft", ["text"]); ok is false for any other shape.
func ParseOutputBinding(binding string) (producer string, path []string, ok bool)

// NodeInputBindings returns every parseable binding of a node, in input-name order.
func NodeInputBindings(node models.SpecNode) []EdgeBinding

// CheckEdgeCompatibility runs the static checks of R04–R09 for one edge.
func CheckEdgeCompatibility(spec *models.WorkflowSpec, from string, to string) EdgeCompatibility
```
Failure reasons for R07, exactly: `field "<f>" is not in schema "<name>"`, `"<f>" is inside a value of type <type>, not an object`,
`the bound value has no type`.

### 4.3 Edge case JSON (inside `tests/edges/<from>__<to>.test.ts`)
The generated file is the template with the marker replaced:
```ts
// Generated by forge from spec.yaml (S43). Do not edit; forge rewrites it on every L2 run.
import { runEdgeTest } from "./edge_harness.ts";
import { createSeededRandom, seedFromText } from "../../src/runtime/retry.ts";

runEdgeTest(/*FORGE_EDGE_CASE*/, { createSeededRandom, seedFromText });
```
The JSON (Go struct `edgeCase`, unexported, json tags as shown) for edge `draft → publish` of the x-posting example:
```json
{
  "schema_version": 1,
  "from": "draft",
  "to": "publish",
  "samples": 3,
  "nodes": {
    "draft":     { "kind": "llm",    "out_schema": "Draft",      "inputs": [ { "input": "row", "producer": "next_post", "path": ["row"] } ] },
    "next_post": { "kind": "action", "out_schema": "NextPost",   "inputs": [] },
    "publish":   { "kind": "action", "out_schema": "PostResult", "inputs": [
        { "input": "link", "producer": "draft", "path": ["link"] },
        { "input": "text", "producer": "draft", "path": ["text"] } ] }
  },
  "schemas": {
    "Draft": { "type": "object", "required": ["text"], "properties": {
        "text": { "type": "string", "minLength": 1, "maxLength": 280 },
        "link": { "type": "string", "format": "uri" } } }
  }
}
```
`nodes` holds the producer, the consumer, and every node that the producer's or consumer's bindings name; `schemas`
holds every schema those nodes declare (the subset of `spec.Schemas`, with S05's JSON tags).

### 4.4 TypeScript harness (`internal/assets/typescript/tests/edges/edge_harness.ts`, copied to `tests/edges/edge_harness.ts`)
Zero npm dependencies; Node ≥ 22.18 with type stripping; imports only `node:test`, `node:assert/strict`,
`node:child_process`, `node:fs/promises`, `node:os` and `node:path`. It imports no runtime module: the seeded random comes in as
an `EdgeRandomSource` argument. This keeps `edge_harness.test.ts` runnable in place by `make test-runtime` (it imports
`../../runtime/retry.ts`, the asset-tree path), while the generated test file imports `../../src/runtime/retry.ts` (the compiled path).
```ts
export interface JsonSchema { type: string; properties?: Record<string, JsonSchema>; required?: string[]; items?: JsonSchema;
  enum?: string[]; format?: string; minLength?: number; maxLength?: number; description?: string }
export interface EdgeBinding { input: string; producer: string; path: string[] }
export interface EdgeNode { kind: string; out_schema?: string; inputs: EdgeBinding[] }
export interface EdgeCase { schema_version: 1; from: string; to: string; samples: number;
  nodes: Record<string, EdgeNode>; schemas: Record<string, JsonSchema> }
export type SampleVariant = "typical" | "minimal" | "maximal";          // sample 0, 1, 2; then repeats
export interface EdgeRandomSource { createSeededRandom(seed: number): () => number; seedFromText(text: string): number } // S26 retry.ts
export type EvalOutcome = { output: unknown } | { error: string };   // error = S40's "<ErrorName>: <message>" text
export type EvalNode = (nodeId: string, inputs: Record<string, unknown>) => Promise<EvalOutcome>;

export const INFRA_MARKER = "[forge-infra]";
export const EVAL_NODE_TIMEOUT_MS = 60_000;
export const MAX_QUOTED_VALUE_CHARACTERS = 200;

export function sampleVariant(sampleIndex: number): SampleVariant;
export function generateSample(schema: JsonSchema, random: () => number, variant: SampleVariant): unknown;  // R21
export function validateValue(value: unknown, schema: JsonSchema, path: string): string[];               // R18, problems
export function selectPath(value: unknown, path: string[]): { found: boolean; value?: unknown };
export function buildInputs(node: EdgeNode, edgeCase: EdgeCase, realOutputs: Record<string, unknown>,
  random: () => number, variant: SampleVariant): Record<string, unknown>;
export function evalNodeWithMain(projectDirectory: string, timeoutMs?: number): EvalNode;                // R20; default EVAL_NODE_TIMEOUT_MS
export async function checkEdgeSample(edgeCase: EdgeCase, sampleIndex: number, evalNode: EvalNode, random: EdgeRandomSource): Promise<void>; // throws
export function runEdgeTest(edgeCase: EdgeCase, random: EdgeRandomSource, evalNode?: EvalNode): void; // one node:test test per sample
```
`runEdgeTest` registers `test("<from> → <to> sample <i> (<variant>)", …)` for `i` in `0…samples-1`, with
`evalNode` defaulting to `evalNodeWithMain(process.cwd())` (S42 starts node in the project root). A bad
`schema_version` throws `[forge-infra] unsupported edge case schema_version <n>`.

The `--eval-node` exchange (D04, Q01) is S40's eval node I/O (S40 §4.4, owner of `src/eval_runner.ts`). `evalNodeWithMain`
writes `{"inputs": {…}}` to `case.json` in a fresh `mkdtemp` folder (no `node_id`/`case_id`; S40 makes them optional),
runs `process.execPath` with `["src/main.ts", "--eval-node", <id>, "--case", <file>]` in the project directory
(`execFile`, timeout 60 s, max buffer 8 MiB), removes the folder, and reads the **last non-empty stdout line**, which
`main.ts` prints with exit code 0 (unknown keys are ignored):
```json
{"schema_version":1,"node_id":"draft","case_id":"","status":"ok","output":{"text":"New post: …","link":"https://example.com/a"}}
{"schema_version":1,"node_id":"publish","case_id":"","status":"node_error","error":"ConnectorCallError: status 422"}
{"schema_version":1,"node_id":"publish","case_id":"","status":"error_infra","infra_error":"WorkflowError: connector_not_configured"}
```
Exit 0 with `status` `ok` and an `output` key → `{output}`; exit 0 with `status` `node_error` and a string `error` →
`{error}`; `status` `error_infra` → `[forge-infra] <infra_error>`; a non-zero exit, no line, a non-JSON line, a wrong
`node_id`, or any other `status` → `[forge-infra] …`.

Generated values (R21): `string` → letters from the seeded random with the variant's length (`enum` → a seeded member;
`format: date-time` → an ISO-8601 UTC time from 2026-01-01 plus a seeded number of minutes; `uri` → `https://example.com/<letters>`;
`email` → `<letters>@example.com`); `integer` → a seeded value 0–1000; `number` → the same divided by 10; `boolean` →
seeded; `null` → `null`; `array` → 0 (minimal), 1 (typical) or 3 (maximal) items; `object` → required properties always,
optional ones in typical and maximal only. Format checks: `date-time` matches RFC 3339 and `Date.parse` is a number;
`uri` parses with `new URL`; `email` has one `@` with text on both sides.

### 4.5 Embedded assets (`internal/assets/edge_template_assets.go`)
```go
package assets

// EdgeHarnessTS is the shared L2 edge-test harness, copied to tests/edges/edge_harness.ts.
//go:embed typescript/tests/edges/edge_harness.ts
var EdgeHarnessTS []byte

// EdgeTestTemplate is the per-edge test file; EdgeCaseMarker is replaced with the edge case JSON.
//go:embed typescript/tests/edges/edge.test.ts.tmpl
var EdgeTestTemplate []byte

// EdgeCaseMarker appears exactly once in EdgeTestTemplate.
const EdgeCaseMarker = "/*FORGE_EDGE_CASE*/"
```
The harness self-test `internal/assets/typescript/tests/edges/edge_harness.test.ts` is not embedded and never copied.

### 4.6 Exit codes
No new exit codes and no command. Errors: the spec error's own code (3, 2 or 1) and the context error (mapped by S54).

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/assets/typescript/tests/edges/edge_harness.ts | new | asset (TS) | §4.4 harness | S26 `internal/assets/typescript/runtime/retry.ts` (module style) |
| 2 | internal/assets/typescript/tests/edges/edge_harness.test.ts | new | asset test (TS) | harness self-tests T17–T22 | S26 runtime `*.test.ts` |
| 3 | internal/assets/typescript/tests/edges/edge.test.ts.tmpl | new | asset | §4.3 template, one marker | — |
| 4 | internal/assets/edge_template_assets.go (+ `_test.go`) | new | assets | §4.5 embeds | S26 `internal/assets/typescript_runtime_assets.go` |
| 5 | internal/services/schema_compatibility.go (+ `_test.go`) | new | service (pure) | §4.2 | — |
| 6 | internal/services/edge_test_service.go (+ `_test.go`) | new | service | §4.1, edge case JSON, file writing, run, layer, logging | internal/services/project_service.go |
| 7 | docs/features/002-forge-v1/built/S43-l2-edge-tests.md | new | docs | what was built, checks run and not run | — |

Test fakes live in `edge_test_service_test.go`: `fakeEdgeTestFileRunner` (version or version error; canned
`NodeResult` per path; records paths) and `edgeWriteFailingFileStore` (memory store whose `WriteFile` fails for one chosen
path). Specs for the service tests are small YAML texts written to a memory store and read through S05's
`NewSpecRepository`/`NewSpecService`.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | spec has no edges | layer `unknown`, note `spec has no edges`, no files, no CheckVersion |
| E02 | edge `[draft, publish]` listed twice | one `EdgeResult`, one test run |
| E03 | edge names node `ghost` | `fail`, `edge names unknown node "ghost"`, no file |
| E04 | edge `[draft, draft]` | `fail`, `edge connects "draft" to itself` |
| E05 | consumer binds nothing from producer | `skipped`, note `edge approve → publish carries no data`, no file |
| E06 | every edge is a control edge | layer `unknown` (never `pass`) |
| E07 | producer has no `out.schema` | `fail` `draft declares no output schema` |
| E08 | producer schema `Draft` not in `schemas` | `fail` `schema "Draft" of draft is not declared` |
| E09 | binding `draft.out.title`, no `title` property | `fail` `publish.text binds draft.out.title: field "title" is not in schema "Draft"` |
| E10 | binding `draft.out.tags.name` where `tags` is an array | `fail` `"name" is inside a value of type array, not an object` |
| E11 | bound field with empty `type` | `fail` `the bound value has no type` |
| E12 | binding to optional `link` | `warn` failure; edge test still runs; edge status `warn` when the run passes |
| E13 | binding `draft.out` (whole output) | resolves to the schema itself; no optional warning |
| E14 | node not installed | every testable edge `error_infra`, `node is not available: …`; no file written |
| E15 | writing `edge_harness.ts` fails | every testable edge `error_infra` `cannot write the edge harness: …`; no runs |
| E16 | writing one edge file fails | only that edge `error_infra`; other edges run |
| E17 | schema `description` contains `</script>`, `*/` or U+2028 | JSON-escaped in the literal; file parses; T13 proves it |
| E18 | ctx cancelled before the run or during the second edge | empty layer, `context.Canceled` |
| E19 | runner result failure without node id | node id set to the consumer |
| E20 | producer throws on a sample | sample fails `producer draft failed on sample 1: …` → `fail` |
| E21 | producer output misses required `text` or has `link: "not a url"` | `fail` naming `$.text is required` / `$.link is not a uri` |
| E22 | consumer throws on the real output | `fail` `consumer publish rejected the output of draft on sample 0: …` |
| E23 | consumer output violates its schema | `fail` `consumer publish output does not match PostResult: …` |
| E24 | `src/main.ts` missing, prints nothing, prints non-JSON, or hangs 60 s | message starts `[forge-infra]` → `error_infra` |
| E25 | the same edge run twice | identical samples (seeded); identical results |
| E26 | `enum` with one member, `minLength` > `maxLength` absent, `maxLength` 0 | generator respects the bounds; generated value validates |
| E27 | a 10 000-character produced value fails validation | problem quotes 200 characters then `…` |
| E28 | stale `tests/edges/*.test.ts` from an old spec | left on disk and never run (only paths of current edges run) |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R04 | unit | TestParseOutputBindingSplitsProducerAndPath | internal/services/schema_compatibility_test.go | table: `draft.out`, `draft.out.text`, `a.out.b.c`, bad shapes → ok false |
| T02 | R04, R10 | unit | TestCheckEdgeCompatibilityMarksAnEdgeWithoutBindingsAsControl | internal/services/schema_compatibility_test.go | E05: `DataEdge` false, `skipped`, no failures |
| T03 | R05 | unit | TestCheckEdgeCompatibilityFailsForUnknownOrSelfEdges | internal/services/schema_compatibility_test.go | E03, E04 |
| T04 | R06 | unit | TestCheckEdgeCompatibilityFailsWithoutAProducerSchema | internal/services/schema_compatibility_test.go | E07, E08 |
| T05 | R07, R09 | unit | TestCheckEdgeCompatibilityFailsForUnresolvableFields | internal/services/schema_compatibility_test.go | table E09, E10, E11: exact message, assertion `schema compatibility`, node id = consumer, first problem only |
| T06 | R08, R09 | unit | TestCheckEdgeCompatibilityWarnsForOptionalFields | internal/services/schema_compatibility_test.go | E12 → `warn`; E13 and nested required path → `pass` |
| T07 | R13 | unit | TestEdgeTemplateHasExactlyOneMarker | internal/assets/edge_template_assets_test.go | marker count 1; `EdgeHarnessTS` not empty and exports `runEdgeTest` |
| T08 | R01, R03 | unit | TestRunEdgeTestsReturnsSpecErrorsAndUnknownForNoEdges | internal/services/edge_test_service_test.go | missing spec → S05 `ErrSpecNotFound` unchanged, no files; E01 |
| T09 | R02, R14 | unit | TestRunEdgeTestsWritesAndRunsOneTestPerDataEdgeInSpecOrder | internal/services/edge_test_service_test.go | 3 edges + 1 duplicate: harness and 3 files written, run paths in spec order, statuses copied, E19 node id |
| T10 | R10, R15 | unit | TestRunEdgeTestsSkipsControlEdgesAndFailedCompatibility | internal/services/edge_test_service_test.go | E05 note, E09 not written or run; E06 layer `unknown` |
| T11 | R11 | unit | TestRunEdgeTestsMarksEdgesErrorInfraWhenNodeIsMissing | internal/services/edge_test_service_test.go | E14: no file written, no run |
| T12 | R12, R13 | unit | TestRunEdgeTestsReportsErrorInfraWhenAFileCannotBeWritten | internal/services/edge_test_service_test.go | E15, E16 with `edgeWriteFailingFileStore` |
| T13 | R13, R22 | unit | TestEdgeTestFileHoldsTheEdgeCaseAsEscapedJSON | internal/services/edge_test_service_test.go | §4.3 JSON for the 3-node example (nodes subset, schemas subset, sorted inputs); E17 text decodes back after cutting the template prefix/suffix and contains no raw `</` or U+2028 |
| T14 | R14, R15 | unit | TestRunEdgeTestsCombinesEdgeAndLayerStatuses | internal/services/edge_test_service_test.go | table: pass+pass → `pass`; warn compat + pass run → `warn`; one fail → layer `fail`; infra → `error_infra`; notes `node v22.18.0`, `tested 2 data edges` |
| T15 | R16 | unit | TestRunEdgeTestsReturnsTheContextErrorWhenCancelled | internal/services/edge_test_service_test.go | E18 before and during (fake cancels on first run) |
| T16 | R23, R22 | unit | TestRunEdgeTestsLogsStatusesButNotTestOutput | internal/services/edge_test_service_test.go | `logger.NewWithWriter` buffer has `l2 edge tests finished`, one warn per infra edge, no failure message text |
| T17 | R21 | unit (TS) | generateSample builds valid, seeded samples for every variant | internal/assets/typescript/tests/edges/edge_harness.test.ts | each type, enum, formats, lengths, E26; same seed → same value; `validateValue(generateSample(…))` is empty for 50 seeds |
| T18 | R18 | unit (TS) | validateValue reports each broken rule with its path | internal/assets/typescript/tests/edges/edge_harness.test.ts | type, required, enum, minLength, maxLength, items, date-time/uri/email, unknown format ignored, E27 quote cut |
| T19 | R19 | unit (TS) | buildInputs takes real output for the producer and samples for others | internal/assets/typescript/tests/edges/edge_harness.test.ts | `selectPath` found/not found; whole-output binding |
| T20 | R17, R18, R19 | unit (TS) | checkEdgeSample fails on producer error, bad producer output, consumer error and bad consumer output | internal/assets/typescript/tests/edges/edge_harness.test.ts | fake `EvalNode` and S26 `retry.ts` imported from `../../runtime/retry.ts`: E20–E23 exact messages; a good pair resolves |
| T21 | R20 | unit (TS) | evalNodeWithMain reads the last result line and marks harness problems as infra | internal/assets/typescript/tests/edges/edge_harness.test.ts | temp project with a stub `src/main.ts` printing S40 §4.4 lines: `ok` line → output, `node_error` line → error string, `error_infra` line → `[forge-infra] <infra_error>`, non-zero exit, no line, non-JSON, missing main → `[forge-infra]` (E24); a stub that sleeps with `timeoutMs` 200 → `[forge-infra]`; default timeout is 60 000 ms |
| T22 | R21 | unit (TS) | the same edge gives the same samples on every run | internal/assets/typescript/tests/edges/edge_harness.test.ts | E25: two `checkEdgeSample` runs record equal inputs |
| T23 | R14, R17 | e2e (handed to wire-wave-5, S45) | TestVerifyLayerL2RunsEdgeTestsOnACompiledProject | tests/e2e/wave_05_e2e_test.go | with Node ≥ 22.18 (else NOT RUN): compile the x-posting example, run L2 through the wired service with S42's runner; one edge result per edge; files under `tests/edges/` |

## 8. Out of scope
- The node entry `src/main.ts --eval-node` itself and its simulate-mode guarantee (S34, S40); the L1 node tests (S39, S42); the L3 simulation (S44).
- Deleting stale edge test files (E28); `forge compile` owns cleaning the generated project.
- The ladder order, thresholds and whether L2 is mandatory for a spec with no data edges (S54).
- **Wiring (S45, wire-wave-5) must:** build `services.NewEdgeTestService(specService, nodeTestFileRunner, app.ProjectFileStore, services.DefaultEdgeTestSettings(), logger)`
  where `nodeTestFileRunner` is S42's `services.NewNodeTestFileRunner(…)` value (it satisfies `EdgeTestFileRunner`), pass the
  service to S54's verify service, and add T23.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | What case file and result line does `src/main.ts --eval-node` use? 06-contracts.md §7 names the entry only. | Resolved: S40 §4.4 owns it (case `{"inputs": {…}}`; last line with `status` `ok`/`node_error`/`error_infra`, exit 0). §4.4 reads exactly that; anything else is `[forge-infra]`, so a mismatch shows as `error_infra`, never as a pass. |
| Q02 | Does `--eval-node` always run with the simulate effect gate? | Assumed yes (D13). The harness passes no mode and no secrets. |
| Q03 | Should a control edge be `skipped` or `pass`? | `skipped` with a note (D03); a spec with only control edges gives L2 `unknown`. |
| Q04 | How many samples per edge? | 3 (typical, minimal, maximal), `DefaultEdgeSamples`. |
| Q05 | Which formats are asserted? | `date-time`, `uri`, `email` (D07); the rest are ignored. |
| Q06 | How do producers that read a connector (action nodes) or call the LLM run under `--eval-node`? | S40's eval runner has no connectors (`connector_not_configured` → `error_infra`) and uses the live LLM client unless `FORGE_EVAL_LLM_FIXTURE` is set. Such edges are `error_infra` until fixture connectors exist for `--eval-node`: L2 stays fail-closed and is never a false pass. A later spec should give `--eval-node` S27's fixture connectors (as S35 does). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/assets/... ./internal/services/... -run 'Edge|ParseOutputBinding|CheckEdgeCompatibility'
node --test internal/assets/typescript/tests/edges/edge_harness.test.ts   # needs Node >= 22.18, else NOT RUN
make test-runtime   # if it globs internal/assets/typescript/**/*.test.ts; otherwise report the line above
gofmt -l internal/ | (! grep .)
make verify
```

## 11. Research notes
- `format` is an annotation by default; asserting only a small known set is the relaxed, common choice (D07) — `.work/S43/research.md` #1.
- Schema comparison misses semantic mismatches; run the real producer and feed the real consumer (D01, D04) — `.work/S43/research.md` #2.
- The `[forge-infra]` marker and the JUnit traps come from S42's experiments (D08) — `.work/S43/research.md` #3.
