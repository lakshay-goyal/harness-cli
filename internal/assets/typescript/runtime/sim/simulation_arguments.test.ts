// Tests of the flag parsing and refusals of runSimulationFromArguments (spec S35 R01–R05, R07, R28, R30).
import { after, describe, test } from "node:test";
import assert from "node:assert/strict";
import { appendFileSync, chmodSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, relative } from "node:path";

import type { LlmRequest } from "../llm_client.ts";
import { emptyFaultPlan } from "./fault_plan.ts";
import { maxWindowMilliseconds, parseStart, parseWindow, runSimulation, runSimulationFromArguments } from "./run_simulation.ts";
import type { SimulationIo } from "./run_simulation.ts";
import { SimulatedKillError, SimulationError } from "./simulation_errors.ts";
import type { SimulationOptions, SimulationRunContext, SimulationTrigger, SimulationWorkflow } from "./simulation_types.ts";

const argumentsTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-sim-args-"));
after(() => {
  rmSync(argumentsTemporaryRoot, { recursive: true, force: true });
});

const argumentsRunId = "run-20261130T000000-a1b2c3";
const argumentsStart = "2026-11-30T00:00:00Z";
const argumentsHourMilliseconds = 60 * 60 * 1000;
const argumentsDayMilliseconds = 24 * argumentsHourMilliseconds;
const argumentsDailyTrigger: SimulationTrigger = { type: "schedule", schedule: "0 9 * * *", timeZone: "Europe/London" };
let argumentsProjectCount = 0;

// ArgumentsIo is a fake SimulationIo that keeps what was printed and how often random hex was asked for.
interface ArgumentsIo {
  io: SimulationIo;
  stdoutLines: string[];
  stderrLines: string[];
  randomHexByteCounts: number[];
}

// argumentsTestIo builds a fake io whose clock reads 2026-12-01T12:34:56.789Z and whose random hex is a1b2c3.
function argumentsTestIo(): ArgumentsIo {
  const stdoutLines: string[] = [];
  const stderrLines: string[] = [];
  const randomHexByteCounts: number[] = [];
  const io: SimulationIo = {
    stdout: (line: string) => {
      stdoutLines.push(line.replace(/\n$/, ""));
    },
    stderr: (line: string) => {
      stderrLines.push(line.replace(/\n$/, ""));
    },
    now: () => new Date("2026-12-01T12:34:56.789Z"),
    randomHex: (bytes: number) => {
      randomHexByteCounts.push(bytes);
      return "a1b2c3";
    },
  };
  return { io, stdoutLines, stderrLines, randomHexByteCounts };
}

// argumentsNewProject makes a new empty project folder in the temp root.
function argumentsNewProject(): string {
  argumentsProjectCount += 1;
  const project = join(argumentsTemporaryRoot, `project_${argumentsProjectCount}`);
  mkdirSync(project);
  return project;
}

// argumentsWorkflow is a workflow that succeeds and counts its runs; onRun may change files in the run folder.
function argumentsWorkflow(trigger: SimulationTrigger, onRun?: (context: SimulationRunContext) => void): SimulationWorkflow & { runs: number } {
  const workflow = {
    name: "argument_check",
    version: "v0.0.1",
    trigger,
    runs: 0,
    runOnce: async (context: SimulationRunContext) => {
      workflow.runs += 1;
      if (onRun !== undefined) {
        onRun(context);
      }
      return { status: "succeeded" as const };
    },
  };
  return workflow;
}

// argumentsBaseFlags are the flags of a valid one-day run in the project.
function argumentsBaseFlags(project: string): string[] {
  return ["--simulate", "--window", "1d", "--start", argumentsStart, "--run-id", argumentsRunId, "--project", project];
}

// argumentsRunDirectory is <project>/.forge/sim/<run id>.
function argumentsRunDirectory(project: string, runId: string): string {
  return join(project, ".forge", "sim", runId);
}

// argumentsRunFolderOf is the run folder of a running attempt (the folder of its trace file).
function argumentsRunFolderOf(context: SimulationRunContext): string {
  return dirname(context.runtime.traceFile);
}

// argumentsReadSummary reads summary.json of a run.
function argumentsReadSummary(project: string, runId: string): Record<string, unknown> {
  return JSON.parse(readFileSync(join(argumentsRunDirectory(project, runId), "summary.json"), "utf8"));
}

// argumentsReadTranscript reads transcript.jsonl of a run as objects.
function argumentsReadTranscript(project: string, runId: string): Array<{ at: string; type: string; data: Record<string, unknown> }> {
  const text = readFileSync(join(argumentsRunDirectory(project, runId), "transcript.jsonl"), "utf8");
  return text
    .split("\n")
    .filter((line) => line !== "")
    .map((line) => JSON.parse(line));
}

