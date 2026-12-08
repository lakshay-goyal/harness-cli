# S77 · Live read probe

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 12 · **Depends on:** S27, S34, S51, S52, S63, S65
- **Requirements covered:** REQ-C18
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
The PRD lists one L1 check for `action` nodes that nothing builds today: "Live read probe (optional, with the user's
credentials): read-only calls only, to confirm auth and scopes before deploy" (00-prd.md:614, §10.2). §8.2 also asks for it
after a connector version bump: "Connector version bump | L1 contract tests for nodes using it · live read probe"
(00-prd.md:535). Every earlier check runs against fixtures or a simulation. So the first time Forge learns that a token
has expired or lacks a scope is the first production run.

The hooks exist, but nothing behind them runs. S52 plans the extra check `live_read_probe` for class `connector_change`
(specs/S52-spec-diff-impact.md:187, :252). S39 calls the probe deploy-time (specs/S39-node-test-generation.md:365). S63's
update flow runs regression tests, the shadow run and the canary, but not the probe (specs/S63-update-flow.md:386-389).
The S27 effect gate has two modes only, `live` and `simulate` (specs/S27-ts-runtime-effects.md:183-216). So there is
no mode that may make real calls but can never write.

Running real calls with the user's credentials is the risky part. This spec builds the probe so that:
- every write is refused in the effect gate;
- anything unknown fails the probe;
- secrets stay env names;
- nothing a connector returns is stored.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN an `EffectGate` is built with mode `probe` THE SYSTEM SHALL accept it with no connector and no ledger path. IF a probe gate is given a `connector` or a `ledgerPath` THEN it SHALL throw `EffectGateError` reason `invalid_probe_gate`, so a probe gate never holds a write path. |
| R02 | WHEN `perform(request)` is called on a probe gate THE SYSTEM SHALL throw `EffectGateError` reason `probe_refuses_writes` for every request (a valid write, a read, an invalid request). It SHALL do this before any validation, and SHALL never call a connector or append a ledger line. |
| R03 | WHILE the mode is `live` or `simulate` THE SYSTEM SHALL keep every S27 behaviour unchanged. Any other mode (`"Probe"`, `""`, `"deploy"`) SHALL still throw `unknown_mode`. |
| R04 | WHEN `selectProbeTargets(workflow, nodeIds)` runs THE SYSTEM SHALL return, in `workflow.order`, every node of kind `action` with effects `read` and a non-blank `connector` and `operation`. When `nodeIds` is not empty it SHALL return only those nodes. IF an id is not in the workflow, is listed twice, or names a node that is not a read target THEN it SHALL throw `ProbeUsageError` with reason `unknown_node`, `duplicate_node` or `not_a_read_node`. |
| R05 | WHEN `createProbeConnectorRegistry(inner, targets, effectGate, runId)` is built THE SYSTEM SHALL throw `ProbeUsageError` `gate_not_probe` unless `effectGate.mode` is `probe`. Each client it returns SHALL forward `call(operation, input, options)` to the inner client only when (connector, operation) is the pair of a target and `options.idempotencyKey` is absent. Every other call SHALL go to `effectGate.perform` (which refuses, R02) and never reach the inner client. `closeAll()` SHALL close every inner client it opened. |
| R06 | WHEN `runReadProbe(workflow, options)` runs THE SYSTEM SHALL set the output of every `trigger` node to `{fired_at: now().toISOString()}`. Then, for each target in order, it SHALL resolve the inputs with the injected `resolveInputs` and call `callMapped(() => client.call(operation, inputs))` exactly once, with no retry. On success it SHALL keep the output in memory only (so later reads can use it as input) and record status `ok` and `latency_ms`. |
| R07 | WHEN a target's call or input resolution throws THE SYSTEM SHALL classify the error with `classifyProbeError`: `EffectGateError` → `write_refused`; numeric `status` 401 → `auth_failed`; numeric `status` 403 → `scope_missing`; `WorkflowError` code `missing_input` → `skipped`; anything else → `error`. `error_code` SHALL be the error's `code` when it matches `^[a-z][a-z0-9_]{0,63}$`, else `uncaught_error`. `http_status` SHALL be set when `status` is an integer from 100 to 599. The error's message SHALL never be used. |
| R08 | WHEN the nodes are done THE SYSTEM SHALL set the report status as follows. No target → `no_read_nodes`. Any `write_refused`, `auth_failed`, `scope_missing` or `error` → `failed`. Otherwise, any `skipped` → `incomplete`. Otherwise → `passed`. |
| R09 | THE SYSTEM SHALL keep node inputs, outputs, payloads and error messages out of the probe report. The probe SHALL write no file: no trace, run record, ledger, idempotency record or approval. |
| R10 | WHEN `node src/probe.ts --run-id <id> [--connectors-from <absolute dir>] [--node <id>]…` runs THE SYSTEM SHALL call `runProbeMain`. It SHALL build a probe gate. It SHALL build the registry over `loadLiveConnectors(<connectors-from, default the project folder>, workflow.version)` (S34). It SHALL run the probe, close every client, print the report as one JSON line on stdout, and exit 0 when the status is `passed`, else 1. A failure to close a client SHALL be written to stderr as `forge probe: could not close connector <name>` (no error message) and SHALL NOT change the exit code. |
| R11 | IF the arguments are invalid (missing or malformed `--run-id`, an unknown flag, a flag without a value, a relative `--connectors-from`, or any R04 usage error) THEN `runProbeMain` SHALL write `forge probe: <message>` to stderr, print nothing on stdout, and return 2. IF an unexpected exception escapes THEN it SHALL write `forge probe: unexpected <error name>` to stderr (never its message), print nothing on stdout, and return 1. |
| R12 | IF a `ProbeRequest` node id does not match `^[a-z][a-z0-9_]*$` or is listed twice, or its trigger is not `manual` or `deploy`, THEN `Validate()` SHALL return `ErrInvalidInput` with field `node` or `trigger`. |
| R13 | WHEN `ProbeLive(ctx, request)` runs THE SYSTEM SHALL load `spec.yaml` through `SpecService.GetSpec` and return its errors unchanged. IF a requested node id is not in the spec THEN it SHALL return `ErrInvalidInput` field `node` (`no node "<id>" in spec.yaml`). IF the node is not a read node (kind `action`, effects `read`, `uses` not blank) THEN it SHALL return `ErrInvalidInput` field `node` (`node "<id>" has effects <effects>; the live read probe runs read nodes only`). Otherwise it SHALL probe the live project with the spec's `secrets` as the required secret names. |
| R14 | WHEN a probe is about to start THE SYSTEM SHALL check, in this order, that `src/probe.ts` exists in the target project (else `ErrLiveProbeEntryNotFound`, exit 3), that `connectors.json` exists in the live project (else `ErrLiveProbeConnectorsNotFound`, exit 3), and that every required secret name is set and not blank in the environment (else `ErrLiveProbeSecretMissing`, exit 9, naming the missing names sorted). On any of these it SHALL start no node process. It SHALL read a secret value only to test that it is not blank, and SHALL never keep, log or print it. |
| R15 | WHEN the checks pass THE SYSTEM SHALL create the run id with S51 `NewLiveRunID(CurrentTime(), RandomSource)` and call `NodeRunner.Run` with Directory = the absolute target project folder, Arguments `src/probe.ts --run-id <id> --connectors-from <absolute live project folder>` plus `--node <id>` per requested node in request order, Environment nil (Forge's environment), and Timeout = `settings.Timeout`. |
| R16 | WHEN the run returns THE SYSTEM SHALL accept the report only if all of these hold: the exit code is 0 or 1; the first stdout line is at most 1 MiB and decodes strictly into §4.6 (unknown fields refused, nothing but whitespace after the line); `schema_version` is 1; `run_id` is the given id; every string matches its §4.6 pattern; node ids are unique; with requested ids, every node id was requested; the status recomputed with R08 equals the reported status; and exit 0 holds exactly when the status is `passed`. IF any of these fails THEN it SHALL return `ErrLiveProbeRunFailed` (exit 9). The reason SHALL be `bad_exit`, `bad_report` or `inconsistent_report`, and the detail SHALL be the last stderr line that starts with `forge probe: ` (the only lines `runProbeMain` writes, R10, R11), cut to 200 characters and passed through `RedactText`, or empty when there is none. Any other stderr text (Node, or an MCP server the connector started) SHALL never reach a detail, error, log or record, because it may hold connector response data. IF `Run` returns an error while the context is cancelled THEN it SHALL return `ErrLiveProbeCancelled` (exit 10). IF the error matches `context.DeadlineExceeded` THEN reason `timed_out`. For any other error, reason `node_not_started`, keeping the cause. |
| R17 | WHEN a report is accepted THE SYSTEM SHALL save `probes/<run-id>.json` (§4.3) atomically with the trigger, trigger detail, project folder, spec hash, version, status, nodes and the start and finish times from `CurrentTime`. IF saving fails THEN it SHALL log and return `ErrSavingLiveProbe` (exit 1). Without an accepted report it SHALL save nothing. |
| R18 | WHEN the saved status is `passed` THE SYSTEM SHALL return the record and no error. WHEN it is `failed`, `incomplete` or `no_read_nodes` THE SYSTEM SHALL return the record and `ErrLiveProbeFailed` (exit 6). The error SHALL list at most 10 problems as `<node> <status> (<error_code>[ <http_status>])` and say `… and <n> more` when there are more. |
| R19 | THE SYSTEM SHALL log `Info` when a probe starts (run id, trigger, number of requested nodes) and when it ends (run id, status, count per node status), and `Error` on every failure of R16 and R17. It SHALL never log a node output, an input, an environment value or the stderr text other than the redacted detail. |
| R20 | WHEN `ProbeWorkspace(ctx, target)` runs THE SYSTEM SHALL check that `target.WorkspaceProjectDirectory` is a local relative path (`filepath.IsLocal`), else `ErrInvalidInput` field `project_directory`. It SHALL check `src/probe.ts` through the Forge file store under that folder. It SHALL then probe `<absolute FORGE_DIR>/<folder>` with the target's node ids and secret names, taking connectors from the live project (R14–R18). |
| R21 | IF `NewLiveProbeService` gets a nil dependency, a settings folder that is not absolute, or a timeout of 0 or less THEN it SHALL return `ErrLiveProbeMisconfigured` naming the first bad field. |
| R22 | WHEN `LiveProbeRepository.SaveLiveProbe(record)` runs THE SYSTEM SHALL write `probes/<run-id>.json` with `WriteFile`, 2-space indent and a final newline. `FindLiveProbe(runID)` SHALL return the record, an error matching `fs.ErrNotExist` when the file is missing, `ErrLiveProbeRecordCorrupt` for bad JSON or a missing `schema_version`, and `ErrUnsupportedLiveProbeVersion` for a version above 1. |
| R23 | WHEN the service built by `NewProbeCheckedDeployService(inner, liveProbeService)` gets `Deploy`, `Undeploy`, `StartRun` or `DecideRun` THE SYSTEM SHALL pass the call straight to `inner` and run no probe. |
| R24 | WHEN `DeployWithProbe(ctx, target)` runs THE SYSTEM SHALL call `ProbeLive(ctx, ProbeRequest{Trigger: "deploy"})` first. On any error it SHALL return the probe record (nil when none was saved) and that error, without calling `inner.Deploy`. When the probe passed it SHALL call `inner.Deploy(ctx, target)` once and return both results. A deploy error SHALL be returned unchanged, together with the probe record. |
| R25 | WHEN the user runs `forge probe [--node <id>]… [--json]` THE SYSTEM SHALL validate the request, call `ProbeLive` once with trigger `manual`, and print the §4.10 text or the `LiveProbeDTO` as one indented JSON object. With `ErrLiveProbeFailed` it SHALL print the result first and then return the error (exit 6). Every other error SHALL pass through with its own exit code. |
| R26 | WHEN `forge deploy --probe` runs on a command built with `newDeployCommandWithProbe` THE SYSTEM SHALL call `DeployWithProbe` once and print the probe block, then S51's deploy lines; with `--json` it SHALL print one `ProbedDeploymentDTO`. On a probe failure it SHALL print the probe block (when a record came back) and return the error. WHEN `--probe` is absent THE SYSTEM SHALL call `Deploy` exactly as S51 does and print byte-for-byte the same output. |
| R27 | IF `--probe` is given to a deploy command built with `newDeployCommand` (no probe service) THEN THE SYSTEM SHALL call no service and exit 9 with `ErrLiveProbeUnavailable`. |
| R28 | WHEN an update's plan lists `live_read_probe` and the shadow stage passed THE SYSTEM SHALL save status `probing` and load the candidate spec. The node list SHALL be the node ids of the plan's `connector_change` findings that are read nodes in the candidate spec, in spec order with no duplicates. When that list is not empty it SHALL call `ProbeWorkspace` with trigger `update`, detail = the update id, the candidate workspace's `ProjectDirectory`, that list and the candidate spec's `secrets`. When the list is empty it SHALL log `Info` `live read probe not applicable` and run no probe. |
| R29 | WHEN the probe passes (or is not applicable) THE SYSTEM SHALL go on to the accept stage. IF the probe returns any error THEN it SHALL fail the update through S63 R30 with that error unchanged (for example `live_probe_failed`, exit 6), leaving every live file untouched. |
| R30 | WHILE the plan does not list `live_read_probe`, or the update is in `reinstall` mode, THE SYSTEM SHALL not call the probe service and SHALL not save status `probing`, so S63's stage sequence is unchanged. |
| R31 | `NewUpdateService` SHALL accept a nil `UpdateDependencies.LiveProbeService` (it is not added to S63's R42 nil checks, so S63's wiring keeps building until S85 passes it). IF R28's node list is not empty and `LiveProbeService` is nil THEN THE SYSTEM SHALL fail the update through S63 R30 with `ErrLiveProbeUnavailable` (exit 9) and run no probe (fail closed). |
| R32 | THE SYSTEM SHALL store, print and log secrets as env names only. Every record string SHALL match its §4.6 pattern, and stderr text SHALL pass `RedactText` before it reaches an error, so a key-shaped value in node output or stderr never reaches a record, DTO, log line or error message. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The probe runs only `action` nodes with effects `read` and a connector. No `llm`, `agent`, `transform`, `check`, `branch` or write node runs. `trigger` nodes only seed `{fired_at}`. A read whose input comes from a node that does not run is `skipped`. | 00-prd.md:614 (§10.2 `action` column, "read-only calls only"); specs/S34-ts-compiler-scaffold.md:321 (only `action` calls connectors; trigger output); GAP-BRIEF.md:52-53 |
| D02 | A new effect-gate mode `probe` refuses every `perform`, and a probe gate may not hold a connector or a ledger. The gate is the single place that refuses writes, so a write attempt fails the probe. | GAP-BRIEF.md:52-53; 05-architecture.md §8.1, §8.4; S27 D05 (the gate decides by mode, specs/S27-ts-runtime-effects.md:68) |
| D03 | The probe's connector registry allows only the (connector, operation) pairs of the read targets, and treats a call with an idempotency key as a write. MCP tool annotations are not used as a gate. | 05-architecture.md §8.1 (fail closed); research.md #2 (annotations are untrusted hints); S34 R28 (writes carry an idempotency key, specs/S34-ts-compiler-scaffold.md:49) |
| D04 | HTTP 401 → `auth_failed` and 403 → `scope_missing`, read from the numeric status. S26 gives both the code `unauthorized`, so the code alone cannot tell them apart. | research.md #1 (RFC 6750 §3.1); specs/S26-ts-runtime-core.md:56 (R34) |
| D05 | `skipped`, `incomplete` and `no_read_nodes` are never a pass. Every caller treats any status but `passed` as a failed check. | 05-architecture.md §8.1 ("unknown ≠ pass") |
| D06 | The TypeScript probe writes no file and prints one JSON report. Go checks the report strictly and saves the only record, `probes/<run-id>.json`, so probes never appear in S51's run index or canary counts. | 06-contracts.md §2 (`deploy/runs.jsonl` readers S55, S63; Forge files under `.forge/`); 05-architecture.md §7 (atomic writes) |
| D07 | The probe starts connectors exactly as live runs do: S34 `loadLiveConnectors` over the live project's `connectors.json`. So it tests the real auth path. The update workspace has no `connectors.json`, so `--connectors-from` points at the live project. | specs/S34-ts-compiler-scaffold.md:319, :369-371 (§4.9, S34 Q05); specs/S63-update-flow.md:297-299 (copy list has no `connectors.json`) |
| D08 | Required secrets are the spec's `secrets` names. Forge checks that each is set before node starts and never keeps a value. No `ANTHROPIC_API_KEY` is needed, because no llm node runs. | specs/S51-deploy-local-cron.md:62 (R39 names only); specs/S05-workflow-spec.md:95; 05-architecture.md §8.3 |
| D09 | Report strings must match strict patterns, and stderr detail goes through S13 `RedactText`. Outputs and messages are never stored. | 05-architecture.md §8.2, §8.3; 06-contracts.md §5 S13; specs/S27-ts-runtime-effects.md:442 (E32: messages hold no tool text) |
| D10 | The deploy hook is a decorator, `NewProbeCheckedDeployService(inner, liveProbeService)`. It returns `ProbeDeployService` (S51 `DeployService` plus `DeployWithProbe`). The four S51 methods pass straight through. S51 files stay untouched. | GAP-BRIEF.md:54; decisions.md D28; specs/S65-research-staleness.md:45, :252 |
| D11 | `newDeployCommand(deployService)` keeps its signature, so S53's registration still compiles until S85. `newDeployCommandWithProbe(probeDeployService)` adds the working `--probe`, and `--probe` without a probe service fails closed with exit 9. | 05-architecture.md §3.2–§3.3 (only wiring edits `root_command.go`, one wave later); 05-architecture.md §8.1 |
| D12 | Decorator order for S85, inner to outer: S51 → S65 claim check → S81 monitored → S77 probe. The probe must be outermost, because a decorator returns plain `DeployService` and would hide `DeployWithProbe`. The probe is also read-only and fails fast before the claim recheck spends tokens. | specs/S65-research-staleness.md:252 (returns `DeployService`); GAP-BRIEF.md:125-127 (S85 states the order) |
| D13 | In the update flow the probe runs after the shadow stage and before accept, only when the plan lists `live_read_probe`. It covers the read nodes of the `connector_change` findings. | GAP-BRIEF.md:54-55; specs/S52-spec-diff-impact.md:252; specs/S63-update-flow.md:47 (R16), :386-389; 00-prd.md:535 |
| D14 | The new update status `probing` is declared in `internal/models/live_probe.go`, because `update_result.go` is not in S77's Owns. The probe record links back through `trigger_detail` = the update id, so `UpdateRecord` gets no field. | decisions.md D28 (Owns only); specs/S63-update-flow.md:386-389 (record saved at every status change) |
| D15 | A probe failure fails the update through S63's R30 path with the probe error unchanged. | specs/S63-update-flow.md:61 (R30); 05-architecture.md §8.1 |
| D16 | Probe run ids use S51 `NewLiveRunID` (`run-<UTC>-<6 hex>`), which the TS runtime's `runIdPattern` accepts. | 06-contracts.md §8; specs/S51-deploy-local-cron.md:388; specs/S27-ts-runtime-effects.md:91 |
| D17 | Exit codes: 6 the probe ran and did not pass · 3 entry or `connectors.json` missing · 9 secret missing, node failure, bad report, probe not wired · 10 cancelled · 2 bad input · 1 storage or wiring bug. | 06-contracts.md §3 |
| D18 | All probe logic lives in `runtime/probe.ts`, so `make test-runtime` tests it with fakes. `src/probe.ts` is a few lines of glue that render verbatim. Project files import `src/workflow.ts`, which exists only in a compiled project. | specs/S34-ts-compiler-scaffold.md:236-240, :515; S28 D07 (`make test-runtime`) |
| D19 | A probe of the update workspace finds the MCP client package in the live project's `node_modules` by Node's parent-folder lookup. When the package is not found, S27's `sdk_missing` makes the node `error`, and the probe fails closed. | research.md #3 (Node ESM PACKAGE_RESOLVE step 10); specs/S27-ts-runtime-effects.md:50 (R29) |
| D20 | Typed errors live in `internal/apperrors/live_read_probe_errors.go`. | decisions.md D16 (implicit ownership) |
| D21 | `ProbeRequest` validation reuses `ErrInvalidInput` (`NewErrInvalidInput(field, reason)`) and the node id pattern. | internal/apperrors/validation_errors.go:6,12; 06-contracts.md §8; .claude/rules/errors-and-validation.md |

## 4. Contracts
These refine 06-contracts.md §1 (new command `forge probe`, new flag `forge deploy --probe`), §2 (new file `probes/<run-id>.json`) and §7 (new runtime module `probe.ts`, new project file `src/probe.ts`, new gate mode `probe`). Nothing is renamed.

### 4.1 `effect_gate.ts` (changed; additions only)
```ts
export type EffectMode = "live" | "simulate" | "probe";
export type EffectGateReason = "unknown_mode" | "missing_connector" | "missing_ledger" | "not_a_write" | "invalid_request"
  | "connector_mismatch" | "invalid_probe_gate" | "probe_refuses_writes";
// EffectGate constructor: mode "probe" needs neither connector nor ledgerPath; either one present → invalid_probe_gate.
// perform() on a probe gate: first statement throws
//   new EffectGateError("probe_refuses_writes", `probe mode refuses every write; nothing was sent to ${safeConnector}`)
// where safeConnector = request.connector when it is a string matching /^[A-Za-z0-9_.-]{1,64}$/, else "the connector".
```

### 4.2 `runtime/probe.ts` (new)
```ts
import { EffectGate, EffectGateError } from "./effect_gate.ts";
import type { ConnectorClient, ConnectorCallOptions } from "./connector_client.ts";
import { runIdPattern, nodeIdPattern } from "./ledger.ts";

export const probeReportSchemaVersion = 1;
export type ProbeNodeStatus = "ok" | "auth_failed" | "scope_missing" | "error" | "skipped" | "write_refused";
export type ProbeStatus = "passed" | "failed" | "incomplete" | "no_read_nodes";
export interface ProbeInputBinding { node: string; field?: string }
export interface ProbeNodeDefinition { id: string; kind: string; effects: string; connector?: string; operation?: string;
  inputs: Record<string, ProbeInputBinding> }                 // structurally a subset of S34 NodeDefinition
export interface ProbeWorkflow { specHash: string; version: string; order: string[];
  nodes: Record<string, { definition: ProbeNodeDefinition }> } // S34 WorkflowModule satisfies it
export interface ProbeNodeResult { node_id: string; connector: string; operation: string; status: ProbeNodeStatus;
  error_code?: string; http_status?: number; latency_ms: number }
export interface ProbeReport { schema_version: 1; run_id: string; spec_hash: string; version: string;
  status: ProbeStatus; nodes: ProbeNodeResult[] }
export type ProbeUsageReason = "missing_run_id" | "invalid_run_id" | "unknown_flag" | "missing_value"
  | "relative_directory" | "unknown_node" | "duplicate_node" | "not_a_read_node" | "gate_not_probe";
export class ProbeUsageError extends Error {                 // code "probe_usage"
  readonly reason: ProbeUsageReason;
  constructor(reason: ProbeUsageReason, message: string);
}
export interface ProbeArguments { runId: string; connectorsFrom: string | undefined; nodeIds: string[] }
export function parseProbeArguments(argv: string[]): ProbeArguments;            // R11; --node repeatable
export function selectProbeTargets(workflow: ProbeWorkflow, nodeIds: string[]): ProbeNodeDefinition[];   // R04
export interface ConnectorSource { get(name: string): Promise<ConnectorClient> }
export interface ProbeConnectorRegistry extends ConnectorSource { closeAll(): Promise<string[]> }  // names that failed to close
export function createProbeConnectorRegistry(inner: ConnectorSource, targets: ProbeNodeDefinition[],
  effectGate: EffectGate, runId: string): ProbeConnectorRegistry;               // R05
export function classifyProbeError(error: unknown): { status: ProbeNodeStatus; error_code: string; http_status?: number }; // R07
export function overallProbeStatus(nodes: ProbeNodeResult[]): ProbeStatus;      // R08
export interface ReadProbeOptions {
  runId: string; targets: ProbeNodeDefinition[]; registry: ProbeConnectorRegistry; now(): Date;
  resolveInputs(definition: ProbeNodeDefinition, outputs: Map<string, unknown>): Record<string, unknown>; // S34 resolveInputs
  callMapped(operation: () => Promise<unknown>): Promise<unknown>;                                        // S34 callMapped
}
export async function runReadProbe(workflow: ProbeWorkflow, options: ReadProbeOptions): Promise<ProbeReport>; // R06–R09
export interface ProbeMainDependencies {
  projectDirectory: string;
  loadConnectors(projectDirectory: string, version: string): ConnectorSource;   // S34 loadLiveConnectors
  resolveInputs(definition: ProbeNodeDefinition, outputs: Map<string, unknown>): Record<string, unknown>;
  callMapped(operation: () => Promise<unknown>): Promise<unknown>;
  now(): Date; writeOutput(line: string): void; writeError(line: string): void;
}
export async function runProbeMain(argv: string[], workflow: ProbeWorkflow, dependencies: ProbeMainDependencies): Promise<number>; // R10, R11
```
Callback members use method syntax so S34's functions (typed on `NodeDefinition`) fit. The refused path of a registry client calls
`effectGate.perform({run_id: runId, node_id: "probe", connector: name, operation, effects: "write", payload: input,
idempotency_key: options?.idempotencyKey ?? "probe"})`. The probe gate throws before reading any of it. `probe.ts`
imports only `./effect_gate.ts`, `./connector_client.ts` (type only) and `./ledger.ts`. It never imports `src/` files or npm packages.

### 4.3 `src/probe.ts` (new project file, rendered verbatim, no `.tmpl`)
```ts
import path from "node:path";
import { fileURLToPath } from "node:url";
import { workflow } from "./workflow.ts";
import { loadLiveConnectors } from "./forge/connectors.ts";
import { resolveInputs } from "./forge/run_node.ts";
import { callMapped } from "./forge/connector_errors.ts";
import { runProbeMain } from "./runtime/probe.ts";

const projectDirectory = path.dirname(path.dirname(fileURLToPath(import.meta.url)));
process.exitCode = await runProbeMain(process.argv.slice(2), workflow, {
  projectDirectory, loadConnectors: loadLiveConnectors, resolveInputs, callMapped,
  now: () => new Date(),
  writeOutput: (line) => { process.stdout.write(line + "\n"); },
  writeError: (line) => { process.stderr.write(line + "\n"); },
});
```
| mode | arguments | stdout | exit |
|---|---|---|---|
| probe | `--run-id <run id>` (required) · `--connectors-from <absolute dir>` (default: project folder) · `--node <id>` (repeatable) | one `ProbeReport` JSON line | 0 `passed` · 1 any other status · 2 usage (stderr only) · 1 crash (stderr only) |

### 4.4 Go model (`internal/models/live_probe.go`)
```go
package models

// CurrentLiveProbeSchemaVersion is the format of probes/<run-id>.json.
const CurrentLiveProbeSchemaVersion = 1

// Who asked for a live read probe.
const (
    LiveProbeTriggerManual = "manual" // forge probe
    LiveProbeTriggerDeploy = "deploy" // forge deploy --probe
    LiveProbeTriggerUpdate = "update" // forge update, plan lists live_read_probe
)

// Probe outcomes (whole probe) and node outcomes.
const (
    LiveProbeStatusPassed      = "passed"
    LiveProbeStatusFailed      = "failed"
    LiveProbeStatusIncomplete  = "incomplete"
    LiveProbeStatusNoReadNodes = "no_read_nodes"

    LiveProbeNodeOK            = "ok"
    LiveProbeNodeAuthFailed    = "auth_failed"
    LiveProbeNodeScopeMissing  = "scope_missing"
    LiveProbeNodeError         = "error"
    LiveProbeNodeSkipped       = "skipped"
    LiveProbeNodeWriteRefused  = "write_refused"
)

// UpdateStatusProbing is the S63 update status while the live read probe runs (D14).
const UpdateStatusProbing = "probing"

// LiveProbeRecord is one saved live read probe. It holds names and outcomes, never values.
type LiveProbeRecord struct {
    SchemaVersion    int                   `json:"schema_version"`
    RunID            string                `json:"run_id"`
    Trigger          string                `json:"trigger"`
    TriggerDetail    string                `json:"trigger_detail,omitempty"` // the update id for trigger "update"
    ProjectDirectory string                `json:"project_directory"`        // "." for live, FORGE_DIR-relative workspace otherwise
    SpecHash         string                `json:"spec_hash"`
    Version          string                `json:"version"`                  // compiled "spec-<12 hex>"
    Status           string                `json:"status"`
    Nodes            []LiveProbeNodeResult `json:"nodes"`
    StartedAt        time.Time             `json:"started_at"`
    FinishedAt       time.Time             `json:"finished_at"`
}

// LiveProbeNodeResult is the outcome of one read node.
type LiveProbeNodeResult struct {
    NodeID              string `json:"node_id"`
    Connector           string `json:"connector"`
    Operation           string `json:"operation"`
    Status              string `json:"status"`
    ErrorCode           string `json:"error_code,omitempty"`
    HTTPStatus          int    `json:"http_status,omitempty"`
    LatencyMilliseconds int64  `json:"latency_ms"`
}

// LiveProbeTarget says what ProbeWorkspace probes (used by the update flow).
type LiveProbeTarget struct {
    Trigger                   string
    TriggerDetail             string
    WorkspaceProjectDirectory string   // FORGE_DIR-relative, e.g. updates/current/candidate/project
    NodeIDs                   []string // read nodes only; the caller filters (R28)
    SecretNames               []string
}

// ProbedDeployment is what DeployWithProbe returns.
type ProbedDeployment struct {
    Probe      *LiveProbeRecord
    Deployment *Deployment // nil when the probe did not pass or Deploy failed
}
```
`probes/run-20261209T100000-0a1b2c.json`:
```json
{
  "schema_version": 1,
  "run_id": "run-20261209T100000-0a1b2c",
  "trigger": "deploy",
  "project_directory": ".",
  "spec_hash": "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3",
  "version": "spec-9f2c41aa07be",
  "status": "failed",
  "nodes": [
    { "node_id": "next_post", "connector": "sheets", "operation": "read_rows", "status": "ok", "latency_ms": 412 },
    { "node_id": "fetch_mentions", "connector": "x", "operation": "list_mentions", "status": "scope_missing", "error_code": "unauthorized", "http_status": 403, "latency_ms": 98 }
  ],
  "started_at": "2026-12-09T10:00:00Z",
  "finished_at": "2026-12-09T10:00:02Z"
}
```

### 4.5 Errors (`internal/apperrors/live_read_probe_errors.go`)
| error | constructor | exit | code | message |
|---|---|---|---|---|
| `ErrLiveProbeFailed{RunID, Status string; Problems []string}` | `NewErrLiveProbeFailed(runID, status, problems)` | 6 (`ExitCodeCheckFailed`) | `live_probe_failed` | `live read probe run-… did not pass (failed): fetch_mentions scope_missing (unauthorized 403); nothing was written`; for `no_read_nodes`: `live read probe run-… found no read node to probe; nothing was confirmed` |
| `ErrLiveProbeEntryNotFound{Path string}` | `NewErrLiveProbeEntryNotFound(path)` | 3 | `live_probe_entry_not_found` | `src/probe.ts not found in <project>; run forge build to recompile the workflow` |
| `ErrLiveProbeConnectorsNotFound{Path string}` | `NewErrLiveProbeConnectorsNotFound(path)` | 3 | `live_probe_connectors_not_found` | `connectors.json not found in <project>; the live read probe starts connectors the same way live runs do (see connectors.example.json)` |
| `ErrLiveProbeSecretMissing{Names []string}` | `NewErrLiveProbeSecretMissing(names)` | 9 | `live_probe_secret_missing` | `the live read probe needs X_API_TOKEN, which is not set; Forge never stores secret values` |
| `ErrLiveProbeRunFailed{Reason, Detail string; Err error}` | `NewErrLiveProbeRunFailed(reason, detail, err)` | 9 | `live_probe_run_failed` | `the live read probe could not run (bad_report): <redacted detail>` |
| `ErrLiveProbeCancelled{RunID string}` | `NewErrLiveProbeCancelled(runID)` | 10 | `live_probe_cancelled` | `live read probe run-… was cancelled; nothing was saved` |
| `ErrLiveProbeUnavailable{}` | `NewErrLiveProbeUnavailable()` | 9 | `live_probe_unavailable` | `this forge command was built without the live read probe, which --probe and an update whose plan lists live_read_probe need` |
| `ErrLiveProbeMisconfigured{Field string}` | `NewErrLiveProbeMisconfigured(field)` | 1 | `live_probe_misconfigured` | `live read probe is not wired: <field> is missing or invalid` |
| `ErrSavingLiveProbe{Err error}` | `NewErrSavingLiveProbe(err)` | 1 | `live_probe_save_failed` | `could not save the live read probe record: <cause>` |
| `ErrLiveProbeRecordCorrupt{Path string}` | `NewErrLiveProbeRecordCorrupt(path)` | 1 | `live_probe_record_corrupt` | `probes/run-….json is not a valid probe record` |
| `ErrUnsupportedLiveProbeVersion{Found, Supported int}` | `NewErrUnsupportedLiveProbeVersion(found, supported)` | 1 | `live_probe_version_unsupported` | `probe record has schema_version 2, but this forge reads up to 1` |
Wrapping errors (`ErrLiveProbeRunFailed`, `ErrSavingLiveProbe`) implement `Unwrap`. No message holds a secret value, a node output or raw stderr.
`ErrLiveProbeRunFailed` reasons: `bad_exit`, `bad_report`, `inconsistent_report`, `timed_out`, `node_not_started`.

### 4.6 Report decoding (`internal/services/live_probe_service_report.go`)
```go
type liveProbeReport struct {          // strict decode of the src/probe.ts JSON line
    SchemaVersion int                  `json:"schema_version"`
    RunID         string               `json:"run_id"`
    SpecHash      string               `json:"spec_hash"`
    Version       string               `json:"version"`
    Status        string               `json:"status"`
    Nodes         []liveProbeNodeReport `json:"nodes"`
}
type liveProbeNodeReport struct {
    NodeID    string `json:"node_id"`;   Connector string `json:"connector"`; Operation string `json:"operation"`
    Status    string `json:"status"`;    ErrorCode string `json:"error_code"`; HTTPStatus int `json:"http_status"`
    LatencyMilliseconds int64 `json:"latency_ms"`
}
func decodeLiveProbeReport(stdout []byte, runID string, requestedNodeIDs []string) (liveProbeReport, error) // R16
func overallLiveProbeStatus(nodes []models.LiveProbeNodeResult) string                                       // R08 in Go
const maxLiveProbeReportBytes = 1 << 20
```
| field | pattern |
|---|---|
| `spec_hash` | `^[0-9a-f]{64}$` |
| `version` | `^spec-[0-9a-f]{12}$` |
| `node_id` | `^[a-z][a-z0-9_]*$` |
| `connector`, `operation` | `^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$` |
| `error_code` | empty, or `^[a-z][a-z0-9_]{0,63}$` |
| `http_status` | 0, or 100–599 |
| `latency_ms` | ≥ 0 |
| node `status` / report `status` | the §4.4 constants |
A node with status `ok` must have an empty `error_code`. Any other node status must have a non-empty one.

### 4.7 Repository, request, service, decorator
```go
// internal/repositories/live_probe_repository.go
type LiveProbeRepository interface {
    SaveLiveProbe(record *models.LiveProbeRecord) error           // probes/<run-id>.json, WriteFile, 2-space indent, final newline
    FindLiveProbe(runID string) (*models.LiveProbeRecord, error)  // fs.ErrNotExist | ErrLiveProbeRecordCorrupt | ErrUnsupportedLiveProbeVersion
    LiveProbePath(runID string) string                            // "probes/<run-id>.json"
}
func NewLiveProbeRepository(forgeFileStore storage.FileStore) LiveProbeRepository
const liveProbeDirectory = "probes"

// internal/requests/probe_request.go
type ProbeRequest struct {
    NodeIDs []string // from --node; empty = every read node
    Trigger string   // models.LiveProbeTriggerManual or LiveProbeTriggerDeploy
}
func (request ProbeRequest) Validate() error // R12

// internal/services/live_probe_service.go
type LiveProbeService interface {
    ProbeLive(ctx context.Context, request requests.ProbeRequest) (*models.LiveProbeRecord, error)      // R13–R19
    ProbeWorkspace(ctx context.Context, target models.LiveProbeTarget) (*models.LiveProbeRecord, error) // R20
}
type LiveProbeDependencies struct {
    SpecService         SpecService                     // S05, live
    LiveProbeRepository repositories.LiveProbeRepository
    NodeRunner          adapters.NodeRunner             // S34
    ProjectFileStore    storage.FileStore               // live project root (src/probe.ts, connectors.json)
    ForgeFileStore      storage.FileStore               // FORGE_DIR root (workspace src/probe.ts)
    SecretScanner       SecretScanner                   // S13
    LookupEnvironment   func(name string) (string, bool) // os.LookupEnv in production
    Logger              *slog.Logger
    CurrentTime         func() time.Time
    RandomSource        io.Reader                       // crypto/rand.Reader in production
}
type LiveProbeSettings struct {
    ForgeDirectory, ProjectDirectory string        // absolute
    Timeout                          time.Duration // LiveProbeTimeout in production
}
const LiveProbeTimeout = 120 * time.Second // not an env var (06-contracts §4 lists none); Q02
func NewLiveProbeService(dependencies LiveProbeDependencies, settings LiveProbeSettings) (LiveProbeService, error) // R21

// internal/services/probe_checked_deploy.go
type ProbeDeployService interface {
    DeployService
    DeployWithProbe(ctx context.Context, target string) (*models.ProbedDeployment, error) // R24
}
// NewProbeCheckedDeployService returns a DeployService that can run a live read probe before Deploy when asked.
func NewProbeCheckedDeployService(inner DeployService, liveProbeService LiveProbeService) ProbeDeployService

// internal/services/update_service.go (changed): UpdateDependencies gains one optional field (R31: not in the R42 nil checks;
// nil fails the update with ErrLiveProbeUnavailable only when a read node must be probed).
    LiveProbeService LiveProbeService // S77
```
File split for the service (each function ≤ 40 lines): `live_probe_service.go` (interface, constructor, `ProbeLive`,
`ProbeWorkspace`, `runProbe`), `live_probe_service_guards.go` (`checkReadNodes`, `checkProbeEntry`,
`checkConnectorsFile`, `checkSecretNames`, `checkWorkspaceDirectory`), `live_probe_service_report.go` (§4.6,
`probeProblems`, `lastStderrLine`), `update_service_probe.go` (`probeCandidate`, `probeNodeIDs`).

### 4.8 DTOs and mappers
```go
// internal/dtos/live_probe_dto.go
type LiveProbeDTO struct {
    RunID      string             `json:"run_id"`
    Trigger    string             `json:"trigger"`
    Status     string             `json:"status"`
    SpecHash   string             `json:"spec_hash"`
    Nodes      []LiveProbeNodeDTO `json:"nodes"`
    RecordPath string             `json:"record_path"` // FORGE_DIR-relative
    StartedAt  string             `json:"started_at"`  // RFC 3339 UTC
    FinishedAt string             `json:"finished_at"`
}
type LiveProbeNodeDTO struct {
    NodeID, Connector, Operation, Status string // json: node_id, connector, operation, status
    ErrorCode  string `json:"error_code,omitempty"`
    HTTPStatus int    `json:"http_status,omitempty"`
    LatencyMS  int64  `json:"latency_ms"`
}
type ProbedDeploymentDTO struct {
    Probe      LiveProbeDTO   `json:"probe"`
    Deployment *DeploymentDTO `json:"deployment"` // S51 DTO; null when not deployed
}
// internal/mappers/live_probe_mapper.go
func ToLiveProbeDTO(record *models.LiveProbeRecord, recordPath string) dtos.LiveProbeDTO
func ToProbedDeploymentDTO(probed *models.ProbedDeployment, recordPath string) dtos.ProbedDeploymentDTO // uses S51 ToDeploymentDTO
```

### 4.9 Commands
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge probe` | none (`Args` check → `ErrInvalidInput` field `arguments`) | `--node` string slice (repeatable), `--json` | §4.10 text, or one indented `LiveProbeDTO` | 0, 1, 2, 3, 6, 9, 10 |
| `forge deploy` | — | S51's `--target`, `--json`, plus `--probe` bool (default false) | without `--probe`: S51 unchanged; with it: probe block, then S51 lines; `--json`: one `ProbedDeploymentDTO` | S51's 0, 1, 2, 3, 4, 5, 8, 9, plus 6, 10 |
```go
// newProbeCommand returns "forge probe". It makes one call: ProbeLive.
func newProbeCommand(liveProbeService services.LiveProbeService) *cobra.Command
// newDeployCommand keeps S51's signature; --probe on it fails with ErrLiveProbeUnavailable (R27).
func newDeployCommand(deployService services.DeployService) *cobra.Command
// newDeployCommandWithProbe is what S85 registers; --probe calls DeployWithProbe, otherwise Deploy.
func newDeployCommandWithProbe(probeDeployService services.ProbeDeployService) *cobra.Command
```
Both deploy constructors build through one unexported `buildDeployCommand(deployService services.DeployService, probeDeployService services.ProbeDeployService)`. The probe service is nil for `newDeployCommand`.

### 4.10 Text output (stdout)
```text
Live read probe run-20261209T100000-0a1b2c: failed (1 of 2 read nodes ok)
  next_post  sheets.read_rows  ok  412ms
  fetch_mentions  x.list_mentions  scope_missing  unauthorized 403  98ms
Nothing was written. Record: probes/run-20261209T100000-0a1b2c.json
```
Header: `Live read probe <run id>: <status> (<n ok> of <n nodes> read nodes ok)`. For `no_read_nodes` the parenthesis
reads `(no read node to probe)`. One line per node: two spaces, then `<node_id>  <connector>.<operation>  <status>`,
then `  <error_code>[ <http_status>]` when set, then `  <latency>ms`. `cli.Execute` prints the error after the block. For
`forge deploy --probe`, the same block is followed by S51's §4.8 lines.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/live_probe.go | new | model | §4.4 | internal/models/project_state.go |
| 2 | internal/apperrors/live_read_probe_errors.go | new | errors | §4.5 | internal/apperrors/project_errors.go |
| 3 | internal/repositories/live_probe_repository.go, live_probe_repository_test.go | new | repository | §4.7 | internal/repositories/project_repository.go |
| 4 | internal/requests/probe_request.go, probe_request_test.go | new | request | §4.7 `Validate` | internal/requests/init_project_request.go |
| 5 | internal/assets/typescript/runtime/effect_gate.ts | changed | runtime (TS) | §4.1 mode `probe` | — (S27 file) |
| 6 | internal/assets/typescript/runtime/effect_gate_probe.test.ts | new | test (TS) | T01, T02 | internal/assets/typescript/runtime/effect_gate.test.ts |
| 7 | internal/assets/typescript/runtime/probe.ts, probe.test.ts | new | runtime (TS) | §4.2; T03–T09 | internal/assets/typescript/runtime/effect_gate.ts |
| 8 | internal/assets/typescript/project/src/probe.ts | new | project template | §4.3 verbatim | internal/assets/typescript/project/src/main.ts |
| 9 | internal/services/live_probe_service.go, live_probe_service_guards.go, live_probe_service_report.go | new | service | §4.6, §4.7 | internal/services/project_service.go, project_service_guards.go |
| 10 | internal/services/live_probe_service_fakes_test.go, live_probe_service_test.go, live_probe_service_report_test.go, live_probe_service_node_test.go | new | test | fake `NodeRunner`, fake `LiveProbeService`; T11–T21, T31 | internal/services/project_service_test.go |
| 11 | internal/services/probe_checked_deploy.go, probe_checked_deploy_test.go | new | service | §4.7 decorator; T22, T23 | internal/services/claim_recheck_service_deploy.go (S65) |
| 12 | internal/services/update_service.go | changed | service | optional `LiveProbeService` dependency (R31, no R42 check), call `probeCandidate` between shadow and accept | — (S63 file) |
| 13 | internal/services/update_service_probe.go, update_service_probe_test.go | new | service | R28–R31; T27–T30 | internal/services/update_service_plan.go (S63) |
| 14 | internal/services/update_service_test.go | changed | test | the S63 dependency builder gets the fake `LiveProbeService` (always `passed`); where an S63 test asserts the exact saved status sequence of a plan that lists `live_read_probe` with a read node, only the expected sequence gains `probing` (D28); the R42 nil table is unchanged | — |
| 15 | internal/dtos/live_probe_dto.go | new | dto | §4.8 | internal/dtos/project_status_dto.go |
| 16 | internal/mappers/live_probe_mapper.go, live_probe_mapper_test.go | new | mapper | §4.8; T24 | internal/mappers/project_mapper.go |
| 17 | internal/cli/probe_command.go, probe_command_fakes_test.go, probe_command_test.go | new | command | §4.9, §4.10; T25 | internal/cli/init_command.go |
| 18 | internal/cli/deploy_command.go, deploy_command_test.go, deploy_command_fakes_test.go | changed | command | `--probe`, `newDeployCommandWithProbe`; T26; the S51 fake gains nothing, a fake `ProbeDeployService` embeds it | — (S51 files) |
| 19 | docs/features/002-forge-v1/built/S77-live-read-probe.md | new | docs | what was built | — |

Consequence outside the Owns cell (Q04): adding `project/src/probe.ts` puts `src/probe.ts` into every compiled project
(S34 R07). So S34's goldens `internal/services/testdata/golden/typescript/{x_posting,all_kinds}/` (`files.txt` and the new
`src/probe.ts`) must be regenerated with `go test ./internal/services/ -run Golden -update`. They are regenerated, never
hand-edited. No other wave-12 spec touches the project templates or those goldens.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | probe gate built with `connector` or `ledgerPath` | `EffectGateError` `invalid_probe_gate` at construction |
| E02 | probe gate `perform` with a valid `external_write`, a `read`, a blank run id | all three: `probe_refuses_writes`; connector spy 0 calls; no ledger file in the temp dir |
| E03 | gate mode `"Probe"`, `"deploy"`, `""` | still `unknown_mode` (R03) |
| E04 | workflow has only write nodes | report `no_read_nodes`, `nodes: []`, exit 1; `forge probe` prints `(no read node to probe)` and exits 6 |
| E05 | `--node publish` where `publish` is `external_write` | Go: exit 2, `node "publish" has effects external_write; the live read probe runs read nodes only`; no node process |
| E06 | `--node ghost`, or `--node a --node a` | exit 2 (`no node "ghost" in spec.yaml` / duplicate), no node process |
| E07 | read B takes input from read A, and A gets 401 | A `auth_failed`, B `skipped` (`missing_input`), status `failed` |
| E08 | read node input comes from an `llm` node | node `skipped` `missing_input`; status `incomplete`; exit 6 |
| E09 | connector answers 401 · 403 · 429 · 500 · timeout | `auth_failed` 401 · `scope_missing` 403 · `error` `connector_error` 429 · `error` `connector_error` 500 · `error` `timeout` (S26 code); one call each, no retry |
| E10 | MCP tool result `isError: true` (no status) | `error` with S27's code `connector_call_failed`; no tool text anywhere (Q07) |
| E11 | something calls `client.call("create_post", …)` through the probe registry, or a read op with `idempotencyKey` | gate refuses; node `write_refused`; status `failed`; inner client never called |
| E12 | connector missing from `connectors.json` | `error` `connector_not_configured`; other nodes still probed |
| E13 | MCP client package not installed (fresh workspace, no parent `node_modules`) | each target `error` `connector_not_configured` (S27 `sdk_missing`); status `failed`; exit 6 |
| E14 | no `connectors.json` in the live project | exit 3 `live_probe_connectors_not_found`; no node process |
| E15 | project compiled before S77 (no `src/probe.ts`) | exit 3 `src/probe.ts not found …; run forge build …` |
| E16 | spec `secrets: [X_API_TOKEN]`, variable unset or `"   "` | exit 9 naming `X_API_TOKEN`; no node process; a present secret's fake value appears in no error, log or file |
| E17 | node prints `{"schema_version":1,…,"extra":1}` · two JSON lines · 2 MiB · exit 3 · exit 0 with status `failed` · `passed` with an `error` node | `ErrLiveProbeRunFailed` `bad_report` · `bad_report` · `bad_report` · `bad_exit` · `inconsistent_report` · `inconsistent_report`; exit 9; no record |
| E18 | stderr last `forge probe: ` line holds `sk-ant-FAKE-0000-NOT-A-REAL-KEY-0000`; or the last stderr line is an MCP server's `{"email":"jane@example.com"}` | the error detail shows `[REDACTED]` (S13), never the literal; a non-`forge probe: ` line never appears in the detail, error or log (detail empty) |
| E19 | node exceeds the timeout | `bad_exit` is not used; reason `timed_out`, exit 9 |
| E20 | user presses Ctrl-C during the probe | `ErrLiveProbeCancelled`, exit 10, no record |
| E21 | saving the record fails (`FailingFileStore`) | exit 1 `live_probe_save_failed`, logged; deploy not called |
| E22 | `forge deploy --probe` when already deployed | probe runs (read-only), passes, then S51 returns `ErrAlreadyDeployed` exit 4 unchanged (Q08) |
| E23 | `forge deploy` without `--probe` | no probe call; output and exit codes byte-for-byte S51's |
| E24 | `forge deploy --probe` on a command built by `newDeployCommand` | exit 9 `live_probe_unavailable`; no service call |
| E25 | update plan has `connector_change` only on write node `publish` | no probe, Info `live read probe not applicable`, update continues (Q03) |
| E26 | update probe returns `scope_missing` | update `failed` with `error_code` `live_probe_failed`, history archived, workspaces deleted, live files untouched, exit 6 |
| E27 | `forge update --reinstall` | no probe (R30) |
| E28 | a scheduled run starts while `forge probe` runs | both run; the probe takes no run lock and writes no deploy file (Q05) |
| E29 | read output is large or holds a token-shaped string | kept in memory only; never in the report, record, DTO or log |
| E30 | workspace directory `../outside` or `/tmp/x` | exit 2 `ErrInvalidInput` field `project_directory`; no node process |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02 | unit (TS) | the probe gate refuses every write and holds no write path | internal/assets/typescript/runtime/effect_gate_probe.test.ts | E01, E02; spy connector call count 0; temp dir has no ledger file; message names a safe connector only |
| T02 | R03 | unit (TS) | live and simulate gates behave as before and near-miss modes stay unknown | internal/assets/typescript/runtime/effect_gate_probe.test.ts | E03; one live and one simulate perform still `performed` / `captured` |
| T03 | R04 | unit (TS) | selectProbeTargets keeps read action nodes in order and refuses bad node ids | internal/assets/typescript/runtime/probe.test.ts | table: mixed kinds, effects `none` with connector excluded, E05/E06 reasons |
| T04 | R05 | unit (TS) | the probe registry forwards allowed reads and sends everything else to the gate | internal/assets/typescript/runtime/probe.test.ts | E11; `gate_not_probe` for a live gate; `closeAll` closes each opened client once and returns names that failed |
| T05 | R06, R09 | unit (TS) | runReadProbe calls each read node once and keeps outputs out of the report | internal/assets/typescript/runtime/probe.test.ts | trigger seed, chained input reaches node B, call count = targets, E29: `JSON.stringify(report)` lacks the fake output; temp dir unchanged |
| T06 | R07 | unit (TS) | classifyProbeError maps errors without reading messages | internal/assets/typescript/runtime/probe.test.ts | table E09, E10, E07 `missing_input`, `EffectGateError`, code `"Bad Code"` → `uncaught_error`, message with a fake key never returned |
| T07 | R08 | unit (TS) | overallProbeStatus never treats unknown as a pass | internal/assets/typescript/runtime/probe.test.ts | table: empty → `no_read_nodes`; ok+skipped → `incomplete`; ok+error → `failed`; all ok → `passed` |
| T08 | R10, R11 | unit (TS) | runProbeMain prints one report line and returns the documented exit codes | internal/assets/typescript/runtime/probe.test.ts | passed → 0 + one line; failed → 1; usage → 2 with empty stdout; thrown error with a message holding a fake key → 1 with empty stdout and stderr exactly `forge probe: unexpected Error`; close failure → stderr `forge probe: could not close connector <name>` only; `loadConnectors` gets `--connectors-from` |
| T09 | R11 | unit (TS) | parseProbeArguments reads run id, connectors folder and repeated nodes | internal/assets/typescript/runtime/probe.test.ts | table: missing/invalid run id, unknown flag, missing value, relative folder |
| T10 | R12 | unit | TestProbeRequestRejectsBadNodeIDsAndTriggers | internal/requests/probe_request_test.go | table: `Publish`, `1a`, duplicate, trigger `update`, valid |
| T11 | R22 | unit | TestLiveProbeRepositorySavesAndFindsRecords | internal/repositories/live_probe_repository_test.go | §4.4 example round trip, path, indent, newline; missing → `fs.ErrNotExist`; corrupt; version 2 |
| T12 | R21 | unit | TestNewLiveProbeServiceRejectsMissingDependencies | internal/services/live_probe_service_test.go | table: each nil field, relative folder, zero timeout |
| T13 | R13 | unit | TestProbeLiveRejectsUnknownAndWriteNodesBeforeRunning | internal/services/live_probe_service_test.go | E05, E06; spec errors unchanged; fake runner call count 0 |
| T14 | R14, R32 | unit | TestProbeLiveChecksEntryConnectorsAndSecretsBeforeRunning | internal/services/live_probe_service_test.go | E14, E15, E16 in this order; names sorted; fake secret value absent from error and captured log |
| T15 | R15 | unit | TestProbeLiveRunsProbeEntryWithRunIDAndConnectorsFolder | internal/services/live_probe_service_test.go | Directory, Arguments (with `--node` in request order), Environment nil, Timeout; run id matches `LiveRunIDPattern` |
| T16 | R16, R32 | unit | TestDecodeLiveProbeReportRefusesBadOrInconsistentReports | internal/services/live_probe_service_report_test.go | E17 table, each §4.6 pattern, unrequested node id, E18 redaction and connector stderr excluded |
| T17 | R16 | unit | TestProbeLiveMapsRunnerErrorsToTypedErrors | internal/services/live_probe_service_test.go | E19 `timed_out`, E20 cancelled (exit 10), start error `node_not_started` with `errors.Unwrap`; no record saved |
| T18 | R17, R18 | unit | TestProbeLiveSavesRecordAndFailsUnlessPassed | internal/services/live_probe_service_test.go | table: passed → nil; failed, incomplete, no_read_nodes → `ErrLiveProbeFailed` exit 6 with problems; 11 problems → `… and 1 more`; record times from `FixedClock` |
| T19 | R17 | unit | TestProbeLiveReturnsSavingErrorWhenStorageFails | internal/services/live_probe_service_test.go | E21 |
| T20 | R20 | unit | TestProbeWorkspaceProbesCandidateWithLiveConnectors | internal/services/live_probe_service_test.go | absolute workspace Directory, `--connectors-from` = live folder, entry checked in the Forge store, E30 |
| T21 | R19, R32 | unit | TestProbeLiveLogsOutcomesWithoutValues | internal/services/live_probe_service_test.go | Info start/end, Error on bad report; log buffer lacks output text, env value and raw stderr |
| T22 | R23 | unit | TestProbeCheckedDeployServicePassesCallsThroughWithoutProbing | internal/services/probe_checked_deploy_test.go | Deploy, Undeploy, StartRun, DecideRun reach inner; probe calls 0 |
| T23 | R24 | unit | TestDeployWithProbeDeploysOnlyAfterAPassingProbe | internal/services/probe_checked_deploy_test.go | failed → inner.Deploy 0 calls, record returned; passed → probe then Deploy once (call order); deploy error unchanged with record; E21 |
| T24 | R25, R26 | unit | TestLiveProbeMapperBuildsDTOs | internal/mappers/live_probe_mapper_test.go | RFC 3339 times, omitted empty error code, nil deployment → null |
| T25 | R25 | command | TestProbeCommandPrintsResultAndExitCodes | internal/cli/probe_command_test.go | §4.10 text exact, `--json` one object, failure prints block then exit 6, `--node Bad` exit 2, extra argument exit 2, service exit 9 passed through |
| T26 | R26, R27 | command | TestDeployCommandProbeFlag | internal/cli/deploy_command_test.go | E23 output equals S51's golden lines, `--probe` text and `--json`, probe failure exit 6 with block, E24 exit 9 |
| T27 | R28, R29 | unit | TestUpdateRunsLiveProbeWhenPlanListsIt | internal/services/update_service_probe_test.go | saved statuses include `probing` between `shadowing` and `accepting`; target node ids = read nodes of `connector_change`, secrets, workspace, trigger detail = update id; E26 failure path through R30 |
| T28 | R28 | unit | TestUpdateSkipsLiveProbeWhenNoReadNodeUsesChangedConnector | internal/services/update_service_probe_test.go | E25; probe calls 0; update reaches accept |
| T29 | R30 | unit | TestUpdateWithoutProbeCheckKeepsStageSequence | internal/services/update_service_probe_test.go | plan without `live_read_probe` and `--reinstall` (E27): probe calls 0, no `probing` status |
| T30 | R31 | unit | TestUpdateWithoutLiveProbeServiceFailsClosedOnlyWhenAReadNodeMustBeProbed | internal/services/update_service_probe_test.go | `NewUpdateService` with nil `LiveProbeService` returns no error (S63's R42 nil table unchanged); plan with a `connector_change` read node → update `failed`, `error_code` `live_probe_unavailable`, exit 9, live files untouched; E25 plan (write node only) → reaches accept |
| T31 | R06, R09, R10, R16 | unit | TestCompiledProjectProbeEntryPrintsAValidReportWithRealNode | internal/services/live_probe_service_node_test.go | compiles the `x_posting` fixture into `t.TempDir()` (S34 T42 shape), writes `connectors.json` with a missing command, runs `node src/probe.ts`; Go decodes the line; status `failed`, every read node `error`; no file under `.forge/`; `t.Skip("node ≥ 22.18 not available")` otherwise |
| T32 | R25, R14 | e2e (handed to wire-wave-12) | TestProbeWithoutConnectorsFileExitsNotFound | tests/e2e/wave_12_e2e_test.go (S85) | real binary, compiled fixture, no `connectors.json` → exit 3, message names the file |
| T33 | R13 | e2e (handed to wire-wave-12) | TestProbeOfWriteNodeExitsInvalidInput | tests/e2e/wave_12_e2e_test.go (S85) | `forge probe --node publish` → exit 2, no `.forge/probes/` folder |
| T34 | R24, R26 | e2e (handed to wire-wave-12) | TestDeployWithProbeRefusesWhenProbeFails | tests/e2e/wave_12_e2e_test.go (S85) | `FORGE_DEPLOYER=fake`, `connectors.json` with a missing command → exit 6, probe record saved, no `deploy/deployment.json` |
| T35 | R14, R32 | e2e (handed to wire-wave-12) | TestProbeWithMissingSecretExitsDependencyUnavailable | tests/e2e/wave_12_e2e_test.go (S85) | spec `secrets: [X_API_TOKEN]` unset → exit 9 naming it; another set fake value appears in no output or file |

## 8. Out of scope
- Using MCP tool annotations (`readOnlyHint`) as a gate. They are untrusted hints, and `connector_client.ts` (S27) has
  no `listTools` (research.md #2). The probe trusts the spec's `effects` label, which L0 lint and spec review own.
- Telling MCP `tool_error` auth failures apart from other tool errors (Q07), and re-auth notifications (S55, S81).
- Probing `agent` tools, LLM calls (`ANTHROPIC_API_KEY`) or write nodes in any form, including "dry-run" writes.
- Checking that the compiled code matches `spec.yaml`. The probe tests the compiled project that would run, and the
  record carries its `spec_hash`. S51 checks the hash at deploy.
- Scheduling probes, or listing past probes (`forge probe` prints only the run it made). The records stay in `probes/`.
- Passing secrets to MCP servers. The probe uses whatever `loadLiveConnectors` does for live runs (S34 §4.9, S51 Q05).
- **Wiring (S85, wire-wave-12) must:**
  - Build the repository: `repositories.NewLiveProbeRepository(forgeFileStore)`.
  - Build the service: `services.NewLiveProbeService(services.LiveProbeDependencies{SpecService, LiveProbeRepository,
    NodeRunner: S34 nodeRunner, ProjectFileStore, ForgeFileStore, SecretScanner: services.NewSecretScanner(),
    LookupEnvironment: os.LookupEnv, Logger, CurrentTime: time.Now, RandomSource: crypto/rand.Reader},
    services.LiveProbeSettings{ForgeDirectory: <absolute FORGE_DIR>, ProjectDirectory: <absolute FORGE_PROJECT_DIR>,
    Timeout: services.LiveProbeTimeout})`. It handles the constructor error the way app.go handles others.
  - Wrap the deploy service outermost (D12): S51 → `NewClaimCheckedDeployService` (S65) → S81's
    `NewMonitoredDeployService` → `services.NewProbeCheckedDeployService(<that>, liveProbeService)`.
  - Register `newDeployCommandWithProbe(probeCheckedDeployService)` in place of `newDeployCommand(…)`, and
    `newProbeCommand(liveProbeService)`.
  - Pass `LiveProbeService: liveProbeService` in S63's `UpdateDependencies` (optional at construction, R31; without it an
    update that must probe a read node fails with exit 9).
  - Add T32–T35 to `tests/e2e/wave_12_e2e_test.go`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should the probe retry 429 and 5xx like a normal read? | No. One call per read node (fewest calls made with the user's credentials). A 429 or 5xx is `error`, and the probe fails. |
| Q02 | How long may a probe run? | `LiveProbeTimeout = 120 s`, a constant (06-contracts §4 has no variable for it, like S34's `NodeCheckTimeout`). |
| Q03 | What should the update flow do when `connector_change` touches only write nodes, so nothing can be probed? | Run no probe, log `live read probe not applicable`, and continue. L1 contract tests and the canary still run, and PRD 00-prd.md:614 calls the probe optional. `forge probe` and `deploy --probe` still fail with `no_read_nodes` (exit 6), because there the user asked for confirmation. |
| Q04 | S34's goldens (`internal/services/testdata/golden/typescript/**`) are outside S77's Owns, but a new project template file changes them. | S77's builder regenerates them with `go test ./internal/services/ -run Golden -update` in its worktree (no hand edits; no other wave-12 spec touches them). The orchestrator confirms. |
| Q05 | Should a probe take S51's run lock? | No. It makes read calls only and writes no deploy file, so it may run beside a scheduled run. |
| Q06 | Which `connectors.json` does the update-flow probe use? | The live project's. The candidate workspace has none (S63 copy list), and live runs use the live one. |
| Q07 | How can an auth failure reported as an MCP `tool_error` (no HTTP status) be told apart? | It cannot be today. It is reported as `error` with S27's code, which still fails the probe (fail closed). |
| Q08 | Should `deploy --probe` run S51's cheap guards (already deployed, autonomy) before the probe? | No. The decorator cannot reach S51's guards without editing S51 files. The probe runs first; it is read-only, so a probe before an exit 4 is harmless. |

## 10. Verification
```bash
go build ./... && go vet ./...
make test-runtime    # runs internal/assets/typescript/**/*.test.ts with node --test (effect_gate_probe, probe)
go test ./internal/requests/ -run ProbeRequest
go test ./internal/repositories/ -run LiveProbe
go test ./internal/services/ -run 'LiveProbe|ProbeLive|ProbeWorkspace|DecodeLiveProbe|ProbeChecked|DeployWithProbe|UpdateRunsLiveProbe|UpdateSkipsLiveProbe|UpdateWithoutProbe|UpdateWithoutLiveProbeService|NewUpdateService|CompiledProjectProbe'
go test ./internal/services/ -run Golden -update && go test ./internal/services/ -run Golden   # Q04
go test ./internal/mappers/ -run LiveProbe
go test ./internal/cli/ -run 'ProbeCommand|DeployCommand'
make verify
```

## 11. Research notes
- 401 → `auth_failed`, 403 → `scope_missing` from RFC 6750 §3.1 (adopted; `.work/S77/research.md` #1).
- MCP `readOnlyHint` is not used as a gate, because annotations are untrusted (rejected; #2).
- Workspace probes rely on Node's parent `node_modules` lookup and fail closed with `sdk_missing` (adopted; #3).
