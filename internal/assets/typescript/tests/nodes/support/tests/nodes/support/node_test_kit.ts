// node_test_kit.ts holds what every generated node test shares (spec S39 §4.3–§4.6): the plan types, a test
// context on a virtual clock with fixture-only connectors, fixture loading, sample and random values from a schema,
// schema checks and assert checks. forge copies it verbatim into tests/nodes/support/ of a compiled project.
// It imports only node: built-ins and the project's own src/ files; it never loads a live connector or LLM client.

import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { after } from "node:test";
import { fileURLToPath } from "node:url";
import { isDeepStrictEqual } from "node:util";

import { VirtualClock } from "../../../src/runtime/clock.ts";
import type { FixtureConnectorClient } from "../../../src/runtime/connector_client.ts";
import { EffectGate } from "../../../src/runtime/effect_gate.ts";
import { IdempotencyStore, idempotencyStorePath } from "../../../src/runtime/idempotency_store.ts";
import { isJsonObject, simulationLedgerPath } from "../../../src/runtime/ledger.ts";
import type { LlmClient, LlmResponse } from "../../../src/runtime/llm_client.ts";
import { createNodeContext } from "../../../src/forge/node_context.ts";
import type { ConnectorRegistry, NodeContext, NodeContextOptions, NodeDefinition } from "../../../src/forge/node_context.ts";
import { resolveInputs } from "../../../src/forge/input_bindings.ts";
import { WorkflowError } from "../../../src/forge/workflow_errors.ts";

// PlanAssert is one verify.assert entry; problem is set when it is outside the `out.<path> ==|!= <literal>` grammar.
export interface PlanAssert {
  text: string;
  path: string[];
  operator: string;
  value: unknown;
  problem: string;
}

// PlanFixture is one fixture file; problem is set when the spec entry was not a safe name or path.
export interface PlanFixture {
  name: string;
  path: string;
  problem: string;
}

// PlanWindow is one window (from, until] with the fires Go's internal/cron expects.
export interface PlanWindow {
  label: string;
  from: string;
  until: string;
  expected_count: number;
  expected_first: string[];
}

// PlanTrigger is the schedule a trigger test checks.
export interface PlanTrigger {
  type: string;
  expression: string;
  time_zone: string;
  windows: PlanWindow[];
  problem: string;
}

// NodeTestPlan is the JSON forge writes into every generated test file.
export interface NodeTestPlan {
  schema_version: 1;
  node_id: string;
  kind: string;
  asserts: PlanAssert[];
  fixtures: PlanFixture[];
  mutants: PlanFixture[];
  input_schemas: Record<string, Record<string, unknown> | null>;
  property_runs: number;
  trigger: PlanTrigger | null;
}

// NodeModule is what every src/nodes/<id>/node.ts exports.
export interface NodeModule {
  definition: NodeDefinition;
  run(context: NodeContext, inputs: Record<string, unknown>): Promise<unknown>;
}

// TestContextOptions choose the mode and, when a test needs them, the run id, folder, clock, connector and gate.
export interface TestContextOptions {
  mode: "live" | "simulate";
  runId?: string;
  stateDirectory?: string;
  clock?: VirtualClock;
  connector?: FixtureConnectorClient;
  effectGate?: EffectGate;
  // fetchText and resolveHost answer the web reads of a block.
  fetchText?: NodeContextOptions["fetchText"];
  resolveHost?: NodeContextOptions["resolveHost"];
}

// TestContext is a node context plus the pieces a test checks afterwards.
export interface TestContext {
  context: NodeContext;
  clock: VirtualClock;
  stateDirectory: string;
  outputs: Map<string, unknown>;
  inputs: Record<string, unknown>;
}

// testStartInstant is when every test run starts on its virtual clock (a Monday in the reference year).
export const testStartInstant = "2027-01-04T09:00:00Z";

// testRunId is the run id of every test run.
export const testRunId = "run-20270104T090000-0a0b0c";

