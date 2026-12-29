// action_block_tests.ts is the L1 suite of an action step made from a block that calls no connector: the three blocks
// that read the web, file.write and log.write. A read gets its answer from the test, so no test touches the network;
// a write goes to the temporary state folder of the test. email.send calls a connector, so action_tests.ts tests it.

import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";

import type { NodeContextOptions, NodeDefinition } from "../../../src/forge/node_context.ts";
import { resolveSettings, sandboxFilePath } from "../../../src/runtime/blocks.ts";
import { isJsonObject } from "../../../src/runtime/ledger.ts";
import { createTestContext, expectAssertsHold, expectWorkflowError, sampleFromSchema, sampleText, validateAgainstSchema } from "./node_test_kit.ts";
import type { NodeModule, NodeTestPlan, TestContext } from "./node_test_kit.ts";

// Schema is one JSON Schema of the workflow.
type Schema = Record<string, unknown>;

// readBlocks are the blocks that read the web.
const readBlocks = ["http.read", "http.read_each", "feed.read"];

// publicAddress is what every host name resolves to in a test; no test connects to it.
const publicAddress = "93.184.215.14";

// sampleFeedLink is the link of the one entry of the sample feed.
const sampleFeedLink = "https://example.com/news/1";

// describeActionBlockNode registers every test of one action step made from a block without a connector.
export function describeActionBlockNode(plan: NodeTestPlan, nodeModule: NodeModule, outputSchema: Schema | undefined): void {
  const block = nodeModule.definition.block ?? "";
  if (plan.fixtures.length > 0) {
    test("recordings: need a connector", () => {
      assert.fail(`block ${block} calls no connector, so a recorded fixture cannot be replayed; remove verify.fixtures of step ${plan.node_id}`);
    });
  }
  if (readBlocks.includes(block)) {
    describeRead(plan, nodeModule, outputSchema);
    return;
  }
  if (block === "file.write") {
    describeFileWrite(plan, nodeModule, outputSchema);
    return;
  }
  if (block === "log.write") {
    describeLogWrite(plan, nodeModule, outputSchema);
    return;
  }
  test(`block ${block} has a step test`, () => {
    assert.fail(`Forge has no step test for the action block ${block}`);
  });
}

// expectGoodOutput checks an output against the step's schema and its asserts. A block may give more fields than the
// design names.
function expectGoodOutput(plan: NodeTestPlan, output: unknown, outputSchema: Schema | undefined): void {
  if (outputSchema !== undefined) {
    assert.deepEqual(validateAgainstSchema(output, outputSchema, true), [], "the output must match the output schema");
  }
  expectAssertsHold(plan.asserts.filter((planAssert) => planAssert.problem === ""), output, "the step's test run");
}

// describeRead checks one good read and one failed read.
function describeRead(plan: NodeTestPlan, nodeModule: NodeModule, outputSchema: Schema | undefined): void {
  const definition = nodeModule.definition;
  test("contract: reads its address", async () => {
    const readAddresses: string[] = [];
    const answer = sampleWebAnswer(definition, outputSchema);
    const testContext = createReadContext(definition, async (url) => {
      readAddresses.push(url);
      return answer;
    });

    const output = await nodeModule.run(testContext.context, readInputs(definition, testContext));

    assert.deepEqual(readAddresses, [expectedAddress(definition, testContext)], "the step must read its own address once");
    expectAnswerIsPassedOn(definition, output, answer.body);
    expectGoodOutput(plan, output, outputSchema);
  });

  test("error path: the address cannot be read", async () => {
    const testContext = createReadContext(definition, async () => {
      throw new Error("the connection was refused");
    });

    const run = nodeModule.run(testContext.context, readInputs(definition, testContext));

    await expectWorkflowError(run, "fetch_failed", "a failed read");
  });
}

// expectAnswerIsPassedOn checks that the output holds what the web address answered.
function expectAnswerIsPassedOn(definition: NodeDefinition, output: unknown, body: string): void {
  if (definition.block === "http.read") {
    assert.equal((output as Record<string, unknown>).body, body, "the output must hold the text the address answered");
    return;
  }
  const items = (output as { items: unknown[] }).items;
  if (definition.block === "feed.read") {
    const links = items.map((item) => (item as Record<string, unknown>).link);
    assert.deepEqual(links, [sampleFeedLink], "the output must hold the one entry of the feed");
    return;
  }
  const answer = readsPlainText(definition) ? body : JSON.parse(body);
  assert.deepEqual(items, [answer], "the output must hold the answer of each address");
}

// readsPlainText reports whether an http.read_each step keeps its answers as texts.
function readsPlainText(definition: NodeDefinition): boolean {
  return (definition.settings as Record<string, unknown> | undefined)?.response === "text";
}

// createReadContext is a test context whose reads are answered by the test.
function createReadContext(definition: NodeDefinition, fetchText: NonNullable<NodeContextOptions["fetchText"]>): TestContext {
  return createTestContext(definition, { mode: "simulate", fetchText, resolveHost: () => [publicAddress] });
}

