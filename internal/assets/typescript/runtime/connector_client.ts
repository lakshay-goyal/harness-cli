// connector_client.ts is how a generated workflow talks to the outside world (spec S27 §4.5).
// A ConnectorClient calls one operation of one connector. Two clients exist:
//   - the fixture client answers from a fixture file, for tests and evals, and never leaves the process;
//   - the MCP client starts the connector's MCP server and calls its tools, only in live mode (D14).
// The MCP SDK is an npm package of the generated project, so it is loaded with a dynamic import only when needed.

import { canonicalJson, errorOptions, isBlankText, isJsonObject, isJsonValue } from "./ledger.ts";

// ConnectorCallOptions are the extras a caller may pass with a call.
export interface ConnectorCallOptions {
  idempotencyKey?: string;
}

// ConnectorClient calls the operations of one connector.
export interface ConnectorClient {
  readonly name: string;
  call(operation: string, input: unknown, options?: ConnectorCallOptions): Promise<unknown>;
  close(): Promise<void>;
}

// ConnectorCallKind says how a call failed.
export type ConnectorCallKind = "status" | "timeout" | "malformed" | "tool_error" | "invalid_input";

// ConnectorCallErrorDetails is what a ConnectorCallError is built from.
export interface ConnectorCallErrorDetails {
  connector: string;
  operation: string;
  kind: ConnectorCallKind;
  status?: number;
  retryAfterSeconds?: number;
  cause?: unknown;
}

// ConnectorCallError is thrown when a connector call fails. Its message never holds a response body or tool text.
export class ConnectorCallError extends Error {
  readonly code = "connector_call_failed";
  readonly connector: string;
  readonly operation: string;
  readonly kind: ConnectorCallKind;
  readonly status: number | undefined;
  readonly retryAfterSeconds: number | undefined;

  constructor(details: ConnectorCallErrorDetails) {
    super(`${details.connector}.${details.operation} failed: ${describeCallFailure(details)}`, errorOptions(details.cause));
    this.name = "ConnectorCallError";
    this.connector = details.connector;
    this.operation = details.operation;
    this.kind = details.kind;
    this.status = details.status;
    this.retryAfterSeconds = details.retryAfterSeconds;
  }
}

// describeCallFailure says in a few words how a call failed, for example "status 429".
function describeCallFailure(details: ConnectorCallErrorDetails): string {
  if (details.kind === "status") {
    return `status ${details.status}`;
  }
  if (details.kind === "tool_error") {
    return "the tool reported an error";
  }
  if (details.kind === "invalid_input") {
    return "the input is not a JSON object";
  }
  if (details.kind === "malformed") {
    return "malformed response";
  }
  return "timeout";
}

// ConnectorConfigurationReason says why a connector client could not be built.
export type ConnectorConfigurationReason = "not_live" | "sdk_missing" | "invalid_command";

// ConnectorConfigurationError is thrown when a connector client cannot be built.
export class ConnectorConfigurationError extends Error {
  readonly code = "connector_not_configured";
  readonly reason: ConnectorConfigurationReason;

  constructor(reason: ConnectorConfigurationReason, message: string, cause?: unknown) {
    super(message, errorOptions(cause));
    this.name = "ConnectorConfigurationError";
    this.reason = reason;
  }
}

// ConnectorFixtureReason says why the fixture client could not answer.
export type ConnectorFixtureReason = "exhausted" | "input_mismatch" | "unsupported_version" | "invalid_fixture";

// ConnectorFixtureErrorDetails is what a ConnectorFixtureError is built from.
export interface ConnectorFixtureErrorDetails {
  connector: string;
  operation: string;
  reason: ConnectorFixtureReason;
}

// ConnectorFixtureError is thrown when a fixture file is bad or has no fixture for a call (fail closed).
export class ConnectorFixtureError extends Error {
  readonly code = "connector_fixture_error";
  readonly connector: string;
  readonly operation: string;
  readonly reason: ConnectorFixtureReason;

