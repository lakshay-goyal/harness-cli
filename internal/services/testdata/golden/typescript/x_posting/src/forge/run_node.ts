// run_node.ts is the node wrapper of a generated workflow (spec S34 §4.6, R27–R29).
// Every node.ts calls one run…Node function with its definition. Reads go through withRetry around the
// connector; writes go withRetry → IdempotencyStore.performOnce → EffectGate.perform → connector, so a
// write is never sent twice.

import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { join } from "node:path";

import { approvalFilePath, checkApproval, requestApproval } from "../runtime/approvals.ts";
import { appendJsonLine, canonicalJson, isJsonObject, readJsonLines, runtimeSchemaVersion } from "../runtime/ledger.ts";
import type { LlmRequest } from "../runtime/llm_client.ts";
import { seedFromText, withRetry } from "../runtime/retry.ts";
import type { RetryPolicy } from "../runtime/retry.ts";
import { schemas } from "../schemas.ts";
import { callMapped } from "./connector_errors.ts";
import type { InputBinding, KeyPart, NodeContext, NodeDefinition } from "./node_context.ts";
import { WorkflowError } from "./workflow_errors.ts";

// NodeBody is the code the LLM writes into body.ts (agent, transform, check and branch nodes).
export type NodeBody = (inputs: Record<string, unknown>, context: NodeContext) => Promise<unknown>;

// BuildPrompt turns the prompt file and the node's inputs into the text sent to the model (llm nodes).
export type BuildPrompt = (promptText: string, inputs: Record<string, unknown>) => string;

// llmMaxTokens is the answer size every llm node asks for.
const llmMaxTokens = 4096;

// modelTierPrefix marks a model chosen by tier ("tier:fast"); the runtime's default model answers those.
const modelTierPrefix = "tier:";

// maxMapItems is the most items a map node passes on (v1 passes the whole list, no per-item fan-out).
const maxMapItems = 1000;

// routePrefix and routeSuffix wrap the node a failed check routes to: route(<id>).
const routePrefix = "route(";
const routeSuffix = ")";

// retryPolicyFor returns the node's retry policy with its seed: seedFromText(seedBase + ":" + node id).
export function retryPolicyFor(definition: NodeDefinition, seedBase: string): RetryPolicy {
  return { ...definition.retry, seed: seedFromText(`${seedBase}:${definition.id}`) };
}

// resolveInputs reads every input of a node from the outputs of earlier nodes (missing_input when one is absent).
export function resolveInputs(definition: NodeDefinition, outputs: Map<string, unknown>): Record<string, unknown> {
  const inputs: Record<string, unknown> = {};
  for (const [inputName, binding] of Object.entries(definition.inputs)) {
    inputs[inputName] = readBinding(definition.id, binding, outputs);
  }
  return inputs;
}

// readBinding returns an earlier node's output, or one field of it.
function readBinding(nodeId: string, binding: InputBinding, outputs: Map<string, unknown>): unknown {
  if (!outputs.has(binding.node)) {
    throw new WorkflowError("missing_input", nodeId, `node ${nodeId} needs the output of ${binding.node}, which has none`);
  }
  const output = outputs.get(binding.node);
  if (binding.field === undefined) {
    return output;
  }
  if (!isJsonObject(output) || !(binding.field in output)) {
    throw new WorkflowError("missing_input", nodeId, `node ${nodeId} needs field ${binding.field} of ${binding.node}, which has none`);
  }
  return output[binding.field];
}

// idempotencyKeyFor returns the bare lowercase hex SHA-256 of the canonical JSON list of the key part values.
export function idempotencyKeyFor(definition: NodeDefinition, context: NodeContext): string {
  const values: unknown[] = [];
  for (const part of definition.idempotency_key ?? []) {
    values.push(keyPartValue(definition.id, part, context));
  }
  return createHash("sha256").update(canonicalJson(values), "utf8").digest("hex");
}

// keyPartValue returns the run id for a run_id part, else the bound output.
function keyPartValue(nodeId: string, part: KeyPart, context: NodeContext): unknown {
  if ("run_id" in part) {
    return context.runId;
  }
  return readBinding(nodeId, part, context.outputs);
}

