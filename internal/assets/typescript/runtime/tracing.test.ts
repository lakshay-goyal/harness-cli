import { after, test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

import { RuntimeFileError } from "./ledger.ts";
import {
  appendSpan,
  finishSpan,
  hashInputs,
  readRunRecord,
  readTrace,
  runRecordPath,
  runTracePath,
  spanOutputMaxBytes,
  startSpan,
  TraceError,
  writeRunRecord,
} from "./tracing.ts";

const traceRunId = "run-20261201T180000-0a1b2c";
const traceStartTime = "2026-12-01T18:00:00.000Z";

const traceTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-runtime-"));
after(() => {
  rmSync(traceTemporaryRoot, { recursive: true, force: true });
});

let traceFolderCounter = 0;

// traceNewStateFolder returns a fresh empty .forge-like folder for one test.
function traceNewStateFolder(): string {
  traceFolderCounter += 1;
  const folder = join(traceTemporaryRoot, `case-${traceFolderCounter}`);
  mkdirSync(folder, { recursive: true });
  return folder;
}

// traceSteppingNow returns a clock that gives each of the given times in turn, then repeats the last one.
function traceSteppingNow(isoTimes: string[]): () => Date {
  let readingIndex = 0;
  return () => {
    const isoTime = isoTimes[Math.min(readingIndex, isoTimes.length - 1)];
    readingIndex += 1;
    return new Date(isoTime);
  };
}

// traceFixedNow always returns the start time.
function traceFixedNow(): Date {
  return new Date(traceStartTime);
}

// traceSha256 returns the lowercase hex SHA-256 of a string.
function traceSha256(text: string): string {
  return createHash("sha256").update(text, "utf8").digest("hex");
}

// traceExampleSpan is the §4.4 span line.
function traceExampleSpan(): any {
  return {
    schema_version: 1,
    run_id: traceRunId,
    node_id: "draft",
    started_at: traceStartTime,
    latency_ms: 1840,
    inputs_hash: "9b1e".padEnd(64, "0"),
    output: { text: "Shipping notes for week 49" },
    cost_usd: 0.0123,
    version: "v1.2.0",
    status: "ok",
  };
}

// traceExampleRunRecord is the §4.4 run.json example.
function traceExampleRunRecord(): any {
  return {
    schema_version: 1,
    run_id: traceRunId,
    version: "v1.2.0",
    spec_hash: "9f2c".padEnd(64, "0"),
    mode: "live",
    status: "waiting_approval",
    started_at: traceStartTime,
  };
}

// traceOpenDraftSpan starts a span for the draft node with the given clock.
function traceOpenDraftSpan(now: () => Date) {
  return startSpan({ run_id: traceRunId, node_id: "draft", version: "v1.2.0", inputs: { topic: "week 49" } }, now);
}

// traceIsTraceError returns an assert matcher for a TraceError on the given field.
function traceIsTraceError(field: string): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof TraceError, `expected TraceError, got ${String(error)}`);
    assert.equal(error.field, field);
    return true;
  };
}

// traceIsRuntimeFileError returns an assert matcher for a RuntimeFileError with the given reason.
function traceIsRuntimeFileError(reason: string): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof RuntimeFileError, `expected RuntimeFileError, got ${String(error)}`);
    assert.equal(error.reason, reason);
    return true;
  };
}

// T35 · R20 · stepping now; E25
test("a span records start time latency hash and result", async (t) => {
  await t.test("an ok span", () => {
    const now = traceSteppingNow([traceStartTime, "2026-12-01T18:00:01.840Z"]);
    const inputs = { topic: "week 49" };

    const openSpan = startSpan({ run_id: traceRunId, node_id: "draft", version: "v1.2.0", inputs }, now);
    const span = finishSpan(openSpan, { status: "ok", output: { text: "Shipping notes for week 49" }, cost_usd: 0.0123 }, now);

    assert.equal(openSpan.started_at, traceStartTime);
    assert.equal(openSpan.inputs_hash, hashInputs(inputs));
    assert.equal(span.schema_version, 1);
    assert.equal(span.run_id, traceRunId);
    assert.equal(span.node_id, "draft");
    assert.equal(span.started_at, traceStartTime);
    assert.equal(span.latency_ms, 1840);
    assert.equal(span.inputs_hash, hashInputs(inputs));
    assert.deepEqual(span.output, { text: "Shipping notes for week 49" });
    assert.equal(span.cost_usd, 0.0123);
    assert.equal(span.version, "v1.2.0");
    assert.equal(span.status, "ok");
    assert.equal(span.error_code, undefined);
  });

  await t.test("the clock going backwards gives latency 0", () => {
    const now = traceSteppingNow([traceStartTime, "2026-12-01T17:59:58.000Z"]);

    const span = finishSpan(traceOpenDraftSpan(now), { status: "ok", output: null, cost_usd: 0 }, now);

    assert.equal(span.latency_ms, 0);
  });

  await t.test("an error span keeps its error code", () => {
    const now = traceSteppingNow([traceStartTime, "2026-12-01T18:00:00.250Z"]);

    const span = finishSpan(traceOpenDraftSpan(now), { status: "error", output: null, cost_usd: 0, error_code: "connector_call_failed" }, now);

    assert.equal(span.status, "error");
    assert.equal(span.error_code, "connector_call_failed");
    assert.equal(span.latency_ms, 250);
  });
});

