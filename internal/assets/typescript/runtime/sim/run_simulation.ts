// The simulation driver (spec S35 §4.3): runs a generated workflow over a window of virtual time, injects the
// faults of a seeded plan, restarts a fire after a simulated kill, and writes transcript.jsonl, ledger.jsonl and
// summary.json to <project>/.forge/sim/<run id>/. The same inputs always give byte-identical files (R29).
//
// Exit codes: 0 completed (a fire worked, and only injected faults made others fail), 1 aborted, 2 refused input,
// 4 ran to the end, but no fire worked or one failed for a reason of its own. main.ts uses 3 for "waiting for approval".
import { closeSync, fsyncSync, mkdirSync, openSync, renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import { randomBytes } from "node:crypto";
import { basename, dirname, join, resolve, sep } from "node:path";

import { VirtualClock } from "../clock.ts";
import { RetryExhaustedError } from "../errors.ts";
import { checkTimeZone, nextFireTimes, parseSchedule } from "../cron.ts";
import { IdempotencyError } from "../idempotency_store.ts";
import { isBlankText, isJsonObject, readLedger, runIdPattern } from "../ledger.ts";
import { seedFromText } from "../retry.ts";
import { createFaultInjector } from "./fault_injector.ts";
import type { CallSite, FaultInjector, InjectedError } from "./fault_injector.ts";
import { emptyFaultPlan, maxSeed, readFaultPlanFile } from "./fault_plan.ts";
import { wrapRuntimeForFaults } from "./faulting_clients.ts";
import { SimulatedKillError, SimulationError, messageOfFailure, quoteUserValue } from "./simulation_errors.ts";
import { loadOutputSchemas } from "./simulated_result.ts";
import { createSharedSimulationParts, createSimulationRuntime, runtimePaths } from "./simulation_runtime.ts";
import { createTranscriptWriter } from "./transcript.ts";
import type { TranscriptWriter } from "./transcript.ts";
import type {
  ApprovalDecision,
  ApprovalQuestion,
  FailureFault,
  FireFailure,
  FireFailureReason,
  LedgerStats,
  NodeFailure,
  OutputSchemas,
  RuntimePaths,
  SharedSimulationParts,
  SimulationOptions,
  SimulationResult,
  SimulationRunContext,
  SimulationRuntime,
  SimulationSummary,
  SimulationTrigger,
  SimulationWorkflow,
  TranscriptEventInput,
} from "./simulation_types.ts";

const millisecondsInMinute = 60 * 1000;
const millisecondsInHour = 60 * millisecondsInMinute;
const millisecondsInDay = 24 * millisecondsInHour;

/** The longest window a simulation may cover: 90 days. */
export const maxWindowMilliseconds = 90 * millisecondsInDay;
/** The most fires one simulation may plan. */
export const maxFires = 10000;
/** How often one fire may be started: the first attempt and two restarts after kills. */
export const maxAttemptsPerFire = 3;
/** The schema_version of transcript.jsonl and summary.json. */
export const simulationSchemaVersion = 1;

/** Where the driver prints, reads the real clock, and gets random bytes. Tests pass a fake. */
export interface SimulationIo {
  stdout(line: string): void;
  stderr(line: string): void;
  now(): Date;
  randomHex(bytes: number): string;
}

/** The real process: stdout, stderr, the system clock and node:crypto. */
export const processIo: SimulationIo = {
  stdout(line: string): void {
    process.stdout.write(line);
  },
  stderr(line: string): void {
    process.stderr.write(line);
  },
  now(): Date {
    return new Date();
  },
  randomHex(bytes: number): string {
    return randomBytes(bytes).toString("hex");
  },
};

const completedExitCode = 0;
const abortedExitCode = 1;
const runsFailedExitCode = 4;
const maxErrorChainLength = 10;
const simulateFlag = "--simulate";
const valueFlags = ["--window", "--start", "--run-id", "--faults", "--seed", "--project"];
const windowPattern = /^([1-9][0-9]{0,3})(h|d)$/;
const rfc3339Pattern = /^([0-9]{4})-([0-9]{2})-([0-9]{2})T([0-9]{2}):([0-9]{2}):([0-9]{2})(\.[0-9]+)?(Z|[+-]([0-9]{2}):([0-9]{2}))$/;
const seedFlagPattern = /^[0-9]{1,10}$/;
const defaultSeed = 1;
const runIdRandomBytes = 3;
const maxFailureMessageCharacters = 300;
const daysInMonth = [31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
const windowHint = "use a number of hours or days such as 24h or 7d";

// ---------------------------------------------------------------------------
// The entry point S34's main.ts calls
// ---------------------------------------------------------------------------

/** Reads the --simulate flags, runs the simulation, prints the result, and returns the exit code (0, 1, 2 or 4). */
export async function runSimulationFromArguments(argv: string[], workflow: SimulationWorkflow, io: SimulationIo = processIo): Promise<number> {
  try {
    // 1. Read and check every flag; nothing is written before this succeeds.
    const options = readSimulationOptions(argv, workflow, io);
    // 2. Run the simulation.
    const result = await runSimulation(options);
    // 3. An aborted or failed run prints its error; a run that reached its end prints one result line.
    if (result.exitCode !== completedExitCode) {
      io.stderr(`simulation: ${result.summary.error}\n`);
    }
    if (result.exitCode !== abortedExitCode) {
      io.stdout(`${resultLine(result.summary)}\n`);
    }
    return result.exitCode;
  } catch (error) {
    // 4. A refusal (exit 2) or an output failure before the run folder existed (exit 1).
    io.stderr(`simulation: ${messageOfFailure(error)}\n`);
    return error instanceof SimulationError ? error.exitCode : abortedExitCode;
  }
}

// readSimulationOptions turns the flags into SimulationOptions, refusing the first bad one.
function readSimulationOptions(argv: string[], workflow: SimulationWorkflow, io: SimulationIo): SimulationOptions {
  const flags = readFlags(argv);
  const windowText = flags.get("--window");
  if (windowText === undefined) {
    throw new SimulationError("invalid_window", `--window: required; ${windowHint}`);
  }
  const windowMilliseconds = parseWindow(windowText);
  const startText = flags.get("--start");
  const start = startText === undefined ? wholeMinuteOf(io.now()) : parseStart(startText);
  const runId = readRunId(flags.get("--run-id"), io);
  const seedFromFlag = readSeedFlag(flags.get("--seed"));
  const projectDirectory = readProjectDirectory(flags.get("--project"));
  const faultsPath = flags.get("--faults");
  const faultPlan = faultsPath === undefined ? emptyFaultPlan : readFaultPlanFile(faultsPath);
  // The seed is the flag, else the plan's seed, else 1 (R07).
  const seed = seedFromFlag ?? faultPlan.seed ?? defaultSeed;
  return { workflow, projectDirectory, runId, start, windowMilliseconds, windowText, seed, faultPlan };
}

// readFlags returns each value flag once; an unknown word, a repeated flag or a missing value is refused.
function readFlags(argv: string[]): Map<string, string> {
  const flags = new Map<string, string>();
  for (let index = 0; index < argv.length; index += 1) {
    const flag = argv[index];
    if (flag === simulateFlag) {
      continue;
    }
    if (!valueFlags.includes(flag)) {
      const what = flag.startsWith("-") ? "unknown flag" : "unexpected argument";
      throw new SimulationError("invalid_arguments", `${what} ${quoteUserValue(flag)}`);
    }
    if (flags.has(flag)) {
      throw new SimulationError("invalid_arguments", `${flag}: given more than once`);
    }
    const value = argv[index + 1];
    if (value === undefined || value.startsWith("--")) {
      throw new SimulationError("invalid_arguments", `${flag}: needs a value`);
    }
    flags.set(flag, value);
    index += 1;
  }
  return flags;
}

/** Reads a window such as 24h or 7d into milliseconds; at most 90 days. */
export function parseWindow(text: string): number {
  const match = windowPattern.exec(text);
  if (match === null) {
    throw new SimulationError("invalid_window", `invalid window ${quoteUserValue(text)}: ${windowHint}`);
  }
  const unitMilliseconds = match[2] === "h" ? millisecondsInHour : millisecondsInDay;
  const milliseconds = Number(match[1]) * unitMilliseconds;
  if (milliseconds > maxWindowMilliseconds) {
    throw new SimulationError("invalid_window", `invalid window ${quoteUserValue(text)}: the longest window is 90d`);
  }
  return milliseconds;
}

/** Reads a full RFC 3339 date-time with Z or an offset, for example 2026-11-30T00:00:00Z. */
export function parseStart(text: string): Date {
  const instant = parseInstant(text);
  if (instant === undefined) {
    throw new SimulationError("invalid_start", `invalid start ${quoteUserValue(text)}: use a full RFC 3339 date-time such as 2026-11-30T00:00:00Z`);
  }
  return instant;
}

// parseInstant reads an RFC 3339 date-time with a 4-digit year, or returns undefined.
// Every field is checked, so 2026-02-30 or 24:00 never rolls over into another instant.
function parseInstant(text: string): Date | undefined {
  const match = rfc3339Pattern.exec(text);
  if (match === null) {
    return undefined;
  }
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  if (month < 1 || month > 12 || day < 1 || day > daysInMonthOf(year, month)) {
    return undefined;
  }
  if (Number(match[4]) > 23 || Number(match[5]) > 59 || Number(match[6]) > 59) {
    return undefined;
  }
  if (match[8] !== "Z" && (Number(match[9]) > 23 || Number(match[10]) > 59)) {
    return undefined;
  }
  const milliseconds = Date.parse(text);
  if (Number.isNaN(milliseconds)) {
    return undefined;
  }
  return new Date(milliseconds);
}

// daysInMonthOf returns how many days a month of a year has (Gregorian leap years).
function daysInMonthOf(year: number, month: number): number {
  const isLeapYear = (year % 4 === 0 && year % 100 !== 0) || year % 400 === 0;
  if (month === 2 && isLeapYear) {
    return 29;
  }
  return daysInMonth[month - 1];
}

// wholeMinuteOf cuts an instant down to the start of its minute.
function wholeMinuteOf(instant: Date): Date {
  return new Date(Math.floor(instant.getTime() / millisecondsInMinute) * millisecondsInMinute);
}

// readRunId checks a given run id, or makes one from the real UTC time and 3 random bytes.
function readRunId(runIdText: string | undefined, io: SimulationIo): string {
  if (runIdText === undefined) {
    return `run-${compactUtcTime(io.now())}-${io.randomHex(runIdRandomBytes)}`;
  }
  requireRunIdShape(runIdText);
  return runIdText;
}

// requireRunIdShape refuses a run id that could point anywhere but one folder in .forge/sim/.
function requireRunIdShape(runId: string): void {
  if (!runIdPattern.test(runId)) {
    throw new SimulationError("invalid_arguments", `--run-id: ${quoteUserValue(runId)} must look like run-20261130T000000-a1b2c3`);
  }
}

// readSeedFlag returns the --seed value, an integer from 0 to 4294967295, or undefined when the flag is absent.
function readSeedFlag(seedText: string | undefined): number | undefined {
  if (seedText === undefined) {
    return undefined;
  }
  if (!seedFlagPattern.test(seedText) || Number(seedText) > maxSeed) {
    throw new SimulationError("invalid_arguments", `--seed: must be an integer from 0 to ${maxSeed}`);
  }
  return Number(seedText);
}

// readProjectDirectory resolves --project (default: the working folder) and refuses anything but an existing folder.
function readProjectDirectory(projectText: string | undefined): string {
  const projectDirectory = resolve(projectText ?? process.cwd());
  let isFolder = false;
  try {
    isFolder = statSync(projectDirectory).isDirectory();
  } catch {
    isFolder = false;
  }
  if (!isFolder) {
    throw new SimulationError("invalid_arguments", `--project: ${quoteUserValue(projectText ?? projectDirectory)} is not an existing folder`);
  }
  return projectDirectory;
}

// resultLine is the one stdout line of a run that reached its end, completed or failed.
function resultLine(summary: SimulationSummary): string {
  const fires = summary.fires;
  return `simulation ${summary.run_id} ${summary.status}: ${fires.planned} fires, ${fires.succeeded} succeeded, ${fires.failed} failed, ${summary.ledger.entries} ledger entries in .forge/sim/${summary.run_id}`;
}

// failedRunsText is the summary error of a failed run: "0 of 24 runs worked. First problem: step `fetch`: timeout: …".
// The first problem is the first failure with a reason of its own, else (no fire worked) the first failure.
function failedRunsText(run: SimulationRun): string {
  const countText = `${run.firesSucceeded} of ${run.plannedFires} runs worked`;
  const firstProblem = run.failures.find((failure) => !failure.fault_injected) ?? run.failures[0];
  if (firstProblem === undefined) {
    return `${countText}. No run was planned in this time window, so nothing was tested`;
  }
  const step = firstProblem.node_id === undefined ? "" : `step \`${firstProblem.node_id}\`: `;
  const errorCode = firstProblem.error_code ?? firstProblem.reason;
  // The text is printed as one line, so line breaks in the message become spaces.
  const message = firstProblem.message.replace(/\s+/g, " ");
  return `${countText}. First problem: ${step}${errorCode}: ${message}`;
}

// ---------------------------------------------------------------------------
// Planning the fires
// ---------------------------------------------------------------------------

/** Lists the fire instants of a trigger in the window (start, end], ascending; refuses bad triggers and too many fires. */
export function planFireTimes(trigger: SimulationTrigger, start: Date, end: Date): Date[] {
  // 1. The time zone must be one the runtime knows, whatever the trigger type.
  requireKnownTimeZone(trigger.timeZone);
  // 2. A schedule lists its fire times; a webhook or manual trigger uses its event instants.
  let fireTimes: Date[];
  if (trigger.type === "schedule" || trigger.type === "poll") {
    fireTimes = scheduledFireTimes(trigger.schedule, trigger.timeZone, start, end);
  } else if (trigger.type === "webhook" || trigger.type === "manual") {
    fireTimes = eventFireTimes(trigger.events, start, end);
  } else {
    throw new SimulationError("invalid_workflow", `invalid workflow trigger: unknown type ${quoteUserValue(String((trigger as { type: unknown }).type))}`);
  }
  // 3. A plan too big to simulate is refused, never cut short.
  if (fireTimes.length > maxFires) {
    throw new SimulationError("too_many_fires", `the window holds ${fireTimes.length} fires; at most ${maxFires} can be simulated`);
  }
  return fireTimes;
}

// requireKnownTimeZone turns an S26 zone error into invalid_workflow.
function requireKnownTimeZone(timeZone: string): void {
  try {
    checkTimeZone(timeZone);
  } catch (error) {
    throw new SimulationError("invalid_workflow", `invalid workflow trigger: ${messageOfFailure(error)}`, error);
  }
}

// scheduledFireTimes asks S26 for the schedule's fire times; a bad schedule is invalid_workflow with S26's message.
function scheduledFireTimes(schedule: string, timeZone: string, start: Date, end: Date): Date[] {
  try {
    return nextFireTimes(parseSchedule(schedule), timeZone, start, end);
  } catch (error) {
    throw new SimulationError("invalid_workflow", `invalid workflow trigger: ${messageOfFailure(error)}`, error);
  }
}

// eventFireTimes keeps the event instants inside (start, end], ascending; equal instants stay separate fires.
function eventFireTimes(events: string[], start: Date, end: Date): Date[] {
  if (!Array.isArray(events)) {
    throw new SimulationError("invalid_workflow", "invalid workflow trigger: events must be a list of RFC 3339 instants");
  }
  if (events.length === 0) {
    throw new SimulationError("no_fire_times", "the workflow trigger lists no event instants");
  }
  const fireTimes: Date[] = [];
  for (const event of events) {
    const instant = typeof event === "string" ? parseInstant(event) : undefined;
    if (instant === undefined) {
      throw new SimulationError("invalid_workflow", `invalid workflow trigger: event ${quoteUserValue(String(event))} is not an RFC 3339 instant`);
    }
    if (instant.getTime() > start.getTime() && instant.getTime() <= end.getTime()) {
      fireTimes.push(instant);
    }
  }
  fireTimes.sort((first, second) => first.getTime() - second.getTime());
  return fireTimes;
}

/** The run id of fire n: run-<scheduled UTC time>-<first 6 hex of seedFromText("<run id>:<n>")>. */
export function fireRunId(simulationRunId: string, fire: number, scheduledAt: Date): string {
  const hex = seedFromText(`${simulationRunId}:${fire}`).toString(16).padStart(8, "0").slice(0, 6);
  return `run-${compactUtcTime(scheduledAt)}-${hex}`;
}

// compactUtcTime writes an instant as yyyymmddThhmmss in UTC.
function compactUtcTime(instant: Date): string {
  return instant.toISOString().slice(0, 19).replace(/[-:]/g, "");
}

// ---------------------------------------------------------------------------
// Running the simulation
// ---------------------------------------------------------------------------

// SimulationRun is the state of one running simulation.
interface SimulationRun {
  options: SimulationOptions;
  paths: RuntimePaths;
  end: Date;
  plannedFires: number;
  clock: VirtualClock;
  transcript: TranscriptWriter;
  createRuntime: (paths: RuntimePaths, clock: VirtualClock, shared: SharedSimulationParts) => SimulationRuntime;
  // outputSchemas shape the fake result of a simulated write; sharedParts is built on the first attempt and reused.
  outputSchemas: OutputSchemas;
  sharedParts: SharedSimulationParts | undefined;
  // outputError is the first failed transcript write, even one the workflow caught; it stops the run.
  outputError: unknown;
  firesSucceeded: number;
  failures: FireFailure[];
  // firesWaitingApproval counts the failed fires whose approval nobody answered.
  firesWaitingApproval: number;
  restarts: number;
  faultsInjected: { "429": number; timeout: number; kill: number };
}

// FireAttempt names one attempt of one fire.
interface FireAttempt {
  fire: number;
  attempt: number;
  scheduledAt: Date;
  fireRunId: string;
  killedWrite: FailureFault | undefined; // the unsafe write the last attempt was killed at
}

// FailureDetails is why a fire attempt failed; an attempt without one succeeded.
interface FailureDetails {
  reason: FireFailureReason;
  message: string;
  nodeId?: string;
  errorCode?: string;
  waitedForApproval?: boolean;
  fault?: FailureFault;
}

// NotedFault is an injected error with the step that was running when it was thrown.
interface NotedFault {
  error: Error;
  fault: FailureFault;
}

// AttemptNotes is what an attempt told the driver while it ran: the running step, the faults it got, the unsafe write it
// was killed at, the step that failed, and an approval nobody answered.
interface AttemptNotes {
  runningNodeId: string | undefined;
  faults: NotedFault[];
  killedWrite: FailureFault | undefined;
  nodeFailure: NodeFailure | undefined;
  approvalTimedOut: boolean;
}

// AttemptResult is how one attempt ended: killed, failed, or (neither) succeeded.
interface AttemptResult {
  killError: SimulatedKillError | undefined;
  killedWrite: FailureFault | undefined;
  failure: FailureDetails | undefined;
}

/** Runs the workflow over the window and writes the run's files; throws SimulationError for refused input. */
export async function runSimulation(options: SimulationOptions): Promise<SimulationResult> {
  // 1. Check the input, plan the fires and read the output schemas: every refusal happens here, before anything is written.
  requireValidOptions(options);
  const end = new Date(options.start.getTime() + options.windowMilliseconds);
  const fireTimes = planFireTimes(options.workflow.trigger, options.start, end);
  const outputSchemas = await loadOutputSchemas(options.projectDirectory);
  // 2. Create the run folder; an existing one is refused and left as it is.
  const paths = runtimePaths(options.projectDirectory, options.runId);
  createRunDirectory(paths.runDirectory, options.runId);
  // 3. Start the one virtual clock and the transcript.
  const run = startRun(options, paths, end, fireTimes.length, outputSchemas);
  try {
    // 4. Record the start, then run the fires one after another in scheduled order.
    recordEvent(run, simulationStartedEvent(run));
    for (let index = 0; index < fireTimes.length; index += 1) {
      await runFire(run, index + 1, fireTimes[index]);
    }
    // 5. The simulation fails when a fire failed for a reason of its own, and always when no fire worked.
    const hasFailed = run.firesSucceeded === 0 || run.failures.some((failure) => !failure.fault_injected);
    const status = hasFailed ? "failed" : "completed";
    const errorText = hasFailed ? failedRunsText(run) : "";
    // 6. Count the ledger, record the end, and write summary.json.
    const ledgerStats = readLedgerStats(paths.ledgerFile);
    recordEvent(run, simulationFinishedEvent(run, status));
    const summary = buildSummary(run, status, ledgerStats, errorText);
    writeSummary(join(paths.runDirectory, "summary.json"), summary);
    const exitCode = status === "completed" ? completedExitCode : runsFailedExitCode;
    return { exitCode, summary, runDirectory: paths.runDirectory };
  } catch (error) {
    // 7. A failed write or ledger read stops the run: try once to leave an aborted summary behind.
    return abortSimulation(run, error);
  }
}

// requireValidOptions refuses options that did not come through the flag checks.
function requireValidOptions(options: SimulationOptions): void {
  requireRunIdShape(options.runId);
  if (!(options.start instanceof Date) || Number.isNaN(options.start.getTime())) {
    throw new SimulationError("invalid_start", "invalid start: must be a valid date");
  }
  const window = options.windowMilliseconds;
  if (!Number.isInteger(window) || window <= 0 || window > maxWindowMilliseconds) {
    throw new SimulationError("invalid_window", "invalid window: must be above 0 and at most 90d");
  }
  requireValidWorkflow(options.workflow);
}

// requireValidWorkflow refuses a workflow export that misses part of the seam (§4.2), so a broken
// simulationWorkflow is an exit-2 refusal that names the field instead of a TypeError later on.
function requireValidWorkflow(workflow: SimulationWorkflow): void {
  if (!isJsonObject(workflow)) {
    throw new SimulationError("invalid_workflow", "invalid workflow: must be an object");
  }
  if (isBlankText(workflow.name)) {
    throw new SimulationError("invalid_workflow", "invalid workflow: name must be a non-blank string");
  }
  if (isBlankText(workflow.version)) {
    throw new SimulationError("invalid_workflow", "invalid workflow: version must be a non-blank string");
  }
  if (!isJsonObject(workflow.trigger)) {
    throw new SimulationError("invalid_workflow", "invalid workflow: trigger must be an object");
  }
  if (typeof workflow.runOnce !== "function") {
    throw new SimulationError("invalid_workflow", "invalid workflow: runOnce must be a function");
  }
}

// createRunDirectory makes .forge/sim/ and then the run folder itself, which must not exist yet.
function createRunDirectory(runDirectory: string, runId: string): void {
  try {
    mkdirSync(dirname(runDirectory), { recursive: true });
  } catch (cause) {
    throw new SimulationError("output_failed", `cannot create .forge/sim: ${messageOfFailure(cause)}`, cause);
  }
  try {
    // Not recursive: an existing run folder (or a file in its place) fails with EEXIST.
    mkdirSync(runDirectory);
  } catch (cause) {
    if (hasErrorCode(cause, "EEXIST")) {
      throw new SimulationError("run_exists", `run directory .forge/sim/${runId} already exists`);
    }
    throw new SimulationError("output_failed", `cannot create .forge/sim/${runId}: ${messageOfFailure(cause)}`, cause);
  }
}

// hasErrorCode reports whether a thrown fs error has the given code.
function hasErrorCode(error: unknown, code: string): boolean {
  return typeof error === "object" && error !== null && (error as { code?: unknown }).code === code;
}

// startRun builds the state of a new run: the clock starts at the window start.
function startRun(options: SimulationOptions, paths: RuntimePaths, end: Date, plannedFires: number, outputSchemas: OutputSchemas): SimulationRun {
  const clock = new VirtualClock(options.start);
  return {
    options,
    paths,
    end,
    plannedFires,
    clock,
    transcript: createTranscriptWriter(join(paths.runDirectory, "transcript.jsonl"), () => clock.now()),
    createRuntime: options.createRuntime ?? createSimulationRuntime,
    outputSchemas,
    sharedParts: undefined,
    outputError: undefined,
    firesSucceeded: 0,
    failures: [],
    firesWaitingApproval: 0,
    restarts: 0,
    faultsInjected: { "429": 0, timeout: 0, kill: 0 },
  };
}

// recordEvent appends one transcript event and counts injected faults once their event is written. A failed write
// is kept on the run, so the driver still stops when the workflow catches the error.
function recordEvent(run: SimulationRun, event: TranscriptEventInput): void {
  try {
    run.transcript.append(event);
  } catch (error) {
    if (run.outputError === undefined) {
      run.outputError = error;
    }
    throw error;
  }
  if (event.type === "fault_injected") {
    countFault(run, event.data.kind);
  }
}

// countFault adds one to the count of a fault kind.
function countFault(run: SimulationRun, kind: unknown): void {
  if (kind === "429") {
    run.faultsInjected["429"] += 1;
  } else if (kind === "timeout") {
    run.faultsInjected.timeout += 1;
  } else if (kind === "kill") {
    run.faultsInjected.kill += 1;
  }
}

// simulationStartedEvent describes the run at its start.
function simulationStartedEvent(run: SimulationRun): TranscriptEventInput {
  const options = run.options;
  return {
    type: "simulation_started",
    data: {
      run_id: options.runId,
      workflow: options.workflow.name,
      workflow_version: options.workflow.version,
      window: options.windowText,
      start: options.start.toISOString(),
      end: run.end.toISOString(),
      seed: options.seed,
      time_zone: options.workflow.trigger.timeZone,
      planned_fires: run.plannedFires,
    },
  };
}

// runFire runs a fire's attempts: a killed attempt is restarted with the same fire run id, at most three attempts.
async function runFire(run: SimulationRun, fire: number, scheduledAt: Date): Promise<void> {
  const runIdOfFire = fireRunId(run.options.runId, fire, scheduledAt);
  let killedWrite: FailureFault | undefined = undefined;
  for (let attempt = 1; attempt <= maxAttemptsPerFire; attempt += 1) {
    const fireAttempt: FireAttempt = { fire, attempt, scheduledAt, fireRunId: runIdOfFire, killedWrite };
    const result = await runFireAttempt(run, fireAttempt);
    if (result.killError === undefined) {
      finishFire(run, fireAttempt, result.failure);
      return;
    }
    recordEvent(run, { type: "process_killed", data: { fire, attempt, call: result.killError.call } });
    if (attempt === maxAttemptsPerFire) {
      finishFire(run, fireAttempt, { reason: "restart_limit", message: `killed on all ${maxAttemptsPerFire} attempts` });
      return;
    }
    // The next attempt is a new process: its runtime reads the idempotency store back from disk.
    killedWrite = result.killedWrite;
    recordEvent(run, { type: "process_restarted", data: { fire, attempt: attempt + 1 } });
    run.restarts += 1;
  }
}

// runFireAttempt runs the workflow once with a fresh runtime and says whether the attempt was killed or failed.
async function runFireAttempt(run: SimulationRun, fireAttempt: FireAttempt): Promise<AttemptResult> {
  // 1. Move the clock to the fire (or start late when it is already past) and record the start.
  const lateByMilliseconds = moveClockToFire(run.clock, fireAttempt.scheduledAt);
  recordEvent(run, fireStartedEvent(fireAttempt, lateByMilliseconds));
  // 2. Give the attempt its own fault injector, then run the workflow once on a fresh wrapped runtime.
  const notes: AttemptNotes = { runningNodeId: undefined, faults: [], killedWrite: undefined, nodeFailure: undefined, approvalTimedOut: false };
  const injector = createAttemptInjector(run, fireAttempt, notes);
  let failure: FailureDetails | undefined;
  let thrown: unknown = undefined;
  try {
    const runtime = wrapRuntimeForFaults(run.createRuntime(run.paths, run.clock, sharedPartsOf(run)), injector);
    const outcome = await run.options.workflow.runOnce(buildContext(run, fireAttempt, runtime, injector, notes));
    failure = classifyResult(outcome);
  } catch (error) {
    thrown = error;
    failure = classifyFailure(error);
    keepRuntimeWriteFailure(run, error);
  }
  // 3. An output write that failed during the attempt (transcript, ledger or idempotency file) stops the whole run.
  if (run.outputError !== undefined) {
    throw run.outputError;
  }
  // 4. A killed attempt is restarted, whatever runOnce returned or threw.
  const fault = faultBehindFailure(notes, thrown) ?? killBehindFailure(fireAttempt.killedWrite, notes, thrown);
  return { killError: killErrorOf(injector, thrown), killedWrite: notes.killedWrite, failure: addAttemptNotes(run.options.workflow, failure, notes, fault) };
}

// addAttemptNotes adds the failed step, the fault behind the failure and the unanswered approval. A workflow_failed
// outcome only repeats the step and its code, so it takes the step's own message. Every text it returns is safe to write:
// the secret values are hidden, in the fault too, so Forge still finds the fault's text in the message.
function addAttemptNotes(workflow: SimulationWorkflow, failure: FailureDetails | undefined, notes: AttemptNotes, fault: FailureFault | undefined): FailureDetails | undefined {
  if (failure === undefined) {
    return undefined;
  }
  const message = safeMessageOf(workflow, failure.message);
  const safeFault = fault === undefined ? undefined : hideSecretsInFault(workflow, fault);
  const details: FailureDetails = { ...failure, message, waitedForApproval: notes.approvalTimedOut, fault: safeFault };
  if (safeFault !== undefined && failure.reason !== "unresolved" && !message.includes(safeFault.message)) {
    // A step that wrapped the injected error (cause) hides its text; Forge checks that text, so it is added in front.
    // The step's own cut message stays last, so the end of a cut text is still the end of the message.
    details.message = `${safeFault.message}; wrapped by: ${message}`;
  }
  if (notes.nodeFailure === undefined) {
    return details;
  }
  details.nodeId = notes.nodeFailure.nodeId;
  details.errorCode = notes.nodeFailure.errorCode;
  if (failure.reason === "workflow_failed") {
    details.message = safeMessageOf(workflow, notes.nodeFailure.message);
  }
  return details;
}

// safeMessageOf hides the secret values in a failure message, then cuts it. A cut secret would no longer be found, so
// hiding comes first.
function safeMessageOf(workflow: SimulationWorkflow, message: string): string {
  return cutMessage(hideSecretsIn(workflow, message));
}

// hideSecretsInFault hides the secret values in the texts of a fault that Forge looks for in the failure message.
function hideSecretsInFault(workflow: SimulationWorkflow, fault: FailureFault): FailureFault {
  const safeFault: FailureFault = { ...fault, message: hideSecretsIn(workflow, fault.message) };
  if (fault.idempotency_key !== undefined) {
    safeFault.idempotency_key = hideSecretsIn(workflow, fault.idempotency_key);
  }
  return safeFault;
}

// hideSecretsIn lets the workflow hide its secret values in a text. A project from before hideSecrets has nothing to ask.
function hideSecretsIn(workflow: SimulationWorkflow, text: string): string {
  return workflow.hideSecrets === undefined ? text : workflow.hideSecrets(text);
}

// faultBehindFailure returns the injected fault that caused the failure: the attempt threw the injected error itself (or
// gave up retrying on it, or wrapped it as a cause), and the step that got the fault is the step that failed. A timeout
// at a write with replay "unsafe" also counts when the retry stopped at that same write on purpose (D57). Every other
// failure has none.
function faultBehindFailure(notes: AttemptNotes, thrown: unknown): FailureFault | undefined {
  const errorChain = errorChainOf(thrown);
  const notedFault = notes.faults.find((noted) => errorChain.includes(noted.error) && noted.fault.node_id === notes.nodeFailure?.nodeId);
  if (notedFault !== undefined) {
    return notedFault.fault;
  }
  const unresolvedError = unresolvedStopOf(thrown);
  if (unresolvedError === undefined) {
    return undefined;
  }
  const timeoutAtWrite = notes.faults.find((noted) => noted.fault.replay === "unsafe" && noted.fault.idempotency_key === unresolvedError.key);
  return timeoutAtWrite !== undefined && timeoutAtWrite.fault.node_id === notes.nodeFailure?.nodeId ? timeoutAtWrite.fault : undefined;
}

// unresolvedStopOf returns the thrown error when it is the deliberate stop at a write that may already have happened.
// A wrapped one is not: Forge reads the step's own error, so the stop must be the error itself.
function unresolvedStopOf(thrown: unknown): IdempotencyError | undefined {
  return thrown instanceof IdempotencyError && thrown.reason === "unresolved" ? thrown : undefined;
}

// errorChainOf is the error and every error behind it: the last error of a retry that gave up, and each cause. The
// walk is cut after a few links, so a cause that points back to itself cannot loop.
function errorChainOf(error: unknown): unknown[] {
  const errorChain: unknown[] = [];
  let current: unknown = error;
  while (current instanceof Error && errorChain.length < maxErrorChainLength && !errorChain.includes(current)) {
    errorChain.push(current);
    current = current instanceof RetryExhaustedError ? current.lastError : current.cause;
  }
  return errorChain;
}

// killBehindFailure returns the kill that caused the failure: it hit a write with replay "unsafe", and the restarted fire
// stopped at that same write on purpose, so that nothing is sent twice (D41). Any other failure after a kill has none.
function killBehindFailure(killedWrite: FailureFault | undefined, notes: AttemptNotes, thrown: unknown): FailureFault | undefined {
  const unresolvedError = unresolvedStopOf(thrown);
  if (killedWrite === undefined || unresolvedError === undefined) {
    return undefined;
  }
  if (unresolvedError.key !== killedWrite.idempotency_key || killedWrite.node_id !== notes.nodeFailure?.nodeId) {
    return undefined;
  }
  return killedWrite;
}

// sharedPartsOf builds the run's shared parts on the first attempt and returns the same ones on every later attempt,
// so the recorded answers of the one fixture connector and the one fixture LLM client advance across fires (S53
// integration fixes B and D). It is called inside the attempt, so a broken connector_responses.json or
// llm_responses.json still fails each fire instead of the whole run.
function sharedPartsOf(run: SimulationRun): SharedSimulationParts {
  if (run.sharedParts === undefined) {
    run.sharedParts = createSharedSimulationParts(run.paths.fixturesDirectory, run.outputSchemas);
  }
  return run.sharedParts;
}

// keepRuntimeWriteFailure keeps a failed S27 write to a file in the run folder (ledger.jsonl, idempotency.jsonl) as the
// run's output error (R28), so a full disk aborts the run instead of failing every later fire. The error is matched by
// name, like classifyFailure (D15).
function keepRuntimeWriteFailure(run: SimulationRun, error: unknown): void {
  if (run.outputError !== undefined || !(error instanceof Error) || error.name !== "RuntimeFileError") {
    return;
  }
  const details = error as Error & { reason?: unknown; path?: unknown };
  if (details.reason !== "write_failed" || typeof details.path !== "string") {
    return;
  }
  if (!details.path.startsWith(`${run.paths.runDirectory}${sep}`)) {
    return;
  }
  run.outputError = new SimulationError("output_failed", `cannot write ${basename(details.path)}: ${messageOfFailure(error)}`, error);
}

// moveClockToFire advances the clock to the scheduled time, or returns how late the fire starts.
function moveClockToFire(clock: VirtualClock, scheduledAt: Date): number {
  const lateByMilliseconds = clock.now().getTime() - scheduledAt.getTime();
  if (lateByMilliseconds < 0) {
    clock.advanceTo(scheduledAt);
    return 0;
  }
  return lateByMilliseconds;
}

// fireStartedEvent describes the start of one attempt.
function fireStartedEvent(fireAttempt: FireAttempt, lateByMilliseconds: number): TranscriptEventInput {
  return {
    type: "fire_started",
    data: {
      fire: fireAttempt.fire,
      fire_run_id: fireAttempt.fireRunId,
      attempt: fireAttempt.attempt,
      scheduled_at: fireAttempt.scheduledAt.toISOString(),
      late_by_ms: lateByMilliseconds,
    },
  };
}

// createAttemptInjector builds the fault injector of one attempt; its events go to the transcript, and every error it
// injects is noted with the step that was running.
function createAttemptInjector(run: SimulationRun, fireAttempt: FireAttempt, notes: AttemptNotes): FaultInjector {
  return createFaultInjector({
    plan: run.options.faultPlan,
    seed: run.options.seed,
    fire: fireAttempt.fire,
    attempt: fireAttempt.attempt,
    clock: run.clock,
    record: (event: TranscriptEventInput) => recordEvent(run, event),
    onErrorInjected: (injected: InjectedError) => {
      const { connector, operation } = injected.site;
      const fault: FailureFault = { node_id: notes.runningNodeId, kind: injected.kind, connector, operation, message: injected.error.message };
      if (injected.kind === "timeout" && injected.site.unsafeWriteKey !== undefined) {
        // The write's result is unknown now, so a retry stops at it on purpose (D57).
        fault.replay = "unsafe";
        fault.idempotency_key = injected.site.unsafeWriteKey;
      }
      notes.faults.push({ error: injected.error, fault });
    },
    onKilled: (killError: SimulatedKillError, site: CallSite) => {
      if (site.unsafeWriteKey !== undefined) {
        const { connector, operation, unsafeWriteKey } = site;
        notes.killedWrite = { node_id: notes.runningNodeId, kind: "kill", connector, operation, message: killError.message, replay: "unsafe", idempotency_key: unsafeWriteKey };
      }
    },
  });
}

// buildContext is what the workflow gets for one attempt (§4.2).
function buildContext(run: SimulationRun, fireAttempt: FireAttempt, runtime: SimulationRuntime, injector: FaultInjector, notes: AttemptNotes): SimulationRunContext {
  const clock = run.clock;
  return {
    mode: "simulate",
    simulationRunId: run.options.runId,
    runId: fireAttempt.fireRunId,
    fire: fireAttempt.fire,
    attempt: fireAttempt.attempt,
    scheduledAt: fireAttempt.scheduledAt,
    clock,
    now: () => clock.now(),
    // One seed per fire, so retry jitter inside the workflow is the same on every rerun (R15).
    seed: seedFromText(`${run.options.seed}:${fireAttempt.fire}`),
    runtime,
    decideApproval: (question: ApprovalQuestion) => decideApproval(run, fireAttempt, injector, notes, question),
    reportNodeStart: (nodeId: string) => {
      notes.runningNodeId = nodeId;
    },
    reportNodeFailure: (nodeFailure: NodeFailure) => {
      notes.nodeFailure = nodeFailure;
    },
  };
}

// decideApproval answers a human node from the plan's own approvals, else "approved", and records the decision.
async function decideApproval(run: SimulationRun, fireAttempt: FireAttempt, injector: FaultInjector, notes: AttemptNotes, question: ApprovalQuestion): Promise<ApprovalDecision> {
  injector.requireAlive();
  const approvals = run.options.faultPlan.approvals;
  // Only the plan's own keys count, so names such as "constructor" are not read from the object prototype.
  const decision: ApprovalDecision = Object.hasOwn(approvals, question.nodeId) ? approvals[question.nodeId] : "approved";
  const data = { fire: fireAttempt.fire, attempt: fireAttempt.attempt, node_id: question.nodeId, decision };
  recordEvent(run, { type: "approval_decided", data });
  if (decision === "timed_out") {
    notes.approvalTimedOut = true;
  }
  return decision;
}

// classifyResult reads what runOnce returned; anything but succeeded or failed is an uncaught_error. Its message is the
// raw text, as in classifyFailure: addAttemptNotes makes it safe to write.
function classifyResult(outcome: unknown): FailureDetails | undefined {
  const status = typeof outcome === "object" && outcome !== null ? (outcome as { status?: unknown }).status : undefined;
  if (status === "succeeded") {
    return undefined;
  }
  if (status === "failed") {
    const message = (outcome as { message?: unknown }).message;
    return { reason: "workflow_failed", message: typeof message === "string" ? message : "" };
  }
  return { reason: "uncaught_error", message: 'runOnce returned neither {status: "succeeded"} nor {status: "failed"}' };
}

// classifyFailure reads what runOnce threw, by the error's name (D15), keeping "<name>: <message>".
function classifyFailure(thrown: unknown): FailureDetails {
  if (!(thrown instanceof Error)) {
    return { reason: "uncaught_error", message: `a value that is not an Error was thrown: ${describeThrownValue(thrown)}` };
  }
  const message = `${thrown.name}: ${thrown.message}`;
  if (thrown.name === "RetryExhaustedError") {
    return { reason: "retry_exhausted", message };
  }
  if (thrown.name === "IdempotencyError") {
    return { reason: "unresolved", message };
  }
  return { reason: "uncaught_error", message };
}

// describeThrownValue writes a thrown value as JSON, or its type when it has no JSON form.
function describeThrownValue(value: unknown): string {
  try {
    const text = JSON.stringify(value);
    if (text !== undefined) {
      return text;
    }
  } catch {
    // A circular object or a BigInt has no JSON form; its type is named instead.
  }
  return typeof value;
}

// cutMessage keeps at most 300 characters, never splitting a surrogate pair.
function cutMessage(message: string): string {
  return Array.from(message).slice(0, maxFailureMessageCharacters).join("");
}

// killErrorOf returns the kill that ended the attempt: the injector's, or a SimulatedKillError runOnce threw.
function killErrorOf(injector: FaultInjector, thrown: unknown): SimulatedKillError | undefined {
  if (injector.isKilled()) {
    try {
      injector.requireAlive();
    } catch (killError) {
      return killError as SimulatedKillError;
    }
  }
  if (thrown instanceof SimulatedKillError) {
    return thrown;
  }
  return undefined;
}

// finishFire records the fire's outcome: counted as succeeded, or kept as a failure.
function finishFire(run: SimulationRun, fireAttempt: FireAttempt, failure: FailureDetails | undefined): void {
  const data: Record<string, unknown> = {
    fire: fireAttempt.fire,
    fire_run_id: fireAttempt.fireRunId,
    attempt: fireAttempt.attempt,
    status: failure === undefined ? "succeeded" : "failed",
  };
  if (failure === undefined) {
    run.firesSucceeded += 1;
  } else {
    data.reason = failure.reason;
    data.message = failure.message;
    if (failure.waitedForApproval === true) {
      run.firesWaitingApproval += 1;
    }
    run.failures.push({
      fire: fireAttempt.fire,
      fire_run_id: fireAttempt.fireRunId,
      scheduled_at: fireAttempt.scheduledAt.toISOString(),
      reason: failure.reason,
      message: failure.message,
      // JSON leaves an undefined field out, so a failure without a known step has no node_id.
      node_id: failure.nodeId,
      error_code: failure.errorCode,
      fault_injected: failure.fault !== undefined,
      fault: failure.fault,
    });
  }
  recordEvent(run, { type: "fire_finished", data });
}

// readLedgerStats counts the ledger's entries, entries without a key, and keys seen more than once (sorted).
function readLedgerStats(ledgerFile: string): LedgerStats {
  const entries = readLedger(ledgerFile);
  const timesSeen = new Map<string, number>();
  let entriesWithoutKey = 0;
  for (const entry of entries) {
    const key: unknown = entry.idempotency_key;
    if (typeof key !== "string" || key === "") {
      entriesWithoutKey += 1;
      continue;
    }
    timesSeen.set(key, (timesSeen.get(key) ?? 0) + 1);
  }
  const duplicateKeys: string[] = [];
  for (const [key, count] of timesSeen) {
    if (count > 1) {
      duplicateKeys.push(key);
    }
  }
  duplicateKeys.sort();
  return { entries: entries.length, entries_without_key: entriesWithoutKey, duplicate_keys: duplicateKeys };
}

// simulationFinishedEvent describes the end; its time is the later of the clock and the window end.
function simulationFinishedEvent(run: SimulationRun, status: SimulationSummary["status"]): TranscriptEventInput {
  if (run.clock.now().getTime() < run.end.getTime()) {
    run.clock.advanceTo(run.end);
  }
  return {
    type: "simulation_finished",
    data: { status, fires_succeeded: run.firesSucceeded, fires_failed: run.failures.length },
  };
}

// buildSummary builds summary.json (§4.6).
function buildSummary(run: SimulationRun, status: SimulationSummary["status"], ledger: LedgerStats, error: string): SimulationSummary {
  const options = run.options;
  return {
    schema_version: simulationSchemaVersion,
    run_id: options.runId,
    workflow: options.workflow.name,
    workflow_version: options.workflow.version,
    status,
    window: options.windowText,
    start: options.start.toISOString(),
    end: run.end.toISOString(),
    time_zone: options.workflow.trigger.timeZone,
    seed: options.seed,
    fires: { planned: run.plannedFires, succeeded: run.firesSucceeded, failed: run.failures.length, waiting_approval: run.firesWaitingApproval },
    restarts: run.restarts,
    faults_injected: { ...run.faultsInjected },
    ledger,
    failures: run.failures,
    error,
  };
}

// writeSummary writes summary.json atomically: two-space JSON and a final "\n" to summary.json.tmp, fsync, rename.
// On failure the temp file is removed and the error is SimulationError output_failed.
function writeSummary(summaryFile: string, summary: SimulationSummary): void {
  const temporaryFile = `${summaryFile}.tmp`;
  try {
    writeAndSyncFile(temporaryFile, `${JSON.stringify(summary, null, 2)}\n`);
    renameSync(temporaryFile, summaryFile);
  } catch (cause) {
    removeWithoutThrowing(temporaryFile);
    throw new SimulationError("output_failed", `cannot write summary.json: ${messageOfFailure(cause)}`, cause);
  }
}

// writeAndSyncFile creates a new file ("wx": never over an existing one), writes it whole and fsyncs it before it is closed.
function writeAndSyncFile(path: string, content: string): void {
  const fileDescriptor = openSync(path, "wx");
  try {
    writeFileSync(fileDescriptor, content, "utf8");
    fsyncSync(fileDescriptor);
  } finally {
    closeSync(fileDescriptor);
  }
}

// removeWithoutThrowing removes a temp file after a failed write; the write error is the one the caller needs.
function removeWithoutThrowing(path: string): void {
  try {
    rmSync(path, { force: true });
  } catch {
    // The temp file stays; the write error is still reported.
  }
}

// abortSimulation tries once to write an aborted summary and returns exit code 1 with the error.
function abortSimulation(run: SimulationRun, error: unknown): SimulationResult {
  const message = messageOfFailure(error);
  const emptyLedgerStats: LedgerStats = { entries: 0, entries_without_key: 0, duplicate_keys: [] };
  const summary = buildSummary(run, "aborted", emptyLedgerStats, message);
  try {
    writeSummary(join(run.paths.runDirectory, "summary.json"), summary);
  } catch (summaryError) {
    summary.error = `${message}; ${messageOfFailure(summaryError)}`;
  }
  return { exitCode: abortedExitCode, summary, runDirectory: run.paths.runDirectory };
}
