// sdk_loader.ts — the only file that names the Agent SDK package. It loads it with import(), so
// --check and every test run without any npm package installed. It also points the SDK at OpenRouter with the
// user's own key, the one `forge login` saved in the forge folder (ADR 0008); there is no shared key.
import { readFileSync } from "node:fs";
import { join } from "node:path";

import { AgentSetupError } from "./agent_types.ts";
import type { AgentSdkModule } from "./agent_types.ts";

// agentSdkPackageName is the package the compiled project runs on.
export const agentSdkPackageName = "@anthropic-ai/claude-agent-sdk";

// loadAgentSdk loads the SDK. A package that cannot be loaded is a setup error with the install hint.
// The package name can be given so a test can try a package that does not exist.
export async function loadAgentSdk(packageName: string = agentSdkPackageName): Promise<AgentSdkModule> {
  try {
    return (await import(packageName)) as AgentSdkModule;
  } catch {
    throw new AgentSetupError(`${agentSdkPackageName} is not installed; run npm install`);
  }
}

export const openRouterBaseUrl = "https://openrouter.ai/api";
// openRouterKeyVariable is where the Agent SDK reads the bearer token; run_agent redacts its value from records.
export const openRouterKeyVariable = "ANTHROPIC_AUTH_TOKEN";
export const notLoggedInMessage = "the agent needs your OpenRouter API key: run `forge login` in the project folder";

const baseUrlVariable = "ANTHROPIC_BASE_URL";
const anthropicApiKeyVariable = "ANTHROPIC_API_KEY";
// The SDK switches to Bedrock or Vertex when these are set; they are blanked so calls always go to OpenRouter.
const providerSwitchVariables = ["CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX"];
// The SDK asks a model for a terminal title. Nobody sees it here, but it costs money, so it is switched off.
const disableTitleVariable = "CLAUDE_CODE_DISABLE_TERMINAL_TITLE";
const credentialsFileName = "credentials.json";
const credentialsSchemaVersion = 1;
const anthropicModelPrefix = "claude-";
const openRouterAnthropicOrg = "anthropic/";
const snapshotDatePattern = /^\d{8}$/;
const versionNumberPattern = /^\d+$/;

// ReadTextFile reads a whole text file; tests pass a fake.
export type ReadTextFile = (path: string) => string;

// readSavedOpenRouterApiKey returns the key in <forgeDirectory>/credentials.json, or throws AgentSetupError.
// The error never holds the file's content.
export function readSavedOpenRouterApiKey(forgeDirectory: string, readTextFile: ReadTextFile = readUtf8File): string {
  let parsed: unknown;
  try {
    parsed = JSON.parse(readTextFile(join(forgeDirectory, credentialsFileName)));
  } catch {
    throw new AgentSetupError(notLoggedInMessage);
  }
  const credentials = (typeof parsed === "object" && parsed !== null ? parsed : {}) as { schema_version?: unknown; openrouter_api_key?: unknown };
  const apiKey = credentials.openrouter_api_key;
  if (credentials.schema_version !== credentialsSchemaVersion || typeof apiKey !== "string" || apiKey.trim() === "") {
    throw new AgentSetupError(notLoggedInMessage);
  }
  return apiKey;
}

// pointSdkAtOpenRouter sets the variables the Agent SDK reads, in the environment it starts its process with.
// ANTHROPIC_API_KEY is blanked so a key left in the user's shell is never sent to Anthropic instead, and the Bedrock
// and Vertex switches so no shell setting sends calls around OpenRouter. The SDK's own title call is switched off.
export function pointSdkAtOpenRouter(environment: Record<string, string | undefined>, apiKey: string): void {
  environment[baseUrlVariable] = openRouterBaseUrl;
  environment[openRouterKeyVariable] = apiKey;
  environment[anthropicApiKeyVariable] = "";
  for (const variable of providerSwitchVariables) {
    environment[variable] = "";
  }
  environment[disableTitleVariable] = "1";
}

// toOpenRouterModel turns a Forge model id into an OpenRouter id: claude-opus-5-5 → anthropic/claude-opus-5.5.
// An id with a "/" is already an OpenRouter id; any other id is kept. The same rule as Forge's Go side.
export function toOpenRouterModel(model: string): string {
  const trimmedModel = model.trim();
  if (trimmedModel === "" || trimmedModel.includes("/") || !trimmedModel.startsWith(anthropicModelPrefix)) {
    return trimmedModel;
  }
  return openRouterAnthropicOrg + dottedVersion(trimmedModel);
}

// dottedVersion drops a snapshot date and joins a two-number version with a dot.
function dottedVersion(model: string): string {
  let parts = model.split("-");
  if (snapshotDatePattern.test(parts[parts.length - 1]!)) {
    parts = parts.slice(0, -1);
  }
  if (parts.length < 3) {
    return parts.join("-");
  }
  const majorVersion = parts[parts.length - 2]!;
  const minorVersion = parts[parts.length - 1]!;
  if (!versionNumberPattern.test(majorVersion) || !versionNumberPattern.test(minorVersion)) {
    return parts.join("-");
  }
  return `${parts.slice(0, -2).join("-")}-${majorVersion}.${minorVersion}`;
}

// readUtf8File is the default ReadTextFile.
function readUtf8File(path: string): string {
  return readFileSync(path, "utf8");
}