// argumentsExpectRefused checks exit code 2, one stderr line "simulation: …" naming the text, no stdout, and no .forge folder.
function argumentsExpectRefused(exitCode: number, output: ArgumentsIo, project: string, mustName: string): void {
  assert.equal(exitCode, 2);
  assert.deepEqual(output.stdoutLines, []);
  assert.equal(output.stderrLines.length, 1, `stderr: ${JSON.stringify(output.stderrLines)}`);
  assert.ok(output.stderrLines[0].startsWith("simulation: "), output.stderrLines[0]);
  assert.ok(output.stderrLines[0].includes(mustName), `${JSON.stringify(output.stderrLines[0])} does not name ${mustName}`);
  assert.equal(existsSync(join(project, ".forge")), false);
}

// argumentsExpectSimulationError checks that an action throws SimulationError with the reason and exit code 2.
function argumentsExpectSimulationError(action: () => unknown, reason: string): void {
  assert.throws(action, (error: unknown) => {
    assert.ok(error instanceof SimulationError, `expected SimulationError, got ${String(error)}`);
    assert.equal(error.reason, reason);
    assert.equal(error.exitCode, 2);
    return true;
  });
}

// argumentsListFilesDeep lists every file and folder below a folder, relative to it.
function argumentsListFilesDeep(folder: string): string[] {
  return readdirSync(folder, { recursive: true }).map((entry) => String(entry)).sort();
}

// T01 · R01 · E01, E02: hours and days up to 90 days; everything else is invalid_window.
describe("parseWindow reads hours and days up to 90 days", () => {
  test("valid windows", () => {
    const windows = ["24h", "7d", "90d", "2160h"];

    const milliseconds = windows.map((text) => parseWindow(text));

    assert.deepEqual(milliseconds, [24 * argumentsHourMilliseconds, 7 * argumentsDayMilliseconds, 90 * argumentsDayMilliseconds, 2160 * argumentsHourMilliseconds]);
    assert.equal(maxWindowMilliseconds, 90 * argumentsDayMilliseconds);
  });

  for (const text of ["0d", "7", "1w", "7D", " 7d", "91d", "2161h", "10000h"]) {
    test(`window ${JSON.stringify(text)} is refused`, () => {
      argumentsExpectSimulationError(() => parseWindow(text), "invalid_window");
    });
  }

  test("the messages follow the spec examples", () => {
    assert.throws(() => parseWindow("1w"), { message: 'invalid window "1w": use a number of hours or days such as 24h or 7d' });
    assert.throws(() => parseWindow("91d"), { message: 'invalid window "91d": the longest window is 90d' });
  });

  test("a missing --window is refused with exit code 2", async () => {
    const project = argumentsNewProject();
    const output = argumentsTestIo();
    const argv = ["--simulate", "--start", argumentsStart, "--run-id", argumentsRunId, "--project", project];

    const exitCode = await runSimulationFromArguments(argv, argumentsWorkflow(argumentsDailyTrigger), output.io);

    argumentsExpectRefused(exitCode, output, project, "window");
  });
});

// T02 · R02 · E03: --start needs date, time and zone; without it the start is io.now() cut to the whole minute.
describe("parseStart needs a full RFC 3339 instant and defaults to the whole minute", () => {
  test("full instants are read", () => {
    const zulu = parseStart("2026-11-30T00:00:00Z");
    const withMilliseconds = parseStart("2026-11-30T00:00:00.250Z");

    assert.equal(zulu.toISOString(), "2026-11-30T00:00:00.000Z");
    assert.equal(withMilliseconds.toISOString(), "2026-11-30T00:00:00.250Z");
  });

  for (const text of ["2026-11-30", "2026-11-30T00:00:00", "", "tomorrow"]) {
    test(`start ${JSON.stringify(text)} is refused`, () => {
      argumentsExpectSimulationError(() => parseStart(text), "invalid_start");
    });
  }

  test("no --start uses io.now() cut to the minute", async () => {
    const project = argumentsNewProject();
    const output = argumentsTestIo();
    const argv = ["--simulate", "--window", "1d", "--run-id", argumentsRunId, "--project", project];

    const exitCode = await runSimulationFromArguments(argv, argumentsWorkflow(argumentsDailyTrigger), output.io);

    assert.equal(exitCode, 0);
    const summary = argumentsReadSummary(project, argumentsRunId);
    assert.equal(summary.start, "2026-12-01T12:34:00.000Z");
    assert.equal(summary.end, "2026-12-02T12:34:00.000Z");
  });
});

