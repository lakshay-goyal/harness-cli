import { describe, test } from "node:test";
import assert from "node:assert/strict";
import { VirtualClock } from "./clock.ts";
import type { Clock } from "./clock.ts";
import { ConnectorError, MalformedResponseError, RetryExhaustedError, RetryPolicyError, TimeoutError } from "./errors.ts";
import {
  backoffDelayMilliseconds,
  createSeededRandom,
  defaultRetryPolicy,
  isRetryableError,
  parseRetryAfterSeconds,
  seedFromText,
  validateRetryPolicy,
  withRetry,
} from "./retry.ts";
import type { RetryPolicy, RetryRecord } from "./retry.ts";

// A policy with small fixed delays so tests are easy to read.
function retryTestPolicy(overrides: Partial<RetryPolicy>): RetryPolicy {
  return { ...defaultRetryPolicy, retryOn: ["429", "5xx", "timeout"], backoff: "fixed", baseDelayMilliseconds: 500, maxDelayMilliseconds: 60000, ...overrides };
}

function retryTestConnectorError(status: number, retryAfterSeconds?: number): ConnectorError {
  if (retryAfterSeconds === undefined) {
    return new ConnectorError({ connector: "anthropic", operation: "messages.create", status });
  }
  return new ConnectorError({ connector: "anthropic", operation: "messages.create", status, retryAfterSeconds });
}

// A clock that records every sleep and moves a virtual clock.
class RetryTestRecordingClock implements Clock {
  readonly virtual: VirtualClock;
  readonly sleeps: number[];
  constructor(start: Date) {
    this.virtual = new VirtualClock(start);
    this.sleeps = [];
  }
  now(): Date {
    return this.virtual.now();
  }
  async sleep(milliseconds: number): Promise<void> {
    this.sleeps.push(milliseconds);
    await this.virtual.sleep(milliseconds);
  }
}

function retryTestClock(): RetryTestRecordingClock {
  return new RetryTestRecordingClock(new Date("2026-11-28T12:00:00Z"));
}

// Builds an operation that throws the given errors in order, then returns "ok".
function retryTestOperation(failures: unknown[]): { call: (attempt: number) => Promise<string>; attempts: number[] } {
  const attempts: number[] = [];
  const call = async (attempt: number): Promise<string> => {
    attempts.push(attempt);
    if (attempts.length <= failures.length) {
      throw failures[attempts.length - 1];
    }
    return "ok";
  };
  return { call, attempts };
}

// T18 (R17): withRetry returns the first success and passes attempt numbers.
test("withRetry returns the first success and passes attempt numbers", async () => {
  const clock = retryTestClock();
  const operation = retryTestOperation([retryTestConnectorError(503), retryTestConnectorError(503)]);
  const records: RetryRecord[] = [];
  const result = await withRetry(operation.call, retryTestPolicy({ maxRetries: 3 }), clock, (record) => records.push(record));
  assert.equal(result, "ok");
  assert.deepEqual(operation.attempts, [1, 2, 3]);
  assert.deepEqual(clock.sleeps, [500, 500]);
  assert.equal(records.length, 2);
  assert.equal(records[0]!.attempt, 1);
  assert.equal(records[0]!.delayMilliseconds, 500);
  assert.equal(records[1]!.attempt, 2);

  const immediate = retryTestOperation([]);
  assert.equal(await withRetry(immediate.call, retryTestPolicy({}), retryTestClock()), "ok");
  assert.deepEqual(immediate.attempts, [1]);
});

// T19 (R18): withRetry retries 429 5xx and timeouts only when listed.
describe("withRetry retries 429 5xx and timeouts only when listed", () => {
  const timeoutError = new TimeoutError({ connector: "anthropic", operation: "messages.create" });
  const table: Array<[string, unknown, string[], boolean]> = [
    ["429 with 429", retryTestConnectorError(429), ["429"], true],
    ["429 without 429", retryTestConnectorError(429), ["5xx"], false],
    ["500 with 5xx", retryTestConnectorError(500), ["5xx"], true],
    ["503 with 5xx", retryTestConnectorError(503), ["5xx"], true],
    ["599 with 5xx", retryTestConnectorError(599), ["5xx"], true],
    ["503 with exact 503", retryTestConnectorError(503), ["503"], true],
    ["503 with exact 500", retryTestConnectorError(503), ["500"], false],
    ["503 with empty list", retryTestConnectorError(503), [], false],
    ["600 with 5xx", retryTestConnectorError(600), ["5xx"], false],
    ["499 with 5xx", retryTestConnectorError(499), ["5xx", "429"], false],
    ["timeout with timeout", timeoutError, ["timeout"], true],
    ["timeout without timeout", timeoutError, ["429", "5xx"], false],
  ];
  for (const [title, error, retryOn, expectRetried] of table) {
    test(title, async () => {
      assert.equal(isRetryableError(error, retryOn), expectRetried);
      const operation = retryTestOperation([error]);
      const clock = retryTestClock();
      const policy = retryTestPolicy({ retryOn, maxRetries: 2 });
      if (expectRetried) {
        assert.equal(await withRetry(operation.call, policy, clock), "ok");
        assert.equal(operation.attempts.length, 2);
        return;
      }
      await assert.rejects(() => withRetry(operation.call, policy, clock), (thrown: unknown) => thrown === error);
      assert.equal(operation.attempts.length, 1);
      assert.equal(clock.sleeps.length, 0);
    });
  }
});

