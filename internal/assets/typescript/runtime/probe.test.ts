import { after, test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { ConnectorCallError, ConnectorConfigurationError } from "./connector_client.ts";
import { EffectGate, EffectGateError } from "./effect_gate.ts";
import { ConnectorError, TimeoutError } from "./errors.ts";
import {
  classifyProbeError,
  createProbeConnectorRegistry,
  overallProbeStatus,
  parseProbeArguments,
  probeReportSchemaVersion,
  ProbeUsageError,
  runProbeMain,
  runReadProbe,
  selectProbeTargets,
} from "./probe.ts";
// Spec S77 §4.2: the live read probe runtime.

// WorkflowError has the shape of S34's harness error (project/src/forge/workflow_errors.ts) that resolveInputs throws
// (missing_input) and loadLiveConnectors throws (connector_not_configured). Runtime files, tests included, import only
// "./" and "node:" modules, and probe.ts never imports src/ files, so the probe must recognise it by its code.
class WorkflowError extends Error {
  readonly code: string;
  readonly nodeId: string;

  constructor(code: string, nodeId: string, message: string) {
    super(message);
    this.name = "WorkflowError";
    this.code = code;
    this.nodeId = nodeId;
  }
}

const probeTestRunId = "run-20261209T100000-0a1b2c";
const probeTestFixedTime = "2026-12-09T10:00:00.000Z";
const probeTestSpecHash = "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3";
const probeTestVersion = "spec-9f2c41aa07be";
const probeTestProjectDirectory = "/projects/x-poster";
const probeTestFakeKey = "sk-ant-FAKE-0000-NOT-A-REAL-KEY-0000";
const probeTestOutputMarker = "LARGEOUTPUTMARKER";

const probeTestTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-probe-"));
after(() => {
  rmSync(probeTestTemporaryRoot, { recursive: true, force: true });
});

// probeTestFixedNow is the clock of every probe in this file unless a test needs another.
function probeTestFixedNow(): Date {
  return new Date(probeTestFixedTime);
}

// probeTestNode builds one node definition in the shape of S34's NodeDefinition subset.
function probeTestNode(id: string, kind: string, effects: string, extra: Record<string, unknown> = {}): { definition: any } {
  return { definition: { id, kind, effects, inputs: {}, ...extra } };
}

// probeTestWorkflow is a small x-posting workflow: a trigger, two reads (B reads A's output), an llm, two writes and an
// action with effects none that still names a connector.
function probeTestWorkflow(): any {
  return {
    specHash: probeTestSpecHash,
    version: probeTestVersion,
    order: ["start", "next_post", "draft", "fetch_mentions", "publish", "record", "counter"],
    nodes: {
      start: probeTestNode("start", "trigger", "none"),
      next_post: probeTestNode("next_post", "action", "read", { connector: "sheets", operation: "read_rows", inputs: { since: { node: "start", field: "fired_at" } } }),
      draft: probeTestNode("draft", "llm", "none", { inputs: { row: { node: "next_post" } } }),
      fetch_mentions: probeTestNode("fetch_mentions", "action", "read", { connector: "x", operation: "list_mentions", inputs: { row: { node: "next_post", field: "row_id" } } }),
      publish: probeTestNode("publish", "action", "external_write", { connector: "x", operation: "create_post", inputs: { text: { node: "draft", field: "text" } } }),
      record: probeTestNode("record", "action", "write", { connector: "sheets", operation: "update_row" }),
      counter: probeTestNode("counter", "action", "none", { connector: "sheets", operation: "count_rows" }),
    },
  };
}

// probeTestWriteOnlyWorkflow has no read node at all (E04).
function probeTestWriteOnlyWorkflow(): any {
  return {
    specHash: probeTestSpecHash,
    version: probeTestVersion,
    order: ["start", "publish"],
    nodes: {
      start: probeTestNode("start", "trigger", "none"),
      publish: probeTestNode("publish", "action", "external_write", { connector: "x", operation: "create_post" }),
    },
  };
}

// probeTestResolveInputs mirrors S34's resolveInputs: an input whose node has no output is WorkflowError missing_input.
function probeTestResolveInputs(definition: any, outputs: Map<string, unknown>): Record<string, unknown> {
  const inputs: Record<string, unknown> = {};
  for (const [inputName, binding] of Object.entries(definition.inputs as Record<string, { node: string; field?: string }>)) {
    if (!outputs.has(binding.node)) {
      throw new WorkflowError("missing_input", definition.id, `node ${definition.id} needs the output of ${binding.node}`);
    }
    const output = outputs.get(binding.node) as Record<string, unknown>;
    if (binding.field === undefined) {
      inputs[inputName] = output;
      continue;
    }
    if (output === null || typeof output !== "object" || !(binding.field in output)) {
      throw new WorkflowError("missing_input", definition.id, `node ${definition.id} needs field ${binding.field}`);
    }
    inputs[inputName] = output[binding.field];
  }
  return inputs;
}

// probeTestCallMapped awaits the operation, like S34's callMapped for errors that are already runtime errors.
async function probeTestCallMapped(operation: () => Promise<unknown>): Promise<unknown> {
  return await operation();
}

// ProbeTestCall is one call that reached an inner client.
interface ProbeTestCall {
  connector: string;
  operation: string;
  input: unknown;
  options: unknown;
}

// ProbeTestSource is a fake ConnectorSource that records gets, calls and closes.
interface ProbeTestSource {
  get(name: string): Promise<any>;
  getCalls: string[];
  calls: ProbeTestCall[];
  closes: string[];
}

// probeTestSource answers each connector.operation with the given function; a missing answer throws a test error.
// getFailures makes get(name) reject; closeFailures makes close() of that client throw the given value.
function probeTestSource(
  answers: Record<string, (input: unknown) => unknown>,
  getFailures: Record<string, unknown> = {},
  closeFailures: Record<string, unknown> = {},
): ProbeTestSource {
  const source: ProbeTestSource = {
    getCalls: [],
    calls: [],
    closes: [],
    get: async (name: string) => {
      source.getCalls.push(name);
      if (name in getFailures) {
        throw getFailures[name];
      }
      return {
        name,
        call: async (operation: string, input: unknown, options?: unknown) => {
          source.calls.push({ connector: name, operation, input, options });
          const answer = answers[`${name}.${operation}`];
          if (answer === undefined) {
            throw new Error(`test: no answer for ${name}.${operation}`);
          }
          return answer(input);
        },
        close: async () => {
          source.closes.push(name);
          if (name in closeFailures) {
            throw closeFailures[name];
          }
        },
      };
    },
  };
  return source;
}

// probeTestHappyAnswers answers both reads; next_post returns a large, token-shaped output (E29).
function probeTestHappyAnswers(): Record<string, (input: unknown) => unknown> {
  return {
    "sheets.read_rows": () => ({ row_id: "r-1", text: `${probeTestOutputMarker} ${probeTestFakeKey} ${"x".repeat(100_000)}` }),
    "x.list_mentions": () => ({ mentions: [`${probeTestOutputMarker} mention`] }),
  };
}

// probeTestGate is a probe gate.
function probeTestGate(): EffectGate {
  return new EffectGate({ mode: "probe", now: probeTestFixedNow });
}

// probeTestOptions builds runReadProbe options over a fake source for the given node ids.
function probeTestOptions(workflow: any, source: ProbeTestSource, overrides: Record<string, unknown> = {}, nodeIds: string[] = []): any {
  const targets = selectProbeTargets(workflow, nodeIds);
  return {
    runId: probeTestRunId,
    targets,
    registry: createProbeConnectorRegistry(source, targets, probeTestGate(), probeTestRunId),
    now: probeTestFixedNow,
    resolveInputs: probeTestResolveInputs,
    callMapped: probeTestCallMapped,
    ...overrides,
  };
}

// probeTestNodeStatuses maps node id to status for a report.
function probeTestNodeStatuses(report: any): Record<string, string> {
  const statuses: Record<string, string> = {};
  for (const node of report.nodes) {
    statuses[node.node_id] = node.status;
  }
  return statuses;
}

// probeTestNodeResult finds one node of a report.
function probeTestNodeResult(report: any, nodeId: string): any {
  const found = report.nodes.find((node: any) => node.node_id === nodeId);
  assert.ok(found !== undefined, `expected node ${nodeId} in ${JSON.stringify(report.nodes)}`);
  return found;
}

// probeTestIsUsageError returns an assert matcher for ProbeUsageError with one of the given reasons.
function probeTestIsUsageError(...reasons: string[]): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof ProbeUsageError, `expected ProbeUsageError, got ${String(error)}`);
    assert.equal((error as any).code, "probe_usage");
    assert.ok(reasons.includes((error as any).reason), `expected reason ${reasons.join(" or ")}, got ${(error as any).reason}`);
    return true;
  };
}

