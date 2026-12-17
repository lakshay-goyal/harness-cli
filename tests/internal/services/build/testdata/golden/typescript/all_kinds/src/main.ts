// src/main.ts — the entry point of a generated project (spec S34 §4.9, R30).
//   --check                          load every module and print the check line
//   --run-once [--run-id <id>]       run the workflow once, live
//   --simulate --window <n>h|<n>d …  simulate it (S35's runtime/sim/run_simulation.ts; exit 4 = runs failed)
//   --eval-node <id> --case <file>   evaluate one node (S40's eval_runner.ts)
import { existsSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { SystemClock } from "./runtime/clock.ts";
import { IdempotencyStore, idempotencyStorePath } from "./runtime/idempotency_store.ts";
import { newRunId } from "./runtime/ledger.ts";
import { createAnthropicLlmClient } from "./runtime/llm_client.ts";
import type { LlmClient, LlmRequest, LlmResponse } from "./runtime/llm_client.ts";
import { runTracePath } from "./runtime/tracing.ts";
import { checkWorkflow } from "./forge/check_project.ts";
import { LiveEffectGate, loadLiveConnectors } from "./forge/connectors.ts";
import { runWorkflowOnce } from "./forge/run_workflow.ts";
import { projectDirectory, simulationWorkflow, workflow } from "./workflow.ts";

// usageText is printed on stderr for an unknown mode.
const usageText = "usage: node src/main.ts --check | --run-once [--run-id <id>] | --simulate --window <n>h|<n>d [--start] [--run-id] [--faults] [--seed] [--project] | --eval-node <id> --case <file>";

// defaultStateFolder is FORGE_DIR when it is not set, relative to the project folder.
const defaultStateFolder = ".forge";

// The optional modules other specs add to a project, relative to this file.
const simulationModulePath = "./runtime/sim/run_simulation.ts";
const evalRunnerModulePath = "./eval_runner.ts";

// Exit codes of main.ts.
const exitSucceeded = 0;
const exitFailed = 1;
const exitUsage = 2;
const exitWaitingApproval = 3;

// main picks the mode from the first argument and returns the exit code.
async function main(commandArguments: string[]): Promise<number> {
  const mode = commandArguments[0];
  if (mode === "--check") {
    process.stdout.write(`${JSON.stringify(checkWorkflow(workflow))}\n`);
    return exitSucceeded;
  }
  if (mode === "--run-once") {
    return runOnce(commandArguments.slice(1));
  }
  if (mode === "--simulate") {
    return simulate(commandArguments);
  }
  if (mode === "--eval-node") {
    return evaluateNode(commandArguments);
  }
  process.stderr.write(`${usageText}\n`);
  return exitUsage;
}

// runOnce runs the workflow once in live mode and prints its summary as one JSON line.
async function runOnce(modeArguments: string[]): Promise<number> {
  const clock = new SystemClock();
  const now = (): Date => clock.now();
  const runId = readRunId(modeArguments) ?? newRunId(now);
  const stateDirectory = resolve(projectDirectory, process.env.FORGE_DIR || defaultStateFolder);
  const connectors = loadLiveConnectors(projectDirectory, workflow.version);
  try {
    const summary = await runWorkflowOnce(workflow, {
      runId,
      mode: "live",
      clock,
      stateDirectory,
      projectDirectory,
      version: workflow.version,
      llm: createLazyLiveLlmClient(stateDirectory),
      connectors,
      effectGate: new LiveEffectGate(connectors, now),
      idempotencyStore: new IdempotencyStore(idempotencyStorePath(stateDirectory), now),
      seedBase: runId,
      traceFile: runTracePath(stateDirectory, runId),
    });
    process.stdout.write(`${JSON.stringify(summary)}\n`);
    return exitCodeForStatus(summary.status);
  } finally {
    await connectors.closeAll();
  }
}

// readRunId returns the value after --run-id, or undefined when it is not given.
function readRunId(modeArguments: string[]): string | undefined {
  const flagIndex = modeArguments.indexOf("--run-id");
  if (flagIndex === -1) {
    return undefined;
  }
  return modeArguments[flagIndex + 1];
}

// exitCodeForStatus maps a run status to the exit code of --run-once.
function exitCodeForStatus(status: string): number {
  if (status === "succeeded") {
    return exitSucceeded;
  }
  if (status === "waiting_approval") {
    return exitWaitingApproval;
  }
  return exitFailed;
}

// createLazyLiveLlmClient builds the live client on first use, so a run without llm nodes needs no OpenRouter key.
// The key is the one `forge login` saved in the forge folder.
function createLazyLiveLlmClient(forgeDirectory: string): LlmClient {
  let client: LlmClient | undefined = undefined;
  return {
    complete: async (request: LlmRequest): Promise<LlmResponse> => {
      client = client ?? (await createAnthropicLlmClient({ mode: "live", forgeDirectory }));
      return client.complete(request);
    },
  };
}

// simulate loads S35's simulation driver and lets it parse the flags.
async function simulate(commandArguments: string[]): Promise<number> {
  if (!isPartOfProject(simulationModulePath)) {
    return reportMissingModule(simulationModulePath);
  }
  const { runSimulationFromArguments } = await import(simulationModulePath);
  return runSimulationFromArguments(commandArguments, simulationWorkflow);
}

// evaluateNode loads S40's eval runner and lets it evaluate one node.
async function evaluateNode(commandArguments: string[]): Promise<number> {
  if (!isPartOfProject(evalRunnerModulePath)) {
    return reportMissingModule(evalRunnerModulePath);
  }
  const { runEvalCommand } = await import(evalRunnerModulePath);
  return runEvalCommand(commandArguments, workflow);
}

// isPartOfProject reports whether an optional module exists next to this file.
function isPartOfProject(modulePath: string): boolean {
  return existsSync(fileURLToPath(new URL(modulePath, import.meta.url)));
}

// reportMissingModule says which module is missing and returns the usage exit code.
function reportMissingModule(modulePath: string): number {
  process.stderr.write(`${modulePath} is not part of this project\n`);
  return exitUsage;
}

try {
  process.exitCode = await main(process.argv.slice(2));
} catch (error) {
  process.stderr.write(`${error instanceof Error ? error.message : String(error)}\n`);
  process.exitCode = exitFailed;
}