// T03 · R03 · E04, E06, E34: a given run id must match the §8 pattern; a missing one is made from io.now() and 3 random bytes.
describe("run id is checked or made from the clock and random hex", () => {
  for (const runId of ["../../etc", "run-2026-x", "run-20261130T000000-A1B2C3", "run-20261130T000000-a1b2c3/x"]) {
    test(`run id ${JSON.stringify(runId)} is refused and nothing is written`, async () => {
      const project = argumentsNewProject();
      const output = argumentsTestIo();
      const rootBefore = argumentsListFilesDeep(argumentsTemporaryRoot);
      const argv = ["--simulate", "--window", "1d", "--start", argumentsStart, "--run-id", runId, "--project", project];

      const exitCode = await runSimulationFromArguments(argv, argumentsWorkflow(argumentsDailyTrigger), output.io);

      argumentsExpectRefused(exitCode, output, project, "--run-id");
      assert.deepEqual(argumentsListFilesDeep(argumentsTemporaryRoot), rootBefore);
    });
  }

  test("a missing run id comes from io.now() and io.randomHex(3)", async () => {
    const project = argumentsNewProject();
    const output = argumentsTestIo();
    const argv = ["--simulate", "--window", "1d", "--start", argumentsStart, "--project", project];

    const exitCode = await runSimulationFromArguments(argv, argumentsWorkflow(argumentsDailyTrigger), output.io);

    assert.equal(exitCode, 0);
    assert.deepEqual(output.randomHexByteCounts, [3]);
    assert.equal(existsSync(argumentsRunDirectory(project, "run-20261201T123456-a1b2c3")), true);
    assert.ok(output.stdoutLines[0].startsWith("simulation run-20261201T123456-a1b2c3 completed:"), output.stdoutLines[0]);
  });
});

// T04 · R04 · E05, E06: unknown flags, flags without a value and bad seeds are refused with exit code 2, naming the flag.
describe("unknown flags missing values and bad seeds are refused", () => {
  const cases: Array<{ name: string; extra: string[]; mustName: string }> = [
    { name: "unknown flag --fast", extra: ["--fast"], mustName: 'unknown flag "--fast"' },
    { name: "a bare word", extra: ["extra"], mustName: '"extra"' },
    { name: "--seed -1", extra: ["--seed", "-1"], mustName: "--seed: must be an integer from 0 to 4294967295" },
    { name: "--seed 1.5", extra: ["--seed", "1.5"], mustName: "--seed: must be an integer from 0 to 4294967295" },
    { name: "--seed 4294967296", extra: ["--seed", "4294967296"], mustName: "--seed: must be an integer from 0 to 4294967295" },
    { name: "--seed abc", extra: ["--seed", "abc"], mustName: "--seed: must be an integer from 0 to 4294967295" },
    { name: "--seed with no value", extra: ["--seed"], mustName: "--seed" },
    { name: "--faults with no value", extra: ["--faults"], mustName: "--faults" },
  ];
  for (const testCase of cases) {
    test(testCase.name, async () => {
      const project = argumentsNewProject();
      const output = argumentsTestIo();
      const argv = [...argumentsBaseFlags(project), ...testCase.extra];

      const exitCode = await runSimulationFromArguments(argv, argumentsWorkflow(argumentsDailyTrigger), output.io);

      argumentsExpectRefused(exitCode, output, project, testCase.mustName);
    });
  }

  test("seeds 0 and 4294967295 are accepted", async () => {
    for (const seed of ["0", "4294967295"]) {
      const project = argumentsNewProject();
      const output = argumentsTestIo();

      const exitCode = await runSimulationFromArguments([...argumentsBaseFlags(project), "--seed", seed], argumentsWorkflow(argumentsDailyTrigger), output.io);

      assert.equal(exitCode, 0, JSON.stringify(output.stderrLines));
      assert.equal(argumentsReadSummary(project, argumentsRunId).seed, Number(seed));
    }
  });
});

// T05 · R05, R30 · E07, E09: an existing run directory (or a file in its place) is refused, and left as it was.
describe("an existing run directory is refused and left unchanged", () => {
  test("an existing directory with a file in it", async () => {
    const project = argumentsNewProject();
    const runDirectory = argumentsRunDirectory(project, argumentsRunId);
    mkdirSync(runDirectory, { recursive: true });
    writeFileSync(join(runDirectory, "marker.txt"), "keep me");
    const output = argumentsTestIo();

    const exitCode = await runSimulationFromArguments(argumentsBaseFlags(project), argumentsWorkflow(argumentsDailyTrigger), output.io);

    assert.equal(exitCode, 2);
    assert.deepEqual(output.stdoutLines, []);
    assert.deepEqual(output.stderrLines, [`simulation: run directory .forge/sim/${argumentsRunId} already exists`]);
    assert.deepEqual(readdirSync(runDirectory), ["marker.txt"]);
    assert.equal(readFileSync(join(runDirectory, "marker.txt"), "utf8"), "keep me");
  });

  test("an empty existing directory", async () => {
    const project = argumentsNewProject();
    const runDirectory = argumentsRunDirectory(project, argumentsRunId);
    mkdirSync(runDirectory, { recursive: true });
    const output = argumentsTestIo();

    const exitCode = await runSimulationFromArguments(argumentsBaseFlags(project), argumentsWorkflow(argumentsDailyTrigger), output.io);

    assert.equal(exitCode, 2);
    assert.deepEqual(readdirSync(runDirectory), []);
    assert.ok(output.stderrLines[0].includes("already exists"));
  });

  test("a file where the run directory would be", async () => {
    const project = argumentsNewProject();
    const runDirectory = argumentsRunDirectory(project, argumentsRunId);
    mkdirSync(dirname(runDirectory), { recursive: true });
    writeFileSync(runDirectory, "a file");
    const output = argumentsTestIo();

    const exitCode = await runSimulationFromArguments(argumentsBaseFlags(project), argumentsWorkflow(argumentsDailyTrigger), output.io);

    assert.equal(exitCode, 2);
    assert.equal(readFileSync(runDirectory, "utf8"), "a file");
    assert.ok(output.stderrLines[0].includes("already exists"));
  });
});