// probeTestMainDependencies builds runProbeMain dependencies over a fake source; output and errors are collected.
function probeTestMainDependencies(source: ProbeTestSource, overrides: Record<string, unknown> = {}): any {
  const dependencies: any = {
    projectDirectory: probeTestProjectDirectory,
    loadedFrom: [] as Array<{ directory: string; version: string }>,
    output: [] as string[],
    errors: [] as string[],
    loadConnectors: (directory: string, version: string) => {
      dependencies.loadedFrom.push({ directory, version });
      return source;
    },
    resolveInputs: probeTestResolveInputs,
    callMapped: probeTestCallMapped,
    now: probeTestFixedNow,
    writeOutput: (line: string) => {
      dependencies.output.push(line);
    },
    writeError: (line: string) => {
      dependencies.errors.push(line);
    },
    ...overrides,
  };
  return dependencies;
}

// T03 · R04 · E05, E06 (finder E05 empty order, E06 blank connector or operation, E08 order, E28 uppercase id)
test("selectProbeTargets keeps read action nodes in order and refuses bad node ids", async (t) => {
  const selections: Array<{ name: string; workflow: any; nodeIds: string[]; want: string[] }> = [
    { name: "mixed kinds: only action reads with a connector", workflow: probeTestWorkflow(), nodeIds: [], want: ["next_post", "fetch_mentions"] },
    { name: "one requested read", workflow: probeTestWorkflow(), nodeIds: ["fetch_mentions"], want: ["fetch_mentions"] },
    { name: "finder E08 requested out of order comes back in workflow order", workflow: probeTestWorkflow(), nodeIds: ["fetch_mentions", "next_post"], want: ["next_post", "fetch_mentions"] },
    { name: "a workflow with only writes has no target", workflow: probeTestWriteOnlyWorkflow(), nodeIds: [], want: [] },
    { name: "finder E05 an empty order has no target", workflow: { ...probeTestWorkflow(), order: [] }, nodeIds: [], want: [] },
  ];
  for (const selection of selections) {
    await t.test(selection.name, () => {
      const targets = selectProbeTargets(selection.workflow, selection.nodeIds);

      assert.deepEqual(targets.map((target: any) => target.id), selection.want);
    });
  }

  await t.test("finder E06 a read with a blank connector or operation is no target", () => {
    const workflow = probeTestWorkflow();
    workflow.nodes.next_post.definition.connector = "   ";
    workflow.nodes.fetch_mentions.definition.operation = "";

    const targets = selectProbeTargets(workflow, []);

    assert.deepEqual(targets, []);
  });

  await t.test("finder E06 a read with no connector at all is no target", () => {
    const workflow = probeTestWorkflow();
    delete workflow.nodes.next_post.definition.connector;

    const targets = selectProbeTargets(workflow, []);

    assert.deepEqual(targets.map((target: any) => target.id), ["fetch_mentions"]);
  });

  const refusals: Array<{ name: string; nodeIds: string[]; reason: string }> = [
    { name: "E06 an unknown node", nodeIds: ["ghost"], reason: "unknown_node" },
    { name: "finder E28 an uppercase id", nodeIds: ["Next_post"], reason: "unknown_node" },
    { name: "E06 a node listed twice", nodeIds: ["next_post", "next_post"], reason: "duplicate_node" },
    { name: "E05 an external_write node", nodeIds: ["publish"], reason: "not_a_read_node" },
    { name: "a write node", nodeIds: ["record"], reason: "not_a_read_node" },
    { name: "an llm node", nodeIds: ["draft"], reason: "not_a_read_node" },
    { name: "a trigger node", nodeIds: ["start"], reason: "not_a_read_node" },
    { name: "effects none with a connector", nodeIds: ["counter"], reason: "not_a_read_node" },
  ];
  for (const refusal of refusals) {
    await t.test(`${refusal.name} is ${refusal.reason}`, () => {
      assert.throws(() => selectProbeTargets(probeTestWorkflow(), refusal.nodeIds), probeTestIsUsageError(refusal.reason));
    });
  }
});

