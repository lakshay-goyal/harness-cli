// src/main.ts — the entry point of a compiled Agent SDK project (spec S58 §4.6).
//   --check                                              load every module and print the check line
//   --run-once [--run-id <id>]                           run the agent once
//   --eval-case <file> --run-id <id> --fixtures <dir>    run it once on an eval case, in a sandbox (Forge's eval runner)
//   --proof <case>                                       answer one shared proof case (slice 22 wires the real runner)
import { existsSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { definition, specHash } from "./agent.ts";
import { newRunId, runIdPattern } from "./forge/agent_records.ts";
import { AgentSetupError, RunRecordError } from "./forge/agent_types.ts";
import type { AgentRunSummary } from "./forge/agent_types.ts";
import { checkAgentDefinition } from "./forge/check_agent.ts";
import { loadAgentConnectors } from "./forge/connectors.ts";
import { agentEvalRunIdPattern, fixtureMcpServers, readEvalCaseFile } from "./forge/eval_mode.ts";
import { runAgentOnce } from "./forge/run_agent.ts";
import type { RunAgentOptions } from "./forge/run_agent.ts";
import { loadAgentSdk, pointSdkAtOpenRouter, readSavedOpenRouterApiKey } from "./forge/sdk_loader.ts";

// usageText is printed on stderr for any other arguments.
const usageText = "usage: node src/main.ts --check | --run-once [--run-id <id>] | --eval-case <file> --run-id <id> --fixtures <dir> | --proof <case>";

// The folder of the project is the folder above src/; the state folder is FORGE_DIR, else .forge inside it.
const projectDirectory = fileURLToPath(new URL("..", import.meta.url));
const defaultStateFolder = ".forge";

// Exit codes of main.ts.
const exitSucceeded = 0;
const exitFailed = 1;
const exitUsage = 2;

// main picks the mode from the first argument and returns the exit code.
async function main(commandArguments: string[]): Promise<number> {
  const mode = commandArguments[0];
  const modeArguments = commandArguments.slice(1);
  try {
    if (mode === "--check" && modeArguments.length === 0) {
      process.stdout.write(`${JSON.stringify(checkAgentDefinition(definition, specHash))}\n`);
      return exitSucceeded;
    }
    if (mode === "--run-once") {
      return await runOnce(modeArguments);
    }
    if (mode === "--eval-case") {
      return await evaluateCase(commandArguments);
    }
    if (mode === "--proof") {
      return runProof(modeArguments);
    }
    return usageFailure();
  } catch (thrown) {
    return reportFailure(thrown);
  }
}

// runProof answers one shared proof case. The direct Agent SDK runner is slice 22, so this mode reports not done
// with the real framework name and zero framework steps instead of claiming a proof.
function runProof(modeArguments: string[]): number {
  const casePath = modeArguments[0];
  if (casePath === undefined || modeArguments.length !== 1 || casePath.startsWith("--")) {
    return usageFailure();
  }
  const proofCase = JSON.parse(readFileSync(resolve(projectDirectory, casePath), "utf8")) as Record<string, unknown>;
  if (proofCase.schema_version !== 1) {
    throw new AgentSetupError("proof case must have schema_version 1");
  }
  const line = {
    schema_version: 1,
    case_id: String(proofCase.id ?? ""),
    framework: "agent-sdk",
    framework_steps: 0,
    status: "not_done",
    reason: "not done: agent-sdk proof runner is not available yet",
  };
  process.stdout.write(`${JSON.stringify(line)}\n`);
  return exitSucceeded;
}

// runOnce runs the agent once and prints its summary.
async function runOnce(modeArguments: string[]): Promise<number> {
  const flags = readFlags(modeArguments, ["--run-id"]);
  if (flags === undefined) {
    return usageFailure();
  }
  const runId = flags.get("--run-id") ?? newRunId(new Date());
  if (!runIdPattern.test(runId)) {
    throw new AgentSetupError("--run-id must look like run-<yyyymmddThhmmss>-<6 hex>");
  }
  const servers = loadAgentConnectors(projectDirectory, definition.mcp_connectors);
  return runAndPrint({ ...commonOptions(runId), mcpServers: servers });
}

// evaluateCase runs the agent once on an eval case: inputs from the case file, fixture servers, workspace/ as the folder.
// It takes the whole argument list, because --eval-case <file> is itself a flag/value pair.
async function evaluateCase(caseArguments: string[]): Promise<number> {
  const flags = readFlags(caseArguments, ["--eval-case", "--run-id", "--fixtures"]);
  const caseFile = flags?.get("--eval-case");
  const runId = flags?.get("--run-id");
  const fixturesDirectory = flags?.get("--fixtures");
  if (caseFile === undefined || runId === undefined || fixturesDirectory === undefined) {
    return usageFailure();
  }
  const evalCase = readEvalCaseFile(resolve(projectDirectory, caseFile));
  if (!agentEvalRunIdPattern.test(runId)) {
    throw new AgentSetupError("--run-id must look like agent-eval-<hash>-<node>-<case>");
  }
  const servers = fixtureMcpServers(projectDirectory, resolve(projectDirectory, fixturesDirectory), definition.mcp_connectors);
  return runAndPrint({ ...commonOptions(runId), mcpServers: servers, workspaceDirectory: join(projectDirectory, "workspace"), evalInputs: evalCase.inputs });
}

// commonOptions are the options both modes share. The Agent SDK is pointed at OpenRouter with the key `forge login`
// saved in the forge folder (ADR 0008); without one the run stops here with a setup error.
function commonOptions(runId: string): Omit<RunAgentOptions, "mcpServers"> {
  const promptPath = join(projectDirectory, definition.prompt_file);
  if (!existsSync(promptPath)) {
    throw new AgentSetupError(`${definition.prompt_file} is missing`);
  }
  const stateDirectory = resolve(projectDirectory, process.env.FORGE_DIR || defaultStateFolder);
  pointSdkAtOpenRouter(process.env, readSavedOpenRouterApiKey(stateDirectory));
  return {
    definition,
    runId,
    projectDirectory,
    stateDirectory,
    promptText: readFileSync(promptPath, "utf8"),
    environment: process.env,
    now: () => new Date(),
    loadSdk: loadAgentSdk,
    setTimer: (milliseconds, callback) => {
      const timer = setTimeout(callback, milliseconds);
      return () => clearTimeout(timer);
    },
  };
}

// runAndPrint runs the agent, prints the summary line and returns exit 0 for a succeeded run, else 1.
async function runAndPrint(options: RunAgentOptions): Promise<number> {
  const summary = await runAgentOnce(options);
  printSummary(summary);
  return summary.status === "succeeded" ? exitSucceeded : exitFailed;
}

// printSummary prints the summary as one JSON line.
function printSummary(summary: AgentRunSummary): void {
  process.stdout.write(`${JSON.stringify(summary)}\n`);
}

// readFlags reads "--name value" pairs. It returns undefined for an unknown flag, a repeated flag or a flag with no value.
function readFlags(flagArguments: string[], allowedNames: string[]): Map<string, string> | undefined {
  const flags = new Map<string, string>();
  for (let index = 0; index < flagArguments.length; index += 2) {
    const name = flagArguments[index];
    const value = flagArguments[index + 1];
    if (!allowedNames.includes(name) || value === undefined || flags.has(name)) {
      return undefined;
    }
    flags.set(name, value);
  }
  return flags;
}

// usageFailure prints the usage and returns the usage exit code.
function usageFailure(): number {
  process.stderr.write(`${usageText}\n`);
  return exitUsage;
}

// reportFailure prints what went wrong. A setup error is exit 2; a run record that could not be written still prints the summary.
function reportFailure(thrown: unknown): number {
  if (thrown instanceof AgentSetupError) {
    process.stderr.write(`${thrown.message}\n`);
    return exitUsage;
  }
  if (thrown instanceof RunRecordError) {
    process.stderr.write(`${thrown.message}\n`);
    printSummary(thrown.summary);
    return exitFailed;
  }
  process.stderr.write(`${thrown instanceof Error ? thrown.message : String(thrown)}\n`);
  return exitFailed;
}

process.exitCode = await main(process.argv.slice(2));
