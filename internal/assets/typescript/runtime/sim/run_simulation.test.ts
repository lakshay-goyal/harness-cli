// Tests of the simulation driver (spec S35 §4.3–§4.7, R12–R33).
// The sample workflow lives in this file (not in sample_workflow_fixture.ts): a non-test .ts file in sim/ would be
// copied into every generated project, and this stage may only add test files.
import { after, describe, test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { VirtualClock } from "../clock.ts";
import type { Clock } from "../clock.ts";
import { createFixtureConnectorClient } from "../connector_client.ts";
import type { ConnectorFixture } from "../connector_client.ts";
import { EffectGate } from "../effect_gate.ts";
import type { EffectRequest } from "../effect_gate.ts";
import { LlmOutputError } from "../errors.ts";
import { IdempotencyStore } from "../idempotency_store.ts";
import type { ReplayPolicy } from "../idempotency_store.ts";
import { appendJsonLine, readLedger } from "../ledger.ts";
import type { LedgerEntry } from "../ledger.ts";
import { createFixtureLlmClient } from "../llm_client.ts";
import type { LlmResponse } from "../llm_client.ts";
import { defaultRetryPolicy, seedFromText, withRetry } from "../retry.ts";
import { emptyFaultPlan } from "./fault_plan.ts";
import type { FaultPlan, FaultRule } from "./fault_plan.ts";
import { fireRunId, maxAttemptsPerFire, runSimulation, runSimulationFromArguments, simulationSchemaVersion } from "./run_simulation.ts";
import type { SimulationIo } from "./run_simulation.ts";
import { SimulatedKillError } from "./simulation_errors.ts";
import { createSimulationRuntime, loadFixtureLlmClient, runtimePaths } from "./simulation_runtime.ts";
import type {
  ApprovalDecision,
  FireOutcome,
  RuntimePaths,
  SimulationOptions,
  SimulationRunContext,
  SimulationRuntime,
  SimulationTrigger,
  SimulationWorkflow,
} from "./simulation_types.ts";

const runTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-sim-run-"));
after(() => {
  rmSync(runTemporaryRoot, { recursive: true, force: true });
});

const runSimulationRunId = "run-20261130T000000-a1b2c3";
const runMonday = new Date("2026-11-30T00:00:00.000Z");
const runHourMilliseconds = 60 * 60 * 1000;
const runDayMilliseconds = 24 * runHourMilliseconds;
const runWeekdayTrigger: SimulationTrigger = { type: "schedule", schedule: "0 9 * * 1-5", timeZone: "Europe/London" };
const runDailyTrigger: SimulationTrigger = { type: "schedule", schedule: "0 9 * * *", timeZone: "Europe/London" };
const runSimFolder = dirname(fileURLToPath(import.meta.url));
let runProjectCount = 0;

// RunTranscriptEvent is one parsed line of transcript.jsonl.
interface RunTranscriptEvent {
  schema_version: number;
  seq: number;
  at: string;
  type: string;
  data: Record<string, unknown>;
}

// runNewProject makes a new empty project folder in the temp root.
function runNewProject(): string {
  runProjectCount += 1;
  const project = join(runTemporaryRoot, `project_${runProjectCount}`);
  mkdirSync(project);
  return project;
}

// runRunDirectory is <project>/.forge/sim/<run id>.
function runRunDirectory(project: string): string {
  return join(project, ".forge", "sim", runSimulationRunId);
}

// runLlmResponse is the recorded model answer every fake LLM gives.
function runLlmResponse(): LlmResponse {
  return { text: "Digest for the week", json: undefined, model: "claude-opus-5-5", stopReason: "end_turn", inputTokens: 12, outputTokens: 6 };
}

// runPlan builds an in-memory fault plan.
function runPlan(rules: FaultRule[], approvals: Record<string, ApprovalDecision> = {}): FaultPlan {
  return { faults: rules, approvals };
}

// runWebhookTrigger builds a webhook trigger with count events, one hour apart from Monday 10:00 UTC.
function runWebhookTrigger(count: number): SimulationTrigger {
  const events: string[] = [];
  for (let index = 0; index < count; index += 1) {
    events.push(new Date(runMonday.getTime() + (10 + index) * runHourMilliseconds).toISOString());
  }
  return { type: "webhook", events, timeZone: "Europe/London" };
}

// RunFakeRuntimes is a createRuntime fake and what it was called with.
interface RunFakeRuntimes {
  createRuntime: (paths: RuntimePaths, clock: Clock) => SimulationRuntime;
  pathsSeen: RuntimePaths[];
  clocksSeen: Clock[];
}

// runFakeRuntimes builds runtimes from the real S27 gate (simulate) and store over the given paths, a sheets fixture
// connector and a fixture LLM, all reading time from the simulation clock.
function runFakeRuntimes(connectorCalls?: ConnectorFixture[]): RunFakeRuntimes {
  const pathsSeen: RuntimePaths[] = [];
  const clocksSeen: Clock[] = [];
  const calls = connectorCalls ?? [{ operation: "rows.read", result: { rows: [{ id: "r1" }] }, repeat: true }];
  const createRuntime = (paths: RuntimePaths, clock: Clock): SimulationRuntime => {
    pathsSeen.push(paths);
    clocksSeen.push(clock);
    const now = () => clock.now();
    const responses: LlmResponse[] = [];
    for (let index = 0; index < 10; index += 1) {
      responses.push(runLlmResponse());
    }
    return {
      effectGate: new EffectGate({ mode: "simulate", now, ledgerPath: paths.ledgerFile }),
      idempotencyStore: new IdempotencyStore(paths.idempotencyFile, now),
      connectorClient: createFixtureConnectorClient({ schema_version: 1, connector: "sheets", calls }),
      llm: createFixtureLlmClient(responses),
      traceFile: paths.traceFile,
    };
  };
  return { createRuntime, pathsSeen, clocksSeen };
}

// runPostRequest is the one write a fire makes through the gate.
function runPostRequest(context: SimulationRunContext, text: string): EffectRequest {
  return {
    run_id: context.runId,
    node_id: "publish",
    connector: "x",
    operation: "posts.create",
    effects: "external_write",
    payload: { text },
    idempotency_key: `post-${context.runId}`,
  };
}

// RunSampleOptions choose the replay rule of the post and an optional approval step.
interface RunSampleOptions {
  replay: ReplayPolicy;
  approvalNode?: string;
}

// RunSampleWorkflow is the sample workflow plus the key state each attempt saw at its start ("fire:attempt:state").
type RunSampleWorkflow = SimulationWorkflow & { keyStatesSeen: string[] };

// runSampleWorkflow is the spec's sample workflow: read one row, ask the LLM once, then post once through
// retry → idempotency → gate (the S34 wrapper order), every retry seeded with context.seed on context.clock.
function runSampleWorkflow(options: RunSampleOptions): RunSampleWorkflow {
  const workflow: RunSampleWorkflow = {
    name: "sample_digest",
    version: "v0.0.1",
    trigger: runWeekdayTrigger,
    keyStatesSeen: [],
    runOnce: async (context: SimulationRunContext): Promise<FireOutcome> => {
      const runtime = context.runtime;
      const key = `post-${context.runId}`;
      workflow.keyStatesSeen.push(`${context.fire}:${context.attempt}:${runtime.idempotencyStore.lookup(key).state}`);
      const policy = { ...defaultRetryPolicy, seed: context.seed };
      // 1. Read one row.
      await withRetry(() => runtime.connectorClient.call("rows.read", {}), policy, context.clock);
      // 2. Ask the LLM once.
      const answer = await withRetry(() => runtime.llm.complete({ prompt: "Write the digest", maxTokens: 200 }), policy, context.clock);
      // 3. Ask for approval when the sample has an approval step.
      if (options.approvalNode !== undefined) {
        const decision = await context.decideApproval({ nodeId: options.approvalNode, summary: "post the digest" });
        if (decision !== "approved") {
          return { status: "failed", message: `approval ${decision}` };
        }
      }
      // 4. Post once.
      const performRequest = { key, replay: options.replay, run_id: context.runId, node_id: "publish" };
      await withRetry(() => runtime.idempotencyStore.performOnce(performRequest, () => runtime.effectGate.perform(runPostRequest(context, answer.text))), policy, context.clock);
      return { status: "succeeded" };
    },
  };
  return workflow;
}

// runCustomWorkflow builds a workflow from a trigger and a runOnce function.
function runCustomWorkflow(trigger: SimulationTrigger, runOnce: (context: SimulationRunContext) => Promise<FireOutcome>): SimulationWorkflow {
  return { name: "custom_check", version: "v0.0.1", trigger, runOnce };
}

// runOptions builds options for a 7-day run from Monday with seed 42 and no faults, unless overridden.
function runOptions(project: string, workflow: SimulationWorkflow, runtimes: RunFakeRuntimes, overrides: Partial<SimulationOptions> = {}): SimulationOptions {
  return {
    workflow,
    projectDirectory: project,
    runId: runSimulationRunId,
    start: runMonday,
    windowMilliseconds: 7 * runDayMilliseconds,
    windowText: "7d",
    seed: 42,
    faultPlan: emptyFaultPlan,
    createRuntime: runtimes.createRuntime,
    ...overrides,
  };
}

// runReadTranscript reads transcript.jsonl of a project's run.
function runReadTranscript(project: string): RunTranscriptEvent[] {
  const text = readFileSync(join(runRunDirectory(project), "transcript.jsonl"), "utf8");
  return text
    .split("\n")
    .filter((line) => line !== "")
    .map((line) => JSON.parse(line));
}

// runEventsOfType keeps the transcript events of one type.
function runEventsOfType(events: RunTranscriptEvent[], type: string): RunTranscriptEvent[] {
  return events.filter((event) => event.type === type);
}

// runReadSummary reads summary.json of a project's run.
function runReadSummary(project: string): Record<string, any> {
  return JSON.parse(readFileSync(join(runRunDirectory(project), "summary.json"), "utf8"));
}

// runReadLedger reads ledger.jsonl of a project's run; a missing file has no entries.
function runReadLedger(project: string): LedgerEntry[] {
  const path = join(runRunDirectory(project), "ledger.jsonl");
  if (!existsSync(path)) {
    return [];
  }
  return readLedger(path);
}

// runLedgerEntriesWithKey counts ledger entries with one idempotency key.
function runLedgerEntriesWithKey(project: string, key: string): number {
  return runReadLedger(project).filter((entry) => entry.idempotency_key === key).length;
}

// runFireRunIdOf is the fire run id of fire n of the standard run.
function runFireRunIdOf(fire: number, scheduledAt: string): string {
  return fireRunId(runSimulationRunId, fire, new Date(scheduledAt));
}

// runSilentIo is an io that keeps printed lines; its clock and random hex are fixed.
function runSilentIo(): { io: SimulationIo; stdoutLines: string[]; stderrLines: string[] } {
  const stdoutLines: string[] = [];
  const stderrLines: string[] = [];
  const io: SimulationIo = {
    stdout: (line: string) => {
      stdoutLines.push(line.replace(/\n$/, ""));
    },
    stderr: (line: string) => {
      stderrLines.push(line.replace(/\n$/, ""));
    },
    now: () => new Date("2026-12-01T12:00:00.000Z"),
    randomHex: () => "a1b2c3",
  };
  return { io, stdoutLines, stderrLines };
}

// runGateOnlyWorkflow posts once per fire through the gate and nothing else, so it works with the real S27 binding.
function runGateOnlyWorkflow(trigger: SimulationTrigger): SimulationWorkflow {
  return runCustomWorkflow(trigger, async (context) => {
    await context.runtime.effectGate.perform(runPostRequest(context, "gate only"));
    return { status: "succeeded" };
  });
}

// runArgumentsFor are the flags of a run of the standard id in the project.
function runArgumentsFor(project: string, window: string): string[] {
  return ["--simulate", "--window", window, "--start", "2026-11-30T00:00:00Z", "--run-id", runSimulationRunId, "--seed", "42", "--project", project];
}

// T23 · R12, R14: a week runs in well under two seconds, fires start in order and attempts never overlap.
test("fires run in order on one virtual clock in milliseconds of real time", async () => {
  const project = runNewProject();
  const sample = runSampleWorkflow({ replay: "safe" });
  let running = false;
  let overlapped = false;
  const workflow = runCustomWorkflow(runWeekdayTrigger, async (context) => {
    if (running) {
      overlapped = true;
    }
    running = true;
    try {
      return await sample.runOnce(context);
    } finally {
      running = false;
    }
  });
  const startedAt = performance.now();

  const result = await runSimulation(runOptions(project, workflow, runFakeRuntimes()));

  const elapsedMilliseconds = performance.now() - startedAt;
  assert.ok(elapsedMilliseconds < 2000, `took ${elapsedMilliseconds} ms`);
  assert.equal(result.exitCode, 0);
  assert.equal(overlapped, false);
  const fireStarts = runEventsOfType(runReadTranscript(project), "fire_started");
  assert.deepEqual(
    fireStarts.map((event) => event.at),
    ["2026-11-30T09:00:00.000Z", "2026-12-01T09:00:00.000Z", "2026-12-02T09:00:00.000Z", "2026-12-03T09:00:00.000Z", "2026-12-04T09:00:00.000Z"],
  );
  assert.deepEqual(
    fireStarts.map((event) => event.data.fire),
    [1, 2, 3, 4, 5],
  );
});

// T24 · R12 · E17: a fire due while the clock is past it starts at once and records late_by_ms; the clock never goes back.
test("a fire due while the clock is past it runs late", async () => {
  const project = runNewProject();
  const workflow = runCustomWorkflow(runDailyTrigger, async (context) => {
    if (context.fire === 1) {
      await context.clock.sleep(25 * runHourMilliseconds);
    }
    return { status: "succeeded" };
  });
  const options = runOptions(project, workflow, runFakeRuntimes(), { windowMilliseconds: 3 * runDayMilliseconds, windowText: "3d" });

  const result = await runSimulation(options);

  assert.equal(result.exitCode, 0);
  const events = runReadTranscript(project);
  const fireStarts = runEventsOfType(events, "fire_started");
  assert.deepEqual(
    fireStarts.map((event) => [event.at, event.data.late_by_ms]),
    [
      ["2026-11-30T09:00:00.000Z", 0],
      ["2026-12-01T10:00:00.000Z", runHourMilliseconds],
      ["2026-12-02T09:00:00.000Z", 0],
    ],
  );
  assert.equal(fireStarts[1].data.scheduled_at, "2026-12-01T09:00:00.000Z");
  for (let index = 1; index < events.length; index += 1) {
    assert.ok(events[index].at >= events[index - 1].at, `event ${index + 1} goes back in time`);
  }
});

// T25 · R13, R15: each attempt gets a fresh runtime over the §4.7 paths, virtual now, and the per-fire seed.
test("each attempt gets a fresh runtime with virtual now and the fire seed", async () => {
  const project = runNewProject();
  const runtimes = runFakeRuntimes();
  const contexts: SimulationRunContext[] = [];
  const nowMatchesClock: boolean[] = [];
  const workflow = runCustomWorkflow(runWebhookTrigger(2), async (context) => {
    contexts.push(context);
    nowMatchesClock.push(context.now().getTime() === context.clock.now().getTime());
    await context.runtime.connectorClient.call("rows.read", {});
    return { status: "succeeded" };
  });
  const options = runOptions(project, workflow, runtimes, { faultPlan: runPlan([{ kind: "kill", fire: 1, call: 1 }]) });

  await runSimulation(options);

  const runDirectory = runRunDirectory(project);
  const expectedPaths: RuntimePaths = {
    runDirectory,
    ledgerFile: join(runDirectory, "ledger.jsonl"),
    idempotencyFile: join(runDirectory, "idempotency.jsonl"),
    traceFile: join(runDirectory, "trace.jsonl"),
    fixturesDirectory: join(project, "tests", "fixtures"),
  };
  assert.deepEqual(runtimePaths(project, runSimulationRunId), expectedPaths);
  assert.equal(runtimes.pathsSeen.length, 3);
  for (const paths of runtimes.pathsSeen) {
    assert.deepEqual(paths, expectedPaths);
  }
  assert.equal(runtimes.clocksSeen[0], runtimes.clocksSeen[1]);
  assert.equal(runtimes.clocksSeen[1], runtimes.clocksSeen[2]);
  assert.deepEqual(
    contexts.map((context) => [context.fire, context.attempt]),
    [
      [1, 1],
      [1, 2],
      [2, 1],
    ],
  );
  assert.deepEqual(nowMatchesClock, [true, true, true]);
  for (const context of contexts) {
    assert.equal(context.mode, "simulate");
    assert.equal(context.simulationRunId, runSimulationRunId);
    assert.equal(context.clock, runtimes.clocksSeen[0]);
    assert.equal(context.seed, seedFromText(`42:${context.fire}`));
    assert.equal(context.runId, fireRunId(runSimulationRunId, context.fire, context.scheduledAt));
    assert.equal(context.runtime.traceFile, expectedPaths.traceFile);
  }
  assert.equal(contexts[0].scheduledAt.toISOString(), "2026-11-30T10:00:00.000Z");
  assert.equal(contexts[1].runId, contexts[0].runId);
});

// T26 · R24, R25 · E27, E28, E24: outcomes come from the result or the error name; messages are cut to 300 characters.
test("fire outcomes are classified from the result or the error name", async () => {
  const project = runNewProject();
  const workflow = runCustomWorkflow(runDailyTrigger, async (context) => {
    if (context.fire === 1) {
      throw new TypeError("t".repeat(400));
    }
    if (context.fire === 2) {
      return { status: "failed", message: "sheet empty" };
    }
    if (context.fire === 3) {
      const exhausted = new Error("gave up after 4 attempts: x.posts.create failed with status 429");
      exhausted.name = "RetryExhaustedError";
      throw exhausted;
    }
    if (context.fire === 4) {
      const unresolved = new Error("may already have happened");
      unresolved.name = "IdempotencyError";
      throw unresolved;
    }
    if (context.fire === 5) {
      throw new Error("a".repeat(292) + "😀" + "b".repeat(20));
    }
    return { status: "succeeded" };
  });

  const result = await runSimulation(runOptions(project, workflow, runFakeRuntimes()));

  // Slice 3 (S06 Part 2, D34): a planned run failed for a reason the injected fault did not cause, so the simulation exits 4.
  assert.equal(result.exitCode, 4);
  const summary = runReadSummary(project);
  assert.deepEqual(summary.fires, { planned: 7, succeeded: 2, failed: 5, waiting_approval: 0 });
  const failures = summary.failures as Array<Record<string, any>>;
  assert.deepEqual(
    failures.map((failure) => [failure.fire, failure.reason]),
    [
      [1, "uncaught_error"],
      [2, "workflow_failed"],
      [3, "retry_exhausted"],
      [4, "unresolved"],
      [5, "uncaught_error"],
    ],
  );
  assert.ok(failures[0].message.startsWith("TypeError: ttt"), failures[0].message);
  assert.equal(Array.from(failures[0].message as string).length, 300);
  assert.deepEqual(failures[1], {
    fire: 2,
    fire_run_id: runFireRunIdOf(2, "2026-12-01T09:00:00.000Z"),
    scheduled_at: "2026-12-01T09:00:00.000Z",
    reason: "workflow_failed",
    message: "sheet empty",
    fault_injected: false,
  });
  assert.equal(failures[2].message, "RetryExhaustedError: gave up after 4 attempts: x.posts.create failed with status 429");
  assert.equal(failures[3].message, "IdempotencyError: may already have happened");
  const surrogateMessage = failures[4].message as string;
  assert.ok(surrogateMessage.startsWith("Error: aaa"), surrogateMessage);
  assert.ok(surrogateMessage.isWellFormed(), "the cut split a surrogate pair");
  assert.ok(Array.from(surrogateMessage).length <= 300);
  const finished = runEventsOfType(runReadTranscript(project), "fire_finished");
  assert.equal(finished.length, 7);
  assert.equal(finished[1].data.reason, "workflow_failed");
  assert.equal(finished[1].data.message, "sheet empty");
  assert.equal(finished[6].data.status, "succeeded");
  assert.equal("reason" in finished[6].data, false);
});

// T27 · R16, R25 · E18: a 429 on every x call makes every fire give up. Each failure is the fault's own, but no run
// worked, so the simulation fails with exit 4 (feature 012, D34).
test("a 429 storm fails each fire and so the whole simulation", async () => {
  const project = runNewProject();
  const options = runOptions(project, runSampleWorkflow({ replay: "safe" }), runFakeRuntimes(), {
    faultPlan: runPlan([{ kind: "429", probability: 1, connector: "x" }]),
  });

  const result = await runSimulation(options);

  assert.equal(result.exitCode, 4);
  const summary = runReadSummary(project);
  assert.equal(summary.status, "failed");
  assert.deepEqual(summary.fires, { planned: 5, succeeded: 0, failed: 5, waiting_approval: 0 });
  for (const failure of summary.failures as Array<Record<string, any>>) {
    assert.equal(failure.reason, "retry_exhausted");
    // The label still says that the injected fault caused the failure.
    assert.equal(failure.fault_injected, true);
  }
  assert.equal(summary.faults_injected["429"], 20);
  assert.equal(summary.ledger.entries, 0);
  assert.deepEqual(runReadLedger(project), []);
});

// T28 · R19, R21 · E21, E23: a kill after the effect restarts the fire, which reads the begun key back from disk.
test("a kill after the effect restarts the fire from the idempotency file", async () => {
  const project = runNewProject();
  const workflow = runSampleWorkflow({ replay: "safe" });
  const options = runOptions(project, workflow, runFakeRuntimes(), {
    faultPlan: runPlan([
      { kind: "kill", fire: 1, call: 3 },
      { kind: "kill", fire: 2, call: 1 },
    ]),
  });

  const result = await runSimulation(options);

  assert.equal(result.exitCode, 0);
  const events = runReadTranscript(project);
  assert.deepEqual(
    runEventsOfType(events, "process_killed").map((event) => event.data),
    [
      { fire: 1, attempt: 1, call: 3 },
      { fire: 2, attempt: 1, call: 1 },
    ],
  );
  assert.deepEqual(
    runEventsOfType(events, "process_restarted").map((event) => event.data),
    [
      { fire: 1, attempt: 2 },
      { fire: 2, attempt: 2 },
    ],
  );
  const killedIndex = events.findIndex((event) => event.type === "process_killed");
  assert.equal(events[killedIndex + 1].type, "process_restarted");
  const fireOneStarts = runEventsOfType(events, "fire_started").filter((event) => event.data.fire === 1);
  assert.deepEqual(
    fireOneStarts.map((event) => event.data.attempt),
    [1, 2],
  );
  assert.equal(fireOneStarts[1].data.fire_run_id, fireOneStarts[0].data.fire_run_id);
  assert.deepEqual(workflow.keyStatesSeen.slice(0, 4), ["1:1:absent", "1:2:begun", "2:1:absent", "2:2:absent"]);
  const fireOneKey = `post-${runFireRunIdOf(1, "2026-11-30T09:00:00.000Z")}`;
  const fireTwoKey = `post-${runFireRunIdOf(2, "2026-12-01T09:00:00.000Z")}`;
  assert.equal(runLedgerEntriesWithKey(project, fireOneKey), 2);
  assert.equal(runLedgerEntriesWithKey(project, fireTwoKey), 1);
  const summary = runReadSummary(project);
  assert.deepEqual(summary.fires, { planned: 5, succeeded: 5, failed: 0, waiting_approval: 0 });
  assert.equal(summary.restarts, 2);
  assert.equal(summary.faults_injected.kill, 2);
  assert.deepEqual(summary.ledger.duplicate_keys, [fireOneKey]);
});

// T29 · R21 · E22: an unsafe replay after a kill is refused, so the key has one ledger entry and the fire is unresolved.
test("an unsafe replay after a kill leaves one ledger entry and an unresolved failure", async () => {
  const project = runNewProject();
  const options = runOptions(project, runSampleWorkflow({ replay: "unsafe" }), runFakeRuntimes(), {
    faultPlan: runPlan([{ kind: "kill", fire: 1, call: 3 }]),
  });

  const result = await runSimulation(options);

  // Feature 012, D41: the resumed run stops on purpose, so that nothing is sent twice. That stop is the kill's own failure.
  assert.equal(result.exitCode, 0);
  const summary = runReadSummary(project);
  assert.deepEqual(summary.fires, { planned: 5, succeeded: 4, failed: 1, waiting_approval: 0 });
  const failure = (summary.failures as Array<Record<string, any>>)[0];
  assert.equal(failure.fire, 1);
  assert.equal(failure.reason, "unresolved");
  assert.equal(failure.fault_injected, true);
  assert.ok(failure.message.startsWith("IdempotencyError:"), failure.message);
  assert.equal(runLedgerEntriesWithKey(project, `post-${runFireRunIdOf(1, "2026-11-30T09:00:00.000Z")}`), 1);
  assert.deepEqual(summary.ledger.duplicate_keys, []);
});

// T30 · R21, R22 · E24, E25, E26: a caught kill still restarts the fire, later calls all throw, and a third kill stops at restart_limit.
describe("a workflow that ignores the kill is still restarted and stops at three attempts", () => {
  test("a caught kill blocks every later call and the fire is restarted", async () => {
    const project = runNewProject();
    const afterKill: string[] = [];
    let effectRuns = 0;
    const workflow = runCustomWorkflow(runWebhookTrigger(1), async (context) => {
      const runtime = context.runtime;
      try {
        await runtime.connectorClient.call("rows.read", {});
      } catch (killError) {
        afterKill.push(`caught:${(killError as Error).name}`);
        await runtime.effectGate.perform(runPostRequest(context, "after kill")).catch((error: Error) => afterKill.push(`gate:${error.name}`));
        await runtime.llm.complete({ prompt: "x", maxTokens: 10 }).catch((error: Error) => afterKill.push(`llm:${error.name}`));
        await runtime.connectorClient.call("rows.read", {}).catch((error: Error) => afterKill.push(`connector:${error.name}`));
        try {
          runtime.idempotencyStore.begin("post-after-kill", { run_id: context.runId, node_id: "publish" });
        } catch (error) {
          afterKill.push(`begin:${(error as Error).name}`);
        }
        try {
          runtime.idempotencyStore.commit("post-after-kill", { id: 1 });
        } catch (error) {
          afterKill.push(`commit:${(error as Error).name}`);
        }
        const performRequest = { key: "post-after-kill", replay: "safe" as const, run_id: context.runId, node_id: "publish" };
        await runtime.idempotencyStore
          .performOnce(performRequest, async () => {
            effectRuns += 1;
            return "posted";
          })
          .catch((error: Error) => afterKill.push(`performOnce:${error.name}`));
      }
      return { status: "succeeded" };
    });
    const options = runOptions(project, workflow, runFakeRuntimes(), { faultPlan: runPlan([{ kind: "kill", fire: 1, call: 1 }]) });

    const result = await runSimulation(options);

    assert.equal(result.exitCode, 0);
    assert.deepEqual(afterKill, [
      "caught:SimulatedKillError",
      "gate:SimulatedKillError",
      "llm:SimulatedKillError",
      "connector:SimulatedKillError",
      "begin:SimulatedKillError",
      "commit:SimulatedKillError",
      "performOnce:SimulatedKillError",
    ]);
    assert.equal(effectRuns, 0);
    assert.equal(existsSync(join(runRunDirectory(project), "ledger.jsonl")), false);
    assert.equal(existsSync(join(runRunDirectory(project), "idempotency.jsonl")), false);
    const events = runReadTranscript(project);
    assert.deepEqual(runEventsOfType(events, "process_killed").map((event) => event.data), [{ fire: 1, attempt: 1, call: 1 }]);
    assert.deepEqual(runEventsOfType(events, "process_restarted").map((event) => event.data), [{ fire: 1, attempt: 2 }]);
    const finished = runEventsOfType(events, "fire_finished");
    assert.equal(finished.length, 1);
    assert.equal(finished[0].data.status, "succeeded");
    assert.equal(finished[0].data.attempt, 2);
  });

  test("a fire killed on every attempt fails with restart_limit after three attempts", async () => {
    const project = runNewProject();
    const attemptsSeen: number[] = [];
    const workflow = runCustomWorkflow(runWebhookTrigger(1), async (context) => {
      attemptsSeen.push(context.attempt);
      throw new SimulatedKillError(context.fire, context.attempt, 1);
    });

    const result = await runSimulation(runOptions(project, workflow, runFakeRuntimes()));

    // Feature 012, D34: a killed run that does not recover is a real failure.
    assert.equal(result.exitCode, 4);
    assert.equal(maxAttemptsPerFire, 3);
    assert.deepEqual(attemptsSeen, [1, 2, 3]);
    const events = runReadTranscript(project);
    assert.equal(runEventsOfType(events, "process_killed").length, 3);
    assert.equal(runEventsOfType(events, "process_restarted").length, 2);
    const finished = runEventsOfType(events, "fire_finished");
    assert.equal(finished.length, 1);
    assert.equal(finished[0].data.status, "failed");
    assert.equal(finished[0].data.reason, "restart_limit");
    assert.equal(finished[0].data.attempt, 3);
    const summary = runReadSummary(project);
    assert.equal(summary.restarts, 2);
    assert.equal(summary.failures[0].reason, "restart_limit");
    assert.equal(summary.failures[0].fault_injected, false);
  });
});

// T31 · R23 · E27, E28, E29: decisions come from the plan's own approvals; unknown and inherited names are approved.
test("approvals come from the plan and default to approved", async () => {
  const project = runNewProject();
  const decisions: ApprovalDecision[] = [];
  const nodes = ["approve_post", "unknown_node", "constructor", "toString"];
  const workflow = runCustomWorkflow(runWebhookTrigger(1), async (context) => {
    for (const nodeId of nodes) {
      decisions.push(await context.decideApproval({ nodeId, summary: `decide ${nodeId}` }));
    }
    return { status: "succeeded" };
  });
  const options = runOptions(project, workflow, runFakeRuntimes(), { faultPlan: runPlan([], { approve_post: "rejected" }) });

  await runSimulation(options);

  assert.deepEqual(decisions, ["rejected", "approved", "approved", "approved"]);
  const approvalEvents = runEventsOfType(runReadTranscript(project), "approval_decided");
  assert.deepEqual(
    approvalEvents.map((event) => event.data),
    [
      { fire: 1, attempt: 1, node_id: "approve_post", decision: "rejected" },
      { fire: 1, attempt: 1, node_id: "unknown_node", decision: "approved" },
      { fire: 1, attempt: 1, node_id: "constructor", decision: "approved" },
      { fire: 1, attempt: 1, node_id: "toString", decision: "approved" },
    ],
  );
});

// T32 · R26, R27 · E31: transcript lines, summary.json and the stdout line have the documented shapes.
describe("transcript and summary match the documented formats", () => {
  test("transcript.jsonl and summary.json of a clean week", async () => {
    const project = runNewProject();

    const result = await runSimulation(runOptions(project, runSampleWorkflow({ replay: "safe" }), runFakeRuntimes()));

    const transcriptText = readFileSync(join(runRunDirectory(project), "transcript.jsonl"), "utf8");
    assert.ok(transcriptText.endsWith("\n"));
    assert.equal(transcriptText.includes("\n\n"), false);
    const lines = transcriptText.slice(0, -1).split("\n");
    const allowedTypes = ["simulation_started", "fire_started", "fault_injected", "process_killed", "process_restarted", "approval_decided", "fire_finished", "simulation_finished"];
    for (let index = 0; index < lines.length; index += 1) {
      const event = JSON.parse(lines[index]);
      assert.deepEqual(Object.keys(event), ["schema_version", "seq", "at", "type", "data"]);
      assert.equal(event.schema_version, 1);
      assert.equal(event.seq, index + 1);
      assert.match(event.at, /^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{3}Z$/);
      assert.ok(allowedTypes.includes(event.type), event.type);
    }
    const events = runReadTranscript(project);
    const fireOneRunId = runFireRunIdOf(1, "2026-11-30T09:00:00.000Z");
    assert.equal(events[0].type, "simulation_started");
    assert.equal(events[0].at, "2026-11-30T00:00:00.000Z");
    assert.deepEqual(events[0].data, {
      run_id: runSimulationRunId,
      workflow: "sample_digest",
      workflow_version: "v0.0.1",
      window: "7d",
      start: "2026-11-30T00:00:00.000Z",
      end: "2026-12-07T00:00:00.000Z",
      seed: 42,
      time_zone: "Europe/London",
      planned_fires: 5,
    });
    assert.deepEqual(events[1].data, { fire: 1, fire_run_id: fireOneRunId, attempt: 1, scheduled_at: "2026-11-30T09:00:00.000Z", late_by_ms: 0 });
    assert.deepEqual(runEventsOfType(events, "fire_finished")[0].data, { fire: 1, fire_run_id: fireOneRunId, attempt: 1, status: "succeeded" });
    const last = events[events.length - 1];
    assert.equal(last.type, "simulation_finished");
    assert.equal(last.at, "2026-12-07T00:00:00.000Z");
    assert.deepEqual(last.data, { status: "completed", fires_succeeded: 5, fires_failed: 0 });

    const summaryText = readFileSync(join(runRunDirectory(project), "summary.json"), "utf8");
    const summary = JSON.parse(summaryText);
    assert.equal(summaryText, JSON.stringify(summary, null, 2) + "\n");
    assert.deepEqual(summary, {
      schema_version: 1,
      run_id: runSimulationRunId,
      workflow: "sample_digest",
      workflow_version: "v0.0.1",
      status: "completed",
      window: "7d",
      start: "2026-11-30T00:00:00.000Z",
      end: "2026-12-07T00:00:00.000Z",
      time_zone: "Europe/London",
      seed: 42,
      fires: { planned: 5, succeeded: 5, failed: 0, waiting_approval: 0 },
      restarts: 0,
      faults_injected: { "429": 0, timeout: 0, kill: 0 },
      ledger: { entries: 5, entries_without_key: 0, duplicate_keys: [] },
      failures: [],
      error: "",
    });
    assert.equal(simulationSchemaVersion, 1);
    assert.equal(result.exitCode, 0);
    assert.equal(result.runDirectory, runRunDirectory(project));
    assert.deepEqual(JSON.parse(JSON.stringify(result.summary)), summary);
  });

  test("a run without effects has an empty ledger summary", async () => {
    const project = runNewProject();
    const workflow = runCustomWorkflow(runWebhookTrigger(2), async () => ({ status: "succeeded" }));

    await runSimulation(runOptions(project, workflow, runFakeRuntimes()));

    assert.equal(existsSync(join(runRunDirectory(project), "ledger.jsonl")), false);
    assert.deepEqual(runReadSummary(project).ledger, { entries: 0, entries_without_key: 0, duplicate_keys: [] });
  });

  test("the stdout line names the counts and the run folder", async () => {
    const project = runNewProject();
    const output = runSilentIo();

    const exitCode = await runSimulationFromArguments(runArgumentsFor(project, "7d"), runGateOnlyWorkflow(runWeekdayTrigger), output.io);

    assert.equal(exitCode, 0, JSON.stringify(output.stderrLines));
    assert.deepEqual(output.stderrLines, []);
    assert.deepEqual(output.stdoutLines, [
      `simulation ${runSimulationRunId} completed: 5 fires, 5 succeeded, 0 failed, 5 ledger entries in .forge/sim/${runSimulationRunId}`,
    ]);
  });
});

// T33 · R13, R31 · E32: the real S27 binding writes to the sim ledger on virtual time and never builds a live client.
describe("the real S27 binding writes effects to the sim ledger and never goes live", () => {
  test("createSimulationRuntime over a temp project", async () => {
    const project = runNewProject();
    const paths = runtimePaths(project, runSimulationRunId);
    const clock = new VirtualClock(new Date("2026-11-30T09:00:00.000Z"));
    const runtime = createSimulationRuntime(paths, clock);
    clock.advanceBy(1500);
    const context = { runId: "run-20261130T090000-5f0c3e" } as SimulationRunContext;

    const result = await runtime.effectGate.perform(runPostRequest(context, "real binding"));
    runtime.idempotencyStore.begin("post-real", { run_id: context.runId, node_id: "publish" });

    assert.equal(runtime.effectGate.mode, "simulate");
    assert.equal(result.status, "captured");
    const ledger = readLedger(paths.ledgerFile);
    assert.equal(ledger.length, 1);
    assert.equal(ledger[0].at, "2026-11-30T09:00:01.500Z");
    assert.equal(paths.ledgerFile, join(runRunDirectory(project), "ledger.jsonl"));
    const idempotencyLines = readFileSync(paths.idempotencyFile, "utf8").trim().split("\n");
    assert.equal(JSON.parse(idempotencyLines[0]).at, "2026-11-30T09:00:01.500Z");
    assert.equal(runtime.traceFile, paths.traceFile);
    await assert.rejects(runtime.llm.complete({ prompt: "x", maxTokens: 10 }), (error: unknown) => error instanceof LlmOutputError && error.reason === "fixture_exhausted");
    await assert.rejects(runtime.connectorClient.call("rows.read", {}), (error: unknown) => error instanceof Error && error.name === "ConnectorFixtureError");
  });

  test("llm_responses.json answers in order", async () => {
    const project = runNewProject();
    const paths = runtimePaths(project, runSimulationRunId);
    mkdirSync(paths.fixturesDirectory, { recursive: true });
    writeFileSync(join(paths.fixturesDirectory, "llm_responses.json"), JSON.stringify([runLlmResponse()]));

    const runtime = createSimulationRuntime(paths, new VirtualClock(runMonday));
    const answer = await runtime.llm.complete({ prompt: "x", maxTokens: 10 });

    assert.deepEqual(answer, JSON.parse(JSON.stringify(runLlmResponse())));
  });

  test("a fire whose LLM has no fixture fails and the run goes on", async () => {
    const project = runNewProject();
    const output = runSilentIo();
    const workflow = runCustomWorkflow(runDailyTrigger, async (context) => {
      await context.runtime.llm.complete({ prompt: "x", maxTokens: 10 });
      return { status: "succeeded" };
    });

    const exitCode = await runSimulationFromArguments(runArgumentsFor(project, "2d"), workflow, output.io);

    // Slice 3 (S06 Part 2, D34): a planned run failed for a reason the injected fault did not cause, so the simulation exits 4.
    assert.equal(exitCode, 4, JSON.stringify(output.stderrLines));
    const summary = runReadSummary(project);
    assert.deepEqual(summary.fires, { planned: 2, succeeded: 0, failed: 2, waiting_approval: 0 });
    for (const failure of summary.failures as Array<Record<string, any>>) {
      assert.equal(failure.reason, "uncaught_error");
      assert.ok(failure.message.startsWith("LlmOutputError:"), failure.message);
    }
  });
});

// T34 · R29 · E33: the same inputs give byte-identical transcript, summary and ledger, with all three fault kinds.
test("the same inputs give byte-identical outputs", async () => {
  const firstProject = runNewProject();
  const secondProject = runNewProject();
  const plan = runPlan([
    { kind: "429", fire: 1, call: 2, connector: "anthropic", retryAfterSeconds: 30 },
    { kind: "kill", fire: 3, call: 3 },
    { kind: "timeout", probability: 0.3, timeoutSeconds: 20 },
  ]);

  await runSimulation(runOptions(firstProject, runSampleWorkflow({ replay: "safe" }), runFakeRuntimes(), { faultPlan: plan }));
  await runSimulation(runOptions(secondProject, runSampleWorkflow({ replay: "safe" }), runFakeRuntimes(), { faultPlan: plan }));

  for (const fileName of ["transcript.jsonl", "summary.json", "ledger.jsonl"]) {
    const firstBytes = readFileSync(join(runRunDirectory(firstProject), fileName));
    const secondBytes = readFileSync(join(runRunDirectory(secondProject), fileName));
    assert.ok(firstBytes.equals(secondBytes), `${fileName} differs`);
  }
  const summary = runReadSummary(firstProject);
  assert.ok(summary.faults_injected["429"] >= 1);
  assert.equal(summary.faults_injected.kill, 1);
  assert.equal(summary.restarts, 1);
});

// T37 · R31, R33: sim modules import only runtime modules, other sim modules and node: built-ins, and never go live.
test("sim modules import only runtime modules and node built-ins", () => {
  const expectedModules = [
    "fault_injector.ts",
    "fault_plan.ts",
    "faulting_clients.ts",
    "run_simulation.ts",
    "simulation_errors.ts",
    "simulation_runtime.ts",
    "simulation_types.ts",
    "transcript.ts",
  ];
  const fileNames = readdirSync(runSimFolder).filter((name) => name.endsWith(".ts"));
  const specifierPatterns = [/\bfrom\s+"([^"]+)"/g, /\bimport\s*\(\s*"([^"]+)"\s*\)/g, /^\s*import\s+"([^"]+)"/gm];
  const allowedSpecifier = /^(\.\/[a-z_]+\.ts|\.\.\/[a-z_]+\.ts|node:[a-z_/]+)$/;

  const problems: string[] = [];
  for (const fileName of fileNames) {
    const source = readFileSync(join(runSimFolder, fileName), "utf8");
    for (const pattern of specifierPatterns) {
      for (const match of source.matchAll(pattern)) {
        const specifier = match[1];
        if (!allowedSpecifier.test(specifier)) {
          problems.push(`${fileName}: ${specifier}`);
        }
        if (specifier.startsWith(".") && !existsSync(join(runSimFolder, specifier))) {
          problems.push(`${fileName}: ${specifier} does not exist`);
        }
      }
    }
    if (!fileName.endsWith(".test.ts")) {
      for (const forbidden of ['mode: "live"', "createAnthropicLlmClient", "createMcpConnectorClient"]) {
        if (source.includes(forbidden)) {
          problems.push(`${fileName}: uses ${forbidden}`);
        }
      }
    }
  }

  for (const moduleName of expectedModules) {
    assert.ok(fileNames.includes(moduleName), `sim/${moduleName} is missing`);
  }
  assert.deepEqual(problems, []);
});

