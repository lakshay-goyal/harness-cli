import { test } from "node:test";
import assert from "node:assert/strict";

import { checkAgentDefinition } from "./check_agent.ts";
import type { AgentDefinition } from "./agent_types.ts";

const checkTestHash = "b".repeat(64);

// checkTestDefinition is the golden definition; overrides break one rule at a time.
function checkTestDefinition(overrides: Partial<AgentDefinition> = {}): AgentDefinition {
  return {
    id: "find_jobs", spec_id: "job-search-agent", spec_hash: checkTestHash, version: "spec-bbbbbbbbbbbb", prompt_file: "prompts/find_jobs.md",
    builtin_tools: ["WebSearch", "WebFetch"], allowed_tools: ["WebSearch", "WebFetch", "mcp__job-feed__list_postings"],
    spec_tools: ["WebSearch", "WebFetch", "mcp:job-feed/list_postings"], mcp_connectors: ["job-feed"],
    step_cap: 12, max_turns: 13, effects: "read", inputs: {}, data_egress: [], secrets: [], covers: [], trigger: { type: "manual" },
    ...overrides,
  };
}

// T29 (R24): the golden definition is accepted and the result is the --check line object.
test("checkAgentDefinition accepts the golden definition", () => {
  assert.deepEqual(checkAgentDefinition(checkTestDefinition(), checkTestHash), { ok: true, nodes: 1, spec_hash: checkTestHash, framework: "agent-sdk", framework_available: true });
});

// T29 (R24): each inconsistency throws.
test("checkAgentDefinition rejects inconsistent definitions", () => {
  const brokenDefinitions: Array<[string, AgentDefinition, string]> = [
    ["step_cap 0", checkTestDefinition({ step_cap: 0, max_turns: 1 }), checkTestHash],
    ["negative step_cap", checkTestDefinition({ step_cap: -3, max_turns: -2 }), checkTestHash],
    ["max_turns not step_cap + 1", checkTestDefinition({ max_turns: 12 }), checkTestHash],
    ["a built-in tool that is not allowed", checkTestDefinition({ allowed_tools: ["WebSearch"] }), checkTestHash],
    ["an mcp tool whose connector is not listed", checkTestDefinition({ mcp_connectors: [] }), checkTestHash],
    ["a spec hash that differs", checkTestDefinition(), "c".repeat(64)],
  ];
  for (const [name, definition, hash] of brokenDefinitions) {
    assert.throws(() => checkAgentDefinition(definition, hash), Error, name);
  }
});
