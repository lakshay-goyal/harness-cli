// check_agent.ts — the --check of a compiled agent: is the definition consistent? (spec S58 R24)
import type { AgentDefinition } from "./agent_types.ts";

// mcpToolPrefix starts the SDK name of every MCP tool: mcp__<connector>__<operation>.
const mcpToolPrefix = "mcp__";
const mcpToolSeparator = "__";

// checkAgentDefinition throws an Error when the definition is inconsistent, else returns the --check result.
export function checkAgentDefinition(definition: AgentDefinition, specHash: string): { ok: true; nodes: 1; spec_hash: string; framework: string; framework_available: true } {
  if (!Number.isInteger(definition.step_cap) || definition.step_cap < 1) {
    throw new Error(`step_cap must be a whole number of 1 or more, got ${definition.step_cap}`);
  }
  if (definition.max_turns !== definition.step_cap + 1) {
    throw new Error(`max_turns must be step_cap + 1, got ${definition.max_turns} for step_cap ${definition.step_cap}`);
  }
  for (const toolName of definition.builtin_tools) {
    if (!definition.allowed_tools.includes(toolName)) {
      throw new Error(`built-in tool ${toolName} is not in allowed_tools`);
    }
  }
  for (const toolName of definition.allowed_tools) {
    checkMcpToolHasConnector(toolName, definition.mcp_connectors);
  }
  if (definition.spec_hash !== specHash) {
    throw new Error("spec_hash of the definition differs from specHash");
  }
  return { ok: true, nodes: 1, spec_hash: specHash, framework: "agent-sdk", framework_available: true };
}

// checkMcpToolHasConnector throws when an MCP tool names a connector that is not in mcp_connectors.
function checkMcpToolHasConnector(toolName: string, connectors: string[]): void {
  if (!toolName.startsWith(mcpToolPrefix)) {
    return;
  }
  const connector = toolName.slice(mcpToolPrefix.length).split(mcpToolSeparator)[0];
  if (!connectors.includes(connector)) {
    throw new Error(`tool ${toolName} uses connector ${connector}, which is not in mcp_connectors`);
  }
}