// T38 · R32: the sample workflow's LLM call is call 2 and goes through the fault wrapper as anthropic/messages.create.
test("the sample workflow's LLM call goes through the fault wrapper", async () => {
  const project = runNewProject();
  const options = runOptions(project, runSampleWorkflow({ replay: "safe" }), runFakeRuntimes(), {
    faultPlan: runPlan([{ kind: "429", fire: 1, call: 2, connector: "anthropic" }]),
  });

  await runSimulation(options);

  const faults = runEventsOfType(runReadTranscript(project), "fault_injected");
  assert.deepEqual(
    faults.map((event) => event.data),
    [{ fire: 1, attempt: 1, call: 2, kind: "429", connector: "anthropic", operation: "messages.create" }],
  );
  assert.deepEqual(runReadSummary(project).fires, { planned: 5, succeeded: 5, failed: 0, waiting_approval: 0 });
});

// T53 · R24, R25 · E22, E23: odd results and thrown non-errors fail the fire as uncaught_error; the run goes on.
test("odd runOnce results and thrown non-errors become uncaught_error", async () => {
  const project = runNewProject();
  const workflow = runCustomWorkflow(runWebhookTrigger(6), async (context) => {
    if (context.fire === 1) {
      return undefined as unknown as FireOutcome;
    }
    if (context.fire === 2) {
      return { status: "weird" } as unknown as FireOutcome;
    }
    if (context.fire === 3) {
      throw "boom";
    }
    if (context.fire === 4) {
      throw null;
    }
    if (context.fire === 5) {
      throw {};
    }
    return { status: "succeeded" };
  });

  const result = await runSimulation(runOptions(project, workflow, runFakeRuntimes()));

  // Slice 3 (S06 Part 2, D34): a planned run failed for a reason the injected fault did not cause, so the simulation exits 4.
  assert.equal(result.exitCode, 4);
  const summary = runReadSummary(project);
  assert.deepEqual(summary.fires, { planned: 6, succeeded: 1, failed: 5, waiting_approval: 0 });
  for (const failure of summary.failures as Array<Record<string, any>>) {
    assert.equal(failure.reason, "uncaught_error");
    assert.equal(typeof failure.message, "string");
    assert.ok(failure.message.length > 0 && Array.from(failure.message as string).length <= 300);
  }
});

