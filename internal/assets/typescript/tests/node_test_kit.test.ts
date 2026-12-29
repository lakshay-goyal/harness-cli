// node_test_kit.test.ts checks that schema samples and random strings respect the format keyword and that the
// validator refuses malformed date values.
import assert from "node:assert/strict";
import { after, test } from "node:test";
import { cpSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const testsFolder = dirname(fileURLToPath(import.meta.url));
// The source support file is embedded with the generated test templates under tests/nodes.
const supportFolder = join(testsFolder, "nodes", "support", "tests", "nodes", "support");
const typescriptAssets = resolve(testsFolder, "..");
const temporaryRoot = mkdtempSync(join(tmpdir(), "forge-node-test-kit-"));

after(() => {
  rmSync(temporaryRoot, { recursive: true, force: true });
});

// Copy the kit and the runtime into a small project tree, because the kit imports ../../../src/... paths.
function buildKitTree(): string {
  const withoutTests = (source: string): boolean => !source.endsWith(".test.ts");
  mkdirSync(join(temporaryRoot, "src"), { recursive: true });
  mkdirSync(join(temporaryRoot, "tests", "nodes", "support"), { recursive: true });
  cpSync(join(typescriptAssets, "runtime"), join(temporaryRoot, "src", "runtime"), { recursive: true, filter: withoutTests });
  cpSync(join(typescriptAssets, "project", "src", "forge"), join(temporaryRoot, "src", "forge"), { recursive: true, filter: withoutTests });
  writeFileSync(join(temporaryRoot, "src", "schemas.ts"), "export const schemas = {};\n");
  writeFileSync(join(temporaryRoot, "package.json"), '{ "type": "module" }\n');
  cpSync(join(supportFolder, "node_test_kit.ts"), join(temporaryRoot, "tests", "nodes", "support", "node_test_kit.ts"));
  cpSync(join(supportFolder, "value_rules.json"), join(temporaryRoot, "tests", "nodes", "support", "value_rules.json"));
  return temporaryRoot;
}

const kitTree = buildKitTree();
const kit: any = await import(pathToFileURL(join(kitTree, "tests", "nodes", "support", "node_test_kit.ts")).href);

// seededRandom returns a small deterministic random source for repeated checks.
function seededRandom(seed: number): () => number {
  let state = seed >>> 0;
  return () => {
    state = (state * 1664525 + 1013904223) >>> 0;
    return state / 4294967296;
  };
}

// assertValidFormat checks the format and the length bounds independently of the kit's schema validator.
function assertValidFormat(format: string, value: unknown, schema: Record<string, unknown>): void {
  assert.equal(typeof value, "string", `${format}: expected a string`);
  const text = value as string;
  const minimum = typeof schema.minLength === "number" ? schema.minLength : 0;
  const maximum = typeof schema.maxLength === "number" ? schema.maxLength : Number.POSITIVE_INFINITY;
  assert.ok(text.length >= minimum && text.length <= maximum, `${format}: ${JSON.stringify(text)} length ${text.length} outside [${minimum}, ${maximum}]`);
  if (format === "date") {
    assert.deepEqual(kit.validateAgainstSchema(text, { type: "string", format: "date" }), [], `date: ${text}`);
  } else if (format === "date-time") {
    assert.deepEqual(kit.validateAgainstSchema(text, { type: "string", format: "date-time" }), [], `date-time: ${text}`);
  } else if (format === "uri") {
    assert.doesNotThrow(() => new URL(text), `uri: ${text}`);
    assert.match(text, /^[a-z][a-z0-9+.-]*:/i, `uri: ${text}`);
  } else if (format === "email") {
    assert.match(text, /^[A-Za-z0-9]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$/, `email: ${text}`);
  }
  const pattern = schema.pattern;
  if (typeof pattern === "string") {
    assert.match(text, new RegExp(pattern), `${format}: ${text} must match ${pattern}`);
  }
}

const formatSchemas: Array<[string, Record<string, unknown>]> = [
  ["date", { type: "string", format: "date" }],
  ["date-time", { type: "string", format: "date-time" }],
  ["uri", { type: "string", format: "uri" }],
  ["email", { type: "string", format: "email" }],
];

test("sampleFromSchema gives a valid deterministic value for each format", () => {
  for (const [format, schema] of formatSchemas) {
    const first = kit.sampleFromSchema(schema);
    const second = kit.sampleFromSchema(schema);
    assert.equal(first, second, `${format}: sample must be deterministic`);
    assertValidFormat(format, first, schema);
  }
});

test("sampleFromSchema fits formats into minLength and maxLength and keeps enum first", () => {
  const bounded: Array<[string, Record<string, unknown>]> = [
    ["date-time", { type: "string", format: "date-time", minLength: 24, maxLength: 30 }],
    ["date-time", { type: "string", format: "date-time", minLength: 20, maxLength: 20 }],
    ["uri", { type: "string", format: "uri", minLength: 22, maxLength: 25 }],
    ["email", { type: "string", format: "email", minLength: 24, maxLength: 28 }],
  ];
  for (const [format, schema] of bounded) {
    assertValidFormat(format, kit.sampleFromSchema(schema), schema);
  }
  assert.equal(kit.sampleFromSchema({ type: "string", format: "date", enum: ["custom-date", "other"] }), "custom-date");
  assert.equal(kit.sampleFromSchema({ type: "string", format: "email", enum: ["first@example.com", "second@example.com"] }), "first@example.com");
});

test("randomFromSchema gives valid format values within minLength and maxLength", () => {
  for (const seed of [1, 7, 42, 12345]) {
    for (const [format, schema] of formatSchemas) {
      const value = kit.randomFromSchema(schema, seededRandom(seed));
      assertValidFormat(format, value, schema);
    }
    const boundedEmail = { type: "string", format: "email", minLength: 24, maxLength: 28 };
    const boundedUri = { type: "string", format: "uri", minLength: 20, maxLength: 30 };
    const boundedDateTime = { type: "string", format: "date-time", minLength: 24, maxLength: 32 };
    assertValidFormat("email", kit.randomFromSchema(boundedEmail, seededRandom(seed)), boundedEmail);
    assertValidFormat("uri", kit.randomFromSchema(boundedUri, seededRandom(seed)), boundedUri);
    assertValidFormat("date-time", kit.randomFromSchema(boundedDateTime, seededRandom(seed)), boundedDateTime);
  }
  assert.equal(kit.randomFromSchema({ type: "string", format: "date", enum: ["only-date"] }, seededRandom(1)), "only-date");
});

test("validateAgainstSchema refuses malformed dates and closed-object extra fields", () => {
  assert.deepEqual(kit.validateAgainstSchema("2026-02-28", { type: "string", format: "date" }), []);
  assert.notDeepEqual(kit.validateAgainstSchema("2026-02-30", { type: "string", format: "date" }), []);
  assert.deepEqual(kit.validateAgainstSchema("2026-02-28T09:30:00Z", { type: "string", format: "date-time" }), []);
  assert.notDeepEqual(kit.validateAgainstSchema("2026-02-28 09:30:00", { type: "string", format: "date-time" }), []);
  const closed = { type: "object", additionalProperties: false, properties: { name: { type: "string" } } };
  assert.deepEqual(kit.validateAgainstSchema({ name: "ok" }, closed), []);
  assert.notDeepEqual(kit.validateAgainstSchema({ name: "ok", extra: 1 }, closed), []);
});

test("only a model or a written body must keep to the fields the design names", async () => {
  const shape: any = await import(pathToFileURL(join(kitTree, "src", "forge", "output_shape.ts")).href);
  const cases: [string, string | undefined, boolean][] = [
    ["trigger", undefined, true],
    ["action", undefined, true],
    ["store", undefined, true],
    ["check", undefined, true],
    ["branch", undefined, true],
    ["human", undefined, true],
    ["llm", undefined, false],
    ["agent", undefined, false],
    ["transform", undefined, false],
    ["transform", "list.limit", true],
    ["transform", "code.custom", true],
    ["transform", "", false],
    ["llm", "text.write", false],
    ["agent", "agent.task", false],
  ];
  for (const [kind, block, expected] of cases) {
    assert.equal(shape.givesItsOwnFields({ kind, block }), expected, `${kind} ${block}`);
  }
  const closed = { type: "object", additionalProperties: false, properties: { items: { type: "array", items: { type: "object", additionalProperties: false, properties: {} } } } };
  const output = { items: [{ score: 1 }], seen_keys: [] };
  assert.equal(kit.validateAgainstSchema(output, closed).length, 2);
  assert.deepEqual(kit.validateAgainstSchema(output, closed, true), []);
});
