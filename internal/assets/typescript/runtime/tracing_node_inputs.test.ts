// Tests of the node input records of spec S79 §4.1: in simulate mode the runtime records each node's input in a
// judge-only folder (.forge/judge/sim-inputs/<simulation run>/<fire run>/inputs.jsonl), and the trace stays as S27 wrote it.
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

import {
  appendNodeInput,
  appendSpan,
  buildNodeInputRecord,
  finishSpan,
  hashInputs,
  nodeInputMaxBytes,
  nodeInputsPathForSharedTrace,
  nodeInputsPathForTrace,
  readNodeInputs,
  readTrace,
  runRecordPath,
  runTracePath,
  startSpan,
  TraceError,
  writeRunRecord,
} from "./tracing.ts";
import type { NodeInputRecord, Span } from "./tracing.ts";

const nodeInputsSimulationRunId = "run-20261130T000000-a1b2c3";
const nodeInputsFireRunId = "run-20261204T130000-77ab01";
const nodeInputsStartTime = "2026-12-04T13:00:00.000Z";

const nodeInputsTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-node-inputs-"));
after(() => {
  rmSync(nodeInputsTemporaryRoot, { recursive: true, force: true });
});

let nodeInputsFolderCounter = 0;

// nodeInputsNewForgeFolder returns a fresh, empty <project>/.forge folder for one test.
function nodeInputsNewForgeFolder(): string {
  nodeInputsFolderCounter += 1;
  const forgeFolder = join(nodeInputsTemporaryRoot, `project-${nodeInputsFolderCounter}`, ".forge");
  mkdirSync(forgeFolder, { recursive: true });
  return forgeFolder;
}

// nodeInputsFixedNow always returns the start time.
function nodeInputsFixedNow(): Date {
  return new Date(nodeInputsStartTime);
}

// nodeInputsSimulationFolder is <forge>/sim/<simulation run id>, the state folder of one simulation.
function nodeInputsSimulationFolder(forgeFolder: string): string {
  return join(forgeFolder, "sim", nodeInputsSimulationRunId);
}

// nodeInputsTracePath is <forge>/sim/<simulation run>/runs/<fire run>/trace.jsonl.
function nodeInputsTracePath(forgeFolder: string): string {
  return runTracePath(nodeInputsSimulationFolder(forgeFolder), nodeInputsFireRunId);
}

// nodeInputsJudgePath is <forge>/judge/sim-inputs/<simulation run>/<fire run>/inputs.jsonl.
function nodeInputsJudgePath(forgeFolder: string): string {
  return join(forgeFolder, "judge", "sim-inputs", nodeInputsSimulationRunId, nodeInputsFireRunId, "inputs.jsonl");
}

// nodeInputsWriteRunRecord writes run.json beside a trace with the given mode.
function nodeInputsWriteRunRecord(tracePath: string, mode: "live" | "simulate"): void {
  writeRunRecord(join(dirname(tracePath), "run.json"), {
    schema_version: 1,
    run_id: nodeInputsFireRunId,
    version: "v1.2.0",
    spec_hash: "9f2c".padEnd(64, "0"),
    mode,
    status: "running",
    started_at: nodeInputsStartTime,
  });
}

// nodeInputsDraftInputs are the inputs of the draft node in the §4.1 example.
function nodeInputsDraftInputs(): Record<string, unknown> {
  return { row: { row_id: "r9", text: "Our release-day meme", link: "https://example.com/r9", status: "queued" } };
}

// nodeInputsDraftSpan runs startSpan and finishSpan for draft with the given inputs and status.
function nodeInputsDraftSpan(inputs: unknown, status: "ok" | "skipped" = "ok"): Span {
  const openSpan = startSpan({ run_id: nodeInputsFireRunId, node_id: "draft", version: "v1.2.0", inputs }, nodeInputsFixedNow);
  return finishSpan(openSpan, { status, output: { text: "lol this meme is us on release day" }, cost_usd: 0 }, nodeInputsFixedNow);
}

