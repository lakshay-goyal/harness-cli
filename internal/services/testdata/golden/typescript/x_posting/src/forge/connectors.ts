// connectors.ts starts the MCP servers a live run talks to (spec S34 §4.9, Q05). connectors.json at the project
// root says how to start each one: {"schema_version": 1, "connectors": {"x": {"command": "npx", "args": [...]}}}.
// No environment is passed to the servers beyond what the process already has (S27 Q06).

import { readFileSync } from "node:fs";
import { join } from "node:path";

import { createMcpConnectorClient } from "../runtime/connector_client.ts";
import type { ConnectorClient } from "../runtime/connector_client.ts";
import { EffectGate } from "../runtime/effect_gate.ts";
import type { EffectRequest, EffectResult } from "../runtime/effect_gate.ts";
import { isJsonObject } from "../runtime/ledger.ts";
import type { ConnectorRegistry } from "./node_context.ts";
import { WorkflowError } from "./workflow_errors.ts";

// connectorsFileName is the file at the project root that says how to start each connector.
const connectorsFileName = "connectors.json";

// registryErrorNode is the node id of a connector error raised before any node is known.
const registryErrorNode = "connectors";

// ConnectorStart says how to start one MCP server.
interface ConnectorStart {
  command: string;
  args: string[];
}

// LiveConnectorRegistry is a ConnectorRegistry that can also close every client it started.
export interface LiveConnectorRegistry extends ConnectorRegistry {
  closeAll(): Promise<void>;
}

// loadLiveConnectors returns a registry that reads connectors.json on first use and starts each client once.
export function loadLiveConnectors(projectDirectory: string, version: string): LiveConnectorRegistry {
  const startedClients = new Map<string, ConnectorClient>();
  let starts: Record<string, unknown> | undefined = undefined;
  return {
    get: async (name: string): Promise<ConnectorClient> => {
      const started = startedClients.get(name);
      if (started !== undefined) {
        return started;
      }
      starts = starts ?? readConnectorStarts(projectDirectory);
      const start = requireConnectorStart(starts, name);
      const client = await createMcpConnectorClient({ name, mode: "live", command: start.command, args: start.args, clientVersion: version });
      startedClients.set(name, client);
      return client;
    },
    closeAll: async (): Promise<void> => {
      for (const client of startedClients.values()) {
        await client.close();
      }
    },
  };
}

// readConnectorStarts reads the connectors object of connectors.json.
function readConnectorStarts(projectDirectory: string): Record<string, unknown> {
  const path = join(projectDirectory, connectorsFileName);
  let parsed: unknown;
  try {
    parsed = JSON.parse(readFileSync(path, "utf8"));
  } catch (cause) {
    throw new WorkflowError("connector_not_configured", registryErrorNode, `cannot read ${connectorsFileName}; copy connectors.example.json and fill it in`, cause);
  }
  if (!isJsonObject(parsed) || parsed.schema_version !== 1 || !isJsonObject(parsed.connectors)) {
    throw new WorkflowError("connector_not_configured", registryErrorNode, `${connectorsFileName} must hold schema_version 1 and a connectors object`);
  }
  return parsed.connectors;
}

// requireConnectorStart returns the start command of one connector, or throws connector_not_configured.
function requireConnectorStart(starts: Record<string, unknown>, name: string): ConnectorStart {
  const start = starts[name];
  if (!isJsonObject(start) || typeof start.command !== "string" || !Array.isArray(start.args)) {
    throw new WorkflowError("connector_not_configured", registryErrorNode, `connector ${name} has no command in ${connectorsFileName}`);
  }
  return { command: start.command, args: start.args.map((argument) => String(argument)) };
}

// unusedConnector satisfies EffectGate's live constructor; LiveEffectGate never sends through it.
const unusedConnector: ConnectorClient = {
  name: "forge-live-effect-gate",
  call: async () => {
    throw new Error("the live effect gate sends every write through a per-connector gate");
  },
  close: async () => {},
};

// LiveEffectGate is the live gate of a whole workflow: a live EffectGate holds one connector, so each write
// goes through a live EffectGate built for the connector that write names.
export class LiveEffectGate extends EffectGate {
  private readonly registry: ConnectorRegistry;
  private readonly clock: () => Date;

  constructor(registry: ConnectorRegistry, now: () => Date) {
    super({ mode: "live", now, connector: unusedConnector });
    this.registry = registry;
    this.clock = now;
  }

  // perform sends the write once through a live gate for its own connector.
  async perform(request: EffectRequest): Promise<EffectResult> {
    const connector = await this.registry.get(request.connector);
    const gate = new EffectGate({ mode: "live", now: this.clock, connector });
    return gate.perform(request);
  }
}