  constructor(details: ConnectorFixtureErrorDetails) {
    super(`connector fixture ${details.connector}.${details.operation}: ${details.reason.replaceAll("_", " ")}`);
    this.name = "ConnectorFixtureError";
    this.connector = details.connector;
    this.operation = details.operation;
    this.reason = details.reason;
  }
}

// ConnectorFixture is one canned answer for one operation.
export interface ConnectorFixture {
  operation: string;
  input?: unknown;
  result?: unknown;
  failure?: { status: number; retry_after_seconds?: number } | { timeout: true } | { malformed: true };
  repeat?: boolean;
}

// ConnectorFixtureFile is a parsed fixture file for one connector.
export interface ConnectorFixtureFile {
  schema_version: 1;
  connector: string;
  calls: ConnectorFixture[];
}

// FixtureCall is one call the fixture client received.
export interface FixtureCall {
  operation: string;
  input: unknown;
  idempotencyKey: string | undefined;
}

// FixtureConnectorClient is a ConnectorClient that also lists every call it received.
export interface FixtureConnectorClient extends ConnectorClient {
  readonly calls: FixtureCall[];
}

// fixtureSchemaVersion is the only fixture file version this module reads.
const fixtureSchemaVersion = 1;

// createFixtureConnectorClient checks a fixture file and returns a client that answers from it (R25–R27).
export function createFixtureConnectorClient(fixtureFile: ConnectorFixtureFile): FixtureConnectorClient {
  requireValidFixtureFile(fixtureFile);
  return new FixtureConnector(fixtureFile);
}

// FixtureConnector answers each call with the next unused fixture for its operation.
class FixtureConnector implements FixtureConnectorClient {
  readonly name: string;
  readonly calls: FixtureCall[];
  private readonly fixtures: ConnectorFixture[];
  private readonly usedFixtures: boolean[];

  constructor(fixtureFile: ConnectorFixtureFile) {
    this.name = fixtureFile.connector;
    this.calls = [];
    this.fixtures = fixtureFile.calls;
    this.usedFixtures = fixtureFile.calls.map(() => false);
  }

  // call records the call, picks the fixture, and returns its result or throws its failure.
  async call(operation: string, input: unknown, options?: ConnectorCallOptions): Promise<unknown> {
    // 1. Record the call with a copy of the input, so later changes by the caller do not change the record.
    this.calls.push({ operation, input: structuredClone(input), idempotencyKey: options?.idempotencyKey });
    // 2. Take the next unused fixture for the operation; none left fails closed.
    const fixture = this.takeNextFixture(operation, input);
    // 3. Answer with the fixture's failure or its result.
    if (fixture.failure !== undefined) {
      throw fixtureFailureError(this.name, operation, fixture.failure);
    }
    return structuredClone(fixture.result);
  }

  // takeNextFixture finds the first unused fixture for the operation, checks its input and marks it used.
  private takeNextFixture(operation: string, input: unknown): ConnectorFixture {
    const fixtureIndex = this.findUnusedFixtureIndex(operation);
    if (fixtureIndex === -1) {
      throw new ConnectorFixtureError({ connector: this.name, operation, reason: "exhausted" });
    }
    const fixture = this.fixtures[fixtureIndex];
    if (fixture.input !== undefined && canonicalJson(fixture.input) !== canonicalJson(input)) {
      throw new ConnectorFixtureError({ connector: this.name, operation, reason: "input_mismatch" });
    }
    if (fixture.repeat !== true) {
      this.usedFixtures[fixtureIndex] = true;
    }
    return fixture;
  }

  // findUnusedFixtureIndex returns the index of the first unused fixture for the operation, or -1.
  private findUnusedFixtureIndex(operation: string): number {
    for (let index = 0; index < this.fixtures.length; index += 1) {
      if (this.fixtures[index].operation === operation && !this.usedFixtures[index]) {
        return index;
      }
    }
    return -1;
  }

  // close has nothing to release for a fixture client.
  async close(): Promise<void> {}
}

