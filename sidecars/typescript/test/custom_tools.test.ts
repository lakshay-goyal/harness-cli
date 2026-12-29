import { test } from "node:test";
import assert from "node:assert/strict";

import { configureCustomTools } from "../src/agent_runner.ts";
import { runAgent } from "../src/agent_runner.ts";
import { createLogger } from "../src/logger.ts";
import { toQueryOptions } from "../src/options_mapper.ts";
import { HostHarness, agentRunParams, gateAnswer } from "./fakes/host_harness.ts";
import { FakeAgentSdk, installFakeCustomTools, initMessage, successResultMessage } from "./fakes/fake_sdk.ts";
import type { FakeSdkStep } from "./fakes/fake_sdk.ts";
import { fixedClock } from "./fakes/fake_clock.ts";
import { skipWithoutPackage } from "./fakes/npm_packages.ts";

// skipWithoutZod skips the tests that register a custom tool: the host describes such a tool with the zod package.
const skipWithoutZod = skipWithoutPackage("zod");

// customToolsRunHarness runs one agent.run with a fake SDK and a recording askForge.
function customToolsRunHarness(script: FakeSdkStep[], customTools: boolean) {
  const sdk = new FakeAgentSdk([script]);
  if (customTools) {
    installFakeCustomTools(sdk);
  }
  const asks: { method: string; params: Record<string, unknown> }[] = [];
  const events: Record<string, unknown>[] = [];
  const dependencies = {
    sdk: sdk as never,
    clock: fixedClock(),
    logger: createLogger("error", () => {}),
    askForge: async (method: string, params: object): Promise<unknown> => {
      asks.push({ method, params: params as Record<string, unknown> });
      if (method === "tool.call") {
        return { text: "1. CrewAI returns used tokens in token_usage." };
      }
      return { allow: true, capture: false, rule: "allowed", reason: "ok" };
    },
    emit: (event: unknown): void => {
      events.push(JSON.parse(JSON.stringify(event)));
    },
    abortController: new AbortController(),
  };
  return { sdk, asks, events, dependencies };
}

// Fix major 10: custom tools are registered as in-process MCP tools and call Forge with the right payload.
test("configureCustomTools registers read_page and calls Forge tool.call for the handler", { timeout: 5000, skip: skipWithoutZod }, async () => {
  const harness = customToolsRunHarness([
    { kind: "mcp_tool", toolName: "read_page", input: { url: "https://docs.crewai.com/tokens", question: "tokens" } },
    { kind: "message", message: successResultMessage("sess-1", "Done", 1, 1, 0.0001) },
  ], true);
  const request = {
    run_id: "run-1", phase: "research", profile_name: "researcher", prompt: "Answer Q1", model: "claude-opus-5-5",
    allowed_tools: ["read_page"], write_allowlist: [],
  };

  const outcome = await runAgent(request as never, harness.dependencies as never);

  assert.equal(outcome.error, null);
  assert.deepEqual(harness.asks.map((ask) => ask.method), ["gate.decide_tool_call", "tool.call"]);
  assert.equal(harness.asks[0].params.tool_name, "mcp__forge__read_page");
  assert.equal(harness.asks[1].params.tool_name, "read_page");
  assert.deepEqual(harness.asks[1].params.input_json, { url: "https://docs.crewai.com/tokens", question: "tokens" });
  const options = harness.sdk.queryCalls[0].options as Record<string, unknown>;
  assert.deepEqual(options.tools, [], "custom names are removed from the built-in tools list");
  const server = (options.mcpServers as Record<string, { toolHandlers: Record<string, unknown> }>).forge;
  assert.equal(typeof server.toolHandlers.read_page, "function");
});

