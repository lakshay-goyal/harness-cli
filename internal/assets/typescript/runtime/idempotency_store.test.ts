import { after, test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { syncBuiltinESMExports } from "node:module";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { RuntimeFileError } from "./ledger.ts";
import { idempotencyKeyMaxBytes, IdempotencyError, IdempotencyStore } from "./idempotency_store.ts";

const idempotencyRunId = "run-20261201T180000-0a1b2c";
const idempotencyEarlierRunId = "run-20261130T090000-ffeedd";
const idempotencyFixedTime = "2026-12-01T18:00:00.000Z";

// idempotencyFixedNow is the clock every store in this file uses unless a test needs another.
function idempotencyFixedNow(): Date {
  return new Date(idempotencyFixedTime);
}

const idempotencyTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-runtime-"));
after(() => {
  rmSync(idempotencyTemporaryRoot, { recursive: true, force: true });
});

let idempotencyFolderCounter = 0;

// idempotencyNewStorePath returns the path of a not-yet-existing idempotency log in a fresh folder.
function idempotencyNewStorePath(): string {
  idempotencyFolderCounter += 1;
  const folder = join(idempotencyTemporaryRoot, `case-${idempotencyFolderCounter}`);
  mkdirSync(folder, { recursive: true });
  return join(folder, "idempotency.jsonl");
}

// idempotencyReadLog parses the log file line by line, independently of the module under test.
function idempotencyReadLog(storePath: string): Array<Record<string, unknown>> {
  if (!existsSync(storePath)) {
    return [];
  }
  const lines = readFileSync(storePath, "utf8").split("\n").filter((line) => line !== "");
  return lines.map((line) => JSON.parse(line) as Record<string, unknown>);
}

// idempotencyLogStates lists the state of every record in the log, in file order.
function idempotencyLogStates(storePath: string): unknown[] {
  return idempotencyReadLog(storePath).map((record) => record.state);
}

// idempotencyRequest builds a performOnce request for the publish node.
function idempotencyRequest(key: string, replay: string, runId: string = idempotencyRunId) {
  return { key, replay, run_id: runId, node_id: "publish" } as { key: string; replay: "safe" | "unsafe"; run_id: string; node_id: string };
}

// IdempotencyCountingEffect is an effect that counts its calls and returns a fixed outcome.
type IdempotencyCountingEffect = { calls: number; run: () => Promise<unknown> };

// idempotencyCountingEffect returns an effect that resolves to outcome and counts how often it ran.
function idempotencyCountingEffect(outcome: unknown = { post_id: "p-991" }): IdempotencyCountingEffect {
  const effect: IdempotencyCountingEffect = {
    calls: 0,
    run: async () => {
      effect.calls += 1;
      return outcome;
    },
  };
  return effect;
}

// idempotencyFailingEffect returns an effect that counts its calls and throws thrownValue.
function idempotencyFailingEffect(thrownValue: unknown): IdempotencyCountingEffect {
  const effect: IdempotencyCountingEffect = {
    calls: 0,
    run: async () => {
      effect.calls += 1;
      throw thrownValue;
    },
  };
  return effect;
}

// idempotencyCaptureRejection waits for a promise and reports whether it rejected and with what value.
async function idempotencyCaptureRejection(promise: Promise<unknown>): Promise<{ rejected: boolean; value: unknown }> {
  try {
    await promise;
    return { rejected: false, value: undefined };
  } catch (thrown) {
    return { rejected: true, value: thrown };
  }
}

// idempotencyIsError returns an assert matcher for an IdempotencyError with the given reason.
function idempotencyIsError(reason: string): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof IdempotencyError, `expected IdempotencyError, got ${String(error)}`);
    assert.equal(error.reason, reason);
    return true;
  };
}

// idempotencyIsRuntimeFileError returns an assert matcher for a RuntimeFileError with the given reason.
function idempotencyIsRuntimeFileError(reason: string): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof RuntimeFileError, `expected RuntimeFileError, got ${String(error)}`);
    assert.equal(error.reason, reason);
    return true;
  };
}

