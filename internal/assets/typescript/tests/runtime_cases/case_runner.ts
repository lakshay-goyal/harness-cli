// case_runner.ts runs one case: it builds the product tree, starts one child process per run (case_child.ts),
// applies the "before" operations, and compares what happened with the case's "expect".

import { spawn } from "node:child_process";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, readdirSync, truncateSync, unlinkSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { expectFieldNames, formatObjectNames, operationNames, readCase } from "./case_format.ts";
import type { CaseData } from "./case_format.ts";
import { buildProductTree } from "./case_tree.ts";

const childPath = fileURLToPath(new URL("./case_child.ts", import.meta.url));
const killExitCode = 137;

// canonicalJson writes JSON with sorted keys and no spaces, the way the runtime hashes a payload.
export function canonicalJson(value: unknown): string {
  if (Array.isArray(value)) {
    return `[${value.map(canonicalJson).join(",")}]`;
  }
  if (typeof value === "object" && value !== null) {
    const entries = Object.keys(value).sort().map((key) => `${JSON.stringify(key)}:${canonicalJson((value as any)[key])}`);
    return `{${entries.join(",")}}`;
  }
  return JSON.stringify(value);
}

// sha256 returns the lowercase hex SHA-256 of text or bytes.
function sha256(content: string | Buffer): string {
  return createHash("sha256").update(content).digest("hex");
}

// RunObservation is everything the parent saw of one run.
interface RunObservation {
  killed: boolean;
  summary?: any;
  thrown?: { code: string | null; message: string };
  spans: any[];
  calls: any[];
  stderr: string;
}

// implementedOperations and implementedExpectations must list exactly what format.json lists.
export const implementedOperations = ["approve", "delete_file", "edit_approval_payload", "edit_file", "reject", "remove_approval_hash", "truncate_file", "write_file"];
export const implementedExpectations = [
  "approval_hash_valid", "approval_payload", "calls", "error_code", "failed_node", "files", "missing_outputs", "output_hashes_match_files",
  "outputs", "outputs_contain", "ran", "skipped", "span_outputs", "span_outputs_contain", "status", "throws",
];

// fillRunId puts the run's id into a path such as runs/{run_id}/outputs/x.json.
function fillRunId(path: string, runId: string): string {
  return path.replaceAll("{run_id}", runId);
}

// decideApproval writes the decision of a person into the pending approval of a node.
function decideApproval(stateDirectory: string, runId: string, nodeId: string, decision: string): void {
  const path = join(stateDirectory, "approvals", `${runId}.json`);
  const approvalFile = JSON.parse(readFileSync(path, "utf8"));
  const entry = approvalFile.entries.find((candidate: any) => candidate.node_id === nodeId);
  entry.status = decision;
  entry.decided_at = "2026-11-28T09:30:00.000Z";
  entry.decided_by = "case";
  writeFileSync(path, JSON.stringify(approvalFile, null, 2));
}

// changeApprovalEntry reads the entry of a node, lets change edit it and saves the file again.
function changeApprovalEntry(stateDirectory: string, runId: string, nodeId: string, change: (entry: any) => void): void {
  const path = join(stateDirectory, "approvals", `${runId}.json`);
  const approvalFile = JSON.parse(readFileSync(path, "utf8"));
  change(approvalFile.entries.find((candidate: any) => candidate.node_id === nodeId));
  writeFileSync(path, JSON.stringify(approvalFile, null, 2));
}

