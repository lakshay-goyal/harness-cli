// sdk_loader.ts is the only place that imports @anthropic-ai/claude-agent-sdk (spec R25, D03).
// It loads the package lazily at start-up. When the package is missing or incomplete, the host still runs,
// announces no agent capabilities, and says why on stderr.

import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import type { QueryOptions, SdkMessage } from "./sdk_types.ts";

// sdkPackageName is the npm name of the Claude Agent SDK.
const sdkPackageName = "@anthropic-ai/claude-agent-sdk";

// AgentSdk is everything the host uses from the SDK. Tests pass a fake with the same shape.
export type AgentSdk = {
  version: string;
  query(input: { prompt: string; options: QueryOptions }): AsyncIterable<SdkMessage>;
  forkSession(sessionId: string, options: { dir?: string }): Promise<{ sessionId: string }>;
  tool?: (name: string, description: string, inputSchema: unknown, handler: (args: Record<string, unknown>) => Promise<unknown>) => unknown;
  createSdkMcpServer?: (options: { name: string; version?: string; tools: unknown[] }) => unknown;
};

// SdkUnavailableCode says why the SDK did not load. It uses codes only, never a local path or error text.
export type SdkUnavailableCode = "sdk_not_installed" | "sdk_incomplete";

// AgentSdkLoad is the loaded SDK, or null with the reason and code it did not load.
export type AgentSdkLoad = { sdk: AgentSdk } | { sdk: null; reason: string; code?: SdkUnavailableCode };

// SdkModule is the part of the SDK module the loader checks for.
type SdkModule = { query?: unknown; forkSession?: unknown; tool?: unknown; createSdkMcpServer?: unknown };

// loadAgentSdk imports the SDK as installed under <packageRoot>/node_modules (never from the working directory)
// and checks that it exports query and forkSession. It never throws.
export async function loadAgentSdk(packageRoot: string): Promise<AgentSdkLoad> {
  let entryPath: string;
  try {
    const requireFromPackage = createRequire(join(packageRoot, "package.json"));
    entryPath = requireFromPackage.resolve(sdkPackageName);
  } catch (error) {
    return { sdk: null, reason: `cannot find ${sdkPackageName}: ${errorText(error)}`, code: "sdk_not_installed" };
  }
  let sdkModule: SdkModule;
  try {
    sdkModule = (await import(pathToFileURL(entryPath).href)) as SdkModule;
  } catch (error) {
    return { sdk: null, reason: `cannot import ${sdkPackageName}: ${errorText(error)}`, code: "sdk_incomplete" };
  }
  if (typeof sdkModule.query !== "function" || typeof sdkModule.forkSession !== "function") {
    return { sdk: null, reason: `${sdkPackageName} does not export query and forkSession functions`, code: "sdk_incomplete" };
  }
  return { sdk: wrapSdkModule(sdkModule, readSdkVersion(packageRoot)) };
}

// wrapSdkModule turns the imported module into an AgentSdk.
function wrapSdkModule(sdkModule: SdkModule, version: string): AgentSdk {
  const query = sdkModule.query as AgentSdk["query"];
  const forkSession = sdkModule.forkSession as AgentSdk["forkSession"];
  const sdk: AgentSdk = {
    version,
    query: (input) => query(input),
    forkSession: (sessionId, options) => forkSession(sessionId, options),
  };
  if (typeof sdkModule.tool === "function") {
    sdk.tool = (sdkModule.tool as NonNullable<AgentSdk["tool"]>).bind(sdkModule);
  }
  if (typeof sdkModule.createSdkMcpServer === "function") {
    sdk.createSdkMcpServer = (sdkModule.createSdkMcpServer as NonNullable<AgentSdk["createSdkMcpServer"]>).bind(sdkModule);
  }
  return sdk;
}

// readSdkVersion reads "version" from the installed package.json; anything unreadable gives "".
function readSdkVersion(packageRoot: string): string {
  const packageJsonPath = join(packageRoot, "node_modules", ...sdkPackageName.split("/"), "package.json");
  try {
    const packageJson = JSON.parse(readFileSync(packageJsonPath, "utf8")) as { version?: unknown };
    return typeof packageJson.version === "string" ? packageJson.version : "";
  } catch {
    return "";
  }
}

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
