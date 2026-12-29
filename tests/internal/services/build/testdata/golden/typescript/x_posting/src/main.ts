// src/main.ts — the entry point of a generated project (spec S34 §4.9, R30).
//   --check                          load every module and print the check line
//   --run-once [--run-id <id>]       run the workflow once, live
//   --simulate --window <n>h|<n>d …  simulate it (S35's runtime/sim/run_simulation.ts; exit 4 = runs failed)
//   --eval-node <id> --case <file>   evaluate one node (S40's eval_runner.ts)
//   --proof <case>                   run one shared proof case with fake clock, connectors and model
// The offline guard comes first: it must be on before a step body loads.
import "./forge/offline_guard.ts";

import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { SystemClock, VirtualClock } from "./runtime/clock.ts";
import { EffectGate } from "./runtime/effect_gate.ts";
import { IdempotencyStore, idempotencyStorePath } from "./runtime/idempotency_store.ts";
import { newRunId } from "./runtime/ledger.ts";
import { createAnthropicLlmClient } from "./runtime/llm_client.ts";
import type { LlmClient, LlmRequest, LlmResponse } from "./runtime/llm_client.ts";
import { WorkflowError } from "./forge/workflow_errors.ts";
import type { WorkflowErrorCode } from "./forge/workflow_errors.ts";
import type { ApprovalDecision } from "./runtime/sim/simulation_types.ts";
import { runTracePath } from "./runtime/tracing.ts";
import { checkWorkflow } from "./forge/check_project.ts";
import { LiveEffectGate, loadLiveConnectors } from "./forge/connectors.ts";
import { hideSecrets, secretValuesOf } from "./forge/failure_log.ts";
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
// The optional Agent SDK proof hooks of a Node engine product.
const agentSdkProofModulePath = "./forge/agent_sdk_proof.ts";

// Exit codes of main.ts.
const exitSucceeded = 0;
const exitFailed = 1;
const exitUsage = 2;
const exitWaitingApproval = 3;

