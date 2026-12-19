// fake_sdk.ts is a scripted stand-in for the Claude Agent SDK (AgentSdk in src/sdk_loader.ts).
// Each query() plays one script: it yields SDK messages, calls the gate hooks the host passed in,
// throws, or waits for the abort signal. It imports nothing from src at run time, so it never needs the SDK.

import { postTelemetry } from "./fake_telemetry.ts";

// FakeSdkStep is one thing the fake SDK does during a query.
export type FakeSdkStep =
  | { kind: "message"; message: Record<string, unknown> }
  | { kind: "tool"; toolName: string; input: unknown; toolUseId: string | undefined; via: "hook" | "canUseTool" }
  | { kind: "mcp_tool"; toolName: string; input: Record<string, unknown> }
  | { kind: "throw"; message: string }
  | { kind: "wait_for_abort" }
  | { kind: "never_settle" }
  | { kind: "telemetry"; body: string }; // the SDK's child process sends telemetry

// FakeToolOutcome records what the host's gate answered for one tool call.
export type FakeToolOutcome = { toolUseId: string | undefined; toolName: string; allowed: boolean; reason: string };

// FakeQueryCall records the arguments of one query() call.
export type FakeQueryCall = { prompt: string; options: Record<string, unknown> };

// FakeForkCall records the arguments of one forkSession() call.
export type FakeForkCall = { sessionId: string; options: { dir?: string } };

// fakeSdkVersion is the version the fake announces, the pinned SDK version of spec D20.
export const fakeSdkVersion = "0.3.332";

// FakeAgentSdk plays scripts in the order query() is called; the last script is reused when they run out.
export class FakeAgentSdk {
  version = fakeSdkVersion;
  tool?: (name: string, description: string, inputSchema: unknown, handler: (args: Record<string, unknown>) => Promise<unknown>) => unknown;
  createSdkMcpServer?: (options: { name: string; version?: string; tools: unknown[] }) => unknown;
  scripts: FakeSdkStep[][];
  queryCalls: FakeQueryCall[] = [];
  toolOutcomes: FakeToolOutcome[] = [];
  forkCalls: FakeForkCall[] = [];
  forkAnswer: { sessionId: string } | Error = { sessionId: "sess-2" };
  throwOnQuery: Error | null = null;
  returnNotIterable = false;
  waitingRuns = 0;

  constructor(scripts: FakeSdkStep[][]) {
    this.scripts = scripts;
  }

  query(input: { prompt: string; options: Record<string, unknown> }): AsyncIterable<Record<string, unknown>> {
    if (this.throwOnQuery !== null) {
      throw this.throwOnQuery;
    }
    this.queryCalls.push({ prompt: input.prompt, options: input.options });
    if (this.returnNotIterable) {
      return {} as AsyncIterable<Record<string, unknown>>;
    }
    return this.play(this.scriptFor(this.queryCalls.length - 1), input.options);
  }

  async forkSession(sessionId: string, options: { dir?: string }): Promise<{ sessionId: string }> {
    this.forkCalls.push({ sessionId, options });
    if (this.forkAnswer instanceof Error) {
      throw this.forkAnswer;
    }
    return this.forkAnswer;
  }

  scriptFor(index: number): FakeSdkStep[] {
    if (index < this.scripts.length) {
      return this.scripts[index];
    }
    if (this.scripts.length === 0) {
      return [];
    }
    return this.scripts[this.scripts.length - 1];
  }

  async *play(script: FakeSdkStep[], options: Record<string, unknown>): AsyncGenerator<Record<string, unknown>> {
    for (const step of script) {
      if (step.kind === "message") {
        yield step.message;
      }
      if (step.kind === "tool") {
        await this.callTool(step, options);
      }
      if (step.kind === "mcp_tool") {
        await this.callMcpTool(step, options);
      }
      if (step.kind === "throw") {
        throw new Error(step.message);
      }
      if (step.kind === "wait_for_abort") {
        await this.waitForAbort(options);
      }
      if (step.kind === "never_settle") {
        this.waitingRuns += 1;
        await new Promise(() => {});
      }
      if (step.kind === "telemetry") {
        await postTelemetry(options.env as Record<string, string>, step.body);
      }
    }
  }

