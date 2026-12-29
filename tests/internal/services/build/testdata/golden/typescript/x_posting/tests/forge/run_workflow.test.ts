// run_workflow.test.ts tests the run loop, main.ts and the simulation seam of a generated project
// (spec S34 T40, T41, T45, T46) and the live connectors of §4.9. It runs inside a compiled project (S34 T42).
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { cpSync, existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { checkApproval, approvalFilePath } from "../../src/runtime/approvals.ts";
import { VirtualClock } from "../../src/runtime/clock.ts";
import { createFixtureConnectorClient } from "../../src/runtime/connector_client.ts";
import type { ConnectorFixture, FixtureConnectorClient } from "../../src/runtime/connector_client.ts";
import { EffectGate } from "../../src/runtime/effect_gate.ts";
import { IdempotencyStore } from "../../src/runtime/idempotency_store.ts";
import { readLedger } from "../../src/runtime/ledger.ts";
import { createFixtureLlmClient } from "../../src/runtime/llm_client.ts";
import { readRunRecord, readTrace, runRecordPath, runTracePath } from "../../src/runtime/tracing.ts";
import { LiveEffectGate, loadLiveConnectors } from "../../src/forge/connectors.ts";
import type { NodeContext, NodeDefinition } from "../../src/forge/node_context.ts";
import { runActionNode, runBranchNode, runCheckNode, runHumanNode, runTransformNode } from "../../src/forge/run_node.ts";
import { runWorkflowOnce } from "../../src/forge/run_workflow.ts";
import type { WorkflowModule } from "../../src/forge/run_workflow.ts";
import { toSimulationTrigger, toSimulationWorkflow } from "../../src/forge/simulation_adapter.ts";
import { WorkflowError } from "../../src/forge/workflow_errors.ts";
import {
  fixtureContextOptions,
  fixtureDefinition,
  fixtureRegistry,
  fixtureRetryPolicy,
  fixtureRunId,
  fixtureStart,
  fixtureVersion,
  fixtureWorkflow,
} from "./fixtures/workflow_fixture.ts";
import type { FixtureNode } from "./fixtures/workflow_fixture.ts";

const runWorkflowTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-run-workflow-"));
after(() => {
  rmSync(runWorkflowTemporaryRoot, { recursive: true, force: true });
});

// runWorkflowProjectRoot is the compiled project this test file lives in (tests/forge/ is two folders down).
const runWorkflowProjectRoot = fileURLToPath(new URL("../../", import.meta.url));

let runWorkflowFolderCounter = 0;

// runWorkflowNewFolder returns a fresh empty folder for one test.
function runWorkflowNewFolder(): string {
  runWorkflowFolderCounter += 1;
  const folder = join(runWorkflowTemporaryRoot, `case-${runWorkflowFolderCounter}`);
  mkdirSync(folder, { recursive: true });
  return folder;
}

// runWorkflowTransform returns a transform node whose body records its id and returns { from: id, inputs }.
function runWorkflowTransform(id: string, ranNodes: string[], inputs: NodeDefinition["inputs"] = {}): FixtureNode {
  const definition = fixtureDefinition(id, "transform", { inputs });
  return {
    definition,
    run: (context: NodeContext, resolvedInputs: Record<string, unknown>) =>
      runTransformNode(definition, context, resolvedInputs, async (bodyInputs: Record<string, unknown>) => {
        ranNodes.push(id);
        return { from: id, inputs: bodyInputs };
      }),
  };
}

// runWorkflowBranch returns a branch node whose body takes the given successors.
function runWorkflowBranch(id: string, take: string[], ranNodes: string[]): FixtureNode {
  const definition = fixtureDefinition(id, "branch");
  return {
    definition,
    run: (context: NodeContext, inputs: Record<string, unknown>) =>
      runBranchNode(definition, context, inputs, async () => {
        ranNodes.push(id);
        return { take };
      }),
  };
}

// runWorkflowFailingCheck returns a check node with the given on_fail whose body always fails.
function runWorkflowFailingCheck(id: string, onFail: string, ranNodes: string[]): FixtureNode {
  const definition = fixtureDefinition(id, "check", { on_fail: onFail, rules: ["short"] });
  return {
    definition,
    run: (context: NodeContext, inputs: Record<string, unknown>) =>
      runCheckNode(definition, context, inputs, async () => {
        ranNodes.push(id);
        return { passed: false, failures: ["too long"] };
      }),
  };
}

// runWorkflowHuman returns a human node with an email channel and a one-hour timeout.
function runWorkflowHuman(id: string): FixtureNode {
  const definition = fixtureDefinition(id, "human", { human: { channel: "email", timeout_ms: 3600000 } });
  return { definition, run: (context: NodeContext, inputs: Record<string, unknown>) => runHumanNode(definition, context, inputs) };
}

// runWorkflowRead returns a read node on the sheets connector with the given retry fields.
function runWorkflowRead(id: string, retryOverrides: Record<string, unknown> = {}): FixtureNode {
  const definition = fixtureDefinition(id, "action", {
    effects: "read",
    connector: "sheets",
    operation: "read_rows",
    retry: fixtureRetryPolicy(retryOverrides),
  });
  return { definition, run: (context: NodeContext, inputs: Record<string, unknown>) => runActionNode(definition, context, inputs) };
}

// runWorkflowPublish returns an external write keyed on fetch.out.row_id.
function runWorkflowPublish(): FixtureNode {
  const definition = fixtureDefinition("publish", "action", {
    effects: "external_write",
    connector: "x",
    operation: "create_post",
    inputs: { row: { node: "fetch" } },
    idempotency_key: [{ node: "fetch", field: "row_id" }],
  });
  return { definition, run: (context: NodeContext, inputs: Record<string, unknown>) => runActionNode(definition, context, inputs) };
}

// runWorkflowSheets returns a fixture client for the sheets connector.
function runWorkflowSheets(calls: ConnectorFixture[]): FixtureConnectorClient {
  return createFixtureConnectorClient({ schema_version: 1, connector: "sheets", calls });
}

// runWorkflowSpanStatuses returns "node:status" for every span of the fixture run.
function runWorkflowSpanStatuses(stateFolder: string): string[] {
  return readTrace(runTracePath(stateFolder, fixtureRunId)).map((span) => `${span.node_id}:${span.status}`);
}

// T40 (R31): nodes run in order with inputs from earlier outputs; one span per node; the run record ends succeeded.
test("runWorkflowOnce follows order and records spans and the run", async () => {
  const stateFolder = runWorkflowNewFolder();
  const ranNodes: string[] = [];
  const workflow = fixtureWorkflow(
    [
      runWorkflowTransform("a", ranNodes),
      runWorkflowTransform("b", ranNodes, { previous: { node: "a" } }),
      runWorkflowTransform("c", ranNodes, { name: { node: "b", field: "from" } }),
    ],
    [["a", "b"], ["b", "c"]],
  );

  const summary = await runWorkflowOnce(workflow, fixtureContextOptions(stateFolder));

  assert.deepEqual(ranNodes, ["a", "b", "c"]);
  assert.equal(summary.run_id, fixtureRunId);
  assert.equal(summary.status, "succeeded");
  assert.equal(summary.nodes_run, 3);
  assert.equal(summary.nodes_skipped, 0);
  assert.deepEqual(runWorkflowSpanStatuses(stateFolder), ["a:ok", "b:ok", "c:ok"]);
  const record = readRunRecord(runRecordPath(stateFolder, fixtureRunId));
  assert.equal(record?.status, "succeeded");
  assert.equal(record?.spec_hash, workflow.specHash);
  assert.ok(record?.finished_at !== undefined);
});

// T40 (R31): a branch that does not take a successor skips it and everything only reachable through it.
test("runWorkflowOnce skips untaken branches", async () => {
  const stateFolder = runWorkflowNewFolder();
  const ranNodes: string[] = [];
  const workflow = fixtureWorkflow(
    [
      runWorkflowTransform("start", ranNodes),
      runWorkflowBranch("route", ["left"], ranNodes),
      runWorkflowTransform("left", ranNodes),
      runWorkflowTransform("right", ranNodes),
      runWorkflowTransform("after_right", ranNodes),
    ],
    [["start", "route"], ["route", "left"], ["route", "right"], ["right", "after_right"]],
  );

  const summary = await runWorkflowOnce(workflow, fixtureContextOptions(stateFolder));

  assert.deepEqual(ranNodes, ["start", "route", "left"]);
  assert.equal(summary.status, "succeeded");
  assert.equal(summary.nodes_run, 3);
  assert.equal(summary.nodes_skipped, 2);
  assert.deepEqual(runWorkflowSpanStatuses(stateFolder), ["start:ok", "route:ok", "left:ok", "right:skipped", "after_right:skipped"]);
});

// T40 (R31): a branch that names a node that is not a direct successor fails the run with bad_branch_result.
test("runWorkflowOnce fails on a bad branch result", async () => {
  const stateFolder = runWorkflowNewFolder();
  const ranNodes: string[] = [];
  const workflow = fixtureWorkflow([runWorkflowBranch("route", ["nowhere"], ranNodes), runWorkflowTransform("left", ranNodes)], [["route", "left"]]);

  const summary = await runWorkflowOnce(workflow, fixtureContextOptions(stateFolder));

  assert.equal(summary.status, "failed");
  assert.equal(summary.failed_node, "route");
  assert.equal(summary.error_code, "bad_branch_result");
});

// T40 (R21, R31): a failed check with route(fix) runs only fix; with stop the run fails with check_failed.
test("runWorkflowOnce routes failed checks", async () => {
  const routedFolder = runWorkflowNewFolder();
  const stoppedFolder = runWorkflowNewFolder();
  const routedRan: string[] = [];
  const stoppedRan: string[] = [];
  const routedWorkflow = fixtureWorkflow(
    [runWorkflowFailingCheck("review", "route(fix)", routedRan), runWorkflowTransform("post", routedRan), runWorkflowTransform("fix", routedRan)],
    [["review", "post"], ["review", "fix"]],
  );
  const stoppedWorkflow = fixtureWorkflow(
    [runWorkflowFailingCheck("review", "stop", stoppedRan), runWorkflowTransform("post", stoppedRan)],
    [["review", "post"]],
  );

  const routedSummary = await runWorkflowOnce(routedWorkflow, fixtureContextOptions(routedFolder));
  const stoppedSummary = await runWorkflowOnce(stoppedWorkflow, fixtureContextOptions(stoppedFolder));

  assert.deepEqual(routedRan, ["review", "fix"]);
  assert.equal(routedSummary.status, "succeeded");
  assert.deepEqual(runWorkflowSpanStatuses(routedFolder), ["review:ok", "post:skipped", "fix:ok"]);
  assert.deepEqual(stoppedRan, ["review"]);
  assert.equal(stoppedSummary.status, "failed");
  assert.equal(stoppedSummary.failed_node, "review");
  assert.equal(stoppedSummary.error_code, "check_failed");
});

// T40 (R31): in live mode a human node without a decision asks for approval and the run waits.
test("runWorkflowOnce stops at approvals", async () => {
  const stateFolder = runWorkflowNewFolder();
  const ranNodes: string[] = [];
  const workflow = fixtureWorkflow(
    [runWorkflowTransform("draft", ranNodes), runWorkflowHuman("approve"), runWorkflowTransform("publish", ranNodes)],
    [["draft", "approve"], ["approve", "publish"]],
  );
  const options = fixtureContextOptions(stateFolder, { mode: "live" });

  const summary = await runWorkflowOnce(workflow, options);

  assert.equal(summary.status, "waiting_approval");
  assert.deepEqual(ranNodes, ["draft"]);
  const approval = checkApproval(approvalFilePath(stateFolder, fixtureRunId), "approve", () => options.clock.now());
  assert.equal(approval?.status, "pending");
  assert.equal(approval?.channel, "email");
  assert.equal(readRunRecord(runRecordPath(stateFolder, fixtureRunId))?.status, "waiting_approval");
});

// T46 (R29, R35, E41): a connector 401 or 403 is not retried and ends the run with error code unauthorized on
// the span and the summary; a 400 gives connector_error.
test("a connector 401 ends the run with error code unauthorized", async () => {
  const cases: Array<{ status: number; expectedCode: string }> = [
    { status: 401, expectedCode: "unauthorized" },
    { status: 403, expectedCode: "unauthorized" },
    { status: 400, expectedCode: "connector_error" },
  ];
  for (const testCase of cases) {
    const stateFolder = runWorkflowNewFolder();
    const client = runWorkflowSheets([{ operation: "read_rows", failure: { status: testCase.status }, repeat: true }]);
    const workflow = fixtureWorkflow([runWorkflowRead("fetch", { maxRetries: 3 })], []);

    const summary = await runWorkflowOnce(workflow, fixtureContextOptions(stateFolder, { connectors: fixtureRegistry([client]) }));

    assert.equal(client.calls.length, 1, `status ${testCase.status} must not be retried`);
    assert.equal(summary.status, "failed");
    assert.equal(summary.failed_node, "fetch");
    assert.equal(summary.error_code, testCase.expectedCode);
    const spans = readTrace(runTracePath(stateFolder, fixtureRunId));
    assert.equal(spans.length, 1);
    assert.equal(spans[0].status, "error");
    assert.equal(spans[0].error_code, testCase.expectedCode);
  }
});

// runWorkflowMain runs `node src/main.ts …` in a project folder, with FORGE_DIR set to the default .forge.
function runWorkflowMain(projectFolder: string, mainArguments: string[]): { status: number | null; stdout: string; stderr: string } {
  const environment = { ...process.env, FORGE_DIR: ".forge" };
  const result = spawnSync(process.execPath, ["src/main.ts", ...mainArguments], { cwd: projectFolder, encoding: "utf8", timeout: 60000, env: environment });
  return { status: result.status, stdout: result.stdout, stderr: result.stderr };
}

// runWorkflowCopyProjectWithout copies src/ and package.json to a new folder and removes one file from the copy.
function runWorkflowCopyProjectWithout(relativePath: string): string {
  const copyFolder = runWorkflowNewFolder();
  cpSync(join(runWorkflowProjectRoot, "src"), join(copyFolder, "src"), { recursive: true });
  cpSync(join(runWorkflowProjectRoot, "package.json"), join(copyFolder, "package.json"));
  rmSync(join(copyFolder, relativePath), { force: true });
  return copyFolder;
}

// T41 (R26, R30): --check prints the check line and exits 0; an unknown flag exits 2 with usage on stderr.
test("main.ts --check and an unknown flag", () => {
  const checkResult = runWorkflowMain(runWorkflowProjectRoot, ["--check"]);
  const unknownResult = runWorkflowMain(runWorkflowProjectRoot, ["--bogus"]);

  assert.equal(checkResult.status, 0, checkResult.stderr);
  const checkLine = JSON.parse(checkResult.stdout.split("\n")[0]);
  assert.equal(checkLine.ok, true);
  assert.equal(typeof checkLine.nodes, "number");
  assert.match(checkLine.spec_hash, /^[0-9a-f]{64}$/);
  assert.equal(unknownResult.status, 2);
  assert.ok(unknownResult.stderr.trim().length > 0);
});

// T41 (R30): --simulate and --eval-node exit 2 with "<module> is not part of this project" when the module is missing.
test("main.ts modes exit 2 when their module is missing", () => {
  const withoutSimulation = runWorkflowCopyProjectWithout(join("src", "runtime", "sim", "run_simulation.ts"));
  const withoutEvalRunner = runWorkflowCopyProjectWithout(join("src", "eval_runner.ts"));

  const simulateResult = runWorkflowMain(withoutSimulation, ["--simulate", "--window", "1h"]);
  const evalResult = runWorkflowMain(withoutEvalRunner, ["--eval-node", "fetch", "--case", "case.json"]);

  assert.equal(simulateResult.status, 2, simulateResult.stderr);
  assert.match(simulateResult.stderr, /is not part of this project/);
  assert.equal(evalResult.status, 2, evalResult.stderr);
  assert.match(evalResult.stderr, /is not part of this project/);
});

// runWorkflowProjectWithConnectors returns a new project folder whose connectors.json holds the given text,
// or that has no connectors.json when the text is undefined.
function runWorkflowProjectWithConnectors(connectorsText: string | undefined): string {
  const projectFolder = runWorkflowNewFolder();
  if (connectorsText !== undefined) {
    writeFileSync(join(projectFolder, "connectors.json"), connectorsText);
  }
  return projectFolder;
}

// §4.9, Q05: a live registry refuses a missing, unreadable or malformed connectors.json, and a connector without
// a usable entry, with WorkflowError connector_not_configured.
test("loadLiveConnectors refuses a missing or malformed connectors.json", async () => {
  const cases: Array<{ name: string; connectorsText: string | undefined }> = [
    { name: "no connectors.json", connectorsText: undefined },
    { name: "not JSON", connectorsText: "{not json" },
    { name: "wrong schema_version", connectorsText: JSON.stringify({ schema_version: 2, connectors: { x: { command: "npx", args: [] } } }) },
    { name: "no connectors object", connectorsText: JSON.stringify({ schema_version: 1 }) },
    { name: "no entry for the connector", connectorsText: JSON.stringify({ schema_version: 1, connectors: { sheets: { command: "npx", args: [] } } }) },
    { name: "entry without args", connectorsText: JSON.stringify({ schema_version: 1, connectors: { x: { command: "npx" } } }) },
    { name: "entry without command", connectorsText: JSON.stringify({ schema_version: 1, connectors: { x: { args: [] } } }) },
  ];
  for (const testCase of cases) {
    const registry = loadLiveConnectors(runWorkflowProjectWithConnectors(testCase.connectorsText), fixtureVersion);

    const result = registry.get("x");

    await assert.rejects(result, (error: unknown) => {
      assert.ok(error instanceof WorkflowError, `${testCase.name}: expected a WorkflowError`);
      assert.equal(error.code, "connector_not_configured", testCase.name);
      return true;
    });
    await registry.closeAll();
  }
});

// §4.9: the live gate of a workflow sends each write exactly once, with its key, to the connector the write names.
test("LiveEffectGate sends a write once to the connector it names", async () => {
  const xClient = createFixtureConnectorClient({ schema_version: 1, connector: "x", calls: [{ operation: "create_post", result: { post_id: "p1" } }] });
  const sheetsClient = runWorkflowSheets([]);
  const gate = new LiveEffectGate(fixtureRegistry([sheetsClient, xClient]), () => fixtureStart);
  const key = "a".repeat(64);

  const effectResult = await gate.perform({
    run_id: fixtureRunId,
    node_id: "publish",
    connector: "x",
    operation: "create_post",
    effects: "external_write",
    payload: { text: "hello" },
    idempotency_key: key,
  });

  assert.equal(effectResult.mode, "live");
  assert.equal(effectResult.status, "performed");
  assert.deepEqual(effectResult.result, { post_id: "p1" });
  assert.equal(xClient.calls.length, 1);
  assert.equal(xClient.calls[0].idempotencyKey, key);
  assert.deepEqual(xClient.calls[0].input, { text: "hello" });
  assert.equal(sheetsClient.calls.length, 0);
});

// T41 (R30, R31): --run-once without connectors.json fails at the first connector node, prints the RunSummary line
// with error code connector_not_configured and exits 1.
test("main.ts --run-once without connectors.json exits 1 with a failed summary", () => {
  const projectCopy = runWorkflowCopyProjectWithout("connectors.json");

  const runResult = runWorkflowMain(projectCopy, ["--run-once", "--run-id", fixtureRunId]);

  assert.equal(runResult.status, 1, runResult.stderr);
  const summary = JSON.parse(runResult.stdout.split("\n")[0]);
  assert.equal(summary.run_id, fixtureRunId);
  assert.equal(summary.status, "failed");
  assert.equal(summary.error_code, "connector_not_configured");
  assert.equal(readRunRecord(runRecordPath(join(projectCopy, ".forge"), fixtureRunId))?.status, "failed");
});

// T45 (D20): schedule and poll triggers keep their schedule and zone; webhook and manual triggers get no events and UTC.
test("toSimulationTrigger maps every trigger type", () => {
  assert.deepEqual(toSimulationTrigger({ type: "schedule", cron: "0 9 * * 1-5", time_zone: "Europe/London" }), {
    type: "schedule",
    schedule: "0 9 * * 1-5",
    timeZone: "Europe/London",
  });
  assert.deepEqual(toSimulationTrigger({ type: "poll", every: "15m", time_zone: "Europe/Berlin" }), { type: "poll", schedule: "15m", timeZone: "Europe/Berlin" });
  assert.deepEqual(toSimulationTrigger({ type: "webhook" }), { type: "webhook", events: [], timeZone: "UTC" });
});

// runWorkflowSimulationContext builds a fake S35 SimulationRunContext whose files live in runDirectory.
function runWorkflowSimulationContext(runDirectory: string, connectorClient: FixtureConnectorClient, decision: string, seed: number) {
  const clock = new VirtualClock(fixtureStart);
  const now = (): Date => clock.now();
  const questions: Array<{ nodeId: string; summary: string }> = [];
  const context = {
    mode: "simulate" as const,
    simulationRunId: "run-20261209T080000-0a0b0c",
    runId: fixtureRunId,
    fire: 1,
    attempt: 1,
    scheduledAt: fixtureStart,
    clock,
    now,
    seed,
    runtime: {
      effectGate: new EffectGate({ mode: "simulate", now, ledgerPath: join(runDirectory, "ledger.jsonl") }),
      idempotencyStore: new IdempotencyStore(join(runDirectory, "idempotency.jsonl"), now),
      connectorClient,
      llm: createFixtureLlmClient([]),
      traceFile: join(runDirectory, "trace.jsonl"),
    },
    decideApproval: async (question: { nodeId: string; summary: string }) => {
      questions.push(question);
      return decision;
    },
  };
  return { context, questions, clock };
}

// runWorkflowSimulatedPosting is fetch → approve → publish, the shape of the x posting workflow.
function runWorkflowSimulatedPosting(): WorkflowModule {
  return fixtureWorkflow([runWorkflowRead("fetch"), runWorkflowHuman("approve"), runWorkflowPublish()], [["fetch", "approve"], ["approve", "publish"]]);
}

// T45 (R30, R31, D20): runOnce writes through the simulation gate only, sends spans to traceFile, asks
// decideApproval, and keeps the run record in the folder of traceFile, never under the project.
test("toSimulationWorkflow satisfies the S35 seam", async () => {
  const projectDirectory = runWorkflowNewFolder();
  const runDirectory = runWorkflowNewFolder();
  const client = runWorkflowSheets([{ operation: "read_rows", result: { row_id: "r1", text: "hello" } }]);
  const simulation = runWorkflowSimulationContext(runDirectory, client, "approved", 7);
  const workflow = runWorkflowSimulatedPosting();

  const simulationWorkflow = toSimulationWorkflow(workflow, "x-scheduled-posts", projectDirectory);
  const outcome = await simulationWorkflow.runOnce(simulation.context as never);

  assert.equal(simulationWorkflow.name, "x-scheduled-posts");
  assert.equal(simulationWorkflow.version, fixtureVersion);
  assert.deepEqual(simulationWorkflow.trigger, { type: "schedule", schedule: "0 9 * * 1-5", timeZone: "Europe/London" });
  assert.deepEqual(outcome, { status: "succeeded" });
  const ledger = readLedger(join(runDirectory, "ledger.jsonl"));
  assert.equal(ledger.length, 1);
  assert.equal(ledger[0].node_id, "publish");
  assert.equal(client.calls.length, 1);
  assert.equal(client.calls[0].operation, "read_rows");
  assert.deepEqual(simulation.questions.map((question) => question.nodeId), ["approve"]);
  assert.deepEqual(readTrace(join(runDirectory, "trace.jsonl")).map((span) => span.node_id), ["fetch", "approve", "publish"]);
  assert.equal(readRunRecord(runRecordPath(dirname(join(runDirectory, "trace.jsonl")), fixtureRunId))?.status, "succeeded");
  assert.ok(!existsSync(join(projectDirectory, ".forge")));
});

// T45 (D20): a rejected approval is a failed outcome naming the node and the code.
test("toSimulationWorkflow reports a rejected approval as failed", async () => {
  const runDirectory = runWorkflowNewFolder();
  const client = runWorkflowSheets([{ operation: "read_rows", result: { row_id: "r1", text: "hello" } }]);
  const simulation = runWorkflowSimulationContext(runDirectory, client, "rejected", 7);

  const outcome = await toSimulationWorkflow(runWorkflowSimulatedPosting(), "x-scheduled-posts", runWorkflowNewFolder()).runOnce(simulation.context as never);

  assert.deepEqual(outcome, { status: "failed", message: "approve: approval_rejected" });
  assert.equal(readLedger(join(runDirectory, "ledger.jsonl")).length, 0);
});

// Feature 012 slice 3: the adapter reports which step failed, its code and its own text, for a WorkflowError and for a
// runtime error it throws again, so summary.json can name the first problem.
test("toSimulationWorkflow reports the failed step with its code and text", async () => {
  const reported: unknown[] = [];
  const reportNodeFailure = (failure: unknown): void => {
    reported.push(failure);
  };
  const rejecting = runWorkflowSimulationContext(runWorkflowNewFolder(), runWorkflowSheets([{ operation: "read_rows", result: { row_id: "r1", text: "hello" } }]), "rejected", 7);
  const failingClient = runWorkflowSheets([{ operation: "read_rows", failure: { status: 503 }, repeat: true }]);
  const failing = runWorkflowSimulationContext(runWorkflowNewFolder(), failingClient, "approved", 7);
  const failingWorkflow = fixtureWorkflow([runWorkflowRead("fetch", { retryOn: ["5xx"], maxRetries: 1 })], []);

  await toSimulationWorkflow(runWorkflowSimulatedPosting(), "x-scheduled-posts", runWorkflowNewFolder()).runOnce({ ...rejecting.context, reportNodeFailure } as never);
  await assert.rejects(toSimulationWorkflow(failingWorkflow, "x-scheduled-posts", runWorkflowNewFolder()).runOnce({ ...failing.context, reportNodeFailure } as never));

  assert.equal(reported.length, 2);
  assert.deepEqual(reported[0], { nodeId: "approve", errorCode: "approval_rejected", message: "node approve was not approved (rejected)" });
  const thrownFailure = reported[1] as { nodeId: string; errorCode?: string; message: string };
  assert.equal(thrownFailure.nodeId, "fetch");
  assert.equal(thrownFailure.errorCode, "retry_exhausted");
  assert.notEqual(thrownFailure.message, "");
});

// A simulation writes failure messages into its run folder, so the adapter hides the same values as the failure log: the
// variables the workflow names, a variable whose name says it is a secret, and the saved OpenRouter key.
test("toSimulationWorkflow hides the secret values of the workflow", () => {
  const projectDirectory = runWorkflowNewFolder();
  const stateDirectory = join(projectDirectory, ".forge");
  const savedKey = "sk-or-" + "v1-saved-test-key";
  mkdirSync(stateDirectory, { recursive: true });
  writeFileSync(join(stateDirectory, "credentials.json"), JSON.stringify({ schema_version: 1, openrouter_api_key: savedKey }));
  const workflow: WorkflowModule = { ...runWorkflowSimulatedPosting(), secrets: ["FORGE_TEST_SHEET_ADDRESS"] };
  const earlierForgeDirectory = process.env.FORGE_DIR;
  process.env.FORGE_DIR = ".forge";
  process.env.FORGE_TEST_SHEET_ADDRESS = "private-sheet-1";
  process.env.FORGE_TEST_API_KEY = "made-up-value-2";
  try {
    const simulationWorkflow = toSimulationWorkflow(workflow, "x-scheduled-posts", projectDirectory);
    const safeText = simulationWorkflow.hideSecrets?.(`private-sheet-1, made-up-value-2 and ${savedKey} at row 7`);

    assert.equal(safeText, "[hidden], [hidden] and [hidden] at row 7");
  } finally {
    delete process.env.FORGE_TEST_SHEET_ADDRESS;
    delete process.env.FORGE_TEST_API_KEY;
    delete process.env.FORGE_DIR;
    if (earlierForgeDirectory !== undefined) {
      process.env.FORGE_DIR = earlierForgeDirectory;
    }
  }
});

// Feature 012, D34 a: the adapter names every step before it runs, so an injected fault can be tied to its step.
test("toSimulationWorkflow reports every step that starts", async () => {
  const started: string[] = [];
  const reportNodeStart = (nodeId: string): void => {
    started.push(nodeId);
  };
  const simulation = runWorkflowSimulationContext(runWorkflowNewFolder(), runWorkflowSheets([{ operation: "read_rows", result: { row_id: "r1", text: "hello" } }]), "approved", 7);

  await toSimulationWorkflow(runWorkflowSimulatedPosting(), "x-scheduled-posts", runWorkflowNewFolder()).runOnce({ ...simulation.context, reportNodeStart } as never);

  assert.deepEqual(started, ["fetch", "approve", "publish"]);
});

// T45 (D20, S35 R15): the same seed gives the same retry delays on the virtual clock.
test("toSimulationWorkflow seeds retries from the context seed", async () => {
  const elapsed: number[] = [];
  for (let index = 0; index < 2; index += 1) {
    const client = runWorkflowSheets([
      { operation: "read_rows", failure: { status: 503 } },
      { operation: "read_rows", failure: { status: 503 } },
      { operation: "read_rows", result: { row_id: "r1" } },
    ]);
    const simulation = runWorkflowSimulationContext(runWorkflowNewFolder(), client, "approved", 7);
    const workflow = fixtureWorkflow([runWorkflowRead("fetch", { retryOn: ["5xx"], maxRetries: 3 })], []);

    const outcome = await toSimulationWorkflow(workflow, "x-scheduled-posts", runWorkflowNewFolder()).runOnce(simulation.context as never);

    assert.deepEqual(outcome, { status: "succeeded" });
    elapsed.push(simulation.clock.now().getTime() - fixtureStart.getTime());
  }
  assert.equal(elapsed[0], elapsed[1]);
});

// T45 (D20, S35 R25): a RetryExhaustedError is rethrown (not a failed outcome) after the run record is written.
test("toSimulationWorkflow rethrows runtime errors after writing the run record", async () => {
  const runDirectory = runWorkflowNewFolder();
  const client = runWorkflowSheets([{ operation: "read_rows", failure: { status: 503 }, repeat: true }]);
  const simulation = runWorkflowSimulationContext(runDirectory, client, "approved", 7);
  const workflow = fixtureWorkflow([runWorkflowRead("fetch", { retryOn: ["5xx"], maxRetries: 1 })], []);

  await assert.rejects(
    toSimulationWorkflow(workflow, "x-scheduled-posts", runWorkflowNewFolder()).runOnce(simulation.context as never),
    (error: unknown) => error instanceof Error && error.name === "RetryExhaustedError",
  );

  assert.equal(readRunRecord(runRecordPath(runDirectory, fixtureRunId))?.status, "failed");
});

// runWorkflowNotifyRunIdKey is the key a failure notice of fixtureRunId must carry: sha256 of ["notify_failure", run id].
const runWorkflowNotifyRunIdKey = createHash("sha256").update(JSON.stringify(["notify_failure", fixtureRunId]), "utf8").digest("hex");

// runWorkflowStoppedReview is a workflow whose only check fails and stops the run with check_failed, with the
// given failure notify target (S53 decision F: S44 decides "failure notified" from this write).
function runWorkflowStoppedReview(notifyTarget: string | undefined): WorkflowModule {
  const workflow = fixtureWorkflow([runWorkflowFailingCheck("review", "stop", [])], []);
  return { ...workflow, notifyTarget };
}

// S53 decision F: a failed run with a "<connector>:<target>" notify target writes exactly one failure notice
// through the effect gate: connector slack, operation notify, the run id, and the failed node in the payload.
test("a failed run sends one failure notice through the effect gate", async () => {
  const stateFolder = runWorkflowNewFolder();

  const summary = await runWorkflowOnce(runWorkflowStoppedReview("slack:#ops"), fixtureContextOptions(stateFolder));

  assert.equal(summary.status, "failed");
  assert.equal(summary.failed_node, "review");
  assert.equal(summary.error_code, "check_failed");
  const ledger = readLedger(join(stateFolder, "ledger.jsonl"));
  assert.equal(ledger.length, 1);
  assert.equal(ledger[0].run_id, fixtureRunId);
  assert.equal(ledger[0].node_id, "on_error");
  assert.equal(ledger[0].connector, "slack");
  assert.equal(ledger[0].operation, "notify");
  assert.equal(ledger[0].effects, "external_write");
  assert.equal(ledger[0].idempotency_key, runWorkflowNotifyRunIdKey);
  const payload = ledger[0].payload as Record<string, unknown>;
  assert.equal(payload.run_id, fixtureRunId);
  assert.equal(payload.failed_node, "review");
  assert.equal(payload.error_code, "check_failed");
  assert.equal(payload.target, "#ops");
  assert.match(String(payload.message), /check review failed/);
});

// S53 decision F: the notice is keyed on the run id, so running the same failed run again never notifies twice.
test("a replayed failed run does not notify twice", async () => {
  const stateFolder = runWorkflowNewFolder();
  const options = fixtureContextOptions(stateFolder);

  await runWorkflowOnce(runWorkflowStoppedReview("slack:#ops"), options);
  const replayed = await runWorkflowOnce(runWorkflowStoppedReview("slack:#ops"), options);

  assert.equal(replayed.status, "failed");
  assert.equal(readLedger(join(stateFolder, "ledger.jsonl")).length, 1);
});

// S53 decision F: no notice without a target, for a target without a scheme, or for a run that did not fail.
test("no failure notice without a connector scheme or without a failure", async () => {
  const cases: Array<{ name: string; workflow: WorkflowModule }> = [
    { name: "no target", workflow: runWorkflowStoppedReview(undefined) },
    { name: "blank target", workflow: runWorkflowStoppedReview("") },
    { name: "no scheme", workflow: runWorkflowStoppedReview("email") },
    { name: "blank scheme", workflow: runWorkflowStoppedReview(":#ops") },
    { name: "succeeded run", workflow: { ...fixtureWorkflow([runWorkflowTransform("a", [])], []), notifyTarget: "slack:#ops" } },
  ];
  for (const testCase of cases) {
    const stateFolder = runWorkflowNewFolder();

    await runWorkflowOnce(testCase.workflow, fixtureContextOptions(stateFolder));

    assert.equal(readLedger(join(stateFolder, "ledger.jsonl")).length, 0, testCase.name);
  }
});

// S53 decision F: a notice that cannot be sent does not hide the failure: the summary keeps the node's error, and
// a simulation still gets the node's own runtime error back.
test("a failed failure notice keeps the original failure", async () => {
  const stateFolder = runWorkflowNewFolder();
  const brokenGate = { mode: "simulate", perform: async () => { throw new Error("slack is down"); } } as unknown as EffectGate;
  const summary = await runWorkflowOnce(runWorkflowStoppedReview("slack:#ops"), fixtureContextOptions(stateFolder, { effectGate: brokenGate }));

  const simulationFolder = runWorkflowNewFolder();
  const client = runWorkflowSheets([{ operation: "read_rows", failure: { status: 503 }, repeat: true }]);
  const failingRead = { ...fixtureWorkflow([runWorkflowRead("fetch", { retryOn: ["5xx"], maxRetries: 1 })], []), notifyTarget: "slack:#ops" };
  const simulationOptions = fixtureContextOptions(simulationFolder, { effectGate: brokenGate, connectors: fixtureRegistry([client]), rethrowRuntimeErrors: true });

  assert.equal(summary.status, "failed");
  assert.equal(summary.failed_node, "review");
  assert.equal(summary.error_code, "check_failed");
  assert.equal(readRunRecord(runRecordPath(stateFolder, fixtureRunId))?.status, "failed");
  await assert.rejects(runWorkflowOnce(failingRead, simulationOptions), (error: unknown) => error instanceof Error && error.name === "RetryExhaustedError");
});

// S53 decision F: in live mode the notice goes through the live gate to the notify connector, once, with its key.
test("a live failed run sends the failure notice to the notify connector", async () => {
  const stateFolder = runWorkflowNewFolder();
  const slackClient = createFixtureConnectorClient({ schema_version: 1, connector: "slack", calls: [{ operation: "notify", result: { ok: true } }] });
  const registry = fixtureRegistry([slackClient]);
  const options = fixtureContextOptions(stateFolder, { mode: "live", connectors: registry, effectGate: new LiveEffectGate(registry, () => fixtureStart) });

  const summary = await runWorkflowOnce(runWorkflowStoppedReview("slack:#ops"), options);

  assert.equal(summary.status, "failed");
  assert.equal(slackClient.calls.length, 1);
  assert.equal(slackClient.calls[0].operation, "notify");
  assert.equal(slackClient.calls[0].idempotencyKey, runWorkflowNotifyRunIdKey);
  assert.equal((slackClient.calls[0].input as Record<string, unknown>).target, "#ops");
});