// T09 · R07 · E11: the seed is the flag, else the plan's seed, else 1; it is written to the transcript and summary.
test("seed comes from the flag then the plan then 1", async () => {
  const planFile = join(argumentsTemporaryRoot, "seed_plan.json");
  writeFileSync(planFile, '{"schema_version":1,"seed":42}');
  const flagProject = argumentsNewProject();
  const planProject = argumentsNewProject();
  const defaultProject = argumentsNewProject();

  const flagExit = await runSimulationFromArguments([...argumentsBaseFlags(flagProject), "--faults", planFile, "--seed", "7"], argumentsWorkflow(argumentsDailyTrigger), argumentsTestIo().io);
  const planExit = await runSimulationFromArguments([...argumentsBaseFlags(planProject), "--faults", planFile], argumentsWorkflow(argumentsDailyTrigger), argumentsTestIo().io);
  const defaultExit = await runSimulationFromArguments(argumentsBaseFlags(defaultProject), argumentsWorkflow(argumentsDailyTrigger), argumentsTestIo().io);

  assert.deepEqual([flagExit, planExit, defaultExit], [0, 0, 0]);
  assert.equal(argumentsReadSummary(flagProject, argumentsRunId).seed, 7);
  assert.equal(argumentsReadTranscript(flagProject, argumentsRunId)[0].data.seed, 7);
  assert.equal(argumentsReadSummary(planProject, argumentsRunId).seed, 42);
  assert.equal(argumentsReadTranscript(planProject, argumentsRunId)[0].data.seed, 42);
  assert.equal(argumentsReadSummary(defaultProject, argumentsRunId).seed, 1);
  assert.equal(argumentsReadTranscript(defaultProject, argumentsRunId)[0].data.seed, 1);
});

// T35 · R28 · E30: when the transcript cannot be written the loop stops, an aborted summary is written and the exit code is 1.
test("an output write failure aborts with exit code 1 and an aborted summary attempt", async () => {
  const project = argumentsNewProject();
  const output = argumentsTestIo();
  const workflow = argumentsWorkflow(argumentsDailyTrigger, (context) => {
    const transcriptFile = join(argumentsRunFolderOf(context), "transcript.jsonl");
    rmSync(transcriptFile, { force: true });
    mkdirSync(transcriptFile);
  });
  const argv = ["--simulate", "--window", "2d", "--start", argumentsStart, "--run-id", argumentsRunId, "--project", project];

  const exitCode = await runSimulationFromArguments(argv, workflow, output.io);

  assert.equal(exitCode, 1);
  assert.equal(workflow.runs, 1);
  assert.deepEqual(output.stdoutLines, []);
  assert.equal(output.stderrLines.length, 1);
  assert.ok(output.stderrLines[0].startsWith("simulation: "), output.stderrLines[0]);
  const summary = argumentsReadSummary(project, argumentsRunId);
  assert.equal(summary.schema_version, 1);
  assert.equal(summary.status, "aborted");
  assert.equal(typeof summary.error, "string");
  assert.notEqual(summary.error, "");
});

// T63 · R28 · E30: a transcript write that fails inside the attempt still aborts the run, even when the workflow
// catches the error, repairs the file and returns succeeded; without the driver's own check the run would go on.
test("a transcript write failure the workflow swallows still aborts the run", async () => {
  const project = argumentsNewProject();
  const output = argumentsTestIo();
  const workflow = {
    name: "argument_check",
    version: "v0.0.1",
    trigger: argumentsDailyTrigger,
    runs: 0,
    runOnce: async (context: SimulationRunContext) => {
      workflow.runs += 1;
      const transcriptFile = join(argumentsRunFolderOf(context), "transcript.jsonl");
      const transcriptBefore = readFileSync(transcriptFile, "utf8");
      rmSync(transcriptFile);
      mkdirSync(transcriptFile);
      try {
        await context.decideApproval({ nodeId: "approve_post", summary: "post the digest" });
      } catch {
        // The workflow swallows the failed write on purpose.
      }
      rmSync(transcriptFile, { recursive: true });
      writeFileSync(transcriptFile, transcriptBefore);
      return { status: "succeeded" as const };
    },
  };
  const argv = ["--simulate", "--window", "2d", "--start", argumentsStart, "--run-id", argumentsRunId, "--project", project];

  const exitCode = await runSimulationFromArguments(argv, workflow, output.io);

  assert.equal(exitCode, 1);
  assert.equal(workflow.runs, 1);
  assert.deepEqual(output.stdoutLines, []);
  assert.equal(output.stderrLines.length, 1);
  assert.ok(output.stderrLines[0].startsWith("simulation: cannot write transcript.jsonl"), output.stderrLines[0]);
  const transcriptTypes = argumentsReadTranscript(project, argumentsRunId).map((event) => event.type);
  assert.deepEqual(transcriptTypes, ["simulation_started", "fire_started"]);
  const summary = argumentsReadSummary(project, argumentsRunId);
  assert.equal(summary.status, "aborted");
});

