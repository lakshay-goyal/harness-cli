// Tests of the honest simulation result (feature 012, slice 3, S06 Part 2): a run whose planned runs failed ends with
// status "failed" and exit code 4, never "completed" and 0. Runs with an injected fault may still fail.
// This is a new file so the older driver tests in run_simulation.test.ts stay untouched.
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import type { Clock } from "../clock.ts";
import { createFixtureConnectorClient } from "../connector_client.ts";
import { EffectGate } from "../effect_gate.ts";
import { IdempotencyError, IdempotencyStore } from "../idempotency_store.ts";
import { createFixtureLlmClient } from "../llm_client.ts";
import { withRetry } from "../retry.ts";
import type { RetryPolicy } from "../retry.ts";
import { emptyFaultPlan } from "./fault_plan.ts";
import type { FaultPlan, FaultRule } from "./fault_plan.ts";
import { runSimulation, runSimulationFromArguments } from "./run_simulation.ts";
import type { SimulationIo } from "./run_simulation.ts";
import type { FireOutcome, RuntimePaths, SimulationRunContext, SimulationRuntime, SimulationTrigger, SimulationWorkflow } from "./simulation_types.ts";

const honestTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-sim-honest-"));
after(() => {
  rmSync(honestTemporaryRoot, { recursive: true, force: true });
});

const honestRunId = "run-20261130T000000-a1b2c3";
const honestStart = new Date("2026-11-30T00:00:00.000Z");
const honestHourMilliseconds = 60 * 60 * 1000;
// Every full hour: a 24 hour window has 24 planned runs.
const honestHourlyTrigger: SimulationTrigger = { type: "schedule", schedule: "0 * * * *", timeZone: "Europe/London" };
const honestApprovalNode = "approve_post";
let honestProjectCount = 0;

// honestNewProject makes a new empty project folder.
function honestNewProject(): string {
  honestProjectCount += 1;
  const project = join(honestTemporaryRoot, `project_${honestProjectCount}`);
  mkdirSync(project);
  return project;
}

// honestWorkflow builds an hourly workflow from a runOnce function.
function honestWorkflow(runOnce: (context: SimulationRunContext) => Promise<FireOutcome>): SimulationWorkflow {
  return { name: "honest_check", version: "v0.0.1", trigger: honestHourlyTrigger, runOnce };
}

// honestCreateRuntime is a small fake runtime: the real effect gate and store, a fixture connector, no model answers needed.
function honestCreateRuntime(paths: RuntimePaths, clock: Clock): SimulationRuntime {
  const now = () => clock.now();
  return {
    effectGate: new EffectGate({ mode: "simulate", now, ledgerPath: paths.ledgerFile }),
    idempotencyStore: new IdempotencyStore(paths.idempotencyFile, now),
    connectorClient: createFixtureConnectorClient({ schema_version: 1, connector: "news", calls: [{ operation: "rows.read", result: { rows: [] }, repeat: true }] }),
    llm: createFixtureLlmClient([]),
    traceFile: paths.traceFile,
  };
}

// honestRun runs the workflow for 24 hours and returns the result.
async function honestRun(project: string, workflow: SimulationWorkflow, faultPlan: FaultPlan = emptyFaultPlan) {
  return runSimulation({
    workflow,
    projectDirectory: project,
    runId: honestRunId,
    start: honestStart,
    windowMilliseconds: 24 * honestHourMilliseconds,
    windowText: "24h",
    seed: 42,
    faultPlan,
    createRuntime: honestCreateRuntime,
  });
}

// honestReadSummary reads summary.json of the project's run.
function honestReadSummary(project: string): Record<string, any> {
  return JSON.parse(readFileSync(join(project, ".forge", "sim", honestRunId, "summary.json"), "utf8"));
}

// honestFinishedEvent is the data of the simulation_finished transcript event.
function honestFinishedEvent(project: string): Record<string, any> {
  const lines = readFileSync(join(project, ".forge", "sim", honestRunId, "transcript.jsonl"), "utf8").split("\n").filter((line) => line !== "");
  const events = lines.map((line) => JSON.parse(line));
  return events.filter((event) => event.type === "simulation_finished")[0].data;
}

// honestSilentIo keeps what the program prints.
function honestSilentIo(): { io: SimulationIo; printedLines: string[] } {
  const printedLines: string[] = [];
  const io: SimulationIo = {
    stdout: (line: string) => {
      printedLines.push(line.replace(/\n$/, ""));
    },
    stderr: (line: string) => {
      printedLines.push(line.replace(/\n$/, ""));
    },
    now: () => new Date("2026-12-01T12:00:00.000Z"),
    randomHex: () => "a1b2c3",
  };
  return { io, printedLines };
}

