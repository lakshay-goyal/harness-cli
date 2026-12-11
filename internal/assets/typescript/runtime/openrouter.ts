// Generated projects call models through OpenRouter with the user's own key, the one `forge login` saved in the
// forge folder (ADR 0008). There is no shared key and no environment variable that holds one.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { LlmConfigurationError } from "./errors.ts";

export const openRouterBaseUrl = "https://openrouter.ai/api";
export const credentialsFileName = "credentials.json";
export const credentialsSchemaVersion = 1;
export const notLoggedInMessage = "live mode needs your OpenRouter API key: run `forge login` in the project folder";

const anthropicModelPrefix = "claude-";
const openRouterAnthropicOrg = "anthropic/";
const snapshotDatePattern = /^\d{8}$/;
const versionNumberPattern = /^\d+$/;

/** Reads a whole text file; tests pass a fake. */
export type ReadTextFile = (path: string) => string;

/** Returns the key saved in <forgeDirectory>/credentials.json. Throws LlmConfigurationError("missing_api_key") when
 * there is none or the file cannot be used; the message never holds the file's content. */
export function readSavedOpenRouterApiKey(forgeDirectory: string, readTextFile: ReadTextFile = readUtf8File): string {
  let text: string;
  try {
    text = readTextFile(join(forgeDirectory, credentialsFileName));
  } catch {
    throw new LlmConfigurationError("missing_api_key", notLoggedInMessage);
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw new LlmConfigurationError("missing_api_key", notLoggedInMessage);
  }
  return savedKeyOf(parsed);
}

// savedKeyOf returns the key of a parsed credentials file of the known version, or throws missing_api_key.
function savedKeyOf(parsed: unknown): string {
  if (typeof parsed !== "object" || parsed === null) {
    throw new LlmConfigurationError("missing_api_key", notLoggedInMessage);
  }
  const credentials = parsed as { schema_version?: unknown; openrouter_api_key?: unknown };
  const apiKey = credentials.openrouter_api_key;
  if (credentials.schema_version !== credentialsSchemaVersion || typeof apiKey !== "string" || apiKey.trim() === "") {
    throw new LlmConfigurationError("missing_api_key", notLoggedInMessage);
  }
  return apiKey;
}

// readUtf8File is the default ReadTextFile.
function readUtf8File(path: string): string {
  return readFileSync(path, "utf8");
}

/** Turns a Forge model id into an OpenRouter id: claude-opus-5-5 → anthropic/claude-opus-5.5. An id with a "/"
 * is already an OpenRouter id; any other id is kept. The same rule as Forge's Go side (openrouteradapters). */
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
