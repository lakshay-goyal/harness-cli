// input_bindings.ts reads the inputs of a step from the outputs of earlier steps.

import { isJsonObject } from "../runtime/ledger.ts";
import type { InputBinding, NodeDefinition } from "./node_context.ts";
import { WorkflowError } from "./workflow_errors.ts";

// resolveInputs reads every input of a node from the outputs of earlier nodes (missing_input when one is absent).
export function resolveInputs(definition: NodeDefinition, outputs: Map<string, unknown>): Record<string, unknown> {
  const inputs: Record<string, unknown> = {};
  for (const [inputName, binding] of Object.entries(definition.inputs)) {
    inputs[inputName] = readBinding(definition.id, binding, outputs);
  }
  return inputs;
}

// readBinding returns an earlier node's output, or one field of it. An optional field that is absent gives null.
export function readBinding(nodeId: string, binding: InputBinding, outputs: Map<string, unknown>): unknown {
  if (!outputs.has(binding.node)) {
    throw new WorkflowError("missing_input", nodeId, `node ${nodeId} needs the output of ${binding.node}, which has none`);
  }
  const output = outputs.get(binding.node);
  if (binding.field === undefined) {
    return output;
  }
  if (isJsonObject(output) && Object.hasOwn(output, binding.field)) {
    return output[binding.field];
  }
  if (binding.optional === true) {
    return null;
  }
  throw new WorkflowError("missing_input", nodeId, `node ${nodeId} needs field ${binding.field} of ${binding.node}, which has none`);
}