// idempotencyReplaceFileSystemFunction swaps one node:fs function for a fake and returns the function that puts it back.
function idempotencyReplaceFileSystemFunction(functionName: string, replacement: (...parts: any[]) => unknown): () => void {
  const fileSystem = fs as unknown as Record<string, unknown>;
  const original = fileSystem[functionName];
  fileSystem[functionName] = replacement;
  syncBuiltinESMExports();
  return () => {
    fileSystem[functionName] = original;
    syncBuiltinESMExports();
  };
}

// idempotencyStatusError builds an error with a numeric status, as a connector would throw it.
function idempotencyStatusError(status: unknown): Error {
  return Object.assign(new Error(`status ${String(status)}`), { status });
}

// T09 · R06
test("begin records intent durably before returning", () => {
  const storePath = idempotencyNewStorePath();
  const store = new IdempotencyStore(storePath, idempotencyFixedNow);
  let fsyncCalls = 0;
  const originalFsyncSync = fs.fsyncSync as (...parts: any[]) => void;
  const restoreFsync = idempotencyReplaceFileSystemFunction("fsyncSync", (...parts: any[]) => {
    fsyncCalls += 1;
    return originalFsyncSync(...parts);
  });

  try {
    store.begin("5f0c-e2", { run_id: idempotencyRunId, node_id: "publish" });
  } finally {
    restoreFsync();
  }

  assert.deepEqual(idempotencyReadLog(storePath), [
    { schema_version: 1, key: "5f0c-e2", state: "begun", at: idempotencyFixedTime, run_id: idempotencyRunId, node_id: "publish" },
  ]);
  assert.ok(fsyncCalls >= 1, "begin must fsync before returning");
});

// T10 · R07 · E13
test("commit records the outcome and requires begin", async (t) => {
  await t.test("a begun key is committed with its outcome", () => {
    const storePath = idempotencyNewStorePath();
    const store = new IdempotencyStore(storePath, idempotencyFixedNow);
    store.begin("k1", { run_id: idempotencyRunId, node_id: "publish" });

    store.commit("k1", { post_id: "p-991" });

    const log = idempotencyReadLog(storePath);
    assert.equal(log.length, 2);
    assert.deepEqual(log[1], {
      schema_version: 1, key: "k1", state: "committed", at: idempotencyFixedTime, run_id: idempotencyRunId, node_id: "publish", outcome: { post_id: "p-991" },
    });
  });

  await t.test("commit on an absent key is not_begun", () => {
    const storePath = idempotencyNewStorePath();
    const store = new IdempotencyStore(storePath, idempotencyFixedNow);

    assert.throws(() => store.commit("k1", { post_id: "p-1" }), (error: unknown) => {
      idempotencyIsError("not_begun")(error);
      assert.equal((error as IdempotencyError).key, "k1");
      return true;
    });
    assert.deepEqual(idempotencyReadLog(storePath), []);
  });

  await t.test("begin on a begun key is already_begun", () => {
    const store = new IdempotencyStore(idempotencyNewStorePath(), idempotencyFixedNow);
    store.begin("k1", { run_id: idempotencyRunId, node_id: "publish" });

    assert.throws(() => store.begin("k1", { run_id: idempotencyRunId, node_id: "publish" }), idempotencyIsError("already_begun"));
  });

  await t.test("begin on a committed key is already_committed and commit again is not_begun", () => {
    const store = new IdempotencyStore(idempotencyNewStorePath(), idempotencyFixedNow);
    store.begin("k1", { run_id: idempotencyRunId, node_id: "publish" });
    store.commit("k1", { post_id: "p-1" });

    assert.throws(() => store.begin("k1", { run_id: idempotencyRunId, node_id: "publish" }), idempotencyIsError("already_committed"));
    assert.throws(() => store.commit("k1", { post_id: "p-2" }), idempotencyIsError("not_begun"));
  });
});