// T1 (S06-042, S06-043): a workflow whose steps always fail ends with exit 4, status "failed" in summary and event, and says "0 of 24".
test("a workflow whose steps always fail exits 4 with status failed", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async () => ({ status: "failed", message: "fetch_news: news source unreachable" }));

  const result = await honestRun(project, workflow);

  assert.equal(result.exitCode, 4);
  const summary = honestReadSummary(project);
  assert.equal(summary.status, "failed");
  assert.deepEqual(summary.fires, { planned: 24, succeeded: 0, failed: 24, waiting_approval: 0 });
  assert.equal(honestFinishedEvent(project).status, "failed");
});

// T1 (S06-044): the line the generated project prints says "0 of 24", and the exit code is 4.
test("the printed line of a failed simulation says 0 of 24 runs worked", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async () => ({ status: "failed", message: "fetch_news: news source unreachable" }));
  const output = honestSilentIo();
  const argumentsList = ["--simulate", "--window", "24h", "--start", "2026-11-30T00:00:00Z", "--run-id", honestRunId, "--seed", "42", "--project", project];

  const exitCode = await runSimulationFromArguments(argumentsList, workflow, output.io);

  assert.equal(exitCode, 4);
  const printedText = output.printedLines.join("\n");
  assert.ok(printedText.includes("0 of 24"), printedText);
  assert.equal(printedText.includes("completed"), false, printedText);
});

// T1 (S06-043): one failing run among good ones is also exit 4, and the count is 23 of 24.
test("one failed planned run among 24 still fails the simulation", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => (context.fire === 7 ? { status: "failed", message: "fetch_news: timed out" } : { status: "succeeded" }));

  const result = await honestRun(project, workflow);

  assert.equal(result.exitCode, 4);
  const summary = honestReadSummary(project);
  assert.equal(summary.status, "failed");
  assert.deepEqual(summary.fires, { planned: 24, succeeded: 23, failed: 1, waiting_approval: 0 });
});

// T2 (S06-045): failures only in runs with an injected fault keep exit 0 and "completed", and each failure says a fault
// was injected. The first run makes no call, so it gets no fault and works: a simulation needs one run that works (D34).
test("failures only in runs with injected faults still complete with exit 0", async () => {
  const project = honestNewProject();
  const faultRule: FaultRule = { kind: "429", probability: 1, connector: "news" };
  const workflow = honestWorkflow(async (context) => {
    if (context.fire > 1) {
      await context.runtime.connectorClient.call("rows.read", {});
    }
    return { status: "succeeded" };
  });

  const result = await honestRun(project, workflow, { faults: [faultRule], approvals: {} });

  assert.equal(result.exitCode, 0);
  const summary = honestReadSummary(project);
  assert.equal(summary.status, "completed");
  assert.equal(summary.fires.failed, 23);
  for (const failure of summary.failures as Array<Record<string, any>>) {
    assert.equal(failure.fault_injected, true);
  }
});

// T2 (S06-045): a failure without a fault is marked fault_injected false, so a mix of both still fails the simulation.
test("a failure without an injected fault is marked fault_injected false and fails the run", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => (context.fire === 3 ? { status: "failed", message: "fetch_news: bad answer" } : { status: "succeeded" }));

  const result = await honestRun(project, workflow);

  assert.equal(result.exitCode, 4);
  const failures = honestReadSummary(project).failures as Array<Record<string, any>>;
  assert.equal(failures.length, 1);
  assert.equal(failures[0].fault_injected, false);
});

// T3 (S06-046): an unanswered approval is counted apart from other failures and ends with exit 4.
test("an unanswered approval is counted apart and the simulation exits 4", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    const decision = await context.decideApproval({ nodeId: honestApprovalNode, summary: "post the digest" });
    return decision === "approved" ? { status: "succeeded" } : { status: "failed", message: `approval ${decision}` };
  });

  const result = await honestRun(project, workflow, { faults: [], approvals: { [honestApprovalNode]: "timed_out" } });

  assert.equal(result.exitCode, 4);
  const summary = honestReadSummary(project);
  assert.equal(summary.status, "failed");
  assert.equal(summary.fires.waiting_approval, 24);
  assert.equal(summary.fires.failed, 24);
});

