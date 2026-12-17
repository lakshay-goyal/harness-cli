// probe.ts is the live read probe (spec S77 §4.2, REQ-C18). It makes the real read calls of a compiled workflow with
// the user's credentials, to confirm auth and scopes before deploy, and never writes:
//   - only action nodes with effects "read" run; a trigger only seeds its five time fields;
//   - every other connector call goes to a probe-mode EffectGate, which refuses it;
//   - outputs stay in memory, so the one JSON report holds names and outcomes only, never values;
//   - the probe writes no file at all.
// src/probe.ts (rendered into every compiled project) is a few lines of glue that call runProbeMain.

import { EffectGate, EffectGateError } from "./effect_gate.ts";
import type { ConnectorCallOptions, ConnectorClient } from "./connector_client.ts";
import { isBlankText, nodeIdPattern, runIdPattern } from "./ledger.ts";
import { buildTriggerOutput } from "./trigger_window.ts";
import type { TriggerSchedule } from "./trigger_window.ts";

// probeReportSchemaVersion is the format of the one report line runProbeMain prints.
export const probeReportSchemaVersion = 1;

// ProbeNodeStatus is the outcome of one read node.
export type ProbeNodeStatus = "ok" | "auth_failed" | "scope_missing" | "error" | "skipped" | "write_refused";

// ProbeStatus is the outcome of the whole probe. Only "passed" is a pass (D05).
export type ProbeStatus = "passed" | "failed" | "incomplete" | "no_read_nodes";

// ProbeInputBinding names the earlier node (and optionally one field of its output) an input comes from.
export interface ProbeInputBinding {
  node: string;
  field?: string;
}

// ProbeNodeDefinition is the part of S34's NodeDefinition the probe reads.
export interface ProbeNodeDefinition {
  id: string;
  kind: string;
  effects: string;
  connector?: string;
  operation?: string;
  inputs: Record<string, ProbeInputBinding>;
}

// ProbeWorkflow is the part of S34's WorkflowModule the probe reads.
export interface ProbeWorkflow {
  specHash: string;
  version: string;
  trigger?: TriggerSchedule;
  order: string[];
  nodes: Record<string, { definition: ProbeNodeDefinition }>;
}

// ProbeNodeResult is one line of the report: names and outcome, never inputs or outputs.
export interface ProbeNodeResult {
  node_id: string;
  connector: string;
  operation: string;
  status: ProbeNodeStatus;
  error_code?: string;
  http_status?: number;
  latency_ms: number;
}

// ProbeReport is the one JSON line runProbeMain prints on stdout.
export interface ProbeReport {
  schema_version: 1;
  run_id: string;
  spec_hash: string;
  version: string;
  status: ProbeStatus;
  nodes: ProbeNodeResult[];
}

// ProbeUsageReason says why the probe's arguments or node list were refused.
export type ProbeUsageReason = "missing_run_id" | "invalid_run_id" | "unknown_flag" | "missing_value"
  | "relative_directory" | "unknown_node" | "duplicate_node" | "not_a_read_node" | "gate_not_probe";

// ProbeUsageError is thrown for bad arguments or a bad node list; runProbeMain turns it into exit 2.
export class ProbeUsageError extends Error {
  readonly code = "probe_usage";
  readonly reason: ProbeUsageReason;

  constructor(reason: ProbeUsageReason, message: string) {
    super(message);
    this.name = "ProbeUsageError";
    this.reason = reason;
  }
}

// ProbeArguments are the parsed command-line arguments of src/probe.ts.
export interface ProbeArguments {
  runId: string;
  connectorsFrom: string | undefined;
  nodeIds: string[];
}

// ConnectorSource opens one connector client by name (S34's loadLiveConnectors satisfies it).
export interface ConnectorSource {
  get(name: string): Promise<ConnectorClient>;
}

// ProbeConnectorRegistry is the probe's connector source; closeAll returns the names that failed to close.
export interface ProbeConnectorRegistry extends ConnectorSource {
  closeAll(): Promise<string[]>;
}

// ReadProbeOptions is everything runReadProbe needs besides the workflow.
export interface ReadProbeOptions {
  runId: string;
  targets: ProbeNodeDefinition[];
  registry: ProbeConnectorRegistry;
  now(): Date;
  resolveInputs(definition: ProbeNodeDefinition, outputs: Map<string, unknown>): Record<string, unknown>;
  callMapped(operation: () => Promise<unknown>): Promise<unknown>;
}