// testProjectDirectory is the compiled project folder: three levels above this tests/nodes/support/ file.
export const testProjectDirectory = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "..");

// temporaryFolderPrefix names every state folder a test creates.
const temporaryFolderPrefix = "forge-node-test-";

// testVersion is the workflow version every test context reports.
const testVersion = "node-test";

// temporaryFolders lists every state folder this test file created, so they are removed when it ends.
const temporaryFolders: string[] = [];

after(() => {
  for (const folder of temporaryFolders) {
    rmSync(folder, { recursive: true, force: true });
  }
});

// createTemporaryStateDirectory creates an empty state folder that is removed after the test file.
export function createTemporaryStateDirectory(): string {
  const folder = mkdtempSync(join(tmpdir(), temporaryFolderPrefix));
  temporaryFolders.push(folder);
  return folder;
}

// createTestContext builds a node context on a virtual clock (§4.6). Every earlier node the definition reads gets a
// sample output, and inputs are resolved from those outputs the way the workflow resolves them.
export function createTestContext(definition: NodeDefinition, options: TestContextOptions): TestContext {
  const runId = options.runId ?? testRunId;
  const clock = options.clock ?? new VirtualClock(new Date(testStartInstant));
  const stateDirectory = options.stateDirectory ?? createTemporaryStateDirectory();
  const now = (): Date => clock.now();
  const outputs = sampleOutputsFor(definition);
  const contextOptions: NodeContextOptions = {
    runId,
    mode: options.mode,
    clock,
    stateDirectory,
    projectDirectory: testProjectDirectory,
    version: testVersion,
    llm: refusingLlmClient(),
    connectors: fixtureOnlyRegistry(definition, options.connector),
    effectGate: options.effectGate ?? defaultEffectGate(options, stateDirectory, runId, now),
    idempotencyStore: new IdempotencyStore(idempotencyStorePath(stateDirectory), now),
    seedBase: runId,
    traceFile: join(stateDirectory, "trace.jsonl"),
    fetchText: options.fetchText,
    resolveHost: options.resolveHost,
  };
  const context = createNodeContext(contextOptions, definition.id, outputs);
  return { context, clock, stateDirectory, outputs, inputs: resolveInputs(definition, outputs) };
}

// sampleOutputsFor gives every node the definition reads (inputs, key parts and block settings) a sample output:
// "sample-<node>-<field>" for a field, and { sample: "<node>" } for the whole output.
function sampleOutputsFor(definition: NodeDefinition): Map<string, unknown> {
  const outputs = new Map<string, unknown>();
  const bindings: { node: string; field?: string }[] = Object.values(definition.inputs);
  for (const part of definition.idempotency_key ?? []) {
    if (!("run_id" in part)) {
      bindings.push(part);
    }
  }
  for (const binding of bindings) {
    const sample = (outputs.get(binding.node) ?? {}) as Record<string, unknown>;
    if (binding.field === undefined) {
      sample.sample = binding.node;
    } else {
      sample[binding.field] = `sample-${binding.node}-${binding.field}`;
    }
    outputs.set(binding.node, sample);
  }
  for (const [name, setting] of Object.entries((definition.settings ?? {}) as Record<string, unknown>)) {
    addSettingSamples(setting, outputs, settingSamples[name]);
  }
  return outputs;
}

// settingSamples are the settings of a block whose value must look right. A web address always starts as a fixed text.
const settingSamples: Record<string, string> = { to: "person@example.com" };