// nodeInputsHandMadeSpan builds a span by hand, for inputs startSpan cannot hash (a BigInt, a cycle, undefined).
function nodeInputsHandMadeSpan(inputs: unknown): Span {
  return {
    schema_version: 1,
    run_id: nodeInputsFireRunId,
    node_id: "enrich",
    started_at: nodeInputsStartTime,
    latency_ms: 12,
    inputs_hash: "9e8d".padEnd(64, "0"),
    output: null,
    cost_usd: 0,
    version: "v1.2.0",
    status: "ok",
    inputs,
  } as Span;
}

// nodeInputsFilesNamed lists every file under a folder (at any depth) with the given name.
function nodeInputsFilesNamed(folder: string, fileName: string): string[] {
  if (!existsSync(folder)) {
    return [];
  }
  const entries = readdirSync(folder, { recursive: true }) as string[];
  return entries.filter((entry) => entry === fileName || entry.endsWith(`/${fileName}`));
}

// nodeInputsTraceLines returns the non-empty lines of a trace file.
function nodeInputsTraceLines(tracePath: string): string[] {
  return readFileSync(tracePath, "utf8")
    .split("\n")
    .filter((line) => line !== "");
}

// nodeInputsIsTraceError is an assert matcher for a TraceError.
function nodeInputsIsTraceError(error: unknown): boolean {
  assert.ok(error instanceof TraceError, `expected TraceError, got ${String(error)}`);
  return true;
}

// T01 · R01, R02 · E32: startSpan keeps inputs and appendSpan leaves them out of the trace, in every mode.
test("startSpan keeps inputs and appendSpan leaves them out of the trace", async (t) => {
  for (const mode of ["simulate", "live"] as const) {
    await t.test(`${mode} mode`, () => {
      const tracePath = nodeInputsTracePath(nodeInputsNewForgeFolder());
      nodeInputsWriteRunRecord(tracePath, mode);
      const inputs = nodeInputsDraftInputs();

      const openSpan = startSpan({ run_id: nodeInputsFireRunId, node_id: "draft", version: "v1.2.0", inputs }, nodeInputsFixedNow);
      const span = finishSpan(openSpan, { status: "ok", output: { text: "lol" }, cost_usd: 0.01 }, nodeInputsFixedNow);
      appendSpan(tracePath, span);

      assert.equal(openSpan.inputs, inputs, "the open span keeps the very same inputs object");
      assert.equal(span.inputs, inputs, "the finished span keeps the very same inputs object");
      assert.equal(openSpan.inputs_hash, hashInputs(inputs));
      const traceLines = nodeInputsTraceLines(tracePath);
      assert.equal(traceLines.length, 1);
      assert.equal(Object.hasOwn(JSON.parse(traceLines[0]), "inputs"), false);
      const { inputs: _keptInMemoryOnly, ...spanWithoutInputs } = span;
      assert.equal(traceLines[0], JSON.stringify({ ...spanWithoutInputs, schema_version: 1 }), "trace line bytes are S27's");
      const readSpans = readTrace(tracePath);
      assert.equal(readSpans.length, 1);
      assert.equal(Object.hasOwn(readSpans[0], "inputs"), false);
    });
  }
});

