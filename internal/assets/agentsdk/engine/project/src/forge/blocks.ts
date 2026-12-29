// blocks.ts hands a spec block node to the shared Node runtime and routes writes and approvals through the engine.
import { resolveSettings, runBlock } from "../runtime/blocks.ts";
import type { BlockContext } from "../runtime/blocks.ts";
import { approvalFilePath, checkApproval } from "../runtime/approvals.ts";
import { TimeoutError } from "../runtime/errors.ts";
import { RetryExhaustedError } from "../runtime/errors.ts";
import { withRetry } from "../runtime/retry.ts";
import { schemas } from "../schemas.ts";
import type { NodeContext, NodeDefinition } from "./node_context.ts";
import { performWrite, retryPolicyFor, runHumanNode } from "./run_node.ts";
import { WorkflowError } from "./workflow_errors.ts";
import type { WorkflowErrorCode } from "./workflow_errors.ts";
import { loadAgentSdk, pointSdkAtOpenRouter, readSavedOpenRouterApiKey } from "./sdk_loader.ts";
import { pointSdkAtLocalProof, runAgentStep, startProofModelServer } from "./run_agent.ts";
import type { AgentStepResult, ProofModelServer } from "./run_agent.ts";
import { replaceAgentProofOutput, isAgentProofActive, nextAgentProofAnswer, recordAgentStep, markAgentSdkMissing } from "./agent_proof.ts";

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
  };
  try {
    if (definition.block === "text.write" || definition.block === "agent.task") {
      return await runAgentBlockNode(definition, context, inputs);
    }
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
    return await runBlock(definition.block ?? "", definition.settings ?? {}, inputs, blockContext);
  } catch (error) {
    if (error instanceof WorkflowError) {
      throw error;
    }
    if (error instanceof Error && "code" in error) {
      throw new WorkflowError((error as { code: WorkflowErrorCode }).code, definition.id, error.message, error);
    }
    throw error;
  }
}

// agentStepOutputSchema returns the JSON Schema named by the node definition, or undefined when it has none.
export function agentStepOutputSchema(definition: NodeDefinition, schemaTable: Record<string, Record<string, unknown>> = schemas): Record<string, unknown> | undefined {
  const schemaName = typeof definition.output_schema === "string" ? definition.output_schema.trim() : "";
  if (schemaName === "") {
    return undefined;
  }
  return schemaTable[schemaName];
}

// recordAgentUsage reports the SDK's token use to the engine's counting client, so the node's span records
// cost_source unknown and its model calls (D73).
function recordAgentUsage(llm: unknown, result: AgentStepResult): void {
  const counting = llm as { addModelCalls?: (calls: Array<{ model: string; input_tokens: number; output_tokens: number }>) => void };
  if (typeof counting.addModelCalls !== "function") {
    return;
  }
  const usage = result.summary.usage;
  const models = usage.session_models.length > 0 ? usage.session_models : [usage];
  counting.addModelCalls(models.map((model) => ({
    model: model.model === "" ? "agent-sdk" : model.model,
    input_tokens: model.input_tokens,
    output_tokens: model.output_tokens,
  })));
}

// configureSdkEnvironment points the Agent SDK at OpenRouter for a live run.
function configureSdkEnvironment(context: NodeContext): void {
  pointSdkAtOpenRouter(process.env, readSavedOpenRouterApiKey(context.stateDirectory));
}

