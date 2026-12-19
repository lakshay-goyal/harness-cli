// check_project.ts is what `node src/main.ts --check` runs (spec S34 R26): every module has loaded through
// the static imports of main.ts, and the workflow module must be consistent.

import type { WorkflowModule } from "./run_workflow.ts";

// specHashPattern is a spec hash: 64 lowercase hex characters.
const specHashPattern = /^[0-9a-f]{64}$/;

// CheckResult is the one line --check prints.
export interface CheckResult {
  ok: true;
  nodes: number;
  spec_hash: string;
  framework: string;
  framework_available: true;
}

// checkWorkflow throws when the workflow module is inconsistent, else returns { ok, nodes, spec_hash, framework,
// framework_available }.
export function checkWorkflow(workflow: WorkflowModule, framework = "typescript"): CheckResult {
  if (!specHashPattern.test(workflow.specHash)) {
    throw new Error("the workflow spec hash is not 64 lowercase hex characters");
  }
  requireOrderMatchesNodes(workflow);
  requireKnownEdges(workflow);
  return { ok: true, nodes: workflow.order.length, spec_hash: workflow.specHash, framework, framework_available: true };
}

// requireOrderMatchesNodes throws unless the run order lists every node exactly once.
function requireOrderMatchesNodes(workflow: WorkflowModule): void {
  const nodeIds = Object.keys(workflow.nodes);
  if (new Set(workflow.order).size !== workflow.order.length || workflow.order.length !== nodeIds.length) {
    throw new Error("the run order must list every node exactly once");
  }
  for (const nodeId of workflow.order) {
    const node = workflow.nodes[nodeId];
    if (node === undefined || node.definition.id !== nodeId || typeof node.run !== "function") {
      throw new Error(`node ${nodeId} is missing or does not match its definition`);
    }
  }
}

// requireKnownEdges throws when an edge names a node the workflow does not have.
function requireKnownEdges(workflow: WorkflowModule): void {
  for (const [from, to] of workflow.edges) {
    if (workflow.nodes[from] === undefined || workflow.nodes[to] === undefined) {
      throw new Error(`edge ${from} -> ${to} names an unknown node`);
    }
  }
}
