# S34 · TypeScript compiler scaffold

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 4 · **Depends on:** S05, S18, S26, S27
- **Requirements covered:** REQ-F06, REQ-NF02
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
The PRD's spec compiler (§6, 00-prd.md:152-153) turns the signed Workflow Spec into a runnable project, and the build
phase (§8 phase 3, 00-prd.md:364-382) needs most of that project to come from deterministic templates ("templates
~78%: scaffold, retries, idempotency, tracing"), with the LLM writing only prompts and node bodies. Today Forge has no
compiler, no template assets, no way to run `node`, and no `forge compile` command (`.work/S34/findings.md`: only
`init`, `status` and `version` exist, internal/cli/root_command.go:11). S26 and S27 ship the TypeScript runtime
modules, but nothing copies them into a project or joins retry, idempotency, the effect gate and tracing into one node
wrapper (S27 D07, D16). Without this spec, S39 (node tests), S40 (evals), S43 (edge tests), S44 (simulation) and S46
(build) have no project to write into or run.

## 2. Requirements
"Unsupported" below always means `ErrCompileSpecUnsupported` (exit 2) naming the node id (or `trigger`/`edges`), the
field and the reason of §4.8, with nothing written.

| id | EARS requirement |
|---|---|
| R01 | WHEN the user runs `forge compile` THE SYSTEM SHALL compile `spec.yaml` (in `FORGE_DIR`) with the intent for target `typescript` into the project folder (`FORGE_PROJECT_DIR`), check the result with Node, print the §4.10 summary and exit 0. |
| R02 | WHEN `--target <name>` is given THE SYSTEM SHALL use the registered target with that name. IF no registered target has that name THEN it SHALL exit 2 with `ErrUnknownCompileTarget` listing the registered names in byte order, and write nothing. |
| R03 | WHEN `--out <dir>` is given THE SYSTEM SHALL write into a local file store rooted at `<dir>` (relative to the working folder) instead of the project folder. IF `--out` is given but blank after trimming THEN it SHALL exit 2 with `ErrInvalidInput` naming `out`. |
| R04 | WHEN the target is `typescript` THE SYSTEM SHALL first run `<FORGE_NODE_COMMAND> --version` (default `node`). IF the program cannot be found or started THEN it SHALL exit 9 with `ErrNodeNotInstalled`; IF the version is below 22.18.0 THEN exit 9 with `ErrNodeTooOld` naming the found and the minimum version; IF the output is not `vMAJOR.MINOR.PATCH` (optional pre-release suffix) or the command exits non-zero THEN exit 9 with `ErrNodeVersionUnreadable`. In every case nothing SHALL be written. |
| R05 | IF the spec is missing, unreadable or malformed, or the intent is missing, unreadable or malformed THEN THE SYSTEM SHALL return the S05 / S04 service error unchanged (exit 3, 1 or 2) and write nothing. |
| R06 | IF S05's `CheckSpec` reports any problem THEN THE SYSTEM SHALL exit 2 with `ErrCompileSpecInvalid` giving the number of problems and the first one's path and message, and write nothing. |
| R07 | WHEN the TypeScript target compiles THE SYSTEM SHALL render every file under `typescript/project/` once, and for each spec node, in spec order, every file under `typescript/nodes/<kind>/`, discovering files by walking the embedded folders (no hand-kept list). A kind without a folder SHALL produce no node files. |
| R08 | WHEN a template's path is turned into an output path THE SYSTEM SHALL strip the template root, replace every path segment (or file-name stem) that equals `NODE_ID` with the node id, and strip a final `.stub.tmpl` or `.tmpl`. A file ending `.tmpl` SHALL be rendered with Go `text/template` (delimiters `<%` `%>`, option `missingkey=error`); any other file SHALL be copied byte for byte. |
| R09 | WHEN an output path comes from a `.stub.tmpl` file THE SYSTEM SHALL treat it as LLM-owned: write it only when the output store does not already have that path, list it in `LLMOwnedFiles` either way, and list it in `KeptFiles` when it already existed. Every other output SHALL be written every time. |
| R10 | WHEN the TypeScript target compiles THE SYSTEM SHALL copy every file under `assets.TypeScriptRuntimeDirectory` of `assets.TypeScriptRuntimeFiles` to `src/runtime/<same relative path>`, byte for byte, except files whose name ends in `.test.ts`. |
| R11 | IF two sources produce the same output path, or a template fails to parse or render THEN THE SYSTEM SHALL exit 1 with `ErrRenderingTemplate` naming the template path, and write nothing. |
| R12 | THE SYSTEM SHALL compute every output in memory first and write only after all outputs are known, in byte order of output path, each with `FileStore.WriteFile` (atomic per file). IF a write fails THEN it SHALL exit 1 with `ErrWritingCompiledProject` naming the path and keeping the cause; files already written stay (a re-run overwrites them). |
| R13 | WHEN a compile succeeds THE SYSTEM SHALL return a `CompileResult` with the target name, the output root, every output path in byte order (`Files`), `TemplatedFiles` = outputs that are not LLM-owned (runtime copies included), `LLMFiles` = LLM-owned outputs, `LLMOwnedFiles`, `KeptFiles` (both sorted, never nil), the spec hash from S05's `SpecHash`, `Checked` and `NodeVersion`. |
| R14 | THE SYSTEM SHALL be deterministic: the same spec, intent and template files SHALL produce byte-identical outputs and an identical `CompileResult` on every run and machine. No output SHALL contain a time, a random value, an absolute path or the user name. |
| R15 | WHEN the TypeScript target builds the per-node `definition` THE SYSTEM SHALL produce the canonical JSON of §4.6 (keys in the documented order, no spaces) from the spec node, following the mapping rules R16–R22. |
| R16 | WHEN a node has `uses` THE SYSTEM SHALL parse it as `mcp:<connector>/<operation>` (connector `^[a-z0-9][a-z0-9._-]*$`, operation `^[A-Za-z0-9_.-]+$`). IF it does not match THEN the spec is unsupported. |
| R17 | WHEN a node has `in` bindings THE SYSTEM SHALL turn each `<node>.out` or `<node>.out.<field>` into `{"node":…,"field":…}` (field omitted for the whole output), sorted by input name. IF a binding has another form, or names a node that does not come earlier in the run order THEN the spec is unsupported. |
| R18 | WHEN a node has `idempotency_key` THE SYSTEM SHALL parse `sha256(<part>, …)` or a single `<part>`, where a part is `run_id`, `<node>.out` or `<node>.out.<field>` naming an earlier node, into a list of parts. IF the text has another form, or a node with effects `write` or `external_write` has no key THEN the spec is unsupported. |
| R19 | WHEN a node is mapped THE SYSTEM SHALL map `retry` to S26's `RetryPolicy`: no `retry` → `maxRetries` 0 and `retryOn` `["429","5xx","timeout"]`; otherwise `retryOn` = `retry.on` (or that default when empty), `maxRetries` = `retry.max`, `backoff` = `retry.backoff` (or `exponential` when blank), `respectRetryAfter` = `retry.respect_retry_after`; always `baseDelayMilliseconds` 1000, `maxDelayMilliseconds` 60000, `maxRetryAfterSeconds` 300 and `seed` 0 (the run fills it, R27). IF `retry.max` is above 10, or a `retry.on` entry is not `429`, `5xx`, `timeout` or `500`…`599` THEN the spec is unsupported. |
| R20 | WHEN the run order is computed THE SYSTEM SHALL sort the nodes topologically over `edges` (Kahn's method, ties broken by spec order). IF an edge names an unknown node, or the edges form a cycle THEN the spec is unsupported (field `edges`). |
| R21 | WHEN a `check` node has `on_fail` THE SYSTEM SHALL accept blank or `stop` (the run fails) and `route(<id>)` where `<id>` is a direct successor of the check. IF it is anything else THEN the spec is unsupported. |
| R22 | WHEN the trigger is `schedule` or `poll` THE SYSTEM SHALL write its time zone as `trigger.tz`, else the intent's `owner_timezone`. IF both are blank THEN the spec is unsupported (node `trigger`, field `tz`). |
| R23 | WHEN `src/schemas.ts` is generated THE SYSTEM SHALL write, for every schema in byte order of name, a TypeScript type (§4.7 mapping) and one `schemas` object holding each schema as JSON Schema with `additionalProperties: false` on every object. IF a schema name is not `^[A-Z][A-Za-z0-9_]*$`, or an `llm` node's `out.schema` names a schema that is missing or not of type `object` THEN the spec is unsupported. |
| R24 | THE SYSTEM SHALL generate only TypeScript that Node runs with type stripping: no `enum`, no `namespace`, no parameter properties, no decorators, every relative import ending in `.ts`, type-only imports written as `import type`, and no static import of anything other than `node:` modules and relative files. |
| R25 | WHEN files are written THE SYSTEM SHALL produce `package.json` and `tsconfig.json` exactly as §4.5 shows (`"type": "module"`, `engines.node >=22.18.0`, pinned `@anthropic-ai/sdk` 1.14.0 and `@modelcontextprotocol/client` 2.4.0, and the spec hash under `forge.spec_hash`). |
| R26 | WHEN the TypeScript target finishes writing THE SYSTEM SHALL run `node src/main.ts --check` in the output root with a 60 s timeout. WHEN it exits 0 and its first stdout line is the JSON `{"ok":true,"nodes":<n>,"spec_hash":"<hash>"}` with `n` = the node count and the spec hash THE SYSTEM SHALL set `Checked = true`. IF it exits non-zero, prints anything else, or times out THEN it SHALL exit 6 with `ErrCompileCheckFailed` holding the exit code and a detail of at most 200 characters (the last non-blank stderr line, or `timed out after 60s`), keeping the written files. IF node cannot be started at this point THEN exit 9 `ErrNodeNotInstalled`. |
| R27 | WHEN the generated node wrapper performs a read (effects `none`/`read` with a connector) THE SYSTEM SHALL call `withRetry` (S26) around the connector call, with the node's retry policy and `seed = seedFromText(runId + ":" + nodeId)`, mapping every `ConnectorCallError` before `withRetry` sees it (R29). |
| R28 | WHEN the generated node wrapper performs a write (effects `write`/`external_write`) THE SYSTEM SHALL compose, in this order, `withRetry` → `IdempotencyStore.performOnce({run_id, node_id, key, replay})` → `EffectGate.perform({…, idempotency_key: key})` → connector, with `key = hex(sha256(canonicalJson(values of the key parts)))` (64 lowercase hex, no `sha256:` prefix, the S27 Q09 key format) and `replay` = the node's `replay` (`unsafe` when blank). |
| R29 | WHEN a `ConnectorCallError` reaches the wrapper THE SYSTEM SHALL map kind `status` to S26 `ConnectorError{connector, operation, status, retryAfterSeconds, cause}` (its code is S26's: `unauthorized` for 401/403, else `connector_error`; S26 R34), kind `timeout` to `TimeoutError{connector, operation, cause}`, kind `malformed` to `MalformedResponseError{connector, operation, reason: "connector returned a malformed result", cause}`, and rethrow kinds `tool_error` and `invalid_input` unchanged. |
| R30 | WHEN `src/main.ts` runs THE SYSTEM SHALL support `--check`, `--run-once [--run-id <id>]`, `--simulate …` and `--eval-node <id> --case <file>` with the exit codes of §4.9: `--simulate` SHALL load `./runtime/sim/run_simulation.ts` (S35) with a dynamic `import()` and return `runSimulationFromArguments(process.argv.slice(2), simulationWorkflow)`, where `simulationWorkflow` (exported by `workflow.ts`) satisfies S35's `SimulationWorkflow`; `--eval-node` SHALL load `./eval_runner.ts` (S40) the same way; either SHALL exit 2 with `<module> is not part of this project` when the module is missing. |
| R31 | WHEN `--run-once` runs THE SYSTEM SHALL execute the nodes in `workflow.ts` order in live mode as §4.9 describes (branch and check routing, human approvals, run record and one span per node) and print one summary JSON line. |
| R32 | WHEN `LoadNodeConfig` is called THE SYSTEM SHALL read `FORGE_NODE_COMMAND` (blank → `node`). IF the value contains a NUL byte or a line break THEN it SHALL return `ErrInvalidInput` naming `FORGE_NODE_COMMAND`. |
| R33 | WHEN `NodeRunner.Run` is called THE SYSTEM SHALL run `[nodeCommand, Arguments…]` through S18's `ProcessRunner` in `Directory` with `Environment` (nil = Forge's environment) and `Timeout`, and return the exit code, stdout, stderr and the duration measured with the injected clock; a non-zero exit is a result, not an error. `CheckVersion` SHALL run `[nodeCommand, "--version"]` with a 10 s timeout and return stdout trimmed; IF node exits non-zero THEN it SHALL return `apperrors.ErrNodeVersionUnreadable` (Output = the trimmed stderr, ≤ 200 chars); IF it cannot start THEN it SHALL return the raw start error. |
| R34 | WHEN a compile fails THE SYSTEM SHALL log the failure once with `logger.Error` (target, error code) and return the typed error. WHEN it succeeds it SHALL log at info level with the target and the file counts. |
| R35 | WHEN a node fails with an error that has a `code` THE SYSTEM SHALL write that code as the node span's `error_code`, and WHEN the run fails at that node it SHALL set `RunSummary.error_code` to the same code, unchanged (S27's `RunRecord` has no such field), so a connector 401 or 403 ends with `unauthorized`. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The project layout, runtime folder and `main.ts` modes follow 06-contracts §7; S34 owns the layout and refines it (adds `src/schemas.ts`, `src/forge/*`, `tests/forge/*`, `connectors.json`, `--check`, and `body.ts` for `check` and `branch` nodes). | 06-contracts.md §7 ("S34 owns the layout") |
| D02 | Go turns each node into one canonical JSON `definition`; node templates only embed it, and the logic lives in verbatim, unit-tested harness files (`src/forge/*.ts`). The less a template computes, the less there is to verify. | PRD §6 (00-prd.md:153); REQ-NF02 (02-requirements.md:37) |
| D03 | Templates are discovered by walking `typescript/project/` and `typescript/nodes/<kind>/`; a later spec adds a template by adding a file (S40 adds `project/src/eval_runner.ts.tmpl`). | 05-architecture.md §3.8 |
| D04 | `.stub.tmpl` marks LLM-owned files (prompts and bodies). They are written only when absent, so recompiling never erases what S46 wrote. Their count is `LLMFiles`. | PRD §8 phase 3 (00-prd.md:369-373); 06-contracts.md §5 (`TemplatedFiles, LLMFiles`) |
| D05 | Template delimiters are `<%` `%>`, so prompt stubs and TS code can contain `{{ }}` freely. | Go `text/template` `Delims`; D02 |
| D06 | Runtime files are copied verbatim, skipping `*.test.ts`. | S26 Q01, §8 (specs/S26-ts-runtime-core.md:452, 462); coordinator note 2026-11-28 |
| D07 | Node ≥ 22.18 runs `.ts` with type stripping by default; generated code avoids non-erasable syntax, uses `.ts` import paths and `import type`, `"type": "module"`, and the Node-recommended tsconfig. | `.work/S34/research.md` #1 (https://nodejs.org/api/typescript.html) |
| D08 | `package.json` pins `@anthropic-ai/sdk` 1.14.0 and `@modelcontextprotocol/client` 2.4.0 (S27's default v2 package names). They are only loaded lazily in live mode, so `--check`, tests and simulation need no `npm install`. | `.work/S34/research.md` #2, #3; S26 §4.5 `anthropicSdkPackage`; S27 §4.5 `mcpClientPackage` |
| D09 | Wrapper order: `withRetry` → `performOnce` → `EffectGate.perform` → connector; `ConnectorCallError` is mapped inside `performOnce`'s effect so its 4xx `status` releases the key (S27 R12). With `replay: unsafe`, a 5xx leaves the key `begun`, so the retry stops with `IdempotencyError unresolved` instead of risking a second post. | S27 D07, D16, R11, R12; coordinator note 2026-11-28 |
| D10 | Retry seed is `seedFromText(runId + ":" + nodeId)`. The LLM client is built with S26's `createAnthropicLlmClient({mode, environment: process.env})` (its own `maxRetries: 0`), and the wrapper wraps it in `withRetry`. | S26 D08, D09 (specs/S26-ts-runtime-core.md:67-68); coordinator note |
| D11 | Idempotency logs: `<FORGE_DIR>/idempotency.jsonl` in live mode (`idempotencyStorePath`); S35 passes `simulationIdempotencyStorePath`. | S27 §4.2; coordinator note |
| D12 | Unknown or unmappable spec parts (uses form, key grammar, retry above S26's limits, cycles, missing time zone) stop the compile with exit 2. Nothing is guessed. | 05-architecture.md §8.1; S26 Q02 (maxRetries ≤ 10) |
| D13 | A write node needs an idempotency key at compile time, because `EffectGate.perform` requires `idempotency_key`. | S27 §4.3 `EffectRequest.idempotency_key` |
| D14 | The Node check runs before anything is written (version) and after writing (`--check` loads every module through static imports). A broken load is a check that ran and failed: exit 6. A missing or old Node is exit 9. | 06-contracts.md §3 (codes 6, 9; `ErrNodeNotInstalled`); SPEC-NOTES S34 |
| D15 | `NodeRunner` reuses S18's `ProcessRunner`; the version rule (≥ 22.18.0) is a service guard, so the adapter stays a dumb pipe. | S18 D12 (specs/S18-codex-judge-adapter.md:57); 05-architecture.md §2 (adapters hold no business rules) |
| D16 | `CompileService` decides "TypeScript needs Node" by target name; the `CompileTarget` interface stays exactly as 06-contracts §5 defines it. The spec hash is passed to the target as a function (S05's `SpecHash`). | 06-contracts.md §5 (CompileTarget) |
| D17 | Goldens live in `internal/services/testdata/golden/typescript/<case>/`, refreshed with `go test ./internal/services/ -run Golden -update`. `src/runtime/**` is not stored in goldens (it belongs to S26/S27); a `files.txt` lists every output path. | SPEC-NOTES S34 ("golden tests with update flag"); 08-workflow.md:57 Owns |
| D18 | `forge compile` reads `spec.yaml` (`models.DefaultSpecPath`) and changes no phase in `state.json`; the build phase and its gate belong to S46. | 06-contracts.md §1 (`forge build` gate `build_compiled`, S46) |
| D19 | Text strings that come from the spec reach TS only as JSON (via `encoding/json`), never spliced as code, and prompt stubs put inputs inside a fenced data block. | 05-architecture.md §8.2 |
| D20 | Simulation seam: `src/forge/simulation_adapter.ts` turns the `WorkflowModule` into S35's `SimulationWorkflow`; its `runOnce(context)` builds the node context from `context.runtime` (simulate gate, idempotency store, fixture connector and LLM, `traceFile`), uses `context.clock`, answers human nodes with `context.decideApproval`, and seeds retries from `context.seed`. Its `stateDirectory` is the S35 run directory (the folder of `context.runtime.traceFile`), so run records and `store` files of a simulation never touch the live `.forge/` state. Runtime errors are rethrown (`rethrowRuntimeErrors`) so S35 can tell `retry_exhausted` and `unresolved` from `workflow_failed`. `main.ts` passes `simulationWorkflow`, the trigger carries `type`, and `version` is `spec-<12 hex>` (readers must not parse it as semver). | S35 §4.2, §4.3, D01, D02 (specs/S35-ts-simulation-harness.md:58-59, 103-185); coordinator note 2026-11-28 |
| D21 | The run carries the failing error's `code` through unchanged (span `error_code`, `RunSummary.error_code`), with no S34 mapping table. S26 owns the codes; S55's auth monitor matches `unauthorized` and S51's `secret_missing` on the final run. | S26 D18, R34; S55 R10; cross-spec S34 |

## 4. Contracts
Refines 06-contracts.md §5 (S26/S27/S34 block) and §7. Nothing is renamed.

### 4.1 Models — `internal/models/compile.go`
```go
// CompileTargetTypeScript is the name of the TypeScript compile target.
const CompileTargetTypeScript = "typescript"

// CompileResult says what one compile wrote.
type CompileResult struct {
    Target         string   `json:"target"`
    OutDirectory   string   `json:"out_directory"`   // the output store's RootDirectory()
    Files          []string `json:"files"`           // every output path, byte order
    TemplatedFiles int      `json:"templated_files"` // outputs that are not LLM-owned (runtime copies included)
    LLMFiles       int      `json:"llm_files"`       // LLM-owned outputs (prompts, bodies)
    LLMOwnedFiles  []string `json:"llm_owned_files"` // never nil
    KeptFiles      []string `json:"kept_files"`      // LLM-owned files that already existed; never nil
    SpecHash       string   `json:"spec_hash"`       // S05 SpecHash: 64 lowercase hex
    Checked        bool     `json:"checked"`
    NodeVersion    string   `json:"node_version,omitempty"` // "v22.18.0"
}
```

### 4.2 Errors — `internal/apperrors/compile_errors.go`
| error | fields | exit | ErrorCode | message |
|---|---|---|---|---|
| `ErrUnknownCompileTarget` | Name; Known []string | 2 | `unknown_compile_target` | `unknown compile target "<name>"; known targets: typescript` |
| `ErrCompileSpecInvalid` | ProblemCount int; FirstPath, FirstMessage string | 2 | `compile_spec_invalid` | `spec.yaml has 3 problems; first: nodes[2].effects: …; run forge spec validate` |
| `ErrCompileSpecUnsupported` | NodeID, Field, Reason string | 2 | `compile_spec_unsupported` | `cannot compile node "publish" field uses: <reason>` |
| `ErrRenderingTemplate` | TemplatePath string; Err error (Unwrap) | 1 | `template_render_failed` | `rendering template typescript/nodes/llm/…: <cause>` |
| `ErrWritingCompiledProject` | Path string; Err error (Unwrap) | 1 | `compile_write_failed` | `writing src/workflow.ts: <cause>` |
| `ErrNodeNotInstalled` | Command string; Err error (Unwrap) | 9 | `node_not_installed` | `node is not installed or cannot start ("node"); install Node 22.18 or newer, or set FORGE_NODE_COMMAND` |
| `ErrNodeTooOld` | Command, Found, Minimum string | 9 | `node_too_old` | `node v20.11.1 is too old; Forge needs v22.18.0 or newer` |
| `ErrNodeVersionUnreadable` | Command, Output string (≤ 200 chars) | 9 | `node_version_unreadable` | `cannot read the node version from "<output>"` |
| `ErrCompileCheckFailed` | ExitCode int; Detail string (≤ 200 chars) | 6 | `compile_check_failed` | `the compiled project does not load (node exit 1): <detail>` |
Every error has `NewErr…` with the fields in table order. Control characters in Name/Detail/Output are printed as `?`.

### 4.3 Config — `internal/config/node_config.go`
```go
const NodeCommandEnvName = "FORGE_NODE_COMMAND"
const DefaultNodeCommand = "node"
const NodeCheckTimeout = 60 * time.Second   // not an env var (06-contracts §4 lists none)

// NodeConfig says which program runs generated TypeScript.
type NodeConfig struct { Command string }

// LoadNodeConfig reads FORGE_NODE_COMMAND (blank → "node").
func LoadNodeConfig() (NodeConfig, error)
```

### 4.4 Adapter, services and command
```go
// internal/adapters/node_runner.go
const nodeVersionTimeout = 10 * time.Second
type NodeRunRequest struct { Directory string; Arguments, Environment []string; Timeout time.Duration }
type NodeRunResult struct { ExitCode int; Stdout, Stderr []byte; Duration time.Duration }
type NodeRunner interface {
    Run(ctx context.Context, request NodeRunRequest) (NodeRunResult, error)
    CheckVersion(ctx context.Context) (string, error) // trimmed stdout; *apperrors.ErrNodeVersionUnreadable on a non-zero exit; raw error when node cannot start
}
// No error type lives in adapters (D16): a non-zero `--version` exit is returned as apperrors.ErrNodeVersionUnreadable,
// which the service passes through unchanged; any other CheckVersion error becomes ErrNodeNotInstalled.
func NewNodeRunner(nodeCommand string, processRunner ProcessRunner, clock func() time.Time) NodeRunner

// internal/services/compile_service.go
type CompileTarget interface {
    Name() string
    Compile(spec *models.WorkflowSpec, intent *models.IntentContract, out storage.FileStore) (models.CompileResult, error)
}
type CompileService interface {
    Compile(ctx context.Context, targetName string, outDirectory string) (models.CompileResult, error) // targetName "" = typescript; outDirectory "" = project store
    TargetNames() []string // byte order
}
const minimumNodeVersion = "22.18.0"
func NewCompileService(specService SpecService, intentService IntentService, targets []CompileTarget,
    projectFileStore storage.FileStore, openOutputStore func(directory string) storage.FileStore,
    nodeRunner adapters.NodeRunner, checkTimeout time.Duration, logger *slog.Logger) (CompileService, error)
    // ErrInvalidInput("targets", "duplicate target <name>" | "a target has a blank name") on bad targets
// compile_service_guards.go
func (service *compileService) guardOutDirectory(outDirectory string) error
func guardNodeVersion(nodeCommand string, versionText string) error   // parses v<maj>.<min>.<patch>[-pre]
func evaluateCompileCheck(result adapters.NodeRunResult, nodeCount int, specHash string) error

// internal/services/typescript_target.go
func NewTypeScriptTarget(templateFiles fs.FS, runtimeFiles fs.FS, hashSpec func(*models.WorkflowSpec) (string, error)) (CompileTarget, error)
    // parses every .tmpl at construction → ErrRenderingTemplate on a parse error
// typescript_target_definitions.go: buildNodeDefinition, parseUses, parseInputBinding, parseIdempotencyKey,
//   mapRetryPolicy, orderNodes (Kahn), checkOnFail, triggerTimeZone   (each ≤ 40 lines)
// typescript_target_schemas.go: renderSchemaTypes, schemaToJSONSchema
// internal/services/template_renderer.go
type renderedFile struct { Path string; Content []byte; LLMOwned bool; Source string }
type templateRenderer struct { files fs.FS; templates map[string]*template.Template }
func newTemplateRenderer(files fs.FS) (*templateRenderer, error)
func (renderer *templateRenderer) renderProject(data projectTemplateData) ([]renderedFile, error)
func (renderer *templateRenderer) renderNode(kind string, data nodeTemplateData) ([]renderedFile, error)
func copyRuntimeFiles(runtimeFiles fs.FS, runtimeDirectory string) ([]renderedFile, error)
func outputPathFor(templatePath string, templateRoot string, nodeIdentifier string) (string, bool) // path, llm-owned

// internal/assets/typescript_template_assets.go
const TypeScriptProjectTemplateDirectory = "typescript/project"
const TypeScriptNodeTemplateDirectory = "typescript/nodes"
//go:embed typescript/project typescript/nodes
var TypeScriptTemplateFiles embed.FS

// internal/cli/compile_command.go
func newCompileCommand(compileService services.CompileService) *cobra.Command
```
Template data (exported fields, unexported types, in `typescript_target.go`):
`projectTemplateData{SpecID, SpecIDJSON, SpecHash, Version, NodeCount int, Nodes []nodeTemplateData, TriggerJSON, SchemaTypes, SchemasJSON string}` ·
`nodeTemplateData{ID, Kind, DefinitionJSON, PromptFile string; HasBody bool}`. `Version` = `"spec-" + first 12 hex of the spec hash`.

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge compile` | none (extra args → exit 2, Cobra `NoArgs`) | `--target` (default `typescript`), `--out` (default project folder) | §4.10 summary on stdout | 0 · 1 write/render · 2 target/out/spec invalid/unsupported · 3 spec or intent missing · 6 check failed · 9 node missing/old/unreadable |

### 4.5 Generated project files (exact)
`package.json` (rendered; `<id>` and `<hash>` JSON-escaped):
```json
{
  "name": "<id>",
  "version": "0.0.0",
  "private": true,
  "type": "module",
  "engines": { "node": ">=22.18.0" },
  "scripts": {
    "check": "node src/main.ts --check",
    "start": "node src/main.ts --run-once",
    "test": "node --test \"tests/**/*.test.ts\""
  },
  "dependencies": {
    "@anthropic-ai/sdk": "1.14.0",
    "@modelcontextprotocol/client": "2.4.0"
  },
  "forge": { "schema_version": 1, "target": "typescript", "spec_hash": "<hash>" }
}
```
`tsconfig.json` (verbatim): `{"compilerOptions": {"noEmit": true, "target": "esnext", "module": "nodenext", "strict": true,
"rewriteRelativeImportExtensions": true, "erasableSyntaxOnly": true, "verbatimModuleSyntax": true}}` (indented two spaces).

Full output list for a spec with nodes `next_post` (action), `draft` (llm), `guard` (check), `approve` (human), `publish` (action):
```
package.json  tsconfig.json  connectors.example.json
prompts/draft.md                                  (LLM-owned)
src/main.ts  src/workflow.ts  src/schemas.ts
src/forge/node_context.ts  src/forge/run_node.ts  src/forge/run_workflow.ts  src/forge/connector_errors.ts
src/forge/workflow_errors.ts  src/forge/check_project.ts  src/forge/connectors.ts  src/forge/simulation_adapter.ts
src/nodes/next_post/node.ts  src/nodes/draft/node.ts  src/nodes/guard/node.ts  src/nodes/approve/node.ts  src/nodes/publish/node.ts
src/nodes/draft/body.ts  src/nodes/guard/body.ts                     (LLM-owned)
src/runtime/…                                     (S26/S27/S35 modules, no *.test.ts)
tests/forge/run_node.test.ts  tests/forge/run_workflow.test.ts  tests/forge/fixtures/workflow_fixture.ts
```
Template sources: `typescript/project/<same path>[.tmpl]` and `typescript/nodes/<kind>/src/nodes/NODE_ID/node.ts.tmpl`,
`typescript/nodes/{llm,agent,transform,check,branch}/src/nodes/NODE_ID/body.ts.stub.tmpl`,
`typescript/nodes/llm/prompts/NODE_ID.md.stub.tmpl`. Every one of the 11 kinds has a `node.ts.tmpl`.
The project's TS tests are stored as `typescript/project/tests/forge/{run_node,run_workflow}.test.ts.tmpl` (no template
actions, so they render byte for byte): `make test-runtime` (S28 D07) runs every `*.test.ts` under
`internal/assets/typescript`, and these tests import `src/runtime/` and `src/workflow.ts`, which exist only in a compiled
project. They run there, through T42.

### 4.6 `definition` JSON and the harness (`src/forge/*.ts`)
Node template (all kinds have this shape; only the imported `run…` helper differs):
```ts
// src/nodes/publish/node.ts — generated by forge compile; do not edit
import type { NodeDefinition, NodeContext } from "../../forge/node_context.ts";
import { runActionNode } from "../../forge/run_node.ts";
export const definition: NodeDefinition = {"id":"publish","kind":"action","effects":"external_write","connector":"x","operation":"create_post","inputs":{"link":{"node":"draft","field":"link"},"text":{"node":"draft","field":"text"}},"idempotency_key":[{"node":"next_post","field":"row_id"}],"replay":"unsafe","retry":{"retryOn":["429","5xx"],"maxRetries":3,"backoff":"exponential","respectRetryAfter":true,"baseDelayMilliseconds":1000,"maxDelayMilliseconds":60000,"maxRetryAfterSeconds":300,"seed":0},"timeout_ms":30000};
export async function run(context: NodeContext, inputs: Record<string, unknown>): Promise<unknown> {
  return runActionNode(definition, context, inputs);
}
```
Key order: `id, kind, effects, connector, operation, inputs, idempotency_key, replay, retry, timeout_ms, model,
prompt_file, output_schema, human, tools, step_cap, on_fail, rules, covers`; absent optional fields are left out;
`effects` is `none` when blank; `replay` is `unsafe` when blank; `human` = `{"channel","timeout_ms","when"}`.

```ts
// src/forge/node_context.ts (verbatim)
export type NodeKind = "trigger" | "action" | "llm" | "agent" | "transform" | "check" | "branch" | "map" | "wait" | "human" | "store";
export interface InputBinding { node: string; field?: string }
export type KeyPart = InputBinding | { run_id: true };
export interface NodeDefinition { id: string; kind: NodeKind; effects: "none" | "read" | "write" | "external_write";
  connector?: string; operation?: string; inputs: Record<string, InputBinding>; idempotency_key?: KeyPart[];
  replay: ReplayPolicy; retry: RetryPolicy; timeout_ms?: number; model?: string; prompt_file?: string;
  output_schema?: string; human?: { channel: string; timeout_ms: number; when?: string }; tools?: string[];
  step_cap?: number; on_fail?: string; rules?: string[]; covers?: string[] }
export interface ConnectorRegistry { get(name: string): Promise<ConnectorClient> }   // WorkflowError connector_not_configured
export interface NodeContext { readonly runId: string; readonly nodeId: string; readonly mode: RuntimeMode;
  readonly clock: Clock; readonly stateDirectory: string; readonly projectDirectory: string; readonly version: string;
  readonly llm: LlmClient; readonly connectors: ConnectorRegistry; readonly effectGate: EffectGate;
  readonly idempotencyStore: IdempotencyStore; readonly outputs: Map<string, unknown>;
  readonly seedBase: string; readonly traceFile: string;
  readonly decideApproval?: (question: ApprovalQuestion) => Promise<ApprovalDecision> }   // S35 types; set only in simulate
export interface NodeContextOptions { runId: string; mode: RuntimeMode; clock: Clock; stateDirectory: string;
  projectDirectory: string; version: string; llm: LlmClient; connectors: ConnectorRegistry; effectGate: EffectGate;
  idempotencyStore: IdempotencyStore; seedBase: string; traceFile: string;
  decideApproval?: (question: ApprovalQuestion) => Promise<ApprovalDecision> }
export function createNodeContext(options: NodeContextOptions, nodeId: string, outputs: Map<string, unknown>): NodeContext;

// src/forge/workflow_errors.ts (verbatim)
export type WorkflowErrorCode = "missing_input" | "connector_not_configured" | "check_failed" | "approval_rejected"
  | "awaiting_approval" | "not_built" | "fan_out_too_large" | "bad_branch_result" | "bad_check_result";
export class WorkflowError extends Error { readonly code: WorkflowErrorCode; readonly nodeId: string;
  constructor(code: WorkflowErrorCode, nodeId: string, message: string, cause?: unknown) }

// src/forge/connector_errors.ts (verbatim) — R29
export function toRuntimeError(error: unknown): unknown;
export async function callMapped(operation: () => Promise<unknown>): Promise<unknown>; // awaits, maps any ConnectorCallError

// src/forge/run_node.ts (verbatim)
export function retryPolicyFor(definition: NodeDefinition, seedBase: string): RetryPolicy;   // seed = seedFromText(seedBase + ":" + id); live seedBase = runId, simulate = String(context.seed)
export function resolveInputs(definition: NodeDefinition, outputs: Map<string, unknown>): Record<string, unknown>; // missing_input
export function idempotencyKeyFor(definition: NodeDefinition, context: NodeContext): string;   // 64 lowercase hex, no prefix
export async function callConnector(definition: NodeDefinition, context: NodeContext, input: unknown): Promise<unknown>;   // R27
export async function performWrite(definition: NodeDefinition, context: NodeContext, payload: unknown): Promise<unknown>; // R28; returns EffectResult.result
export async function runActionNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>): Promise<unknown>;
export async function runLlmNode(definition, context, inputs, buildPrompt: (promptText: string, inputs: Record<string, unknown>) => string): Promise<unknown>;
export async function runTriggerNode(...), runTransformNode(..., body), runAgentNode(..., body), runCheckNode(..., body),
  runBranchNode(..., body), runMapNode(...), runWaitNode(...), runHumanNode(...), runStoreNode(...);  // same (definition, context, inputs[, body]) shape

// src/forge/run_workflow.ts (verbatim) — R31
export interface WorkflowModule { specHash: string; version: string; trigger: WorkflowTrigger; order: string[];
  edges: [string, string][]; nodes: Record<string, { definition: NodeDefinition; run: NodeRunFunction }> }
// NodeContextOptions also has `rethrowRuntimeErrors?: boolean` (set only by simulation_adapter): after the failing
// node's span and the final RunRecord are written, a node error that is not a WorkflowError is rethrown instead of
// being returned as status "failed", so S35 classifies it by name (retry_exhausted, unresolved, uncaught_error; S35 R25).
export interface RunSummary { run_id: string; status: "succeeded" | "failed" | "waiting_approval"; nodes_run: number;
  nodes_skipped: number; failed_node?: string; error_code?: string }
export async function runWorkflowOnce(workflow: WorkflowModule, options: NodeContextOptions): Promise<RunSummary>;

// src/forge/check_project.ts (verbatim) — R26
export function checkWorkflow(workflow: WorkflowModule): { ok: true; nodes: number; spec_hash: string }; // throws on an inconsistent module

// src/forge/simulation_adapter.ts (verbatim) — D20; types imported with `import type` from ../runtime/sim/simulation_types.ts
export function toSimulationTrigger(trigger: WorkflowTrigger): SimulationTrigger; // schedule/poll → {type, schedule: cron or every text, timeZone}; webhook/manual → {type, events: [], timeZone: time_zone or "UTC"}
export function toSimulationWorkflow(workflow: WorkflowModule, name: string, projectDirectory: string): SimulationWorkflow; // name = spec id; version = workflow.version ("spec-<12 hex>", not semver); runOnce → runWorkflowOnce with rethrowRuntimeErrors true; succeeded → {status:"succeeded"}, else {status:"failed", message: "<failed_node>: <error_code>"}

// src/forge/connectors.ts (verbatim)
export function loadLiveConnectors(projectDirectory: string, version: string): ConnectorRegistry; // reads connectors.json lazily
```
Per-kind run rules: `trigger` → `{fired_at: clock.now().toISOString()}` · `action` → reads via `callConnector`, writes via
`performWrite` (the payload is the resolved inputs) · `llm` → read `prompts/<id>.md`, `buildPrompt` from `body.ts`, then
`withRetry(() => context.llm.complete({prompt, model, outputSchema: schemas[output_schema]}))`; result `json` · `agent`,
`transform` → `body(inputs, context)` · `check` → `body` returns `{passed: boolean, failures: string[]}` (else
`bad_check_result`) · `branch` → `body` returns `{take: string[]}` naming direct successors (else `bad_branch_result`) ·
`map` → `{items}` from input `items` (array, ≤ 1000 items, else `fan_out_too_large`) · `wait` → `clock.sleep(timeout_ms)`,
returns inputs · `human` → in simulate, `await context.decideApproval({nodeId, summary})`; otherwise S27 `checkApproval`; approved → inputs; rejected or timed out → `approval_rejected`; none →
`requestApproval` then `awaiting_approval` · `store` → key = `idempotencyKeyFor`; `seen` = key already in
`<state>/store/<id>.jsonl`; append when new; returns `{key, seen}`. Body stubs throw `WorkflowError("not_built", …)`,
except the llm `buildPrompt` stub, which returns the prompt text followed by the inputs as indented JSON inside a
fenced block opened by the line `<<<FORGE_INPUT_DATA` and closed by `FORGE_INPUT_DATA>>>`.
`prompt_file` is always `prompts/<id>.md`. Its stub holds the spec's `prompt` value when that value does not end in `.md`, else the line `Write the prompt for <id> here.`

`workflow.ts` (rendered) imports every node module, exports `specHash`, `version`, `trigger`
(`{"type","cron","every","time_zone"}`), `order` (R20), `edges` (spec order) and `nodes`, a `workflow` object of type `WorkflowModule`, and
`simulationWorkflow = toSimulationWorkflow(workflow, <spec id JSON>, projectDirectory)` (`projectDirectory` = the folder above `src/`, from `import.meta.url`).

### 4.7 `src/schemas.ts`
| subset type | TypeScript type |
|---|---|
| `string` | `string`; with `enum` → union of JSON-quoted literals in enum order |
| `number`, `integer` | `number` |
| `boolean` / `null` | `boolean` / `null` |
| `array` | `<items type>[]`; no `items` → `unknown[]` |
| `object` | `{ a: string; b?: number }` (properties byte order; not in `required` → `?`; name not an identifier → JSON-quoted); no properties → `Record<string, unknown>` |
Top level: `export type <Name> = <type>;` per schema, then `export const schemas: Record<string, Record<string, unknown>> = <JSON>;`.

### 4.8 Unsupported reasons (exact)
`uses must look like mcp:<connector>/<operation>` · `input binding must look like <node>.out or <node>.out.<field>` ·
`input binding names node "<id>", which does not run before this node` · `idempotency key must be sha256(<part>, …) with parts run_id, <node>.out or <node>.out.<field>` ·
`a node that writes needs an idempotency key` · `retry max must be 10 or less` · `retry on "<value>" is not 429, 5xx, timeout or 500-599` ·
`edge names unknown node "<id>"` · `the edges form a cycle through <ids in spec order, comma-separated>` ·
`on_fail must be stop or route(<direct successor>)` · `schema name must start with a capital letter and use only letters, digits and _` ·
`llm output schema "<name>" must exist and be an object` · `a schedule or poll trigger needs tz or the intent's owner_timezone`.

### 4.9 `src/main.ts` modes and exit codes
| mode | does | exit |
|---|---|---|
| `--check` | static imports load every module; prints `checkWorkflow` JSON on one line | 0; 1 on an exception (message on stderr) |
| `--run-once [--run-id <id>]` | live: `SystemClock`, `createAnthropicLlmClient({mode: "live", environment: process.env})` created on first use, `loadLiveConnectors`, `EffectGate({mode: "live"})`, `IdempotencyStore(idempotencyStorePath(state))`; `runWorkflowOnce`; prints `RunSummary` JSON | 0 succeeded · 1 failed · 3 waiting_approval |
| `--simulate --window <n>h\|<n>d [--start] [--run-id] [--faults] [--seed] [--project]` | `import("./runtime/sim/run_simulation.ts")`, `process.exitCode = await runSimulationFromArguments(process.argv.slice(2), simulationWorkflow)` (flags parsed by S35) | S35's: 0 · 1 · 2; 2 when the module is missing |
| `--eval-node <id> --case <file>` | `import("./eval_runner.ts")`, calls `runEvalCommand(arguments, workflow): Promise<number>` | its result; 2 when missing |
| anything else | usage on stderr | 2 |
`FORGE_DIR` (default `.forge`, relative to the project folder) is the state folder. `runWorkflowOnce`: writes `RunRecord`
`running`, then for each node in `order`: skip it (span `skipped`) when every incoming edge is inactive (an edge from a
skipped node, a branch that did not `take` it, or a failed check routed elsewhere); else `startSpan` → `run` →
`finishSpan` (`ok` or `error` with the error's `code` as `error_code`, R35) → `appendSpan(runTracePath(state, runId))`. A failed check with
`route(x)` makes only the edge to `x` active; with `stop` the run fails. `awaiting_approval` ends the run with
`waiting_approval`. The last `RunRecord` gets the final status and `finished_at`; a failed run's `RunSummary` gets the failing node's `error_code` (R35). `connectors.json` (live only):
`{"schema_version": 1, "connectors": {"x": {"command": "npx", "args": ["-y", "x-mcp-server"]}}}`; the compiler writes
`connectors.example.json` with one entry per connector used, each `{"command": "", "args": []}`. No environment is passed
to MCP servers (S27 Q06 default).

### 4.10 Command output
```
Compiled spec x-scheduled-posts to typescript in /home/user/my-x-scheduler
  files:  41 (templated 38, LLM-owned 3, kept 0)
  check:  node v22.18.0 loaded src/main.ts (5 nodes)
```
Wiring (wire-wave-4): `assets.TypeScriptTemplateFiles`, `assets.TypeScriptRuntimeFiles`; `NewTypeScriptTarget(…, specService.SpecHash)`;
`NewNodeRunner(nodeConfig.Command, adapters.NewProcessRunner(), time.Now)`; `NewCompileService(specService, intentService,
[]services.CompileTarget{typeScriptTarget}, app.ProjectFileStore, func(d string) storage.FileStore { return storage.NewLocalFileStore(d) },
nodeRunner, config.NodeCheckTimeout, logger)`; register `newCompileCommand(compileService)`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/compile.go | new | model | §4.1 | internal/models/project_state.go |
| 2 | internal/apperrors/compile_errors.go | new | errors | §4.2 (9 errors) | internal/apperrors/project_errors.go |
| 3 | internal/config/node_config.go, node_config_test.go | new | config | §4.3, T01–T02 | internal/config/config.go:37-58 |
| 4 | internal/adapters/node_runner.go, node_runner_test.go | new | adapter | §4.4 NodeRunner on S18 ProcessRunner; fake runner in the test file | S18 `codex_judge_adapter.go` (ProcessRunner use) |
| 5 | internal/assets/typescript/project/** | new | assets | §4.5–§4.9 files (verbatim harness + `.tmpl`) and `tests/forge/*` (tests as `*.test.ts.tmpl`, §4.5) | S26/S27 TS style |
| 6 | internal/assets/typescript/nodes/<kind>/** | new | assets | 11 `node.ts.tmpl`, 5 `body.ts.stub.tmpl`, llm `prompts/NODE_ID.md.stub.tmpl` | — |
| 7 | internal/assets/typescript_template_assets.go | new | assets | embed + two directory constants | S26 `typescript_runtime_assets.go` |
| 8 | internal/services/template_renderer.go, template_renderer_test.go | new | service | discovery, path mapping, stubs, runtime copy; tests on `fstest.MapFS` | — |
| 9 | internal/services/typescript_target.go, typescript_target_definitions.go, typescript_target_schemas.go, typescript_target_test.go, typescript_target_golden_test.go, typescript_target_node_test.go | new | service | §4.4–§4.8; golden and real-node tests | internal/services/project_service.go |
| 10 | internal/services/testdata/golden/typescript/{x_posting,all_kinds}/** | new | test data | goldens + `files.txt` (written by `-update`) | — |
| 11 | internal/services/compile_service.go, compile_service_guards.go, compile_service_test.go | new | service | §4.4 flow, guards, logging | internal/services/project_service.go + guards |
| 12 | internal/cli/compile_command.go, compile_command_test.go | new | command | flags, summary text | internal/cli/init_command.go (S02 shape) |
| 13 | docs/features/002-forge-v1/built/S34-ts-compiler-scaffold.md | new | docs | what was built, NOT RUN lines | docs/features/001-project-init/ |

`CompileService.Compile` steps (each a helper ≤ 40 lines): find target → open output store → (typescript) check version →
`GetSpec(models.DefaultSpecPath)` → `CheckSpec` → `GetIntent` → `target.Compile` → (typescript) `--check` → set
`Checked`, `NodeVersion` → log → return. The TypeScript target: hash → order nodes → build definitions and data →
render project, nodes, runtime → collision check → stub existence check (`FileExists`) → write in byte order → result.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `--target n8n` before S57 is wired | exit 2 `unknown compile target "n8n"; known targets: typescript`; nothing written; node not run |
| E02 | `--out "   "` | exit 2 `invalid out: must not be blank` |
| E03 | `--out "my project"` (space) | written under that folder; node runs with `Directory` = that root |
| E04 | node missing | exit 9 `ErrNodeNotInstalled`; no file written |
| E05 | `node --version` prints `v20.11.1` | exit 9 `ErrNodeTooOld` (found v20.11.1, minimum v22.18.0) |
| E06 | `v22.18.0`, `v22.18.1`, `v24.0.0-nightly2026`, `v23.6.0` | accepted (pre-release suffix ignored for the compare) |
| E07 | `v22.17.9`, `22.18.0` (no v), `garbage`, empty | first → too old; others → `ErrNodeVersionUnreadable` |
| E08 | `spec.yaml` missing | S05 `ErrSpecNotFound` exit 3, unchanged |
| E09 | spec with 3 validation problems | exit 2 `ErrCompileSpecInvalid` (count 3, first problem) |
| E10 | intent missing | S04 `ErrIntentNotFound` exit 3 |
| E11 | `uses: http://x` | unsupported, field `uses` |
| E12 | `in: {text: draft.text}` | unsupported, binding form |
| E13 | binding to a node later in the order | unsupported, "does not run before this node" |
| E14 | `idempotency_key: "md5(x)"` | unsupported, key grammar |
| E15 | external_write node without key | unsupported, "a node that writes needs an idempotency key" |
| E16 | `retry.max: 11` / `retry.on: ["4xx"]` | unsupported |
| E17 | edges `a→b`, `b→a` | unsupported `edges`, "cycle through a, b" |
| E18 | edge to `ghost` | unsupported `edges` |
| E19 | check `on_fail: route(notify)` where `notify` is not a direct successor | unsupported `on_fail` |
| E20 | schedule trigger, no tz, intent owner_timezone blank | unsupported `trigger`/`tz` |
| E21 | webhook trigger, no tz | allowed; `time_zone` omitted |
| E22 | schema named `postRow` | unsupported schema name |
| E23 | llm `out.schema` of type string | unsupported |
| E24 | prompt text containing `{{name}}` and `<%` | copied into the stub as JSON-safe text (the stub renders the value, it never parses it as a template) |
| E25 | node prompt text with `</script>`, quotes, newlines, unicode | appears only inside JSON string literals in TS; golden proves escaping |
| E26 | recompile after S46 wrote `body.ts` | body kept byte for byte; listed in `KeptFiles`; `node.ts` rewritten |
| E27 | compile twice on an empty store | identical bytes and identical `CompileResult` |
| E28 | write fails on the 3rd file (FailingFileStore after n writes) | exit 1 `ErrWritingCompiledProject` with that path; first 2 files remain |
| E29 | a project template and a node template map to the same path | exit 1 `ErrRenderingTemplate`, nothing written |
| E30 | template with an unknown field `<% .Missing %>` | constructor or render error `ErrRenderingTemplate` |
| E31 | runtime folder has `retry.test.ts` and `sim/run_simulation.ts` | first skipped; second copied to `src/runtime/sim/run_simulation.ts` |
| E32 | `--check` exits 1 with stderr `SyntaxError: …` | exit 6 `ErrCompileCheckFailed`, detail = that line (≤ 200 chars); files kept |
| E33 | `--check` exits 0 but prints `{"ok":true,"nodes":4,…}` for 5 nodes | exit 6 (mismatch) |
| E34 | `--check` times out | exit 6, detail `timed out after 60s` |
| E35 | spec with zero edges and one node | order = that node; compiles |
| E36 | extra positional argument `forge compile x` | exit 2 (Cobra usage error) |
| E37 | node id `next_post` with kind folder `nodes/action/` missing (not possible after build) | kind without folder → no node files; workflow.ts import would break → caught by T22 completeness test |
| E38 | `FORGE_NODE_COMMAND="node\n--inspect"` | `LoadNodeConfig` → `ErrInvalidInput` `FORGE_NODE_COMMAND` |
| E39 | live 5xx on an `unsafe` external write | key stays `begun`; retry → `IdempotencyError unresolved`; no second post (TS test) |
| E40 | live 429 with `Retry-After: 2` on a read | mapped to `ConnectorError`; `withRetry` waits 2 s on the virtual clock (TS test) |
| E41 | live 401 (and 403) on a connector read | `ConnectorError` code `unauthorized`, not retried; span `error` with `error_code` `unauthorized`; `RunSummary` `failed`, `failed_node` = the node, `error_code` `unauthorized` (TS test) |

## 7. Test plan (TDD order)
Go tests use `storage.NewMemoryFileStore()`, `testutil.FixedClock()`, `testutil.DiscardLogger()`, `fstest.MapFS`
template trees, struct-literal specs (`newXPostingCompileSpec()` with the five nodes of §4.5, `newAllKindsCompileSpec()`
with one node of each kind) and `testutil.NewJobSearchIntent()`. Fakes in the test files: `fakeProcessRunner`
(node_runner_test.go), `fakeNodeRunner`, `fakeCompileTarget`, `fakeSpecService`, `fakeIntentService`,
`countingFailingStore` (compile_service_test.go / typescript_target_test.go). TS tests use `node:test` and
`node:assert/strict` only, a `VirtualClock`, S26 `createFixtureLlmClient` and S27 `createFixtureConnectorClient`.

| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R32 | unit | TestLoadNodeConfigDefaultsToNode | internal/config/node_config_test.go | blank / unset → `node`; set → value |
| T02 | R32 | unit | TestLoadNodeConfigRejectsLineBreaksAndNul | internal/config/node_config_test.go | E38 |
| T03 | R33 | unit | TestNodeRunnerRunsNodeWithArgumentsDirectoryAndTimeout | internal/adapters/node_runner_test.go | ProcessRequest fields; non-zero exit is a result |
| T04 | R33 | unit | TestNodeRunnerCheckVersionTrimsOutputAndReportsFailures (table: ok, exit 1, not found) | internal/adapters/node_runner_test.go | exit 1 → `*apperrors.ErrNodeVersionUnreadable` with the stderr; raw start error kept |
| T05 | R04 | unit | TestGuardNodeVersionAcceptsAndRejectsVersions (table: E06, E07) | internal/services/compile_service_test.go | exact error types |
| T06 | R08 | unit | TestOutputPathForMapsTemplatePaths (table: .tmpl, .stub.tmpl, verbatim, NODE_ID dir, NODE_ID stem) | internal/services/template_renderer_test.go | path rules |
| T07 | R07 | unit | TestTemplateRendererDiscoversEveryFileWithoutAList | internal/services/template_renderer_test.go | a new file in a MapFS appears in the output |
| T08 | R08, R11 | unit | TestTemplateRendererUsesPercentDelimitersAndFailsOnMissingKeys | internal/services/template_renderer_test.go | `{{x}}` kept; E30 |
| T09 | R10 | unit | TestCopyRuntimeFilesSkipsTestFiles | internal/services/template_renderer_test.go | E31 |
| T10 | R11 | unit | TestTypeScriptTargetRejectsTwoTemplatesForOnePath | internal/services/typescript_target_test.go | E29, nothing written |
| T11 | R16, R17, R18 | unit | TestTypeScriptTargetRejectsUnsupportedNodeFields (table: E11–E15) | internal/services/typescript_target_test.go | exact §4.8 reasons, node id, field |
| T12 | R19 | unit | TestTypeScriptTargetMapsRetryPolicies (table: nil, defaults, full, max 11, on 4xx) | internal/services/typescript_target_test.go | E16, RetryPolicy JSON |
| T13 | R20 | unit | TestTypeScriptTargetOrdersNodesTopologicallyByEdges (table: chain, diamond tie by spec order, cycle, ghost) | internal/services/typescript_target_test.go | E17, E18, E35 |
| T14 | R21 | unit | TestTypeScriptTargetChecksOnFailRoutes | internal/services/typescript_target_test.go | E19 |
| T15 | R22 | unit | TestTypeScriptTargetChoosesTriggerTimeZone (table: spec tz, intent tz, both blank schedule, webhook) | internal/services/typescript_target_test.go | E20, E21 |
| T16 | R23 | unit | TestRenderSchemaTypesMapsEverySubsetType | internal/services/typescript_target_test.go | §4.7 table, E22, E23 |
| T17 | R15, R19 | unit | TestBuildNodeDefinitionWritesCanonicalJSON | internal/services/typescript_target_test.go | §4.6 publish example byte for byte |
| T18 | R07, R13, R15, R23, R25 | unit | TestTypeScriptTargetMatchesGoldenXPostingProject | internal/services/typescript_target_golden_test.go | every non-runtime file equals `golden/typescript/x_posting/`; `files.txt` equals `Files`; `-update` rewrites |
| T19 | R07, R13, R15 | unit | TestTypeScriptTargetMatchesGoldenAllKindsProject | internal/services/typescript_target_golden_test.go | 11 kinds, 5 body stubs, 1 prompt stub |
| T20 | R09 | unit | TestTypeScriptTargetKeepsExistingLLMOwnedFiles | internal/services/typescript_target_test.go | E26 |
| T21 | R14 | unit | TestTypeScriptTargetIsDeterministic | internal/services/typescript_target_test.go | E27; no `/`-rooted path, no time in outputs |
| T22 | R07, R24 | unit | TestEveryNodeKindHasANodeTemplate | internal/services/typescript_target_test.go | the 11 S05 kinds each have `nodes/<kind>/…/node.ts.tmpl` in `assets.TypeScriptTemplateFiles` (E37) |
| T23 | R24 | unit | TestGeneratedTypeScriptUsesOnlyStrippableSyntax | internal/services/typescript_target_test.go | scans all rendered `.ts` (goldens + embedded verbatim files): no `enum `, `namespace `, `@decorator`, relative import without `.ts`, bare package import |
| T24 | R12 | unit | TestTypeScriptTargetWritesInPathOrderAndReportsTheFailingPath | internal/services/typescript_target_test.go | E28 |
| T25 | R13 | unit | TestTypeScriptTargetCountsTemplatedAndLLMFiles | internal/services/typescript_target_test.go | counts add up to `len(Files)`; runtime counted as templated |
| T26 | R02 | unit | TestCompileWithUnknownTargetListsKnownTargets | internal/services/compile_service_test.go | E01 |
| T27 | R03 | unit | TestCompileUsesTheOutDirectoryStore (table: "", "out", "   ") | internal/services/compile_service_test.go | E02, E03 |
| T28 | R04 | unit | TestCompileStopsBeforeWritingWhenNodeIsMissingOrOld (table: start error, too old, `--version` exits 1) | internal/services/compile_service_test.go | E04, E05; exit-1 case returns the runner's `ErrNodeVersionUnreadable` unchanged; store empty |
| T29 | R05, R06 | unit | TestCompilePassesSpecAndIntentErrorsThrough (table: spec missing, spec invalid, intent missing) | internal/services/compile_service_test.go | E08–E10, errors unchanged / `ErrCompileSpecInvalid` |
| T30 | R26 | unit | TestCompileCheckRunsMainWithCheckFlag | internal/services/compile_service_test.go | arguments `src/main.ts --check`, Directory = out root, 60 s; `Checked` true |
| T31 | R26 | unit | TestCompileCheckFailuresReturnCheckFailed (table: exit 1, wrong count, wrong hash, not JSON, timeout, cannot start) | internal/services/compile_service_test.go | E32–E34; exit 6 / 9; detail ≤ 200 chars |
| T32 | R34 | unit | TestCompileLogsFailureOnceAndSuccessAtInfo | internal/services/compile_service_test.go | records captured by a test `slog` handler |
| T33 | R01 | unit | TestNewCompileServiceRejectsDuplicateTargets | internal/services/compile_service_test.go | `ErrInvalidInput` targets |
| T34 | R01 | command | TestCompileCommandPrintsTheSummary | internal/cli/compile_command_test.go | §4.10 text via `runCommandForTest`, exit 0 |
| T35 | R02, R03 | command | TestCompileCommandPassesTargetAndOutFlags | internal/cli/compile_command_test.go | fake service receives flags; E36 exit 2 |
| T36 | R04, R26 | command | TestCompileCommandMapsErrorsToExitCodes (table: 2, 3, 6, 9) | internal/cli/compile_command_test.go | one error line, exit code |
| T37 | R27, R29 | unit (TS) | read retries map 429/timeout and honour Retry-After | internal/assets/typescript/project/tests/forge/run_node.test.ts.tmpl (output `tests/forge/run_node.test.ts`) | E40; seed from `run:node` |
| T38 | R28, R29 | unit (TS) | write composes retry → idempotency → gate in simulate mode and never double-posts | internal/assets/typescript/project/tests/forge/run_node.test.ts.tmpl (output `tests/forge/run_node.test.ts`) | ledger has one entry; 4xx releases; E39 |
| T39 | R28 | unit (TS) | idempotency key is sha256 of canonical key parts | internal/assets/typescript/project/tests/forge/run_node.test.ts.tmpl (output `tests/forge/run_node.test.ts`) | same parts → same key; run_id part; key is 64 lowercase hex with no `sha256:` prefix |
| T40 | R31 | unit (TS) | runWorkflowOnce follows order, skips untaken branches, routes failed checks, stops at approvals | internal/assets/typescript/project/tests/forge/run_workflow.test.ts.tmpl (output `tests/forge/run_workflow.test.ts`) | fixture workflow in `tests/forge/fixtures/workflow_fixture.ts`; spans and run record |
| T41 | R30 | unit (TS) | main.ts modes and exit codes (`--check`, unknown flag, missing simulate module) | internal/assets/typescript/project/tests/forge/run_workflow.test.ts.tmpl (output `tests/forge/run_workflow.test.ts`) | spawns `process.execPath src/main.ts` from the generated project root (runs only inside a compiled project, so via T42) |
| T42 | R24, R26, R30 | unit | TestCompiledProjectLoadsAndPassesItsTestsWithRealNode | internal/services/typescript_target_node_test.go | compiles `all_kinds` into `t.TempDir()` with the real runtime, runs `node src/main.ts --check` and `node --test "tests/**/*.test.ts"`; `t.Skip("node ≥ 22.18 not available")` otherwise |
| T45 | R30, R31 | unit (TS) | toSimulationWorkflow satisfies the S35 seam | internal/assets/typescript/project/tests/forge/run_workflow.test.ts.tmpl (output `tests/forge/run_workflow.test.ts`) | trigger mapping (schedule, webhook); `runOnce` with a fake `SimulationRunContext` writes through `context.runtime.effectGate` only, spans go to `traceFile`, human node uses `decideApproval`, same `seed` → same retry delays; outcome `succeeded` / `failed`; a node `RetryExhaustedError` is rethrown (not `failed`) after the RunRecord is written; RunRecord and store files land in the folder of `traceFile` |
| T46 | R29, R35 | unit (TS) | a connector 401 ends the run with error code unauthorized | internal/assets/typescript/project/tests/forge/run_workflow.test.ts.tmpl (output `tests/forge/run_workflow.test.ts`) | E41 with a fixture connector throwing `ConnectorCallError` kind `status` 401 (and 403): one call, span and `RunSummary.error_code` both `unauthorized`; a 400 gives `connector_error` |
| T43 | R01, R10 | e2e (handed to wire-wave-4) | TestUserCanCompileTheXPostingSpec | tests/e2e/wave_04_e2e_test.go | real binary with `FORGE_NODE_COMMAND` = a fake node script printing `v22.18.0` and the check line: exit 0, summary printed, `src/runtime/retry.ts` present, no `*.test.ts` under `src/runtime/` |
| T44 | R04 | e2e (handed to wire-wave-4) | TestCompileWithoutNodeExitsNine | tests/e2e/wave_04_e2e_test.go | `FORGE_NODE_COMMAND=/nonexistent/node`: exit 9, no `src/` written |

## 8. Out of scope
- Writing node bodies and prompts with the LLM, node-by-node build and the `build_compiled` gate: S46.
- Node tests, fixtures, edge tests and eval sets in the generated project: S39, S43, S40 (they add their own template trees and assets; S40 adds `project/src/eval_runner.ts.tmpl` exporting `runEvalCommand`).
- The simulation driver, fault injection and fixtures in `<project>/tests/fixtures/`: S35 (`runSimulationFromArguments`, `SimulationWorkflow`, §4.2–§4.3 of S35). S34 only satisfies that seam (D20); wire-wave-4 (S36) checks it with a real compiled project (S35 Q07).
- n8n and Agent SDK targets: S57, S58 (they implement `CompileTarget`; wiring registers them).
- Per-item fan-out for `map` nodes (v1 passes the whole list on), reading `forge.lock`, and deleting files of nodes removed from the spec.
- `make` targets: `make test-runtime` (S28) does not run the project tests, because they are stored as `*.test.ts.tmpl`; T42 runs them in a compiled project, with a skip when Node is missing.
- Wiring (wire-wave-4) registers what §4.10 lists and adds e2e rows T43–T44 in `tests/e2e/wave_04_e2e_test.go`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | `body.ts` for `check` and `branch` refines 06-contracts §7 ("only llm/agent/transform"). Should S46 write them too? | Yes: their rules are free text; the stub fails closed with `not_built` until S46 writes it. Recorded for S46. |
| Q02 | The Owns cell has no `dtos/compile_dto.go` / mapper. | The command formats the §4.10 text from `CompileResult` in one unexported helper; no `--json` flag. A later spec may add a DTO. |
| Q03 | Should Node be checked before writing (fail fast) or only after? | Before (version) and after (`--check`); a missing Node writes nothing. |
| Q04 | What is the workflow `version` before S56 versions exist? | `spec-<first 12 hex of spec hash>`. |
| Q05 | How does live mode know how to start each MCP server? | `connectors.json` at the project root (§4.9); the compiler writes `connectors.example.json`. No env passed to servers. |
| Q06 | Should a bare idempotency key part be used raw instead of hashed? | Always hashed (bare 64-character lowercase hex, S27 Q09), bounded length, same rule for both forms. |
| Q07 | Pinned npm versions will age. | Exact pins from the registry on 2026-11-28; a version bump changes goldens on purpose. |
| Q08 | Wait-node duration field? | `timeout` is the wait duration (S05 has no other field); blank → no wait. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/config/... ./internal/adapters/... ./internal/services/... ./internal/cli/... -count=1
go test ./internal/services/ -run Golden -update   # only when a template change is intended; review the diff
gofmt -l internal/ | (! grep .)
go test ./internal/services/ -run RealNode -v      # T42: prints SKIP when node ≥ 22.18 is missing (report it as NOT RUN)
make test-runtime        # S26/S27 runtime suite; NOT RUN (<reason>) when node ≥ 22.18 is missing
make verify
```

## 11. Research notes
- Type-stripping limits, `.ts` import paths, `import type`, `"type": "module"` and the recommended tsconfig (D07, R24, R25) — `.work/S34/research.md` #1.
- Exact package pins for the lazily loaded SDKs, matching S27's v2 MCP package names (D08) — `.work/S34/research.md` #2, #3.