// main picks the mode from the first argument and returns the exit code.
async function main(commandArguments: string[]): Promise<number> {
  const mode = commandArguments[0];
  if (mode === "--check") {
    process.stdout.write(`${JSON.stringify(checkWorkflow(workflow, productFramework()))}\n`);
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
      liveFiles: true,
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

// productFramework reads forge.target from package.json, or "typescript" when there is none.
function productFramework(): string {
  try {
    const packageDocument = JSON.parse(readFileSync(join(projectDirectory, "package.json"), "utf8")) as { forge?: { target?: unknown } };
    const target = packageDocument.forge?.target;
    return typeof target === "string" && target !== "" ? target : "typescript";
  } catch {
    return "typescript";
  }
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
  const stubNodes = Array.isArray(proofCase.stub_nodes) ? new Set<string>(proofCase.stub_nodes.map((id: unknown) => String(id))) : undefined;
  const answers = (proofCase.answers ?? {}) as Record<string, any>;
  const standInServer = typeof proofCase.stand_in_server === "string" ? proofCase.stand_in_server.trim().replace(/\/+$/, "") : "";
  const stateDirectory = mkdtempSync(join(tmpdir(), "forge-proof-"));
  try {
    const framework = productFramework();
    let agentProofHook: any = undefined;
    if (isPartOfProject(agentSdkProofModulePath)) {
      const hookModule = await import(agentSdkProofModulePath);
      agentProofHook = hookModule.createProofAgentHook(proofCase);
    }
    const runsInput = Array.isArray(proofCase.runs) && proofCase.runs.length > 0
      ? proofCase.runs
      : [{ run_id: proofCase.run_id, now: proofCase.now }];
    const sends: Record<string, unknown>[] = [];
    const runs: Record<string, unknown>[] = [];
    let sdkMissing = false;
    for (const runSpec of runsInput) {
      const clock = new VirtualClock(new Date(runSpec.now ?? proofCase.now ?? Date.now()));
      const now = (): Date => clock.now();
      const runId = String(runSpec.run_id ?? proofCase.run_id ?? newRunId(now));
      const runSends: Record<string, unknown>[] = [];
      const proofWorkflow = workflowForProof(workflow, answers, sampleStubs, stubNodes, proofCase.stub_outputs);
      agentProofHook?.beginRun();
      const summary = await runWorkflowOnce(proofWorkflow, {
        runId,
        mode: "simulate",
        clock,
        stateDirectory,
        projectDirectory,
        version: workflow.version,
        llm: proofLlm(answers.models ?? {}, standInServer),
        connectors: proofConnectors(workflow, answers.connectors ?? {}, sampleStubs, standInServer),
        effectGate: new ProofEffectGate({
          stateDirectory,
          now,
          workflow,
          sends: runSends,
          refusal: proofRefusal(answers),
          simulateResult: (request: { node_id: string }) => sampleOutputOfNode(workflow, request.node_id, now()),
        }),
        idempotencyStore: new IdempotencyStore(idempotencyStorePath(stateDirectory), now),
        seedBase: runId,
        traceFile: join(stateDirectory, "runs", runId, "trace.jsonl"),
        decideApproval: proofApproval(answers),
        fetchText: proofFetch(answers.feeds ?? {}, standInServer),
        reportNodeFailure: (failure) => reportProofFailure(failure.nodeId, failure.message, stateDirectory),
      });
      if (summary.status !== "succeeded") {
        agentProofHook?.failRun?.();
      }
      const runFacts = agentProofHook?.finishRun();
      if (runFacts?.sdkMissing === true) {
        sdkMissing = true;
        break;
      }
      sends.push(...runSends);
      const runLine: Record<string, unknown> = {
        run_id: runId,
        status: summary.status,
        nodes_run: summary.nodes_run,
        nodes_skipped: summary.nodes_skipped,
        outputs: readProofOutputs(stateDirectory, runId),
        sends: runSends,
      };
      if (summary.failed_node !== undefined) {
        runLine.failed_node = summary.failed_node;
      }
      if (summary.error_code !== undefined) {
        runLine.error_code = summary.error_code;
      }
      runs.push(runLine);
    }
    if (!sdkMissing && agentProofHook !== undefined && typeof agentProofHook.probe === "function") {
      await agentProofHook.probe({ projectDirectory, stateDirectory, now: () => new Date() });
      if (agentProofHook.facts?.().sdkMissing === true) {
        sdkMissing = true;
      }
    }
    if (sdkMissing) {
      const missingLine = {
        schema_version: 1,
        case_id: String(proofCase.id ?? ""),
        framework,
        framework_steps: 0,
        status: "not_done",
        reason: "not done: Agent SDK is not installed",
      };
      process.stdout.write(`${JSON.stringify(missingLine)}\n`);
      return exitSucceeded;
    }
    let failureLogs = 0;
    const failureLogPath = join(stateDirectory, "logs", "failures.log");
    if (existsSync(failureLogPath)) {
      failureLogs = readFileSync(failureLogPath, "utf8").split("\n").filter((line) => line.trim() !== "").length;
    }
    const lastRun = (runs[runs.length - 1] ?? { status: "failed", nodes_run: 0, nodes_skipped: 0 }) as Record<string, any>;
    const status = runs.length > 0 && runs.every((run) => run.status === "succeeded") ? "succeeded" : "failed";
    const facts = agentProofHook?.facts() ?? {};
    const line: Record<string, unknown> = {
      schema_version: 1,
      case_id: String(proofCase.id ?? ""),
      framework,
      status,
      nodes_run: lastRun.nodes_run,
      nodes_skipped: lastRun.nodes_skipped,
      framework_steps: typeof facts.frameworkSteps === "number" ? facts.frameworkSteps : 0,
      sends,
      failure_logs: failureLogs,
      runs,
      outputs: lastRun.outputs ?? {},
    };
    if (agentProofHook !== undefined) {
      line.agent_proof_checked = facts.checked === true && facts.failed !== true;
      line.agent_tools_only_allowed = facts.allowedOnly === true && facts.failed !== true;
      line.agent_stopped_at_limit = facts.stoppedAtLimit === true;
      line.agent_tool_calls = facts.toolCalls ?? 0;
    }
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

// proofRefusal returns the refusal answer for sends, or undefined when sends succeed.
function proofRefusal(answers: Record<string, any>): { code: WorkflowErrorCode; message: string } | undefined {
  if (answers.email !== undefined && typeof answers.email === "object" && answers.email !== null) {
    const email = answers.email as Record<string, any>;
    const fails = typeof email.fails === "object" && email.fails !== null ? (email.fails as Record<string, any>) : email;
    if (answers.refuse_sends === true || typeof fails.code === "string" || typeof fails.message === "string" || email.refuse === true) {
      return { code: (String(fails.code ?? "send_failed") === "fetch_failed" ? "fetch_failed" : "send_failed"), message: String(fails.message ?? "the email was refused") };
    }
  }
  if (answers.refuse_sends === true) {
    return { code: "send_failed", message: "the email was refused" };
  }
  return undefined;
}

// proofApprovalDecision keeps only the three decisions a simulation may answer.
function proofApprovalDecision(value: unknown): ApprovalDecision {
  if (value === "approved" || value === "rejected" || value === "timed_out") {
    return value;
  }
  return "approved";
}

// proofApproval answers human steps from the case approval answer.
function proofApproval(answers: Record<string, any>): (question: { nodeId: string; summary: string }) => Promise<ApprovalDecision> {
  const approval = answers.approval;
  return async (question: { nodeId: string; summary: string }): Promise<ApprovalDecision> => {
    if (typeof approval === "string") {
      return proofApprovalDecision(approval);
    }
    if (typeof approval === "object" && approval !== null) {
      const chosen = (approval as Record<string, unknown>)[question.nodeId];
      if (typeof chosen === "string") {
        return proofApprovalDecision(chosen);
      }
    }
    return "approved";
  };
}

// proofFetch answers feed/HTTP reads from the case's fixtures, or from the local stand-in server when one is set.
function proofFetch(feeds: Record<string, any>, standInServer = "") {
  return async (url: string): Promise<any> => {
    if (standInServer !== "") {
      const response = await fetch(`${standInServer}/feed?url=${encodeURIComponent(url)}`);
      if (!response.ok) {
        throw new Error(`stand-in feed server answered ${response.status}`);
      }
      return response.json();
    }
    const response = feeds[url] ?? feeds["*"];
    if (response === undefined) {
      throw new Error(`no proof fixture for ${url}`);
    }
    if (typeof response === "object" && response !== null && typeof response.fails === "object" && response.fails !== null) {
      throw new Error(String(response.fails.message ?? "fixture failed"));
    }
    return response;
  };
}

// reportProofFailure prints why a step failed on stderr: the proof line on stdout names only the step and its code, and
// forge build shows this text to the model that repairs the step.
function reportProofFailure(nodeId: string, message: string, stateDirectory: string): void {
  const safeMessage = hideSecrets(message, secretValuesOf(workflow.secrets ?? [], process.env, stateDirectory));
  process.stderr.write(`step ${nodeId} failed: ${safeMessage}\n`);
}

// readProofOutputs loads the saved step outputs of one proof run.
function readProofOutputs(stateDirectory: string, runId: string): Record<string, unknown> {
  const outputs: Record<string, unknown> = {};
  const folder = join(stateDirectory, "runs", runId, "outputs");
  if (!existsSync(folder)) {
    return outputs;
  }
  for (const name of readdirSync(folder).sort()) {
    if (!name.endsWith(".json")) {
      continue;
    }
    try {
      outputs[name.slice(0, -5)] = JSON.parse(readFileSync(join(folder, name), "utf8"));
    } catch {
      // Skip an unreadable output.
    }
  }
  return outputs;
}

// ProofEffectGate captures writes, counts send attempts and refuses sends when asked.
class ProofEffectGate extends EffectGate {
  private readonly sends: Record<string, unknown>[];
  private readonly refusal: { code: WorkflowErrorCode; message: string } | undefined;
  constructor(options: {
    stateDirectory: string; now: () => Date; workflow: typeof workflow; sends: Record<string, unknown>[];
    refusal: { code: WorkflowErrorCode; message: string } | undefined; simulateResult: (request: { node_id: string }) => unknown;
  }) {
    super({ mode: "simulate", now: options.now, ledgerPath: join(options.stateDirectory, "ledger.jsonl"), simulateResult: options.simulateResult });
    this.sends = options.sends;
    this.refusal = options.refusal;
  }
  async perform(request: any): Promise<any> {
    if (request.effects === "write" || request.effects === "external_write") {
      this.sends.push({
        node_id: request.node_id,
        connector: request.connector,
        operation: request.operation,
        payload: request.payload,
        refused: this.refusal !== undefined,
      });
      if (this.refusal !== undefined) {
        throw new WorkflowError(this.refusal.code, request.node_id, this.refusal.message);
      }
    }
    return super.perform(request);
  }
}

// workflowForProof replaces stubbed steps with schema/block example outputs.
function workflowForProof(
  baseWorkflow: typeof workflow,
  answers: Record<string, any>,
  sampleStubs: boolean,
  stubNodes: Set<string> | undefined,
  topLevelStubOutputs: unknown,
): typeof workflow {
  const stubOutputs = (topLevelStubOutputs ?? answers.stub_outputs ?? {}) as Record<string, unknown>;
  const nodes: typeof baseWorkflow.nodes = {};
  for (const [nodeId, node] of Object.entries(baseWorkflow.nodes)) {
    const kind = node.definition.kind;
    const shouldStub = kind !== "trigger" && kind !== "human" && (sampleStubs || (stubNodes !== undefined && stubNodes.has(nodeId)));
    if (!shouldStub) {
      nodes[nodeId] = node;
      continue;
    }
    nodes[nodeId] = {
      definition: node.definition,
      run: async (_context, inputs) => {
        if (Object.hasOwn(stubOutputs, nodeId)) {
          const value = stubOutputs[nodeId];
          if (kind === "branch" && value !== null && typeof value === "object" && !Array.isArray(value)) {
            const successors = baseWorkflow.edges.filter((edge) => edge[0] === nodeId).map((edge) => edge[1]);
            const take = (value as Record<string, unknown>).take;
            if (!Array.isArray(take) || take.length === 0 || take.some((entry) => !successors.includes(String(entry)))) {
              return { ...(value as Record<string, unknown>), take: successors };
            }
          }
          return value;
        }
        if (kind === "check") {
          return { passed: true, failures: [] };
        }
        if (kind === "branch") {
          return { take: baseWorkflow.edges.filter((edge) => edge[0] === nodeId).map((edge) => edge[1]) };
        }
        if (kind === "store") {
          return { key: "sample", seen: false };
        }
        if (kind === "map") {
          return { items: [] };
        }
        return sampleOutputOfNode(baseWorkflow, nodeId, new Date());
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
function proofLlm(models: Record<string, any[]>, standInServer = ""): LlmClient {
  const answers: any[] = [];
  for (const nodeId of Object.keys(models).sort()) {
    const group = models[nodeId];
    if (Array.isArray(group)) {
      answers.push(...group);
    }
  }
  let index = 0;
  return {
    complete: async (request: LlmRequest): Promise<LlmResponse> => {
      if (standInServer !== "") {
        const response = await fetch(`${standInServer}/model`, {
          method: "POST", headers: { "content-type": "application/json" },
          body: JSON.stringify({ prompt: request.prompt, model: request.model ?? null, output_schema: request.outputSchema ?? null }),
        });
        if (!response.ok) {
          throw new Error(`stand-in model server answered ${response.status}`);
        }
        const returns = await response.json() as Record<string, any>;
        return { text: String(returns.text ?? ""), json: returns.json ?? null, model: "proof-model", stopReason: "end_turn", inputTokens: 0, outputTokens: 0 };
      }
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
function proofConnectors(sourceWorkflow: typeof workflow, connectorAnswers: Record<string, any[]>, sampleStubs: boolean, standInServer = "") {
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
      call: async (operation: string, input?: unknown) => {
        if (standInServer !== "") {
          const response = await fetch(`${standInServer}/connector/${encodeURIComponent(name)}/${encodeURIComponent(operation)}`, {
            method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ input }),
          });
          if (!response.ok) {
            throw new Error(`stand-in connector server answered ${response.status}`);
          }
          const body = await response.json() as Record<string, any>;
          return body.returns ?? body;
        }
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