// Fix major 7: an SDK without custom tools gets WebSearch/WebFetch fallback and a recorded notice, and hello reports it.
test("custom tools fallback replaces names and records sdk_web_fallback", { timeout: 5000 }, async () => {
  const harness = customToolsRunHarness([
    { kind: "message", message: initMessage("sess-1", "claude-opus-5-5") },
    { kind: "message", message: successResultMessage("sess-1", "Done", 1, 1, 0.0001) },
  ], false);
  const request = {
    run_id: "run-1", phase: "research", profile_name: "researcher", prompt: "Answer Q1", model: "claude-opus-5-5",
    allowed_tools: ["search_web", "read_page"], write_allowlist: [],
  };

  const outcome = await runAgent(request as never, harness.dependencies as never);

  assert.equal(outcome.error, null);
  const options = harness.sdk.queryCalls[0].options as Record<string, unknown>;
  assert.deepEqual(options.tools, ["WebSearch", "WebFetch"]);
  assert.equal("mcpServers" in options, false);
  assert.ok(harness.events.some((event) => String((event.data as Record<string, unknown>).text).includes("sdk_web_fallback")));
});

// Fix major 7 + 10: host hello announces custom_tools only when the SDK exposes the helpers.
test("sidecar hello reports custom_tools when the SDK supports it", { timeout: 5000 }, async () => {
  const supportedSdk = new FakeAgentSdk([]);
  installFakeCustomTools(supportedSdk);
  const supported = new HostHarness({ sdkLoad: { sdk: supportedSdk as never } });
  const supportedHello = await supported.hello();
  assert.equal((supportedHello.result as Record<string, unknown>).custom_tools, true);

  const plain = new HostHarness({ sdkLoad: { sdk: new FakeAgentSdk([]) as never } });
  const plainHello = await plain.hello();
  assert.equal("custom_tools" in (plainHello.result as Record<string, unknown>), false);
});

// Fix major 4: tool.call may wait longer than the 5s gate timeout without hanging.
test("host tool.call waits past the gate timeout for Forge's answer", { timeout: 5000, skip: skipWithoutZod }, async () => {
  const sdk = new FakeAgentSdk([[
    { kind: "mcp_tool", toolName: "read_page", input: { url: "https://docs.crewai.com/tokens", question: "tokens" } },
    { kind: "message", message: successResultMessage("sess-1", "Done", 1, 1, 0.0001) },
  ]]);
  installFakeCustomTools(sdk);
  const harness = new HostHarness({ sdkLoad: { sdk: sdk as never }, gateTimeoutMilliseconds: 20 });
  await harness.hello();
  harness.request(2, "agent.run", agentRunParams("run-1", { phase: "research", profile_name: "researcher", allowed_tools: ["read_page"] }));
  await harness.waitUntil(() => harness.gateRequests().length === 1, "the gate request");
  const gate = harness.gateRequests()[0];
  harness.send(gateAnswer(gate.id, true, "allowed", "ok"));
  await harness.waitUntil(() => harness.frames().filter((frame) => frame.method === "tool.call").length === 1, "the tool.call request");
  const toolCall = harness.frames().filter((frame) => frame.method === "tool.call")[0];
  await new Promise((resolve) => setTimeout(resolve, 80));
  harness.send({ jsonrpc: "2.0", id: toolCall.id, result: { text: "1. page" } });

  const answer = await harness.answerTo(2);

  assert.equal(answer.error, undefined);
  assert.equal((answer.result as Record<string, unknown>).stop_reason, "completed");
});

// Keep toQueryOptions/createLogger imports used for option mapping checks.
test("custom tool names are accepted in agent.run params", () => {
  const request = { run_id: "run-1", phase: "research", profile_name: "researcher", prompt: "p", model: "m", allowed_tools: ["read_page", "search_web"], write_allowlist: [] };
  const options = toQueryOptions(request as never, { preToolUseHook: async () => ({ hookSpecificOutput: { hookEventName: "PreToolUse", permissionDecision: "allow", permissionDecisionReason: "" } }), canUseTool: async () => ({ behavior: "allow", updatedInput: {} }) } as never, new AbortController(), createLogger("error", () => {}));
  assert.deepEqual(options.tools, ["read_page", "search_web"]);
});

// Prevent unused helper warning while keeping explicit API coverage.
void configureCustomTools;
