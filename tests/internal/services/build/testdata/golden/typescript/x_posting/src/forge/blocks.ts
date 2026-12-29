// blocks.ts hands a spec block node to the shared Node runtime and routes writes and approvals through the engine.
import { runBlock } from "../runtime/blocks.ts";
import type { BlockContext } from "../runtime/blocks.ts";
import { approvalFilePath, checkApproval } from "../runtime/approvals.ts";
import type { NodeContext, NodeDefinition } from "./node_context.ts";
import { performWrite, runHumanNode } from "./run_node.ts";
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
    fetchText: context.fetchText,
    resolveHost: context.resolveHost,
    readOnce: context.readOnce,
    projectDirectory: context.projectDirectory,
    // Only a live run writes real files; tests, proofs, simulations and evaluations write into the run's sandbox.
    liveFiles: context.liveFiles === true,
  };
  if (definition.block === "email.send") {
    const writeDefinition: NodeDefinition = {
      ...definition,
      connector: definition.connector ?? "gmail",
      operation: definition.operation ?? "send",
      effects: "external_write",
    };
    blockContext.writeEmail = async (payload) => performWrite(writeDefinition, context, payload);
  }
  if (definition.block === "approval.ask") {
    blockContext.askApproval = async (settings, humanInputs) => {
      await runHumanNode(definition, context, humanInputs);
      const path = approvalFilePath(context.stateDirectory, context.runId);
      const entry = checkApproval(path, definition.id, () => context.clock.now());
      return { approved: true, decidedBy: entry?.decided_by ?? "person" };
    };
  }
  try {
    return await runBlock(definition.block ?? "", definition.settings ?? {}, inputs, blockContext);
  } catch (error) {
    if (error instanceof Error && "code" in error) {
      throw new WorkflowError((error as any).code, definition.id, error.message, error);
    }
    throw error;
  }
}
