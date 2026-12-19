// src/main.ts — the entry point of a compiled Agent SDK project (spec S58 §4.6).
//   --check                                              load every module and print the check line
//   --run-once [--run-id <id>]                           run the agent once
//   --eval-case <file> --run-id <id> --fixtures <dir>    run it once on an eval case, in a sandbox (Forge's eval runner)
//   --proof <case>                                       answer one shared proof case (slice 22 wires the real runner)
import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { definition, specHash } from "./agent.ts";
import { newRunId, runIdPattern } from "./forge/agent_records.ts";
import { AgentSetupError, RunRecordError } from "./forge/agent_types.ts";
import type { AgentRunSummary } from "./forge/agent_types.ts";
import { checkAgentDefinition } from "./forge/check_agent.ts";
import { loadAgentConnectors } from "./forge/connectors.ts";
import { agentEvalRunIdPattern, fixtureMcpServers, readEvalCaseFile } from "./forge/eval_mode.ts";
import { pointSdkAtLocalProof, proofModelAnswersFromModels, runAgentOnce, runProofGuardProbe, startProofModelServer, stepOutputOf } from "./forge/run_agent.ts";
import type { ProofModelAnswer, RunAgentOptions } from "./forge/run_agent.ts";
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
      return await runProof(modeArguments);
    }
    return usageFailure();
  } catch (thrown) {
    return reportFailure(thrown);
  }
}