// T3 (S06-046): an approval that is granted is not counted as waiting, and the run completes.
test("an approved approval is not counted as waiting", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    await context.decideApproval({ nodeId: honestApprovalNode, summary: "post the digest" });
    return { status: "succeeded" };
  });

  const result = await honestRun(project, workflow);

  assert.equal(result.exitCode, 0);
  const summary = honestReadSummary(project);
  assert.equal(summary.status, "completed");
  assert.equal(summary.fires.waiting_approval, 0);
});

// T1 (S06-047): a step the workflow reports is named in summary.json with its code and own text, and in the printed line.
test("a reported step failure gives the failure its step, code and text", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    context.reportNodeFailure?.({ nodeId: "fetch_news", errorCode: "missing_input", message: "node fetch_news needs a start time" });
    return { status: "failed", message: "fetch_news: missing_input" };
  });

  const result = await honestRun(project, workflow);

  const failure = honestReadSummary(project).failures[0];
  assert.equal(failure.node_id, "fetch_news");
  assert.equal(failure.error_code, "missing_input");
  assert.equal(failure.message, "node fetch_news needs a start time");
  assert.equal(result.summary.error, "0 of 24 runs worked. First problem: step `fetch_news`: missing_input: node fetch_news needs a start time");
});

// T1 (S06-047): a thrown error keeps its own name and text, and still gets the reported step.
test("a thrown error keeps its message and gets the reported step", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    context.reportNodeFailure?.({ nodeId: "fetch_news", message: "boom" });
    throw new TypeError("boom");
  });

  await honestRun(project, workflow);

  const failure = honestReadSummary(project).failures[0];
  assert.equal(failure.node_id, "fetch_news");
  assert.equal("error_code" in failure, false);
  assert.equal(failure.message, "TypeError: boom");
});

// honestFaultOnRunThree hits the first call of run 3 with a 429.
const honestFaultOnRunThree: FaultPlan = { faults: [{ kind: "429", fire: 3, call: 1, connector: "news" }], approvals: {} };
const honestRetryPolicy: RetryPolicy = {
  retryOn: ["429", "5xx", "timeout"],
  maxRetries: 3,
  backoff: "fixed",
  respectRetryAfter: true,
  baseDelayMilliseconds: 100,
  maxDelayMilliseconds: 1000,
  maxRetryAfterSeconds: 60,
  seed: 1,
};

// D34 a: the injected fault was retried and is over; the guard step then fails by itself, which is a real failure.
test("a failure after a recovered fault is a real failure", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    context.reportNodeStart?.("fetch_news");
    await withRetry(() => context.runtime.connectorClient.call("rows.read", {}), honestRetryPolicy, context.clock);
    context.reportNodeStart?.("guard");
    if (context.fire !== 3) {
      return { status: "succeeded" };
    }
    context.reportNodeFailure?.({ nodeId: "guard", message: "boom" });
    throw new TypeError("boom");
  });

  const result = await honestRun(project, workflow, honestFaultOnRunThree);

  assert.equal(result.exitCode, 4);
  const summary = honestReadSummary(project);
  assert.equal(summary.status, "failed");
  assert.equal(summary.faults_injected["429"], 1);
  assert.equal(summary.failures.length, 1);
  assert.equal(summary.failures[0].fault_injected, false);
  assert.equal("fault" in summary.failures[0], false);
});

// D34 a: the step that got the fault hides it and fails with an error of its own, so the failure is real.
test("a step that fails with its own error after a fault is a real failure", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    context.reportNodeStart?.("fetch_news");
    try {
      await context.runtime.connectorClient.call("rows.read", {});
    } catch {
      context.reportNodeFailure?.({ nodeId: "fetch_news", message: "rows is undefined" });
      throw new TypeError("rows is undefined");
    }
    return { status: "succeeded" };
  });

  const result = await honestRun(project, workflow, honestFaultOnRunThree);

  assert.equal(result.exitCode, 4);
  assert.equal(honestReadSummary(project).failures[0].fault_injected, false);
});

// D34 a: the injected error must come from the step that failed. Here a later step throws the error of an earlier one.
test("an injected error thrown by another step is a real failure", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    let earlierError: unknown = undefined;
    context.reportNodeStart?.("fetch_news");
    try {
      await context.runtime.connectorClient.call("rows.read", {});
    } catch (error) {
      earlierError = error;
    }
    context.reportNodeStart?.("guard");
    if (earlierError !== undefined) {
      context.reportNodeFailure?.({ nodeId: "guard", message: "late" });
      throw earlierError;
    }
    return { status: "succeeded" };
  });

  const result = await honestRun(project, workflow, honestFaultOnRunThree);

  assert.equal(result.exitCode, 4);
  assert.equal(honestReadSummary(project).failures[0].fault_injected, false);
});

