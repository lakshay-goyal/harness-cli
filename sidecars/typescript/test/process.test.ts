import { test } from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

import { isSupportedNodeVersion } from "../bin/node_version_check.mjs";

// The launcher and the package root are found from this file, so the tests run from any working directory.
const processLauncherPath = fileURLToPath(new URL("../bin/forge-sidecar.mjs", import.meta.url));
const processPackageRoot = fileURLToPath(new URL("../", import.meta.url));
const processSdkPackageJson = join(processPackageRoot, "node_modules", "@anthropic-ai", "claude-agent-sdk", "package.json");
const processExitLimitMilliseconds = 2000;
// processNineMebibytes is the length of a line over the 8 MiB limit (E11).
const processNineMebibytes = 9 * 1024 * 1024;

const processHelloLine = JSON.stringify({ jsonrpc: "2.0", id: 1, method: "sidecar.hello", params: { forge_version: "dev", protocol_version: 1 } });
const processShutdownLine = JSON.stringify({ jsonrpc: "2.0", id: 2, method: "sidecar.shutdown", params: {} });

// ProcessRun is a started launcher with everything it printed.
type ProcessRun = {
  write: (line: string) => void;
  closeStdin: () => void;
  sendSignalUntilExit: (signal: NodeJS.Signals) => void;
  stdout: () => string;
  stderr: () => string;
  waitForStdoutLines: (count: number) => Promise<void>;
  waitForExit: (limitMilliseconds: number) => Promise<number | null>;
};

// processStart spawns `node [nodeArguments] bin/forge-sidecar.mjs` in the given working directory.
function processStart(workingDirectory: string, nodeArguments: string[] = []): ProcessRun {
  const child = spawn(process.execPath, [...nodeArguments, processLauncherPath], { cwd: workingDirectory, stdio: ["pipe", "pipe", "pipe"], env: { ...process.env, FORGE_LOG_LEVEL: "debug" } });
  let stdoutText = "";
  let stderrText = "";
  let exitCode: number | null | undefined;
  child.stdout.on("data", (chunk: Buffer) => {
    stdoutText += chunk.toString("utf8");
  });
  child.stderr.on("data", (chunk: Buffer) => {
    stderrText += chunk.toString("utf8");
  });
  child.stdin.on("error", () => {});
  const exited = new Promise<void>((resolve) => {
    child.on("exit", (code: number | null) => {
      exitCode = code;
      resolve();
    });
  });
  return {
    write: (line: string) => {
      child.stdin.write(`${line}\n`);
    },
    closeStdin: () => {
      child.stdin.end();
    },
    sendSignalUntilExit: (signal: NodeJS.Signals) => {
      const timer = setInterval(() => child.kill(signal), 1);
      void exited.then(() => clearInterval(timer));
    },
    stdout: () => stdoutText,
    stderr: () => stderrText,
    waitForStdoutLines: async (count: number) => {
      const deadline = Date.now() + 10000;
      while (stdoutText.split("\n").filter((line) => line !== "").length < count && exitCode === undefined) {
        assert.ok(Date.now() < deadline, `timed out waiting for ${count} stdout lines; stderr:\n${stderrText}`);
        await new Promise((resolve) => setTimeout(resolve, 10));
      }
    },
    waitForExit: async (limitMilliseconds: number) => {
      const timer = new Promise<"timeout">((resolve) => setTimeout(() => resolve("timeout"), limitMilliseconds));
      const outcome = await Promise.race([exited.then(() => "exited" as const), timer]);
      if (outcome === "timeout") {
        child.kill("SIGKILL");
        await exited;
        assert.fail(`the launcher did not exit within ${limitMilliseconds} ms; stderr:\n${stderrText}`);
      }
      return exitCode ?? null;
    },
  };
}

// processFrames parses every stdout line; a line that is not JSON fails the test.
function processFrames(stdoutText: string): Record<string, unknown>[] {
  const frames: Record<string, unknown>[] = [];
  for (const line of stdoutText.split("\n")) {
    if (line === "") {
      continue;
    }
    assert.doesNotThrow(() => JSON.parse(line), `stdout line is not a frame: ${line}`);
    frames.push(JSON.parse(line) as Record<string, unknown>);
  }
  return frames;
}

// T25 · R24 (E46)
test("isSupportedNodeVersion accepts 22.18.0 and later", async (t) => {
  const testCases = [
    { version: "v22.17.0", expected: false },
    { version: "v22.18.0", expected: true },
    { version: "v22.20.1", expected: true },
    { version: "v23.0.0", expected: true },
    { version: "v24.22.0", expected: true },
    { version: "v18.20.0", expected: false },
    { version: "v22.9.0", expected: false },
    { version: "garbage", expected: false },
    { version: "", expected: false },
  ];

  for (const testCase of testCases) {
    await t.test(JSON.stringify(testCase.version), () => {
      assert.equal(isSupportedNodeVersion(testCase.version), testCase.expected);
    });
  }
});

