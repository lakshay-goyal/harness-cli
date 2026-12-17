// Tests of the seeded fault injector (spec S35 §4.4, R08, R16–R20).
import { test } from "node:test";
import assert from "node:assert/strict";

import { VirtualClock } from "../clock.ts";
import { ConnectorError, TimeoutError } from "../errors.ts";
import { createSeededRandom, seedFromText } from "../retry.ts";
import { createFaultInjector, drawFault } from "./fault_injector.ts";
import type { CallSite, FaultInjector } from "./fault_injector.ts";
import type { FaultPlan, FaultRule } from "./fault_plan.ts";
import { SimulatedKillError } from "./simulation_errors.ts";
import type { TranscriptEventInput } from "./transcript.ts";

const injectorStartTime = "2026-11-30T09:00:00.000Z";
const injectorWriteSite: CallSite = { connector: "x", operation: "posts.create" };
const injectorReadSite: CallSite = { connector: "sheets", operation: "rows.read" };

// injectorPlan builds an in-memory plan with the given rules and no approvals.
function injectorPlan(rules: FaultRule[]): FaultPlan {
  return { faults: rules, approvals: {} };
}

// InjectorUnderTest is an injector with the clock and the transcript events it recorded.
interface InjectorUnderTest {
  injector: FaultInjector;
  clock: VirtualClock;
  events: TranscriptEventInput[];
}

// injectorBuild makes an injector for one fire attempt that records its events in a list.
function injectorBuild(rules: FaultRule[], fire: number, attempt: number): InjectorUnderTest {
  const clock = new VirtualClock(new Date(injectorStartTime));
  const events: TranscriptEventInput[] = [];
  const injector = createFaultInjector({
    plan: injectorPlan(rules),
    seed: 42,
    fire,
    attempt,
    clock,
    record: (event: TranscriptEventInput) => {
      events.push(event);
    },
  });
  return { injector, clock, events };
}

// injectorDrawsOverCalls lists, for calls 1…count, the index of the rule drawFault picked (-1 for none).
function injectorDrawsOverCalls(plan: FaultPlan, seed: number, count: number): number[] {
  const picked: number[] = [];
  for (let call = 1; call <= count; call += 1) {
    const rule = drawFault(plan, seed, 1, 1, call, injectorWriteSite);
    picked.push(rule === undefined ? -1 : plan.faults.indexOf(rule));
  }
  return picked;
}

// injectorIsKillError checks that a thrown value is the SimulatedKillError of the given call.
function injectorIsKillError(fire: number, attempt: number, call: number): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof SimulatedKillError, `expected SimulatedKillError, got ${String(error)}`);
    assert.equal(error.name, "SimulatedKillError");
    assert.equal(error.fire, fire);
    assert.equal(error.attempt, attempt);
    assert.equal(error.call, call);
    assert.equal(error.message, `simulated process kill at fire ${fire}, attempt ${attempt}, call ${call}`);
    return true;
  };
}

// T10 · R08 · draws are pure: seed, fire, attempt, call and the 0-based rule index decide them; E17 probability 1.
test("drawFault is a pure function of seed fire attempt call and rule", () => {
  const plan = injectorPlan([{ kind: "429", probability: 0.2 }]);
  const alwaysPlan = injectorPlan([{ kind: "timeout", probability: 1 }]);

  const firstDraws = injectorDrawsOverCalls(plan, 42, 1000);
  const secondDraws = injectorDrawsOverCalls(plan, 42, 1000);
  const otherSeedDraws = injectorDrawsOverCalls(plan, 7, 1000);
  const alwaysDraws = injectorDrawsOverCalls(alwaysPlan, 42, 1000);

  assert.deepEqual(firstDraws, secondDraws);
  assert.notDeepEqual(firstDraws, otherSeedDraws);
  const hits = firstDraws.filter((picked) => picked === 0).length;
  assert.ok(hits >= 150 && hits <= 250, `probability 0.2 hit ${hits} of 1000 calls`);
  for (let call = 1; call <= 1000; call += 1) {
    const draw = createSeededRandom(seedFromText(`42:1:1:${call}:0`))();
    assert.equal(firstDraws[call - 1] === 0, draw < 0.2, `call ${call}: draw ${draw}`);
  }
  assert.equal(alwaysDraws.filter((picked) => picked === 0).length, 1000);
});

