// transform_tests.ts is the L1 suite of a transform node (spec S39 R14, R15): one test per fixture case, and a
// seeded property test that the body is deterministic, leaves its inputs alone and returns a schema-valid output.

import assert from "node:assert/strict";
import { test } from "node:test";
import { isDeepStrictEqual } from "node:util";

import { givesItsOwnFields } from "../../../src/forge/output_shape.ts";
import { isJsonObject } from "../../../src/runtime/ledger.ts";
import { createSeededRandom, seedFromText } from "../../../src/runtime/retry.ts";
import {
  createTemporaryStateDirectory,
  createTestContext,
  describeError,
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
  let checkedOutputs = 0;
  test("property: deterministic, pure, schema-valid", async () => {
    checkedOutputs = await checkProperties(plan, nodeModule, outputSchema);
  });
  if (mayRefuseRandomText(plan, nodeModule)) {
    test("property: gives an output for a random text", (testCase) => {
      if (checkedOutputs === 0) {
        testCase.skip("no random text gave an output that could be checked; check this step in a run with real data");
      }
    });
  }
}

// mayRefuseRandomText reports whether a step is the design's own code and reads a text. Only the design knows what the
// text must look like (JSON, for example), so the code may stop on a random one.
function mayRefuseRandomText(plan: NodeTestPlan, nodeModule: NodeModule): boolean {
  return nodeModule.definition.block === "code.custom" && Object.values(plan.input_schemas).some(holdsText);
}

// holdsText reports whether a value of this schema can hold a text, at any depth.
function holdsText(schema: unknown): boolean {
  if (!isJsonObject(schema) || schema.type === undefined || schema.type === "string") {
    return true;
  }
  if (schema.type === "array") {
    return holdsText(schema.items);
  }
  return isJsonObject(schema.properties) && Object.values(schema.properties).some(holdsText);
}

// textsIn lists every text in a value, at any depth.
function textsIn(value: unknown): string[] {
  if (typeof value === "string") {
    return [value];
  }
  return typeof value === "object" && value !== null ? Object.values(value).flatMap(textsIn) : [];
}

// isJSONText reports whether a random text is JSON by accident.
function isJSONText(text: string): boolean {
  try {
    JSON.parse(text);
    return true;
  } catch {
    return false;
  }
}

// runOrRefuse runs the body and gives its output, or the error text when the step may refuse the inputs.
async function runOrRefuse(nodeModule: NodeModule, stateDirectory: string, inputs: Record<string, unknown>, mayRefuse: boolean): Promise<{ output?: unknown; refusal?: string }> {
  const testContext = createTestContext(nodeModule.definition, { mode: "simulate", stateDirectory });
  try {
    return { output: await nodeModule.run(testContext.context, inputs) };
  } catch (error) {
    const usesUnknownName = error instanceof Error && error.name === "ReferenceError";
    if (!mayRefuse || usesUnknownName) {
      throw error;
    }
    return { refusal: describeError(error) };
  }
}

// anyList is the schema of a list of texts.
const anyList = { type: "array", items: { type: "string" } };

// readsListAsText reports whether a text.format step gets its list as a JSON text, such as the body of a web page.
function readsListAsText(nodeModule: NodeModule, schema: Record<string, unknown> | null): boolean {
  return nodeModule.definition.block === "text.format" && schema?.type === "string";
}

// randomInputs builds one random value per input from its bound schema, in the plan's input order.
function randomInputs(plan: NodeTestPlan, nodeModule: NodeModule, random: () => number): Record<string, unknown> {
  const inputs: Record<string, unknown> = {};
  for (const [inputName, schema] of Object.entries(plan.input_schemas)) {
    inputs[inputName] = readsListAsText(nodeModule, schema) ? JSON.stringify(randomFromSchema(anyList, random)) : randomFromSchema(schema, random);
  }
  return inputs;
}

// checkProperties runs the body property_runs times on seeded random inputs. Each run calls the body twice (the
// second time on a deep copy) and fails, naming the seed, the run and the inputs, when the outputs differ, the
// inputs changed, or the output breaks the output schema (R15). It returns the number of outputs it checked: a run that
// mayRefuseRandomText allows to stop has none, but it must stop the same way twice. Inputs without any text, such as an
// empty list, must always give an output.
async function checkProperties(plan: NodeTestPlan, nodeModule: NodeModule, outputSchema: Record<string, unknown> | undefined): Promise<number> {
  const mayRefuseText = mayRefuseRandomText(plan, nodeModule);
  let checkedOutputs = 0;
  const seed = seedFromText(plan.node_id);
  const random = createSeededRandom(seed);
  const stateDirectory = createTemporaryStateDirectory();
  for (let run = 1; run <= plan.property_runs; run += 1) {
    const inputs = randomInputs(plan, nodeModule, random);
    const texts = textsIn(inputs);
    const mayRefuse = mayRefuseText && texts.length > 0;
    const inputsText = JSON.stringify(inputs);
    const failure = (reason: string): string => `property run ${run} of ${plan.property_runs} (seed ${seed}) failed: ${reason}; inputs: ${inputsText}`;
    const first = await runOrRefuse(nodeModule, stateDirectory, inputs, mayRefuse);
    if (JSON.stringify(inputs) !== inputsText) {
      assert.fail(failure("the body changed its inputs"));
    }
    const second = await runOrRefuse(nodeModule, stateDirectory, JSON.parse(inputsText), mayRefuse);
    if (!isDeepStrictEqual(first, second)) {
      assert.fail(failure(`a second call gave another output (${JSON.stringify(first.refusal ?? first.output)} then ${JSON.stringify(second.refusal ?? second.output)})`));
    }
    // Code that reads JSON takes a text such as "9" for real data of another shape, so its output says nothing.
    if (first.refusal !== undefined || (mayRefuse && texts.some(isJSONText))) {
      continue;
    }
    checkedOutputs += 1;
    const problems = outputSchema === undefined ? [] : validateAgainstSchema(first.output, outputSchema, givesItsOwnFields(nodeModule.definition));
    if (problems.length > 0) {
      assert.fail(failure(`the output does not match the output schema: ${problems.join("; ")}`));
    }
  }
  return checkedOutputs;
}