// addSettingSamples walks one setting of a block and gives every value it reads from an earlier node a sample. The value
// a setting starts with gets startSample, because it decides whether an email address looks right.
function addSettingSamples(setting: unknown, outputs: Map<string, unknown>, startSample: string | undefined): void {
  if (Array.isArray(setting)) {
    setting.forEach((part, index) => addSettingSamples(part, outputs, index === 0 ? startSample : undefined));
    return;
  }
  if (!isJsonObject(setting)) {
    return;
  }
  if (typeof setting.$node_binding !== "string") {
    Object.values(setting).forEach((child) => addSettingSamples(child, outputs, startSample));
    return;
  }
  // A binding is "<node>.out" or "<node>.out.<field>", and the field may be a path.
  const [node, , ...path] = setting.$node_binding.split(".");
  let holder = (outputs.get(node) ?? {}) as Record<string, unknown>;
  outputs.set(node, holder);
  const lastField = path.pop();
  if (lastField === undefined) {
    holder.sample = node;
    return;
  }
  for (const field of path) {
    if (!isJsonObject(holder[field])) {
      holder[field] = {};
    }
    holder = holder[field] as Record<string, unknown>;
  }
  if (holder[lastField] === undefined || startSample !== undefined) {
    holder[lastField] = startSample ?? `sample-${node}-${lastField}`;
  }
}

// refusingLlmClient fails every call: node tests never reach a model.
function refusingLlmClient(): LlmClient {
  return {
    complete: async (): Promise<LlmResponse> => {
      throw new Error("node tests never call the LLM");
    },
  };
}

// fixtureOnlyRegistry hands out the given fixture client for the node's own connector and nothing else (D05).
function fixtureOnlyRegistry(definition: NodeDefinition, connector: FixtureConnectorClient | undefined): ConnectorRegistry {
  return {
    get: async (name: string) => {
      if (connector !== undefined && name === definition.connector) {
        return connector;
      }
      throw new WorkflowError("connector_not_configured", definition.id, `node tests only hand out a fixture client for ${definition.connector ?? "no connector"}`);
    },
  };
}

// defaultEffectGate is a live gate over the fixture client in live mode, else a simulate gate on the run's ledger.
function defaultEffectGate(options: TestContextOptions, stateDirectory: string, runId: string, now: () => Date): EffectGate {
  if (options.mode === "live" && options.connector !== undefined) {
    return new EffectGate({ mode: "live", now, connector: options.connector });
  }
  return new EffectGate({ mode: "simulate", now, ledgerPath: simulationLedgerPath(stateDirectory, runId) });
}

// expectWorkflowError awaits a run and fails unless it throws a WorkflowError with this code.
export async function expectWorkflowError(run: Promise<unknown>, code: string, what: string): Promise<void> {
  let result: unknown;
  try {
    result = await run;
  } catch (error) {
    const isExpected = error instanceof Error && error.name === "WorkflowError" && (error as WorkflowError).code === code;
    if (!isExpected) {
      assert.fail(`${what}: expected WorkflowError ${code}, got ${describeError(error)}`);
    }
    return;
  }
  assert.fail(`${what}: expected WorkflowError ${code}, but the run returned ${JSON.stringify(result)}`);
}

// describeError names a thrown value for a failure message.
export function describeError(error: unknown): string {
  if (error instanceof Error) {
    return `${error.name}: ${error.message}`;
  }
  return String(error);
}

// unsupportedAssertMessages lists one failure text per assert outside the grammar: it fails, it is never skipped (R08).
export function unsupportedAssertMessages(asserts: PlanAssert[]): string[] {
  const messages: string[] = [];
  for (const planAssert of asserts) {
    if (planAssert.problem !== "") {
      messages.push(`${planAssert.text}: ${planAssert.problem}`);
    }
  }
  return messages;
}

// loadCaseFile reads a case or mutant file. It throws an Error naming the path when the entry had a problem,
// the file is missing or not JSON, or its inputs is not a JSON object (the stub's null, an array, a string …).
export function loadCaseFile(projectDirectory: string, fixture: PlanFixture): { inputs: Record<string, unknown>; expected: unknown } {
  if (fixture.problem !== "") {
    throw new Error(fixture.problem);
  }
  const parsed = readJsonFixture(projectDirectory, fixture.path);
  if (!isJsonObject(parsed) || !isJsonObject(parsed.inputs)) {
    throw new Error(`fixture ${fixture.path} needs "inputs" to be a JSON object; fill it in (a stub has "inputs": null)`);
  }
  return { inputs: parsed.inputs, expected: parsed.expected === undefined ? null : parsed.expected };
}