// T02 · R03 · E27, E28, E29, E36: appendSpan records inputs only in simulate mode, only for the sim trace shape.
test("appendSpan records inputs only in simulate mode", async (t) => {
  await t.test("simulate mode writes one record to the judge-only folder", () => {
    const forgeFolder = nodeInputsNewForgeFolder();
    const tracePath = nodeInputsTracePath(forgeFolder);
    nodeInputsWriteRunRecord(tracePath, "simulate");
    const inputs = nodeInputsDraftInputs();

    appendSpan(tracePath, nodeInputsDraftSpan(inputs));

    const expectedRecord: NodeInputRecord = {
      schema_version: 1,
      run_id: nodeInputsFireRunId,
      node_id: "draft",
      started_at: nodeInputsStartTime,
      inputs_hash: hashInputs(inputs),
      inputs_status: "recorded",
      inputs,
    };
    assert.deepEqual(readNodeInputs(nodeInputsJudgePath(forgeFolder)), [expectedRecord]);
    assert.equal(existsSync(join(dirname(tracePath), "inputs.jsonl")), false, "nothing beside the trace");
    assert.deepEqual(nodeInputsFilesNamed(join(forgeFolder, "sim"), "inputs.jsonl"), [], "nothing under .forge/sim");
    assert.equal(nodeInputsTraceLines(tracePath).length, 1);
  });

  const noRecordCases = [
    {
      name: "a trace path of another shape (E36)",
      tracePathOf: (forgeFolder: string) => runTracePath(join(forgeFolder, "elsewhere", nodeInputsSimulationRunId), nodeInputsFireRunId),
      mode: "simulate" as const,
      status: "ok" as const,
    },
    { name: "live mode (E27)", tracePathOf: nodeInputsTracePath, mode: "live" as const, status: "ok" as const },
    { name: "no run.json (E28)", tracePathOf: nodeInputsTracePath, mode: undefined, status: "ok" as const },
    { name: "a skipped span (E29)", tracePathOf: nodeInputsTracePath, mode: "simulate" as const, status: "skipped" as const },
  ];
  for (const noRecordCase of noRecordCases) {
    await t.test(`${noRecordCase.name} writes no input file`, () => {
      const forgeFolder = nodeInputsNewForgeFolder();
      const tracePath = noRecordCase.tracePathOf(forgeFolder);
      if (noRecordCase.mode !== undefined) {
        nodeInputsWriteRunRecord(tracePath, noRecordCase.mode);
      }

      appendSpan(tracePath, nodeInputsDraftSpan(nodeInputsDraftInputs(), noRecordCase.status));

      assert.deepEqual(nodeInputsFilesNamed(forgeFolder, "inputs.jsonl"), []);
      assert.equal(nodeInputsTraceLines(tracePath).length, 1, "the trace line is still written");
    });
  }
});

