// Tests that a simulation hides the workflow's secret values before it writes a failure message, as the Python product
// does: summary.json, transcript.jsonl and the printed error line must not hold one.
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import type { Clock } from "../clock.ts";
import { createFixtureConnectorClient } from "../connector_client.ts";
import { EffectGate } from "../effect_gate.ts";
import { IdempotencyStore } from "../idempotency_store.ts";
import { createFixtureLlmClient } from "../llm_client.ts";
import { emptyFaultPlan } from "./fault_plan.ts";
import type { FaultPlan } from "./fault_plan.ts";
import { runSimulation } from "./run_simulation.ts";
import type { FireOutcome, RuntimePaths, SimulationRunContext, SimulationRuntime, SimulationSummary, SimulationWorkflow } from "./simulation_types.ts";

const secretsTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-sim-secrets-"));
after(() => {
  rmSync(secretsTemporaryRoot, { recursive: true, force: true });
});

const secretsRunId = "run-20261130T000000-a1b2c3";
// The made-up key is joined from two parts, so no secret scanner takes this file for a leak.
const secretsKey = "made-up-" + "key-1234567890";
const secretsFaultPlan: FaultPlan = { faults: [{ kind: "429", fire: 1, call: 1, connector: "news" }], approvals: {} };

// secretsWorkflow is a workflow with one run a day that hides the given value, as a generated project does.
function secretsWorkflow(hiddenValue: string, runOnce: (context: SimulationRunContext) => Promise<FireOutcome>): SimulationWorkflow {
  return {
    name: "secrets_check",
    version: "v0.0.1",
    trigger: { type: "schedule", schedule: "0 9 * * *", timeZone: "UTC" },
    runOnce,
    hideSecrets: (text: string) => text.replaceAll(hiddenValue, "[hidden]"),
  };
}

// secretsCreateRuntime is a small fake runtime: the real effect gate and store, and a connector that answers no rows.
function secretsCreateRuntime(paths: RuntimePaths, clock: Clock): SimulationRuntime {
  const now = () => clock.now();
  return {
    effectGate: new EffectGate({ mode: "simulate", now, ledgerPath: paths.ledgerFile }),
    idempotencyStore: new IdempotencyStore(paths.idempotencyFile, now),
    connectorClient: createFixtureConnectorClient({ schema_version: 1, connector: "news", calls: [{ operation: "rows.read", result: { rows: [] }, repeat: true }] }),
    llm: createFixtureLlmClient([]),
    traceFile: paths.traceFile,
  };
}

// secretsRun runs the workflow for one day and returns the summary with the text of both files.
async function secretsRun(workflow: SimulationWorkflow, faultPlan: FaultPlan = emptyFaultPlan): Promise<{ exitCode: number; summary: SimulationSummary; writtenText: string }> {
  const project = mkdtempSync(join(secretsTemporaryRoot, "project-"));
  const result = await runSimulation({
    workflow,
    projectDirectory: project,
    runId: secretsRunId,
    start: new Date("2026-11-30T00:00:00.000Z"),
    windowMilliseconds: 24 * 60 * 60 * 1000,
    windowText: "24h",
    seed: 42,
    faultPlan,
    createRuntime: secretsCreateRuntime,
  });
  const summaryText = readFileSync(join(result.runDirectory, "summary.json"), "utf8");
  const transcriptText = readFileSync(join(result.runDirectory, "transcript.jsonl"), "utf8");
  return { exitCode: result.exitCode, summary: JSON.parse(summaryText), writtenText: summaryText + transcriptText };
}

test("a failure message never holds a secret value", async (suite) => {
  const failingRuns: Record<string, (context: SimulationRunContext) => Promise<FireOutcome>> = {
    "a thrown error": async () => {
      throw new Error(`refused key ${secretsKey}`);
    },
    "a thrown text": async () => {
      throw `refused key ${secretsKey}`;
    },
    "a failed outcome": async () => ({ status: "failed", message: `refused key ${secretsKey}` }),
    "a reported step": async (context) => {
      context.reportNodeFailure?.({ nodeId: "fetch_news", errorCode: "check_failed", message: `refused key ${secretsKey}` });
      return { status: "failed", message: "fetch_news: check_failed" };
    },
  };
  for (const [name, runOnce] of Object.entries(failingRuns)) {
    await suite.test(name, async () => {
      const { exitCode, summary, writtenText } = await secretsRun(secretsWorkflow(secretsKey, runOnce));

      assert.equal(exitCode, 4);
      assert.ok(summary.failures[0].message.includes("refused key [hidden]"), summary.failures[0].message);
      assert.ok(summary.error.includes("refused key [hidden]"), summary.error);
      assert.equal(writtenText.includes(secretsKey), false);
    });
  }
});