// T11 · R08 · E16, E35: exact rules only hit their call on attempt 1, the first match wins, filters must match.
test("exact rules hit only their call on the first attempt and the first match wins", () => {
  const exactRule: FaultRule = { kind: "429", fire: 2, call: 1 };
  const laterTimeoutRule: FaultRule = { kind: "timeout", fire: 2, call: 1 };
  const exactPlan = injectorPlan([exactRule, laterTimeoutRule]);
  const probabilityRule: FaultRule = { kind: "429", probability: 1 };
  const killRule: FaultRule = { kind: "kill", fire: 1, call: 1 };
  const orderPlan = injectorPlan([probabilityRule, killRule]);
  const filteredPlan = injectorPlan([{ kind: "429", probability: 1, connector: "x" }]);
  const operationPlan = injectorPlan([{ kind: "429", probability: 1, connector: "x", operation: "posts.delete" }]);

  const onFireTwoCallOne = drawFault(exactPlan, 42, 2, 1, 1, injectorWriteSite);
  const onSecondAttempt = drawFault(exactPlan, 42, 2, 2, 1, injectorWriteSite);
  const onOtherCall = drawFault(exactPlan, 42, 2, 1, 2, injectorWriteSite);
  const onOtherFire = drawFault(exactPlan, 42, 1, 1, 1, injectorWriteSite);
  const probabilityFirst = drawFault(orderPlan, 42, 1, 1, 1, injectorWriteSite);
  const otherConnector = drawFault(filteredPlan, 42, 1, 1, 1, injectorReadSite);
  const sameConnector = drawFault(filteredPlan, 42, 1, 1, 1, injectorWriteSite);
  const otherOperation = drawFault(operationPlan, 42, 1, 1, 1, injectorWriteSite);

  assert.equal(onFireTwoCallOne, exactRule);
  assert.equal(onSecondAttempt, undefined);
  assert.equal(onOtherCall, undefined);
  assert.equal(onOtherFire, undefined);
  // S53 integration fix (orchestrator decision C): the exact kill wins even though the probability rule is listed first.
  assert.equal(probabilityFirst, killRule);
  assert.equal(otherConnector, undefined);
  assert.equal(sameConnector, filteredPlan.faults[0]);
  assert.equal(otherOperation, undefined);
});

// Feature 012, D34 c: a rule with from_fire hits no earlier fire, and it hits that fire and every later one.
test("a rule with from_fire never hits an earlier fire", () => {
  const plan = injectorPlan([{ kind: "429", probability: 1, fromFire: 3 }]);
  const exactPlan = injectorPlan([{ kind: "kill", fire: 1, call: 1, fromFire: 2 }]);

  const hitFires: number[] = [];
  for (let fire = 1; fire <= 5; fire += 1) {
    if (drawFault(plan, 42, fire, 1, 1, injectorWriteSite) !== undefined) {
      hitFires.push(fire);
    }
  }

  assert.deepEqual(hitFires, [3, 4, 5]);
  assert.equal(drawFault(exactPlan, 42, 1, 1, 1, injectorWriteSite), undefined);
});

// Feature 012, D41: a kill that skips unsafe writes takes the first call from its number on that is not one.
test("a kill rule with skipUnsafeWrites takes the next call that is not an unsafe write", () => {
  const killRule: FaultRule = { kind: "kill", fire: 1, call: 2, skipUnsafeWrites: true };
  const plan = injectorPlan([killRule]);
  const unsafeWriteSite = { ...injectorWriteSite, unsafeWriteKey: "post-1" };

  assert.equal(drawFault(plan, 42, 1, 1, 1, injectorReadSite), undefined);
  assert.equal(drawFault(plan, 42, 1, 1, 2, unsafeWriteSite), undefined);
  assert.equal(drawFault(plan, 42, 1, 1, 2, injectorWriteSite), killRule);
  assert.equal(drawFault(plan, 42, 1, 1, 3, injectorReadSite), killRule);
  assert.equal(drawFault(plan, 42, 1, 2, 3, injectorReadSite), undefined);
  assert.equal(drawFault(plan, 42, 2, 1, 3, injectorReadSite), undefined);
});