// D34 a, d: a failure the fault caused says which fault it was, so Forge can check it without trusting the label.
test("an excused failure carries the fault that caused it", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    context.reportNodeStart?.("fetch_news");
    try {
      await withRetry(() => context.runtime.connectorClient.call("rows.read", {}), { ...honestRetryPolicy, maxRetries: 0 }, context.clock);
    } catch (error) {
      context.reportNodeFailure?.({ nodeId: "fetch_news", errorCode: "retry_exhausted", message: (error as Error).message });
      throw error;
    }
    return { status: "succeeded" };
  });

  const result = await honestRun(project, workflow, honestFaultOnRunThree);

  assert.equal(result.exitCode, 0);
  const failure = honestReadSummary(project).failures[0];
  assert.equal(failure.fault_injected, true);
  assert.deepEqual(failure.fault, { node_id: "fetch_news", kind: "429", connector: "news", operation: "rows.read", message: "news.rows.read failed with status 429" });
});

// D34 b: when no run worked the simulation fails, also when an injected fault caused every failure.
test("a simulation in which no run worked fails even when every failure had a fault", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    await context.runtime.connectorClient.call("rows.read", {});
    return { status: "succeeded" };
  });

  const result = await honestRun(project, workflow, { faults: [{ kind: "429", probability: 1, connector: "news" }], approvals: {} });

  assert.equal(result.exitCode, 4);
  const summary = honestReadSummary(project);
  assert.equal(summary.status, "failed");
  assert.equal(summary.error, "0 of 24 runs worked. First problem: uncaught_error: ConnectorError: news.rows.read failed with status 429");
  assert.equal(summary.failures[0].fault_injected, true);
});

// D34 b: a window without a planned run proves nothing, so "0 of 0 runs" fails.
test("a simulation without a planned run fails", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async () => ({ status: "succeeded" }));
  workflow.trigger = { type: "schedule", schedule: "0 9 1 1 *", timeZone: "Europe/London" };

  const result = await honestRun(project, workflow);

  assert.equal(result.exitCode, 4);
  const summary = honestReadSummary(project);
  assert.equal(summary.status, "failed");
  assert.equal(summary.error, "0 of 0 runs worked. No run was planned in this time window, so nothing was tested");
});

// D34 c: from_fire keeps the runs before it free of faults; every later run still gets them.
test("a rule with from_fire leaves the earlier runs free of faults", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    await context.runtime.connectorClient.call("rows.read", {});
    return { status: "succeeded" };
  });

  const result = await honestRun(project, workflow, { faults: [{ kind: "429", probability: 1, fromFire: 2 }], approvals: {} });

  assert.equal(result.exitCode, 0);
  const summary = honestReadSummary(project);
  assert.deepEqual(summary.fires, { planned: 24, succeeded: 1, failed: 23, waiting_approval: 0 });
  assert.equal(summary.failures[0].fire, 2);
});

// honestWrite sends one write for the step, at most once, and reports the step like a generated project does.
async function honestWrite(context: SimulationRunContext, nodeId: string, replay: "safe" | "unsafe"): Promise<void> {
  const key = `${nodeId}-${context.runId}`;
  const ids = { run_id: context.runId, node_id: nodeId };
  context.reportNodeStart?.(nodeId);
  try {
    await context.runtime.idempotencyStore.performOnce({ ...ids, key, replay }, async () => {
      const request = { ...ids, connector: "x", operation: "create_post", effects: "external_write" as const, payload: { text: "hello" }, idempotency_key: key };
      return (await context.runtime.effectGate.perform(request)).result;
    });
  } catch (error) {
    const failure = error as Error & { code?: string };
    context.reportNodeFailure?.({ nodeId, errorCode: failure.code, message: failure.message });
    throw error;
  }
}

// honestReadThenPost reads the news, then publishes it with replay "unsafe": the write is call 2.
async function honestReadThenPost(context: SimulationRunContext): Promise<FireOutcome> {
  context.reportNodeStart?.("fetch_news");
  await context.runtime.connectorClient.call("rows.read", {});
  await honestWrite(context, "publish", "unsafe");
  return { status: "succeeded" };
}

