// Tests of fire planning and fire run ids (spec S35 R09–R11).
import { describe, test } from "node:test";
import assert from "node:assert/strict";

import { seedFromText } from "../retry.ts";
import { fireRunId, maxFires, planFireTimes } from "./run_simulation.ts";
import { SimulationError } from "./simulation_errors.ts";
import type { SimulationErrorReason } from "./simulation_errors.ts";
import type { SimulationTrigger } from "./simulation_types.ts";

const firePlanMonday = new Date("2026-11-30T00:00:00.000Z");
const firePlanWeekLater = new Date("2026-12-07T00:00:00.000Z");
const firePlanMinuteMilliseconds = 60 * 1000;

// firePlanIso lists instants as ISO text, which makes failures easy to read.
function firePlanIso(instants: Date[]): string[] {
  return instants.map((instant) => instant.toISOString());
}

// firePlanWebhook builds a webhook trigger in London time with the given events.
function firePlanWebhook(events: string[]): SimulationTrigger {
  return { type: "webhook", events, timeZone: "Europe/London" };
}

// firePlanExpectRefusal checks that planning throws SimulationError with the reason and exit code 2.
function firePlanExpectRefusal(action: () => unknown, reason: SimulationErrorReason): void {
  assert.throws(action, (error: unknown) => {
    assert.ok(error instanceof SimulationError, `expected SimulationError, got ${String(error)}`);
    assert.equal(error.reason, reason);
    assert.equal(error.exitCode, 2);
    return true;
  });
}

// firePlanMinuteEvents lists count event instants one minute apart, starting one minute after the start.
function firePlanMinuteEvents(start: Date, count: number): string[] {
  const events: string[] = [];
  for (let index = 1; index <= count; index += 1) {
    events.push(new Date(start.getTime() + index * firePlanMinuteMilliseconds).toISOString());
  }
  return events;
}

// T19 · R09 · E29: weekday 09:00 London in the week from Monday 2026-11-30; the window is (start, end].
test("planFireTimes lists weekday nine o'clock fires in a London week", () => {
  const weekdays: SimulationTrigger = { type: "schedule", schedule: "0 9 * * 1-5", timeZone: "Europe/London" };
  const polling: SimulationTrigger = { type: "poll", schedule: "0 9 * * 1-5", timeZone: "Europe/London" };

  const weekFires = planFireTimes(weekdays, firePlanMonday, firePlanWeekLater);
  const pollFires = planFireTimes(polling, firePlanMonday, firePlanWeekLater);
  const boundaryFires = planFireTimes(weekdays, new Date("2026-11-30T09:00:00.000Z"), new Date("2026-12-04T09:00:00.000Z"));

  const expectedWeek = [
    "2026-11-30T09:00:00.000Z",
    "2026-12-01T09:00:00.000Z",
    "2026-12-02T09:00:00.000Z",
    "2026-12-03T09:00:00.000Z",
    "2026-12-04T09:00:00.000Z",
  ];
  assert.deepEqual(firePlanIso(weekFires), expectedWeek);
  assert.deepEqual(firePlanIso(pollFires), expectedWeek);
  assert.deepEqual(firePlanIso(boundaryFires), expectedWeek.slice(1));
});

// T20 · R09 · E14: webhook and manual events are kept only inside (start, end], ascending.
test("webhook events are filtered to the window and sorted", () => {
  const events = [
    "2026-12-03T10:00:00Z",
    "2026-11-29T10:00:00Z",
    "2026-12-01T08:00:00Z",
    "2026-12-08T00:00:00Z",
    "2026-11-30T00:00:00Z",
    "2026-12-07T00:00:00Z",
  ];
  const manual: SimulationTrigger = { type: "manual", events, timeZone: "Europe/London" };

  const webhookFires = planFireTimes(firePlanWebhook(events), firePlanMonday, firePlanWeekLater);
  const manualFires = planFireTimes(manual, firePlanMonday, firePlanWeekLater);
  const outsideOnly = planFireTimes(firePlanWebhook(["2026-11-01T10:00:00Z"]), firePlanMonday, firePlanWeekLater);

  const expected = ["2026-12-01T08:00:00.000Z", "2026-12-03T10:00:00.000Z", "2026-12-07T00:00:00.000Z"];
  assert.deepEqual(firePlanIso(webhookFires), expected);
  assert.deepEqual(firePlanIso(manualFires), expected);
  assert.deepEqual(outsideOnly, []);
});