// T04 · R05 · E11 (finder E20 pair matching, E21 closeAll edge cases, E22 shared client)
test("the probe registry forwards allowed reads and sends everything else to the gate", async (t) => {
  const workflow = probeTestWorkflow();
  const targets = selectProbeTargets(workflow, []);

  await t.test("a live or simulate gate is gate_not_probe", () => {
    const liveGate = new EffectGate({ mode: "live", now: probeTestFixedNow, connector: { name: "x", call: async () => ({}), close: async () => {} } });
    const simulateGate = new EffectGate({ mode: "simulate", now: probeTestFixedNow, ledgerPath: join(probeTestTemporaryRoot, "never.jsonl") });

    assert.throws(() => createProbeConnectorRegistry(probeTestSource({}), targets, liveGate, probeTestRunId), probeTestIsUsageError("gate_not_probe"));
    assert.throws(() => createProbeConnectorRegistry(probeTestSource({}), targets, simulateGate, probeTestRunId), probeTestIsUsageError("gate_not_probe"));
  });

  await t.test("a target's own read reaches the inner client with its input", async () => {
    const source = probeTestSource({ "sheets.read_rows": (input) => ({ echoed: input }) });
    const registry = createProbeConnectorRegistry(source, targets, probeTestGate(), probeTestRunId);

    const client = await registry.get("sheets");
    const result = await client.call("read_rows", { limit: 1 });

    assert.deepEqual(result, { echoed: { limit: 1 } });
    assert.equal(source.calls.length, 1);
    assert.equal(source.calls[0].operation, "read_rows");
  });

  const refusedCalls: Array<{ name: string; connector: string; operation: string; options?: unknown }> = [
    { name: "E11 a write operation of a target connector", connector: "x", operation: "create_post" },
    { name: "finder E20 another operation of the same connector", connector: "sheets", operation: "update_row" },
    { name: "finder E20 a target's operation name on another connector", connector: "x", operation: "read_rows" },
    { name: "E11 a target read with an idempotency key", connector: "sheets", operation: "read_rows", options: { idempotencyKey: "k-1" } },
  ];
  for (const refusedCall of refusedCalls) {
    await t.test(`${refusedCall.name} is refused by the gate and never reaches the inner client`, async () => {
      const source = probeTestSource({ "sheets.read_rows": () => ({}), "sheets.update_row": () => ({}), "x.create_post": () => ({}), "x.read_rows": () => ({}) });
      const registry = createProbeConnectorRegistry(source, targets, probeTestGate(), probeTestRunId);

      const client = await registry.get(refusedCall.connector);
      const call = client.call(refusedCall.operation, { text: "hello" }, refusedCall.options as any);

      await assert.rejects(call, (error: unknown) => {
        assert.ok(error instanceof EffectGateError, `expected EffectGateError, got ${String(error)}`);
        assert.equal(error.reason, "probe_refuses_writes");
        return true;
      });
      assert.equal(source.calls.length, 0);
    });
  }

  await t.test("E22 closeAll closes each opened client once and returns no names when all close", async () => {
    const source = probeTestSource({ "sheets.read_rows": () => ({}), "x.list_mentions": () => ({}) });
    const registry = createProbeConnectorRegistry(source, targets, probeTestGate(), probeTestRunId);
    await registry.get("sheets");
    await registry.get("sheets");
    await registry.get("x");

    const failedNames = await registry.closeAll();

    assert.deepEqual(failedNames, []);
    assert.deepEqual([...source.closes].sort(), ["sheets", "x"]);
  });

  await t.test("closeAll returns the names that failed to close, even for a thrown non-Error", async () => {
    const source = probeTestSource({}, {}, { x: "close exploded", sheets: new Error(`close failed ${probeTestFakeKey}`) });
    const registry = createProbeConnectorRegistry(source, targets, probeTestGate(), probeTestRunId);
    await registry.get("sheets");
    await registry.get("x");

    const failedNames = await registry.closeAll();

    assert.deepEqual([...failedNames].sort(), ["sheets", "x"]);
    assert.ok(!JSON.stringify(failedNames).includes(probeTestFakeKey));
  });

  await t.test("finder E21 closeAll skips a connector whose client never opened", async () => {
    const source = probeTestSource({}, { sheets: new WorkflowError("connector_not_configured", "connectors", "no sheets") });
    const registry = createProbeConnectorRegistry(source, targets, probeTestGate(), probeTestRunId);
    await assert.rejects(registry.get("sheets"));
    await registry.get("x");

    const failedNames = await registry.closeAll();

    assert.deepEqual(failedNames, []);
    assert.deepEqual(source.closes, ["x"]);
  });
});