// readInputs are the step's inputs; http.read_each gets a list with one plain value, which fills any placeholder.
function readInputs(definition: NodeDefinition, testContext: TestContext): Record<string, unknown> {
  return definition.block === "http.read_each" ? { items: ["1"] } : testContext.inputs;
}

// expectedAddress is the url setting as the web sees it, with the item's value in its placeholder.
function expectedAddress(definition: NodeDefinition, testContext: TestContext): string {
  const url = String(settingsOf(definition, testContext).url);
  return new URL(definition.block === "http.read_each" ? url.replace(/\{[^{}]*\}/, "1") : url).toString();
}

// settingsOf are the step's settings with the sample outputs of earlier steps filled in.
function settingsOf(definition: NodeDefinition, testContext: TestContext): Record<string, unknown> {
  return resolveSettings(definition.settings ?? {}, testContext.context) as Record<string, unknown>;
}

// sampleWebAnswer is a web answer that fits the step's output schema.
function sampleWebAnswer(definition: NodeDefinition, outputSchema: Schema | undefined): { status: number; headers: unknown; body: string } {
  if (definition.block === "http.read") {
    const headers = isJsonObject(fieldSchema(outputSchema, "headers")) ? sampleFromSchema(fieldSchema(outputSchema, "headers")) : {};
    return { status: 200, headers, body: sampleText(fieldSchema(outputSchema, "body") ?? {}) };
  }
  const itemSchema = fieldSchema(outputSchema, "items")?.items as Schema | undefined;
  if (definition.block === "feed.read") {
    return { status: 200, headers: { "content-type": "application/rss+xml" }, body: sampleFeed(itemSchema) };
  }
  const body = readsPlainText(definition) ? sampleText(itemSchema ?? {}) : JSON.stringify(sampleFromSchema(itemSchema));
  return { status: 200, headers: {}, body };
}

// sampleFeed is an RSS feed with one entry.
function sampleFeed(itemSchema: Schema | undefined): string {
  const title = sampleText(fieldSchema(itemSchema, "title") ?? {}).replace(/&/g, "&amp;").replace(/</g, "&lt;");
  return `<?xml version="1.0"?><rss version="2.0"><channel><item><title>${title}</title>` +
    `<link>${sampleFeedLink}</link>` + "<pubDate>Mon, 04 Jan 2027 09:00:00 GMT</pubDate></item></channel></rss>";
}

// fieldSchema is the schema of one field of an object schema, or undefined when the schema does not name it.
function fieldSchema(schema: Schema | undefined, field: string): Schema | undefined {
  const properties = schema?.properties;
  return isJsonObject(properties) ? (properties[field] as Schema | undefined) : undefined;
}

// describeFileWrite checks that the text reaches the file, that a test never writes the real path, and that a second
// run does not write an overwritten file differently.
function describeFileWrite(plan: NodeTestPlan, nodeModule: NodeModule, outputSchema: Schema | undefined): void {
  test("contract: writes its text to the sandbox file", async () => {
    const testContext = createTestContext(nodeModule.definition, { mode: "simulate" });
    const settings = settingsOf(nodeModule.definition, testContext);

    const output = await nodeModule.run(testContext.context, testContext.inputs);

    const sandboxFile = sandboxFilePath(testContext.context, String(settings.path), plan.node_id);
    assert.ok(existsSync(sandboxFile), "the step must write its file inside the sandbox of the run");
    assert.equal(readFileSync(sandboxFile, "utf8"), testContext.inputs.text, "the file must hold the step's text");
    assert.equal((output as Record<string, unknown>).sandboxed, true, "a test must never write the real path");
    expectGoodOutput(plan, output, outputSchema);
    if (settings.mode !== "append") {
      await nodeModule.run(testContext.context, testContext.inputs);
      assert.equal(readFileSync(sandboxFile, "utf8"), testContext.inputs.text, "a second run must leave the same file");
    }
  });
}

// describeLogWrite checks that one run adds one line with the step's message.
function describeLogWrite(plan: NodeTestPlan, nodeModule: NodeModule, outputSchema: Schema | undefined): void {
  test("contract: adds one line to the log", async () => {
    const testContext = createTestContext(nodeModule.definition, { mode: "simulate" });
    const message = String(settingsOf(nodeModule.definition, testContext).message).trim().split(/\s+/).join(" ");

    const output = await nodeModule.run(testContext.context, testContext.inputs);

    const lines = readFileSync(join(testContext.stateDirectory, "logs", "failures.log"), "utf8").trimEnd().split("\n");
    assert.equal(lines.length, 1, `one run must add one line, got ${lines.length}`);
    assert.ok(lines[0].includes(` ${plan.node_id} log.write `) && lines[0].endsWith(message), `the line must hold the step and its message, got ${lines[0]}`);
    expectGoodOutput(plan, output, outputSchema);
  });
}