// T20 (R19): withRetry rethrows non-retryable errors at once.
test("withRetry rethrows non-retryable errors at once", async () => {
  const malformed = new MalformedResponseError({ connector: "anthropic", operation: "messages.create", reason: "bad" });
  const failures: unknown[] = [
    retryTestConnectorError(400),
    retryTestConnectorError(401),
    retryTestConnectorError(404),
    retryTestConnectorError(408),
    retryTestConnectorError(422),
    malformed,
    new Error("plain"),
    "a string",
    undefined,
    42,
  ];
  for (const failure of failures) {
    const clock = retryTestClock();
    const operation = retryTestOperation([failure]);
    await assert.rejects(() => withRetry(operation.call, retryTestPolicy({ maxRetries: 3 }), clock), (thrown: unknown) => thrown === failure);
    assert.equal(operation.attempts.length, 1);
    assert.equal(clock.sleeps.length, 0);
  }
});

// T21 (R20): withRetry honours Retry-After as a lower bound.
test("withRetry honours Retry-After as a lower bound", async () => {
  const clock = retryTestClock();
  const operation = retryTestOperation([retryTestConnectorError(429, 120)]);
  await withRetry(operation.call, retryTestPolicy({ respectRetryAfter: true }), clock);
  assert.deepEqual(clock.sleeps, [120000]);

  const ignoredClock = retryTestClock();
  const ignoredOperation = retryTestOperation([retryTestConnectorError(429, 120)]);
  await withRetry(ignoredOperation.call, retryTestPolicy({ respectRetryAfter: false }), ignoredClock);
  assert.deepEqual(ignoredClock.sleeps, [500]);

  // Retry-After 0 waits the backoff; a smaller header than the backoff does not shorten it.
  const zeroClock = retryTestClock();
  await withRetry(retryTestOperation([retryTestConnectorError(429, 0)]).call, retryTestPolicy({}), zeroClock);
  assert.deepEqual(zeroClock.sleeps, [500]);

  // A 503 with Retry-After is honoured too.
  const serverClock = retryTestClock();
  await withRetry(retryTestOperation([retryTestConnectorError(503, 9)]).call, retryTestPolicy({}), serverClock);
  assert.deepEqual(serverClock.sleeps, [9000]);
});

// T22 (R20): withRetry gives up when Retry-After is above the cap.
test("withRetry gives up when Retry-After is above the cap", async () => {
  const clock = retryTestClock();
  const operation = retryTestOperation([retryTestConnectorError(429, 3600)]);
  await assert.rejects(
    () => withRetry(operation.call, retryTestPolicy({ maxRetryAfterSeconds: 300 }), clock),
    (thrown: unknown) => {
      assert.ok(thrown instanceof RetryExhaustedError);
      assert.equal(thrown.reason, "retry_after_too_long");
      assert.equal(thrown.attempts, 1);
      return true;
    },
  );
  assert.equal(clock.sleeps.length, 0);

  // A cap of 0 is valid and stops at once for any positive header.
  const zeroCapOperation = retryTestOperation([retryTestConnectorError(429, 1)]);
  await assert.rejects(
    () => withRetry(zeroCapOperation.call, retryTestPolicy({ maxRetryAfterSeconds: 0 }), retryTestClock()),
    (thrown: unknown) => thrown instanceof RetryExhaustedError && thrown.reason === "retry_after_too_long",
  );
});