// T05 · R06, R09 · E29
test("runReadProbe calls each read node once and keeps outputs out of the report", async () => {
  const workflow = probeTestWorkflow();
  const source = probeTestSource(probeTestHappyAnswers());
  const workingFolder = mkdtempSync(join(probeTestTemporaryRoot, "cwd-"));
  const previousFolder = process.cwd();
  process.chdir(workingFolder);

  let report: any;
  try {
    report = await runReadProbe(workflow, probeTestOptions(workflow, source));
  } finally {
    process.chdir(previousFolder);
  }

  assert.equal(report.schema_version, probeReportSchemaVersion);
  assert.equal(report.schema_version, 1);
  assert.equal(report.run_id, probeTestRunId);
  assert.equal(report.spec_hash, probeTestSpecHash);
  assert.equal(report.version, probeTestVersion);
  assert.equal(report.status, "passed");
  assert.deepEqual(Object.keys(report).sort(), ["nodes", "run_id", "schema_version", "spec_hash", "status", "version"]);
  assert.deepEqual(source.calls.map((call) => `${call.connector}.${call.operation}`), ["sheets.read_rows", "x.list_mentions"]);
  assert.deepEqual(source.calls[0].input, { since: probeTestFixedTime }, "the trigger is seeded with fired_at");
  assert.deepEqual(source.calls[1].input, { row: "r-1" }, "the chained input reaches node B");
  for (const node of report.nodes) {
    assert.equal(node.status, "ok");
    assert.deepEqual(Object.keys(node).sort(), ["connector", "latency_ms", "node_id", "operation", "status"]);
    assert.ok(Number.isInteger(node.latency_ms) && node.latency_ms >= 0);
  }
  assert.deepEqual(
    report.nodes.map((node: any) => [node.node_id, node.connector, node.operation]),
    [["next_post", "sheets", "read_rows"], ["fetch_mentions", "x", "list_mentions"]],
  );
  const reportText = JSON.stringify(report);
  assert.ok(!reportText.includes(probeTestOutputMarker), "outputs never reach the report");
  assert.ok(!reportText.includes(probeTestFakeKey), "a token-shaped output never reaches the report");
  assert.deepEqual(readdirSync(workingFolder), [], "the probe writes no file");
});