// T03 · R04 · E30, E31 (+ finder E15, E16): large inputs are truncated by UTF-8 bytes, unserializable ones are marked.
test("buildNodeInputRecord marks large and unserializable inputs", async (t) => {
  await t.test("the limit is 65536 bytes", () => {
    assert.equal(nodeInputMaxBytes, 65536);
  });

  await t.test("exactly 65536 bytes is recorded, with ids and hash copied from the span", () => {
    const inputs = "x".repeat(65534);
    assert.equal(Buffer.byteLength(JSON.stringify(inputs), "utf8"), 65536);
    const span = nodeInputsDraftSpan(inputs);

    const record = buildNodeInputRecord(span);

    assert.deepEqual(record, {
      schema_version: 1,
      run_id: span.run_id,
      node_id: span.node_id,
      started_at: span.started_at,
      inputs_hash: span.inputs_hash,
      inputs_status: "recorded",
      inputs,
    });
  });

  await t.test("70211 bytes is truncated with its byte count and no inputs (E30)", () => {
    const inputs = { text: "x".repeat(70200) };
    assert.equal(Buffer.byteLength(JSON.stringify(inputs), "utf8"), 70211);

    const record = buildNodeInputRecord(nodeInputsDraftSpan(inputs));

    assert.equal(record.inputs_status, "truncated");
    assert.equal(record.inputs_bytes, 70211);
    assert.equal(Object.hasOwn(record, "inputs"), false);
  });

  await t.test("a multibyte input is measured in bytes, not characters (finder E15)", () => {
    const inputs = "é".repeat(40000);
    const inputsJson = JSON.stringify(inputs);
    assert.ok(inputsJson.length < 65536);

    const record = buildNodeInputRecord(nodeInputsDraftSpan(inputs));

    assert.equal(record.inputs_status, "truncated");
    assert.equal(record.inputs_bytes, Buffer.byteLength(inputsJson, "utf8"));
  });

  const cyclicInputs: Record<string, unknown> = { name: "loop" };
  cyclicInputs.self = cyclicInputs;
  const unserializableCases = [
    { name: "a BigInt", inputs: { count: 1n } },
    { name: "a cycle", inputs: cyclicInputs },
    { name: "undefined", inputs: undefined },
  ];
  for (const unserializableCase of unserializableCases) {
    await t.test(`${unserializableCase.name} is unserializable (E31)`, () => {
      const span = nodeInputsHandMadeSpan(unserializableCase.inputs);

      const record = buildNodeInputRecord(span);

      assert.equal(record.inputs_status, "unserializable");
      assert.equal(Object.hasOwn(record, "inputs"), false);
      assert.equal(Object.hasOwn(record, "inputs_bytes"), false);
      assert.equal(record.inputs_hash, span.inputs_hash);
      assert.equal(record.node_id, "enrich");
    });
  }

  await t.test("a span with unserializable inputs is still appended in simulate mode (E31)", () => {
    const forgeFolder = nodeInputsNewForgeFolder();
    const tracePath = nodeInputsTracePath(forgeFolder);
    nodeInputsWriteRunRecord(tracePath, "simulate");

    appendSpan(tracePath, nodeInputsHandMadeSpan({ count: 1n }));

    assert.equal(nodeInputsTraceLines(tracePath).length, 1);
    const records = readNodeInputs(nodeInputsJudgePath(forgeFolder));
    assert.equal(records.length, 1);
    assert.equal(records[0].inputs_status, "unserializable");
  });
});

// T04 · R05: readNodeInputs returns records in file order, [] for a missing file, and refuses bad lines.
test("readNodeInputs reads records and refuses bad lines", async (t) => {
  await t.test("records come back in file order", () => {
    const inputsPath = nodeInputsJudgePath(nodeInputsNewForgeFolder());
    const firstRecord = buildNodeInputRecord(nodeInputsDraftSpan(nodeInputsDraftInputs()));
    const secondRecord = { ...firstRecord, node_id: "publish", inputs: { text: "lol" } };

    appendNodeInput(inputsPath, firstRecord);
    appendNodeInput(inputsPath, secondRecord);

    assert.deepEqual(readNodeInputs(inputsPath), [firstRecord, secondRecord]);
    assert.equal(readFileSync(inputsPath, "utf8").split("\n").length, 3, "two lines, each ending in a newline");
  });

  await t.test("a missing file has no records", () => {
    assert.deepEqual(readNodeInputs(nodeInputsJudgePath(nodeInputsNewForgeFolder())), []);
  });

  const badFiles = [
    { name: "a line that is not JSON", text: "{bad\n" },
    { name: "schema_version 2", text: `${JSON.stringify({ ...buildNodeInputRecord(nodeInputsDraftSpan({})), schema_version: 2 })}\n` },
  ];
  for (const badFile of badFiles) {
    await t.test(`${badFile.name} is a TraceError`, () => {
      const inputsPath = nodeInputsJudgePath(nodeInputsNewForgeFolder());
      mkdirSync(dirname(inputsPath), { recursive: true });
      writeFileSync(inputsPath, badFile.text);

      assert.throws(() => readNodeInputs(inputsPath), nodeInputsIsTraceError);
    });
  }
});