// T23 (R21): withRetry throws RetryExhaustedError after the last attempt.
test("withRetry throws RetryExhaustedError after the last attempt", async () => {
  const errors = [503, 503, 503, 502].map((status) => retryTestConnectorError(status));
  const operation = retryTestOperation(errors);
  const clock = retryTestClock();
  await assert.rejects(
    () => withRetry(operation.call, retryTestPolicy({ maxRetries: 3 }), clock),
    (thrown: unknown) => {
      assert.ok(thrown instanceof RetryExhaustedError);
      assert.equal(thrown.reason, "attempts_exhausted");
      assert.equal(thrown.attempts, 4);
      assert.equal(thrown.lastError, errors[3]);
      assert.equal(thrown.cause, errors[3]);
      return true;
    },
  );
  assert.equal(operation.attempts.length, 4);
  assert.equal(clock.sleeps.length, 3);

  // E20: maxRetries 0 makes one call and does not sleep.
  const zeroClock = retryTestClock();
  const alwaysFailing = retryTestOperation([retryTestConnectorError(500), retryTestConnectorError(500)]);
  await assert.rejects(
    () => withRetry(alwaysFailing.call, retryTestPolicy({ maxRetries: 0 }), zeroClock),
    (thrown: unknown) => thrown instanceof RetryExhaustedError && thrown.attempts === 1 && thrown.reason === "attempts_exhausted",
  );
  assert.equal(zeroClock.sleeps.length, 0);
});

// T24 (R18, R22): backoff delays follow the policy and the same seed gives the same delays.
test("backoff delays follow the policy and the same seed gives the same delays", async () => {
  const half = (): number => 0.5;
  const exponential = retryTestPolicy({ backoff: "exponential", baseDelayMilliseconds: 1000, maxDelayMilliseconds: 60000 });
  assert.equal(backoffDelayMilliseconds(1, exponential, half), 500);
  assert.equal(backoffDelayMilliseconds(2, exponential, half), 1000);
  assert.equal(backoffDelayMilliseconds(3, exponential, half), 2000);
  assert.equal(backoffDelayMilliseconds(7, exponential, half), 30000);
  assert.equal(backoffDelayMilliseconds(30, exponential, half), 30000, "capped for huge retry numbers");
  const nearOne = (): number => 0.999999;
  assert.equal(backoffDelayMilliseconds(1, exponential, nearOne), 999);

  const fixed = retryTestPolicy({ backoff: "fixed", baseDelayMilliseconds: 1000 });
  const none = retryTestPolicy({ backoff: "none" });
  for (const retryNumber of [1, 2, 3, 7]) {
    assert.equal(backoffDelayMilliseconds(retryNumber, fixed, half), 1000);
    assert.equal(backoffDelayMilliseconds(retryNumber, none, half), 0);
  }

  async function delaysForSeed(seed: number): Promise<number[]> {
    const clock = retryTestClock();
    const failures = [1, 2, 3, 4, 5].map(() => retryTestConnectorError(500));
    const operation = retryTestOperation(failures);
    const policy = retryTestPolicy({ backoff: "exponential", baseDelayMilliseconds: 1000, maxRetries: 5, seed });
    await withRetry(operation.call, policy, clock);
    return clock.sleeps;
  }
  const originalRandom = Math.random;
  Math.random = (): number => {
    throw new Error("Math.random must not be used");
  };
  try {
    const first = await delaysForSeed(42);
    const second = await delaysForSeed(42);
    const other = await delaysForSeed(43);
    assert.deepEqual(first, second);
    assert.notDeepEqual(first, other);
    for (let index = 0; index < first.length; index = index + 1) {
      const cap = Math.min(60000, 1000 * 2 ** index);
      assert.ok(first[index]! >= 0 && first[index]! < cap, `delay ${index} within [0, ${cap})`);
    }
  } finally {
    Math.random = originalRandom;
  }
});

// T25 (R22): seeded random and seedFromText are stable.
test("seeded random and seedFromText are stable", () => {
  const random = createSeededRandom(1);
  assert.equal(random(), 0.6270739405881613);
  assert.equal(random(), 0.002735721180215478);
  assert.equal(random(), 0.5274470399599522);

  const stream = createSeededRandom(99);
  for (let count = 0; count < 1000; count = count + 1) {
    const value = stream();
    assert.ok(value >= 0 && value < 1);
  }
  // Independent streams with the same seed give the same values.
  const left = createSeededRandom(7);
  const right = createSeededRandom(7);
  assert.equal(left(), right());
  assert.equal(left(), right());

  assert.equal(seedFromText(""), 2166136261);
  assert.equal(seedFromText("a"), 3826002220);
  assert.equal(seedFromText("run-1:publish"), 1170019465);
});