// The message is cut to 300 characters. A secret at the cut must be hidden whole, not cut first and then missed.
test("a secret at the cut of a long message leaves no part behind", async () => {
  const longText = "x".repeat(280);
  const { summary, writtenText } = await secretsRun(secretsWorkflow(secretsKey, async () => {
    throw new Error(`${longText} ${secretsKey}`);
  }));

  assert.ok(summary.failures[0].message.endsWith(`${longText} [hidden]`), summary.failures[0].message);
  assert.equal(writtenText.includes(secretsKey.slice(0, 7)), false);
});

// Forge excuses a failure only when its message holds the text of the fault, so both texts are hidden the same way,
// also when a secret happens to be a word of that text.
test("the message of an excused failure still holds the text of its fault", async (suite) => {
  for (const hiddenValue of [secretsKey, "news", "failed"]) {
    await suite.test(`hiding ${hiddenValue}`, async () => {
      const { summary, writtenText } = await secretsRun(secretsWorkflow(hiddenValue, async (context) => {
        context.reportNodeStart?.("fetch_news");
        try {
          await context.runtime.connectorClient.call("rows.read", {});
        } catch (error) {
          context.reportNodeFailure?.({ nodeId: "fetch_news", message: `could not read with ${secretsKey}` });
          throw new Error(`could not read with ${hiddenValue}`, { cause: error });
        }
        return { status: "succeeded" };
      }), secretsFaultPlan);

      const failure = summary.failures[0];
      const faultText = failure.fault?.message ?? "";
      assert.equal(failure.fault_injected, true);
      assert.notEqual(faultText, "");
      assert.ok(failure.message.startsWith(`${faultText}; wrapped by: `), failure.message);
      assert.ok(failure.message.endsWith("could not read with [hidden]"), failure.message);
      assert.equal(writtenText.includes(secretsKey), false);
    });
  }
});

// A stop at a write that may have happened is excused by the write's key, so the key in the message and the key of the
// fault must stay the same text.
test("the key of an unresolved write stays the same in the message and the fault", async () => {
  const writeKey = `post-${secretsKey}`;
  const killPlan: FaultPlan = { faults: [{ kind: "kill", fire: 1, call: 1 }], approvals: {} };
  const { summary, writtenText } = await secretsRun(secretsWorkflow(secretsKey, async (context) => {
    context.reportNodeStart?.("publish");
    const request = { run_id: context.runId, node_id: "publish", connector: "news", operation: "post", effects: "external_write" as const, payload: {}, idempotency_key: writeKey };
    try {
      await context.runtime.idempotencyStore.performOnce({ run_id: context.runId, node_id: "publish", key: writeKey, replay: "unsafe" }, async () => (await context.runtime.effectGate.perform(request)).result);
    } catch (error) {
      context.reportNodeFailure?.({ nodeId: "publish", message: (error as Error).message });
      throw error;
    }
    return { status: "succeeded" };
  }), killPlan);

  const failure = summary.failures[0];
  assert.equal(failure.reason, "unresolved");
  assert.equal(failure.fault?.idempotency_key, "post-[hidden]");
  assert.ok(failure.message.includes('"post-[hidden]"'), failure.message);
  assert.equal(writtenText.includes(secretsKey), false);
});

test("a workflow of an older project without hideSecrets keeps its messages", async () => {
  const workflow = secretsWorkflow(secretsKey, async () => ({ status: "failed", message: "fetch_news: timed out" }));
  delete workflow.hideSecrets;

  const { summary } = await secretsRun(workflow);

  assert.equal(summary.failures[0].message, "fetch_news: timed out");
});