// T54 · R20, R23 · E26: after the kill, decideApproval throws SimulatedKillError and no approval is recorded.
test("decideApproval after a kill throws and records nothing", async () => {
  const project = runNewProject();
  const outcomes: string[] = [];
  const workflow = runCustomWorkflow(runWebhookTrigger(1), async (context) => {
    try {
      await context.runtime.connectorClient.call("rows.read", {});
    } catch {
      try {
        await context.decideApproval({ nodeId: "approve_post", summary: "post" });
        outcomes.push("returned");
      } catch (error) {
        outcomes.push((error as Error).name);
      }
    }
    return { status: "succeeded" };
  });
  const options = runOptions(project, workflow, runFakeRuntimes(), { faultPlan: runPlan([{ kind: "kill", fire: 1, call: 1 }]) });

  await runSimulation(options);

  assert.deepEqual(outcomes, ["SimulatedKillError"]);
  assert.deepEqual(runEventsOfType(runReadTranscript(project), "approval_decided"), []);
});

// T57 · R29 · E34: outputs do not depend on the machine's local time zone.
test("outputs are the same under any local time zone", () => {
  const childFolder = join(runTemporaryRoot, "time_zone_child");
  mkdirSync(childFolder);
  const childScript = join(childFolder, "run_in_zone.mjs");
  const runSimulationUrl = new URL("./run_simulation.ts", import.meta.url).href;
  writeFileSync(
    childScript,
    `
import { runSimulationFromArguments } from ${JSON.stringify(runSimulationUrl)};
const project = process.argv[2];
const workflow = {
  name: "zone_check",
  version: "v0.0.1",
  trigger: { type: "schedule", schedule: "0 9 * * 1-5", timeZone: "Europe/London" },
  runOnce: async (context) => {
    await context.runtime.effectGate.perform({
      run_id: context.runId, node_id: "publish", connector: "x", operation: "posts.create",
      effects: "external_write", payload: { at: context.now().toISOString() }, idempotency_key: "post-" + context.runId,
    });
    await context.clock.sleep(90000);
    return { status: "succeeded" };
  },
};
const io = { stdout() {}, stderr(line) { process.stderr.write(line); }, now: () => new Date("2026-12-01T12:00:00Z"), randomHex: () => "a1b2c3" };
process.exitCode = await runSimulationFromArguments(
  ["--simulate", "--window", "7d", "--start", "2026-11-30T00:00:00Z", "--run-id", ${JSON.stringify(runSimulationRunId)}, "--seed", "42", "--project", project],
  workflow,
  io,
);
`,
  );
  const projects: string[] = [];

  for (const zone of ["UTC", "America/Los_Angeles", "Asia/Kolkata"]) {
    const project = runNewProject();
    projects.push(project);
    const child = spawnSync(process.execPath, [childScript, project], { env: { ...process.env, TZ: zone }, encoding: "utf8", timeout: 30000 });
    assert.equal(child.status, 0, `TZ=${zone}: ${child.stderr}`);
  }

  for (const fileName of ["transcript.jsonl", "summary.json", "ledger.jsonl"]) {
    const reference = readFileSync(join(runRunDirectory(projects[0]), fileName));
    for (const project of projects.slice(1)) {
      assert.ok(reference.equals(readFileSync(join(runRunDirectory(project), fileName))), `${fileName} depends on TZ`);
    }
  }
  assert.ok(readFileSync(join(runRunDirectory(projects[0]), "ledger.jsonl"), "utf8").includes('"at":"2026-11-30T09:00:00.000Z"'));
});