// T11 · R08 · four states; E16
test("lookup returns the latest state and survives a restart", async () => {
  const storePath = idempotencyNewStorePath();
  const store = new IdempotencyStore(storePath, idempotencyFixedNow);
  store.begin("begun-key", { run_id: idempotencyRunId, node_id: "publish" });
  store.begin("committed-key", { run_id: idempotencyRunId, node_id: "publish" });
  store.commit("committed-key", { post_id: "p-7" });
  await idempotencyCaptureRejection(store.performOnce(idempotencyRequest("released-key", "unsafe"), idempotencyFailingEffect(idempotencyStatusError(429)).run));

  const restartedStore = new IdempotencyStore(storePath, idempotencyFixedNow);

  for (const lookupStore of [store, restartedStore]) {
    assert.equal(lookupStore.lookup("absent-key").state, "absent");
    assert.equal(lookupStore.lookup("absent-key").record, undefined);
    assert.equal(lookupStore.lookup("begun-key").state, "begun");
    assert.equal(lookupStore.lookup("begun-key").record?.node_id, "publish");
    assert.equal(lookupStore.lookup("committed-key").state, "committed");
    assert.deepEqual(lookupStore.lookup("committed-key").record?.outcome, { post_id: "p-7" });
    assert.equal(lookupStore.lookup("released-key").state, "released");
  }
});

// T12 · R09 · E08
test("performOnce skips an effect that was already committed", async () => {
  const storePath = idempotencyNewStorePath();
  const firstEffect = idempotencyCountingEffect({ post_id: "p-991" });
  await new IdempotencyStore(storePath, idempotencyFixedNow).performOnce(idempotencyRequest("k1", "unsafe"), firstEffect.run);
  const secondEffect = idempotencyCountingEffect({ post_id: "never" });

  const result = await new IdempotencyStore(storePath, idempotencyFixedNow).performOnce(idempotencyRequest("k1", "unsafe"), secondEffect.run);

  assert.deepEqual(result, { status: "skipped", outcome: { post_id: "p-991" } });
  assert.equal(secondEffect.calls, 0);
  assert.deepEqual(idempotencyLogStates(storePath), ["begun", "committed"]);
});

// T13 · R10 · log order begun → committed
test("performOnce begins runs and commits a new effect", async () => {
  const storePath = idempotencyNewStorePath();
  const store = new IdempotencyStore(storePath, idempotencyFixedNow);
  let statesSeenByEffect: unknown[] = [];
  const effect = async () => {
    statesSeenByEffect = idempotencyLogStates(storePath);
    return { post_id: "p-1" };
  };

  const result = await store.performOnce(idempotencyRequest("k1", "unsafe"), effect);

  assert.deepEqual(result, { status: "performed", outcome: { post_id: "p-1" } });
  assert.deepEqual(statesSeenByEffect, ["begun"], "intent must be on disk before the effect runs");
  assert.deepEqual(idempotencyLogStates(storePath), ["begun", "committed"]);
  assert.equal(store.lookup("k1").state, "committed");
});

// T14 · R11 · E09
test("performOnce refuses to replay an unsafe effect after a crash", async () => {
  const storePath = idempotencyNewStorePath();
  new IdempotencyStore(storePath, idempotencyFixedNow).begin("k1", { run_id: idempotencyEarlierRunId, node_id: "publish" });
  const restartedStore = new IdempotencyStore(storePath, idempotencyFixedNow);
  const effect = idempotencyCountingEffect();

  await assert.rejects(restartedStore.performOnce(idempotencyRequest("k1", "unsafe"), effect.run), (error: unknown) => {
    idempotencyIsError("unresolved")(error);
    const idempotencyError = error as IdempotencyError;
    assert.equal(idempotencyError.key, "k1");
    assert.equal(idempotencyError.earlierRunId, idempotencyEarlierRunId);
    assert.equal(idempotencyError.earlierNodeId, "publish");
    assert.ok(idempotencyError.message.includes('"k1"'));
    assert.ok(idempotencyError.message.includes("publish"));
    assert.ok(idempotencyError.message.includes(idempotencyEarlierRunId));
    return true;
  });

  assert.equal(effect.calls, 0);
  assert.deepEqual(idempotencyLogStates(storePath), ["begun"]);
});