// T68 · R28, R29: a failed ledger.jsonl write by the S27 gate during a fire aborts the run (exit 1) instead of
// failing this fire and every later one as uncaught_error.
test("a failed ledger write during a fire aborts the run", async () => {
  const project = argumentsNewProject();
  const output = argumentsTestIo();
  const workflow = {
    name: "argument_check",
    version: "v0.0.1",
    trigger: argumentsDailyTrigger,
    runs: 0,
    runOnce: async (context: SimulationRunContext) => {
      workflow.runs += 1;
      mkdirSync(join(argumentsRunFolderOf(context), "ledger.jsonl"));
      await context.runtime.effectGate.perform({
        run_id: context.runId,
        node_id: "publish",
        connector: "x",
        operation: "posts.create",
        effects: "external_write",
        payload: { text: "week 49 digest" },
        idempotency_key: `post-${context.runId}`,
      });
      return { status: "succeeded" as const };
    },
  };
  const argv = ["--simulate", "--window", "2d", "--start", argumentsStart, "--run-id", argumentsRunId, "--project", project];

  const exitCode = await runSimulationFromArguments(argv, workflow, output.io);

  assert.equal(exitCode, 1);
  assert.equal(workflow.runs, 1);
  assert.deepEqual(output.stdoutLines, []);
  assert.equal(output.stderrLines.length, 1);
  assert.ok(output.stderrLines[0].startsWith("simulation: cannot write ledger.jsonl"), output.stderrLines[0]);
  const summary = argumentsReadSummary(project, argumentsRunId);
  assert.equal(summary.status, "aborted");
  const transcriptTypes = argumentsReadTranscript(project, argumentsRunId).map((event) => event.type);
  assert.deepEqual(transcriptTypes, ["simulation_started", "fire_started"]);
});

// T69 · R18, R28: a fault whose fault_injected event cannot be written is not counted in the aborted summary.
test("a fault whose event was not written is not counted", async () => {
  const project = argumentsNewProject();
  const output = argumentsTestIo();
  const planFile = join(project, "plan.json");
  writeFileSync(planFile, JSON.stringify({ schema_version: 1, faults: [{ kind: "429", probability: 1 }] }));
  const workflow = argumentsWorkflow(argumentsDailyTrigger);
  workflow.runOnce = async (context: SimulationRunContext) => {
    workflow.runs += 1;
    const transcriptFile = join(argumentsRunFolderOf(context), "transcript.jsonl");
    rmSync(transcriptFile);
    mkdirSync(transcriptFile);
    await context.runtime.llm.complete({} as LlmRequest);
    return { status: "succeeded" as const };
  };

  const exitCode = await runSimulationFromArguments([...argumentsBaseFlags(project), "--faults", planFile], workflow, output.io);

  assert.equal(exitCode, 1);
  assert.ok(output.stderrLines[0].startsWith("simulation: cannot write transcript.jsonl"), output.stderrLines[0]);
  const summary = argumentsReadSummary(project, argumentsRunId);
  assert.equal(summary.status, "aborted");
  assert.deepEqual(summary.faults_injected, { "429": 0, timeout: 0, kill: 0 });
});

// T36 · R30: every exit-2 refusal prints one stderr line, nothing on stdout, and creates no .forge/sim folder.
describe("refused input prints to stderr only and creates nothing", () => {
  const badPlanFile = join(argumentsTemporaryRoot, "broken_plan.json");
  writeFileSync(badPlanFile, "{");
  const cases: Array<{ name: string; argv: (project: string) => string[]; trigger: SimulationTrigger }> = [
    { name: "invalid_arguments", argv: (project) => [...argumentsBaseFlags(project), "--fast"], trigger: argumentsDailyTrigger },
    { name: "invalid_window", argv: (project) => ["--simulate", "--window", "1w", "--run-id", argumentsRunId, "--project", project], trigger: argumentsDailyTrigger },
    { name: "invalid_start", argv: (project) => ["--simulate", "--window", "1d", "--start", "2026-11-30", "--run-id", argumentsRunId, "--project", project], trigger: argumentsDailyTrigger },
    { name: "invalid_fault_plan", argv: (project) => [...argumentsBaseFlags(project), "--faults", badPlanFile], trigger: argumentsDailyTrigger },
    { name: "invalid_workflow", argv: argumentsBaseFlags, trigger: { type: "schedule", schedule: "61 * * * *", timeZone: "Europe/London" } },
    { name: "no_fire_times", argv: argumentsBaseFlags, trigger: { type: "webhook", events: [], timeZone: "Europe/London" } },
    {
      name: "too_many_fires",
      argv: (project) => ["--simulate", "--window", "7d", "--start", argumentsStart, "--run-id", argumentsRunId, "--project", project],
      trigger: { type: "schedule", schedule: "every 1 minutes", timeZone: "Europe/London" },
    },
  ];
  for (const testCase of cases) {
    test(testCase.name, async () => {
      const project = argumentsNewProject();
      const output = argumentsTestIo();
      const workflow = argumentsWorkflow(testCase.trigger);

      const exitCode = await runSimulationFromArguments(testCase.argv(project), workflow, output.io);

      argumentsExpectRefused(exitCode, output, project, "");
      assert.equal(workflow.runs, 0);
    });
  }
});