// T12 · R16, R18 · E15: a 429 is a ConnectorError with Retry-After (0 is kept, absent is left out) and is recorded.
test("injected 429 throws ConnectorError with Retry-After and records it", () => {
  const withRetryAfter = injectorBuild([{ kind: "429", fire: 1, call: 1, connector: "x", retryAfterSeconds: 30 }], 1, 1);
  const withoutRetryAfter = injectorBuild([{ kind: "429", fire: 1, call: 1 }], 1, 1);
  const zeroRetryAfter = injectorBuild([{ kind: "429", fire: 1, call: 1, retryAfterSeconds: 0 }], 1, 1);

  assert.throws(
    () => withRetryAfter.injector.beforeCall(injectorWriteSite),
    (error: unknown) => {
      assert.ok(error instanceof ConnectorError);
      assert.equal(error.status, 429);
      assert.equal(error.connector, "x");
      assert.equal(error.operation, "posts.create");
      assert.equal(error.retryAfterSeconds, 30);
      return true;
    },
  );
  assert.throws(
    () => withoutRetryAfter.injector.beforeCall(injectorReadSite),
    (error: unknown) => error instanceof ConnectorError && error.status === 429 && error.retryAfterSeconds === undefined && error.connector === "sheets",
  );
  assert.throws(
    () => zeroRetryAfter.injector.beforeCall(injectorWriteSite),
    (error: unknown) => error instanceof ConnectorError && error.retryAfterSeconds === 0,
  );

  assert.deepEqual(withRetryAfter.events, [
    { type: "fault_injected", data: { fire: 1, attempt: 1, call: 1, kind: "429", connector: "x", operation: "posts.create", retry_after_seconds: 30 } },
  ]);
  assert.deepEqual(withoutRetryAfter.events, [
    { type: "fault_injected", data: { fire: 1, attempt: 1, call: 1, kind: "429", connector: "sheets", operation: "rows.read" } },
  ]);
  assert.equal(zeroRetryAfter.events[0].data.retry_after_seconds, 0);
  assert.equal(withRetryAfter.clock.now().toISOString(), injectorStartTime);
});

// T13 · R17, R18: a timeout moves the virtual clock first (20 s, or 30 s by default), then throws TimeoutError.
test("injected timeout advances the virtual clock then throws TimeoutError", () => {
  const twentySeconds = injectorBuild([{ kind: "timeout", fire: 1, call: 1, timeoutSeconds: 20 }], 1, 1);
  const defaultSeconds = injectorBuild([{ kind: "timeout", fire: 1, call: 1 }], 1, 1);

  assert.throws(
    () => twentySeconds.injector.beforeCall(injectorWriteSite),
    (error: unknown) => {
      assert.ok(error instanceof TimeoutError);
      assert.equal(error.timeoutMilliseconds, 20000);
      assert.equal(error.connector, "x");
      assert.equal(error.operation, "posts.create");
      return true;
    },
  );
  assert.throws(
    () => defaultSeconds.injector.beforeCall(injectorWriteSite),
    (error: unknown) => error instanceof TimeoutError && error.timeoutMilliseconds === 30000,
  );

  assert.equal(twentySeconds.clock.now().toISOString(), "2026-11-30T09:00:20.000Z");
  assert.equal(defaultSeconds.clock.now().toISOString(), "2026-11-30T09:00:30.000Z");
  const recorded = twentySeconds.events[0];
  assert.equal(recorded.type, "fault_injected");
  assert.equal(recorded.data.kind, "timeout");
  assert.equal(recorded.data.fire, 1);
  assert.equal(recorded.data.attempt, 1);
  assert.equal(recorded.data.call, 1);
  assert.equal(recorded.data.connector, "x");
  assert.equal(recorded.data.operation, "posts.create");
});

// T14 · R19: the killed call itself runs; afterCall throws, then the injector reports itself killed.
test("a kill rule lets the call finish then throws SimulatedKillError", () => {
  const underTest = injectorBuild([{ kind: "kill", fire: 3, call: 2 }], 3, 1);

  underTest.injector.beforeCall(injectorReadSite);
  underTest.injector.afterCall(injectorReadSite);
  underTest.injector.beforeCall(injectorWriteSite);
  const killedBeforeAfterCall = underTest.injector.isKilled();

  assert.equal(killedBeforeAfterCall, false);
  assert.throws(() => underTest.injector.afterCall(injectorWriteSite), injectorIsKillError(3, 1, 2));
  assert.equal(underTest.injector.isKilled(), true);
  const killEvents = underTest.events.filter((event) => event.type === "fault_injected" && event.data.kind === "kill");
  assert.equal(killEvents.length, 1);
  assert.equal(killEvents[0].data.call, 2);
});

// T15 · R20: after the kill every call and requireAlive throw, and no fault is drawn any more.
test("after a kill every call and requireAlive throw", () => {
  const underTest = injectorBuild([{ kind: "kill", fire: 3, call: 2 }, { kind: "429", probability: 1, connector: "sheets" }], 3, 1);
  underTest.injector.beforeCall(injectorWriteSite);
  underTest.injector.afterCall(injectorWriteSite);
  underTest.injector.beforeCall(injectorWriteSite);
  assert.throws(() => underTest.injector.afterCall(injectorWriteSite), injectorIsKillError(3, 1, 2));
  const eventCountAfterKill = underTest.events.length;

  assert.throws(() => underTest.injector.beforeCall(injectorReadSite), injectorIsKillError(3, 1, 2));
  assert.throws(() => underTest.injector.requireAlive(), injectorIsKillError(3, 1, 2));
  assert.throws(() => underTest.injector.beforeCall(injectorWriteSite), (error: unknown) => error instanceof SimulatedKillError);

  assert.equal(underTest.events.length, eventCountAfterKill);
  assert.equal(underTest.events.some((event) => event.data.kind === "429"), false);
});