// applyOperation does one "before" operation on the state folder.
function applyOperation(operation: any, stateDirectory: string, runId: string): void {
  const path = typeof operation.path === "string" ? join(stateDirectory, fillRunId(operation.path, runId)) : "";
  if (["delete_file", "edit_file", "truncate_file"].includes(operation.op)) {
    assert.ok(existsSync(path), `before-operation ${operation.op}: ${operation.path} does not exist, the earlier run did not write it`);
  }
  if (operation.op === "approve" || operation.op === "reject") {
    decideApproval(stateDirectory, runId, operation.node, operation.op === "approve" ? "approved" : "rejected");
  } else if (operation.op === "delete_file") {
    unlinkSync(path);
  } else if (operation.op === "edit_file") {
    const text = readFileSync(path, "utf8");
    assert.ok(text.includes(operation.find), `edit_file: ${operation.path} does not hold ${operation.find}`);
    writeFileSync(path, text.replace(operation.find, operation.replace));
  } else if (operation.op === "truncate_file") {
    truncateSync(path, operation.keep_bytes);
  } else if (operation.op === "write_file") {
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, operation.text);
  } else if (operation.op === "edit_approval_payload") {
    changeApprovalEntry(stateDirectory, runId, operation.node, (entry) => {
      let target = entry.payload;
      for (const key of operation.path.slice(0, -1)) {
        target = target[key];
      }
      target[operation.path[operation.path.length - 1]] = operation.value;
    });
  } else if (operation.op === "remove_approval_hash") {
    changeApprovalEntry(stateDirectory, runId, operation.node, (entry) => {
      delete entry.payload_sha256;
    });
  } else {
    throw new Error(`unknown operation ${operation.op}`);
  }
}

// readLines returns the non-empty lines of a JSONL file, parsed; a missing file has none.
function readJsonLines(path: string): any[] {
  if (!existsSync(path)) {
    return [];
  }
  return readFileSync(path, "utf8").split("\n").filter((line) => line !== "").map((line) => JSON.parse(line));
}

// startChild starts one run in its own process and resolves with its exit code and error text.
function startChild(treeDirectory: string, caseFile: string, runIndex: number, workDirectory: string, environment: Record<string, string>): Promise<{ code: number | null; stderr: string }> {
  return new Promise((resolve) => {
    const child = spawn(process.execPath, [childPath, treeDirectory, caseFile, String(runIndex), workDirectory], { env: { ...process.env, ...environment } });
    let stderr = "";
    child.stderr.on("data", (chunk) => {
      stderr += String(chunk);
    });
    child.on("close", (code) => resolve({ code, stderr }));
  });
}

// observe collects what one finished child left behind.
function observe(exit: { code: number | null; stderr: string }, workDirectory: string, runIndex: number, runId: string, spansBefore: number): RunObservation {
  const observation: RunObservation = {
    killed: exit.code === killExitCode,
    spans: readJsonLines(join(workDirectory, "state", "runs", runId, "trace.jsonl")).slice(spansBefore),
    calls: readJsonLines(join(workDirectory, "calls.jsonl")).filter((call) => call.run === runIndex),
    stderr: exit.stderr,
  };
  if (observation.killed) {
    return observation;
  }
  const resultPath = join(workDirectory, `result-${runIndex}.json`);
  assert.ok(existsSync(resultPath), `the child of run ${runIndex} wrote no result (exit ${exit.code}): ${exit.stderr}`);
  Object.assign(observation, JSON.parse(readFileSync(resultPath, "utf8")));
  return observation;
}

// subsetEqual checks that every field of expected is in actual with the same value.
function checkSubset(actual: any, expected: any, where: string): void {
  for (const [key, value] of Object.entries(expected)) {
    assert.deepEqual(actual?.[key], value, `${where}.${key}`);
  }
}

// checkCalls compares the calls of the run with the expected list.
function checkCalls(observed: any[], expected: any[], where: string): void {
  assert.deepEqual(observed.map((call) => call.target), expected.map((call) => call.target), `${where}: the calls (stderr may say more)`);
  for (const [index, call] of expected.entries()) {
    if (call.input !== undefined) {
      assert.deepEqual(observed[index].input, call.input, `${where}: input of call ${index} ${call.target}`);
    }
    for (const text of call.input_contains ?? []) {
      assert.ok(canonicalJson(observed[index].input).includes(text), `${where}: call ${index} ${call.target} input must contain ${text}, got ${canonicalJson(observed[index].input)}`);
    }
  }
}

// checkFiles checks the "files" expectation.
function checkFiles(files: any, stateDirectory: string, runId: string, where: string): void {
  for (const [relativePath, expected] of Object.entries(files) as [string, any][]) {
    const path = join(stateDirectory, fillRunId(relativePath, runId));
    assert.equal(existsSync(path), expected.exists ?? true, `${where}: ${relativePath} exists`);
    if (!existsSync(path)) {
      continue;
    }
    const text = readFileSync(path, "utf8");
    if (expected.lines !== undefined) {
      assert.equal(text.split("\n").filter((line) => line !== "").length, expected.lines, `${where}: lines of ${relativePath}`);
    }
    for (const part of expected.contains ?? []) {
      assert.ok(text.includes(part), `${where}: ${relativePath} must contain ${part}, got ${text}`);
    }
    for (const part of expected.not_contains ?? []) {
      assert.ok(!text.includes(part), `${where}: ${relativePath} must not contain ${part}`);
    }
  }
}

