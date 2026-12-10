// Test of spec S79 §4.1 T05: a simulation records every node's input in the judge-only folder
// .forge/judge/sim-inputs/<simulation run>/<fire run>/inputs.jsonl, and never under .forge/sim/.
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

import { readLedger } from "../ledger.ts";
import { appendSpan, finishSpan, runRecordPath, runTracePath, startSpan, writeRunRecord } from "../tracing.ts";
import { emptyFaultPlan } from "./fault_plan.ts";
import { fireRunId, runSimulation } from "./run_simulation.ts";
import type { FireOutcome, SimulationRunContext, SimulationWorkflow } from "./simulation_types.ts";

const simInputsTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-sim-inputs-"));
after(() => {
  rmSync(simInputsTemporaryRoot, { recursive: true, force: true });
});

const simInputsRunId = "run-20261130T000000-a1b2c3";
const simInputsMonday = new Date("2026-11-30T00:00:00.000Z");
const simInputsFireTimes = ["2026-11-30T10:00:00.000Z", "2026-11-30T11:00:00.000Z"];

// simInputsDraftInputs and simInputsPublishInputs are what the fake workflow passes its two nodes.
function simInputsDraftInputs(fire: number): Record<string, unknown> {
  return { row: { row_id: `r${fire}`, text: "Our release-day meme", status: "queued" } };
}

function simInputsPublishInputs(fire: number): Record<string, unknown> {
  return { text: `lol this meme is us on release day ${fire}` };
}

// simInputsTracePathOf says which trace file a fake workflow appends its spans to.
type simInputsTracePathOf = (context: SimulationRunContext) => string;

// simInputsPerFireTracePath is one trace per fire: <state>/runs/<fire run>/trace.jsonl.
function simInputsPerFireTracePath(context: SimulationRunContext): string {
  return runTracePath(dirname(context.runtime.traceFile), context.runId);
}

// simInputsSharedTracePath is the trace every fire shares, <forge>/sim/<run>/trace.jsonl: exactly what S34's
// simulation_adapter.ts hands runWorkflowOnce as options.traceFile (review F01).
function simInputsSharedTracePath(context: SimulationRunContext): string {
  return context.runtime.traceFile;
}

// simInputsRunNode runs one node the way S34's generated runWorkflowOnce does: startSpan, the body, finishSpan,
// then appendSpan to the trace file the workflow was given.
async function simInputsRunNode(
  context: SimulationRunContext,
  tracePathOf: simInputsTracePathOf,
  nodeId: string,
  inputs: unknown,
  body: () => Promise<unknown>,
): Promise<void> {
  const tracePath = tracePathOf(context);
  const openSpan = startSpan({ run_id: context.runId, node_id: nodeId, version: "v0.0.1", inputs }, context.now);
  const output = await body();
  appendSpan(tracePath, finishSpan(openSpan, { status: "ok", output, cost_usd: 0 }, context.now));
}

// simInputsWorkflow is a webhook workflow of two fires following S34's runWorkflowOnce shape: write run.json with
// mode "simulate" at <state>/runs/<fire run>/run.json (state = dirname of the simulation's trace file, as in
// simulation_adapter.ts), then run draft (no effect) and publish (one write through the gate).
function simInputsWorkflow(tracePathOf: simInputsTracePathOf = simInputsPerFireTracePath): SimulationWorkflow {
  return {
    name: "x_posting",
    version: "v0.0.1",
    trigger: { type: "webhook", events: simInputsFireTimes, timeZone: "Europe/London" },
    runOnce: async (context: SimulationRunContext): Promise<FireOutcome> => {
      writeRunRecord(runRecordPath(dirname(context.runtime.traceFile), context.runId), {
        schema_version: 1,
        run_id: context.runId,
        version: "v0.0.1",
        spec_hash: "9f2c".padEnd(64, "0"),
        mode: "simulate",
        status: "running",
        started_at: context.now().toISOString(),
      });
      await simInputsRunNode(context, tracePathOf, "draft", simInputsDraftInputs(context.fire), async () => ({ text: "lol" }));
      await simInputsRunNode(context, tracePathOf, "publish", simInputsPublishInputs(context.fire), async () =>
        context.runtime.effectGate.perform({
          run_id: context.runId,
          node_id: "publish",
          connector: "x",
          operation: "posts.create",
          effects: "external_write",
          payload: { text: "lol" },
          idempotency_key: `post-${context.runId}`,
        }),
      );
      return { status: "succeeded" };
    },
  };
}

// simInputsReadRecords parses an inputs.jsonl file line by line.
function simInputsReadRecords(path: string): Record<string, unknown>[] {
  return readFileSync(path, "utf8")
    .split("\n")
    .filter((line) => line !== "")
    .map((line) => JSON.parse(line));
}