// honestOneRunTrigger has one planned run in 24 hours.
const honestOneRunTrigger: SimulationTrigger = { type: "schedule", schedule: "0 9 * * *", timeZone: "Europe/London" };
const honestKillOfRunThreeAtTheWrite: FaultPlan = { faults: [{ kind: "kill", fire: 3, call: 2 }], approvals: {} };

// D41: a kill during an unsafe write makes the resumed run stop at that write on purpose, so the failure is excused and
// says which write it was.
test("the stop at an unsafe write after a kill is excused", async () => {
  const project = honestNewProject();

  const result = await honestRun(project, honestWorkflow(honestReadThenPost), honestKillOfRunThreeAtTheWrite);

  assert.equal(result.exitCode, 0);
  const summary = honestReadSummary(project);
  assert.deepEqual(summary.fires, { planned: 24, succeeded: 23, failed: 1, waiting_approval: 0 });
  const failure = summary.failures[0];
  assert.equal(failure.reason, "unresolved");
  assert.equal(failure.fault_injected, true);
  const key = `publish-${failure.fire_run_id}`;
  assert.deepEqual(failure.fault, {
    node_id: "publish",
    kind: "kill",
    connector: "x",
    operation: "create_post",
    message: "simulated process kill at fire 3, attempt 1, call 2",
    replay: "unsafe",
    idempotency_key: key,
  });
});

// D41: every other failure after a kill is real.
test("any other failure after a kill is a real failure", async (suite) => {
  const cases: Array<{ name: string; killCall: number; resumedRun: (context: SimulationRunContext) => Promise<FireOutcome> }> = [
    {
      name: "the resumed run fails at an earlier step",
      killCall: 2,
      resumedRun: async (context) => {
        context.reportNodeStart?.("fetch_news");
        context.reportNodeFailure?.({ nodeId: "fetch_news", message: "boom" });
        throw new TypeError("boom");
      },
    },
    {
      name: "the killed step fails with another error",
      killCall: 2,
      resumedRun: async (context) => {
        context.reportNodeStart?.("publish");
        context.reportNodeFailure?.({ nodeId: "publish", message: "boom" });
        throw new TypeError("boom");
      },
    },
    {
      name: "another step throws the refusal",
      killCall: 2,
      resumedRun: async (context) => {
        try {
          await honestWrite(context, "publish", "unsafe");
        } catch (error) {
          context.reportNodeStart?.("guard");
          context.reportNodeFailure?.({ nodeId: "guard", message: (error as Error).message });
          throw error;
        }
        return { status: "succeeded" };
      },
    },
    {
      name: "the kill hit the read before the write",
      killCall: 1,
      resumedRun: async (context) => {
        const ids = { run_id: context.runId, node_id: "publish" };
        context.runtime.idempotencyStore.begin(`publish-${context.runId}`, ids);
        await honestWrite(context, "publish", "unsafe");
        return { status: "succeeded" };
      },
    },
  ];
  for (const testCase of cases) {
    await suite.test(testCase.name, async () => {
      const project = honestNewProject();
      const workflow = honestWorkflow(async (context) => (context.attempt === 1 ? honestReadThenPost(context) : testCase.resumedRun(context)));

      const result = await honestRun(project, workflow, { faults: [{ kind: "kill", fire: 3, call: testCase.killCall }], approvals: {} });

      assert.equal(result.exitCode, 4);
      const summary = honestReadSummary(project);
      assert.equal(summary.faults_injected.kill, 1);
      assert.equal(summary.failures.length, 1);
      assert.equal(summary.failures[0].fault_injected, false);
      assert.equal("fault" in summary.failures[0], false);
    });
  }
});

// D41: with one planned run the kill passes over the unsafe write and lands on the next other call.
test("a kill that skips unsafe writes lands on the next call and the run works", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    await honestReadThenPost(context);
    await context.runtime.connectorClient.call("rows.read", {});
    return { status: "succeeded" };
  });
  workflow.trigger = honestOneRunTrigger;

  const result = await honestRun(project, workflow, { faults: [{ kind: "kill", fire: 1, call: 2, skipUnsafeWrites: true }], approvals: {} });

  assert.equal(result.exitCode, 0);
  const summary = honestReadSummary(project);
  assert.deepEqual(summary.fires, { planned: 1, succeeded: 1, failed: 0, waiting_approval: 0 });
  assert.equal(summary.faults_injected.kill, 1);
  assert.equal(summary.restarts, 1);
  assert.equal(summary.ledger.entries, 1);
});

