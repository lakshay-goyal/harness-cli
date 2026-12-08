import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";

// stdioGuardModuleUrl is found from this file, so the test works from any working directory.
const stdioGuardModuleUrl = new URL("../src/stdio_guard.ts", import.meta.url).href;

// stdioGuardFrameLine is the one frame the child writes through the private writer.
const stdioGuardFrameLine = '{"jsonrpc":"2.0","method":"agent.event","params":{"run_id":"r1"}}';

// T04 · R02 (E40)
test("installStdioGuard sends console output and stray stdout writes to stderr", { timeout: 20000 }, () => {
  const childScript = `
    import { installStdioGuard } from ${JSON.stringify(stdioGuardModuleUrl)};
    const writeFrame = installStdioGuard();
    console.log("hi");
    console.info("info-text");
    console.debug("debug-text");
    console.warn("warn-text");
    console.error("error-text");
    console.trace("trace-text");
    process.stdout.write("stray-write\\n");
    writeFrame(${JSON.stringify(stdioGuardFrameLine + "\n")}, () => {});
  `;

  const child = spawnSync(process.execPath, ["--input-type=module", "-e", childScript], { encoding: "utf8", timeout: 15000 });

  assert.equal(child.status, 0, `child failed: ${child.stderr}`);
  assert.equal(child.stdout, `${stdioGuardFrameLine}\n`, "stdout holds only the frame written through the private writer");
  for (const expectedText of ["hi", "info-text", "debug-text", "warn-text", "error-text", "trace-text", "stray-write"]) {
    assert.ok(child.stderr.includes(expectedText), `stderr should contain ${expectedText}; stderr was:\n${child.stderr}`);
  }
});
