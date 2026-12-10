// fixture_mcp_server.ts — a stdio MCP server that answers from a fixture file, so an eval never starts a live connector
// (spec S58 R40). It follows S27's fixture rules: the next unused fixture of the operation, repeat: true is never used up,
// no fixture left, an input that differs, or a failure fixture gives a tool error result.
// Only `node src/forge/fixture_mcp_server.ts <connector> <fixture file>` loads the MCP package; importing this file does not.
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

// FixtureCall is one scripted call of a fixture file.
interface FixtureCall { operation: string; input?: unknown; result?: unknown; failure?: Record<string, unknown>; repeat?: boolean }

// FixtureFile is a fixture file of one connector.
export interface FixtureFile { schema_version: 1; connector: string; calls: FixtureCall[] }

// FixtureAnswer is what a tool call gets back.
export interface FixtureAnswer { isError: boolean; text: string }

// FixtureAnswerer answers calls from a fixture file.
export interface FixtureAnswerer {
  answer(operation: string, input: unknown): FixtureAnswer;
  operations(): string[];
}

// The failure forms S27 knows: a status (with retry_after_seconds), a timeout, a malformed answer.
const knownFailureKeys = ["status", "timeout", "malformed"];

// createFixtureAnswerer checks the fixture file and returns an answerer. A bad file throws an Error.
export function createFixtureAnswerer(fixtureFile: FixtureFile): FixtureAnswerer {
  requireValidFixtureFile(fixtureFile);
  const usedCalls = fixtureFile.calls.map(() => false);
  return {
    answer(operation: string, input: unknown): FixtureAnswer {
      const callIndex = fixtureFile.calls.findIndex((call, index) => call.operation === operation && !usedCalls[index]);
      if (callIndex === -1) {
        return toolError(`no fixture left for ${operation}`);
      }
      const call = fixtureFile.calls[callIndex];
      if (call.input !== undefined && canonicalJson(call.input) !== canonicalJson(input ?? {})) {
        return toolError(`the input of ${operation} differs from its fixture`);
      }
      if (call.repeat !== true) {
        usedCalls[callIndex] = true;
      }
      if (call.failure !== undefined) {
        return toolError(`fixture failure for ${operation}: ${JSON.stringify(call.failure)}`);
      }
      return { isError: false, text: JSON.stringify(call.result ?? null) };
    },
    operations(): string[] {
      return [...new Set(fixtureFile.calls.map((call) => call.operation))];
    },
  };
}

// toolError builds an error answer.
function toolError(text: string): FixtureAnswer {
  return { isError: true, text };
}

// requireValidFixtureFile throws unless the file is a version 1 fixture file with valid calls.
function requireValidFixtureFile(fixtureFile: unknown): void {
  if (typeof fixtureFile !== "object" || fixtureFile === null) {
    throw new Error("fixture file must be a JSON object");
  }
  const file = fixtureFile as Record<string, unknown>;
  if (file.schema_version !== 1) {
    throw new Error("fixture file schema_version must be 1");
  }
  if (!Array.isArray(file.calls)) {
    throw new Error("fixture file calls must be a list");
  }
  for (const call of file.calls) {
    requireValidCall(call);
  }
}

// requireValidCall throws unless one call has an operation, at most one of result and failure, and a known failure form.
function requireValidCall(call: unknown): void {
  if (typeof call !== "object" || call === null) {
    throw new Error("a fixture call must be a JSON object");
  }
  const fixtureCall = call as Record<string, unknown>;
  if (typeof fixtureCall.operation !== "string" || fixtureCall.operation === "") {
    throw new Error("a fixture call needs an operation");
  }
  if (fixtureCall.result !== undefined && fixtureCall.failure !== undefined) {
    throw new Error(`fixture call ${fixtureCall.operation} has both a result and a failure`);
  }
  if (fixtureCall.failure !== undefined && !hasKnownFailureForm(fixtureCall.failure)) {
    throw new Error(`fixture call ${fixtureCall.operation} has an unknown failure`);
  }
}

// hasKnownFailureForm reports whether a failure is {status}, {timeout} or {malformed}.
function hasKnownFailureForm(failure: unknown): boolean {
  if (typeof failure !== "object" || failure === null || Array.isArray(failure)) {
    return false;
  }
  return knownFailureKeys.some((key) => key in failure);
}

// canonicalJson writes a value as JSON with sorted object keys, so equal inputs compare equal.
function canonicalJson(value: unknown): string {
  if (Array.isArray(value)) {
    return `[${value.map((item) => canonicalJson(item)).join(",")}]`;
  }
  if (typeof value === "object" && value !== null) {
    const entries = Object.entries(value).sort(([left], [right]) => (left < right ? -1 : left > right ? 1 : 0));
    return `{${entries.map(([key, item]) => `${JSON.stringify(key)}:${canonicalJson(item)}`).join(",")}}`;
  }
  return JSON.stringify(value) ?? "null";
}

// runFixtureServer starts the stdio MCP server. The MCP package is loaded here and only here.
async function runFixtureServer(connectorName: string, fixturePath: string): Promise<void> {
  const answerer = createFixtureAnswerer(JSON.parse(readFileSync(fixturePath, "utf8")) as FixtureFile);
  const { Server } = await import("@modelcontextprotocol/sdk/server/index.js");
  const { StdioServerTransport } = await import("@modelcontextprotocol/sdk/server/stdio.js");
  const { CallToolRequestSchema, ListToolsRequestSchema } = await import("@modelcontextprotocol/sdk/types.js");
  const server = new Server({ name: connectorName, version: "0.0.0" }, { capabilities: { tools: {} } });
  server.setRequestHandler(ListToolsRequestSchema, async () => ({
    tools: answerer.operations().map((operation) => ({ name: operation, description: `fixture answer for ${operation}`, inputSchema: { type: "object", additionalProperties: true } })),
  }));
  server.setRequestHandler(CallToolRequestSchema, async (request: { params: { name: string; arguments?: unknown } }) => {
    const answer = answerer.answer(request.params.name, request.params.arguments);
    return { isError: answer.isError, content: [{ type: "text", text: answer.text }] };
  });
  await server.connect(new StdioServerTransport());
}

// Start the server only when this file is the program node was started with.
const startedFile = process.argv[1];
if (startedFile !== undefined && import.meta.url === pathToFileURL(startedFile).href) {
  runFixtureServer(String(process.argv[2]), String(process.argv[3])).catch((cause: unknown) => {
    process.stderr.write(`fixture server failed: ${cause instanceof Error ? cause.message : String(cause)}\n`);
    process.exit(1);
  });
}