// ProbeMainDependencies are the outside pieces runProbeMain uses; src/probe.ts passes the real ones.
export interface ProbeMainDependencies {
  projectDirectory: string;
  loadConnectors(projectDirectory: string, version: string): ConnectorSource;
  resolveInputs(definition: ProbeNodeDefinition, outputs: Map<string, unknown>): Record<string, unknown>;
  callMapped(operation: () => Promise<unknown>): Promise<unknown>;
  now(): Date;
  writeOutput(line: string): void;
  writeError(line: string): void;
}

// Exit codes of src/probe.ts.
const exitPassed = 0;
const exitNotPassed = 1;
const exitUsage = 2;

// stderrPrefix starts every line runProbeMain writes on stderr; Go only ever reads lines with this prefix (S77 R16).
const stderrPrefix = "forge probe: ";

// safeCodePattern is an error code the report may repeat; anything else becomes uncaughtErrorCode.
const safeCodePattern = /^[a-z][a-z0-9_]{0,63}$/;
const uncaughtErrorCode = "uncaught_error";

// safeErrorNamePattern is an error name stderr may repeat; anything else is reported as "Error".
const safeErrorNamePattern = /^[A-Za-z][A-Za-z0-9_]{0,63}$/;

// absoluteDirectoryPattern accepts an absolute POSIX folder; Forge deploys with cron and launchd only.
const absoluteDirectoryPattern = /^\//;

// The HTTP statuses the probe tells apart (D04), and the range of a real HTTP status.
const httpUnauthorized = 401;
const httpForbidden = 403;
const lowestHttpStatus = 100;
const highestHttpStatus = 599;

// The flags src/probe.ts accepts.
const runIdFlag = "--run-id";
const connectorsFromFlag = "--connectors-from";
const nodeFlag = "--node";

// parseProbeArguments reads --run-id (required), --connectors-from (absolute) and repeated --node flags (R11).
export function parseProbeArguments(argv: string[]): ProbeArguments {
  let runId: string | undefined = undefined;
  let connectorsFrom: string | undefined = undefined;
  const nodeIds: string[] = [];
  for (let index = 0; index < argv.length; index += 2) {
    const flag = argv[index];
    const value = requireFlagValue(argv, index);
    if (flag === runIdFlag) {
      runId = requireFirstUse(runId, flag, value);
    } else if (flag === connectorsFromFlag) {
      connectorsFrom = requireFirstUse(connectorsFrom, flag, value);
    } else {
      nodeIds.push(value);
    }
  }
  return { runId: requireRunIdArgument(runId), connectorsFrom: requireAbsoluteDirectory(connectorsFrom), nodeIds };
}

// requireFlagValue checks that argv[index] is a known flag with a value after it, and returns that value.
function requireFlagValue(argv: string[], index: number): string {
  const flag = argv[index];
  if (flag !== runIdFlag && flag !== connectorsFromFlag && flag !== nodeFlag) {
    throw new ProbeUsageError("unknown_flag", `unknown argument ${JSON.stringify(flag)}; use --run-id, --connectors-from or --node`);
  }
  const value = argv[index + 1];
  if (value === undefined || value.startsWith("--")) {
    throw new ProbeUsageError("missing_value", `flag ${flag} needs a value`);
  }
  return value;
}

// requireFirstUse returns the value of a flag that may be given only once.
// A repeat is reported as "unknown_flag" because ProbeUsageReason (spec S77 §4.2) has no "duplicate_flag";
// the message says the flag was given more than once, and the exit code (2) is the same.
function requireFirstUse(previous: string | undefined, flag: string, value: string): string {
  if (previous !== undefined) {
    throw new ProbeUsageError("unknown_flag", `flag ${flag} is given more than once`);
  }
  return value;
}

// requireRunIdArgument checks that a run id was given and looks like run-<UTC>-<6 hex>.
function requireRunIdArgument(runId: string | undefined): string {
  if (runId === undefined) {
    throw new ProbeUsageError("missing_run_id", "flag --run-id is required");
  }
  if (!runIdPattern.test(runId)) {
    throw new ProbeUsageError("invalid_run_id", "flag --run-id must look like run-<yyyymmdd>T<hhmmss>-<6 hex>");
  }
  return runId;
}