// checkSpanOutputs checks span_outputs and span_outputs_contain against the spans of this process.
function checkSpanOutputs(expect: any, spans: any[], where: string): void {
  const outputOf = (nodeId: string): any => {
    const span = spans.filter((candidate) => candidate.node_id === nodeId && candidate.status === "ok").pop();
    assert.ok(span !== undefined, `${where}: step ${nodeId} has no ok span in this process`);
    return span.output;
  };
  for (const [nodeId, value] of Object.entries(expect.span_outputs ?? {})) {
    assert.deepEqual(outputOf(nodeId), value, `${where}: span output of ${nodeId}`);
  }
  for (const [nodeId, fields] of Object.entries(expect.span_outputs_contain ?? {})) {
    checkSubset(outputOf(nodeId), fields, `${where}: span output of ${nodeId}`);
  }
}

// checkOutputs checks outputs, outputs_contain, missing_outputs and output_hashes_match_files.
function checkOutputs(expect: any, stateDirectory: string, runId: string, where: string): void {
  const outputsDirectory = join(stateDirectory, "runs", runId, "outputs");
  const readOutput = (nodeId: string): any => {
    const path = join(outputsDirectory, `${nodeId}.json`);
    assert.ok(existsSync(path), `${where}: the output file runs/${runId}/outputs/${nodeId}.json was not written`);
    return JSON.parse(readFileSync(path, "utf8"));
  };
  for (const [nodeId, value] of Object.entries(expect.outputs ?? {})) {
    assert.deepEqual(readOutput(nodeId), value, `${where}: output file of ${nodeId}`);
  }
  for (const [nodeId, fields] of Object.entries(expect.outputs_contain ?? {})) {
    checkSubset(readOutput(nodeId), fields, `${where}: output file of ${nodeId}`);
  }
  for (const nodeId of expect.missing_outputs ?? []) {
    assert.ok(!existsSync(join(outputsDirectory, `${nodeId}.json`)), `${where}: ${nodeId} must have no output file`);
  }
  if (expect.output_hashes_match_files === true) {
    const hashes = JSON.parse(readFileSync(join(stateDirectory, "runs", runId, "run.json"), "utf8")).output_hashes;
    assert.ok(existsSync(outputsDirectory), `${where}: the folder runs/${runId}/outputs was not written`);
    const files = readdirSync(outputsDirectory).filter((name) => name.endsWith(".json"));
    assert.ok(files.length > 0, `${where}: there are no output files`);
    for (const name of files) {
      assert.equal(hashes?.[name.replace(/\.json$/, "")], sha256(readFileSync(join(outputsDirectory, name))), `${where}: hash of ${name} in run.json`);
    }
  }
}

// checkApprovals checks approval_payload and approval_hash_valid.
function checkApprovals(expect: any, stateDirectory: string, runId: string, where: string): void {
  const approvalFile = JSON.parse(readFileSync(join(stateDirectory, "approvals", `${runId}.json`), "utf8"));
  const entryOf = (nodeId: string): any => approvalFile.entries.find((entry: any) => entry.node_id === nodeId);
  for (const [nodeId, payload] of Object.entries(expect.approval_payload ?? {})) {
    assert.deepEqual(entryOf(nodeId).payload, payload, `${where}: approval payload of ${nodeId}`);
  }
  for (const nodeId of expect.approval_hash_valid ?? []) {
    const entry = entryOf(nodeId);
    assert.equal(entry.payload_sha256, sha256(canonicalJson(entry.payload)), `${where}: payload_sha256 of ${nodeId}`);
  }
}