// callConnector reads through the node's connector, retrying with the node's policy (R27).
export async function callConnector(definition: NodeDefinition, context: NodeContext, input: unknown): Promise<unknown> {
  const connector = await context.connectors.get(requireConnector(definition));
  const operation = definition.operation ?? "";
  const call = (): Promise<unknown> => callMapped(() => connector.call(operation, input));
  return withRetry(call, retryPolicyFor(definition, context.seedBase), context.clock);
}

// performWrite sends one write at most once and returns the connector's (or the simulation's) result (R28).
export async function performWrite(definition: NodeDefinition, context: NodeContext, payload: unknown): Promise<unknown> {
  const key = idempotencyKeyFor(definition, context);
  const connector = requireConnector(definition);
  const request = { run_id: context.runId, node_id: definition.id, key, replay: definition.replay };
  const effect = async (): Promise<unknown> => {
    const effectResult = await context.effectGate.perform({
      run_id: context.runId,
      node_id: definition.id,
      connector,
      operation: definition.operation ?? "",
      effects: definition.effects,
      payload,
      idempotency_key: key,
    });
    return effectResult.result;
  };
  // The connector error is mapped inside the effect, so performOnce sees a 4xx status and releases the key.
  const writeOnce = async (): Promise<unknown> => (await context.idempotencyStore.performOnce(request, () => callMapped(effect))).outcome;
  return withRetry(writeOnce, retryPolicyFor(definition, context.seedBase), context.clock);
}

// requireConnector returns the node's connector name; a node without one cannot call out.
function requireConnector(definition: NodeDefinition): string {
  if (definition.connector === undefined) {
    throw new WorkflowError("connector_not_configured", definition.id, `node ${definition.id} names no connector`);
  }
  return definition.connector;
}

// runActionNode writes through performWrite, reads through callConnector, and passes inputs on without a connector.
export async function runActionNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>): Promise<unknown> {
  if (definition.effects === "write" || definition.effects === "external_write") {
    return performWrite(definition, context, inputs);
  }
  if (definition.connector === undefined) {
    return inputs;
  }
  return callConnector(definition, context, inputs);
}

// runTriggerNode records when the run fired.
export async function runTriggerNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>): Promise<unknown> {
  return { fired_at: context.clock.now().toISOString() };
}

// runLlmNode reads prompts/<id>.md, builds the prompt with body.ts and asks the model, retrying with the node's policy.
export async function runLlmNode(
  definition: NodeDefinition,
  context: NodeContext,
  inputs: Record<string, unknown>,
  buildPrompt: BuildPrompt,
): Promise<unknown> {
  const promptFile = definition.prompt_file ?? `prompts/${definition.id}.md`;
  const promptText = readFileSync(join(context.projectDirectory, promptFile), "utf8");
  const request: LlmRequest = { prompt: buildPrompt(promptText, inputs), maxTokens: llmMaxTokens };
  if (definition.model !== undefined && !definition.model.startsWith(modelTierPrefix)) {
    request.model = definition.model;
  }
  if (definition.output_schema !== undefined) {
    request.outputSchema = schemas[definition.output_schema];
  }
  const response = await withRetry(() => context.llm.complete(request), retryPolicyFor(definition, context.seedBase), context.clock);
  return response.json === undefined ? response.text : response.json;
}

// runAgentNode runs the agent body the LLM wrote.
export async function runAgentNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>, body: NodeBody): Promise<unknown> {
  return body(inputs, context);
}

// runTransformNode runs the transform body the LLM wrote.
export async function runTransformNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>, body: NodeBody): Promise<unknown> {
  return body(inputs, context);
}

// runCheckNode runs the check body. A failed check throws check_failed, unless on_fail routes it to another node.
export async function runCheckNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>, body: NodeBody): Promise<unknown> {
  const result = await body(inputs, context);
  if (!isCheckResult(result)) {
    throw new WorkflowError("bad_check_result", definition.id, `check ${definition.id} must return { passed: boolean, failures: string[] }`);
  }
  if (!result.passed && checkRouteTarget(definition) === undefined) {
    throw new WorkflowError("check_failed", definition.id, `check ${definition.id} failed: ${result.failures.join("; ")}`);
  }
  return result;
}

