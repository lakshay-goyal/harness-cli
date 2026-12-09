import { test } from "node:test";
import assert from "node:assert/strict";
import { SystemClock, VirtualClock, requireSleepMilliseconds } from "./clock.ts";

const dayInMilliseconds = 24 * 60 * 60 * 1000;

// Runs a call that either throws at once or returns a rejected promise, and returns the error it gave.
async function clockTestCaptureError(call: () => unknown): Promise<unknown> {
  try {
    await call();
  } catch (error) {
    return error;
  }
  return undefined;
}

// T03 (R03): system clock sleeps with a real timer.
test("system clock sleeps with a real timer", async () => {
  const clock = new SystemClock();
  const before = Date.now();
  const startedAt = clock.now().getTime();
  assert.ok(Math.abs(startedAt - before) < 1000);
  await clock.sleep(20);
  assert.ok(Date.now() - before >= 15, "sleep(20) must take at least 15 ms");
  await clock.sleep(0);
});

// T04 (R04): virtual clock sleep advances time without waiting.
test("virtual clock sleep advances time without waiting", async () => {
  const start = new Date("2026-03-01T00:00:00.250Z");
  const clock = new VirtualClock(start);
  const realStart = Date.now();
  await clock.sleep(7 * dayInMilliseconds);
  assert.ok(Date.now() - realStart < 100, "must not wait for real time");
  assert.equal(clock.now().getTime(), start.getTime() + 7 * dayInMilliseconds);

  clock.advanceBy(1500);
  assert.equal(clock.now().getTime(), start.getTime() + 7 * dayInMilliseconds + 1500);

  const target = new Date("2026-04-01T00:00:00Z");
  clock.advanceTo(target);
  assert.equal(clock.now().getTime(), target.getTime());
  clock.advanceTo(clock.now());
  assert.equal(clock.now().getTime(), target.getTime());

  // E04: mutating the returned Date does not change the clock.
  const returned = clock.now();
  returned.setUTCFullYear(1999);
  assert.equal(clock.now().getTime(), target.getTime());
  assert.notEqual(clock.now(), clock.now());

  // zero changes nothing and still resolves.
  await clock.sleep(0);
  clock.advanceBy(0);
  assert.equal(clock.now().getTime(), target.getTime());
});

// T05 (R05): virtual clock rejects bad dates, backwards moves and bad durations.
test("virtual clock rejects bad dates, backwards moves and bad durations", async () => {
  assert.throws(() => new VirtualClock(new Date("x")), { name: "RangeError", message: "start must be a valid date" });

  const start = new Date("2026-03-01T00:00:00Z");
  const clock = new VirtualClock(start);
  assert.throws(() => clock.advanceTo(new Date(start.getTime() - 1)), { name: "RangeError", message: "time cannot go backwards" });
  assert.throws(() => clock.advanceTo(new Date("x")), RangeError);
  assert.equal(clock.now().getTime(), start.getTime());

  const badDurations = [-1, Number.NaN, 1.5, Number.POSITIVE_INFINITY];
  for (const duration of badDurations) {
    assert.throws(() => clock.advanceBy(duration), RangeError, `advanceBy(${duration})`);
    const virtualError = await clockTestCaptureError(() => clock.sleep(duration));
    assert.ok(virtualError instanceof RangeError, `virtual sleep(${duration})`);
    const systemError = await clockTestCaptureError(() => new SystemClock().sleep(duration));
    assert.ok(systemError instanceof RangeError, `system sleep(${duration})`);
    assert.throws(() => requireSleepMilliseconds(duration), RangeError);
  }
  assert.equal(clock.now().getTime(), start.getTime());
  requireSleepMilliseconds(0);
  requireSleepMilliseconds(1000);
});

// T56 (E-E01, E-E02): a huge advance fails without moving time, and the start Date is copied.
test("virtual clock copies its start and refuses to leave the valid Date range", () => {
  const start = new Date("2026-03-01T00:00:00Z");
  const clock = new VirtualClock(start);
  start.setUTCFullYear(1999);
  assert.equal(clock.now().toISOString(), "2026-03-01T00:00:00.000Z");

  assert.throws(() => clock.advanceBy(Number.MAX_SAFE_INTEGER), RangeError);
  assert.equal(clock.now().toISOString(), "2026-03-01T00:00:00.000Z");

  const target = new Date("2026-06-01T00:00:00Z");
  clock.advanceTo(target);
  target.setUTCFullYear(1999);
  assert.equal(clock.now().toISOString(), "2026-06-01T00:00:00.000Z");
});

// F04 (R03): a wait above the timer limit is made of several timers, never one clamped to 1 ms.
test("system clock splits waits above the timer limit", async () => {
  const realSetTimeout = globalThis.setTimeout;
  const requestedDelays: number[] = [];
  globalThis.setTimeout = ((callback: () => void, delay: number) => {
    requestedDelays.push(delay);
    return realSetTimeout(callback, 0);
  }) as typeof setTimeout;
  try {
    await new SystemClock().sleep(2147483647 * 2 + 5);
  } finally {
    globalThis.setTimeout = realSetTimeout;
  }
  assert.deepEqual(requestedDelays, [2147483647, 2147483647, 5]);
});