// T06 · R07 · E07, E09, E10, E13 (finder E12 non-Error throws, E13 status boundaries, E14 gate wins, E15 codes)
test("classifyProbeError maps errors without reading messages", async (t) => {
  const statusError = (status: unknown, code = "connector_error"): unknown => Object.assign(new Error(`failed ${probeTestFakeKey}`), { status, code });
  const gateErrorWithStatus = Object.assign(new EffectGateError("probe_refuses_writes", "refused"), { status: 401 });
  const classifications: Array<{ name: string; error: unknown; status: string; errorCode: string; httpStatus?: number }> = [
    { name: "E09 401", error: new ConnectorError({ connector: "x", operation: "list_mentions", status: 401 }), status: "auth_failed", errorCode: "unauthorized", httpStatus: 401 },
    { name: "E09 403", error: new ConnectorError({ connector: "x", operation: "list_mentions", status: 403 }), status: "scope_missing", errorCode: "unauthorized", httpStatus: 403 },
    { name: "E09 429", error: new ConnectorError({ connector: "x", operation: "list_mentions", status: 429 }), status: "error", errorCode: "connector_error", httpStatus: 429 },
    { name: "E09 500", error: new ConnectorError({ connector: "x", operation: "list_mentions", status: 500 }), status: "error", errorCode: "connector_error", httpStatus: 500 },
    { name: "E09 timeout", error: new TimeoutError({ connector: "x", operation: "list_mentions" }), status: "error", errorCode: "timeout" },
    { name: "E10 MCP isError", error: new ConnectorCallError({ connector: "x", operation: "list_mentions", kind: "tool_error" }), status: "error", errorCode: "connector_call_failed" },
    { name: "E07 missing_input", error: new WorkflowError("missing_input", "fetch_mentions", "needs next_post"), status: "skipped", errorCode: "missing_input" },
    { name: "E12 connector_not_configured", error: new WorkflowError("connector_not_configured", "connectors", "no x"), status: "error", errorCode: "connector_not_configured" },
    { name: "E13 sdk_missing", error: new ConnectorConfigurationError("sdk_missing", "the MCP client package is not installed"), status: "error", errorCode: "connector_not_configured" },
    { name: "EffectGateError", error: new EffectGateError("probe_refuses_writes", "refused"), status: "write_refused", errorCode: "effect_gate_refused" },
    { name: "finder E14 a gate error with status 401 is still write_refused", error: gateErrorWithStatus, status: "write_refused", errorCode: "effect_gate_refused" },
    { name: "code \"Bad Code\"", error: Object.assign(new Error("bad"), { code: "Bad Code" }), status: "error", errorCode: "uncaught_error" },
    { name: "a message with a fake key", error: new Error(`token ${probeTestFakeKey} rejected`), status: "error", errorCode: "uncaught_error" },
    { name: "finder E12 a thrown string", error: `boom ${probeTestFakeKey}`, status: "error", errorCode: "uncaught_error" },
    { name: "finder E12 a thrown null", error: null, status: "error", errorCode: "uncaught_error" },
    { name: "finder E12 a thrown undefined", error: undefined, status: "error", errorCode: "uncaught_error" },
    { name: "finder E12 a thrown number", error: 42, status: "error", errorCode: "uncaught_error" },
    { name: "finder E12 a plain object with status 401", error: { status: 401 }, status: "auth_failed", errorCode: "uncaught_error", httpStatus: 401 },
    { name: "finder E13 status \"401\" as a string", error: statusError("401"), status: "error", errorCode: "connector_error" },
    { name: "finder E13 status 401.5", error: statusError(401.5), status: "error", errorCode: "connector_error" },
    { name: "finder E13 status 99", error: statusError(99), status: "error", errorCode: "connector_error" },
    { name: "finder E13 status 100", error: statusError(100), status: "error", errorCode: "connector_error", httpStatus: 100 },
    { name: "finder E13 status 599", error: statusError(599), status: "error", errorCode: "connector_error", httpStatus: 599 },
    { name: "finder E13 status 600", error: statusError(600), status: "error", errorCode: "connector_error" },
    { name: "finder E15 a 64-character code", error: statusError(500, "a".repeat(64)), status: "error", errorCode: "a".repeat(64), httpStatus: 500 },
    { name: "finder E15 a 65-character code", error: statusError(500, "a".repeat(65)), status: "error", errorCode: "uncaught_error", httpStatus: 500 },
    { name: "finder E15 an uppercase code", error: statusError(500, "Connector_error"), status: "error", errorCode: "uncaught_error", httpStatus: 500 },
    { name: "finder E15 a unicode code", error: statusError(500, "café"), status: "error", errorCode: "uncaught_error", httpStatus: 500 },
    { name: "finder E15 an empty code", error: statusError(500, ""), status: "error", errorCode: "uncaught_error", httpStatus: 500 },
    { name: "finder E15 a code starting with a digit", error: statusError(500, "1abc"), status: "error", errorCode: "uncaught_error", httpStatus: 500 },
    { name: "finder E15 a numeric code", error: statusError(500, 7 as any), status: "error", errorCode: "uncaught_error", httpStatus: 500 },
  ];
  for (const classification of classifications) {
    await t.test(classification.name, () => {
      const result = classifyProbeError(classification.error);

      assert.equal(result.status, classification.status);
      assert.equal(result.error_code, classification.errorCode);
      if (!classification.name.startsWith("finder E14")) {
        assert.equal(result.http_status, classification.httpStatus);
      }
      for (const key of Object.keys(result)) {
        assert.ok(["status", "error_code", "http_status"].includes(key), `unexpected key ${key}`);
      }
      assert.ok(!JSON.stringify(result).includes(probeTestFakeKey), "the message is never used");
    });
  }

  await t.test("an error whose message getter throws is still classified", () => {
    const hostile = new Error("x");
    Object.defineProperty(hostile, "message", {
      get() {
        throw new Error("the message must never be read");
      },
    });

    const result = classifyProbeError(hostile);

    assert.equal(result.status, "error");
    assert.equal(result.error_code, "uncaught_error");
  });
});

// T07 · R08 · D05
test("overallProbeStatus never treats unknown as a pass", async (t) => {
  const node = (status: string): any => ({ node_id: "n", connector: "c", operation: "o", status, latency_ms: 0 });
  const cases: Array<{ name: string; statuses: string[]; want: string }> = [
    { name: "empty", statuses: [], want: "no_read_nodes" },
    { name: "ok + skipped", statuses: ["ok", "skipped"], want: "incomplete" },
    { name: "skipped only", statuses: ["skipped"], want: "incomplete" },
    { name: "ok + error", statuses: ["ok", "error"], want: "failed" },
    { name: "skipped + auth_failed", statuses: ["skipped", "auth_failed"], want: "failed" },
    { name: "scope_missing + skipped", statuses: ["scope_missing", "skipped"], want: "failed" },
    { name: "write_refused", statuses: ["write_refused"], want: "failed" },
    { name: "all ok", statuses: ["ok", "ok"], want: "passed" },
  ];
  for (const testCase of cases) {
    await t.test(testCase.name, () => {
      assert.equal(overallProbeStatus(testCase.statuses.map(node)), testCase.want);
    });
  }
});

