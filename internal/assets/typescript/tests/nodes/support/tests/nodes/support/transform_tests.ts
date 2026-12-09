// transform_tests.ts is the L1 suite of a transform node (spec S39 R14, R15): one test per fixture case, and a
// seeded property test that the body is deterministic, leaves its inputs alone and returns a schema-valid output.

import assert from "node:assert/strict";
import { test } from "node:test";
import { isDeepStrictEqual } from "node:util";

import { createSeededRandom, seedFromText } from "../../../src/runtime/retry.ts";
import {
  createTemporaryStateDirectory,
  createTestContext,
  expectAssertsHold,
  loadCaseFile,
  randomFromSchema,
  testProjectDirectory,
  unsupportedAssertMessages,
  validateAgainstSchema,
} from "./node_test_kit.ts";
import type { NodeModule, NodeTestPlan } from "./node_test_kit.ts";

// describeTransformNode registers every test of one transform node.
export function describeTransformNode(plan: NodeTestPlan, nodeModule: NodeModule, schemas: Record<string, Record<string, unknown>>): void {
  for (const message of unsupportedAssertMessages(plan.asserts)) {
    test(`assert: ${message}`, () => {
      assert.fail(message);
    });
  }
  for (const fixture of plan.fixtures) {
    test(`case: ${fixture.name}`, async () => {
      const { inputs, expected } = loadCaseFile(testProjectDirectory, fixture);
      const testContext = createTestContext(nodeModule.definition, { mode: "simulate" });

      const output = await nodeModule.run(testContext.context, inputs);

      if (expected !== null) {
        assert.deepEqual(output, expected, `the output of ${fixture.path} must equal its "expected"`);
      }
      expectAssertsHold(plan.asserts, output, fixture.path);
    });
  }
  const outputSchemaName = nodeModule.definition.output_schema;
  const outputSchema = outputSchemaName === undefined ? undefined : schemas[outputSchemaName];
  test("property: deterministic, pure, schema-valid", async () => {
    await checkProperties(plan, nodeModule, outputSchema);
  });
}

// randomInputs builds one random value per input from its bound schema, in the plan's input order.
function randomInputs(plan: NodeTestPlan, random: () => number): Record<string, unknown> {
  const inputs: Record<string, unknown> = {};
  for (const [inputName, schema] of Object.entries(plan.input_schemas)) {
    inputs[inputName] = randomFromSchema(schema, random);
  }
  return inputs;
}

// checkProperties runs the body property_runs times on seeded random inputs. Each run calls the body twice (the
// second time on a deep copy) and fails, naming the seed, the run and the inputs, when the outputs differ, the
// inputs changed, or the output breaks the output schema (R15).
async function checkProperties(plan: NodeTestPlan, nodeModule: NodeModule, outputSchema: Record<string, unknown> | undefined): Promise<void> {
  const seed = seedFromText(plan.node_id);
  const random = createSeededRandom(seed);
  const stateDirectory = createTemporaryStateDirectory();
  for (let run = 1; run <= plan.property_runs; run += 1) {
    const inputs = randomInputs(plan, random);
    const inputsText = JSON.stringify(inputs);
    const failure = (reason: string): string => `property run ${run} of ${plan.property_runs} (seed ${seed}) failed: ${reason}; inputs: ${inputsText}`;
    const first = createTestContext(nodeModule.definition, { mode: "simulate", stateDirectory });
    const firstOutput = await nodeModule.run(first.context, inputs);
    if (JSON.stringify(inputs) !== inputsText) {
      assert.fail(failure("the body changed its inputs"));
    }
    const second = createTestContext(nodeModule.definition, { mode: "simulate", stateDirectory });
    const secondOutput = await nodeModule.run(second.context, JSON.parse(inputsText));
    if (!isDeepStrictEqual(firstOutput, secondOutput)) {
      assert.fail(failure(`a second call gave another output (${JSON.stringify(firstOutput)} then ${JSON.stringify(secondOutput)})`));
    }
    const problems = outputSchema === undefined ? [] : validateAgainstSchema(firstOutput, outputSchema);
    if (problems.length > 0) {
      assert.fail(failure(`the output does not match the output schema: ${problems.join("; ")}`));
    }
  }
}