// requireAbsoluteDirectory checks that --connectors-from, when given, is an absolute folder.
function requireAbsoluteDirectory(directory: string | undefined): string | undefined {
  if (directory === undefined) {
    return undefined;
  }
  if (!absoluteDirectoryPattern.test(directory)) {
    throw new ProbeUsageError("relative_directory", "flag --connectors-from must be an absolute folder");
  }
  return directory;
}

// isReadTarget reports whether a node is an action with effects "read" and a connector and operation (D01).
function isReadTarget(definition: ProbeNodeDefinition): boolean {
  return definition.kind === "action" && definition.effects === "read"
    && !isBlankText(definition.connector) && !isBlankText(definition.operation);
}

// selectProbeTargets returns the read targets in workflow order: all of them, or only the requested ones (R04).
export function selectProbeTargets(workflow: ProbeWorkflow, nodeIds: string[]): ProbeNodeDefinition[] {
  requireRequestedNodes(workflow, nodeIds);
  const targets: ProbeNodeDefinition[] = [];
  for (const nodeId of workflow.order) {
    const definition = workflow.nodes[nodeId].definition;
    if (!isReadTarget(definition)) {
      continue;
    }
    if (nodeIds.length > 0 && !nodeIds.includes(nodeId)) {
      continue;
    }
    targets.push(definition);
  }
  return targets;
}

// requireRequestedNodes checks every requested id: listed once, in the workflow, and a read target.
function requireRequestedNodes(workflow: ProbeWorkflow, nodeIds: string[]): void {
  const seen = new Set<string>();
  for (const nodeId of nodeIds) {
    if (seen.has(nodeId)) {
      throw new ProbeUsageError("duplicate_node", `node ${JSON.stringify(nodeId)} is listed more than once`);
    }
    seen.add(nodeId);
    if (!nodeIdPattern.test(nodeId) || !Object.hasOwn(workflow.nodes, nodeId)) {
      throw new ProbeUsageError("unknown_node", `no node ${JSON.stringify(nodeId)} in this workflow`);
    }
    if (!isReadTarget(workflow.nodes[nodeId].definition)) {
      throw new ProbeUsageError("not_a_read_node", `node ${nodeId} is not a read node; the live read probe runs read nodes only`);
    }
  }
}

// createProbeConnectorRegistry wraps a connector source so that only the targets' own reads reach it (R05, D03).
// A call is a read of a target when its (connector, operation) pair belongs to a target and it has no
// idempotency key (writes carry one). Every other call goes to the probe gate, which refuses it.
export function createProbeConnectorRegistry(inner: ConnectorSource, targets: ProbeNodeDefinition[],
  effectGate: EffectGate, runId: string): ProbeConnectorRegistry {
  if (effectGate.mode !== "probe") {
    throw new ProbeUsageError("gate_not_probe", "the live read probe needs an effect gate in probe mode");
  }
  const allowedPairs = new Set<string>();
  for (const target of targets) {
    allowedPairs.add(connectorOperationKey(target.connector ?? "", target.operation ?? ""));
  }
  const openedClients = new Map<string, ConnectorClient>();
  return {
    get: async (name: string): Promise<ConnectorClient> => {
      const innerClient = openedClients.get(name) ?? (await inner.get(name));
      openedClients.set(name, innerClient);
      return guardedClient(innerClient, name, allowedPairs, effectGate, runId);
    },
    closeAll: async (): Promise<string[]> => closeEveryClient(openedClients),
  };
}

// connectorOperationKey is the set key of one (connector, operation) pair.
function connectorOperationKey(connector: string, operation: string): string {
  return JSON.stringify([connector, operation]);
}

// guardedClient forwards a target's read to the inner client and sends every other call to the probe gate.
function guardedClient(innerClient: ConnectorClient, name: string, allowedPairs: Set<string>,
  effectGate: EffectGate, runId: string): ConnectorClient {
  return {
    name,
    call: async (operation: string, input: unknown, options?: ConnectorCallOptions): Promise<unknown> => {
      const isAllowedRead = allowedPairs.has(connectorOperationKey(name, operation)) && options?.idempotencyKey === undefined;
      if (isAllowedRead) {
        return innerClient.call(operation, input, options);
      }
      return effectGate.perform({
        run_id: runId, node_id: "probe", connector: name, operation, effects: "write", payload: input,
        idempotency_key: options?.idempotencyKey ?? "probe",
      });
    },
    // The registry closes the inner client once in closeAll, so closing one handle does nothing.
    close: async (): Promise<void> => {},
  };
}