// readJsonFixture reads and parses one fixture file under the project, naming the path in every failure.
export function readJsonFixture(projectDirectory: string, fixturePath: string): unknown {
  let text = "";
  try {
    text = readFileSync(join(projectDirectory, fixturePath), "utf8");
  } catch {
    throw new Error(`fixture ${fixturePath} is missing`);
  }
  try {
    return JSON.parse(text);
  } catch {
    throw new Error(`fixture ${fixturePath} is not valid JSON`);
  }
}

// ValueFormatRule is one entry of the shared value_rules.json file: a pattern and valid sample values.
interface ValueFormatRule {
  pattern: string;
  samples: string[];
}

// ValueRules is the shared JSON file of format rules (S07 step 4).
interface ValueRules {
  schema_version: number;
  formats: Record<string, ValueFormatRule>;
}

// valueRulesPath is the shared file copied next to this kit into generated tests/nodes/support/.
const valueRulesPath = fileURLToPath(new URL("./value_rules.json", import.meta.url));

// valueRules holds the shared date, date-time, uri and email patterns and samples.
const valueRules = loadValueRules();

// loadValueRules reads the shared JSON file once at module load.
function loadValueRules(): ValueRules {
  return JSON.parse(readFileSync(valueRulesPath, "utf8")) as ValueRules;
}

// formatRuleOf returns the shared rule for a format, or undefined for an unknown format.
function formatRuleOf(format: unknown): ValueFormatRule | undefined {
  if (typeof format !== "string") {
    return undefined;
  }
  return valueRules.formats[format];
}

// fitsLength reports whether text meets the schema's minLength and maxLength.
function fitsLength(text: string, schema: Record<string, unknown>): boolean {
  const length = Array.from(text).length;
  const minimum = typeof schema.minLength === "number" ? schema.minLength : 0;
  if (length < minimum) {
    return false;
  }
  return typeof schema.maxLength !== "number" || length <= schema.maxLength;
}

// formatSample picks the first shared sample that fits the length, or the first sample.
function formatSample(schema: Record<string, unknown>): string | undefined {
  const rule = formatRuleOf(schema.format);
  if (rule === undefined || !Array.isArray(rule.samples) || rule.samples.length === 0) {
    return undefined;
  }
  for (const sample of rule.samples) {
    if (fitsLength(sample, schema)) {
      return sample;
    }
  }
  return undefined;
}

// formatRandomSample picks a random shared sample that fits the length, or any sample.
function formatRandomSample(schema: Record<string, unknown>, random: () => number): string | undefined {
  const rule = formatRuleOf(schema.format);
  if (rule === undefined || !Array.isArray(rule.samples) || rule.samples.length === 0) {
    return undefined;
  }
  const fitting = rule.samples.filter((sample) => fitsLength(sample, schema));
  if (fitting.length === 0) {
    return undefined;
  }
  return fitting[randomWholeNumber(0, fitting.length - 1, random)];
}

// isRealCalendarDate rejects dates such as 2026-02-31 that match the pattern but cannot occur.
function isRealCalendarDate(text: string): boolean {
  const match = /^(\d{4})-(\d{2})-(\d{2})/.exec(text);
  if (match === null) {
    return false;
  }
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const date = new Date(Date.UTC(year, month - 1, day));
  return date.getUTCFullYear() === year && date.getUTCMonth() === month - 1 && date.getUTCDate() === day;
}

// formatProblem returns one problem when a string breaks its known format, or "" when it is fine.
function formatProblem(value: string, schema: Record<string, unknown>, where: string): string {
  const rule = formatRuleOf(schema.format);
  if (rule === undefined) {
    return "";
  }
  if (!new RegExp(rule.pattern).test(value)) {
    return `${where} must be a ${String(schema.format)}`;
  }
  if ((schema.format === "date" || schema.format === "date-time") && !isRealCalendarDate(value)) {
    return `${where} must be a ${String(schema.format)}`;
  }
  return "";
}