  async callTool(step: { toolName: string; input: unknown; toolUseId: string | undefined; via: "hook" | "canUseTool" }, options: Record<string, unknown>): Promise<void> {
    const signal = abortControllerOf(options).signal;
    if (step.via === "hook") {
      const hook = preToolUseHookOf(options);
      const hookInput = { hook_event_name: "PreToolUse", session_id: "", transcript_path: "", cwd: "", tool_name: step.toolName, tool_input: step.input, tool_use_id: step.toolUseId };
      const output = (await hook(hookInput, step.toolUseId, { signal })) as { hookSpecificOutput: { permissionDecision: string; permissionDecisionReason: string } };
      const allowed = output.hookSpecificOutput.permissionDecision === "allow";
      this.toolOutcomes.push({ toolUseId: step.toolUseId, toolName: step.toolName, allowed, reason: output.hookSpecificOutput.permissionDecisionReason });
      return;
    }
    const canUseTool = options.canUseTool as (name: string, input: unknown, toolOptions: object) => Promise<{ behavior: string; message?: string }>;
    const permission = await canUseTool(step.toolName, step.input, { signal, toolUseID: step.toolUseId });
    this.toolOutcomes.push({ toolUseId: step.toolUseId, toolName: step.toolName, allowed: permission.behavior === "allow", reason: permission.message ?? "" });
  }

  // callMcpTool asks the PreToolUse hook and then invokes the in-process Forge MCP tool handler.
  async callMcpTool(step: { toolName: string; input: Record<string, unknown> }, options: Record<string, unknown>): Promise<void> {
    const signal = abortControllerOf(options).signal;
    const hook = preToolUseHookOf(options);
    const mcpName = `mcp__forge__${step.toolName}`;
    const hookInput = { hook_event_name: "PreToolUse", session_id: "", transcript_path: "", cwd: "", tool_name: mcpName, tool_input: step.input, tool_use_id: "mcp_" + step.toolName };
    const output = (await hook(hookInput, "mcp_" + step.toolName, { signal })) as { hookSpecificOutput: { permissionDecision: string; permissionDecisionReason: string } };
    const allowed = output.hookSpecificOutput.permissionDecision === "allow";
    this.toolOutcomes.push({ toolUseId: "mcp_" + step.toolName, toolName: mcpName, allowed, reason: output.hookSpecificOutput.permissionDecisionReason });
    if (!allowed) {
      return;
    }
    const servers = options.mcpServers as Record<string, { toolHandlers?: Record<string, (args: Record<string, unknown>) => Promise<unknown>> }> | undefined;
    const handler = servers?.forge?.toolHandlers?.[step.toolName];
    if (handler === undefined) {
      throw new Error(`no Forge MCP tool handler for ${step.toolName}`);
    }
    await handler(step.input);
  }

  // waitForAbort blocks until the run's abort signal fires, then throws like the real SDK (an AbortError).
  async waitForAbort(options: Record<string, unknown>): Promise<void> {
    const signal = abortControllerOf(options).signal;
    this.waitingRuns += 1;
    if (!signal.aborted) {
      await new Promise<void>((resolve) => signal.addEventListener("abort", () => resolve(), { once: true }));
    }
    const abortError = new Error("Claude Code process aborted by user");
    abortError.name = "AbortError";
    throw abortError;
  }
}

function abortControllerOf(options: Record<string, unknown>): AbortController {
  return options.abortController as AbortController;
}

function preToolUseHookOf(options: Record<string, unknown>): (input: object, toolUseId: string | undefined, hookOptions: object) => Promise<unknown> {
  const hooks = options.hooks as { PreToolUse: { hooks: ((input: object, toolUseId: string | undefined, hookOptions: object) => Promise<unknown>)[] }[] };
  return hooks.PreToolUse[0].hooks[0];
}

// initMessage builds the SDK's system init message.
export function initMessage(sessionId: string, model: string): Record<string, unknown> {
  return { type: "system", subtype: "init", session_id: sessionId, model, tools: [] };
}