// closeEveryClient closes each opened client once and returns the names whose close failed (no error text).
async function closeEveryClient(openedClients: Map<string, ConnectorClient>): Promise<string[]> {
  const failedNames: string[] = [];
  for (const [name, client] of openedClients) {
    try {
      await client.close();
    } catch {
      failedNames.push(name);
    }
  }
  openedClients.clear();
  return failedNames;
}

// classifyProbeError turns a thrown value into a node outcome (R07). It reads only code and status, never the message.
export function classifyProbeError(error: unknown): { status: ProbeNodeStatus; error_code: string; http_status?: number } {
  const errorCode = safeErrorCode(readField(error, "code"));
  if (error instanceof EffectGateError) {
    return { status: "write_refused", error_code: errorCode };
  }
  const httpStatus = realHttpStatus(readField(error, "status"));
  const classified: { status: ProbeNodeStatus; error_code: string; http_status?: number } = {
    status: nodeStatusFor(httpStatus, errorCode),
    error_code: errorCode,
  };
  if (httpStatus !== undefined) {
    classified.http_status = httpStatus;
  }
  return classified;
}

// readField returns one field of an object (or error), or undefined for anything that is not an object.
function readField(value: unknown, field: string): unknown {
  if (typeof value !== "object" || value === null) {
    return undefined;
  }
  return (value as Record<string, unknown>)[field];
}

// safeErrorCode returns the code when it is a short snake_case word, else uncaught_error.
function safeErrorCode(code: unknown): string {
  if (typeof code === "string" && safeCodePattern.test(code)) {
    return code;
  }
  return uncaughtErrorCode;
}

// realHttpStatus returns the status when it is a whole number from 100 to 599, else undefined.
function realHttpStatus(status: unknown): number | undefined {
  if (typeof status === "number" && Number.isInteger(status) && status >= lowestHttpStatus && status <= highestHttpStatus) {
    return status;
  }
  return undefined;
}

// nodeStatusFor picks the node status: 401 auth, 403 scope (D04), missing_input skipped, anything else error.
function nodeStatusFor(httpStatus: number | undefined, errorCode: string): ProbeNodeStatus {
  if (httpStatus === httpUnauthorized) {
    return "auth_failed";
  }
  if (httpStatus === httpForbidden) {
    return "scope_missing";
  }
  if (errorCode === "missing_input") {
    return "skipped";
  }
  return "error";
}

// overallProbeStatus sums up the nodes (R08): nothing probed, or anything unknown, is never a pass (D05).
export function overallProbeStatus(nodes: ProbeNodeResult[]): ProbeStatus {
  if (nodes.length === 0) {
    return "no_read_nodes";
  }
  let anySkipped = false;
  for (const node of nodes) {
    if (node.status === "skipped") {
      anySkipped = true;
    } else if (node.status !== "ok") {
      return "failed";
    }
  }
  return anySkipped ? "incomplete" : "passed";
}

// runReadProbe seeds the triggers, calls each read target once, and returns the report (R06–R09).
export async function runReadProbe(workflow: ProbeWorkflow, options: ReadProbeOptions): Promise<ProbeReport> {
  // 1. Outputs live in memory only, so a later read can use an earlier read's output as input.
  const outputs = new Map<string, unknown>();
  // 2. Every trigger "fires" now; no other node kind runs.
  seedTriggerOutputs(workflow, outputs, options);
  // 3. Each read target is called exactly once, with no retry.
  const nodes: ProbeNodeResult[] = [];
  for (const target of options.targets) {
    nodes.push(await probeOneNode(target, outputs, options));
  }
  // 4. The report holds names and outcomes only.
  return {
    schema_version: probeReportSchemaVersion,
    run_id: options.runId,
    spec_hash: workflow.specHash,
    version: workflow.version,
    status: overallProbeStatus(nodes),
    nodes,
  };
}

// seedTriggerOutputs gives every trigger node the output it would have if it fired now. The probe reads no saved
// runs, so the window is the one of a first run.
function seedTriggerOutputs(workflow: ProbeWorkflow, outputs: Map<string, unknown>, options: ReadProbeOptions): void {
  const triggerOutput = buildTriggerOutput({ trigger: workflow.trigger ?? {}, firedAt: options.now(), runId: options.runId });
  for (const nodeId of workflow.order) {
    if (workflow.nodes[nodeId].definition.kind === "trigger") {
      outputs.set(nodeId, triggerOutput);
    }
  }
}

