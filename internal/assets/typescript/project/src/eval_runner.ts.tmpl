// src/eval_runner.ts — runs one node of this workflow on one eval case (spec S40 §4.4, R31).
// forge verify writes a case file, runs `node src/main.ts --eval-node <id> --case <file>` and reads the last
// line this module prints. The run is always in simulate mode: no write ever reaches the outside world, and the
// live .forge/ state (for example .forge/idempotency.jsonl) is never touched.
import { existsSync, readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { SystemClock } from "./runtime/clock.ts";
import { createFixtureConnectorClient } from "./runtime/connector_client.ts";
import type { ConnectorClient, ConnectorFixtureFile } from "./runtime/connector_client.ts";
import { EffectGate } from "./runtime/effect_gate.ts";
import type { EffectRequest } from "./runtime/effect_gate.ts";
import { runForgeCall } from "./runtime/forge_calls.ts";
import { IdempotencyStore } from "./runtime/idempotency_store.ts";
import { isJsonObject, newRunId } from "./runtime/ledger.ts";
import { createAnthropicLlmClient, createFixtureLlmClient } from "./runtime/llm_client.ts";
import type { LlmClient, LlmRequest, LlmResponse } from "./runtime/llm_client.ts";
import { buildSimulatedResult, loadOutputSchemas } from "./runtime/sim/simulated_result.ts";
import type { OutputSchemas } from "./runtime/sim/simulation_types.ts";
import { createNodeContext } from "./forge/node_context.ts";
import type { ConnectorRegistry, NodeContextOptions, NodeDefinition } from "./forge/node_context.ts";
import type { WorkflowModule } from "./forge/run_workflow.ts";
import { WorkflowError } from "./forge/workflow_errors.ts";

// EvalStatus says how one eval run ended: the node answered, the node failed, or the run could not happen.
export type EvalStatus = "ok" | "node_error" | "error_infra";

// EvalNodeOutput is the one line printed on stdout. Readers ignore keys they do not know.
export interface EvalNodeOutput {
  schema_version: 1;
  node_id: string;
  case_id: string;
  status: EvalStatus;
  output?: unknown;
  error?: string;
  infra_error?: string;
}

// INFRA_ERROR_NAMES are the runtime errors that mean "the run could not happen", not "the node is wrong".
export const INFRA_ERROR_NAMES: readonly string[] = ["LlmRequestError", "LlmConfigurationError", "TimeoutError", "ConnectorError"];

// INFRA_WORKFLOW_ERROR_CODES are the WorkflowError codes that are infrastructure: eval runs have no connectors.
export const INFRA_WORKFLOW_ERROR_CODES: readonly string[] = ["connector_not_configured"];

// EVAL_FIXTURE_ENVIRONMENT_NAME optionally names a JSON array of LlmResponse answers used instead of the live model.
export const EVAL_FIXTURE_ENVIRONMENT_NAME = "FORGE_EVAL_LLM_FIXTURE";

// The flags of the --eval-node mode.
const evalNodeFlag = "--eval-node";
const caseFlag = "--case";

// usageText is printed on stderr when the arguments are wrong.
const usageText = "usage: node src/main.ts --eval-node <node-id> --case <case-file>";

// nodeIdPattern is the shape of a spec node id; anything else could escape the eval state folder.
const nodeIdPattern = /^[a-z][a-z0-9_]*$/;

// Exit codes of runEvalCommand.
const exitPrinted = 0;
const exitUsage = 2;

// defaultStateFolder is FORGE_DIR when it is not set, relative to the project folder.
const defaultStateFolder = ".forge";

// fallbackCaseId names the case in seeds when the case file has no case_id.
const fallbackCaseId = "case";

// connectorFixturePath is S35's recorded connector answers file; an eval run answers connector reads from it.
const connectorFixturePath = join("tests", "fixtures", "connector_responses.json");

// maxCauseDepth bounds how far classifyEvalError follows error causes.
const maxCauseDepth = 5;

// evalProjectDirectory is the folder above src/.
const evalProjectDirectory = dirname(dirname(fileURLToPath(import.meta.url)));

// EvalCaseFile is what Go writes: {"node_id", "case_id", "inputs"}; only inputs is required.
interface EvalCaseFile {
  nodeId: string | undefined;
  caseId: string | undefined;
  inputs: Record<string, unknown>;
}

// classifyEvalError says whether a thrown error is the node's fault or the infrastructure's.
export function classifyEvalError(error: unknown): "node_error" | "error_infra" {
  let current: unknown = error;
  for (let depth = 0; depth < maxCauseDepth && isJsonObject(current); depth += 1) {
    if (INFRA_ERROR_NAMES.includes(String(current.name))) {
      return "error_infra";
    }
    if (current.name === "WorkflowError" && INFRA_WORKFLOW_ERROR_CODES.includes(String(current.code))) {
      return "error_infra";
    }
    current = current.lastError ?? current.cause;
  }
  return "node_error";
}

// parseEvalArguments reads --eval-node <id> --case <file>, in either order, and nothing else.
export function parseEvalArguments(argumentList: string[]): { nodeId: string; casePath: string } | undefined {
  let nodeId: string | undefined = undefined;
  let casePath: string | undefined = undefined;
  for (let index = 0; index < argumentList.length; index += 2) {
    const flag = argumentList[index];
    const value = argumentList[index + 1];
    if (value === undefined || value === "" || value.startsWith("--")) {
      return undefined;
    }
    if (flag === evalNodeFlag && nodeId === undefined) {
      nodeId = value;
    } else if (flag === caseFlag && casePath === undefined) {
      casePath = value;
    } else {
      return undefined;
    }
  }
  if (nodeId === undefined || casePath === undefined || !nodeIdPattern.test(nodeId)) {
    return undefined;
  }
  return { nodeId, casePath };
}

// runEvalCase runs one case: reads the case file, checks node_id, resolves workflow.nodes[nodeId], builds the
// context with createNodeContext(options, nodeId, new Map()) and calls entry.run(context, caseInput).
export async function runEvalCase(nodeId: string, casePath: string, workflow: WorkflowModule, options: NodeContextOptions): Promise<EvalNodeOutput> {
  // 1. Read the case file; a file that cannot be read or has no inputs object is infrastructure.
  let caseFile: EvalCaseFile;
  try {
    caseFile = readEvalCaseFile(casePath);
  } catch (error) {
    return infraOutput(nodeId, "", `cannot read the case file: ${describeEvalError(error)}`);
  }
  const caseId = caseFile.caseId ?? "";
  // 2. The case must be for this node, and the node must exist.
  if (caseFile.nodeId !== undefined && caseFile.nodeId !== nodeId) {
    return infraOutput(nodeId, caseId, `the case file is for node ${caseFile.nodeId}, not ${nodeId}`);
  }
  if (!Object.hasOwn(workflow.nodes, nodeId)) {
    return infraOutput(nodeId, caseId, `node ${nodeId} is not part of this workflow`);
  }
  // 3. Run the node on the case input, with its own seed.
  const caseOptions: NodeContextOptions = { ...options, seedBase: `eval:${caseFile.caseId ?? fallbackCaseId}`, secrets: workflow.secrets ?? [] };
  const earlierOutputs = standInKeyOutputs(workflow.nodes[nodeId].definition, caseOptions.seedBase);
  try {
    const output = await workflow.nodes[nodeId].run(createNodeContext(caseOptions, nodeId, earlierOutputs), caseFile.inputs);
    return { schema_version: 1, node_id: nodeId, case_id: caseId, status: "ok", output: output === undefined ? null : output };
  } catch (error) {
    // 4. Sort the failure: the node's own fault, or the infrastructure's.
    if (classifyEvalError(error) === "error_infra") {
      return infraOutput(nodeId, caseId, describeEvalError(error));
    }
    return { schema_version: 1, node_id: nodeId, case_id: caseId, status: "node_error", error: describeEvalError(error) };
  }
}

// formatEvalNodeOutput is one JSON line, no newline inside.
export function formatEvalNodeOutput(output: EvalNodeOutput): string {
  return JSON.stringify(output);
}

// runEvalCommand is the entry main.ts calls: it parses the flags, builds the options, prints one output line and
// returns 0; it returns 2 with usage on stderr when the arguments are wrong.
export async function runEvalCommand(argumentList: string[], workflow: WorkflowModule): Promise<number> {
  // 1. Check the arguments.
  const parsed = parseEvalArguments(argumentList);
  if (parsed === undefined) {
    process.stderr.write(`${usageText}\n`);
    return exitUsage;
  }
  // 2. Build the simulate-mode options; a broken fixture file is infrastructure.
  let options: NodeContextOptions;
  try {
    options = await buildEvalOptions(parsed.nodeId, workflow);
  } catch (error) {
    printEvalNodeOutput(infraOutput(parsed.nodeId, "", describeEvalError(error)));
    return exitPrinted;
  }
  // 3. Run the case and print its one line.
  printEvalNodeOutput(await runEvalCase(parsed.nodeId, parsed.casePath, workflow, options));
  return exitPrinted;
}

// standInKeyOutputs gives every node an idempotency key part names a stand-in output ("eval:<case>" in the bound
// field), because an eval run runs one node and no earlier node ran. Eval writes only reach the simulate ledger.
export function standInKeyOutputs(definition: NodeDefinition, seedBase: string): Map<string, unknown> {
  const outputs = new Map<string, unknown>();
  for (const part of definition.idempotency_key ?? []) {
    if ("run_id" in part) {
      continue;
    }
    if (part.field === undefined) {
      outputs.set(part.node, seedBase);
      continue;
    }
    const earlier = outputs.get(part.node);
    const fields: Record<string, unknown> = isJsonObject(earlier) ? earlier : {};
    fields[part.field] = seedBase;
    outputs.set(part.node, fields);
  }
  return outputs;
}

// buildEvalOptions builds the context options of an eval run: simulate mode, a state folder of its own under
// <FORGE_DIR>/evals/<node-id>/run/, the recorded connector answers, and the fixture or the live LLM client.
async function buildEvalOptions(nodeId: string, workflow: WorkflowModule): Promise<NodeContextOptions> {
  const clock = new SystemClock();
  const now = (): Date => clock.now();
  const runId = newRunId(now);
  const stateDirectory = resolve(evalProjectDirectory, process.env.FORGE_DIR || defaultStateFolder, "evals", nodeId, "run");
  // A simulated write answers like the writing node's output schema, so the next node can bind its fields (S35).
  const outputSchemas: OutputSchemas = await loadOutputSchemas(evalProjectDirectory);
  const simulateResult = (request: EffectRequest): unknown => buildSimulatedResult(request, outputSchemas, clock.now());
  return {
    runId,
    mode: "simulate",
    clock,
    stateDirectory,
    projectDirectory: evalProjectDirectory,
    version: workflow.version,
    llm: createEvalLlmClient(process.env.FORGE_CREDENTIALS_DIR || resolve(evalProjectDirectory, process.env.FORGE_DIR || defaultStateFolder)),
    connectors: createEvalConnectorRegistry(nodeId),
    effectGate: new EffectGate({ mode: "simulate", now, ledgerPath: join(stateDirectory, "ledger.jsonl"), simulateResult }),
    idempotencyStore: new IdempotencyStore(join(stateDirectory, "idempotency.jsonl"), now),
    seedBase: `eval:${fallbackCaseId}`,
    traceFile: join(stateDirectory, "trace.jsonl"),
  };
}

// createEvalLlmClient answers from the fixture file when FORGE_EVAL_LLM_FIXTURE names one, else from the live
// model, built on first use so a node without an LLM call needs no OpenRouter key (saved in forgeDirectory: Forge
// passes FORGE_CREDENTIALS_DIR, the live forge folder, so an update workspace finds the key too).
function createEvalLlmClient(forgeDirectory: string): LlmClient {
  const fixturePath = process.env[EVAL_FIXTURE_ENVIRONMENT_NAME] ?? "";
  if (fixturePath !== "") {
    const responses: unknown = JSON.parse(readFileSync(fixturePath, "utf8"));
    if (!Array.isArray(responses)) {
      throw new Error(`${EVAL_FIXTURE_ENVIRONMENT_NAME} must name a JSON array of LLM responses`);
    }
    return createFixtureLlmClient(responses as LlmResponse[]);
  }
  let liveClient: LlmClient | undefined = undefined;
  return {
    complete: async (request: LlmRequest): Promise<LlmResponse> => {
      liveClient = liveClient ?? (await createAnthropicLlmClient({ mode: "live", forgeDirectory }));
      const client = liveClient;
      return runForgeCall(() => client.complete(request)); // an edge test keeps step code offline, not the model call
    },
  };
}

// createEvalConnectorRegistry answers every connector from tests/fixtures/connector_responses.json (S27's fixture
// connector, as S35 simulations do). Without that file eval runs have no connector (connector_not_configured).
function createEvalConnectorRegistry(nodeId: string): ConnectorRegistry {
  const fixtureFile = join(evalProjectDirectory, connectorFixturePath);
  let fixtureClient: ConnectorClient | undefined = undefined;
  return {
    get: async (name: string) => {
      if (!existsSync(fixtureFile)) {
        throw new WorkflowError("connector_not_configured", nodeId, `connector ${name} is not available in an eval run`);
      }
      fixtureClient = fixtureClient ?? createFixtureConnectorClient(JSON.parse(readFileSync(fixtureFile, "utf8")) as ConnectorFixtureFile);
      return fixtureClient;
    },
  };
}

// readEvalCaseFile reads the case file; inputs must be an object, node_id and case_id strings when present.
function readEvalCaseFile(casePath: string): EvalCaseFile {
  const parsed: unknown = JSON.parse(readFileSync(casePath, "utf8"));
  if (!isJsonObject(parsed) || !isJsonObject(parsed.inputs)) {
    throw new Error("the case file must be an object with an inputs object");
  }
  if (!isOptionalText(parsed.node_id) || !isOptionalText(parsed.case_id)) {
    throw new Error("node_id and case_id must be strings when present");
  }
  return { nodeId: parsed.node_id, caseId: parsed.case_id, inputs: parsed.inputs };
}

// isOptionalText reports whether a value is a string or absent.
function isOptionalText(value: unknown): value is string | undefined {
  return value === undefined || typeof value === "string";
}

// infraOutput builds an error_infra line.
function infraOutput(nodeId: string, caseId: string, reason: string): EvalNodeOutput {
  return { schema_version: 1, node_id: nodeId, case_id: caseId, status: "error_infra", infra_error: reason };
}

// describeEvalError turns any thrown value into one line of text: "<name>: <message> [<code>]".
function describeEvalError(error: unknown): string {
  if (!(error instanceof Error)) {
    return String(error);
  }
  const code = isJsonObject(error) && typeof error.code === "string" ? ` [${error.code}]` : "";
  return `${error.name}: ${error.message}${code}`;
}

// printEvalNodeOutput writes the output line to stdout.
function printEvalNodeOutput(output: EvalNodeOutput): void {
  process.stdout.write(`${formatEvalNodeOutput(output)}\n`);
}