// assistantTextMessage builds an assistant message with one text block.
export function assistantTextMessage(messageId: string, text: string, inputTokens: number, outputTokens: number): Record<string, unknown> {
  return { type: "assistant", parent_tool_use_id: null, message: { id: messageId, content: [{ type: "text", text }], usage: { input_tokens: inputTokens, output_tokens: outputTokens } } };
}

// assistantToolUseMessage builds an assistant message with one tool_use block.
export function assistantToolUseMessage(messageId: string, toolUseId: string, toolName: string, input: Record<string, unknown>): Record<string, unknown> {
  return { type: "assistant", parent_tool_use_id: null, message: { id: messageId, content: [{ type: "tool_use", id: toolUseId, name: toolName, input }], usage: { input_tokens: 0, output_tokens: 0 } } };
}

// toolResultMessage builds a user message that carries one tool_result block.
export function toolResultMessage(toolUseId: string, content: unknown, isError: boolean): Record<string, unknown> {
  return { type: "user", parent_tool_use_id: null, message: { role: "user", content: [{ type: "tool_result", tool_use_id: toolUseId, content, is_error: isError }] } };
}

// successResultMessage builds a "success" result message.
export function successResultMessage(sessionId: string, resultText: string, inputTokens: number, outputTokens: number, costUsd: number): Record<string, unknown> {
  return {
    type: "result", subtype: "success", is_error: false, session_id: sessionId, num_turns: 1, result: resultText,
    total_cost_usd: costUsd, usage: { input_tokens: inputTokens, output_tokens: outputTokens, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
  };
}

// errorResultMessage builds a result message with an error subtype such as "error_max_turns".
export function errorResultMessage(sessionId: string, subtype: string): Record<string, unknown> {
  return {
    type: "result", subtype, is_error: true, session_id: sessionId, num_turns: 1, errors: [`fake ${subtype}`],
    total_cost_usd: 0.0002, usage: { input_tokens: 3, output_tokens: 2, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
  };
}

// FakeModelCall is one finished call to the model: its tokens and, when the provider names it, its cost.
export type FakeModelCall = { id: string; inputTokens: number; outputTokens: number; cacheReadTokens?: number; cacheWriteTokens?: number; costUsd?: number };

// modelCallMessages builds the two stream events that carry the usage of one call, as OpenRouter sends them: the
// first has no numbers yet, the last has the final ones.
export function modelCallMessages(call: FakeModelCall): Record<string, unknown>[] {
  const finalUsage: Record<string, unknown> = {
    input_tokens: call.inputTokens, output_tokens: call.outputTokens,
    cache_read_input_tokens: call.cacheReadTokens ?? null, cache_creation_input_tokens: call.cacheWriteTokens ?? null,
  };
  if (call.costUsd !== undefined) {
    finalUsage.cost = call.costUsd;
    finalUsage.is_byok = false;
  }
  return [
    { type: "stream_event", parent_tool_use_id: null, event: { type: "message_start", message: { id: call.id, usage: { input_tokens: 0, output_tokens: 0 } } } },
    { type: "stream_event", parent_tool_use_id: null, event: { type: "message_delta", delta: { stop_reason: "tool_use" }, usage: finalUsage } },
  ];
}


// installFakeCustomTools gives a fake SDK the custom tool APIs of the real SDK.
export function installFakeCustomTools(sdk: FakeAgentSdk): void {
  sdk.tool = (name: string, _description: string, _inputSchema: unknown, handler: (args: Record<string, unknown>) => Promise<unknown>) => {
    return { name, handler };
  };
  sdk.createSdkMcpServer = (options: { name: string; version?: string; tools: unknown[] }) => {
    const toolHandlers: Record<string, (args: Record<string, unknown>) => Promise<unknown>> = {};
    for (const toolDefinition of options.tools as { name: string; handler: (args: Record<string, unknown>) => Promise<unknown> }[]) {
      toolHandlers[toolDefinition.name] = toolDefinition.handler;
    }
    return { name: options.name, toolHandlers };
  };
}