// T15 · R11 · E10
test("performOnce replays a safe effect after a crash", async () => {
  const storePath = idempotencyNewStorePath();
  new IdempotencyStore(storePath, idempotencyFixedNow).begin("k1", { run_id: idempotencyEarlierRunId, node_id: "publish" });
  const restartedStore = new IdempotencyStore(storePath, idempotencyFixedNow);
  const effect = idempotencyCountingEffect({ post_id: "p-2" });

  const result = await restartedStore.performOnce(idempotencyRequest("k1", "safe"), effect.run);

  assert.deepEqual(result, { status: "replayed", outcome: { post_id: "p-2" } });
  assert.equal(effect.calls, 1);
  const log = idempotencyReadLog(storePath);
  assert.deepEqual(log.map((record) => record.state), ["begun", "begun", "committed"]);
  assert.equal(log[1].run_id, idempotencyRunId, "the replay's begun record names the new run");
});

// T16 · R12 · E11 (§4.2 log example)
test("a refused request releases the key so a retry can run", async () => {
  const storePath = idempotencyNewStorePath();
  const store = new IdempotencyStore(storePath, idempotencyFixedNow);
  const refusal = idempotencyStatusError(429);
  const failingEffect = idempotencyFailingEffect(refusal);

  const firstAttempt = await idempotencyCaptureRejection(store.performOnce(idempotencyRequest("k1", "unsafe"), failingEffect.run));

  assert.equal(firstAttempt.rejected, true);
  assert.equal(firstAttempt.value, refusal, "the same error must be rethrown");
  assert.deepEqual(idempotencyLogStates(storePath), ["begun", "released"]);
  assert.equal(store.lookup("k1").state, "released");

  const retryEffect = idempotencyCountingEffect({ post_id: "p-991" });
  const retry = await store.performOnce(idempotencyRequest("k1", "unsafe"), retryEffect.run);

  assert.deepEqual(retry, { status: "performed", outcome: { post_id: "p-991" } });
  assert.equal(retryEffect.calls, 1);
  assert.deepEqual(idempotencyLogStates(storePath), ["begun", "released", "begun", "committed"]);
});

// T17 · R12 · E12 (timeout_no_double_post)
test("an ambiguous failure keeps the key begun so an unsafe retry cannot double post", async (t) => {
  const ambiguousFailures = [
    { name: "a 503", thrown: idempotencyStatusError(503) },
    { name: "a timeout", thrown: Object.assign(new Error("timed out after 30000 ms"), { name: "TimeoutError" }) },
    { name: "a plain error", thrown: new Error("x") },
  ];
  for (const ambiguousFailure of ambiguousFailures) {
    await t.test(ambiguousFailure.name, async () => {
      const storePath = idempotencyNewStorePath();
      const store = new IdempotencyStore(storePath, idempotencyFixedNow);

      const attempt = await idempotencyCaptureRejection(store.performOnce(idempotencyRequest("k1", "unsafe"), idempotencyFailingEffect(ambiguousFailure.thrown).run));

      assert.equal(attempt.value, ambiguousFailure.thrown);
      assert.equal(store.lookup("k1").state, "begun");
      assert.deepEqual(idempotencyLogStates(storePath), ["begun"]);

      const retryEffect = idempotencyCountingEffect();
      await assert.rejects(store.performOnce(idempotencyRequest("k1", "unsafe"), retryEffect.run), idempotencyIsError("unresolved"));
      assert.equal(retryEffect.calls, 0);
    });
  }
});