// T43 · §4.1 appendSpan order · finder E18, E19: a bad run.json or a failed input append is thrown after the trace line.
test("appendSpan throws run record and input write errors after writing the trace line", async (t) => {
  await t.test("a run.json that is not JSON is thrown and no input file is written", () => {
    const forgeFolder = nodeInputsNewForgeFolder();
    const tracePath = nodeInputsTracePath(forgeFolder);
    mkdirSync(dirname(tracePath), { recursive: true });
    writeFileSync(join(dirname(tracePath), "run.json"), "not json");

    assert.throws(() => appendSpan(tracePath, nodeInputsDraftSpan(nodeInputsDraftInputs())));

    assert.equal(nodeInputsTraceLines(tracePath).length, 1, "the trace line was written first");
    assert.deepEqual(nodeInputsFilesNamed(forgeFolder, "inputs.jsonl"), []);
  });

  await t.test("an input append that fails is thrown, never swallowed", () => {
    const forgeFolder = nodeInputsNewForgeFolder();
    const tracePath = nodeInputsTracePath(forgeFolder);
    nodeInputsWriteRunRecord(tracePath, "simulate");
    mkdirSync(nodeInputsJudgePath(forgeFolder), { recursive: true }); // a folder where the file should be

    assert.throws(() => appendSpan(tracePath, nodeInputsDraftSpan(nodeInputsDraftInputs())));

    assert.equal(nodeInputsTraceLines(tracePath).length, 1, "the trace line was written first");
  });
});

// T44 · §4.1 nodeInputsPathForTrace · finder E22, E23: the path is derived by folder position only, and any
// other shape gives undefined.
test("nodeInputsPathForTrace maps only the simulation trace shape", async (t) => {
  const mappedCases = [
    {
      name: "a project folder with a space",
      tracePath: `/tmp/my project/.forge/sim/${nodeInputsSimulationRunId}/runs/${nodeInputsFireRunId}/trace.jsonl`,
      expected: `/tmp/my project/.forge/judge/sim-inputs/${nodeInputsSimulationRunId}/${nodeInputsFireRunId}/inputs.jsonl`,
    },
    {
      name: "a forge folder with another name (position only)",
      tracePath: `/srv/state/sim/${nodeInputsSimulationRunId}/runs/${nodeInputsFireRunId}/trace.jsonl`,
      expected: `/srv/state/judge/sim-inputs/${nodeInputsSimulationRunId}/${nodeInputsFireRunId}/inputs.jsonl`,
    },
  ];
  for (const mappedCase of mappedCases) {
    await t.test(mappedCase.name, () => {
      assert.equal(nodeInputsPathForTrace(mappedCase.tracePath), mappedCase.expected);
    });
  }

  const refusedPaths = [
    `/srv/.forge/runs/${nodeInputsFireRunId}/trace.jsonl`,
    `/srv/.forge/sim/${nodeInputsSimulationRunId}/fires/${nodeInputsFireRunId}/trace.jsonl`,
    `/srv/.forge/simulations/${nodeInputsSimulationRunId}/runs/${nodeInputsFireRunId}/trace.jsonl`,
    `runs/${nodeInputsFireRunId}/trace.jsonl`,
    `${nodeInputsFireRunId}/trace.jsonl`,
  ];
  for (const refusedPath of refusedPaths) {
    await t.test(`refuses ${refusedPath}`, () => {
      assert.equal(nodeInputsPathForTrace(refusedPath), undefined);
    });
  }
});

// nodeInputsSharedTracePath is <forge>/sim/<simulation run>/trace.jsonl, the trace every fire of a simulation shares
// when S34's simulation_adapter.ts runs the workflow.
function nodeInputsSharedTracePath(forgeFolder: string): string {
  return join(nodeInputsSimulationFolder(forgeFolder), "trace.jsonl");
}

// nodeInputsWriteFireRunRecord writes <forge>/sim/<simulation run>/runs/<fire run>/run.json with the given mode, as
// S34's runWorkflowOnce does in a simulation.
function nodeInputsWriteFireRunRecord(forgeFolder: string, mode: "live" | "simulate"): void {
  writeRunRecord(runRecordPath(nodeInputsSimulationFolder(forgeFolder), nodeInputsFireRunId), {
    schema_version: 1,
    run_id: nodeInputsFireRunId,
    version: "v1.2.0",
    spec_hash: "9f2c".padEnd(64, "0"),
    mode,
    status: "running",
    started_at: nodeInputsStartTime,
  });
}