// T60 · R27 · E37: ledger stats count missing and empty keys as without key, and list duplicates in code-unit order.
test("ledger stats treat missing and empty keys alike and sort duplicates", async () => {
  const project = runNewProject();
  const keys: Array<string | undefined> = ["b", "B", "a", "a", "B", "", undefined, "é", "é"];
  const workflow = runCustomWorkflow(runWebhookTrigger(1), async (context) => {
    const ledgerFile = join(dirname(context.runtime.traceFile), "ledger.jsonl");
    for (const key of keys) {
      const entry: Record<string, unknown> = {
        schema_version: 1,
        at: context.now().toISOString(),
        run_id: context.runId,
        node_id: "publish",
        connector: "x",
        operation: "posts.create",
        effects: "external_write",
        payload: {},
      };
      if (key !== undefined) {
        entry.idempotency_key = key;
      }
      appendJsonLine(ledgerFile, entry);
    }
    return { status: "succeeded" };
  });

  await runSimulation(runOptions(project, workflow, runFakeRuntimes()));

  assert.deepEqual(runReadSummary(project).ledger, { entries: 9, entries_without_key: 2, duplicate_keys: ["B", "a", "é"] });
});

// T61 · R31 · E38: a corrupt llm_responses.json is refused with the file name, and a fire that needs it fails as uncaught_error.
describe("a corrupt llm_responses.json is refused with the file name", () => {
  const corruptCases: Array<{ name: string; content: string }> = [
    { name: "invalid JSON", content: "{" },
    { name: "an object instead of an array", content: '{"responses":[]}' },
  ];
  for (const testCase of corruptCases) {
    test(testCase.name, () => {
      const fixturesDirectory = join(runNewProject(), "tests", "fixtures");
      mkdirSync(fixturesDirectory, { recursive: true });
      writeFileSync(join(fixturesDirectory, "llm_responses.json"), testCase.content);

      assert.throws(
        () => loadFixtureLlmClient(fixturesDirectory),
        (error: unknown) => error instanceof Error && error.message.includes("llm_responses.json"),
      );
    });
  }

  test("a missing file gives a client with no responses", async () => {
    const fixturesDirectory = join(runNewProject(), "tests", "fixtures");

    const client = loadFixtureLlmClient(fixturesDirectory);

    await assert.rejects(client.complete({ prompt: "x", maxTokens: 10 }), (error: unknown) => error instanceof LlmOutputError && error.reason === "fixture_exhausted");
  });

  test("the driver fails each fire and goes on", async () => {
    const project = runNewProject();
    mkdirSync(join(project, "tests", "fixtures"), { recursive: true });
    writeFileSync(join(project, "tests", "fixtures", "llm_responses.json"), "{");
    const output = runSilentIo();

    const exitCode = await runSimulationFromArguments(runArgumentsFor(project, "2d"), runGateOnlyWorkflow(runDailyTrigger), output.io);

    // Slice 3 (S06 Part 2, D34): a planned run failed for a reason the injected fault did not cause, so the simulation exits 4.
    assert.equal(exitCode, 4, JSON.stringify(output.stderrLines));
    const summary = runReadSummary(project);
    assert.deepEqual(summary.fires, { planned: 2, succeeded: 0, failed: 2, waiting_approval: 0 });
    for (const failure of summary.failures as Array<Record<string, any>>) {
      assert.equal(failure.reason, "uncaught_error");
      assert.ok(failure.message.includes("llm_responses.json"), failure.message);
    }
  });
});