// T08 · R10, R11 · E04
test("runProbeMain prints one report line and returns the documented exit codes", async (t) => {
  await t.test("passed is exit 0 with one JSON line and the project folder as connectors folder", async () => {
    const source = probeTestSource(probeTestHappyAnswers());
    const dependencies = probeTestMainDependencies(source);

    const exitCode = await runProbeMain(["--run-id", probeTestRunId], probeTestWorkflow(), dependencies);

    assert.equal(exitCode, 0);
    assert.equal(dependencies.output.length, 1);
    assert.ok(!dependencies.output[0].includes("\n"), "the report is one line");
    const report = JSON.parse(dependencies.output[0]);
    assert.equal(report.status, "passed");
    assert.equal(report.run_id, probeTestRunId);
    assert.deepEqual(dependencies.errors, []);
    assert.deepEqual(dependencies.loadedFrom, [{ directory: probeTestProjectDirectory, version: probeTestVersion }]);
    assert.deepEqual([...source.closes].sort(), ["sheets", "x"], "every opened client is closed");
  });

  await t.test("loadConnectors gets --connectors-from", async () => {
    const source = probeTestSource(probeTestHappyAnswers());
    const dependencies = probeTestMainDependencies(source);

    const exitCode = await runProbeMain(["--run-id", probeTestRunId, "--connectors-from", "/live/x poster"], probeTestWorkflow(), dependencies);

    assert.equal(exitCode, 0);
    assert.deepEqual(dependencies.loadedFrom, [{ directory: "/live/x poster", version: probeTestVersion }]);
  });

  await t.test("--node limits the probe to that read", async () => {
    const source = probeTestSource(probeTestHappyAnswers());
    const dependencies = probeTestMainDependencies(source);

    const exitCode = await runProbeMain(["--run-id", probeTestRunId, "--node", "next_post"], probeTestWorkflow(), dependencies);

    assert.equal(exitCode, 0);
    assert.deepEqual(JSON.parse(dependencies.output[0]).nodes.map((node: any) => node.node_id), ["next_post"]);
    assert.deepEqual(source.calls.map((call) => call.operation), ["read_rows"]);
  });

  await t.test("failed is exit 1 with one JSON line", async () => {
    const source = probeTestSource({
      "sheets.read_rows": () => {
        throw new ConnectorError({ connector: "sheets", operation: "read_rows", status: 403 });
      },
    });
    const dependencies = probeTestMainDependencies(source);

    const exitCode = await runProbeMain(["--run-id", probeTestRunId], probeTestWorkflow(), dependencies);

    assert.equal(exitCode, 1);
    assert.equal(dependencies.output.length, 1);
    assert.equal(JSON.parse(dependencies.output[0]).status, "failed");
  });

  await t.test("E04 no read node is exit 1 with nodes []", async () => {
    const dependencies = probeTestMainDependencies(probeTestSource({}));

    const exitCode = await runProbeMain(["--run-id", probeTestRunId], probeTestWriteOnlyWorkflow(), dependencies);

    assert.equal(exitCode, 1);
    const report = JSON.parse(dependencies.output[0]);
    assert.equal(report.status, "no_read_nodes");
    assert.deepEqual(report.nodes, []);
  });

  const usageCases: Array<{ name: string; argv: string[] }> = [
    { name: "missing run id", argv: [] },
    { name: "a write node", argv: ["--run-id", probeTestRunId, "--node", "publish"] },
    { name: "an unknown node", argv: ["--run-id", probeTestRunId, "--node", "ghost"] },
    { name: "a relative connectors folder", argv: ["--run-id", probeTestRunId, "--connectors-from", "live"] },
  ];
  for (const usageCase of usageCases) {
    await t.test(`usage error (${usageCase.name}) is exit 2 with empty stdout`, async () => {
      const source = probeTestSource(probeTestHappyAnswers());
      const dependencies = probeTestMainDependencies(source);

      const exitCode = await runProbeMain(usageCase.argv, probeTestWorkflow(), dependencies);

      assert.equal(exitCode, 2);
      assert.deepEqual(dependencies.output, []);
      assert.equal(dependencies.errors.length, 1);
      assert.ok(dependencies.errors[0].startsWith("forge probe: "), `got ${dependencies.errors[0]}`);
      assert.equal(source.calls.length, 0);
    });
  }

  await t.test("a thrown error with a fake key is exit 1, empty stdout and only its name on stderr", async () => {
    const dependencies = probeTestMainDependencies(probeTestSource({}), {
      loadConnectors: () => {
        throw new Error(`could not start: ${probeTestFakeKey}`);
      },
    });

    const exitCode = await runProbeMain(["--run-id", probeTestRunId], probeTestWorkflow(), dependencies);

    assert.equal(exitCode, 1);
    assert.deepEqual(dependencies.output, []);
    assert.deepEqual(dependencies.errors, ["forge probe: unexpected Error"]);
  });

  await t.test("a close failure is one stderr line and keeps the exit code", async () => {
    const source = probeTestSource(probeTestHappyAnswers(), {}, { x: new Error(`close ${probeTestFakeKey}`) });
    const dependencies = probeTestMainDependencies(source);

    const exitCode = await runProbeMain(["--run-id", probeTestRunId], probeTestWorkflow(), dependencies);

    assert.equal(exitCode, 0);
    assert.equal(dependencies.output.length, 1);
    assert.deepEqual(dependencies.errors, ["forge probe: could not close connector x"]);
  });
});