// fixtureFailureError turns a fixture's failure into the ConnectorCallError a real connector would throw.
function fixtureFailureError(connector: string, operation: string, failure: NonNullable<ConnectorFixture["failure"]>): ConnectorCallError {
  if ("status" in failure) {
    return new ConnectorCallError({ connector, operation, kind: "status", status: failure.status, retryAfterSeconds: failure.retry_after_seconds });
  }
  if ("timeout" in failure) {
    return new ConnectorCallError({ connector, operation, kind: "timeout" });
  }
  return new ConnectorCallError({ connector, operation, kind: "malformed" });
}

// requireValidFixtureFile throws ConnectorFixtureError unless the file is a version 1 fixture file with valid calls.
function requireValidFixtureFile(fixtureFile: ConnectorFixtureFile): void {
  if (!isJsonObject(fixtureFile)) {
    throw new ConnectorFixtureError({ connector: "", operation: "", reason: "invalid_fixture" });
  }
  const connector = typeof fixtureFile.connector === "string" ? fixtureFile.connector : "";
  if (fixtureFile.schema_version !== fixtureSchemaVersion) {
    throw new ConnectorFixtureError({ connector, operation: "", reason: "unsupported_version" });
  }
  if (isBlankText(fixtureFile.connector) || !Array.isArray(fixtureFile.calls)) {
    throw new ConnectorFixtureError({ connector, operation: "", reason: "invalid_fixture" });
  }
  for (const fixture of fixtureFile.calls) {
    if (!isValidFixture(fixture)) {
      const operation = isJsonObject(fixture) && typeof fixture.operation === "string" ? fixture.operation : "";
      throw new ConnectorFixtureError({ connector, operation, reason: "invalid_fixture" });
    }
  }
}

// isValidFixture reports whether one fixture has an operation, at most one of result and failure, and a known failure form.
function isValidFixture(fixture: unknown): boolean {
  if (!isJsonObject(fixture) || isBlankText(fixture.operation)) {
    return false;
  }
  if (fixture.repeat !== undefined && typeof fixture.repeat !== "boolean") {
    return false;
  }
  if (fixture.failure === undefined) {
    return true;
  }
  return fixture.result === undefined && isKnownFailureForm(fixture.failure);
}

// isKnownFailureForm reports whether a failure is { status, retry_after_seconds? }, { timeout: true } or { malformed: true }.
function isKnownFailureForm(failure: unknown): boolean {
  if (!isJsonObject(failure)) {
    return false;
  }
  if ("status" in failure) {
    const retryAfter = failure.retry_after_seconds;
    const retryAfterIsValid = retryAfter === undefined || (typeof retryAfter === "number" && Number.isFinite(retryAfter) && retryAfter >= 0);
    return Number.isInteger(failure.status) && retryAfterIsValid;
  }
  return failure.timeout === true || failure.malformed === true;
}

// mcpClientPackage is the npm package that holds the MCP Client class (D14).
export const mcpClientPackage = "@modelcontextprotocol/client";

// mcpStdioTransportPackage is the npm package that holds the stdio transport (D14).
export const mcpStdioTransportPackage = "@modelcontextprotocol/client/stdio";

// mcpSdkMissingMessage tells the user how to get the MCP package.
const mcpSdkMissingMessage = `live mode needs the npm package ${mcpClientPackage} in the generated project; run npm install`;

// McpClientInstance is the part of the MCP Client this module uses.
export interface McpClientInstance {
  connect(transport: unknown): Promise<void>;
  callTool(request: { name: string; arguments: Record<string, unknown> }): Promise<{ content?: unknown[]; isError?: boolean }>;
  close(): Promise<void>;
}

// McpSdkModules are the two MCP SDK classes this module needs.
export interface McpSdkModules {
  Client: new (info: { name: string; version: string }) => McpClientInstance;
  StdioClientTransport: new (options: { command: string; args: string[] }) => unknown;
}

// McpConnectorOptions say which MCP server to start and how to load the SDK.
export interface McpConnectorOptions {
  name: string;
  mode: string;
  command: string;
  args: string[];
  clientVersion: string;
  loadSdk?: () => Promise<McpSdkModules>;
}