// T18 · R13 · E14, E15, replay "maybe" (plus missing and null replay, finder EC24), corrupt file
test("invalid keys replay policies outcomes and files are refused", async (t) => {
  const badKeys = [
    { name: "an empty key", key: "" },
    { name: "a 1025-byte key", key: "k".repeat(1025) },
    { name: "a key that is not a string", key: 42 as unknown as string },
  ];
  for (const badKey of badKeys) {
    await t.test(badKey.name, async () => {
      const storePath = idempotencyNewStorePath();
      const store = new IdempotencyStore(storePath, idempotencyFixedNow);
      const effect = idempotencyCountingEffect();

      assert.throws(() => store.begin(badKey.key, { run_id: idempotencyRunId, node_id: "publish" }), idempotencyIsError("invalid_key"));
      await assert.rejects(store.performOnce(idempotencyRequest(badKey.key, "unsafe"), effect.run), idempotencyIsError("invalid_key"));

      assert.equal(effect.calls, 0);
      assert.equal(existsSync(storePath), false, "nothing may be written");
    });
  }

  const badReplays = ["maybe", undefined, null, "SAFE"];
  for (const badReplay of badReplays) {
    await t.test(`replay ${JSON.stringify(badReplay)}`, async () => {
      const storePath = idempotencyNewStorePath();
      const store = new IdempotencyStore(storePath, idempotencyFixedNow);
      const effect = idempotencyCountingEffect();

      await assert.rejects(store.performOnce(idempotencyRequest("k1", badReplay as string), effect.run), idempotencyIsError("invalid_replay"));

      assert.equal(effect.calls, 0);
      assert.equal(existsSync(storePath), false);
    });
  }

  const circularOutcome: Record<string, unknown> = {};
  circularOutcome.self = circularOutcome;
  const badOutcomes = [
    { name: "a BigInt outcome", outcome: { n: 1n } as unknown },
    { name: "a circular outcome", outcome: circularOutcome as unknown },
  ];
  for (const badOutcome of badOutcomes) {
    await t.test(badOutcome.name, async () => {
      const storePath = idempotencyNewStorePath();
      const store = new IdempotencyStore(storePath, idempotencyFixedNow);
      const effect = idempotencyCountingEffect(badOutcome.outcome);

      await assert.rejects(store.performOnce(idempotencyRequest("k1", "unsafe"), effect.run), idempotencyIsError("outcome_not_json"));

      assert.equal(effect.calls, 1);
      assert.equal(store.lookup("k1").state, "begun", "the effect already ran, so the key must not be released");
      assert.deepEqual(idempotencyLogStates(storePath), ["begun"]);
    });
  }

  await t.test("a corrupt store file", () => {
    const storePath = idempotencyNewStorePath();
    writeFileSync(storePath, `not json\n${JSON.stringify({ schema_version: 1, key: "k1", state: "begun", at: idempotencyFixedTime, run_id: idempotencyRunId, node_id: "publish" })}\n`);

    assert.throws(() => new IdempotencyStore(storePath, idempotencyFixedNow), idempotencyIsRuntimeFileError("corrupt_line"));
  });
});

// T54 · R01, R06 · finder EC04: a failed fsync
test("a failed fsync makes begin fail and leaves the key absent in the store", () => {
  const storePath = idempotencyNewStorePath();
  const store = new IdempotencyStore(storePath, idempotencyFixedNow);
  const restoreFsync = idempotencyReplaceFileSystemFunction("fsyncSync", () => {
    throw Object.assign(new Error("EIO: i/o error, fsync"), { code: "EIO" });
  });

  try {
    assert.throws(() => store.begin("k1", { run_id: idempotencyRunId, node_id: "publish" }), idempotencyIsRuntimeFileError("write_failed"));
  } finally {
    restoreFsync();
  }

  assert.equal(store.lookup("k1").state, "absent", "the in-memory map is only updated after a successful append");
  store.begin("k1", { run_id: idempotencyRunId, node_id: "publish" });
  assert.equal(store.lookup("k1").state, "begun");
});