// T26 · R02, R07, R22, R25
test("real launcher answers hello and shutdown with only frames on stdout", { timeout: 20000 }, async () => {
  const run = processStart(processPackageRoot);

  run.write(processHelloLine);
  run.write("{not json");
  await run.waitForStdoutLines(2);
  run.write(processShutdownLine);
  const exitCode = await run.waitForExit(processExitLimitMilliseconds);

  const frames = processFrames(run.stdout());
  assert.equal(exitCode, 0, `stderr:\n${run.stderr()}`);
  assert.equal(frames.length, 3, `stdout:\n${run.stdout()}`);
  const hello = frames[0].result as Record<string, unknown>;
  assert.equal(hello.protocol_version, 1);
  assert.equal(hello.language, "typescript");
  assert.equal((hello.capabilities as string[]).includes("agent.run"), existsSync(processSdkPackageJson), "agent.run is announced exactly when the SDK is installed");
  assert.deepEqual(frames[1], { jsonrpc: "2.0", id: null, error: { code: -32700, message: "parse error" } });
  assert.deepEqual(frames[2], { jsonrpc: "2.0", id: 2, result: {} });
});

// T02 · R04 (E11 end to end: the launcher wires the line reader's too-long callback to the host)
test("real launcher answers a 9 MiB line with -32700 and then serves hello", { timeout: 20000 }, async () => {
  const run = processStart(processPackageRoot);

  run.write("x".repeat(processNineMebibytes));
  run.write(processHelloLine);
  await run.waitForStdoutLines(2);
  run.write(processShutdownLine);
  const exitCode = await run.waitForExit(processExitLimitMilliseconds);

  const frames = processFrames(run.stdout());
  assert.equal(exitCode, 0, `stderr:\n${run.stderr()}`);
  assert.deepEqual(frames[0], { jsonrpc: "2.0", id: null, error: { code: -32700, message: "line too long" } });
  assert.equal(frames[1].id, 1);
  assert.equal((frames[1].result as Record<string, unknown>).language, "typescript", "hello is answered after the long line");
  assert.deepEqual(frames[2], { jsonrpc: "2.0", id: 2, result: {} });
});

// T27 · R23
test("real launcher exits 0 when stdin closes", { timeout: 20000 }, async () => {
  const run = processStart(processPackageRoot);

  run.write(processHelloLine);
  await run.waitForStdoutLines(1);
  run.closeStdin();
  const exitCode = await run.waitForExit(processExitLimitMilliseconds);

  const frames = processFrames(run.stdout());
  assert.equal(exitCode, 0, `stderr:\n${run.stderr()}`);
  assert.equal(frames.length, 1, "nothing but the hello answer on stdout");
  assert.equal(frames[0].id, 1);
});

// A signal at any moment of the shutdown, also the last one, must not end the process in another way.
for (const signal of ["SIGTERM", "SIGINT"] as const) {
  test(`real launcher exits 0 when ${signal} keeps coming until it is gone`, { timeout: 20000 }, async () => {
    const run = processStart(processPackageRoot);

    run.write(processHelloLine);
    await run.waitForStdoutLines(1);
    run.sendSignalUntilExit(signal);
    const exitCode = await run.waitForExit(processExitLimitMilliseconds);

    assert.equal(exitCode, 0, `stderr:\n${run.stderr()}`);
    assert.equal(processFrames(run.stdout()).length, 1, "nothing but the hello answer on stdout");
  });
}

// T47 · §4.2 · edge case EC66 (decision: the launcher finds src/main.ts and the package root from its own file
// location, so any working directory works, including one with spaces)
test("real launcher works from another working directory with spaces in its path", { timeout: 20000 }, async () => {
  const otherDirectory = mkdtempSync(join(tmpdir(), "forge sidecar cwd "));
  try {
    const run = processStart(otherDirectory);

    run.write(processHelloLine);
    await run.waitForStdoutLines(1);
    run.write(processShutdownLine);
    const exitCode = await run.waitForExit(processExitLimitMilliseconds);

    const frames = processFrames(run.stdout());
    assert.equal(exitCode, 0, `stderr:\n${run.stderr()}`);
    assert.equal((frames[0].result as Record<string, unknown>).language, "typescript");
    assert.equal(((frames[0].result as Record<string, unknown>).capabilities as string[]).includes("agent.run"), existsSync(processSdkPackageJson));
    assert.deepEqual(frames[1], { jsonrpc: "2.0", id: 2, result: {} });
  } finally {
    rmSync(otherDirectory, { recursive: true, force: true });
  }
});

// T48 · §4.2 · edge case EC65 (decision: when Node cannot load .ts files the launcher reports a start-up error
// on stderr with its "forge-sidecar: " prefix, writes nothing to stdout and exits 1)
test("real launcher exits 1 with a clear message when type stripping is off", { timeout: 20000 }, async () => {
  const run = processStart(processPackageRoot, ["--no-experimental-strip-types"]);

  run.closeStdin();
  const exitCode = await run.waitForExit(10000);

  assert.equal(exitCode, 1);
  assert.equal(run.stdout(), "");
  assert.match(run.stderr(), /^forge-sidecar: /m);
});
