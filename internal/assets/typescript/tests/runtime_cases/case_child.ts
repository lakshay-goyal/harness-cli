// case_child.ts runs ONE run of a case in its own process, so a kill is a real process exit.
//   node case_child.ts <tree> <case file> <run index> <work folder>
// It loads the real runtime files from the tree (see case_tree.ts), fakes only the connectors, the model, the node
// bodies and the clock, runs runWorkflowOnce and writes <work>/result-<run index>.json. A fake answer {"kill": true}
// ends the process at once with exit code 137. Every fake call is first appended to <work>/calls.jsonl.

import { appendFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const [treeDirectory, caseFile, runIndexText, workDirectory] = process.argv.slice(2);
const caseData = JSON.parse(readFileSync(caseFile, "utf8"));
const runIndex = Number(runIndexText);
const run = caseData.runs[runIndex];
const stateDirectory = join(workDirectory, "state");
const projectDirectory = join(workDirectory, "project");
const callsPath = join(workDirectory, "calls.jsonl");
const killExitCode = 137;

// loadModule imports one file of the tree.
async function loadModule(relativePath: string): Promise<any> {
  return import(pathToFileURL(join(treeDirectory, relativePath)).href);
}

// earlierCallCount counts the calls of a target made by this process and by every earlier one.
function earlierCallCount(target: string): number {
  if (!existsSync(callsPath)) {
    return 0;
  }
  const lines = readFileSync(callsPath, "utf8").split("\n").filter((line) => line !== "");
  return lines.filter((line) => JSON.parse(line).target === target).length;
}

// nextAnswer records the call and returns the answer the case holds for it.
function nextAnswer(group: string, key: string, target: string, input: unknown): any {
  const list = caseData.answers?.[group]?.[key];
  if (list === undefined) {
    throw new Error(`the case has no answers for ${target}`);
  }
  const answer = list[Math.min(earlierCallCount(target), list.length - 1)];
  appendFileSync(callsPath, `${JSON.stringify({ run: runIndex, target, input: input ?? null })}\n`);
  if (answer.kill === true) {
    process.exit(killExitCode);
  }
  return answer;
}

// failureOf turns a "fails" answer into the error a real fake would throw.
function failureOf(fails: any): Error {
  return Object.assign(new Error(fails.message ?? "the fake failed"), { code: fails.code ?? "fake_failed" });
}

const runtimeClock = await loadModule("src/runtime/clock.ts");
const clock = new runtimeClock.VirtualClock(new Date(run.now));
const now = (): Date => clock.now();
const connectorClientModule = await loadModule("src/runtime/connector_client.ts");
const runNodeModule = await loadModule("src/forge/run_node.ts");
const runWorkflowModule = await loadModule("src/forge/run_workflow.ts");
const blocksModule = await loadModule("src/forge/blocks.ts");
const connectorsModule = await loadModule("src/forge/connectors.ts");
const idempotencyModule = await loadModule("src/runtime/idempotency_store.ts");
const tracingModule = await loadModule("src/runtime/tracing.ts");

Object.assign(process.env, run.environment ?? {});

// makeConnector returns the fake client of one connector.
function makeConnector(name: string): any {
  return {
    name,
    call: async (operation: string, input: unknown) => {
      const answer = nextAnswer("connectors", `${name}.${operation}`, `${name}.${operation}`, input);
      if (answer.fails?.status !== undefined) {
        throw new connectorClientModule.ConnectorCallError({ connector: name, operation, kind: "status", status: answer.fails.status });
      }
      if (answer.fails !== undefined) {
        throw failureOf(answer.fails);
      }
      return structuredClone(answer.returns);
    },
    close: async () => {},
  };
}

const connectorClients: Record<string, any> = {};
const registry = {
  get: async (name: string) => {
    connectorClients[name] = connectorClients[name] ?? makeConnector(name);
    return connectorClients[name];
  },
};

// The fake model finds its node from the prompt file, which holds "node:<id>".
const llm = {
  complete: async (request: any) => {
    const nodeId = /^node:([a-z0-9_]+)/.exec(request.prompt)![1];
    const answer = nextAnswer("models", nodeId, `model:${nodeId}`, request.prompt);
    if (answer.fails !== undefined) {
      throw failureOf(answer.fails);
    }
    const text = answer.returns.text ?? "";
    return { text, json: answer.returns.json, model: "fake-model", stopReason: "end_turn", inputTokens: 1, outputTokens: 1 };
  },
};

// retryPolicy is the policy of a node: `retries` more tries, no waiting.
function retryPolicy(retries: number): any {
  return { retryOn: ["429", "5xx", "timeout"], maxRetries: retries, backoff: "none", respectRetryAfter: false, baseDelayMilliseconds: 1, maxDelayMilliseconds: 1, maxRetryAfterSeconds: 10, seed: 1 };
}

// definitionOf turns a case node into the node definition the runtime reads.
function definitionOf(node: any): any {
  const definition: any = { id: node.id, kind: node.kind, effects: node.effects ?? "none", inputs: node.inputs ?? {}, replay: node.replay ?? "safe", retry: retryPolicy(node.retries ?? 0) };
  for (const field of ["connector", "operation", "idempotency_key", "on_fail", "output_schema", "human", "timeout_ms", "model", "block", "settings"]) {
    if (node[field] !== undefined) {
      definition[field] = node[field];
    }
  }
  return definition;
}

// stepBody is the fake body of an agent, transform, check or branch node.
function stepBody(nodeId: string): (inputs: unknown) => Promise<unknown> {
  return async (inputs: unknown) => {
    const answer = nextAnswer("steps", nodeId, `step:${nodeId}`, inputs);
    if (answer.fails !== undefined) {
      throw failureOf(answer.fails);
    }
    return structuredClone(answer.returns);
  };
}

// runFunctionOf returns the run function of a node: the real block of a block node, else the real run…Node function
// of its kind, with a fake body.
function runFunctionOf(definition: any): any {
  if (definition.block !== undefined) {
    return (context: any, inputs: any) => blocksModule.runBlockNode(definition, context, inputs);
  }
  const body = stepBody(definition.id);
  const buildPrompt = (promptText: string): string => promptText;
  const byKind: Record<string, any> = {
    trigger: (context: any, inputs: any) => runNodeModule.runTriggerNode(definition, context, inputs),
    action: (context: any, inputs: any) => runNodeModule.runActionNode(definition, context, inputs),
    llm: (context: any, inputs: any) => runNodeModule.runLlmNode(definition, context, inputs, buildPrompt),
    agent: (context: any, inputs: any) => runNodeModule.runAgentNode(definition, context, inputs, body),
    transform: (context: any, inputs: any) => runNodeModule.runTransformNode(definition, context, inputs, body),
    check: (context: any, inputs: any) => runNodeModule.runCheckNode(definition, context, inputs, body),
    branch: (context: any, inputs: any) => runNodeModule.runBranchNode(definition, context, inputs, body),
    map: (context: any, inputs: any) => runNodeModule.runMapNode(definition, context, inputs),
    wait: (context: any, inputs: any) => runNodeModule.runWaitNode(definition, context, inputs),
    human: (context: any, inputs: any) => runNodeModule.runHumanNode(definition, context, inputs),
    store: (context: any, inputs: any) => runNodeModule.runStoreNode(definition, context, inputs),
  };
  return byKind[definition.kind];
}

// buildWorkflow builds the WorkflowModule of the case.
function buildWorkflow(): any {
  const nodes: Record<string, any> = {};
  for (const node of caseData.workflow.nodes) {
    const definition = definitionOf(node);
    nodes[node.id] = { definition, run: runFunctionOf(definition) };
  }
  return {
    specHash: "a".repeat(64),
    version: "1.0.0",
    trigger: caseData.workflow.trigger ?? { type: "manual" },
    order: caseData.workflow.nodes.map((node: any) => node.id),
    edges: caseData.workflow.edges,
    nodes,
    notifyTarget: caseData.workflow.notify_target ?? "",
    secrets: caseData.workflow.secrets ?? [],
  };
}

mkdirSync(projectDirectory, { recursive: true });
for (const node of caseData.workflow.nodes) {
  if (node.kind === "llm") {
    mkdirSync(join(projectDirectory, "prompts"), { recursive: true });
    writeFileSync(join(projectDirectory, "prompts", `${node.id}.md`), `node:${node.id}\n`);
  }
}

const options = {
  runId: run.run_id,
  mode: "live",
  clock,
  stateDirectory,
  projectDirectory,
  version: "1.0.0",
  llm,
  connectors: registry,
  effectGate: new connectorsModule.LiveEffectGate(registry, now),
  idempotencyStore: new idempotencyModule.IdempotencyStore(idempotencyModule.idempotencyStorePath(stateDirectory), now),
  seedBase: run.run_id,
  traceFile: tracingModule.runTracePath(stateDirectory, run.run_id),
};

let result: any;
try {
  result = { summary: await runWorkflowModule.runWorkflowOnce(buildWorkflow(), options) };
} catch (error: any) {
  result = { thrown: { code: typeof error?.code === "string" ? error.code : null, message: String(error?.message ?? error) } };
}
writeFileSync(join(workDirectory, `result-${runIndex}.json`), JSON.stringify(result));