// probeOneNode resolves the target's inputs and makes its one read call; any throw becomes a classified outcome.
async function probeOneNode(target: ProbeNodeDefinition, outputs: Map<string, unknown>, options: ReadProbeOptions): Promise<ProbeNodeResult> {
  const connector = target.connector ?? "";
  const operation = target.operation ?? "";
  const startedAt = options.now();
  try {
    const inputs = options.resolveInputs(target, outputs);
    const client = await options.registry.get(connector);
    const output = await options.callMapped(() => client.call(operation, inputs));
    outputs.set(target.id, output);
    return { node_id: target.id, connector, operation, status: "ok", latency_ms: elapsedMilliseconds(startedAt, options.now()) };
  } catch (error) {
    const classified = classifyProbeError(error);
    return { node_id: target.id, connector, operation, ...classified, latency_ms: elapsedMilliseconds(startedAt, options.now()) };
  }
}

// elapsedMilliseconds returns the whole milliseconds between two times, never below 0 (a clock may go backwards).
function elapsedMilliseconds(startedAt: Date, finishedAt: Date): number {
  const elapsed = Math.round(finishedAt.getTime() - startedAt.getTime());
  if (!Number.isFinite(elapsed) || elapsed < 0) {
    return 0;
  }
  return elapsed;
}

// runProbeMain is src/probe.ts: parse, probe, close, print one report line, and return the exit code (R10, R11).
export async function runProbeMain(argv: string[], workflow: ProbeWorkflow, dependencies: ProbeMainDependencies): Promise<number> {
  try {
    return await probeAndPrint(argv, workflow, dependencies);
  } catch (error) {
    if (error instanceof ProbeUsageError) {
      dependencies.writeError(`${stderrPrefix}${error.message}`);
      return exitUsage;
    }
    // The message may hold connector text, so only the error's name is written.
    dependencies.writeError(`${stderrPrefix}unexpected ${safeErrorName(error)}`);
    return exitNotPassed;
  }
}

// probeAndPrint does the work of runProbeMain; every throw is turned into an exit code by its caller.
async function probeAndPrint(argv: string[], workflow: ProbeWorkflow, dependencies: ProbeMainDependencies): Promise<number> {
  // 1. Check the arguments and the requested nodes before any connector starts.
  const probeArguments = parseProbeArguments(argv);
  const targets = selectProbeTargets(workflow, probeArguments.nodeIds);
  // 2. Start connectors the way live runs do, behind a probe gate that refuses every write.
  const effectGate = new EffectGate({ mode: "probe", now: () => dependencies.now() });
  const connectors = dependencies.loadConnectors(probeArguments.connectorsFrom ?? dependencies.projectDirectory, workflow.version);
  const registry = createProbeConnectorRegistry(connectors, targets, effectGate, probeArguments.runId);
  // 3. Probe, and always close every client that was opened.
  let report: ProbeReport;
  try {
    report = await runReadProbe(workflow, {
      runId: probeArguments.runId, targets, registry,
      now: () => dependencies.now(),
      resolveInputs: (definition, outputs) => dependencies.resolveInputs(definition, outputs),
      callMapped: (operation) => dependencies.callMapped(operation),
    });
  } finally {
    await reportCloseFailures(registry, dependencies);
  }
  // 4. Print the report as one line; only "passed" exits 0.
  dependencies.writeOutput(JSON.stringify(report));
  return report.status === "passed" ? exitPassed : exitNotPassed;
}

// reportCloseFailures closes every client and writes one stderr line per connector that failed to close.
async function reportCloseFailures(registry: ProbeConnectorRegistry, dependencies: ProbeMainDependencies): Promise<void> {
  const failedNames = await registry.closeAll();
  for (const name of failedNames) {
    dependencies.writeError(`${stderrPrefix}could not close connector ${name}`);
  }
}

// safeErrorName returns the error's name when it is a plain identifier, else "Error".
function safeErrorName(error: unknown): string {
  const name = readField(error, "name");
  if (typeof name === "string" && safeErrorNamePattern.test(name)) {
    return name;
  }
  return "Error";
}
