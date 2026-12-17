// approval_payload.ts makes an approval cover exactly what is sent. A person sees the human step's own inputs plus
// every input of the external writes right after it that is already known. Before such a write is sent, each value
// must still be the one the person approved.

import { approvalFilePath, approvalPayloadHash, checkApproval } from "../runtime/approvals.ts";
import type { ApprovalEntry } from "../runtime/approvals.ts";
import { canonicalJson, isJsonObject } from "../runtime/ledger.ts";
import { routeTargetOf } from "./failure_route.ts";
import { readBinding } from "./input_bindings.ts";
import type { InputBinding, NodeContext, NodeDefinition } from "./node_context.ts";
import type { WorkflowModule } from "./run_workflow.ts";
import { WorkflowError } from "./workflow_errors.ts";

// AskedPayload is what a person is asked to approve, and the inputs that only a later step makes ("send.items").
export interface AskedPayload {
  payload: Record<string, unknown>;
  notKnownYet: string[];
}

// approveAgainText ends every message about an approval that does not count.
const approveAgainText = "nothing was sent; start a new run and approve again";

// nextWritesOf returns the external writes a human step lets run: every one that is reached after it without passing
// another human step or another external write. A failure step does not count, because an approval never leads to it.
export function nextWritesOf(workflow: WorkflowModule, humanId: string): NodeDefinition[] {
  const writes: NodeDefinition[] = [];
  const visited = new Set<string>();
  const waiting = normalSuccessorsOf(workflow, humanId);
  while (waiting.length > 0) {
    const nodeId = waiting.shift() as string;
    const definition = workflow.nodes[nodeId].definition;
    if (visited.has(nodeId) || definition.kind === "human") {
      continue;
    }
    visited.add(nodeId);
    if (definition.effects === "external_write") {
      writes.push(definition);
    } else {
      waiting.push(...normalSuccessorsOf(workflow, nodeId));
    }
  }
  return writes;
}

// approversOf returns the human steps whose approval covers an external write.
export function approversOf(workflow: WorkflowModule, writeId: string): NodeDefinition[] {
  const humans = workflow.order.map((nodeId) => workflow.nodes[nodeId].definition).filter((definition) => definition.kind === "human");
  return humans.filter((human) => nextWritesOf(workflow, human.id).some((write) => write.id === writeId));
}

// normalSuccessorsOf returns the steps after a step, without its failure step.
export function normalSuccessorsOf(workflow: WorkflowModule, nodeId: string): string[] {
  const failureStep = routeTargetOf(workflow.nodes[nodeId].definition);
  return workflow.edges.filter((edge) => edge[0] === nodeId && edge[1] !== failureStep).map((edge) => edge[1]);
}

// buildAskedPayload joins the human step's inputs and the known inputs of the next writes. An input whose name is
// already used for another value is written as <step>.<input>.
export function buildAskedPayload(human: NodeDefinition, humanInputs: Record<string, unknown>, context: NodeContext): AskedPayload {
  const payload: Record<string, unknown> = { ...humanInputs };
  const notKnownYet: string[] = [];
  // An approved human step passes its inputs on, so they are what a write that reads the human step will get.
  const outputs = new Map(context.outputs).set(human.id, humanInputs);
  for (const write of context.surroundings.nextWrites ?? []) {
    for (const [inputName, binding] of Object.entries(write.inputs)) {
      const known = readKnownBinding(write.id, binding, outputs);
      if (known === undefined) {
        notKnownYet.push(`${write.id}.${inputName}`);
        continue;
      }
      const isNameFree = !Object.hasOwn(payload, inputName) || canonicalJson(payload[inputName]) === canonicalJson(known.value);
      payload[isNameFree ? inputName : `${write.id}.${inputName}`] = known.value;
    }
  }
  return { payload, notKnownYet };
}

// readKnownBinding returns the value of an input, or undefined when the step that makes it has not run yet.
function readKnownBinding(nodeId: string, binding: InputBinding, outputs: Map<string, unknown>): { value: unknown } | undefined {
  try {
    return { value: readBinding(nodeId, binding, outputs) };
  } catch {
    return undefined;
  }
}

// requireApprovalCovers checks an approved entry against what the person would be asked now. An approval of an older
// product has no hash: it does not count for an external write.
export function requireApprovalCovers(human: NodeDefinition, entry: ApprovalEntry, asked: AskedPayload, context: NodeContext): void {
  const hasNextWrite = (context.surroundings.nextWrites ?? []).length > 0;
  if (entry.payload_sha256 === undefined && !hasNextWrite) {
    return;
  }
  requireValidHash(human.id, human.id, entry);
  if (canonicalJson(entry.payload) !== canonicalJson(asked.payload)) {
    throw mismatchError(human.id, human.id, "what would be sent is not what was approved");
  }
}

// requireApprovedInputs is the last check before an external write: every human step that covers the write has said
// yes, and each input is still the approved one. A simulation asks no person, so it has nothing to compare.
export function requireApprovedInputs(write: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>): void {
  if (context.decideApproval !== undefined) {
    return;
  }
  for (const human of context.surroundings.approvers ?? []) {
    // A human step on a path this run did not take was never asked.
    if (!context.outputs.has(human.id)) {
      continue;
    }
    const path = approvalFilePath(context.stateDirectory, context.runId);
    const entry = checkApproval(path, human.id, () => context.clock.now());
    if (entry === undefined || entry.status !== "approved") {
      throw new WorkflowError("approval_rejected", write.id, `node ${write.id} was not approved by node ${human.id}; nothing was sent`);
    }
    requireValidHash(write.id, human.id, entry);
    requireSameInputs(write, human.id, entry, inputs);
  }
}

// requireValidHash throws unless the entry's hash is there and is the hash of the saved payload.
function requireValidHash(nodeId: string, humanId: string, entry: ApprovalEntry): void {
  if (entry.payload_sha256 === undefined) {
    throw new WorkflowError("approval_hash_missing", nodeId, `the approval of node ${humanId} does not say what was approved; ${approveAgainText}`);
  }
  if (entry.payload_sha256 !== approvalPayloadHash(entry.payload)) {
    throw mismatchError(nodeId, humanId, "the saved payload was changed after it was shown");
  }
}

// requireSameInputs compares each input of a write with the approved value. An input that was not known when the
// person was asked is let through; whether a design may do that is for the approval rule of the linter.
function requireSameInputs(write: NodeDefinition, humanId: string, entry: ApprovalEntry, inputs: Record<string, unknown>): void {
  const approved = isJsonObject(entry.payload) ? entry.payload : {};
  for (const [inputName, value] of Object.entries(inputs)) {
    const longName = `${write.id}.${inputName}`;
    if (entry.not_known_yet?.includes(longName)) {
      continue;
    }
    const approvedName = Object.hasOwn(approved, longName) ? longName : inputName;
    if (!Object.hasOwn(approved, approvedName) || canonicalJson(approved[approvedName]) !== canonicalJson(value)) {
      throw mismatchError(write.id, humanId, `input ${inputName} of node ${write.id} is not what was approved`);
    }
  }
}

// mismatchError is the error for an approval that does not match what would be sent.
function mismatchError(nodeId: string, humanId: string, problem: string): WorkflowError {
  return new WorkflowError("approval_mismatch", nodeId, `the approval of node ${humanId} does not match: ${problem}; ${approveAgainText}`);
}
