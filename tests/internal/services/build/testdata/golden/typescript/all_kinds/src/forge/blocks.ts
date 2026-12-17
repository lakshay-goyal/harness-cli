// blocks.ts hands a spec block node to the shared Node runtime.
import { runBlock } from "../runtime/blocks.ts";
import type { BlockContext } from "../runtime/blocks.ts";
import type { NodeContext, NodeDefinition } from "./node_context.ts";
import { WorkflowError } from "./workflow_errors.ts";

export async function runBlockNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>): Promise<unknown> {
  const blockContext: BlockContext = {
    runId: context.runId,
    nodeId: definition.id,
    stateDirectory: context.stateDirectory,
    clock: context.clock,
    outputs: context.outputs,
    llm: context.llm,
    connectors: context.connectors,
    decideApproval: context.decideApproval,
    surroundings: { trigger: context.surroundings.trigger, firedAt: context.surroundings.firedAt },
  };
  try {
    return await runBlock(definition.block ?? "", definition.settings ?? {}, inputs, blockContext);
  } catch (error) {
    if (error instanceof Error && "code" in error) {
      throw new WorkflowError((error as any).code, definition.id, error.message, error);
    }
    throw error;
  }
}
