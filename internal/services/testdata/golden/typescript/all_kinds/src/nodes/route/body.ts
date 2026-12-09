// src/nodes/route/body.ts — the body of this node. forge build writes it; forge compile never overwrites it.
// It must return { take: string[] } naming direct successors. Until it is written it fails closed.
import type { NodeContext } from "../../forge/node_context.ts";
import { WorkflowError } from "../../forge/workflow_errors.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  throw new WorkflowError("not_built", context.nodeId, `node ${context.nodeId} has no body yet; run forge build`);
}