// T50 · R08 · E18: every attempt counts its calls from 1 again.
test("call numbers restart at one on every attempt", () => {
  const secondAttempt = injectorBuild([{ kind: "429", probability: 1 }], 1, 2);

  assert.throws(() => secondAttempt.injector.beforeCall(injectorWriteSite), (error: unknown) => error instanceof ConnectorError);
  assert.throws(() => secondAttempt.injector.beforeCall(injectorWriteSite), (error: unknown) => error instanceof ConnectorError);

  assert.equal(secondAttempt.events[0].data.call, 1);
  assert.equal(secondAttempt.events[0].data.attempt, 2);
  assert.equal(secondAttempt.events[1].data.call, 2);
});

// T51 · R19 · E19: a kill rule on a call that never happens never fires.
test("a kill rule on a call that never happens never fires", () => {
  const underTest = injectorBuild([{ kind: "kill", fire: 1, call: 99 }], 1, 1);

  for (let call = 1; call <= 3; call += 1) {
    underTest.injector.beforeCall(injectorWriteSite);
    underTest.injector.afterCall(injectorWriteSite);
  }
  underTest.injector.requireAlive();

  assert.equal(underTest.injector.isKilled(), false);
  assert.deepEqual(underTest.events, []);
});

// T66 · R19, R20: with calls side by side (Promise.all) a kill stays bound to its own call number.
test("a kill stays bound to its own call when calls overlap", () => {
  const killFirst = injectorBuild([{ kind: "kill", fire: 1, call: 1 }], 1, 1);
  const killSecond = injectorBuild([{ kind: "kill", fire: 1, call: 2 }], 1, 1);

  killFirst.injector.beforeCall(injectorReadSite);
  killFirst.injector.beforeCall(injectorWriteSite);
  assert.throws(() => killFirst.injector.afterCall(injectorReadSite), injectorIsKillError(1, 1, 1));
  assert.throws(() => killFirst.injector.afterCall(injectorWriteSite), injectorIsKillError(1, 1, 1));
  killSecond.injector.beforeCall(injectorReadSite);
  killSecond.injector.beforeCall(injectorWriteSite);
  killSecond.injector.afterCall(injectorReadSite);
  const killedAfterFirstCallFinished = killSecond.injector.isKilled();
  assert.throws(() => killSecond.injector.afterCall(injectorWriteSite), injectorIsKillError(1, 1, 2));

  assert.equal(killFirst.injector.isKilled(), true);
  assert.deepEqual(
    killFirst.events.map((event) => event.data.call),
    [1],
  );
  assert.equal(killedAfterFirstCallFinished, false);
  assert.equal(killSecond.events[0].data.call, 2);
  assert.equal(killSecond.events[0].data.connector, "x");
});

// T67 · R19: a kill picked for a call whose inner method failed (afterCall skipped) never lands on a later call.
test("a kill on a failed call never lands on the next call", () => {
  const underTest = injectorBuild([{ kind: "kill", fire: 1, call: 1 }], 1, 1);

  underTest.injector.beforeCall(injectorWriteSite);
  underTest.injector.beforeCall(injectorWriteSite);
  underTest.injector.afterCall(injectorWriteSite);

  assert.equal(underTest.injector.isKilled(), false);
  assert.deepEqual(underTest.events, []);
});

// S53 integration fix (orchestrator decision C): exact rules are checked before probability rules, so a planned kill
// is never masked by a probabilistic 429 or timeout drawn on the same call. Probability draws still use the rule's index.
test("an exact kill wins over a probability rule listed before it on the same call", () => {
  const probabilityRule: FaultRule = { kind: "429", probability: 1 };
  const timeoutRule: FaultRule = { kind: "timeout", probability: 1 };
  const killRule: FaultRule = { kind: "kill", fire: 13, call: 1 };
  const plan = injectorPlan([probabilityRule, timeoutRule, killRule]);
  const killed = injectorBuild([probabilityRule, timeoutRule, killRule], 13, 1);

  const onKillCall = drawFault(plan, 42, 13, 1, 1, injectorWriteSite);
  const onNextCall = drawFault(plan, 42, 13, 1, 2, injectorWriteSite);
  const onRestart = drawFault(plan, 42, 13, 2, 1, injectorWriteSite);
  killed.injector.beforeCall(injectorWriteSite);

  assert.equal(onKillCall, killRule);
  assert.equal(onNextCall, probabilityRule);
  assert.equal(onRestart, probabilityRule);
  assert.throws(() => killed.injector.afterCall(injectorWriteSite), injectorIsKillError(13, 1, 1));
  assert.equal(killed.events.length, 1);
  assert.equal(killed.events[0].data.kind, "kill");
});
