// connectors.ts — reads connectors.json: how to start the MCP servers the agent uses (spec S58 D08).
// The file looks like {"schema_version": 1, "connectors": {"x": {"command": "npx", "args": ["…"]}}}.
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { AgentSetupError } from "./agent_types.ts";
import type { McpStdioServer } from "./agent_types.ts";

// connectorsFileName is the file at the project root.
const connectorsFileName = "connectors.json";

// loadAgentConnectors returns the stdio server of every named connector. No names means no read at all.
export function loadAgentConnectors(projectDirectory: string, names: string[]): Record<string, McpStdioServer> {
  if (names.length === 0) {
    return {};
  }
  const connectorsObject = readConnectorsObject(join(projectDirectory, connectorsFileName));
  const servers: Record<string, McpStdioServer> = {};
  for (const name of names) {
    servers[name] = readOneConnector(connectorsObject, name);
  }
  return servers;
}

// readConnectorsObject reads connectors.json and returns its "connectors" object.
function readConnectorsObject(connectorsPath: string): Record<string, unknown> {
  if (!existsSync(connectorsPath)) {
    throw new AgentSetupError("connectors.json is missing; copy connectors.example.json and fill in each command");
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(readFileSync(connectorsPath, "utf8"));
  } catch {
    throw new AgentSetupError("connectors.json is not valid JSON");
  }
  if (!isPlainObject(parsed) || parsed.schema_version !== 1) {
    throw new AgentSetupError("connectors.json schema_version must be 1");
  }
  return isPlainObject(parsed.connectors) ? parsed.connectors : {};
}

// readOneConnector returns the stdio server of one connector, or throws a setup error.
function readOneConnector(connectorsObject: Record<string, unknown>, name: string): McpStdioServer {
  const entry = connectorsObject[name];
  if (!isPlainObject(entry)) {
    throw new AgentSetupError(`connectors.json has no connector "${name}"`);
  }
  if (typeof entry.command !== "string" || entry.command.trim() === "") {
    throw new AgentSetupError(`connector "${name}" needs a command`);
  }
  const args = Array.isArray(entry.args) ? entry.args.map((argument) => String(argument)) : [];
  return { type: "stdio", command: entry.command, args };
}

// isPlainObject reports whether a value is a JSON object (not null, not an array).
function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
