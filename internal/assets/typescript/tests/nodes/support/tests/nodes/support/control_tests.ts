// control_tests.ts holds the L1 suites of the store, wait and map nodes (spec S39 R20): a store remembers across a
// restart and keeps keys apart, a wait waits exactly its timeout on the virtual clock, and a map refuses a fan-out
// above the limit.

import assert from "node:assert/strict";
import { test } from "node:test";

import { resolveInputs } from "../../../src/forge/input_bindings.ts";
import { isJsonObject } from "../../../src/runtime/ledger.ts";
import { createTestContext, expectWorkflowError } from "./node_test_kit.ts";
import type { NodeModule, NodeTestPlan } from "./node_test_kit.ts";

// otherRunId is a second run id, so the store test can check that keys of another run differ.
const otherRunId = "run-20270104T100000-0a0b0d";

// smallFanOut passes a map node; largeFanOut is one item above S34's limit of 1000.
const smallFanOutSize = 2;
const largeFanOutSize = 1001;

// describeStoreNode registers the store test: seen survives a restart, and other inputs in another run are new.
export function describeStoreNode(plan: NodeTestPlan, nodeModule: NodeModule): void {
  test("store: survives restart, keys are unique", async () => {
    const first = createTestContext(nodeModule.definition, { mode: "simulate" });
    const firstOutput = await nodeModule.run(first.context, first.inputs);
    assert.equal(seenOf(firstOutput), false, `store node ${plan.node_id}: a first run must not have seen its key`);

    const restarted = createTestContext(nodeModule.definition, { mode: "simulate", stateDirectory: first.stateDirectory });
    const restartedOutput = await nodeModule.run(restarted.context, restarted.inputs);
    assert.equal(seenOf(restartedOutput), true, `store node ${plan.node_id}: the key must survive a restart`);

    const other = createTestContext(nodeModule.definition, { mode: "simulate", stateDirectory: first.stateDirectory, runId: otherRunId });
    changeSampleOutputs(other.outputs);
    const otherOutput = await nodeModule.run(other.context, resolveInputs(nodeModule.definition, other.outputs));
    assert.equal(seenOf(otherOutput), false, `store node ${plan.node_id}: other inputs in another run must give a new key`);
  });
}

// seenOf reads the seen flag a store node returns.
function seenOf(output: unknown): unknown {
  return isJsonObject(output) ? output.seen : undefined;
}

// changeSampleOutputs gives every earlier node a different sample output, so the store sees other inputs.
function changeSampleOutputs(outputs: Map<string, unknown>): void {
  for (const [nodeName, output] of outputs) {
    const changed: Record<string, unknown> = {};
    for (const [field, value] of Object.entries(output as Record<string, unknown>)) {
      changed[field] = `other-${String(value)}`;
    }
    outputs.set(nodeName, changed);
  }
}

// describeWaitNode registers the wait test: the virtual clock moves by exactly timeout_ms.
export function describeWaitNode(plan: NodeTestPlan, nodeModule: NodeModule): void {
  test("wait: honours timeout", async () => {
    const timeoutMilliseconds = nodeModule.definition.timeout_ms;
    if (typeof timeoutMilliseconds !== "number" || !(timeoutMilliseconds > 0)) {
      assert.fail(`wait node ${plan.node_id} has no timeout_ms; a wait must say how long it waits`);
    }
    const testContext = createTestContext(nodeModule.definition, { mode: "simulate" });
    const start = testContext.clock.now().getTime();

    await nodeModule.run(testContext.context, testContext.inputs);

    assert.equal(testContext.clock.now().getTime() - start, timeoutMilliseconds, `wait node ${plan.node_id} must wait exactly ${timeoutMilliseconds} ms`);
  });
}

// describeMapNode registers the map test: 2 items pass, 1001 items throw fan_out_too_large.
export function describeMapNode(plan: NodeTestPlan, nodeModule: NodeModule): void {
  test("map: fan-out is bounded", async () => {
    const small = createTestContext(nodeModule.definition, { mode: "simulate" });
    const smallItems = itemsOf(smallFanOutSize);
    const output = await nodeModule.run(small.context, { ...small.inputs, items: smallItems });
    assert.deepEqual(output, { items: smallItems }, `map node ${plan.node_id} must pass ${smallFanOutSize} items on`);

    const large = createTestContext(nodeModule.definition, { mode: "simulate" });
    await expectWorkflowError(nodeModule.run(large.context, { ...large.inputs, items: itemsOf(largeFanOutSize) }), "fan_out_too_large", `map node ${plan.node_id} with ${largeFanOutSize} items`);
  });
}

// itemsOf returns count distinct text items.
function itemsOf(count: number): string[] {
  const items: string[] = [];
  for (let index = 0; index < count; index += 1) {
    items.push(`item-${index}`);
  }
  return items;
}