// sampleFromSchema returns one fixed value that matches a schema (§4.5).
export function sampleFromSchema(schema: Record<string, unknown> | undefined): unknown {
  if (schema === undefined || schema === null) {
    return {};
  }
  if (schema.type === "string") {
    return sampleText(schema);
  }
  if (schema.type === "number" || schema.type === "integer") {
    return 1;
  }
  if (schema.type === "boolean") {
    return true;
  }
  if (schema.type === "null") {
    return null;
  }
  if (schema.type === "array") {
    return [sampleFromSchema(schema.items as Record<string, unknown> | undefined)];
  }
  const sample: Record<string, unknown> = {};
  for (const name of sortedPropertyNames(schema)) {
    sample[name] = sampleFromSchema(propertySchemas(schema)[name]);
  }
  return sample;
}

// sampleText is the first enum value, else a valid sample of its format, else "sample" within minLength and maxLength.
export function sampleText(schema: Record<string, unknown>): string {
  if (Array.isArray(schema.enum) && schema.enum.length > 0) {
    return String(schema.enum[0]);
  }
  const format = typeof schema.format === "string" ? schema.format : undefined;
  if (format !== undefined) {
    const shared = formatSample(schema);
    if (shared !== undefined) {
      return shared;
    }
    const formatted = sampleFormattedText(format, schema);
    if (formatted !== undefined) {
      return formatted;
    }
  }
  let text = "sample";
  const minimumLength = schemaMinimumLength(schema);
  while (text.length < minimumLength) {
    text = text + "x";
  }
  if (typeof schema.maxLength === "number") {
    text = text.slice(0, schema.maxLength);
  }
  return text;
}

// schemaMinimumLength is the schema's minLength, or 0 when absent.
function schemaMinimumLength(schema: Record<string, unknown>): number {
  return typeof schema.minLength === "number" ? schema.minLength : 0;
}

// schemaMaximumLength is the schema's maxLength, or the fallback when absent.
function schemaMaximumLength(schema: Record<string, unknown>, fallback: number): number {
  return typeof schema.maxLength === "number" ? schema.maxLength : fallback;
}

// clampLength keeps a preferred string length inside minLength and maxLength.
function clampLength(schema: Record<string, unknown>, preferred: number): number {
  const maximum = schemaMaximumLength(schema, Number.POSITIVE_INFINITY);
  return Math.min(Math.max(preferred, schemaMinimumLength(schema)), maximum);
}

// sampleFormattedText returns one fixed valid value for a format, or undefined for an unknown format.
function sampleFormattedText(format: string, schema: Record<string, unknown>): string | undefined {
  if (format === "date") {
    return "2026-01-15";
  }
  if (format === "date-time") {
    return dateTimeText("2026-01-15T09:30:00", schema, undefined);
  }
  if (format === "uri") {
    return uriText(clampLength(schema, 28), undefined);
  }
  if (format === "email") {
    return emailText(clampLength(schema, 16), undefined);
  }
  return undefined;
}

// dateTimeText builds an RFC 3339 date-time from prefix (YYYY-MM-DDTHH:MM:SS) with a length inside the bounds.
function dateTimeText(prefix: string, schema: Record<string, unknown>, random: (() => number) | undefined): string {
  let targetLength = random === undefined ? Math.max(20, schemaMinimumLength(schema)) : randomLengthWithinBounds(schema, random, 20);
  if (targetLength === 21) {
    targetLength = 22;
  }
  const maximum = schemaMaximumLength(schema, targetLength);
  if (targetLength > maximum) {
    targetLength = 20;
  }
  if (targetLength === 20) {
    return `${prefix}Z`;
  }
  let fraction = "";
  for (let index = 0; index < targetLength - 21; index += 1) {
    fraction = fraction + (random === undefined ? "0" : String(randomWholeNumber(0, 9, random)));
  }
  return `${prefix}.${fraction}Z`;
}

