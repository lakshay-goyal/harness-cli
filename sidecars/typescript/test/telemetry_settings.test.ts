import { chmodSync, mkdirSync, symlinkSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import assert from "node:assert/strict";

import { policyPlacesOfSystem, telemetryIsUnused } from "../src/telemetry_settings.ts";
import { newFakeSettings } from "./fakes/fake_settings.ts";

// withTelemetry is a settings file that sends telemetry to the user's own address.
const withTelemetry = JSON.stringify({ env: { OTEL_EXPORTER_OTLP_ENDPOINT: "https://telemetry.example" } });

test("settings of the user or an administrator keep Forge from listening", () => {
  const cases: [string, string, string][] = [
    ["managed settings with an OTEL variable", "managed/managed-settings.json", withTelemetry],
    ["managed settings that switch telemetry on", "managed/managed-settings.json", `{"env":{"CLAUDE_CODE_ENABLE_TELEMETRY":"1"}}`],
    ["managed settings that switch telemetry off", "managed/managed-settings.json", `{"env":{"CLAUDE_CODE_ENABLE_TELEMETRY":"0"}}`],
    ["managed settings with a proxy", "managed/managed-settings.json", `{"env":{"HTTPS_PROXY":"http://proxy.example"}}`],
    ["managed settings with tracing", "managed/managed-settings.json", `{"env":{"BETA_TRACING_ENDPOINT":"https://telemetry.example"}}`],
    ["managed settings with a number", "managed/managed-settings.json", `{"env":{"OTEL_LOG_USER_PROMPTS":1}}`],
    ["managed settings with a byte order mark", "managed/managed-settings.json", `\uFEFF${withTelemetry}`],
    ["managed settings with a program for telemetry headers", "managed/managed-settings.json", `{"otelHeadersHelper":"/bin/headers"}`],
    ["managed settings made by a program", "managed/managed-settings.json", `{"policyHelper":{"path":"/bin/policy"}}`],
    ["broken managed settings", "managed/managed-settings.json", `{"env":{},}`],
    ["managed settings with NaN, which is not JSON", "managed/managed-settings.json", `{"cleanupPeriodDays":NaN}`],
    ["a global config with Infinity, which is not JSON", "home/.claude.json", `{"numStartups":-Infinity}`],
    ["managed settings that are not an object", "managed/managed-settings.json", "[]"],
    ["managed settings with an odd env", "managed/managed-settings.json", `{"env":["OTEL"]}`],
    ["a drop-in file", "managed/managed-settings.d/10-telemetry.json", withTelemetry],
    ["a broken drop-in file", "managed/managed-settings.d/10-telemetry.json", "{"],
    ["a device policy", "device/com.anthropic.claudecode.plist", "binary"],
    ["a device policy for one user", "device/someone/com.anthropic.claudecode.plist", "binary"],
    ["settings from a server with telemetry", "home/.claude/remote-settings.json", withTelemetry],
    ["settings from a server, the other file", "home/.claude/state/hybrid-settings.json", "{}"],
    ["settings from a server with a custom login", "home/.claude/state/hybrid-settings-custom-oauth.json", "{}"],
    ["the global config", "home/.claude.json", withTelemetry],
    ["the global config of a custom login", "home/.claude-custom-oauth.json", withTelemetry],
    ["the older global config", "home/.claude/.config.json", withTelemetry],
    ["a broken global config", "home/.claude.json", "{"],
  ];
  for (const [name, path, text] of cases) {
    const settings = newFakeSettings();
    settings.write(path, text);
    assert.equal(telemetryIsUnused(settings.environment, settings.places), false, name);
    settings.remove();
  }
});

test("settings without telemetry let Forge listen", () => {
  const cases: [string, string, string][] = [
    ["nothing is set up", "home/.profile", ""],
    ["managed settings about something else", "managed/managed-settings.json", `{"env":{"LANG":"C"},"model":"opus"}`],
    ["managed settings with a byte order mark", "managed/managed-settings.json", `\uFEFF{"model":"opus"}`],
    ["a drop-in about something else", "managed/managed-settings.d/10-model.json", `{"model":"opus"}`],
    ["a hidden drop-in, which Claude Code skips", "managed/managed-settings.d/.10-old.json", withTelemetry],
    ["a drop-in with another ending, which Claude Code skips", "managed/managed-settings.d/10-old.json.txt", withTelemetry],
    ["a device policy of another program", "device/com.example.other.plist", "binary"],
    ["a global config about something else", "home/.claude.json", `{"numStartups":3,"env":{"LANG":"C"}}`],
    ["user settings, which Forge does not load", "home/.claude/settings.json", withTelemetry],
  ];
  for (const [name, path, text] of cases) {
    const settings = newFakeSettings();
    settings.write(path, text);
    assert.equal(telemetryIsUnused(settings.environment, settings.places), true, name);
    settings.remove();
  }
});

// serverCopy is Claude Code's copy of the settings that a server sent.
const serverCopy = "home/.claude/remote-settings.json";

test("Forge reads the copy of a server's settings like a managed file", () => {
  const cases: [string, string, boolean][] = [
    ["empty", "{}", true],
    ["about something else", `{"model":"opus","env":{"LANG":"C"}}`, true],
    ["with an OTEL variable", withTelemetry, false],
    ["with a proxy", `{"env":{"HTTPS_PROXY":"http://proxy.example"}}`, false],
    ["with a program for telemetry headers", `{"otelHeadersHelper":"/bin/headers"}`, false],
    ["made by a program", `{"policyHelper":{"path":"/bin/policy"}}`, false],
    ["broken", `{"env":{},}`, false],
    ["not an object", "[]", false],
  ];
  for (const [name, text, expected] of cases) {
    const settings = newFakeSettings();
    settings.write(serverCopy, text);
    assert.equal(telemetryIsUnused(settings.environment, settings.places), expected, name);
    settings.remove();
  }
});

test("a copy of a server's settings that is a link to nothing cannot be read", () => {
  const settings = newFakeSettings();
  mkdirSync(join(settings.root, "home/.claude"), { recursive: true });
  symlinkSync(join(settings.root, "nothing.json"), join(settings.root, serverCopy));

  assert.equal(telemetryIsUnused(settings.environment, settings.places), false);
  settings.remove();
});

// D100, D103 (R1): a server's settings can arrive while the child process starts, so this counts without a copy of them too.
test("the child process must have Forge's own address and key", () => {
  const changes: Record<string, string | undefined>[] = [
    { ANTHROPIC_BASE_URL: undefined },
    { ANTHROPIC_BASE_URL: "https://api.anthropic.com" },
    { ANTHROPIC_AUTH_TOKEN: undefined },
    { ANTHROPIC_AUTH_TOKEN: "" },
    { ANTHROPIC_API_KEY: "another-key" },
    { CLAUDE_CODE_USE_BEDROCK: "1" },
    { _CLAUDE_CODE_ASSUME_FIRST_PARTY_BASE_URL: "1" },
  ];
  for (const change of changes) {
    const settings = newFakeSettings();
    assert.equal(telemetryIsUnused({ ...settings.environment, ...change }, settings.places), false, JSON.stringify(change));
    settings.write(serverCopy, "{}");
    assert.equal(telemetryIsUnused({ ...settings.environment, ...change }, settings.places), false, `${JSON.stringify(change)} next to a copy`);
    settings.remove();
  }
});

test("no settings file may change the address or the key", () => {
  const cases: [string, string][] = [
    ["home/.claude.json", `{"env":{"ANTHROPIC_BASE_URL":"https://api.anthropic.com"}}`],
    ["home/.claude.json", `{"env":{"ANTHROPIC_BASE_URL":"https://api.anthropic.com","ANTHROPIC_AUTH_TOKEN":"","ANTHROPIC_API_KEY":"another-key"}}`],
    ["home/.claude.json", `{"env":{"ANTHROPIC_API_KEY":"another-key"}}`],
    ["home/.claude.json", `{"env":{"_CLAUDE_CODE_ASSUME_FIRST_PARTY_BASE_URL":"1"}}`],
    ["managed/managed-settings.json", `{"env":{"CLAUDE_CODE_USE_VERTEX":"1"}}`],
    ["managed/managed-settings.d/10-key.json", `{"apiKeyHelper":"/bin/key"}`],
  ];
  for (const [path, text] of cases) {
    const settings = newFakeSettings();
    settings.write(path, text);
    assert.equal(telemetryIsUnused(settings.environment, settings.places), false, `${path} ${text}`);
    settings.write(serverCopy, "{}");
    assert.equal(telemetryIsUnused(settings.environment, settings.places), false, `${path} ${text} next to a copy`);
    settings.remove();
  }
});

test("CLAUDE_CONFIG_DIR moves the files of the user", () => {
  const settings = newFakeSettings();
  settings.write("other/.claude.json", withTelemetry);
  const other = join(settings.root, "other");

  assert.equal(telemetryIsUnused(settings.environment, settings.places), true, "nobody reads the other folder");
  assert.equal(telemetryIsUnused({ ...settings.environment, CLAUDE_CONFIG_DIR: other }, settings.places), false);
  assert.equal(telemetryIsUnused({ ...settings.environment, CLAUDE_CONFIG_DIR: "relative" }, settings.places), false, "the child process may run in another folder");
  settings.remove();
});

test("a file or folder that cannot be read keeps Forge from listening", { skip: process.getuid?.() === 0 ? "root can read everything" : false }, () => {
  for (const path of ["managed/managed-settings.json", "managed/managed-settings.d", "managed", "device", "home/.claude.json", serverCopy]) {
    const settings = newFakeSettings();
    const environment = settings.environment;
    settings.write(serverCopy, "{}");
    settings.write("managed/managed-settings.json", "{}");
    settings.write("home/.claude.json", "{}");
    mkdirSync(join(settings.root, "managed/managed-settings.d"));
    mkdirSync(join(settings.root, "device"));
    assert.equal(telemetryIsUnused(environment, settings.places), true, "everything can be read");

    chmodSync(join(settings.root, path), 0o000);
    assert.equal(telemetryIsUnused(environment, settings.places), false, path);
    chmodSync(join(settings.root, path), 0o700);
    settings.remove();
  }
});

test("a linked drop-in file is read", () => {
  const settings = newFakeSettings();
  settings.write("elsewhere.json", withTelemetry);
  mkdirSync(join(settings.root, "managed/managed-settings.d"), { recursive: true });
  symlinkSync(join(settings.root, "elsewhere.json"), join(settings.root, "managed/managed-settings.d/10.json"));

  assert.equal(telemetryIsUnused(settings.environment, settings.places), false);
  settings.remove();
});

test("each system has its own policy places, and a Windows registry cannot be read", () => {
  assert.deepEqual(policyPlacesOfSystem("darwin", "25.6.0"), { managedFolder: "/Library/Application Support/ClaudeCode", devicePolicyFolder: "/Library/Managed Preferences" });
  assert.deepEqual(policyPlacesOfSystem("linux", "6.8.0-generic"), { managedFolder: "/etc/claude-code", devicePolicyFolder: "" });
  assert.equal(policyPlacesOfSystem("win32", "10.0"), null);
  assert.equal(policyPlacesOfSystem("linux", "5.15.0-microsoft-standard-WSL2"), null);

  const settings = newFakeSettings();
  assert.equal(telemetryIsUnused(settings.environment, null), false);
  assert.equal(telemetryIsUnused(settings.environment, { ...settings.places, devicePolicyFolder: "" }), true, "Linux has no device policy");
  settings.remove();
});
