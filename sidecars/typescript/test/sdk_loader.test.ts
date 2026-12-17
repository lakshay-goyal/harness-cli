import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { loadAgentSdk } from "../src/sdk_loader.ts";

// sdkLoaderFakePackage writes a fake @anthropic-ai/claude-agent-sdk into <root>/node_modules and returns the root.
function sdkLoaderFakePackage(packageJson: Record<string, unknown>, moduleSource: string): string {
  const packageRoot = mkdtempSync(join(tmpdir(), "forge-sidecar-sdk-"));
  const sdkFolder = join(packageRoot, "node_modules", "@anthropic-ai", "claude-agent-sdk");
  mkdirSync(sdkFolder, { recursive: true });
  writeFileSync(join(packageRoot, "package.json"), JSON.stringify({ name: "forge-sidecar-typescript", type: "module" }));
  const exportsField = { ".": { import: "./index.mjs", default: "./index.mjs" } };
  writeFileSync(join(sdkFolder, "package.json"), JSON.stringify({ name: "@anthropic-ai/claude-agent-sdk", type: "module", main: "index.mjs", exports: exportsField, ...packageJson }));
  writeFileSync(join(sdkFolder, "index.mjs"), moduleSource);
  return packageRoot;
}

const sdkLoaderFullModule = `
export function query() { return (async function* () {})(); }
export async function forkSession(sessionId) { return { sessionId: sessionId + "-fork" }; }
`;

// T46 · R25 · edge cases EC62, EC63, EC66 (decisions: the SDK is resolved from the package root given to
// loadAgentSdk, not from the working directory; a package.json without a version gives sdk_version "";
// a module without query or forkSession is a load failure)
test("loadAgentSdk resolves the SDK from the package root and checks what it exports", { timeout: 10000 }, async (t) => {
  await t.test("a complete package loads with its version", async () => {
    const packageRoot = sdkLoaderFakePackage({ version: "9.9.9" }, sdkLoaderFullModule);
    try {
      const load = await loadAgentSdk(packageRoot);

      assert.notEqual(load.sdk, null, `reason: ${(load as { reason?: string }).reason}`);
      assert.equal(load.sdk?.version, "9.9.9");
      assert.deepEqual(await load.sdk?.forkSession("sess-1", {}), { sessionId: "sess-1-fork" });
    } finally {
      rmSync(packageRoot, { recursive: true, force: true });
    }
  });

  await t.test("a package.json without a version gives an empty version", async () => {
    const packageRoot = sdkLoaderFakePackage({}, sdkLoaderFullModule);
    try {
      const load = await loadAgentSdk(packageRoot);

      assert.notEqual(load.sdk, null);
      assert.equal(load.sdk?.version, "");
    } finally {
      rmSync(packageRoot, { recursive: true, force: true });
    }
  });

  await t.test("a module without forkSession is not loaded", async () => {
    const packageRoot = sdkLoaderFakePackage({ version: "9.9.9" }, "export function query() {}\n");
    try {
      const load = await loadAgentSdk(packageRoot);

      assert.equal(load.sdk, null);
      assert.notEqual((load as { reason: string }).reason, "");
      assert.equal((load as { code: string }).code, "sdk_incomplete");
    } finally {
      rmSync(packageRoot, { recursive: true, force: true });
    }
  });

  await t.test("a missing SDK package reports sdk_not_installed", async () => {
    const emptyPackageRoot = mkdtempSync(join(tmpdir(), "forge-sidecar-no-sdk-"));
    try {
      const load = await loadAgentSdk(emptyPackageRoot);

      assert.equal(load.sdk, null);
      assert.equal((load as { code: string }).code, "sdk_not_installed");
    } finally {
      rmSync(emptyPackageRoot, { recursive: true, force: true });
    }
  });

  await t.test("a missing transitive dependency after resolve reports sdk_incomplete", async () => {
    const packageRoot = sdkLoaderFakePackage({ version: "9.9.9" }, 'import "./missing-transitive.mjs";\nexport function query() {}\nexport function forkSession() {}\n');
    try {
      const load = await loadAgentSdk(packageRoot);

      assert.equal(load.sdk, null);
      assert.equal((load as { code: string }).code, "sdk_incomplete");
    } finally {
      rmSync(packageRoot, { recursive: true, force: true });
    }
  });
});