// uriText builds a valid https URL of exactly length characters (or the shortest valid URL when length is too small).
function uriText(length: number, random: (() => number) | undefined): string {
  const scheme = "https://";
  if (length <= scheme.length + 1) {
    return `${scheme}a`;
  }
  const host = "example";
  if (length <= scheme.length + host.length) {
    return scheme + "a".repeat(length - scheme.length);
  }
  let text = `${scheme}${host}`;
  let rest = length - text.length;
  if (rest === 0) {
    return text;
  }
  text = `${text}/`;
  rest -= 1;
  for (let index = 0; index < rest; index += 1) {
    text = text + formatCharacter(random);
  }
  return text;
}

// emailText builds a valid email address of exactly length characters (or a@b.co when length is too small).
function emailText(length: number, random: (() => number) | undefined): string {
  const domain = length >= 13 ? "@example.com" : "@b.co";
  const localLength = length - domain.length;
  if (localLength < 1) {
    return "a@b.co";
  }
  let local = "";
  for (let index = 0; index < localLength; index += 1) {
    local = local + formatCharacter(random);
  }
  return local + domain;
}

// formatCharacter returns a lowercase letter or digit for a formatted URI path or email local part.
function formatCharacter(random: (() => number) | undefined): string {
  if (random === undefined) {
    return "a";
  }
  const characters = "abcdefghijklmnopqrstuvwxyz0123456789";
  return characters[randomWholeNumber(0, characters.length - 1, random)];
}

// propertySchemas returns the properties of an object schema ({} when it has none).
function propertySchemas(schema: Record<string, unknown>): Record<string, Record<string, unknown>> {
  if (!isJsonObject(schema.properties)) {
    return {};
  }
  return schema.properties as Record<string, Record<string, unknown>>;
}

// sortedPropertyNames returns the property names of an object schema in byte order.
function sortedPropertyNames(schema: Record<string, unknown>): string[] {
  return Object.keys(propertySchemas(schema)).sort();
}

// randomCharacters are the characters random strings use: a-z, 0-9, a space and one non-ASCII letter.
const randomCharacters = Array.from("abcdefghijklmnopqrstuvwxyz0123456789 é");

// Bounds of random values (§4.5).
const randomTextMaximumLength = 40;
const randomIntegerLimit = 1000;
const randomArrayMaximumLength = 5;

// randomFromSchema returns a seeded random value that matches a schema; a null schema gives a random string (§4.5).
export function randomFromSchema(schema: Record<string, unknown> | null, random: () => number): unknown {
  if (schema === null || schema === undefined || schema.type === "string" || schema.type === undefined) {
    return randomText(schema ?? {}, random);
  }
  if (schema.type === "number" || schema.type === "integer") {
    return randomWholeNumber(-randomIntegerLimit, randomIntegerLimit, random);
  }
  if (schema.type === "boolean") {
    return random() < 0.5;
  }
  if (schema.type === "null") {
    return null;
  }
  if (schema.type === "array") {
    return randomArray(schema, random);
  }
  return randomObject(schema, random);
}

// randomWholeNumber returns a whole number from lowest to highest, both included.
function randomWholeNumber(lowest: number, highest: number, random: () => number): number {
  return lowest + Math.floor(random() * (highest - lowest + 1));
}

// randomText picks an enum value, a random valid format value, or 0–40 characters within minLength and maxLength.
export function randomText(schema: Record<string, unknown>, random: () => number): string {
  if (Array.isArray(schema.enum) && schema.enum.length > 0) {
    return String(schema.enum[randomWholeNumber(0, schema.enum.length - 1, random)]);
  }
  const format = typeof schema.format === "string" ? schema.format : undefined;
  if (format !== undefined) {
    const shared = formatRandomSample(schema, random);
    if (shared !== undefined) {
      return shared;
    }
    const formatted = randomFormattedText(format, schema, random);
    if (formatted !== undefined) {
      return formatted;
    }
  }
  const length = randomLengthWithinBounds(schema, random, 0);
  let text = "";
  for (let index = 0; index < length; index += 1) {
    text = text + randomCharacters[randomWholeNumber(0, randomCharacters.length - 1, random)];
  }
  return text;
}

