// src/main.ts — the entry point of a generated project (spec S34 §4.9, R30).
//   --check                          load every module and print the check line
//   --run-once [--run-id <id>]       run the workflow once, live
//   --simulate --window <n>h|<n>d …  simulate it (S35's runtime/sim/run_simulation.ts; exit 4 = runs failed)
//   --eval-node <id> --case <file>   evaluate one node (S40's eval_runner.ts)
//   --proof <case>                   run one shared proof case with fake clock, connectors and model
import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { SystemClock, VirtualClock } from "./runtime/clock.ts";
import { EffectGate } from "./runtime/effect_gate.ts";
import { IdempotencyStore, idempotencyStorePath } from "./runtime/idempotency_store.ts";
import { newRunId } from "./runtime/ledger.ts";
import { createAnthropicLlmClient } from "./runtime/llm_client.ts";
import type { LlmClient, LlmRequest, LlmResponse } from "./runtime/llm_client.ts";
import { runTracePath } from "./runtime/tracing.ts";
import { checkWorkflow } from "./forge/check_project.ts";
import { LiveEffectGate, loadLiveConnectors } from "./forge/connectors.ts";
import { runWorkflowOnce } from "./forge/run_workflow.ts";
import { schemas } from "./schemas.ts";
import { projectDirectory, simulationWorkflow, workflow } from "./workflow.ts";