// T36 · R21 · E26
test("inputs hash ignores key order", () => {
  const firstHash = hashInputs({ b: 1, a: [{ d: 2, c: 3 }] });
  const secondHash = hashInputs({ a: [{ c: 3, d: 2 }], b: 1 });

  assert.match(firstHash, /^[0-9a-f]{64}$/);
  assert.equal(firstHash, secondHash);
  assert.equal(hashInputs({}), traceSha256("{}"));
  assert.equal(hashInputs({ b: 1, a: 2 }), traceSha256('{"a":2,"b":1}'));
  assert.notEqual(hashInputs({ a: 1 }), hashInputs({ a: 2 }));
});

// T37 · R22 · E24
test("large or unserializable outputs are replaced by a marker", async (t) => {
  await t.test("a 70000-byte output becomes a truncation marker", () => {
    const output = { text: "x".repeat(70000) };
    const outputJson = JSON.stringify(output);

    const span = finishSpan(traceOpenDraftSpan(traceFixedNow), { status: "ok", output, cost_usd: 0 }, traceFixedNow);

    assert.equal(spanOutputMaxBytes, 65536);
    assert.deepEqual(span.output, { truncated: true, bytes: Buffer.byteLength(outputJson, "utf8"), sha256: traceSha256(outputJson) });
  });

  await t.test("a BigInt output becomes an unserializable marker", () => {
    const span = finishSpan(traceOpenDraftSpan(traceFixedNow), { status: "ok", output: { n: 1n }, cost_usd: 0 }, traceFixedNow);

    assert.deepEqual(span.output, { unserializable: true });
  });
});

// T38 · R22 · E23
test("invalid cost or status is refused", async (t) => {
  const badCosts = [-1, Number.NaN, Number.POSITIVE_INFINITY];
  for (const badCost of badCosts) {
    await t.test(`cost ${String(badCost)}`, () => {
      assert.throws(() => finishSpan(traceOpenDraftSpan(traceFixedNow), { status: "ok", output: null, cost_usd: badCost }, traceFixedNow), traceIsTraceError("cost_usd"));
    });
  }

  await t.test('status "done"', () => {
    assert.throws(() => finishSpan(traceOpenDraftSpan(traceFixedNow), { status: "done" as any, output: null, cost_usd: 0 }, traceFixedNow), traceIsTraceError("status"));
  });
});

// T39 · R23
test("spans append to the run trace and read back", () => {
  const stateFolder = traceNewStateFolder();
  const tracePath = runTracePath(stateFolder, traceRunId);
  const secondSpan = { ...traceExampleSpan(), node_id: "publish", status: "skipped", output: null };

  appendSpan(tracePath, traceExampleSpan());
  appendSpan(tracePath, secondSpan);

  assert.equal(tracePath, join(stateFolder, "runs", traceRunId, "trace.jsonl"));
  const lines = readFileSync(tracePath, "utf8").split("\n");
  assert.equal(lines.length, 3, "two lines, each ending in a newline");
  assert.deepEqual(JSON.parse(lines[0]), traceExampleSpan());
  assert.deepEqual(readTrace(tracePath), [traceExampleSpan(), secondSpan]);
  assert.deepEqual(readTrace(runTracePath(traceNewStateFolder(), traceRunId)), []);
});

// T40 · R24
test("the run record is written atomically and read back", () => {
  const stateFolder = traceNewStateFolder();
  const recordPath = runRecordPath(stateFolder, traceRunId);
  const finishedRecord = { ...traceExampleRunRecord(), status: "succeeded", finished_at: "2026-12-01T18:05:00.000Z" };

  const missingRecord = readRunRecord(recordPath);
  writeRunRecord(recordPath, traceExampleRunRecord());
  const firstRead = readRunRecord(recordPath);
  writeRunRecord(recordPath, finishedRecord);
  const secondRead = readRunRecord(recordPath);

  assert.equal(recordPath, join(stateFolder, "runs", traceRunId, "run.json"));
  assert.equal(missingRecord, undefined);
  assert.deepEqual(firstRead, traceExampleRunRecord());
  assert.deepEqual(secondRead, finishedRecord);
  assert.deepEqual(readdirSync(dirname(recordPath)).filter((name) => name.endsWith(".tmp")), []);

  assert.throws(() => writeRunRecord(recordPath, { ...traceExampleRunRecord(), status: "done" }), traceIsTraceError("status"));
  assert.deepEqual(readRunRecord(recordPath), finishedRecord, "a refused record changes nothing");
});

