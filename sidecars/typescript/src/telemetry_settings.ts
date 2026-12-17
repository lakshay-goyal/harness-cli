// telemetry_settings.ts answers one question: is the telemetry of the SDK's child process unused, so that Forge may listen
// to it for one run? Telemetry that the user or an administrator set up comes first. Forge must not switch it on, send it
// somewhere else or take it away. When a place cannot be read, the answer is no, and the cost of helper calls is an
// estimate. The places are the ones Claude Code 2.1 reads although Forge loads no settings files for it.

import { lstatSync, readdirSync, readFileSync } from "node:fs";
import { homedir, release } from "node:os";
import { isAbsolute, join } from "node:path";
import { isPlainObject } from "./json_rpc.ts";

// telemetryNamePattern finds the variables of telemetry, and a proxy, which could carry the telemetry away from this
// computer.
const telemetryNamePattern = /^((ANT_)?OTEL_.*|CLAUDE_CODE_ENABLE_TELEMETRY|CLAUDE_CODE_ENHANCED_TELEMETRY_BETA|BETA_TRACING_ENDPOINT|ENABLE_BETA_TRACING_DETAILED|HTTPS?_PROXY|ALL_PROXY)$/i;
// programSettings name a program that makes settings or telemetry headers. Forge does not run it, so it cannot know.
const programSettings = ["policyHelper", "otelHeadersHelper"];
// devicePolicyFile is the policy a company's device management puts on a Mac.
const devicePolicyFile = "com.anthropic.claudecode.plist";
// serverSettingsFiles are Claude Code's copies of settings that a server sent. The server can have newer ones.
const serverSettingsFiles = ["remote-settings.json", join("state", "hybrid-settings.json")];
// globalConfigFiles are the names of the user's global config. The second one belongs to a custom login address.
const globalConfigFiles = [".claude.json", ".claude-custom-oauth.json"];

// PolicyPlaces are the folders an administrator writes to. devicePolicyFolder is "" on a system without one.
export type PolicyPlaces = { managedFolder: string; devicePolicyFolder: string };

// Environment is a set of environment variables.
type Environment = Record<string, string | undefined>;

// policyPlacesOfSystem gives the folders of this system, or null on Windows and WSL: their policy can be in the Windows
// registry, which Forge does not read.
export function policyPlacesOfSystem(platform: string = process.platform, kernelRelease: string = release()): PolicyPlaces | null {
  if (platform === "win32" || kernelRelease.toLowerCase().includes("microsoft")) {
    return null;
  }
  if (platform === "darwin") {
    return { managedFolder: "/Library/Application Support/ClaudeCode", devicePolicyFolder: "/Library/Managed Preferences" };
  }
  return { managedFolder: "/etc/claude-code", devicePolicyFolder: "" };
}

// telemetryIsUnused is true when no place the child process reads has a telemetry setting, and every place could be read.
export function telemetryIsUnused(environment: Environment, places: PolicyPlaces | null): boolean {
  // 1. The environment, which the child process gets too. A blank variable is not set.
  const setNames = Object.keys(environment).filter((name) => (environment[name] ?? "") !== "");
  if (hasTelemetryName(setNames)) {
    return false;
  }
  // 2. The policy of an administrator.
  if (places === null || hasDevicePolicy(places.devicePolicyFolder) || !managedSettingsAllowIt(places.managedFolder)) {
    return false;
  }
  // 3. The settings a server sent, and the user's global config.
  const home = environment.HOME || homedir();
  const configFolder = environment.CLAUDE_CONFIG_DIR || join(home, ".claude");
  if (!isAbsolute(configFolder) || serverSettingsFiles.some((name) => mayExist(join(configFolder, name)))) {
    return false;
  }
  const globalConfigFolder = environment.CLAUDE_CONFIG_DIR || home;
  const configPaths = [join(configFolder, ".config.json"), ...globalConfigFiles.map((name) => join(globalConfigFolder, name))];
  return configPaths.every(fileAllowsIt);
}

// hasTelemetryName is true when one of the names is a telemetry or proxy variable.
function hasTelemetryName(names: string[]): boolean {
  return names.some((name) => telemetryNamePattern.test(name));
}

// hasDevicePolicy is true when device management has a policy for Claude Code, for the computer or for a user of it. The
// file is binary, so Forge only looks whether it is there.
function hasDevicePolicy(devicePolicyFolder: string): boolean {
  if (devicePolicyFolder === "") {
    return false;
  }
  const entryNames = namesIn(devicePolicyFolder);
  return entryNames === null || entryNames.some((name) => name === devicePolicyFile || mayExist(join(devicePolicyFolder, name, devicePolicyFile)));
}

// managedSettingsAllowIt checks managed-settings.json and the drop-in files next to it. Claude Code skips hidden files and
// other endings.
function managedSettingsAllowIt(managedFolder: string): boolean {
  const dropInFolder = join(managedFolder, "managed-settings.d");
  const dropInNames = namesIn(dropInFolder);
  if (dropInNames === null || !fileAllowsIt(join(managedFolder, "managed-settings.json"))) {
    return false;
  }
  return dropInNames.filter((name) => name.endsWith(".json") && !name.startsWith(".")).every((name) => fileAllowsIt(join(dropInFolder, name)));
}

// fileAllowsIt is true when the file is missing, or is a settings file without a telemetry setting.
function fileAllowsIt(path: string): boolean {
  let text: string;
  try {
    text = readFileSync(path, "utf8");
  } catch (error) {
    return isMissing(error);
  }
  const settings = parsedSettings(text);
  if (!isPlainObject(settings) || programSettings.some((name) => name in settings)) {
    return false;
  }
  const variables = settings.env ?? {};
  return isPlainObject(variables) && !hasTelemetryName(Object.keys(variables));
}

// parsedSettings reads the JSON of a settings file, or gives null when it is broken. A file can start with a byte order
// mark.
function parsedSettings(text: string): unknown {
  try {
    return JSON.parse(text.replace(/^\uFEFF/, ""));
  } catch {
    return null;
  }
}

// namesIn lists a folder. A missing folder is empty, and null means that it cannot be read.
function namesIn(folder: string): string[] | null {
  try {
    return readdirSync(folder);
  } catch (error) {
    return isMissing(error) ? [] : null;
  }
}

// mayExist is true when the file is there, and also when nobody can say.
function mayExist(path: string): boolean {
  try {
    lstatSync(path);
    return true;
  } catch (error) {
    return !isMissing(error);
  }
}

// isMissing is true when the error says that the file or a folder of its path is not there.
function isMissing(error: unknown): boolean {
  const code = (error as NodeJS.ErrnoException).code;
  return code === "ENOENT" || code === "ENOTDIR";
}
