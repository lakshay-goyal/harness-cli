// Tests of the fake result a simulated write returns (S27 §4 simulateResult, S53 integration fix (A)).
import { after, describe, test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import type { EffectRequest } from "../effect_gate.ts";
import { buildSimulatedResult, loadOutputSchemas } from "./simulated_result.ts";
import type { OutputSchemas } from "./simulation_types.ts";

const simulatedResultTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-sim-result-"));
after(() => {
  rmSync(simulatedResultTemporaryRoot, { recursive: true, force: true });
});

const simulatedResultNow = new Date("2026-12-07T09:00:00.000Z");
const simulatedResultKey = "4f9a0c1b2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a";

// simulatedResultRequest is one write of node publish with a fixed idempotency key.
function simulatedResultRequest(nodeId: string): EffectRequest {
  return {
    run_id: "run-20261207T090000-5f0c3e",
    node_id: nodeId,
    connector: "x",
    operation: "create_post",
    effects: "external_write",
    payload: { text: "hello" },
    idempotency_key: simulatedResultKey,
  };
}

// simulatedResultExpectedId is "sim-" plus the first 12 hex characters of the sha256 of the idempotency key.
function simulatedResultExpectedId(): string {
  return `sim-${createHash("sha256").update(simulatedResultKey, "utf8").digest("hex").slice(0, 12)}`;
}

describe("buildSimulatedResult", () => {
  test("a node with an output schema gets one placeholder per declared field, plus simulated: true", () => {
    const outputSchemas: OutputSchemas = {
      publish: {
        type: "object",
        properties: {
          post_id: { type: "string" },
          posted_at: { type: "string", format: "date-time" },
          status: { type: "string", enum: ["sent", "queued"] },
          likes: { type: "integer" },
          score: { type: "number" },
          pinned: { type: "boolean" },
          tags: { type: "array", items: { type: "string" } },
          meta: { type: "object" },
        },
        required: ["post_id"],
      },
    };

    const result = buildSimulatedResult(simulatedResultRequest("publish"), outputSchemas, simulatedResultNow);

    assert.deepEqual(result, {
      post_id: simulatedResultExpectedId(),
      posted_at: "2026-12-07T09:00:00.000Z",
      status: "sent",
      likes: 0,
      score: 0,
      pinned: false,
      tags: [],
      meta: {},
      simulated: true,
    });
  });

  test("the same request always gets the same placeholders", () => {
    const outputSchemas: OutputSchemas = { publish: { type: "object", properties: { post_id: { type: "string" } } } };

    const first = buildSimulatedResult(simulatedResultRequest("publish"), outputSchemas, simulatedResultNow);
    const second = buildSimulatedResult(simulatedResultRequest("publish"), outputSchemas, simulatedResultNow);

    assert.deepEqual(first, second);
  });

  test("a node without an output schema gets only simulated: true", () => {
    const outputSchemas: OutputSchemas = { publish: { type: "object", properties: { post_id: { type: "string" } } } };

    const result = buildSimulatedResult(simulatedResultRequest("record"), outputSchemas, simulatedResultNow);

    assert.deepEqual(result, { simulated: true });
  });

  test("a schema without properties gets only simulated: true", () => {
    const outputSchemas: OutputSchemas = { publish: { type: "string" } };

    const result = buildSimulatedResult(simulatedResultRequest("publish"), outputSchemas, simulatedResultNow);

    assert.deepEqual(result, { simulated: true });
  });

  test("a field of an unknown type gets null", () => {
    const outputSchemas: OutputSchemas = { publish: { type: "object", properties: { anything: {} } } };

    const result = buildSimulatedResult(simulatedResultRequest("publish"), outputSchemas, simulatedResultNow);

    assert.deepEqual(result, { anything: null, simulated: true });
  });
});

describe("loadOutputSchemas", () => {
  test("reads each node's output schema from the generated src/workflow.ts and src/schemas.ts", async () => {
    const project = join(simulatedResultTemporaryRoot, "generated");
    mkdirSync(join(project, "src"), { recursive: true });
    writeFileSync(
      join(project, "src", "schemas.ts"),
      'export const schemas: Record<string, Record<string, unknown>> = { "PostResult": { "type": "object", "properties": { "post_id": { "type": "string" } } } };\n',
    );
    writeFileSync(
      join(project, "src", "workflow.ts"),
      "export const nodes = {\n" +
        '  publish: { definition: { id: "publish", output_schema: "PostResult" }, run: async () => ({}) },\n' +
        '  record: { definition: { id: "record" }, run: async () => ({}) },\n' +
        '  broken: { definition: { id: "broken", output_schema: "Missing" }, run: async () => ({}) },\n' +
        "};\n",
    );

    const outputSchemas = await loadOutputSchemas(project);

    assert.deepEqual(outputSchemas, { publish: { type: "object", properties: { post_id: { type: "string" } } } });
  });

  test("a project without the generated files has no output schemas", async () => {
    const project = join(simulatedResultTemporaryRoot, "empty");
    mkdirSync(project, { recursive: true });

    const outputSchemas = await loadOutputSchemas(project);

    assert.deepEqual(outputSchemas, {});
  });
});