// simInputsFilesNamed lists every file with the given name under a folder, at any depth.
function simInputsFilesNamed(folder: string, fileName: string): string[] {
  if (!existsSync(folder)) {
    return [];
  }
  const entries = readdirSync(folder, { recursive: true }) as string[];
  return entries.filter((entry) => entry === fileName || entry.endsWith(`/${fileName}`));
}

// T05 · R03 · D18: a simulation writes node inputs to the judge-only folder, one record per node per fire.
test("a simulation writes node inputs to the judge-only folder", async () => {
  const project = join(simInputsTemporaryRoot, "project");
  mkdirSync(project, { recursive: true });

  const result = await runSimulation({
    workflow: simInputsWorkflow(),
    projectDirectory: project,
    runId: simInputsRunId,
    start: simInputsMonday,
    windowMilliseconds: 24 * 60 * 60 * 1000,
    windowText: "1d",
    seed: 42,
    faultPlan: emptyFaultPlan,
  });

  assert.equal(result.exitCode, 0);
  for (let fire = 1; fire <= simInputsFireTimes.length; fire += 1) {
    const runIdOfFire = fireRunId(simInputsRunId, fire, new Date(simInputsFireTimes[fire - 1]));
    const inputsPath = join(project, ".forge", "judge", "sim-inputs", simInputsRunId, runIdOfFire, "inputs.jsonl");
    assert.ok(existsSync(inputsPath), `expected ${inputsPath}`);
    const records = simInputsReadRecords(inputsPath);
    assert.deepEqual(
      records.map((record) => [record.node_id, record.run_id, record.inputs_status]),
      [
        ["draft", runIdOfFire, "recorded"],
        ["publish", runIdOfFire, "recorded"],
      ],
    );
    assert.deepEqual(records[0].inputs, simInputsDraftInputs(fire));
    assert.deepEqual(records[1].inputs, simInputsPublishInputs(fire));
  }
  assert.deepEqual(simInputsFilesNamed(join(project, ".forge", "sim"), "inputs.jsonl"), [], "nothing under .forge/sim");
  const ledger = readLedger(join(project, ".forge", "sim", simInputsRunId, "ledger.jsonl"));
  assert.equal(ledger.length, 2, "one simulated post per fire");
  assert.equal(JSON.stringify(ledger).includes("Our release-day meme"), false, "the ledger holds no node input");
  const summary = JSON.parse(readFileSync(join(project, ".forge", "sim", simInputsRunId, "summary.json"), "utf8"));
  assert.equal(summary.status, "completed");
  assert.equal(summary.fires.succeeded, 2);
  assert.equal(summary.ledger.entries, 2);
});

// T05b · R03 · D18 · review F01: the trace shape S34's simulation_adapter.ts really uses. Every fire appends its
// spans to the one <forge>/sim/<run>/trace.jsonl, and run.json lies in <forge>/sim/<run>/runs/<fire>/. The inputs
// still go to .forge/judge/sim-inputs/<run>/<fire>/inputs.jsonl, one record per node per fire.
test("a simulation with one shared trace writes node inputs to the judge-only folder", async () => {
  const project = join(simInputsTemporaryRoot, "project-shared-trace");
  mkdirSync(project, { recursive: true });

  const result = await runSimulation({
    workflow: simInputsWorkflow(simInputsSharedTracePath),
    projectDirectory: project,
    runId: simInputsRunId,
    start: simInputsMonday,
    windowMilliseconds: 24 * 60 * 60 * 1000,
    windowText: "1d",
    seed: 42,
    faultPlan: emptyFaultPlan,
  });

  assert.equal(result.exitCode, 0);
  for (let fire = 1; fire <= simInputsFireTimes.length; fire += 1) {
    const runIdOfFire = fireRunId(simInputsRunId, fire, new Date(simInputsFireTimes[fire - 1]));
    const inputsPath = join(project, ".forge", "judge", "sim-inputs", simInputsRunId, runIdOfFire, "inputs.jsonl");
    assert.ok(existsSync(inputsPath), `expected ${inputsPath}`);
    const records = simInputsReadRecords(inputsPath);
    assert.deepEqual(
      records.map((record) => [record.node_id, record.run_id, record.inputs_status]),
      [
        ["draft", runIdOfFire, "recorded"],
        ["publish", runIdOfFire, "recorded"],
      ],
    );
    assert.deepEqual(records[0].inputs, simInputsDraftInputs(fire));
    assert.deepEqual(records[1].inputs, simInputsPublishInputs(fire));
  }
  const sharedTrace = readFileSync(join(project, ".forge", "sim", simInputsRunId, "trace.jsonl"), "utf8");
  assert.equal(sharedTrace.split("\n").filter((line) => line !== "").length, 4, "two spans per fire in the shared trace");
  assert.equal(sharedTrace.includes("Our release-day meme"), false, "the trace holds no node input");
  assert.deepEqual(simInputsFilesNamed(join(project, ".forge", "sim"), "inputs.jsonl"), [], "nothing under .forge/sim");
});