// isCheckResult reports whether a value is { passed: boolean, failures: string[] }.
function isCheckResult(value: unknown): value is { passed: boolean; failures: string[] } {
  if (!isJsonObject(value) || typeof value.passed !== "boolean" || !Array.isArray(value.failures)) {
    return false;
  }
  return value.failures.every((failure) => typeof failure === "string");
}

// checkRouteTarget returns <id> of on_fail "route(<id>)", or undefined for blank and stop.
export function checkRouteTarget(definition: NodeDefinition): string | undefined {
  const onFail = definition.on_fail ?? "";
  if (!onFail.startsWith(routePrefix) || !onFail.endsWith(routeSuffix)) {
    return undefined;
  }
  return onFail.slice(routePrefix.length, onFail.length - routeSuffix.length);
}

// runBranchNode runs the branch body, which must return { take: string[] }; run_workflow.ts checks the names.
export async function runBranchNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>, body: NodeBody): Promise<unknown> {
  const result = await body(inputs, context);
  if (!isJsonObject(result) || !Array.isArray(result.take) || !result.take.every((name) => typeof name === "string")) {
    throw new WorkflowError("bad_branch_result", definition.id, `branch ${definition.id} must return { take: string[] }`);
  }
  return result;
}

// runMapNode passes the list in input items on as { items } (at most 1000 items).
export async function runMapNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>): Promise<unknown> {
  const items = inputs.items;
  if (!Array.isArray(items) || items.length > maxMapItems) {
    throw new WorkflowError("fan_out_too_large", definition.id, `map ${definition.id} needs an items list of at most ${maxMapItems} entries`);
  }
  return { items };
}

// runWaitNode waits timeout_ms on the run's clock and passes its inputs on.
export async function runWaitNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>): Promise<unknown> {
  if (definition.timeout_ms !== undefined) {
    await context.clock.sleep(definition.timeout_ms);
  }
  return inputs;
}

// runHumanNode lets the node go on only after a person approved it: in a simulation through decideApproval,
// otherwise through the approvals file (a first visit asks, and the run waits).
export async function runHumanNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>): Promise<unknown> {
  const summary = `approve what node ${definition.id} passes on`;
  if (context.decideApproval !== undefined) {
    const decision = await context.decideApproval({ nodeId: definition.id, summary });
    return approvedInputsOrThrow(definition, decision, inputs);
  }
  const now = (): Date => context.clock.now();
  const path = approvalFilePath(context.stateDirectory, context.runId);
  const entry = checkApproval(path, definition.id, now);
  if (entry === undefined) {
    const human = definition.human ?? { channel: "", timeout_ms: 0 };
    requestApproval(path, { run_id: context.runId, node_id: definition.id, channel: human.channel, summary, payload: inputs, timeoutMilliseconds: human.timeout_ms }, now);
    throw new WorkflowError("awaiting_approval", definition.id, `node ${definition.id} is waiting for approval`);
  }
  if (entry.status === "pending") {
    throw new WorkflowError("awaiting_approval", definition.id, `node ${definition.id} is waiting for approval`);
  }
  return approvedInputsOrThrow(definition, entry.status, inputs);
}

// approvedInputsOrThrow returns the inputs when the decision is approved, else throws approval_rejected.
function approvedInputsOrThrow(definition: NodeDefinition, decision: string, inputs: Record<string, unknown>): Record<string, unknown> {
  if (decision === "approved") {
    return inputs;
  }
  throw new WorkflowError("approval_rejected", definition.id, `node ${definition.id} was not approved (${decision})`);
}

// runStoreNode remembers a key in <state>/store/<id>.jsonl and says whether it was seen before.
export async function runStoreNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>): Promise<unknown> {
  const key = idempotencyKeyFor(definition, context);
  const path = join(context.stateDirectory, "store", `${definition.id}.jsonl`);
  const seen = readJsonLines(path).some((record) => (record as Record<string, unknown>).key === key);
  if (!seen) {
    appendJsonLine(path, { schema_version: runtimeSchemaVersion, key, at: context.clock.now().toISOString() });
  }
  return { key, seen };
}
