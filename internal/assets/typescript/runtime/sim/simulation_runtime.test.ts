// Tests of the real simulation runtime across fires (S35 §4.7 with the S53 integration fixes (A) and (B)):
// one fixture connector per simulation, so recorded answers advance from fire to fire, and simulated writes
// return a result shaped like the writing node's output schema.
import { after, describe, test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { VirtualClock } from "../clock.ts";
import { readLedger } from "../ledger.ts";
import { emptyFaultPlan } from "./fault_plan.ts";
import { runSimulation } from "./run_simulation.ts";
import { createSharedSimulationParts, createSimulationRuntime, runtimePaths } from "./simulation_runtime.ts";
import type { FireOutcome, SimulationOptions, SimulationRunContext, SimulationWorkflow } from "./simulation_types.ts";

const sharedRuntimeTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-sim-shared-"));
after(() => {
  rmSync(sharedRuntimeTemporaryRoot, { recursive: true, force: true });
});

const sharedRuntimeRunId = "run-20261130T000000-a1b2c3";
const sharedRuntimeMonday = new Date("2026-11-30T00:00:00.000Z");
const sharedRuntimeDayMilliseconds = 24 * 60 * 60 * 1000;
let sharedRuntimeProjectCount = 0;

// sharedRuntimeNewProject makes an empty project folder whose fixture connector answers read_rows with three
// different rows, each once.
function sharedRuntimeNewProject(): string {
  sharedRuntimeProjectCount += 1;
  const project = join(sharedRuntimeTemporaryRoot, `project_${sharedRuntimeProjectCount}`);
  mkdirSync(join(project, "tests", "fixtures"), { recursive: true });
  const calls = [];
  for (const rowId of ["row-1", "row-2", "row-3"]) {
    calls.push({ operation: "read_rows", result: { row_id: rowId, status: "queued" } });
  }
  writeFileSync(join(project, "tests", "fixtures", "connector_responses.json"), JSON.stringify({ schema_version: 1, connector: "sheets", calls }));
  return project;
}

// sharedRuntimeWriteGeneratedSources writes the two generated files the runtime reads output schemas from.
function sharedRuntimeWriteGeneratedSources(project: string): void {
  mkdirSync(join(project, "src"), { recursive: true });
  writeFileSync(
    join(project, "src", "schemas.ts"),
    'export const schemas: Record<string, Record<string, unknown>> = { "PostResult": { "type": "object", "properties": { "post_id": { "type": "string" } }, "required": ["post_id"] } };\n',
  );
  writeFileSync(
    join(project, "src", "workflow.ts"),
    'export const nodes = { publish: { definition: { id: "publish", output_schema: "PostResult" }, run: async () => ({}) } };\n',
  );
}

// sharedRuntimeReadThenPublish is a daily workflow: read the next row, then publish it through the gate.
// It keeps every write result it gets back, so a test can look at them.
function sharedRuntimeReadThenPublish(writeResults: unknown[]): SimulationWorkflow {
  return {
    name: "x_posting",
    version: "spec-0123456789ab",
    trigger: { type: "schedule", schedule: "0 9 * * *", timeZone: "Europe/London" },
    runOnce: async (context: SimulationRunContext): Promise<FireOutcome> => {
      const row = (await context.runtime.connectorClient.call("read_rows", {})) as { row_id: string };
      const effect = await context.runtime.effectGate.perform({
        run_id: context.runId,
        node_id: "publish",
        connector: "x",
        operation: "create_post",
        effects: "external_write",
        payload: { row_id: row.row_id },
        idempotency_key: `post-${row.row_id}`,
      });
      writeResults.push(effect.result);
      return { status: "succeeded" };
    },
  };
}

// sharedRuntimeOptions runs the real runtime (no createRuntime fake) over a window of the given days.
function sharedRuntimeOptions(project: string, workflow: SimulationWorkflow, days: number): SimulationOptions {
  return {
    workflow,
    projectDirectory: project,
    runId: sharedRuntimeRunId,
    start: sharedRuntimeMonday,
    windowMilliseconds: days * sharedRuntimeDayMilliseconds,
    windowText: `${days}d`,
    seed: 42,
    faultPlan: emptyFaultPlan,
  };
}

describe("one fixture connector per simulation (S53 fix B)", () => {
  test("recorded connector answers advance from fire to fire", async () => {
    const project = sharedRuntimeNewProject();

    const result = await runSimulation(sharedRuntimeOptions(project, sharedRuntimeReadThenPublish([]), 3));

    assert.equal(result.exitCode, 0);
    assert.deepEqual(result.summary.fires, { planned: 3, succeeded: 3, failed: 0, waiting_approval: 0 });
    const ledger = readLedger(join(result.runDirectory, "ledger.jsonl"));
    const publishedRows = ledger.map((entry) => (entry.payload as { row_id: string }).row_id);
    assert.deepEqual(publishedRows, ["row-1", "row-2", "row-3"]);
  });

  test("a fourth fire finds the recorded answers used up instead of replaying the first", async () => {
    const project = sharedRuntimeNewProject();

    const result = await runSimulation(sharedRuntimeOptions(project, sharedRuntimeReadThenPublish([]), 4));

    assert.deepEqual(result.summary.fires, { planned: 4, succeeded: 3, failed: 1, waiting_approval: 0 });
    assert.equal(result.summary.failures[0].fire, 4);
    assert.ok(result.summary.failures[0].message.startsWith("ConnectorFixtureError"), result.summary.failures[0].message);
  });

  test("createSimulationRuntime hands out the shared connector and still builds a fresh gate and store", () => {
    const project = sharedRuntimeNewProject();
    const paths = runtimePaths(project, sharedRuntimeRunId);
    const clock = new VirtualClock(sharedRuntimeMonday);
    const shared = createSharedSimulationParts(paths.fixturesDirectory, {});

    const firstRuntime = createSimulationRuntime(paths, clock, shared);
    const secondRuntime = createSimulationRuntime(paths, clock, shared);

    assert.equal(firstRuntime.connectorClient, shared.connectorClient);
    assert.equal(secondRuntime.connectorClient, shared.connectorClient);
    assert.notEqual(firstRuntime.effectGate, secondRuntime.effectGate);
    assert.notEqual(firstRuntime.idempotencyStore, secondRuntime.idempotencyStore);
    // S53 fix D (orchestrator decision): the fixture LLM client is shared too, like the connector.
    assert.equal(firstRuntime.llm, shared.llm);
    assert.equal(secondRuntime.llm, shared.llm);
  });
});

// sharedRuntimeWriteLlmAnswers writes three recorded LLM answers to the project's llm_responses.json.
function sharedRuntimeWriteLlmAnswers(project: string): void {
  const responses = [];
  for (const text of ["first answer", "second answer", "third answer"]) {
    responses.push({ text, json: undefined, model: "fixture", stopReason: "end_turn", inputTokens: 1, outputTokens: 1 });
  }
  writeFileSync(join(project, "tests", "fixtures", "llm_responses.json"), JSON.stringify(responses));
}

// sharedRuntimeAskModel is a daily workflow that asks the model once per fire and keeps every answer it gets.
function sharedRuntimeAskModel(answers: string[]): SimulationWorkflow {
  return {
    name: "x_posting",
    version: "spec-0123456789ab",
    trigger: { type: "schedule", schedule: "0 9 * * *", timeZone: "Europe/London" },
    runOnce: async (context: SimulationRunContext): Promise<FireOutcome> => {
      const response = await context.runtime.llm.complete({ prompt: "Write one post.", maxTokens: 100 });
      answers.push(response.text);
      return { status: "succeeded" };
    },
  };
}

describe("one fixture LLM client per simulation (S53 fix D)", () => {
  test("recorded LLM answers advance from fire to fire", async () => {
    const project = sharedRuntimeNewProject();
    sharedRuntimeWriteLlmAnswers(project);
    const answers: string[] = [];

    const result = await runSimulation(sharedRuntimeOptions(project, sharedRuntimeAskModel(answers), 3));

    assert.equal(result.exitCode, 0);
    assert.deepEqual(answers, ["first answer", "second answer", "third answer"]);
  });

  test("a fourth fire finds the recorded LLM answers used up", async () => {
    const project = sharedRuntimeNewProject();
    sharedRuntimeWriteLlmAnswers(project);

    const result = await runSimulation(sharedRuntimeOptions(project, sharedRuntimeAskModel([]), 4));

    assert.deepEqual(result.summary.fires, { planned: 4, succeeded: 3, failed: 1, waiting_approval: 0 });
    assert.equal(result.summary.failures[0].fire, 4);
  });
});

describe("simulated writes return a schema-shaped result (S53 fix A)", () => {
  test("a write of a node with an output schema returns a fake post id", async () => {
    const project = sharedRuntimeNewProject();
    sharedRuntimeWriteGeneratedSources(project);
    const writeResults: unknown[] = [];

    const result = await runSimulation(sharedRuntimeOptions(project, sharedRuntimeReadThenPublish(writeResults), 2));

    assert.equal(result.exitCode, 0);
    assert.equal(writeResults.length, 2);
    for (const writeResult of writeResults as Array<Record<string, unknown>>) {
      assert.equal(writeResult.simulated, true);
      assert.match(String(writeResult.post_id), /^sim-[0-9a-f]{12}$/);
    }
    const firstPostId = (writeResults[0] as Record<string, unknown>).post_id;
    const secondPostId = (writeResults[1] as Record<string, unknown>).post_id;
    assert.notEqual(firstPostId, secondPostId);
  });

  test("without generated sources a simulated write returns only simulated: true", async () => {
    const project = sharedRuntimeNewProject();
    const writeResults: unknown[] = [];

    await runSimulation(sharedRuntimeOptions(project, sharedRuntimeReadThenPublish(writeResults), 1));

    assert.deepEqual(writeResults, [{ simulated: true }]);
  });
});
