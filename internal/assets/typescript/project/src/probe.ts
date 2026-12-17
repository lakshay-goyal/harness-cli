import path from "node:path";
import { fileURLToPath } from "node:url";
import { workflow } from "./workflow.ts";
import { loadLiveConnectors } from "./forge/connectors.ts";
import { resolveInputs } from "./forge/input_bindings.ts";
import { callMapped } from "./forge/connector_errors.ts";
import { runProbeMain } from "./runtime/probe.ts";

const projectDirectory = path.dirname(path.dirname(fileURLToPath(import.meta.url)));
process.exitCode = await runProbeMain(process.argv.slice(2), workflow, {
  projectDirectory, loadConnectors: loadLiveConnectors, resolveInputs, callMapped,
  now: () => new Date(),
  writeOutput: (line) => { process.stdout.write(line + "\n"); },
  writeError: (line) => { process.stderr.write(line + "\n"); },
});
