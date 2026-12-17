// trigger_window.ts builds what a trigger hands to the workflow: when the run fired, its id, its local date and the
// time window it covers (trigger_output.schema.json). The window starts where the last good run ended, so nothing
// between two runs is missed, also when a run in between failed or was late.

import fs from "node:fs";
import { dirname, join } from "node:path";

import { formatInTimeZone, nextFireTimes, parseSchedule } from "./cron.ts";
import type { Schedule } from "./cron.ts";
import { ScheduleError } from "./errors.ts";
import { isIsoTime, runIdPattern } from "./ledger.ts";
import { readRunRecord, runRecordPath } from "./tracing.ts";
import type { RunRecord } from "./tracing.ts";

// TriggerSchedule is the part of a workflow's trigger that the window needs.
export interface TriggerSchedule {
  cron?: string;
  every?: string;
  time_zone?: string;
}

// TriggerOutput is the output of every trigger step.
export interface TriggerOutput {
  fired_at: string;
  run_id: string;
  run_date: string;
  window_start: string;
  window_end: string;
}

// TriggerOutputRequest is what buildTriggerOutput needs to know about the run.
export interface TriggerOutputRequest {
  trigger: TriggerSchedule;
  firedAt: Date;
  runId: string;
  // stateDirectory holds the saved runs; without it the window is the one of a first run.
  stateDirectory?: string;
}

// defaultTimeZone is used when the trigger names no time zone.
const defaultTimeZone = "UTC";

// millisecondsInDay is also the first window of a trigger that has no schedule.
const millisecondsInDay = 24 * 60 * 60 * 1000;

// lookBackDays are the ranges searched for the planned times before a run; most schedules need only the first.
const lookBackDays = [2, 35, 400, 3700];

// durationPattern is a length of time such as 15m or 1h30m; durationPartPattern is one number and its unit.
const durationPattern = /^(?:[0-9]+(?:\.[0-9]+)?(?:ms|s|m|h))+$/;
const durationPartPattern = /([0-9]+(?:\.[0-9]+)?)(ms|s|m|h)/g;

// millisecondsPerUnit says how long one unit of a duration is.
const millisecondsPerUnit: Record<string, number> = { ms: 1, s: 1000, m: 60_000, h: 3_600_000 };

// localDateLength is the length of the date at the start of a local time: 2026-11-28.
const localDateLength = 10;

// buildTriggerOutput returns the five fields every trigger step gives.
export function buildTriggerOutput(request: TriggerOutputRequest): TriggerOutput {
  const timeZone = request.trigger.time_zone || defaultTimeZone;
  const windowStart = lastGoodWindowEnd(request) ?? firstWindowStart(request.trigger, timeZone, request.firedAt);
  return {
    fired_at: request.firedAt.toISOString(),
    run_id: request.runId,
    run_date: formatInTimeZone(request.firedAt, timeZone).slice(0, localDateLength),
    window_start: windowStart.toISOString(),
    window_end: request.firedAt.toISOString(),
  };
}

// lastGoodWindowEnd returns where the window of the newest run that succeeded before this one ended. Run ids start
// with the time of the run, so the newest id is read first and the search stops at the first good run.
function lastGoodWindowEnd(request: TriggerOutputRequest): Date | undefined {
  if (request.stateDirectory === undefined) {
    return undefined;
  }
  const runsDirectory = dirname(dirname(runRecordPath(request.stateDirectory, request.runId)));
  for (const runId of listRunIds(runsDirectory)) {
    const windowEnd = runId === request.runId ? undefined : windowEndOfGoodRun(join(runsDirectory, runId, "run.json"));
    if (windowEnd !== undefined && windowEnd.getTime() <= request.firedAt.getTime()) {
      return windowEnd;
    }
  }
  return undefined;
}

// listRunIds returns the ids of the saved runs, newest first; a missing folder has none.
function listRunIds(runsDirectory: string): string[] {
  if (!fs.existsSync(runsDirectory)) {
    return [];
  }
  return fs.readdirSync(runsDirectory).filter((name) => runIdPattern.test(name)).sort().reverse();
}

// windowEndOfGoodRun returns when a run that succeeded fired, which is where its window ended. A run of an older
// product has no fired_at, so its start counts. A record that cannot be read is no good run.
function windowEndOfGoodRun(recordPath: string): Date | undefined {
  let record: RunRecord | undefined;
  try {
    record = readRunRecord(recordPath);
  } catch {
    return undefined;
  }
  const firedAt = record?.fired_at ?? record?.started_at;
  if (record?.status !== "succeeded" || !isIsoTime(firedAt)) {
    return undefined;
  }
  return new Date(firedAt as string);
}

// firstWindowStart is where the window starts when no run has succeeded yet: one interval back, the planned time
// before this one, or 24 hours back when the trigger has no schedule.
function firstWindowStart(trigger: TriggerSchedule, timeZone: string, firedAt: Date): Date {
  const expression = (trigger.cron || trigger.every || "").trim();
  const interval = durationMilliseconds(expression);
  if (interval !== undefined) {
    return new Date(firedAt.getTime() - interval);
  }
  return previousPlannedTime(expression, timeZone, firedAt) ?? new Date(firedAt.getTime() - millisecondsInDay);
}

// durationMilliseconds reads a length of time such as 15m or 1h30m, or returns undefined for any other text.
function durationMilliseconds(text: string): number | undefined {
  if (!durationPattern.test(text)) {
    return undefined;
  }
  let total = 0;
  for (const [, amount, unit] of text.matchAll(durationPartPattern)) {
    total += Number(amount) * millisecondsPerUnit[unit];
  }
  return total > 0 ? total : undefined;
}

// previousPlannedTime returns the planned time before the one this run belongs to, or undefined when the schedule
// cannot be read or has no earlier time.
function previousPlannedTime(expression: string, timeZone: string, firedAt: Date): Date | undefined {
  const schedule = readableSchedule(expression);
  if (schedule === undefined) {
    return undefined;
  }
  for (const days of lookBackDays) {
    const from = new Date(firedAt.getTime() - days * millisecondsInDay);
    const plannedTimes = nextFireTimes(schedule, timeZone, from, firedAt);
    // The last planned time is the one of this run, so the window starts at the one before it.
    if (plannedTimes.length > 1) {
      return plannedTimes[plannedTimes.length - 2];
    }
  }
  return undefined;
}

// readableSchedule parses a schedule, or returns undefined when there is none to parse.
function readableSchedule(expression: string): Schedule | undefined {
  try {
    return parseSchedule(expression);
  } catch (error) {
    if (error instanceof ScheduleError) {
      return undefined;
    }
    throw error;
  }
}