// T64 · R10, R30: a workflow export that misses part of the seam is refused as invalid_workflow (exit 2) before anything is written.
describe("a workflow that misses part of the seam is refused", () => {
  const cases: Array<{ name: string; change: (workflow: Record<string, unknown>) => void; mustName: string }> = [
    { name: "no trigger", change: (workflow) => delete workflow.trigger, mustName: "trigger" },
    { name: "blank name", change: (workflow) => (workflow.name = " "), mustName: "name" },
    { name: "no version", change: (workflow) => delete workflow.version, mustName: "version" },
    { name: "runOnce is not a function", change: (workflow) => (workflow.runOnce = "run"), mustName: "runOnce" },
  ];
  for (const testCase of cases) {
    test(testCase.name, async () => {
      const project = argumentsNewProject();
      const output = argumentsTestIo();
      const workflow = argumentsWorkflow(argumentsDailyTrigger);
      testCase.change(workflow as unknown as Record<string, unknown>);

      const exitCode = await runSimulationFromArguments(argumentsBaseFlags(project), workflow, output.io);

      argumentsExpectRefused(exitCode, output, project, `invalid workflow: ${testCase.mustName}`);
      assert.equal(workflow.runs, 0);
    });
  }
});

// T65 · R01, R02, R10: runSimulation called directly refuses a bad start, window or event list before anything is written.
describe("runSimulation refuses bad options without the flag checks", () => {
  const cases: Array<{ name: string; options: Partial<SimulationOptions>; reason: string }> = [
    { name: "an Invalid Date start", options: { start: new Date("not a date") }, reason: "invalid_start" },
    { name: "a zero window", options: { windowMilliseconds: 0 }, reason: "invalid_window" },
    { name: "a window above 90 days", options: { windowMilliseconds: maxWindowMilliseconds + 1 }, reason: "invalid_window" },
    {
      name: "webhook events that are not a list",
      options: { workflow: argumentsWorkflow({ type: "webhook", events: "x" as unknown as string[], timeZone: "Europe/London" }) },
      reason: "invalid_workflow",
    },
  ];
  for (const testCase of cases) {
    test(testCase.name, async () => {
      const project = argumentsNewProject();
      const options: SimulationOptions = {
        workflow: argumentsWorkflow(argumentsDailyTrigger),
        projectDirectory: project,
        runId: argumentsRunId,
        start: new Date(argumentsStart),
        windowMilliseconds: argumentsDayMilliseconds,
        windowText: "1d",
        seed: 1,
        faultPlan: emptyFaultPlan,
        ...testCase.options,
      };

      const running = runSimulation(options);

      await assert.rejects(running, (error: unknown) => {
        assert.ok(error instanceof SimulationError, `expected SimulationError, got ${String(error)}`);
        assert.equal(error.reason, testCase.reason);
        assert.equal(error.exitCode, 2);
        return true;
      });
      assert.equal(existsSync(join(project, ".forge")), false);
    });
  }
});

// T41 · R01 · E01, §4.1: errors carry their reason and exit code; user values are JSON-quoted and cut to 80 characters plus "…".
describe("errors quote user values and cut them to 80 characters", () => {
  test("empty and full-width windows are refused", () => {
    argumentsExpectSimulationError(() => parseWindow(""), "invalid_window");
    argumentsExpectSimulationError(() => parseWindow("７d"), "invalid_window");
  });

  test("a 10 000 character window is quoted to 80 characters", () => {
    const longWindow = "x".repeat(10000);

    assert.throws(
      () => parseWindow(longWindow),
      (error: unknown) => {
        assert.ok(error instanceof SimulationError);
        assert.ok(error.message.includes(`"${"x".repeat(80)}"…`), error.message);
        assert.ok(error.message.length < 200, `message has ${error.message.length} characters`);
        return true;
      },
    );
  });

  test("SimulationError and SimulatedKillError carry their fields", () => {
    const cause = new Error("disk full");

    const refused = new SimulationError("invalid_window", "bad window");
    const failed = new SimulationError("output_failed", "cannot write", cause);
    const killed = new SimulatedKillError(3, 1, 2);

    assert.equal(refused.name, "SimulationError");
    assert.equal((refused as unknown as { code: string }).code, "simulation_error");
    assert.equal(refused.reason, "invalid_window");
    assert.equal(refused.exitCode, 2);
    assert.equal(refused.message, "bad window");
    assert.equal(failed.exitCode, 1);
    assert.equal(failed.cause, cause);
    assert.ok(killed instanceof Error);
    assert.equal(killed.name, "SimulatedKillError");
    assert.equal(killed.message, "simulated process kill at fire 3, attempt 1, call 2");
  });
});