// T61 · D08 · finder EC10: trace and run record readers refuse an unknown schema_version
test("trace and run record readers refuse an unknown schema_version", () => {
  const stateFolder = traceNewStateFolder();
  const tracePath = runTracePath(stateFolder, traceRunId);
  const recordPath = runRecordPath(stateFolder, traceRunId);
  mkdirSync(dirname(tracePath), { recursive: true });
  writeFileSync(tracePath, `${JSON.stringify({ ...traceExampleSpan(), schema_version: 2 })}\n`);
  writeFileSync(recordPath, JSON.stringify({ ...traceExampleRunRecord(), schema_version: 2 }));

  assert.throws(() => readTrace(tracePath), traceIsRuntimeFileError("unsupported_version"));
  assert.throws(() => readRunRecord(recordPath), traceIsRuntimeFileError("unsupported_version"));
});

// T65 · R05 · finder EC12: an invalid now in tracing
test("an invalid now stops startSpan and finishSpan", () => {
  const invalidNow = () => new Date("x");

  assert.throws(() => traceOpenDraftSpan(invalidNow), RangeError);
  assert.throws(() => finishSpan(traceOpenDraftSpan(traceFixedNow), { status: "ok", output: null, cost_usd: 0 }, invalidNow), RangeError);
});

// T81 · R22 · finder EC36: the size limit counts UTF-8 bytes at the boundary; error_code is stored as given
test("the output size limit counts UTF-8 bytes at the boundary", async (t) => {
  await t.test("exactly 65536 bytes is kept", () => {
    const output = "x".repeat(65534);
    assert.equal(Buffer.byteLength(JSON.stringify(output), "utf8"), 65536);

    const span = finishSpan(traceOpenDraftSpan(traceFixedNow), { status: "ok", output, cost_usd: 0 }, traceFixedNow);

    assert.equal(span.output, output);
  });

  await t.test("65537 bytes is truncated", () => {
    const output = "x".repeat(65535);

    const span = finishSpan(traceOpenDraftSpan(traceFixedNow), { status: "ok", output, cost_usd: 0 }, traceFixedNow);

    assert.deepEqual(span.output, { truncated: true, bytes: 65537, sha256: traceSha256(JSON.stringify(output)) });
  });

  await t.test("a multibyte output is measured in bytes not characters", () => {
    const output = "é".repeat(40000);
    const outputJson = JSON.stringify(output);
    assert.ok(outputJson.length < 65536);

    const span = finishSpan(traceOpenDraftSpan(traceFixedNow), { status: "ok", output, cost_usd: 0 }, traceFixedNow);

    assert.deepEqual(span.output, { truncated: true, bytes: Buffer.byteLength(outputJson, "utf8"), sha256: traceSha256(outputJson) });
  });

  // review F07: error_code belongs to a span with status error only.
  for (const status of ["ok", "skipped"] as const) {
    await t.test(`a leftover error_code is dropped from a span with status ${status}`, () => {
      const span = finishSpan(traceOpenDraftSpan(traceFixedNow), { status, output: null, cost_usd: 0, error_code: "connector_call_failed" }, traceFixedNow);

      assert.equal(span.status, status);
      assert.equal(Object.hasOwn(span, "error_code"), false);
    });
  }
});

// T82 · R04, R22, R24 · finder EC37: spans and run records with bad ids or fields
test("spans and run records with bad ids or fields are refused", async (t) => {
  await t.test("startSpan checks ids and version", () => {
    assert.throws(() => startSpan({ run_id: "../../etc", node_id: "draft", version: "v1.2.0", inputs: {} }, traceFixedNow), traceIsRuntimeFileError("invalid_run_id"));
    assert.throws(() => startSpan({ run_id: traceRunId, node_id: "Draft", version: "v1.2.0", inputs: {} }, traceFixedNow), traceIsRuntimeFileError("invalid_node_id"));
    assert.throws(() => startSpan({ run_id: traceRunId, node_id: "draft", version: "  ", inputs: {} }, traceFixedNow), traceIsTraceError("version"));
  });

  const badRecords = [
    { name: "a blank version", record: { ...traceExampleRunRecord(), version: " " }, matcher: traceIsTraceError("version") },
    { name: "an unknown mode", record: { ...traceExampleRunRecord(), mode: "deploy" }, matcher: traceIsTraceError("mode") },
    { name: "finished before it started", record: { ...traceExampleRunRecord(), status: "failed", finished_at: "2026-12-01T17:00:00.000Z" }, matcher: traceIsTraceError("finished_at") },
    { name: "a traversal run id", record: { ...traceExampleRunRecord(), run_id: "../../etc" }, matcher: traceIsRuntimeFileError("invalid_run_id") },
  ];
  for (const badRecord of badRecords) {
    await t.test(`run record with ${badRecord.name}`, () => {
      const recordPath = runRecordPath(traceNewStateFolder(), traceRunId);

      assert.throws(() => writeRunRecord(recordPath, badRecord.record), badRecord.matcher);

      assert.equal(existsSync(recordPath), false);
    });
  }
});