// createMcpConnectorClient starts the connector's MCP server and connects to it (R28, R29). Live mode only.
export async function createMcpConnectorClient(options: McpConnectorOptions): Promise<ConnectorClient> {
  // 1. Only live mode may reach the outside world; refuse before loading anything.
  if (options.mode !== "live") {
    throw new ConnectorConfigurationError("not_live", `connector ${options.name}: the MCP client only runs in live mode`);
  }
  // 2. A blank command cannot start a server.
  if (isBlankText(options.command)) {
    throw new ConnectorConfigurationError("invalid_command", `connector ${options.name}: the MCP server command is blank`);
  }
  // 3. Load the MCP SDK now, and only now.
  const sdk = await loadMcpSdk(options.loadSdk ?? importMcpSdkPackages);
  // 4. Start the server over stdio and connect a client to it.
  const transport = new sdk.StdioClientTransport({ command: options.command, args: options.args });
  const client = new sdk.Client({ name: `forge-workflow-${options.name}`, version: options.clientVersion });
  await connectOrClose(client, transport);
  // 5. Hand back a client whose calls are tool calls.
  return new McpConnector(options.name, client);
}

// loadMcpSdk runs the loader and turns a load failure into sdk_missing with the install hint.
async function loadMcpSdk(loadSdk: () => Promise<McpSdkModules>): Promise<McpSdkModules> {
  try {
    return await loadSdk();
  } catch (cause) {
    throw new ConnectorConfigurationError("sdk_missing", mcpSdkMissingMessage, cause);
  }
}

// importMcpSdkPackages imports the two MCP packages and takes the classes this module needs.
async function importMcpSdkPackages(): Promise<McpSdkModules> {
  const clientModule = await import(mcpClientPackage);
  const stdioModule = await import(mcpStdioTransportPackage);
  return { Client: clientModule.Client, StdioClientTransport: stdioModule.StdioClientTransport };
}

// connectOrClose connects the client; when that fails it closes the half-started client and rethrows the connect error.
async function connectOrClose(client: McpClientInstance, transport: unknown): Promise<void> {
  try {
    await client.connect(transport);
  } catch (connectError) {
    await closeAfterFailedConnect(client);
    throw connectError;
  }
}

// closeAfterFailedConnect closes a client whose connect failed. The connect error is the one the caller needs,
// so a second failure while closing is not thrown over it.
async function closeAfterFailedConnect(client: McpClientInstance): Promise<void> {
  try {
    await client.close();
  } catch {
    // The connect error is rethrown by the caller; the close error adds nothing the user can act on.
  }
}

// McpConnector is a ConnectorClient whose operations are MCP tools.
class McpConnector implements ConnectorClient {
  readonly name: string;
  private readonly client: McpClientInstance;

  constructor(name: string, client: McpClientInstance) {
    this.name = name;
    this.client = client;
  }

  // call sends the input as the tool's arguments. A tool result marked isError becomes tool_error,
  // without the tool's text, which may hold details that must not reach logs.
  // The idempotency key is not sent in v1 (R28 sends only name and arguments): an MCP server cannot
  // de-duplicate by it, so after an ambiguous failure the store's `unresolved` stop is what prevents a double post.
  async call(operation: string, input: unknown): Promise<unknown> {
    if (!isPlainJsonObject(input)) {
      throw new ConnectorCallError({ connector: this.name, operation, kind: "invalid_input" });
    }
    const result = await this.client.callTool({ name: operation, arguments: input });
    if (result.isError === true) {
      throw new ConnectorCallError({ connector: this.name, operation, kind: "tool_error" });
    }
    return result;
  }

  // close stops the client and its server.
  async close(): Promise<void> {
    await this.client.close();
  }
}

// isPlainJsonObject reports whether a value is a plain object (not null, not an array, not a class instance)
// that can be written as JSON (no BigInt, no circular reference), so the SDK never fails half-way through sending it.
function isPlainJsonObject(value: unknown): value is Record<string, unknown> {
  if (!isJsonObject(value)) {
    return false;
  }
  const prototype = Object.getPrototypeOf(value);
  if (prototype !== Object.prototype && prototype !== null) {
    return false;
  }
  return isJsonValue(value);
}