// T42 · R04 · E02: a repeated flag, or a flag whose value is another flag, is refused instead of swallowing the next flag.
describe("a repeated flag or a flag used as a value is refused", () => {
  const cases: Array<{ name: string; argv: (project: string) => string[]; mustName: string }> = [
    { name: "--window twice", argv: (project) => [...argumentsBaseFlags(project), "--window", "2d"], mustName: "--window" },
    { name: "--window followed by --seed", argv: (project) => ["--simulate", "--window", "--seed", "5", "--run-id", argumentsRunId, "--project", project], mustName: "--window" },
    { name: "--run-id followed by --window", argv: (project) => ["--simulate", "--run-id", "--window", "1d", "--project", project], mustName: "--run-id" },
  ];
  for (const testCase of cases) {
    test(testCase.name, async () => {
      const project = argumentsNewProject();
      const output = argumentsTestIo();

      const exitCode = await runSimulationFromArguments(testCase.argv(project), argumentsWorkflow(argumentsDailyTrigger), output.io);

      argumentsExpectRefused(exitCode, output, project, testCase.mustName);
    });
  }
});

// T43 · R02 · E03, E05: instants that do not exist, and years outside four digits, are invalid_start (no silent roll-over).
describe("impossible start instants are refused", () => {
  const impossible = [
    "2026-02-30T00:00:00Z",
    "2026-13-01T00:00:00Z",
    "2026-11-30T24:00:00Z",
    "2026-11-30T23:60:00Z",
    "2026-12-31T23:59:60Z",
    "2026-11-30T00:00:00+25:00",
    "+275760-09-13T00:00:00Z",
  ];
  for (const text of impossible) {
    test(`start ${JSON.stringify(text)}`, () => {
      argumentsExpectSimulationError(() => parseStart(text), "invalid_start");
    });
  }
});

// T44 · R02, R29 · E04: an offset start is normalised to UTC in every output.
test("a start with an offset is normalised to UTC", async () => {
  const project = argumentsNewProject();
  const output = argumentsTestIo();
  const argv = ["--simulate", "--window", "1d", "--start", "2026-11-30T05:30:00+05:30", "--run-id", argumentsRunId, "--project", project];

  const offsetStart = parseStart("2026-11-30T05:30:00+05:30");
  const moonLanding = parseStart("1969-07-20T20:17:00Z");
  const exitCode = await runSimulationFromArguments(argv, argumentsWorkflow(argumentsDailyTrigger), output.io);

  assert.equal(offsetStart.toISOString(), "2026-11-30T00:00:00.000Z");
  assert.equal(moonLanding.toISOString(), "1969-07-20T20:17:00.000Z");
  assert.equal(exitCode, 0);
  const summary = argumentsReadSummary(project, argumentsRunId);
  assert.equal(summary.start, "2026-11-30T00:00:00.000Z");
  assert.equal(summary.end, "2026-12-01T00:00:00.000Z");
  assert.equal(argumentsReadTranscript(project, argumentsRunId)[0].at, "2026-11-30T00:00:00.000Z");
});

// T45 · R04, R30 · E07: --project must be an existing folder; a relative path or one with spaces works.
describe("--project must name an existing folder", () => {
  test("a missing folder is refused and not created", async () => {
    const missing = join(argumentsTemporaryRoot, "missing_project");
    const output = argumentsTestIo();
    const argv = ["--simulate", "--window", "1d", "--start", argumentsStart, "--run-id", argumentsRunId, "--project", missing];

    const exitCode = await runSimulationFromArguments(argv, argumentsWorkflow(argumentsDailyTrigger), output.io);

    assert.equal(exitCode, 2);
    assert.ok(output.stderrLines[0].includes("--project"), output.stderrLines[0]);
    assert.equal(existsSync(missing), false);
  });

  test("a file is refused", async () => {
    const file = join(argumentsTemporaryRoot, "project_file.txt");
    writeFileSync(file, "not a folder");
    const output = argumentsTestIo();
    const argv = ["--simulate", "--window", "1d", "--start", argumentsStart, "--run-id", argumentsRunId, "--project", file];

    const exitCode = await runSimulationFromArguments(argv, argumentsWorkflow(argumentsDailyTrigger), output.io);

    assert.equal(exitCode, 2);
    assert.ok(output.stderrLines[0].includes("--project"), output.stderrLines[0]);
    assert.equal(readFileSync(file, "utf8"), "not a folder");
  });

  test("a relative path with a space is resolved from the working folder", async () => {
    const project = join(argumentsTemporaryRoot, "my project");
    mkdirSync(project);
    const output = argumentsTestIo();
    const argv = ["--simulate", "--window", "1d", "--start", argumentsStart, "--run-id", argumentsRunId, "--project", relative(process.cwd(), project)];

    const exitCode = await runSimulationFromArguments(argv, argumentsWorkflow(argumentsDailyTrigger), output.io);

    assert.equal(exitCode, 0, JSON.stringify(output.stderrLines));
    assert.equal(existsSync(join(argumentsRunDirectory(project, argumentsRunId), "summary.json")), true);
  });
});

