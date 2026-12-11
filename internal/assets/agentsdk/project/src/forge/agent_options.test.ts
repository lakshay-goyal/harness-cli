import { test } from "node:test";
import assert from "node:assert/strict";

import { buildQueryOptions } from "./agent_options.ts";
import { agentSystemPrompt } from "./run_agent.ts";
import { createToolGuard } from "./tool_guard.ts";
import type { AgentDefinition, McpStdioServer } from "./agent_types.ts";

// optionsTestDefinition is the golden job_search_agent definition.
function optionsTestDefinition(overrides: Partial<AgentDefinition> = {}): AgentDefinition {
  return {
    id: "find_jobs", spec_id: "job-search-agent", spec_hash: "a".repeat(64), version: "spec-aaaaaaaaaaaa",
    model: "claude-sonnet-5-5", prompt_file: "prompts/find_jobs.md",
    builtin_tools: ["WebSearch", "WebFetch"],
    allowed_tools: ["WebSearch", "WebFetch", "mcp__job-feed__list_postings"],
    spec_tools: ["WebSearch", "WebFetch", "mcp:job-feed/list_postings"],
    mcp_connectors: ["job-feed"], step_cap: 12, max_turns: 13, timeout_ms: 600000, effects: "read",
    output_schema_name: "JobShortlist",
    output_schema: { type: "object", additionalProperties: false, properties: { jobs: { type: "array" } }, required: ["jobs"] },
    inputs: { fired_at: { node: "daily", field: "fired_at" } },
    data_egress: ["boards.greenhouse.io"], secrets: ["JOB_FEED_TOKEN"], covers: ["SC1"],
    trigger: { type: "schedule", cron: "0 7 * * 1-5", time_zone: "Europe/London" },
    ...overrides,
  };
}

const optionsTestServers: Record<string, McpStdioServer> = { "job-feed": { type: "stdio", command: "node", args: ["feed.js"] } };

// optionsTestBuild builds the options of a definition with a real guard and a fresh abort controller.
function optionsTestBuild(definition: AgentDefinition, mcpServers: Record<string, McpStdioServer> = optionsTestServers, cwd = "/project") {
  const guard = createToolGuard(definition, () => {}, () => {});
  const abortController = new AbortController();
  const options = buildQueryOptions(definition, { cwd, abortController, mcpServers, guard });
  return { options, guard, abortController };
}

// T25 (R20): every §4.7 row.
test("buildQueryOptions maps the definition to locked-down SDK options", () => {
  const definition = optionsTestDefinition();

  const { options, guard, abortController } = optionsTestBuild(definition);

  assert.deepEqual(options.tools, ["WebSearch", "WebFetch"]);
  assert.deepEqual(options.allowedTools, definition.allowed_tools);
  assert.equal(options.permissionMode, "dontAsk");
  assert.deepEqual(options.settingSources, []);
  assert.equal(options.maxTurns, 13);
  assert.equal(options.persistSession, false);
  assert.equal(options.systemPrompt, agentSystemPrompt);
  assert.equal(options.cwd, "/project");
  assert.equal(options.abortController, abortController);
  assert.deepEqual(options.outputFormat, { type: "json_schema", schema: definition.output_schema });
  assert.deepEqual(options.mcpServers, optionsTestServers);
  assert.equal(options.model, "anthropic/claude-sonnet-5.5", "the model goes out as an OpenRouter id (ADR 0008)");
  const hooks = options.hooks as { PreToolUse: Array<Record<string, unknown>> };
  assert.equal(hooks.PreToolUse.length, 1);
  assert.equal(hooks.PreToolUse[0].matcher, undefined);
  assert.equal(hooks.PreToolUse[0].timeout, 10);
  assert.equal(hooks.PreToolUse[0].onFailure, "block");
  assert.equal((hooks.PreToolUse[0].hooks as unknown[]).length, 1);
  assert.equal(typeof (hooks.PreToolUse[0].hooks as unknown[])[0], "function");
  for (const neverSet of ["canUseTool", "env", "maxBudgetUsd"]) {
    assert.equal(neverSet in options, false, `${neverSet} must never be set`);
  }
  assert.ok(guard);
});

// T25 (R20, E12): optional keys are left out, and an MCP-only agent has tools [].
test("buildQueryOptions leaves out schema, servers and model that the definition does not have", () => {
  const definition = optionsTestDefinition({
    builtin_tools: [], allowed_tools: ["mcp__job-feed__list_postings"], model: undefined,
    output_schema: undefined, output_schema_name: undefined,
  });

  const { options } = optionsTestBuild(definition);
  const withoutConnectors = optionsTestBuild(optionsTestDefinition({ mcp_connectors: [] }), {}).options;

  assert.deepEqual(options.tools, []);
  assert.equal("outputFormat" in options, false);
  assert.equal("model" in options, false);
  assert.equal("mcpServers" in withoutConnectors, false);
});