// randomFormattedText returns a random valid value for a format, or undefined for an unknown format.
function randomFormattedText(format: string, schema: Record<string, unknown>, random: () => number): string | undefined {
  if (format === "date") {
    return randomDateText(random);
  }
  if (format === "date-time") {
    const time = `${twoDigit(randomWholeNumber(0, 23, random))}:${twoDigit(randomWholeNumber(0, 59, random))}:${twoDigit(randomWholeNumber(0, 59, random))}`;
    return dateTimeText(`${randomDateText(random)}T${time}`, schema, random);
  }
  if (format === "uri") {
    return uriText(randomLengthWithinBounds(schema, random, 9), random);
  }
  if (format === "email") {
    return emailText(randomLengthWithinBounds(schema, random, 6), random);
  }
  return undefined;
}

// randomDateText returns a random real calendar date in YYYY-MM-DD form.
function randomDateText(random: () => number): string {
  const year = randomWholeNumber(2020, 2029, random);
  const month = randomWholeNumber(1, 12, random);
  const day = randomWholeNumber(1, 28, random);
  return `${year}-${twoDigit(month)}-${twoDigit(day)}`;
}

// twoDigit pads a number under 100 to two digits.
function twoDigit(value: number): string {
  return String(value).padStart(2, "0");
}

// randomLengthWithinBounds picks a random string length inside minLength and maxLength, at least shortest.
function randomLengthWithinBounds(schema: Record<string, unknown>, random: () => number, shortest: number): number {
  const minimum = Math.max(schemaMinimumLength(schema), shortest);
  const maximum = schemaMaximumLength(schema, Math.max(minimum, randomTextMaximumLength));
  if (maximum < minimum) {
    return shortest;
  }
  return randomWholeNumber(minimum, maximum, random);
}

// randomArray returns 0–5 random items of the item schema.
function randomArray(schema: Record<string, unknown>, random: () => number): unknown[] {
  const itemSchema = isJsonObject(schema.items) ? schema.items : null;
  const items: unknown[] = [];
  const length = randomWholeNumber(0, randomArrayMaximumLength, random);
  for (let index = 0; index < length; index += 1) {
    items.push(randomFromSchema(itemSchema, random));
  }
  return items;
}

// randomObject fills every required property, and every other property with probability ½, in byte order.
function randomObject(schema: Record<string, unknown>, random: () => number): Record<string, unknown> {
  const required = Array.isArray(schema.required) ? schema.required : [];
  const value: Record<string, unknown> = {};
  for (const name of sortedPropertyNames(schema)) {
    if (required.includes(name) || random() < 0.5) {
      value[name] = randomFromSchema(propertySchemas(schema)[name], random);
    }
  }
  return value;
}

// validateAgainstSchema returns every way a value breaks a schema; [] means it is valid. With allowsMoreFields a field
// the schema does not name is never a problem.
export function validateAgainstSchema(value: unknown, schema: Record<string, unknown>, allowsMoreFields = false): string[] {
  const problems: string[] = [];
  collectSchemaProblems(value, schema, "out", problems, allowsMoreFields);
  return problems;
}

// collectSchemaProblems checks the type, then the string, array or object rules, adding each problem with its path.
function collectSchemaProblems(value: unknown, schema: Record<string, unknown>, where: string, problems: string[], allowsMoreFields: boolean): void {
  if (!hasSchemaType(value, schema.type)) {
    problems.push(`${where} must be ${String(schema.type)}`);
    return;
  }
  if (typeof value === "string") {
    collectTextProblems(value, schema, where, problems);
  }
  if (Array.isArray(value) && isJsonObject(schema.items)) {
    for (let index = 0; index < value.length; index += 1) {
      collectSchemaProblems(value[index], schema.items, `${where}[${index}]`, problems, allowsMoreFields);
    }
  }
  if (isJsonObject(value) && schema.type === "object") {
    collectObjectProblems(value, schema, where, problems, allowsMoreFields);
  }
}