// T55 · R13 · finder EC05: the key limit counts UTF-8 bytes
test("the key limit counts UTF-8 bytes not characters", async (t) => {
  await t.test("the limit is 1024 bytes", () => {
    assert.equal(idempotencyKeyMaxBytes, 1024);
  });

  const acceptedKeys = [
    { name: "1024 ASCII bytes", key: "a".repeat(1024) },
    { name: "512 two-byte characters", key: "é".repeat(512) },
    { name: "256 four-byte emoji", key: "🚀".repeat(256) },
  ];
  for (const acceptedKey of acceptedKeys) {
    await t.test(`${acceptedKey.name} is accepted`, () => {
      const store = new IdempotencyStore(idempotencyNewStorePath(), idempotencyFixedNow);

      store.begin(acceptedKey.key, { run_id: idempotencyRunId, node_id: "publish" });

      assert.equal(store.lookup(acceptedKey.key).state, "begun");
    });
  }

  await t.test("512 two-byte characters plus one byte is refused", () => {
    const storePath = idempotencyNewStorePath();
    const store = new IdempotencyStore(storePath, idempotencyFixedNow);

    assert.throws(() => store.begin(`${"é".repeat(512)}a`, { run_id: idempotencyRunId, node_id: "publish" }), idempotencyIsError("invalid_key"));
    assert.equal(existsSync(storePath), false);
  });
});

// T60 · D08 · finder EC10: the store refuses an unknown schema_version
test("the idempotency store refuses a record with an unknown schema_version", () => {
  const storePath = idempotencyNewStorePath();
  writeFileSync(storePath, `${JSON.stringify({ schema_version: 2, key: "k1", state: "begun", at: idempotencyFixedTime, run_id: idempotencyRunId, node_id: "publish" })}\n`);

  assert.throws(() => new IdempotencyStore(storePath, idempotencyFixedNow), idempotencyIsRuntimeFileError("unsupported_version"));
});

// T62 · R04 · finder EC11: run and node ids on IdempotencyContext and PerformOnceRequest
test("begin and performOnce check run and node ids before writing", async (t) => {
  const badContexts = [
    { name: "a traversal run id", context: { run_id: "../../etc", node_id: "publish" }, reason: "invalid_run_id" },
    { name: "an upper-case node id", context: { run_id: idempotencyRunId, node_id: "Publish" }, reason: "invalid_node_id" },
    { name: "a node id with a slash", context: { run_id: idempotencyRunId, node_id: "a/b" }, reason: "invalid_node_id" },
  ];
  for (const badContext of badContexts) {
    await t.test(badContext.name, async () => {
      const storePath = idempotencyNewStorePath();
      const store = new IdempotencyStore(storePath, idempotencyFixedNow);
      const effect = idempotencyCountingEffect();

      assert.throws(() => store.begin("k1", badContext.context), idempotencyIsRuntimeFileError(badContext.reason));
      await assert.rejects(store.performOnce({ key: "k1", replay: "unsafe", ...badContext.context }, effect.run), idempotencyIsRuntimeFileError(badContext.reason));

      assert.equal(effect.calls, 0);
      assert.equal(existsSync(storePath), false);
    });
  }
});

// T63 · R05 · finder EC12: an invalid now in the idempotency store
test("an invalid now stops the idempotency store before the effect", async () => {
  const storePath = idempotencyNewStorePath();
  const store = new IdempotencyStore(storePath, () => new Date("x"));
  const effect = idempotencyCountingEffect();

  assert.throws(() => store.begin("k1", { run_id: idempotencyRunId, node_id: "publish" }), RangeError);
  await assert.rejects(store.performOnce(idempotencyRequest("k2", "unsafe"), effect.run), RangeError);

  assert.equal(effect.calls, 0);
  assert.equal(existsSync(storePath), false);
});