// runAgentBlockNode runs one text.write or agent.task step through the Agent SDK step runner.
async function runAgentBlockNode(definition: NodeDefinition, context: NodeContext, inputs: Record<string, unknown>): Promise<unknown> {
  const blockContext = {
    runId: context.runId, nodeId: definition.id, stateDirectory: context.stateDirectory, clock: context.clock,
    outputs: context.outputs, surroundings: context.surroundings,
  } as unknown as BlockContext;
  const settings = (resolveSettings(definition.settings ?? {}, blockContext) ?? {}) as Record<string, unknown>;
  const blockId = definition.block ?? "";
  const tools = blockId === "text.write" ? [] : (Array.isArray(settings.tools) ? settings.tools.map((tool) => String(tool)) : []);
  const stepCap = typeof settings.step_cap === "number" ? settings.step_cap : (typeof settings.step_cap === "string" && settings.step_cap.trim() !== "" ? Number(settings.step_cap) : (definition.step_cap ?? 8));
  const outputSchema = agentStepOutputSchema(definition);
  const proofActive = isAgentProofActive();
  const answer = proofActive ? nextAgentProofAnswer() : undefined;
  let restoreProofEnvironment: (() => void) | undefined;
  let proofServer: ProofModelServer | undefined;
  if (proofActive) {
    proofServer = await startProofModelServer(answer);
    restoreProofEnvironment = pointSdkAtLocalProof(process.env, proofServer.url);
  } else {
    configureSdkEnvironment(context);
  }
  let outsideAllowlistDenials = 0;
  const onToolDecision = proofActive
    ? (decision: { toolName: string; allowed: boolean; reason: string }) => {
      if (!decision.allowed && !decision.reason.startsWith("step cap ")) {
        outsideAllowlistDenials += 1;
      }
    }
    : undefined;
  try {
    const runAttempt = async (): Promise<AgentStepResult> => {
      try {
        return await runAgentStep({
          nodeId: definition.id,
          runId: context.runId,
          projectDirectory: context.projectDirectory,
          stateDirectory: context.stateDirectory,
          prompt: String(settings.prompt ?? ""),
          system: typeof settings.system === "string" ? settings.system : undefined,
          model: typeof settings.model === "string" && settings.model !== "" ? settings.model : definition.model,
          tools,
          stepCap,
          timeoutMs: definition.timeout_ms,
          dataEgress: definition.data_egress,
          secrets: context.secrets ?? [],
          outputSchema,
          inputs,
          environment: process.env,
          now: () => context.clock.now(),
          loadSdk: loadAgentSdk,
          setTimer: (milliseconds, callback) => {
            const timer = setTimeout(callback, milliseconds);
            return () => clearTimeout(timer);
          },
          onToolDecision,
        });
      } catch (error) {
        if (error instanceof Error && (error as { code?: string }).code === "timeout") {
          const timeoutError = new TimeoutError({
            connector: "agent-sdk",
            operation: definition.id,
            timeoutMilliseconds: definition.timeout_ms,
            cause: error,
          });
          const summary = (error as { summary?: AgentStepResult["summary"] }).summary;
          if (summary !== undefined) {
            Object.defineProperty(timeoutError, "summary", { value: summary, enumerable: false, configurable: true });
          }
          throw timeoutError;
        }
        throw error;
      }
    };
    let result: AgentStepResult;
    try {
      result = await withRetry(runAttempt, retryPolicyFor(definition, context.seedBase), context.clock);
    } catch (error) {
      if (error instanceof RetryExhaustedError && error.attempts === 1 && error.lastError instanceof TimeoutError) {
        throw error.lastError;
      }
      throw error;
    }
    recordAgentUsage(context.llm, result);
    const output = proofActive ? replaceAgentProofOutput(result.output, answer) : result.output;
    if (proofActive) {
      recordAgentStep(result, tools, stepCap, { succeeded: true, outsideAllowlistDenials });
    }
    return output;
  } catch (error) {
    const summary = (error as { summary?: AgentStepResult["summary"] }).summary
      ?? (error as { lastError?: { summary?: AgentStepResult["summary"] } }).lastError?.summary;
    if (summary !== undefined) {
      recordAgentUsage(context.llm, { output: { text: "" }, summary });
      if (proofActive) {
        recordAgentStep({ output: { text: "" }, summary }, tools, stepCap, { succeeded: false, outsideAllowlistDenials });
      }
    }
    if (proofActive && error instanceof Error && error.message.includes("is not installed")) {
      markAgentSdkMissing();
    }
    throw error;
  } finally {
    restoreProofEnvironment?.();
    await proofServer?.close();
  }
}