// T09 · R11 (finder E26 duplicate, "=", empty and "--" values; finder E27 "~", relative and spaced folders)
test("parseProbeArguments reads run id, connectors folder and repeated nodes", async (t) => {
  await t.test("only a run id", () => {
    assert.deepEqual(parseProbeArguments(["--run-id", probeTestRunId]), { runId: probeTestRunId, connectorsFrom: undefined, nodeIds: [] });
  });

  await t.test("every flag, nodes in the order given, a folder with spaces", () => {
    const parsed = parseProbeArguments(["--node", "fetch_mentions", "--run-id", probeTestRunId, "--connectors-from", "/Users/ana/my projects/x-poster", "--node", "next_post"]);

    assert.deepEqual(parsed, { runId: probeTestRunId, connectorsFrom: "/Users/ana/my projects/x-poster", nodeIds: ["fetch_mentions", "next_post"] });
  });

  const refusals: Array<{ name: string; argv: string[]; reasons: string[] }> = [
    { name: "no arguments", argv: [], reasons: ["missing_run_id"] },
    { name: "only a node", argv: ["--node", "next_post"], reasons: ["missing_run_id"] },
    { name: "a run id that is not a run id", argv: ["--run-id", "run-1"], reasons: ["invalid_run_id"] },
    { name: "finder E26 an empty run id", argv: ["--run-id", ""], reasons: ["invalid_run_id"] },
    { name: "finder E26 a run id that is a flag", argv: ["--run-id", "--node", "next_post"], reasons: ["invalid_run_id", "missing_value", "unknown_flag"] },
    { name: "an unknown flag", argv: ["--run-id", probeTestRunId, "--verbose"], reasons: ["unknown_flag"] },
    { name: "a positional argument", argv: ["--run-id", probeTestRunId, "extra"], reasons: ["unknown_flag"] },
    { name: "finder E26 the --run-id=value form", argv: [`--run-id=${probeTestRunId}`], reasons: ["unknown_flag"] },
    { name: "a run id flag without a value", argv: ["--run-id"], reasons: ["missing_value"] },
    { name: "a node flag without a value", argv: ["--run-id", probeTestRunId, "--node"], reasons: ["missing_value"] },
    { name: "a connectors flag without a value", argv: ["--run-id", probeTestRunId, "--connectors-from"], reasons: ["missing_value"] },
    { name: "a relative connectors folder", argv: ["--run-id", probeTestRunId, "--connectors-from", "live/x-poster"], reasons: ["relative_directory"] },
    { name: "finder E27 a dot folder", argv: ["--run-id", probeTestRunId, "--connectors-from", "./x-poster"], reasons: ["relative_directory"] },
    { name: "finder E27 a tilde folder", argv: ["--run-id", probeTestRunId, "--connectors-from", "~/x-poster"], reasons: ["relative_directory"] },
    { name: "finder E26 an empty connectors folder", argv: ["--run-id", probeTestRunId, "--connectors-from", ""], reasons: ["relative_directory", "missing_value"] },
  ];
  for (const refusal of refusals) {
    await t.test(`${refusal.name} is ${refusal.reasons.join(" or ")}`, () => {
      assert.throws(() => parseProbeArguments(refusal.argv), probeTestIsUsageError(...refusal.reasons));
    });
  }

  const duplicates: Array<{ name: string; argv: string[] }> = [
    { name: "finder E26 --run-id twice", argv: ["--run-id", probeTestRunId, "--run-id", "run-20261209T100001-0a1b2d"] },
    { name: "finder E26 --connectors-from twice", argv: ["--run-id", probeTestRunId, "--connectors-from", "/a", "--connectors-from", "/b"] },
  ];
  for (const duplicate of duplicates) {
    await t.test(`${duplicate.name} is a usage error`, () => {
      assert.throws(() => parseProbeArguments(duplicate.argv), (error: unknown) => error instanceof ProbeUsageError);
    });
  }
});

// T36 · R06, R07, D01 · E07, E08, E12 (finder E09, E24): a failed or not-probed input node skips its readers, and
// every other read is still probed.
test("runReadProbe keeps probing after a failed node and skips reads that need its output", async (t) => {
  await t.test("E07 A gets 401, B that reads A is skipped, status failed", async () => {
    const workflow = probeTestWorkflow();
    const source = probeTestSource({
      "sheets.read_rows": () => {
        throw new ConnectorError({ connector: "sheets", operation: "read_rows", status: 401 });
      },
      "x.list_mentions": () => ({}),
    });

    const report = await runReadProbe(workflow, probeTestOptions(workflow, source));

    assert.deepEqual(probeTestNodeStatuses(report), { next_post: "auth_failed", fetch_mentions: "skipped" });
    assert.equal(probeTestNodeResult(report, "fetch_mentions").error_code, "missing_input");
    assert.equal(probeTestNodeResult(report, "next_post").http_status, 401);
    assert.equal(report.status, "failed");
    assert.deepEqual(source.calls.map((call) => call.operation), ["read_rows"], "B is never called");
  });

  await t.test("E08 a read whose input comes from an llm node is skipped, status incomplete", async () => {
    const workflow = probeTestWorkflow();
    workflow.nodes.fetch_mentions.definition.inputs = { draft: { node: "draft", field: "text" } };
    const source = probeTestSource(probeTestHappyAnswers());

    const report = await runReadProbe(workflow, probeTestOptions(workflow, source));

    assert.deepEqual(probeTestNodeStatuses(report), { next_post: "ok", fetch_mentions: "skipped" });
    assert.equal(report.status, "incomplete");
  });

  await t.test("finder E09 a read whose input node is a read that was not requested is skipped", async () => {
    const workflow = probeTestWorkflow();
    const source = probeTestSource(probeTestHappyAnswers());

    const report = await runReadProbe(workflow, probeTestOptions(workflow, source, {}, ["fetch_mentions"]));

    assert.deepEqual(probeTestNodeStatuses(report), { fetch_mentions: "skipped" });
    assert.equal(report.status, "incomplete");
    assert.equal(source.calls.length, 0);
  });

  await t.test("E12 a connector missing from connectors.json is error and the other read still runs", async () => {
    const workflow = probeTestWorkflow();
    workflow.nodes.fetch_mentions.definition.inputs = { since: { node: "start", field: "fired_at" } };
    const notConfigured = new WorkflowError("connector_not_configured", "connectors", "connector sheets has no command in connectors.json");
    const source = probeTestSource(probeTestHappyAnswers(), { sheets: notConfigured });

    const report = await runReadProbe(workflow, probeTestOptions(workflow, source));

    assert.deepEqual(probeTestNodeStatuses(report), { next_post: "error", fetch_mentions: "ok" });
    assert.equal(probeTestNodeResult(report, "next_post").error_code, "connector_not_configured");
    assert.equal(report.status, "failed");
    assert.deepEqual(source.calls.map((call) => call.operation), ["list_mentions"]);
  });

  await t.test("E17 429 and 500 are called once each, never retried", async () => {
    const workflow = probeTestWorkflow();
    workflow.nodes.fetch_mentions.definition.inputs = {};
    const source = probeTestSource({
      "sheets.read_rows": () => {
        throw new ConnectorError({ connector: "sheets", operation: "read_rows", status: 429, retryAfterSeconds: 1 });
      },
      "x.list_mentions": () => {
        throw new ConnectorError({ connector: "x", operation: "list_mentions", status: 500 });
      },
    });

    const report = await runReadProbe(workflow, probeTestOptions(workflow, source));

    assert.equal(source.calls.length, 2);
    assert.deepEqual(probeTestNodeStatuses(report), { next_post: "error", fetch_mentions: "error" });
  });
});