// T68 · R10, D01 · finder EC17: two performOnce calls for one key in flight at once
test("a second performOnce for a key that is still in flight is refused", async (t) => {
  for (const secondReplay of ["safe", "unsafe"]) {
    await t.test(`second call with replay ${secondReplay}`, async () => {
      const store = new IdempotencyStore(idempotencyNewStorePath(), idempotencyFixedNow);
      let finishFirstEffect: (value: unknown) => void = () => {};
      let markFirstEffectStarted: () => void = () => {};
      const firstEffectStarted = new Promise<void>((resolve) => {
        markFirstEffectStarted = resolve;
      });
      const firstEffect = () => new Promise<unknown>((resolve) => {
        markFirstEffectStarted();
        finishFirstEffect = resolve;
      });
      const secondEffect = idempotencyCountingEffect();

      const firstCall = store.performOnce(idempotencyRequest("k1", "safe"), firstEffect);
      await firstEffectStarted;
      const secondCall = idempotencyCaptureRejection(store.performOnce(idempotencyRequest("k1", secondReplay), secondEffect.run));
      const secondOutcome = await secondCall;
      finishFirstEffect({ post_id: "p-1" });
      const firstResult = await firstCall;

      assert.equal(secondOutcome.rejected, true);
      idempotencyIsError("already_begun")(secondOutcome.value);
      assert.equal(secondEffect.calls, 0, "the effect must never run twice at once");
      assert.deepEqual(firstResult, { status: "performed", outcome: { post_id: "p-1" } });
    });
  }
});

// T69 · R12 · finder EC20: only an integer status from 400 to 499 releases the key
test("only an integer status from 400 to 499 releases the key and the thrown value is rethrown as is", async (t) => {
  const thrownCases = [
    { name: "status 399", thrown: idempotencyStatusError(399) as unknown, expectedState: "begun" },
    { name: "status 400", thrown: idempotencyStatusError(400) as unknown, expectedState: "released" },
    { name: "status 499", thrown: idempotencyStatusError(499) as unknown, expectedState: "released" },
    { name: "status 500", thrown: idempotencyStatusError(500) as unknown, expectedState: "begun" },
    { name: "status string 429", thrown: idempotencyStatusError("429") as unknown, expectedState: "begun" },
    { name: "status 429.5", thrown: idempotencyStatusError(429.5) as unknown, expectedState: "begun" },
    { name: "status NaN", thrown: idempotencyStatusError(Number.NaN) as unknown, expectedState: "begun" },
    { name: "a plain object with status 429", thrown: { status: 429 } as unknown, expectedState: "released" },
    { name: "a thrown null", thrown: null as unknown, expectedState: "begun" },
    { name: "a thrown string", thrown: "boom" as unknown, expectedState: "begun" },
    { name: "a thrown undefined", thrown: undefined as unknown, expectedState: "begun" },
  ];
  for (const thrownCase of thrownCases) {
    await t.test(thrownCase.name, async () => {
      const store = new IdempotencyStore(idempotencyNewStorePath(), idempotencyFixedNow);

      const attempt = await idempotencyCaptureRejection(store.performOnce(idempotencyRequest("k1", "unsafe"), idempotencyFailingEffect(thrownCase.thrown).run));

      assert.equal(attempt.rejected, true);
      assert.ok(Object.is(attempt.value, thrownCase.thrown), "the same value must be rethrown");
      assert.equal(store.lookup("k1").state, thrownCase.expectedState);
    });
  }
});

// T70 · R10, D01 · finder EC21: the effect succeeds and the commit append fails
test("a failed commit after the effect keeps the key begun and reports the write failure", async () => {
  const storePath = idempotencyNewStorePath();
  const store = new IdempotencyStore(storePath, idempotencyFixedNow);
  let effectCalls = 0;
  let restoreWrite: () => void = () => {};
  const effect = async () => {
    effectCalls += 1;
    restoreWrite = idempotencyReplaceFileSystemFunction("writeSync", () => {
      throw Object.assign(new Error("ENOSPC: no space left on device"), { code: "ENOSPC" });
    });
    return { post_id: "p-1" };
  };

  try {
    await assert.rejects(store.performOnce(idempotencyRequest("k1", "unsafe"), effect), idempotencyIsRuntimeFileError("write_failed"));
  } finally {
    restoreWrite();
  }

  assert.equal(effectCalls, 1);
  assert.equal(store.lookup("k1").state, "begun");
  assert.equal(new IdempotencyStore(storePath, idempotencyFixedNow).lookup("k1").state, "begun");
});

