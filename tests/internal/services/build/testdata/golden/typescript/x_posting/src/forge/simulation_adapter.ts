// simulation_adapter.ts turns the generated WorkflowModule into S35's SimulationWorkflow (spec S34 D20).
// A simulated run uses only what S35 hands over (simulate gate, idempotency store, fixture connector and LLM,
// trace file), so its run record and store files land in the S35 run folder, never in the live .forge/ folder.

import { dirname, resolve } from "node:path";

import type { ConnectorClient } from "../runtime/connector_client.ts";
import type { FireOutcome, SimulationRunContext, SimulationTrigger, SimulationWorkflow } from "../runtime/sim/simulation_types.ts";
import { hideSecrets, secretValuesOf } from "./failure_log.ts";
import type { ConnectorRegistry, NodeContextOptions } from "./node_context.ts";
import { runWorkflowOnce } from "./run_workflow.ts";
import type { WorkflowModule, WorkflowTrigger } from "./run_workflow.ts";

// defaultSimulationTimeZone is used when a webhook or manual trigger names no time zone.
const defaultSimulationTimeZone = "UTC";

// defaultForgeFolder is FORGE_DIR when it is not set, relative to the project folder. The saved OpenRouter key is there.
const defaultForgeFolder = ".forge";

// toSimulationTrigger maps the spec trigger to S35's trigger shape.
export function toSimulationTrigger(trigger: WorkflowTrigger): SimulationTrigger {
  const timeZone = trigger.time_zone ?? defaultSimulationTimeZone;
  if (trigger.type === "schedule" || trigger.type === "poll") {
    return { type: trigger.type, schedule: trigger.cron ?? trigger.every ?? "", timeZone };
  }
  return { type: trigger.type as "webhook" | "manual", events: [], timeZone };
}

// toSimulationWorkflow wraps a workflow so S35 can run it once per simulated fire.
export function toSimulationWorkflow(workflow: WorkflowModule, name: string, projectDirectory: string): SimulationWorkflow {
  const readOnce = createReadMemory();
  return {
    name,
    version: workflow.version,
    trigger: toSimulationTrigger(workflow.trigger),
    runOnce: (context: SimulationRunContext) => runSimulatedFire(workflow, projectDirectory, context, readOnce),
    hideSecrets: (text: string) => hideWorkflowSecrets(workflow, projectDirectory, text),
  };
}

// hideWorkflowSecrets hides the values that the failure log hides too. They are read only when a text needs it, so
// loading the project reads no key.
function hideWorkflowSecrets(workflow: WorkflowModule, projectDirectory: string, text: string): string {
  const forgeDirectory = resolve(projectDirectory, process.env.FORGE_DIR || defaultForgeFolder);
  return hideSecrets(text, secretValuesOf(workflow.secrets ?? [], process.env, forgeDirectory));
}

// createReadMemory returns the readOnce of one simulation: every virtual run shares its answers, so a website is called
// once per address, not once per run. The promise is kept, so a failed read is not tried again either. These reads are
// the only network use of a simulation.
function createReadMemory(): NonNullable<NodeContextOptions["readOnce"]> {
  const answers = new Map<string, Promise<unknown>>();
  return <T>(key: string, read: () => Promise<T>): Promise<T> => {
    const answer = answers.get(key) ?? read();
    answers.set(key, answer);
    return answer as Promise<T>;
  };
}

// runSimulatedFire runs the workflow once with S35's runtime and turns the summary into a FireOutcome.
async function runSimulatedFire(workflow: WorkflowModule, projectDirectory: string, context: SimulationRunContext, readOnce: NodeContextOptions["readOnce"]): Promise<FireOutcome> {
  const options: NodeContextOptions = {
    runId: context.runId,
    mode: "simulate",
    clock: context.clock,
    stateDirectory: dirname(context.runtime.traceFile),
    projectDirectory,
    version: workflow.version,
    llm: context.runtime.llm,
    connectors: simulationConnectors(context.runtime.connectorClient),
    effectGate: context.runtime.effectGate,
    idempotencyStore: context.runtime.idempotencyStore,
    seedBase: String(context.seed),
    traceFile: context.runtime.traceFile,
    decideApproval: (question) => context.decideApproval(question),
    readOnce,
    rethrowRuntimeErrors: true,
    reportNodeStart: (nodeId) => context.reportNodeStart?.(nodeId),
    reportNodeFailure: (failure) => context.reportNodeFailure?.(failure),
  };
  const summary = await runWorkflowOnce(workflow, options);
  if (summary.status === "succeeded") {
    return { status: "succeeded" };
  }
  return { status: "failed", message: `${summary.failed_node ?? "workflow"}: ${summary.error_code ?? summary.status}` };
}

// simulationConnectors hands S35's one fixture connector client out for every connector name.
function simulationConnectors(connectorClient: ConnectorClient): ConnectorRegistry {
  return { get: async () => connectorClient };
}