// T26 (R23): invalid retry policies are refused before any call.
describe("invalid retry policies are refused before any call", () => {
  const invalid: Array<[string, Partial<RetryPolicy>, string]> = [
    ["retryOn 4xx", { retryOn: ["4xx"] }, "retryOn"],
    ["retryOn 401", { retryOn: ["401"] }, "retryOn"],
    ["retryOn network", { retryOn: ["network"] }, "retryOn"],
    ["retryOn 600", { retryOn: ["600"] }, "retryOn"],
    ["retryOn 50", { retryOn: ["50"] }, "retryOn"],
    ["maxRetries -1", { maxRetries: -1 }, "maxRetries"],
    ["maxRetries 11", { maxRetries: 11 }, "maxRetries"],
    ["maxRetries 1.5", { maxRetries: 1.5 }, "maxRetries"],
    ["maxRetries NaN", { maxRetries: Number.NaN }, "maxRetries"],
    ["backoff linear", { backoff: "linear" as unknown as RetryPolicy["backoff"] }, "backoff"],
    ["seed 0.5", { seed: 0.5 }, "seed"],
    ["seed NaN", { seed: Number.NaN }, "seed"],
    ["seed Infinity", { seed: Number.POSITIVE_INFINITY }, "seed"],
    ["base 0 with fixed", { backoff: "fixed", baseDelayMilliseconds: 0 }, "baseDelayMilliseconds"],
    ["base 1.5 with exponential", { backoff: "exponential", baseDelayMilliseconds: 1.5 }, "baseDelayMilliseconds"],
    ["max below base", { baseDelayMilliseconds: 1000, maxDelayMilliseconds: 999 }, "maxDelayMilliseconds"],
    ["negative retry-after cap", { maxRetryAfterSeconds: -1 }, "maxRetryAfterSeconds"],
  ];
  for (const [title, overrides, field] of invalid) {
    test(title, async () => {
      const policy = retryTestPolicy(overrides);
      assert.throws(
        () => validateRetryPolicy(policy),
        (error: unknown) => error instanceof RetryPolicyError && error.field === field,
      );
      const operation = retryTestOperation([]);
      await assert.rejects(
        () => withRetry(operation.call, policy, retryTestClock()),
        (error: unknown) => error instanceof RetryPolicyError && error.field === field,
      );
      assert.equal(operation.attempts.length, 0, "the operation is never called");
    });
  }

  test("boundary values are valid", () => {
    assert.doesNotThrow(() => validateRetryPolicy(retryTestPolicy({ maxRetries: 0 })));
    assert.doesNotThrow(() => validateRetryPolicy(retryTestPolicy({ maxRetries: 10 })));
    assert.doesNotThrow(() => validateRetryPolicy(retryTestPolicy({ backoff: "none", baseDelayMilliseconds: 0, maxDelayMilliseconds: 0 })));
    assert.doesNotThrow(() => validateRetryPolicy(retryTestPolicy({ retryOn: [] })));
    assert.doesNotThrow(() => validateRetryPolicy(retryTestPolicy({ retryOn: ["500", "599", "429", "5xx", "timeout"] })));
    assert.doesNotThrow(() => validateRetryPolicy(retryTestPolicy({ maxRetryAfterSeconds: 0 })));
    assert.doesNotThrow(() => validateRetryPolicy(retryTestPolicy({ baseDelayMilliseconds: 1000, maxDelayMilliseconds: 1000 })));
  });
});

// T27 (R24): parseRetryAfterSeconds reads seconds and HTTP dates.
test("parseRetryAfterSeconds reads seconds and HTTP dates", () => {
  const now = new Date("2026-11-28T12:00:00Z");
  assert.equal(parseRetryAfterSeconds("120", now), 120);
  assert.equal(parseRetryAfterSeconds("0", now), 0);
  assert.equal(parseRetryAfterSeconds("  7 ", now), 7);
  assert.equal(parseRetryAfterSeconds("00120", now), 120);
  assert.equal(parseRetryAfterSeconds("Sat, 28 Nov 2026 12:00:30 GMT", now), 30);
  assert.equal(parseRetryAfterSeconds("Sat, 28 Nov 2026 12:00:30 GMT", new Date("2026-11-28T12:00:00.500Z")), 30, "rounded up");
  assert.equal(parseRetryAfterSeconds("Sat, 28 Nov 2026 11:59:00 GMT", now), 0);
  for (const unusable of ["soon", "-1", "1.5", "", "   ", null, undefined, "Saturday, 28-Nov-26 12:00:30 GMT", "Sat Nov 28 12:00:30 2026", "Sat, 28 Nov 2026 12:00:30 PST", "1e3", "+5"]) {
    assert.equal(parseRetryAfterSeconds(unusable, now), undefined, String(unusable));
  }
});