// T46 · R05, R28 · E08, E09: a .forge/sim that cannot hold the run folder is output_failed (exit 1), never run_exists.
describe("an unusable .forge/sim folder is an output failure", () => {
  test(".forge/sim is a file", async () => {
    const project = argumentsNewProject();
    mkdirSync(join(project, ".forge"));
    writeFileSync(join(project, ".forge", "sim"), "a file");
    const output = argumentsTestIo();

    const exitCode = await runSimulationFromArguments(argumentsBaseFlags(project), argumentsWorkflow(argumentsDailyTrigger), output.io);

    assert.equal(exitCode, 1);
    assert.deepEqual(output.stdoutLines, []);
    assert.ok(output.stderrLines[0].startsWith("simulation: "), output.stderrLines[0]);
    assert.equal(output.stderrLines[0].includes(`run directory .forge/sim/${argumentsRunId} already exists`), false);
    assert.equal(readFileSync(join(project, ".forge", "sim"), "utf8"), "a file");
  });

  const runsAsRoot = typeof process.getuid === "function" && process.getuid() === 0;
  test(".forge/sim is read-only", { skip: runsAsRoot ? "root ignores folder permissions" : false }, async () => {
    const project = argumentsNewProject();
    const simFolder = join(project, ".forge", "sim");
    mkdirSync(simFolder, { recursive: true });
    chmodSync(simFolder, 0o555);
    const output = argumentsTestIo();

    let exitCode = -1;
    try {
      exitCode = await runSimulationFromArguments(argumentsBaseFlags(project), argumentsWorkflow(argumentsDailyTrigger), output.io);
    } finally {
      chmodSync(simFolder, 0o755);
    }

    assert.equal(exitCode, 1);
    assert.ok(output.stderrLines[0].startsWith("simulation: "), output.stderrLines[0]);
    assert.equal(output.stderrLines[0].includes(`run directory .forge/sim/${argumentsRunId} already exists`), false);
    assert.deepEqual(readdirSync(simFolder), []);
  });
});

// T58 · R28 · E35: when the aborted summary cannot be written either, the exit code is still 1 and no temp file is left.
test("a failed abort summary still returns exit code 1 and leaves no temp file", async () => {
  const project = argumentsNewProject();
  const output = argumentsTestIo();
  const workflow = argumentsWorkflow(argumentsDailyTrigger, (context) => {
    const runFolder = argumentsRunFolderOf(context);
    rmSync(join(runFolder, "transcript.jsonl"), { force: true });
    mkdirSync(join(runFolder, "transcript.jsonl"));
    mkdirSync(join(runFolder, "summary.json"));
    writeFileSync(join(runFolder, "summary.json", "blocker.txt"), "blocks the rename");
  });

  const exitCode = await runSimulationFromArguments(argumentsBaseFlags(project), workflow, output.io);

  assert.equal(exitCode, 1);
  assert.deepEqual(output.stdoutLines, []);
  assert.ok(output.stderrLines.length >= 1);
  assert.ok(output.stderrLines[0].startsWith("simulation: "), output.stderrLines[0]);
  const leftovers = readdirSync(argumentsRunDirectory(project, argumentsRunId)).filter((name) => name.endsWith(".tmp"));
  assert.deepEqual(leftovers, []);
});

// T59 · R28 · E36: a corrupt ledger line becomes an aborted summary with exit code 1, not a stack trace.
test("a corrupt ledger aborts with exit code 1 instead of a stack trace", async () => {
  const project = argumentsNewProject();
  const output = argumentsTestIo();
  const workflow = argumentsWorkflow(argumentsDailyTrigger, (context) => {
    appendFileSync(join(argumentsRunFolderOf(context), "ledger.jsonl"), "{broken\n");
  });

  const exitCode = await runSimulationFromArguments(argumentsBaseFlags(project), workflow, output.io);

  assert.equal(exitCode, 1);
  assert.deepEqual(output.stdoutLines, []);
  assert.ok(output.stderrLines[0].startsWith("simulation: "), output.stderrLines[0]);
  const summary = argumentsReadSummary(project, argumentsRunId);
  assert.equal(summary.status, "aborted");
  assert.notEqual(summary.error, "");
});