// D41: when the unsafe write is the last call the kill is not tried, and the count says so.
test("a kill that finds only an unsafe write is not tried", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(honestReadThenPost);
  workflow.trigger = honestOneRunTrigger;

  const result = await honestRun(project, workflow, { faults: [{ kind: "kill", fire: 1, call: 2, skipUnsafeWrites: true }], approvals: {} });

  assert.equal(result.exitCode, 0);
  const summary = honestReadSummary(project);
  assert.equal(summary.fires.succeeded, 1);
  assert.equal(summary.faults_injected.kill, 0);
});

// honestTimeoutOfRunThreeAtTheWrite hits the write of run 3 (call 2) with a timeout.
const honestTimeoutOfRunThreeAtTheWrite: FaultPlan = { faults: [{ kind: "timeout", fire: 3, call: 2 }], approvals: {} };

// honestReadThenRetriedPost is like honestReadThenPost, but the write is retried after a timeout, like a generated step.
function honestReadThenRetriedPost(publishReplay: "safe" | "unsafe"): (context: SimulationRunContext) => Promise<FireOutcome> {
  return async (context) => {
    context.reportNodeStart?.("fetch_news");
    try {
      await withRetry(() => context.runtime.connectorClient.call("rows.read", {}), honestRetryPolicy, context.clock);
    } catch (error) {
      context.reportNodeFailure?.({ nodeId: "fetch_news", message: (error as Error).message });
      throw error;
    }
    await withRetry(() => honestWrite(context, "publish", publishReplay), honestRetryPolicy, context.clock);
    return { status: "succeeded" };
  };
}

// D57: a timeout during an unsafe write leaves its result unknown, so the retry stops at that same write on purpose.
// That stop is excused as the fault's own failure, like the stop after a kill (D41).
test("the stop at an unsafe write after a timeout is excused", async () => {
  const project = honestNewProject();

  const result = await honestRun(project, honestWorkflow(honestReadThenRetriedPost("unsafe")), honestTimeoutOfRunThreeAtTheWrite);

  assert.equal(result.exitCode, 0);
  const summary = honestReadSummary(project);
  assert.deepEqual(summary.fires, { planned: 24, succeeded: 23, failed: 1, waiting_approval: 0 });
  const failure = summary.failures[0];
  assert.equal(failure.reason, "unresolved");
  assert.equal(failure.fault_injected, true);
  assert.equal(failure.fault.kind, "timeout");
  assert.equal(failure.fault.node_id, "publish");
  assert.equal(failure.fault.replay, "unsafe");
  assert.equal(failure.fault.idempotency_key, `publish-${failure.fire_run_id}`);
});

// D57: every other failure after a timeout stays real.
test("any other failure after a timeout is a real failure", async (suite) => {
  const cases: Array<{ name: string; plan: FaultPlan; workflow: (context: SimulationRunContext) => Promise<FireOutcome> }> = [
    {
      name: "the timeout hit a read, and the write stops by itself",
      plan: { faults: [{ kind: "timeout", fire: 3, call: 1 }], approvals: {} },
      workflow: async (context) => {
        context.reportNodeStart?.("fetch_news");
        try {
          await context.runtime.connectorClient.call("rows.read", {});
        } catch {
          // The read failed; the step goes on and its write finds a begun key of its own.
        }
        if (context.fire === 3) {
          context.runtime.idempotencyStore.begin(`publish-${context.runId}`, { run_id: context.runId, node_id: "publish" });
        }
        await honestWrite(context, "publish", "unsafe");
        return { status: "succeeded" };
      },
    },
    {
      name: "another step reports the stop",
      plan: honestTimeoutOfRunThreeAtTheWrite,
      workflow: async (context) => {
        try {
          await honestReadThenRetriedPost("unsafe")(context);
        } catch (error) {
          context.reportNodeStart?.("guard");
          context.reportNodeFailure?.({ nodeId: "guard", message: (error as Error).message });
          throw error;
        }
        return { status: "succeeded" };
      },
    },
    {
      name: "the retry fails with an error of its own",
      plan: honestTimeoutOfRunThreeAtTheWrite,
      workflow: async (context) => {
        context.reportNodeStart?.("fetch_news");
        await context.runtime.connectorClient.call("rows.read", {});
        context.reportNodeStart?.("publish");
        try {
          await withRetry(() => honestWrite(context, "publish", "unsafe"), honestRetryPolicy, context.clock);
        } catch {
          context.reportNodeFailure?.({ nodeId: "publish", message: "rows is undefined" });
          throw new TypeError("rows is undefined");
        }
        return { status: "succeeded" };
      },
    },
  ];
  for (const testCase of cases) {
    await suite.test(testCase.name, async () => {
      const project = honestNewProject();

      const result = await honestRun(project, honestWorkflow(testCase.workflow), testCase.plan);

      assert.equal(result.exitCode, 4);
      const summary = honestReadSummary(project);
      assert.equal(summary.failures.length, 1);
      assert.equal(summary.failures[0].fault_injected, false);
      assert.equal("fault" in summary.failures[0], false);
    });
  }
});