// checkExpectations compares one run with its "expect".
function checkExpectations(expect: any, observation: RunObservation, stateDirectory: string, runId: string, where: string): void {
  const stderrHint = observation.stderr === "" ? "" : ` (stderr: ${observation.stderr.slice(0, 300)})`;
  const status = observation.killed ? "killed" : observation.thrown !== undefined ? "refused" : observation.summary.status;
  if (expect.status !== undefined) {
    assert.equal(status, expect.status, `${where}: status${stderrHint} ${JSON.stringify(observation.thrown ?? observation.summary ?? "")}`);
  }
  for (const field of ["failed_node", "error_code"]) {
    if (expect[field] !== undefined) {
      assert.equal(observation.summary?.[field], expect[field], `${where}: ${field}${stderrHint}`);
    }
  }
  if (expect.throws !== undefined) {
    assert.ok(observation.thrown !== undefined, `${where}: the run must be refused with ${expect.throws.code}, got ${JSON.stringify(observation.summary)}`);
    assert.equal(observation.thrown.code, expect.throws.code, `${where}: code of the refusal`);
    for (const text of expect.throws.message_contains ?? []) {
      assert.ok(observation.thrown.message.includes(text), `${where}: the refusal must name ${text}, got ${observation.thrown.message}`);
    }
  }
  const namesOf = (state: (status: string) => boolean): string[] => observation.spans.filter((span) => state(span.status)).map((span) => span.node_id);
  if (expect.ran !== undefined) {
    assert.deepEqual(namesOf((spanStatus) => spanStatus !== "skipped"), expect.ran, `${where}: steps that ran`);
  }
  if (expect.skipped !== undefined) {
    assert.deepEqual(namesOf((spanStatus) => spanStatus === "skipped"), expect.skipped, `${where}: steps skipped`);
  }
  checkSpanOutputs(expect, observation.spans, where);
  if (expect.calls !== undefined) {
    checkCalls(observation.calls, expect.calls, where);
  }
  checkFiles(expect.files ?? {}, stateDirectory, runId, where);
  checkOutputs(expect, stateDirectory, runId, where);
  if (expect.approval_payload !== undefined || expect.approval_hash_valid !== undefined) {
    checkApprovals(expect, stateDirectory, runId, where);
  }
}

// assertRunnerKnowsTheWholeFormat fails when format.json lists a field this runner does not implement.
export function assertRunnerKnowsTheWholeFormat(): void {
  assert.deepEqual([...implementedOperations].sort(), operationNames(), "operations of format.json and of case_runner.ts");
  assert.deepEqual([...implementedExpectations].sort(), expectFieldNames(), "expect fields of format.json and of case_runner.ts");
  assert.ok(formatObjectNames().length > 0);
}

// runCase runs every run of one case in the work folder and throws on the first difference.
export async function runCase(caseFile: string, workDirectory: string): Promise<void> {
  const data: CaseData = readCase(caseFile);
  mkdirSync(workDirectory, { recursive: true });
  const treeDirectory = join(workDirectory, "product");
  buildProductTree(treeDirectory, data.workflow.schemas ?? {});
  const stateDirectory = join(workDirectory, "state");
  const exits: { code: number | null; stderr: string }[] = [];
  const spansBefore: number[] = [];
  const environmentOf = (run: any): Record<string, string> => run.environment ?? {};
  if (data.parallel_runs === true) {
    const started = data.runs.map((run: any, index: number) => startChild(treeDirectory, caseFile, index, workDirectory, environmentOf(run)));
    exits.push(...(await Promise.all(started)));
    data.runs.forEach(() => spansBefore.push(0));
  } else {
    for (const [index, run] of data.runs.entries()) {
      for (const operation of run.before ?? []) {
        applyOperation(operation, stateDirectory, run.run_id);
      }
      spansBefore.push(readJsonLines(join(stateDirectory, "runs", run.run_id, "trace.jsonl")).length);
      const exit = await startChild(treeDirectory, caseFile, index, workDirectory, environmentOf(run));
      exits.push(exit);
      checkExpectations(run.expect, observe(exit, workDirectory, index, run.run_id, spansBefore[index]), stateDirectory, run.run_id, `${data.id} / ${run.name}`);
    }
    return;
  }
  for (const [index, run] of data.runs.entries()) {
    checkExpectations(run.expect, observe(exits[index], workDirectory, index, run.run_id, spansBefore[index]), stateDirectory, run.run_id, `${data.id} / ${run.name}`);
  }
}