// T21 · R10 · E12, E13, E15, E16: bad schedules and zones, no events, and too many fires are refused; no fire in the window is [].
describe("planFireTimes refuses bad schedules empty events and too many fires", () => {
  test("webhook with no events is no_fire_times", () => {
    firePlanExpectRefusal(() => planFireTimes(firePlanWebhook([]), firePlanMonday, firePlanWeekLater), "no_fire_times");
  });

  test("every minute for 7 days is too_many_fires", () => {
    const everyMinute: SimulationTrigger = { type: "schedule", schedule: "every 1 minutes", timeZone: "Europe/London" };

    firePlanExpectRefusal(() => planFireTimes(everyMinute, firePlanMonday, firePlanWeekLater), "too_many_fires");
  });

  test("an invalid schedule is invalid_workflow with the S26 message", () => {
    const badSchedule: SimulationTrigger = { type: "schedule", schedule: "61 * * * *", timeZone: "Europe/London" };

    assert.throws(
      () => planFireTimes(badSchedule, firePlanMonday, firePlanWeekLater),
      (error: unknown) => {
        assert.ok(error instanceof SimulationError);
        assert.equal(error.reason, "invalid_workflow");
        assert.ok(error.message.includes('invalid schedule "61 * * * *"'), error.message);
        return true;
      },
    );
  });

  test("an unknown time zone is invalid_workflow", () => {
    const badZone: SimulationTrigger = { type: "schedule", schedule: "0 9 * * 1-5", timeZone: "Mars/Base" };

    firePlanExpectRefusal(() => planFireTimes(badZone, firePlanMonday, firePlanWeekLater), "invalid_workflow");
  });

  test("a weekly schedule with no Monday in a 24 h window plans no fire", () => {
    const weekly: SimulationTrigger = { type: "schedule", schedule: "0 9 * * 1", timeZone: "Europe/London" };

    const fires = planFireTimes(weekly, new Date("2026-12-01T00:00:00.000Z"), new Date("2026-12-02T00:00:00.000Z"));

    assert.deepEqual(fires, []);
  });
});

// T22 · R11: fire run ids are run-<scheduled UTC>-<first 6 hex of seedFromText("<run id>:<n>")>, stable per fire.
test("fire run ids follow the run id pattern and are stable", () => {
  const simulationRunId = "run-20261130T000000-a1b2c3";
  const scheduledAt = new Date("2026-11-30T09:00:00.000Z");
  const expectedHex = seedFromText(`${simulationRunId}:1`).toString(16).padStart(8, "0").slice(0, 6);

  const first = fireRunId(simulationRunId, 1, scheduledAt);
  const again = fireRunId(simulationRunId, 1, scheduledAt);
  const secondFire = fireRunId(simulationRunId, 2, scheduledAt);

  assert.equal(first, `run-20261130T090000-${expectedHex}`);
  assert.match(first, /^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$/);
  assert.equal(again, first);
  assert.notEqual(secondFire, first);
  assert.match(secondFire, /^run-20261130T090000-[0-9a-f]{6}$/);
});

// T55 · R09, R10 · E30: webhook events must be RFC 3339 instants in a valid zone; duplicate instants stay two fires.
describe("webhook events must be valid instants and duplicates stay separate fires", () => {
  const badEventCases: Array<{ name: string; events: string[] }> = [
    { name: "a word", events: ["yesterday"] },
    { name: "a date without time", events: ["2026-12-01"] },
    { name: "a time without zone", events: ["2026-12-01T08:00:00"] },
  ];
  for (const testCase of badEventCases) {
    test(`an event that is ${testCase.name} is invalid_workflow`, () => {
      firePlanExpectRefusal(() => planFireTimes(firePlanWebhook(testCase.events), firePlanMonday, firePlanWeekLater), "invalid_workflow");
    });
  }

  test("a webhook trigger with an unknown zone is invalid_workflow", () => {
    const badZone: SimulationTrigger = { type: "webhook", events: ["2026-12-01T08:00:00Z"], timeZone: "Mars/Base" };

    firePlanExpectRefusal(() => planFireTimes(badZone, firePlanMonday, firePlanWeekLater), "invalid_workflow");
  });

  test("two equal events give two fires", () => {
    const events = ["2026-12-01T08:00:00Z", "2026-12-01T08:00:00Z"];

    const fires = planFireTimes(firePlanWebhook(events), firePlanMonday, firePlanWeekLater);

    assert.deepEqual(firePlanIso(fires), ["2026-12-01T08:00:00.000Z", "2026-12-01T08:00:00.000Z"]);
  });
});

// T56 · R10 · E31: exactly 10 000 fires are accepted, 10 001 are refused.
test("planFireTimes accepts exactly ten thousand fires and refuses one more", () => {
  const tenThousand = firePlanMinuteEvents(firePlanMonday, 10000);
  const tenThousandAndOne = firePlanMinuteEvents(firePlanMonday, 10001);

  const fires = planFireTimes(firePlanWebhook(tenThousand), firePlanMonday, firePlanWeekLater);

  assert.equal(maxFires, 10000);
  assert.equal(fires.length, 10000);
  firePlanExpectRefusal(() => planFireTimes(firePlanWebhook(tenThousandAndOne), firePlanMonday, firePlanWeekLater), "too_many_fires");
});