// usageText is printed on stderr for an unknown mode.
const usageText = "usage: node src/main.ts --check | --run-once [--run-id <id>] | --simulate --window <n>h|<n>d [--start] [--run-id] [--faults] [--seed] [--project] | --eval-node <id> --case <file> | --proof <case>";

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
  if (mode === "--proof") {
    return runProof(commandArguments);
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

// runProof runs one shared proof case (S01 step 6, S18) with fake clock, connectors and model answers.
async function runProof(commandArguments: string[]): Promise<number> {
  const casePath = commandArguments[1];
  if (casePath === undefined || casePath.startsWith("--")) {
    process.stderr.write(`${usageText}\n`);
    return exitUsage;
  }
  const proofCase = JSON.parse(readFileSync(casePath, "utf8")) as Record<string, any>;
  if (proofCase.schema_version !== 1) {
    throw new Error("proof case must have schema_version 1");
  }
  const sampleStubs = proofCase.sample_stubs === true;
  const clock = new VirtualClock(new Date(proofCase.now ?? Date.now()));
  const now = (): Date => clock.now();
  const stateDirectory = mkdtempSync(join(tmpdir(), "forge-proof-"));
  try {
    const runId = (proofCase.run_id as string | undefined) ?? newRunId(now);
    const answers = (proofCase.answers ?? {}) as Record<string, any>;
    const proofWorkflow = sampleStubs ? stubWorkflow(workflow) : workflow;
    const summary = await runWorkflowOnce(proofWorkflow, {
      runId,
      mode: "simulate",
      clock,
      stateDirectory,
      projectDirectory,
      version: workflow.version,
      llm: proofLlm(answers.models ?? {}),
      connectors: proofConnectors(workflow, answers.connectors ?? {}, sampleStubs),
      effectGate: new EffectGate({
        mode: "simulate",
        now,
        ledgerPath: join(stateDirectory, "ledger.jsonl"),
        simulateResult: (request: { node_id: string }) => sampleOutputOfNode(workflow, request.node_id, now()),
      }),
      idempotencyStore: new IdempotencyStore(idempotencyStorePath(stateDirectory), now),
      seedBase: runId,
      traceFile: join(stateDirectory, "trace.jsonl"),
      decideApproval: async () => "approved",
    });
    const line: Record<string, unknown> = {
      schema_version: 1,
      case_id: String(proofCase.id ?? ""),
      framework: "typescript",
      status: summary.status,
      nodes_run: summary.nodes_run,
      nodes_skipped: summary.nodes_skipped,
      framework_steps: 0,
    };
    if (summary.failed_node !== undefined) {
      line.failed_node = summary.failed_node;
    }
    if (summary.error_code !== undefined) {
      line.error_code = summary.error_code;
    }
    process.stdout.write(`${JSON.stringify(line)}\n`);
    const expect = (proofCase.expect ?? {}) as Record<string, unknown>;
    const failed = Object.entries(expect).some(([field, value]) => (summary as Record<string, unknown>)[field] !== value);
    return failed ? exitFailed : exitSucceeded;
  } finally {
    rmSync(stateDirectory, { recursive: true, force: true });
  }
}

// stubWorkflow replaces body-node runners with schema-sample stubs for the preflight run before the builder.
function stubWorkflow(baseWorkflow: typeof workflow): typeof workflow {
  const bodies = new Set(["llm", "agent", "transform", "check", "branch"]);
  const nodes: typeof baseWorkflow.nodes = {};
  for (const [nodeId, node] of Object.entries(baseWorkflow.nodes)) {
    if (!bodies.has(node.definition.kind)) {
      nodes[nodeId] = node;
      continue;
    }
    nodes[nodeId] = {
      definition: node.definition,
      run: async (_context, inputs) => {
        if (node.definition.kind === "check") {
          return { passed: true, failures: [] };
        }
        if (node.definition.kind === "branch") {
          return { take: baseWorkflow.edges.filter((edge) => edge[0] === nodeId).map((edge) => edge[1]) };
        }
        const schemaName = node.definition.output_schema;
        if (schemaName !== undefined && schemas[schemaName] !== undefined) {
          return sampleFromSchema(schemas[schemaName], new Date(), nodeId);
        }
        return { simulated: true };
      },
    };
  }
  return { ...baseWorkflow, nodes };
}

// sampleOutputOfNode builds the schema sample of one node's output.
function sampleOutputOfNode(
  sourceWorkflow: typeof workflow,
  nodeId: string,
  moment: Date,
): unknown {
  const schemaName = sourceWorkflow.nodes[nodeId]?.definition.output_schema;
  if (schemaName !== undefined && schemas[schemaName] !== undefined) {
    return sampleFromSchema(schemas[schemaName], moment, nodeId);
  }
  return { simulated: true };
}

// sampleFromSchema builds one sample value for a JSON Schema, filling object properties.
function sampleFromSchema(schema: any, moment: Date, key: string): unknown {
  if (schema === null || typeof schema !== "object") {
    return null;
  }
  if (schema.type === "object") {
    const sample: Record<string, unknown> = {};
    for (const [name, property] of Object.entries((schema.properties ?? {}) as Record<string, any>)) {
      sample[name] = fieldSample(property, moment, key);
    }
    return sample;
  }
  return fieldSample(schema, moment, key);
}

// fieldSample builds one field's sample value from its type or first listed choice.
function fieldSample(schema: any, moment: Date, key: string): unknown {
  if (schema === null || typeof schema !== "object") {
    return null;
  }
  if (Array.isArray(schema.enum) && schema.enum.length > 0) {
    return schema.enum[0];
  }
  if (schema.type === "string") {
    if (schema.format === "date-time") {
      return moment.toISOString();
    }
    if (schema.format === "date") {
      return "2027-01-01";
    }
    if (schema.format === "uri") {
      return "https://example.com";
    }
    if (schema.format === "email") {
      return "person@example.com";
    }
    return `sample-${key}`;
  }
  if (schema.type === "integer" || schema.type === "number") {
    return 0;
  }
  if (schema.type === "boolean") {
    return false;
  }
  if (schema.type === "array") {
    return [];
  }
  if (schema.type === "object") {
    return sampleFromSchema(schema, moment, key);
  }
  return null;
}

// proofLlm answers model calls from the case's recorded answers, in call order.
function proofLlm(models: Record<string, any[]>): LlmClient {
  const answers: any[] = [];
  for (const nodeId of Object.keys(models).sort()) {
    const group = models[nodeId];
    if (Array.isArray(group)) {
      answers.push(...group);
    }
  }
  let index = 0;
  return {
    complete: async (): Promise<LlmResponse> => {
      if (answers.length === 0) {
        return { text: "", json: null, model: "proof-model", stopReason: "end_turn", inputTokens: 0, outputTokens: 0 };
      }
      const answer = answers[Math.min(index, answers.length - 1)];
      index += 1;
      if (answer.fails !== undefined) {
        const error = new Error(String(answer.fails.message ?? "model failed")) as Error & { code?: string };
        error.code = String(answer.fails.code ?? "model_failed");
        throw error;
      }
      const returns = answer.returns ?? {};
      return {
        text: String(returns.text ?? ""),
        json: returns.json ?? null,
        model: "proof-model",
        stopReason: "end_turn",
        inputTokens: 0,
        outputTokens: 0,
      };
    },
  };
}

// proofConnectors answers connector calls from the case's recorded answers, or sample outputs in stub mode.
function proofConnectors(sourceWorkflow: typeof workflow, connectorAnswers: Record<string, any[]>, sampleStubs: boolean) {
  const positions = new Map<string, number>();
  const sampleByOperation = new Map<string, unknown>();
  for (const node of Object.values(sourceWorkflow.nodes)) {
    const operation = node.definition.operation;
    if (operation !== undefined) {
      sampleByOperation.set(operation, sampleOutputOfNode(sourceWorkflow, node.definition.id, new Date()));
    }
  }
  const take = (key: string, answers: any[]): any => {
    const position = positions.get(key) ?? 0;
    positions.set(key, position + 1);
    return answers[Math.min(position, answers.length - 1)];
  };
  const findAnswers = (name: string, operation: string): any[] | undefined => {
    for (const key of [`${name}.${operation}`, `${name}`, `${operation}`]) {
      if (Array.isArray(connectorAnswers[key]) && connectorAnswers[key].length > 0) {
        return connectorAnswers[key];
      }
    }
    for (const key of Object.keys(connectorAnswers).sort()) {
      if ((key.startsWith(`${name}.`) || key.endsWith(`.${name}`)) && Array.isArray(connectorAnswers[key])) {
        return connectorAnswers[key];
      }
    }
    return undefined;
  };
  return {
    get: async (name: string) => ({
      name,
      call: async (operation: string) => {
        const answers = findAnswers(name, operation);
        if (answers !== undefined) {
          const answer = take(`${name}.${operation}`, answers);
          if (answer.fails !== undefined) {
            const error = new Error(String(answer.fails.message ?? "connector failed")) as Error & { code?: string };
            error.code = String(answer.fails.code ?? "connector_failed");
            throw error;
          }
          return answer.returns;
        }
        if (sampleStubs && sampleByOperation.has(operation)) {
          return sampleByOperation.get(operation);
        }
        return {};
      },
      close: async () => {},
    }),
  };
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