// F06: a step that wraps the injected error (cause) still failed because of it.
test("an injected error wrapped with a cause is still the fault's own failure", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    context.reportNodeStart?.("fetch_news");
    try {
      await context.runtime.connectorClient.call("rows.read", {});
    } catch (error) {
      context.reportNodeFailure?.({ nodeId: "fetch_news", message: "could not read the news" });
      throw new Error("could not read the news", { cause: error });
    }
    return { status: "succeeded" };
  });

  const result = await honestRun(project, workflow, honestFaultOnRunThree);

  assert.equal(result.exitCode, 0);
  const failure = honestReadSummary(project).failures[0];
  assert.equal(failure.fault_injected, true);
  assert.equal(failure.fault.kind, "429");
  // R03: Forge checks the text of the injected error in the message, so a wrapped error carries it.
  assert.equal(failure.message.includes(failure.fault.message), true);
});

// honestDefaultFaultPlan is the plan Go's BuildFaultPlan gives for two or more planned runs: a 429 and a timeout from run 2
// on, and one kill at run 1 + seed mod runs (moved off run 1), call 1 + (seed div runs) mod 2.
function honestDefaultFaultPlan(seed: number, plannedRuns: number): FaultPlan {
  const killFire = 1 + (seed % plannedRuns) === 1 ? 2 : 1 + (seed % plannedRuns);
  const killCall = 1 + (Math.floor(seed / plannedRuns) % 2);
  return {
    faults: [
      { kind: "429", probability: 0.2, fromFire: 2, retryAfterSeconds: 30 },
      { kind: "timeout", probability: 0.05, fromFire: 2, timeoutSeconds: 20 },
      { kind: "kill", fire: killFire, call: killCall },
    ],
    approvals: {},
  };
}

// honestRunWithSeed runs the workflow over the window with the seed.
async function honestRunWithSeed(project: string, workflow: SimulationWorkflow, windowText: string, seed: number, plannedRuns: number) {
  const windowMilliseconds = windowText === "24h" ? 24 * honestHourMilliseconds : 7 * 24 * honestHourMilliseconds;
  return runSimulation({
    workflow,
    projectDirectory: project,
    runId: honestRunId,
    start: honestStart,
    windowMilliseconds,
    windowText,
    seed,
    faultPlan: honestDefaultFaultPlan(seed, plannedRuns),
    createRuntime: honestCreateRuntime,
  });
}

// D57: a correct read-then-post workflow with retries never fails because of the default faults, whatever the seed, for
// hourly and daily plans; the same workflow with a step that is broken always fails.
test("the default faults never fail a correct read then post workflow, for seeds 1 to 10", async (suite) => {
  const plans = [
    { name: "hourly", trigger: honestHourlyTrigger, windowText: "24h", plannedRuns: 24 },
    { name: "daily", trigger: honestOneRunTrigger, windowText: "7d", plannedRuns: 7 },
  ];
  for (const plan of plans) {
    for (let seed = 1; seed <= 10; seed += 1) {
      await suite.test(`${plan.name} seed ${seed}`, async () => {
        const correct: SimulationWorkflow = { name: "honest_check", version: "v0.0.1", trigger: plan.trigger, runOnce: honestReadThenRetriedPost("unsafe") };
        const broken: SimulationWorkflow = {
          ...correct,
          runOnce: async (context) => {
            await honestReadThenRetriedPost("unsafe")(context);
            context.reportNodeStart?.("guard");
            context.reportNodeFailure?.({ nodeId: "guard", message: "boom" });
            throw new TypeError("boom");
          },
        };

        const correctProject = honestNewProject();
        const correctResult = await honestRunWithSeed(correctProject, correct, plan.windowText, seed, plan.plannedRuns);
        const brokenResult = await honestRunWithSeed(honestNewProject(), broken, plan.windowText, seed, plan.plannedRuns);

        assert.equal(correctResult.exitCode, 0, JSON.stringify(honestReadSummary(correctProject).failures.slice(0, 2)));
        assert.equal(brokenResult.exitCode, 4);
      });
    }
  }
});