// T28 (R17): withRetry waits on the given clock only.
test("withRetry waits on the given clock only", async () => {
  const start = new Date("2026-11-28T12:00:00Z");
  const clock = new RetryTestRecordingClock(start);
  const operation = retryTestOperation([retryTestConnectorError(500), retryTestConnectorError(429, 300), retryTestConnectorError(500)]);
  const realStart = Date.now();
  await withRetry(operation.call, retryTestPolicy({ maxRetries: 3, baseDelayMilliseconds: 1000 }), clock);
  assert.ok(Date.now() - realStart < 100, "no real waiting");
  const total = clock.sleeps.reduce((sum, delay) => sum + delay, 0);
  assert.deepEqual(clock.sleeps, [1000, 300000, 1000]);
  assert.equal(clock.now().getTime(), start.getTime() + total);
});

// T29 (R18): defaultRetryPolicy matches the spec retry example.
test("defaultRetryPolicy matches the spec retry example", () => {
  assert.deepEqual(defaultRetryPolicy, {
    retryOn: ["429", "5xx", "timeout"],
    maxRetries: 3,
    backoff: "exponential",
    respectRetryAfter: true,
    baseDelayMilliseconds: 1000,
    maxDelayMilliseconds: 60000,
    maxRetryAfterSeconds: 300,
    seed: 1,
  });
  assert.doesNotThrow(() => validateRetryPolicy(defaultRetryPolicy));
});

// T50 (E-F05, E-F03; R20): Retry-After values that are fractional, NaN or negative never break the clock.
test("withRetry only gives the clock whole non-negative milliseconds", async () => {
  const strictClock = new RetryTestRecordingClock(new Date("2026-11-28T12:00:00Z"));
  const operation = retryTestOperation([retryTestConnectorError(429, 1.0005)]);
  await withRetry(operation.call, retryTestPolicy({}), strictClock);
  assert.equal(strictClock.sleeps.length, 1);
  assert.ok(Number.isInteger(strictClock.sleeps[0]), "sleep gets an integer");
  assert.ok(strictClock.sleeps[0]! >= 1000, "at least the header");

  for (const badSeconds of [Number.NaN, -5]) {
    const clock = new RetryTestRecordingClock(new Date("2026-11-28T12:00:00Z"));
    await withRetry(retryTestOperation([retryTestConnectorError(429, badSeconds)]).call, retryTestPolicy({}), clock);
    assert.deepEqual(clock.sleeps, [500], `retryAfterSeconds ${badSeconds} is ignored`);
  }
});

// T51 (E-F04, E-F07; R17, R19): synchronous throws and failing callbacks.
test("withRetry treats a synchronous throw like a failed call and passes callback errors through", async () => {
  let calls = 0;
  const throwsOnce = (attempt: number): Promise<string> => {
    calls = calls + 1;
    if (attempt === 1) {
      throw retryTestConnectorError(503);
    }
    return Promise.resolve("ok");
  };
  assert.equal(await withRetry(throwsOnce, retryTestPolicy({}), retryTestClock()), "ok");
  assert.equal(calls, 2);

  const plain = new Error("sync plain");
  const throwsPlain = (): Promise<string> => {
    throw plain;
  };
  await assert.rejects(() => withRetry(throwsPlain, retryTestPolicy({}), retryTestClock()), (thrown: unknown) => thrown === plain);

  const callbackError = new Error("callback failed");
  const operation = retryTestOperation([retryTestConnectorError(503)]);
  await assert.rejects(
    () =>
      withRetry(operation.call, retryTestPolicy({}), retryTestClock(), () => {
        throw callbackError;
      }),
    (thrown: unknown) => thrown === callbackError,
  );
});

// T52 (E-H08; R22): two runs of withRetry with one policy object give the same delays and leave the policy alone.
test("withRetry leaves the policy unchanged and repeats itself", async () => {
  const policy = retryTestPolicy({ backoff: "exponential", maxRetries: 3, seed: 5 });
  const before = JSON.stringify(policy);
  const firstClock = retryTestClock();
  const secondClock = retryTestClock();
  await withRetry(retryTestOperation([retryTestConnectorError(500), retryTestConnectorError(500)]).call, policy, firstClock);
  await withRetry(retryTestOperation([retryTestConnectorError(500), retryTestConnectorError(500)]).call, policy, secondClock);
  assert.deepEqual(firstClock.sleeps, secondClock.sleeps);
  assert.equal(JSON.stringify(policy), before);
});