// T71 · R12 · finder EC22: the released append fails after a refusal
test("a failed release write still rethrows the connector error", async () => {
  const storePath = idempotencyNewStorePath();
  const store = new IdempotencyStore(storePath, idempotencyFixedNow);
  const refusal = idempotencyStatusError(429);
  let restoreWrite: () => void = () => {};
  const effect = async () => {
    restoreWrite = idempotencyReplaceFileSystemFunction("writeSync", () => {
      throw Object.assign(new Error("ENOSPC: no space left on device"), { code: "ENOSPC" });
    });
    throw refusal;
  };

  let attempt: { rejected: boolean; value: unknown };
  try {
    attempt = await idempotencyCaptureRejection(store.performOnce(idempotencyRequest("k1", "unsafe"), effect));
  } finally {
    restoreWrite();
  }

  assert.equal(attempt.rejected, true);
  assert.equal(attempt.value, refusal, "the connector error must not be hidden by the write error");
  assert.equal(store.lookup("k1").state, "begun", "the release was not written, so the key stays begun");
  // review F06: the write failure stays visible on the connector error, without changing what it prints.
  const releaseWriteError = (refusal as { releaseWriteError?: unknown }).releaseWriteError;
  assert.ok(releaseWriteError instanceof RuntimeFileError, `expected RuntimeFileError, got ${String(releaseWriteError)}`);
  assert.equal(releaseWriteError.reason, "write_failed");
  assert.equal(Object.keys(refusal).includes("releaseWriteError"), false, "the property must not be enumerable");
});

// T72 · R13 · finder EC23: an undefined outcome and a throwing toJSON
test("an undefined outcome is stored without an outcome and a throwing toJSON is refused", async (t) => {
  await t.test("an effect that returns nothing is committed and later skipped", async () => {
    const storePath = idempotencyNewStorePath();
    const store = new IdempotencyStore(storePath, idempotencyFixedNow);

    const first = await store.performOnce(idempotencyRequest("k1", "unsafe"), async () => undefined);
    const second = await new IdempotencyStore(storePath, idempotencyFixedNow).performOnce(idempotencyRequest("k1", "unsafe"), idempotencyCountingEffect().run);

    assert.equal(first.status, "performed");
    assert.equal(first.outcome, undefined);
    assert.equal(second.status, "skipped");
    assert.equal(second.outcome, undefined);
    assert.deepEqual(idempotencyLogStates(storePath), ["begun", "committed"]);
    assert.equal(Object.hasOwn(idempotencyReadLog(storePath)[1], "outcome"), false);
  });

  await t.test("an outcome whose toJSON throws is outcome_not_json", async () => {
    const store = new IdempotencyStore(idempotencyNewStorePath(), idempotencyFixedNow);
    const throwingOutcome = {
      toJSON() {
        throw new Error("cannot serialize");
      },
    };

    await assert.rejects(store.performOnce(idempotencyRequest("k1", "unsafe"), async () => throwingOutcome), idempotencyIsError("outcome_not_json"));

    assert.equal(store.lookup("k1").state, "begun");
  });
});

// T73 · R08, R12 · finder EC26: a refusal and then an ambiguous failure on one unsafe key
test("a refusal then an ambiguous failure leaves the latest record begun", async () => {
  const storePath = idempotencyNewStorePath();
  const store = new IdempotencyStore(storePath, idempotencyFixedNow);
  await idempotencyCaptureRejection(store.performOnce(idempotencyRequest("k1", "unsafe"), idempotencyFailingEffect(idempotencyStatusError(429)).run));

  await idempotencyCaptureRejection(store.performOnce(idempotencyRequest("k1", "unsafe"), idempotencyFailingEffect(idempotencyStatusError(503)).run));

  assert.deepEqual(idempotencyLogStates(storePath), ["begun", "released", "begun"]);
  const lookup = new IdempotencyStore(storePath, idempotencyFixedNow).lookup("k1");
  assert.equal(lookup.state, "begun");
  assert.equal(lookup.record?.state, "begun");
  const retryEffect = idempotencyCountingEffect();
  await assert.rejects(store.performOnce(idempotencyRequest("k1", "unsafe"), retryEffect.run), idempotencyIsError("unresolved"));
  assert.equal(retryEffect.calls, 0);
});
