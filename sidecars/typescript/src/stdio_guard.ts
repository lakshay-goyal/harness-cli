// stdio_guard.ts keeps stdout for protocol frames only (spec R02, D16).
// Any console call or stray process.stdout.write (from the host or from a dependency) goes to stderr instead.

import { Console } from "node:console";
import type { WriteFunction } from "./line_transport.ts";

// installStdioGuard sends console output and process.stdout.write to stderr, and returns the one private
// writer that still reaches the real stdout. Call it once, at start-up, before anything else writes.
export function installStdioGuard(): WriteFunction {
  const realStdoutWrite = process.stdout.write.bind(process.stdout);
  const stderrWrite = process.stderr.write.bind(process.stderr);
  process.stdout.write = stderrWrite as typeof process.stdout.write;
  redirectConsoleToStderr();
  return function writeFrame(text: string, done: (error?: Error | null) => void): boolean {
    return realStdoutWrite(text, done);
  };
}

// redirectConsoleToStderr points every console writer at a console that only knows stderr.
function redirectConsoleToStderr(): void {
  const stderrConsole = new Console({ stdout: process.stderr, stderr: process.stderr });
  console.log = stderrConsole.log.bind(stderrConsole);
  console.info = stderrConsole.info.bind(stderrConsole);
  console.debug = stderrConsole.debug.bind(stderrConsole);
  console.warn = stderrConsole.warn.bind(stderrConsole);
  console.error = stderrConsole.error.bind(stderrConsole);
  console.trace = stderrConsole.trace.bind(stderrConsole);
  console.dir = stderrConsole.dir.bind(stderrConsole);
  console.table = stderrConsole.table.bind(stderrConsole);
}
