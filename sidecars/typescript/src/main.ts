// main.ts starts the host for real: the only file that wires process stdin, stdout, stderr, signals and exit code.
// bin/forge-sidecar.mjs checks the Node version and then calls runSidecar().

import { fileURLToPath } from "node:url";
import { FrameWriter, LineReader } from "./line_transport.ts";
import { createLogger } from "./logger.ts";
import { loadAgentSdk } from "./sdk_loader.ts";
import { SidecarHost } from "./sidecar_host.ts";
import { installStdioGuard } from "./stdio_guard.ts";

// packageRoot is sidecars/typescript, found from this file so any working directory works.
const packageRoot = fileURLToPath(new URL("../", import.meta.url));

// forcedExitDelayMilliseconds lets the process leave even when an SDK run never settles. It only starts after
// stdout was flushed, so no frame is lost (D17).
const forcedExitDelayMilliseconds = 500;

// runSidecar wires the host to the real process and starts reading stdin.
export async function runSidecar(): Promise<void> {
  // 1. Keep stdout for protocol frames only; everything else goes to stderr.
  const writeFrame = installStdioGuard();

  // 2. Log to stderr at FORGE_LOG_LEVEL, and write frames through the private stdout writer.
  const logger = createLogger(process.env.FORGE_LOG_LEVEL, writeStderrLine);
  const writer = new FrameWriter(writeFrame, waitForStdoutDrain);

  // 3. Load the SDK (or learn why it is missing) before the first line is read.
  const sdkLoad = await loadAgentSdk(packageRoot);

  // 4. Build the host.
  const host = new SidecarHost({ sdkLoad, clock: () => new Date(), logger, writer, setExitCode, stopReading });

  // 5. Feed stdin lines to the host; stdin end and SIGTERM/SIGINT end the host cleanly.
  const lineReader = new LineReader({
    onLine: (line) => host.handleLine(line),
    onLineTooLong: () => host.handleLineTooLong(),
    onEnd: () => endHost(host, logger),
  });
  process.stdin.on("data", (chunk: Buffer) => lineReader.push(chunk));
  process.stdin.on("end", () => lineReader.end());
  process.on("SIGTERM", () => endHost(host, logger));
  process.on("SIGINT", () => endHost(host, logger));

  // 6. Leave with process.exit when nothing is left to do. When Node ends by itself, it first removes the two handlers
  // above, and a signal between that moment and the end would kill the process with another exit code than 0.
  process.once("beforeExit", () => process.exit());
  logger.debug("sidecar started", { sdk_version: sdkLoad.sdk === null ? "" : sdkLoad.sdk.version });
}

// endHost asks the host to finish; it never throws.
function endHost(host: SidecarHost, logger: ReturnType<typeof createLogger>): void {
  host.handleEnd().catch((error: unknown) => {
    logger.error("ending failed", { error: error instanceof Error ? error.name : typeof error });
    setExitCode(0);
  });
}

function writeStderrLine(line: string): void {
  process.stderr.write(`${line}\n`);
}

function waitForStdoutDrain(resume: () => void): void {
  process.stdout.once("drain", resume);
}

// setExitCode sets the exit code and lets the event loop end; if something (a hung SDK run) keeps it alive,
// the process leaves after a short delay. The timer is unref'd, so it never keeps the process alive itself.
function setExitCode(code: number): void {
  process.exitCode = code;
  const forcedExit = setTimeout(() => process.exit(code), forcedExitDelayMilliseconds);
  forcedExit.unref();
}

// stopReading stops reading stdin and releases it, so the event loop can end.
function stopReading(): void {
  process.stdin.pause();
  process.stdin.destroy();
}
