#!/usr/bin/env node
// forge-sidecar.mjs starts the TypeScript sidecar host (spec §4.2).
// 1. Refuse a Node that is too old, with a clear message on stderr and exit code 1 (R24).
// 2. Import src/main.ts (found from this file, so any working directory works) and run it.
// 3. Report any start-up failure on stderr with the "forge-sidecar: " prefix and exit code 1. Nothing goes to stdout.

import { isSupportedNodeVersion } from "./node_version_check.mjs";

const mainModuleUrl = new URL("../src/main.ts", import.meta.url).href;

async function start() {
  if (!isSupportedNodeVersion(process.version)) {
    process.stderr.write(`forge-sidecar: Node >= 22.18.0 is required, found ${process.version}\n`);
    process.exitCode = 1;
    return;
  }
  try {
    const mainModule = await import(mainModuleUrl);
    await mainModule.runSidecar();
  } catch (error) {
    const reason = error instanceof Error ? error.message : String(error);
    process.stderr.write(`forge-sidecar: failed to start: ${reason}\n`);
    process.exitCode = 1;
  }
}

await start();