// hasSchemaType reports whether a value has the schema's type; a schema without a type allows any value.
function hasSchemaType(value: unknown, type: unknown): boolean {
  if (type === undefined) {
    return true;
  }
  if (type === "integer") {
    return Number.isInteger(value);
  }
  if (type === "number") {
    return typeof value === "number" && Number.isFinite(value);
  }
  if (type === "null") {
    return value === null;
  }
  if (type === "array") {
    return Array.isArray(value);
  }
  if (type === "object") {
    return isJsonObject(value);
  }
  return typeof value === type;
}

// collectTextProblems checks enum, minLength, maxLength (in characters), pattern and the shared formats of a string.
function collectTextProblems(value: string, schema: Record<string, unknown>, where: string, problems: string[]): void {
  const length = Array.from(value).length;
  if (Array.isArray(schema.enum) && !schema.enum.includes(value)) {
    problems.push(`${where} must be one of ${JSON.stringify(schema.enum)}`);
  }
  if (typeof schema.minLength === "number" && length < schema.minLength) {
    problems.push(`${where} must have at least ${schema.minLength} characters`);
  }
  if (typeof schema.maxLength === "number" && length > schema.maxLength) {
    problems.push(`${where} must have at most ${schema.maxLength} characters`);
  }
  if (typeof schema.pattern === "string") {
    try {
      if (!new RegExp(schema.pattern).test(value)) {
        problems.push(`${where} must match pattern ${JSON.stringify(schema.pattern)}`);
      }
    } catch {
      // An invalid schema pattern is not checked here.
    }
  }
  const formatIssue = formatProblem(value, schema, where);
  if (formatIssue !== "") {
    problems.push(formatIssue);
  }
}

// collectObjectProblems checks that every required property is there and every known property matches its schema.
function collectObjectProblems(value: Record<string, unknown>, schema: Record<string, unknown>, where: string, problems: string[], allowsMoreFields: boolean): void {
  const required = Array.isArray(schema.required) ? schema.required : [];
  for (const name of required) {
    if (!(String(name) in value)) {
      problems.push(`${where}.${String(name)} is required`);
    }
  }
  const properties = propertySchemas(schema);
  for (const name of Object.keys(properties)) {
    if (name in value) {
      collectSchemaProblems(value[name], properties[name], `${where}.${name}`, problems, allowsMoreFields);
    }
  }
  if (schema.additionalProperties === false && !allowsMoreFields) {
    for (const name of Object.keys(value)) {
      if (!(name in properties)) {
        problems.push(`${where}.${name} is not allowed`);
      }
    }
  }
}

// checkPlanAsserts returns the text of every assert that does not hold on the output. An assert with a problem
// never holds. A path missing from the output compares as undefined, so != holds and == fails (§4.5).
export function checkPlanAsserts(asserts: PlanAssert[], output: unknown): string[] {
  const failed: string[] = [];
  for (const planAssert of asserts) {
    if (planAssert.problem !== "") {
      failed.push(planAssert.text);
      continue;
    }
    const isEqual = isDeepStrictEqual(readOutputPath(output, planAssert.path), planAssert.value);
    const holds = planAssert.operator === "==" ? isEqual : !isEqual;
    if (!holds) {
      failed.push(planAssert.text);
    }
  }
  return failed;
}

// readOutputPath follows the field names into the output; a missing field gives undefined.
function readOutputPath(output: unknown, path: string[]): unknown {
  let current = output;
  for (const field of path) {
    if (!isJsonObject(current) || !(field in current)) {
      return undefined;
    }
    current = current[field];
  }
  return current;
}

// expectAssertsHold fails with the failed assert texts and where the output came from.
export function expectAssertsHold(asserts: PlanAssert[], output: unknown, source: string): void {
  const failed = checkPlanAsserts(asserts, output);
  if (failed.length > 0) {
    assert.fail(`asserts failed on the output of ${source}: ${failed.join("; ")}; output: ${JSON.stringify(output)}`);
  }
}
