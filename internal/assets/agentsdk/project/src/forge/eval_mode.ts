// eval_mode.ts — the helpers of `--eval-case`: one agent node on one eval case, in a sandbox (spec S58 R39).
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { AgentSetupError } from "./agent_types.ts";
import type { McpStdioServer } from "./agent_types.ts";

// EvalCaseFile is the case file Forge writes into the sandbox.
export interface EvalCaseFile { inputs: Record<string, unknown> }

// agentEvalRunIdPattern is the run id form of S54: agent-eval-<hash>-<node>-<case>.
export const agentEvalRunIdPattern: RegExp = /^agent-eval-[A-Za-z0-9_-]{1,189}$/;

// readEvalCaseFile reads {"inputs": {…}}. A missing or badly shaped file is a setup error.
export function readEvalCaseFile(casePath: string): EvalCaseFile {
  if (!existsSync(casePath)) {
    throw new AgentSetupError(`eval case file ${casePath} is missing`);
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(readFileSync(casePath, "utf8"));
  } catch {
    throw new AgentSetupError(badCaseFileMessage);
  }
  const inputs = typeof parsed === "object" && parsed !== null ? (parsed as Record<string, unknown>).inputs : undefined;
  if (typeof inputs !== "object" || inputs === null || Array.isArray(inputs)) {
    throw new AgentSetupError(badCaseFileMessage);
  }
  return { inputs: inputs as Record<string, unknown> };
}

// badCaseFileMessage is the message for a case file of the wrong shape.
const badCaseFileMessage = 'eval case file must be {"inputs": {…}}';

// fixtureMcpServers returns one fixture server per connector. Each is a stdio server that answers from <fixtures>/<connector>.json.
export function fixtureMcpServers(projectDirectory: string, fixturesDirectory: string, names: string[]): Record<string, McpStdioServer> {
  const servers: Record<string, McpStdioServer> = {};
  for (const name of names) {
    const fixturePath = join(fixturesDirectory, `${name}.json`);
    if (!existsSync(fixturePath)) {
      throw new AgentSetupError(`no fixture file for connector "${name}" in ${fixturesDirectory}`);
    }
    // The SDK's working directory is workspace/, so the script path is built from the project folder, never relative.
    const serverScript = join(projectDirectory, "src", "forge", "fixture_mcp_server.ts");
    servers[name] = { type: "stdio", command: process.execPath, args: [serverScript, name, fixturePath] };
  }
  return servers;
}