// T44b · R03 · D18 · review F01: the shared simulation trace <forge>/sim/<run>/trace.jsonl, with run.json in
// runs/<fire>/, records inputs in the judge-only folder of the span's fire; every other case writes nothing.
test("appendSpan records inputs for the shared simulation trace", async (t) => {
  await t.test("simulate mode writes one record to the judge-only folder of the fire", () => {
    const forgeFolder = nodeInputsNewForgeFolder();
    const tracePath = nodeInputsSharedTracePath(forgeFolder);
    nodeInputsWriteFireRunRecord(forgeFolder, "simulate");
    const inputs = nodeInputsDraftInputs();

    appendSpan(tracePath, nodeInputsDraftSpan(inputs));

    const records = readNodeInputs(nodeInputsJudgePath(forgeFolder));
    assert.deepEqual(
      records.map((record) => [record.run_id, record.node_id, record.inputs_status]),
      [[nodeInputsFireRunId, "draft", "recorded"]],
    );
    assert.deepEqual(records[0].inputs, inputs);
    assert.deepEqual(nodeInputsFilesNamed(join(forgeFolder, "sim"), "inputs.jsonl"), [], "nothing under .forge/sim");
    assert.equal(nodeInputsTraceLines(tracePath).length, 1);
  });

  const noRecordCases = [
    { name: "live mode", mode: "live" as const, status: "ok" as const },
    { name: "no run.json for the fire", mode: undefined, status: "ok" as const },
    { name: "a skipped span", mode: "simulate" as const, status: "skipped" as const },
  ];
  for (const noRecordCase of noRecordCases) {
    await t.test(`${noRecordCase.name} writes no input file`, () => {
      const forgeFolder = nodeInputsNewForgeFolder();
      const tracePath = nodeInputsSharedTracePath(forgeFolder);
      if (noRecordCase.mode !== undefined) {
        nodeInputsWriteFireRunRecord(forgeFolder, noRecordCase.mode);
      }

      appendSpan(tracePath, nodeInputsDraftSpan(nodeInputsDraftInputs(), noRecordCase.status));

      assert.deepEqual(nodeInputsFilesNamed(forgeFolder, "inputs.jsonl"), []);
      assert.equal(nodeInputsTraceLines(tracePath).length, 1, "the trace line is still written");
    });
  }

  await t.test("nodeInputsPathForSharedTrace maps only <forge>/sim/<run>/trace.jsonl", () => {
    assert.equal(
      nodeInputsPathForSharedTrace(`/tmp/my project/.forge/sim/${nodeInputsSimulationRunId}/trace.jsonl`, nodeInputsFireRunId),
      `/tmp/my project/.forge/judge/sim-inputs/${nodeInputsSimulationRunId}/${nodeInputsFireRunId}/inputs.jsonl`,
    );
    const refusedCases = [
      { tracePath: `/srv/.forge/runs/${nodeInputsSimulationRunId}/trace.jsonl`, fireRunId: nodeInputsFireRunId },
      { tracePath: `/srv/.forge/sim/${nodeInputsSimulationRunId}/other.jsonl`, fireRunId: nodeInputsFireRunId },
      { tracePath: `/srv/.forge/sim/not-a-run/trace.jsonl`, fireRunId: nodeInputsFireRunId },
      { tracePath: `/srv/.forge/sim/${nodeInputsSimulationRunId}/trace.jsonl`, fireRunId: "../escape" },
      { tracePath: "trace.jsonl", fireRunId: nodeInputsFireRunId },
    ];
    for (const refusedCase of refusedCases) {
      assert.equal(nodeInputsPathForSharedTrace(refusedCase.tracePath, refusedCase.fireRunId), undefined, refusedCase.tracePath);
    }
  });
});