// runProof answers one shared proof case with the real SDK, recorded model answers from a local server, fake clock
// and fixture state. A missing SDK reports not_done and never passes.
async function runProof(modeArguments: string[]): Promise<number> {
  const casePath = modeArguments[0];
  if (casePath === undefined || modeArguments.length !== 1 || casePath.startsWith("--")) {
    return usageFailure();
  }
  const proofCase = JSON.parse(readFileSync(resolve(projectDirectory, casePath), "utf8")) as Record<string, any>;
  if (proofCase.schema_version !== 1) {
    throw new AgentSetupError("proof case must have schema_version 1");
  }
  const caseId = String(proofCase.id ?? "");
  if (caseId.startsWith("proof-") && caseId !== "proof-full_run") {
    process.stdout.write(`${JSON.stringify({
      schema_version: 1,
      case_id: caseId,
      framework: "agent-sdk",
      framework_steps: 0,
      status: "not_done",
      unsupported: true,
      reason: "not done: the simple single-agent project answers only the full run; use the Node engine for the full proof sheet",
    })}\n`);
    return exitSucceeded;
  }
  const promptPath = join(projectDirectory, definition.prompt_file);
  if (!existsSync(promptPath)) {
    throw new AgentSetupError(`${definition.prompt_file} is missing`);
  }
  const promptText = readFileSync(promptPath, "utf8");
  const answers = (proofCase.answers ?? {}) as Record<string, any>;
  const modelAnswers = proofModelAnswersFromModels(answers.models);
  const runsInput: Record<string, any>[] = Array.isArray(proofCase.runs) && proofCase.runs.length > 0
    ? proofCase.runs
    : [{ run_id: proofCase.run_id, now: proofCase.now }];
  const nodesTotalRaw = Number(proofCase.nodes_total ?? 1);
  const nodesTotal = Number.isFinite(nodesTotalRaw) && nodesTotalRaw >= 1 ? Math.floor(nodesTotalRaw) : 1;
  const stateDirectory = mkdtempSync(join(tmpdir(), "forge-agent-proof-"));
  const facts = { frameworkSteps: 0, checked: false, toolCalls: 0, deniedToolCalls: 0, outsideAllowlistDenials: 0, stoppedAtLimit: false };
  const runs: Record<string, unknown>[] = [];
  const sends: Record<string, unknown>[] = [];
  let sdkMissing = false;
  try {
    for (let runIndex = 0; runIndex < runsInput.length; runIndex += 1) {
      const runSpec = runsInput[runIndex]!;
      const rawNow = runSpec.now ?? proofCase.now;
      const moment = rawNow === undefined ? new Date() : new Date(String(rawNow));
      const momentOrNow = Number.isNaN(moment.getTime()) ? new Date() : moment;
      const runId = String(runSpec.run_id ?? proofCase.run_id ?? newRunId(momentOrNow));
      const answer: ProofModelAnswer | undefined = modelAnswers.length > 0
        ? modelAnswers[Math.min(runIndex, modelAnswers.length - 1)]
        : undefined;
      const server = await startProofModelServer(answer);
      const restore = pointSdkAtLocalProof(process.env, server.url);
      let outsideAllowlistDenials = 0;
      try {
        const summary = await runAgentOnce({
          definition,
          runId,
          projectDirectory,
          stateDirectory,
          promptText,
          environment: process.env,
          now: () => momentOrNow,
          loadSdk: loadAgentSdk,
          mcpServers: {},
          setTimer: (milliseconds: number, callback: () => void) => {
            const timer = setTimeout(callback, milliseconds);
            return () => clearTimeout(timer);
          },
          onToolDecision: (decision) => {
            if (!decision.allowed && !decision.reason.startsWith("step cap ")) {
              outsideAllowlistDenials += 1;
            }
          },
        });
        facts.frameworkSteps = Math.max(facts.frameworkSteps, 1);
        if (summary.status === "succeeded") {
          if (summary.tool_calls > 0 || summary.abort_reason === "step_cap") {
            facts.checked = true;
          }
          facts.toolCalls += summary.tool_calls;
          facts.deniedToolCalls += summary.denied_tool_calls;
          facts.outsideAllowlistDenials += outsideAllowlistDenials;
          if (summary.abort_reason === "step_cap" || summary.stop_reason === "max_turns") {
            facts.stoppedAtLimit = true;
          }
        }
        const output = replaceProofOutput(stepOutputOf(summary), answer);
        const runLine: Record<string, unknown> = {
          run_id: runId,
          status: summary.status,
          nodes_run: 1,
          nodes_skipped: Math.max(0, nodesTotal - 1),
          outputs: { [definition.id]: output },
          sends: [],
        };
        if (summary.status !== "succeeded") {
          runLine.failed_node = definition.id;
          runLine.error_code = summary.abort_reason === "step_cap" ? "step_cap" : summary.abort_reason === "timeout" ? "timeout" : "llm_failed";
        }
        runs.push(runLine);
      } catch (error) {
        if (error instanceof AgentSetupError && error.message.includes("is not installed")) {
          sdkMissing = true;
          break;
        }
        throw error;
      } finally {
        restore();
        await server.close();
      }
    }
    if (sdkMissing) {
      process.stdout.write(`${JSON.stringify({
        schema_version: 1,
        case_id: String(proofCase.id ?? ""),
        framework: "agent-sdk",
        framework_steps: 0,
        status: "not_done",
        reason: "not done: Agent SDK is not installed",
      })}\n`);
      return exitSucceeded;
    }
    const allRunsSucceeded = runs.length > 0 && runs.every((run) => run.status === "succeeded");
    if (allRunsSucceeded) {
      const probe = await runProofGuardProbe({
        projectDirectory,
        stateDirectory,
        now: () => new Date(),
        loadSdk: loadAgentSdk,
        runId: "proof-guard-probe",
      });
      const probeStoppedAtLimit = probe.summary.abort_reason === "step_cap" && probe.summary.tool_calls > 0;
      if (probeStoppedAtLimit) {
        facts.frameworkSteps = Math.max(facts.frameworkSteps, 1);
        facts.checked = true;
        facts.toolCalls += probe.summary.tool_calls;
        facts.deniedToolCalls += probe.summary.denied_tool_calls;
        facts.outsideAllowlistDenials += probe.outsideAllowlistDenials;
        facts.stoppedAtLimit = true;
      }
    }
    let failureLogs = 0;
    const failureLogPath = join(stateDirectory, "logs", "failures.log");
    if (existsSync(failureLogPath)) {
      failureLogs = readFileSync(failureLogPath, "utf8").split("\n").filter((line) => line.trim() !== "").length;
    }
    const lastRun = (runs[runs.length - 1] ?? { status: "failed", nodes_run: 0, nodes_skipped: 0 }) as Record<string, any>;
    const status = allRunsSucceeded ? "succeeded" : "failed";
    const line: Record<string, unknown> = {
      schema_version: 1,
      case_id: caseId,
      framework: "agent-sdk",
      status,
      nodes_run: lastRun.nodes_run,
      nodes_skipped: lastRun.nodes_skipped,
      framework_steps: facts.frameworkSteps,
      sends,
      failure_logs: failureLogs,
      runs,
      outputs: lastRun.outputs ?? {},
      agent_proof_checked: facts.checked && allRunsSucceeded,
      agent_tools_only_allowed: facts.toolCalls > 0 && facts.outsideAllowlistDenials === 0,
      agent_stopped_at_limit: facts.stoppedAtLimit,
      agent_tool_calls: facts.toolCalls,
    };
    if (lastRun.failed_node !== undefined) {
      line.failed_node = lastRun.failed_node;
    }
    if (lastRun.error_code !== undefined) {
      line.error_code = lastRun.error_code;
    }
    process.stdout.write(`${JSON.stringify(line)}\n`);
    const expect = (proofCase.expect ?? {}) as Record<string, unknown>;
    const failed = Object.entries(expect).some(([field, value]) => line[field] !== value && lastRun[field] !== value);
    return failed ? exitFailed : exitSucceeded;
  } finally {
    rmSync(stateDirectory, { recursive: true, force: true });
  }
}

// replaceProofOutput puts the recorded answer over the SDK's own output after the real run.
function replaceProofOutput(output: Record<string, unknown>, answer: ProofModelAnswer | undefined): Record<string, unknown> {
  const returns = answer?.returns;
  if (returns === undefined) {
    return output;
  }
  if (returns.json !== null && typeof returns.json === "object" && !Array.isArray(returns.json)) {
    const jsonObject = returns.json as Record<string, unknown>;
    const merged: Record<string, unknown> = { ...output, ...jsonObject };
    if (typeof returns.text === "string") {
      merged.text = returns.text;
    } else if (typeof jsonObject.text === "string") {
      merged.text = jsonObject.text;
    }
    return merged;
  }
  if (typeof returns.text === "string") {
    return { ...output, text: returns.text };
  }
  return output;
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
