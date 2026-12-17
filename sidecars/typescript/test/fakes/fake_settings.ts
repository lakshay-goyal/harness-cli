// fake_settings.ts gives a test its own home and its own policy folders, so no test looks at the settings of the
// computer it runs on.

import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { hasTelemetryName } from "../../src/telemetry_settings.ts";
import type { PolicyPlaces } from "../../src/telemetry_settings.ts";

// forgeProvider is what Forge gives a host (openrouteradapters.SidecarEnvironment): its own address and the user's key.
export const forgeProvider = { ANTHROPIC_BASE_URL: "https://openrouter.ai/api", ANTHROPIC_AUTH_TOKEN: "test-key", ANTHROPIC_API_KEY: "", CLAUDE_CODE_USE_BEDROCK: "", CLAUDE_CODE_USE_VERTEX: "" };

// FakeSettings are the places of one test, and the environment of a host that Forge started. Every path is inside root.
export type FakeSettings = { root: string; environment: { HOME: string } & typeof forgeProvider; places: PolicyPlaces; write: (path: string, text: string) => void; remove: () => void };

// useCleanEnvironment gives this test file a user without settings, telemetry or a proxy, and Forge's address with a test
// key, so its results do not depend on the computer. Node runs every test file in its own process, so the changed environment stays in that file.
export function useCleanEnvironment(home: string): void {
  for (const name of Object.keys(process.env).filter((name) => hasTelemetryName([name]) || /^ANTHROPIC_|CLAUDE_CODE_/i.test(name))) {
    delete process.env[name];
  }
  delete process.env.CLAUDE_CONFIG_DIR;
  Object.assign(process.env, forgeProvider, { HOME: home });
}

// newFakeSettings makes empty places: an empty home, and no managed settings.
export function newFakeSettings(): FakeSettings {
  const root = mkdtempSync(join(tmpdir(), "forge-settings-"));
  const write = (path: string, text: string): void => {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), text);
  };
  return {
    root,
    environment: { ...forgeProvider, HOME: join(root, "home") },
    places: { managedFolder: join(root, "managed"), devicePolicyFolder: join(root, "device") },
    write,
    remove: () => rmSync(root, { recursive: true, force: true }),
  };
}