// R05: after a timeout at an unsafe write, a stop at another write (another key) or another kind of idempotency error is
// a real failure, and so is a stop that the step wrapped in another error.
test("a stop that is not exactly the timed out write's own is a real failure", async (suite) => {
  const afterTheTimedOutWrite: Array<{ name: string; plan: FaultPlan; then: (context: SimulationRunContext) => Promise<void> }> = [
    {
      name: "the stop is at another key of the same step",
      plan: honestTimeoutOfRunThreeAtTheWrite,
      then: async (context) => {
        const ids = { run_id: context.runId, node_id: "publish" };
        const otherKey = `other-${context.runId}`;
        context.runtime.idempotencyStore.begin(otherKey, ids);
        try {
          await context.runtime.idempotencyStore.performOnce({ ...ids, key: otherKey, replay: "unsafe" }, async () => undefined);
        } catch (error) {
          context.reportNodeFailure?.({ nodeId: "publish", message: (error as Error).message });
          throw error;
        }
      },
    },
    {
      name: "the idempotency error is of another reason",
      plan: honestTimeoutOfRunThreeAtTheWrite,
      then: async (context) => {
        const error = new IdempotencyError({ key: `publish-${context.runId}`, reason: "already_begun" });
        context.reportNodeFailure?.({ nodeId: "publish", message: error.message });
        throw error;
      },
    },
    {
      name: "the step wrapped the stop in another error",
      plan: honestTimeoutOfRunThreeAtTheWrite,
      then: async (context) => {
        try {
          await honestWrite(context, "publish", "unsafe");
        } catch (error) {
          context.reportNodeFailure?.({ nodeId: "publish", message: "could not publish" });
          throw new Error("could not publish", { cause: error });
        }
      },
    },
  ];
  for (const testCase of afterTheTimedOutWrite) {
    await suite.test(testCase.name, async () => {
      const project = honestNewProject();
      const workflow = honestWorkflow(async (context) => {
        context.reportNodeStart?.("fetch_news");
        await context.runtime.connectorClient.call("rows.read", {});
        if (context.fire !== 3) {
          return { status: "succeeded" };
        }
        try {
          await honestWrite(context, "publish", "unsafe");
        } catch {
          // The timeout: the write may have happened. What the step does next is the case.
        }
        await testCase.then(context);
        return { status: "succeeded" };
      });

      const result = await honestRun(project, workflow, testCase.plan);

      assert.equal(result.exitCode, 4);
      const summary = honestReadSummary(project);
      assert.equal(summary.failures.length, 1);
      assert.equal(summary.failures[0].fault_injected, false);
    });
  }
});

// R05 (D41): a stop after a kill that the step wrapped in another error is a real failure, like after a timeout.
test("a stop after a kill that the step wrapped in another error is a real failure", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    if (context.attempt === 1) {
      return honestReadThenPost(context);
    }
    try {
      await honestWrite(context, "publish", "unsafe");
    } catch (error) {
      context.reportNodeFailure?.({ nodeId: "publish", message: "could not publish" });
      throw new Error("could not publish", { cause: error });
    }
    return { status: "succeeded" };
  });

  const result = await honestRun(project, workflow, honestKillOfRunThreeAtTheWrite);

  assert.equal(result.exitCode, 4);
  assert.equal(honestReadSummary(project).failures[0].fault_injected, false);
});

// N02: the fault's text comes first and the step's cut message last, so a key start at the cut is still at the end.
test("a wrapped injected error keeps the cut message at the end of the failure message", async () => {
  const project = honestNewProject();
  const workflow = honestWorkflow(async (context) => {
    context.reportNodeStart?.("fetch_news");
    try {
      await context.runtime.connectorClient.call("rows.read", {});
    } catch (error) {
      context.reportNodeFailure?.({ nodeId: "fetch_news", message: "bad key sk-live-0" });
      throw new Error("bad key sk-live-0", { cause: error });
    }
    return { status: "succeeded" };
  });

  await honestRun(project, workflow, honestFaultOnRunThree);

  const failure = honestReadSummary(project).failures[0];
  assert.equal(failure.message.startsWith(failure.fault.message), true);
  assert.equal(failure.message.endsWith("; wrapped by: Error: bad key sk-live-0"), true);
});