// T62 · R25 · E39: connector fixture errors are not retried; each fire fails as uncaught_error and the run goes on.
describe("connector fixture errors fail the fire and the run goes on", () => {
  const fixtureCases: Array<{ name: string; calls: ConnectorFixture[] }> = [
    { name: "no fixture left", calls: [] },
    { name: "input mismatch", calls: [{ operation: "rows.read", input: { sheet: "other" }, result: { rows: [] }, repeat: true }] },
  ];
  for (const testCase of fixtureCases) {
    test(testCase.name, async () => {
      const project = runNewProject();

      const result = await runSimulation(runOptions(project, runSampleWorkflow({ replay: "safe" }), runFakeRuntimes(testCase.calls)));

      // Slice 3 (S06 Part 2, D34): a planned run failed for a reason the injected fault did not cause, so the simulation exits 4.
      assert.equal(result.exitCode, 4);
      assert.equal(runEventsOfType(runReadTranscript(project), "fire_finished").length, 5);
      const summary = runReadSummary(project);
      assert.deepEqual(summary.fires, { planned: 5, succeeded: 0, failed: 5, waiting_approval: 0 });
      for (const failure of summary.failures as Array<Record<string, any>>) {
        assert.equal(failure.reason, "uncaught_error");
        assert.ok(failure.message.startsWith("ConnectorFixtureError:"), failure.message);
      }
    });
  }
});