// T37 · R06 (finder E10 fixed clock, E16 latency from a clock that goes backwards)
test("runReadProbe seeds triggers from now() and records whole non-negative latencies", async (t) => {
  await t.test("finder E10 fired_at is now() as an ISO string", async () => {
    const workflow = probeTestWorkflow();
    const source = probeTestSource(probeTestHappyAnswers());
    const otherTime = "2027-01-02T03:04:05.678Z";

    await runReadProbe(workflow, probeTestOptions(workflow, source, { now: () => new Date(otherTime) }));

    assert.deepEqual(source.calls[0].input, { since: otherTime });
  });

  const clocks: Array<{ name: string; stepMilliseconds: number }> = [
    { name: "a clock that goes forward", stepMilliseconds: 250 },
    { name: "finder E16 a clock that goes backwards", stepMilliseconds: -1500 },
  ];
  for (const clock of clocks) {
    await t.test(`${clock.name} gives integer latencies of 0 or more`, async () => {
      const workflow = probeTestWorkflow();
      const source = probeTestSource(probeTestHappyAnswers());
      let current = Date.parse(probeTestFixedTime);
      const steppingNow = (): Date => {
        current += clock.stepMilliseconds;
        return new Date(current);
      };

      const report = await runReadProbe(workflow, probeTestOptions(workflow, source, { now: steppingNow }));

      for (const node of report.nodes) {
        assert.ok(Number.isInteger(node.latency_ms) && node.latency_ms >= 0, `latency ${node.latency_ms}`);
      }
    });
  }
});

// T38 · R07 (finder E11): a synchronous throw from a call or from input resolution is classified like a rejection.
test("runReadProbe treats synchronous throws like rejections", async (t) => {
  await t.test("a client call that throws synchronously", async () => {
    const workflow = probeTestWorkflow();
    workflow.nodes.fetch_mentions.definition.inputs = {};
    const targets = selectProbeTargets(workflow, []);
    const syncSource: any = {
      get: async (name: string) => ({
        name,
        call: (operation: string) => {
          if (name === "sheets") {
            throw new ConnectorError({ connector: name, operation, status: 403 });
          }
          return Promise.resolve({ mentions: [] });
        },
        close: async () => {},
      }),
    };
    const options = {
      ...probeTestOptions(workflow, probeTestSource({})),
      registry: createProbeConnectorRegistry(syncSource, targets, probeTestGate(), probeTestRunId),
      callMapped: (operation: () => Promise<unknown>) => operation(),
    };

    const report = await runReadProbe(workflow, options);

    assert.deepEqual(probeTestNodeStatuses(report), { next_post: "scope_missing", fetch_mentions: "ok" });
    assert.equal(report.status, "failed");
  });

  await t.test("resolveInputs throwing something other than WorkflowError is error uncaught_error", async () => {
    const workflow = probeTestWorkflow();
    const source = probeTestSource(probeTestHappyAnswers());
    const resolveInputs = (definition: any, outputs: Map<string, unknown>) => {
      if (definition.id === "fetch_mentions") {
        throw new TypeError(`cannot read ${probeTestFakeKey}`);
      }
      return probeTestResolveInputs(definition, outputs);
    };

    const report = await runReadProbe(workflow, probeTestOptions(workflow, source, { resolveInputs }));

    assert.deepEqual(probeTestNodeStatuses(report), { next_post: "ok", fetch_mentions: "error" });
    assert.equal(probeTestNodeResult(report, "fetch_mentions").error_code, "uncaught_error");
    assert.deepEqual(source.calls.map((call) => call.operation), ["read_rows"]);
    assert.ok(!JSON.stringify(report).includes(probeTestFakeKey));
  });
});

// T39 · R10, R11 (finder E10 invalid clock, E23 loadConnectors throws, E29 writeOutput throws): failures outside the
// node loop are exit 1 with the error name only.
test("runProbeMain returns 1 with only the error name when setup, the clock or output fails", async (t) => {
  const failures: Array<{ name: string; overrides: Record<string, unknown>; wantError: string }> = [
    {
      name: "finder E23 loadConnectors throws a WorkflowError",
      overrides: {
        loadConnectors: () => {
          throw new WorkflowError("connector_not_configured", "connectors", `bad connectors.json ${probeTestFakeKey}`);
        },
      },
      wantError: "forge probe: unexpected WorkflowError",
    },
    {
      name: "finder E10 now() returns an invalid date",
      overrides: { now: () => new Date(Number.NaN) },
      wantError: "forge probe: unexpected RangeError",
    },
    {
      name: "finder E29 writeOutput throws (EPIPE)",
      overrides: {
        writeOutput: () => {
          throw Object.assign(new Error(`write EPIPE ${probeTestFakeKey}`), { code: "EPIPE" });
        },
      },
      wantError: "forge probe: unexpected Error",
    },
  ];
  for (const failure of failures) {
    await t.test(failure.name, async () => {
      const dependencies = probeTestMainDependencies(probeTestSource(probeTestHappyAnswers()), failure.overrides);

      const exitCode = await runProbeMain(["--run-id", probeTestRunId], probeTestWorkflow(), dependencies);

      assert.equal(exitCode, 1);
      assert.deepEqual(dependencies.output, []);
      assert.deepEqual(dependencies.errors, [failure.wantError]);
    });
  }
});
