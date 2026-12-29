// The L2 edge-test harness (S43). A generated tests/edges/<from>__<to>.test.ts calls runEdgeTest.
// For every edge it runs the real producer node, checks the output against the producer's schema,
// feeds that output into the real consumer node, and checks the consumer's own output.
// Zero npm dependencies. It imports no runtime module: the seeded random comes in as an argument.
import { execFile } from "node:child_process";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import assert from "node:assert/strict";
import { test } from "node:test";

/** The part of JSON Schema that spec.yaml can declare. */
export interface JsonSchema {
  type: string;
  properties?: Record<string, JsonSchema>;
  required?: string[];
  items?: JsonSchema;
  enum?: string[];
  format?: string;
  minLength?: number;
  maxLength?: number;
  description?: string;
}

/** One consumer input bound to a producer's output. `path` is the list of fields after ".out". */
export interface EdgeBinding {
  input: string;
  producer: string;
  path: string[];
}

/** One node that the edge test needs to know about. */
export interface EdgeNode {
  kind: string;
  out_schema?: string;
  inputs: EdgeBinding[];
}

/** The JSON that the Go service writes into a generated test file. */
export interface EdgeCase {
  schema_version: 1;
  from: string;
  to: string;
  samples: number;
  nodes: Record<string, EdgeNode>;
  schemas: Record<string, JsonSchema>;
}

/** Sample 0 is typical, 1 is minimal, 2 is maximal; then it repeats. */
export type SampleVariant = "typical" | "minimal" | "maximal";

/** The two functions of S26's retry.ts that the harness needs. */
export interface EdgeRandomSource {
  createSeededRandom(seed: number): () => number;
  seedFromText(text: string): number;
}

/** What running one node gives: its output, or the error text ("<ErrorName>: <message>"). */
export type EvalOutcome = { output: unknown } | { error: string };

/** Runs one node on the given inputs. */
export type EvalNode = (nodeId: string, inputs: Record<string, unknown>) => Promise<EvalOutcome>;

/** Every message that starts with this marker is a harness problem, reported as error_infra. */
export const INFRA_MARKER = "[forge-infra]";
/** How long one node run may take. */
export const EVAL_NODE_TIMEOUT_MS = 60_000;
/** Failure messages quote at most this many characters of a value. */
export const MAX_QUOTED_VALUE_CHARACTERS = 200;

const MAX_OUTPUT_BYTES = 8 * 1024 * 1024;
const DEFAULT_STRING_LENGTH_WITHOUT_MAXIMUM = 64;
const TYPICAL_STRING_LENGTH_WITHOUT_MAXIMUM = 40;
const DEFAULT_FORMAT_LETTERS = 8;
const URI_PREFIX = "https://example.com/";
const EMAIL_SUFFIX = "@example.com";
const MAXIMAL_ARRAY_ITEMS = 3;
const MINUTES_IN_A_YEAR = 525_600;
const LETTERS = "abcdefghijklmnopqrstuvwxyz";
const SAMPLE_VARIANTS: SampleVariant[] = ["typical", "minimal", "maximal"];

/** Gives the variant of a sample number: typical, minimal, maximal, then again. */
export function sampleVariant(sampleIndex: number): SampleVariant {
  return SAMPLE_VARIANTS[sampleIndex % SAMPLE_VARIANTS.length];
}

// ---------- generating samples (R21) ----------

/** Builds a value that satisfies the schema, using only the given random function. */
export function generateSample(schema: JsonSchema, random: () => number, variant: SampleVariant): unknown {
  if (schema.enum !== undefined && schema.enum.length > 0) {
    return schema.enum[Math.floor(random() * schema.enum.length)];
  }
  if (schema.type === "string") {
    return generateString(schema, random, variant);
  }
  if (schema.type === "integer") {
    return Math.floor(random() * 1001);
  }
  if (schema.type === "number") {
    return Math.floor(random() * 1001) / 10;
  }
  if (schema.type === "boolean") {
    return random() < 0.5;
  }
  if (schema.type === "array") {
    return generateArray(schema, random, variant);
  }
  if (schema.type === "object") {
    return generateObject(schema, random, variant);
  }
  return null;
}

// A string of seeded lowercase letters.
function randomLetters(random: () => number, length: number): string {
  let letters = "";
  for (let position = 0; position < length; position += 1) {
    letters += LETTERS[Math.floor(random() * LETTERS.length)];
  }
  return letters;
}

// A string value: a format shape, or letters whose length follows the variant.
function generateString(schema: JsonSchema, random: () => number, variant: SampleVariant): string {
  if (schema.format === "date-time") {
    const minutes = Math.floor(random() * MINUTES_IN_A_YEAR);
    return new Date(Date.UTC(2026, 0, 1) + minutes * 60_000).toISOString();
  }
  if (schema.format === "uri") {
    return `${URI_PREFIX}${randomLetters(random, formatLetterCount(schema, random, variant, URI_PREFIX.length))}`;
  }
  if (schema.format === "email") {
    return `${randomLetters(random, formatLetterCount(schema, random, variant, EMAIL_SUFFIX.length))}${EMAIL_SUFFIX}`;
  }
  return randomLetters(random, chooseStringLength(schema, random, variant));
}

// How many random letters a uri or email needs so the whole value meets minLength and maxLength (at least 1).
// Without any length rule the shape keeps its usual 8 letters.
function formatLetterCount(schema: JsonSchema, random: () => number, variant: SampleVariant, fixedLength: number): number {
  if (schema.minLength === undefined && schema.maxLength === undefined) {
    return DEFAULT_FORMAT_LETTERS;
  }
  return Math.max(1, chooseStringLength(schema, random, variant) - fixedLength);
}

// The length of a plain string: minimum for "minimal", maximum for "maximal", in between for "typical".
function chooseStringLength(schema: JsonSchema, random: () => number, variant: SampleVariant): number {
  const maximum = schema.maxLength;
  const minimum = Math.min(schema.minLength ?? 0, maximum ?? Number.MAX_SAFE_INTEGER);
  if (variant === "minimal") {
    return minimum;
  }
  if (variant === "maximal") {
    return maximum ?? Math.max(minimum, DEFAULT_STRING_LENGTH_WITHOUT_MAXIMUM);
  }
  const typicalLow = Math.min(Math.max(minimum, 1), maximum ?? Number.MAX_SAFE_INTEGER);
  // Never below typicalLow, so a large minLength with no maxLength still gives a long enough string.
  const typicalHigh = Math.max(typicalLow, Math.min(maximum ?? TYPICAL_STRING_LENGTH_WITHOUT_MAXIMUM, TYPICAL_STRING_LENGTH_WITHOUT_MAXIMUM));
  return typicalLow + Math.floor(random() * (typicalHigh - typicalLow + 1));
}

// An array: no items for "minimal", one for "typical", three for "maximal".
function generateArray(schema: JsonSchema, random: () => number, variant: SampleVariant): unknown[] {
  if (schema.items === undefined || variant === "minimal") {
    return [];
  }
  const itemCount = variant === "typical" ? 1 : MAXIMAL_ARRAY_ITEMS;
  const items: unknown[] = [];
  for (let position = 0; position < itemCount; position += 1) {
    items.push(generateSample(schema.items, random, variant));
  }
  return items;
}

// An object: required properties always, optional ones unless the variant is "minimal".
function generateObject(schema: JsonSchema, random: () => number, variant: SampleVariant): Record<string, unknown> {
  const requiredNames = schema.required ?? [];
  const generated: Record<string, unknown> = {};
  for (const [name, propertySchema] of Object.entries(schema.properties ?? {})) {
    if (requiredNames.includes(name) || variant !== "minimal") {
      generated[name] = generateSample(propertySchema, random, variant);
    }
  }
  return generated;
}

// ---------- validating values (R18) ----------

/** Checks a value against a schema and returns one text per problem (empty = valid). */
export function validateValue(value: unknown, schema: JsonSchema, path: string): string[] {
  if (!hasType(value, schema.type)) {
    return [`${path} must be of type ${schema.type}, got ${describeKind(value)}`];
  }
  if (typeof value === "string") {
    return validateString(value, schema, path);
  }
  if (Array.isArray(value)) {
    return validateArray(value, schema, path);
  }
  if (isPlainObject(value)) {
    return validateObject(value, schema, path);
  }
  return [];
}

// True when the value has the schema's type. A schema without a type accepts anything.
function hasType(value: unknown, type: string): boolean {
  if (type === "object") {
    return isPlainObject(value);
  }
  if (type === "array") {
    return Array.isArray(value);
  }
  if (type === "string") {
    return typeof value === "string";
  }
  if (type === "number") {
    return typeof value === "number" && Number.isFinite(value);
  }
  if (type === "integer") {
    return Number.isInteger(value);
  }
  if (type === "boolean") {
    return typeof value === "boolean";
  }
  if (type === "null") {
    return value === null;
  }
  return true;
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

// A short word for the kind of a value, used in messages (never the value itself).
function describeKind(value: unknown): string {
  if (value === null) {
    return "null";
  }
  if (Array.isArray(value)) {
    return "array";
  }
  return typeof value;
}

// Shows at most 200 characters of a value, then an ellipsis.
function quoteValue(value: unknown): string {
  const text = typeof value === "string" ? value : JSON.stringify(value);
  const characters = Array.from(text);
  if (characters.length <= MAX_QUOTED_VALUE_CHARACTERS) {
    return `"${text}"`;
  }
  return `"${characters.slice(0, MAX_QUOTED_VALUE_CHARACTERS).join("")}…"`;
}

// enum, minLength, maxLength (counted in code points) and format of a string.
function validateString(value: string, schema: JsonSchema, path: string): string[] {
  const problems: string[] = [];
  const length = Array.from(value).length;
  if (schema.enum !== undefined && !schema.enum.includes(value)) {
    problems.push(`${path} must be one of ${JSON.stringify(schema.enum)}, got ${quoteValue(value)}`);
  }
  if (schema.minLength !== undefined && length < schema.minLength) {
    problems.push(`${path} is shorter than minLength ${schema.minLength} (length ${length})`);
  }
  if (schema.maxLength !== undefined && length > schema.maxLength) {
    problems.push(`${path} is longer than maxLength ${schema.maxLength} (length ${length})`);
  }
  const formatProblem = checkFormat(value, schema.format, path);
  if (formatProblem !== null) {
    problems.push(formatProblem);
  }
  return problems;
}

// Only date-time, uri and email are asserted (D07); every other format is ignored.
function checkFormat(value: string, format: string | undefined, path: string): string | null {
  if (format === "date-time" && !isDateTime(value)) {
    return `${path} is not a date-time (RFC 3339), got ${quoteValue(value)}`;
  }
  if (format === "uri" && !isUri(value)) {
    return `${path} is not a uri`;
  }
  if (format === "email" && !isEmail(value)) {
    return `${path} is not an email`;
  }
  return null;
}

const DATE_TIME_PATTERN = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(\.\d+)?(Z|[+-](\d{2}):(\d{2}))$/;

// RFC 3339: a real calendar date, a real clock time (no leap second), and Z or an offset.
function isDateTime(value: string): boolean {
  const match = DATE_TIME_PATTERN.exec(value);
  if (match === null) {
    return false;
  }
  const [year, month, day, hour, minute, second] = match.slice(1, 7).map(Number);
  const daysInMonth = new Date(Date.UTC(year, month, 0)).getUTCDate();
  const offsetHour = match[9] === undefined ? 0 : Number(match[9]);
  const offsetMinute = match[10] === undefined ? 0 : Number(match[10]);
  const validCalendar = month >= 1 && month <= 12 && day >= 1 && day <= daysInMonth;
  const validClock = hour < 24 && minute < 60 && second < 60 && offsetHour < 24 && offsetMinute < 60;
  return validCalendar && validClock && !Number.isNaN(Date.parse(value));
}

function isUri(value: string): boolean {
  try {
    new URL(value);
    return true;
  } catch {
    return false;
  }
}

// One "@" with some text on both sides.
function isEmail(value: string): boolean {
  const parts = value.split("@");
  return parts.length === 2 && parts[0].length > 0 && parts[1].length > 0;
}

// Every item must match the items schema.
function validateArray(value: unknown[], schema: JsonSchema, path: string): string[] {
  if (schema.items === undefined) {
    return [];
  }
  const problems: string[] = [];
  value.forEach((item, position) => {
    problems.push(...validateValue(item, schema.items as JsonSchema, `${path}[${position}]`));
  });
  return problems;
}

// Required properties must exist; every present property must match its schema.
function validateObject(value: Record<string, unknown>, schema: JsonSchema, path: string): string[] {
  const problems: string[] = [];
  for (const requiredName of schema.required ?? []) {
    if (!Object.hasOwn(value, requiredName)) {
      problems.push(`${path}.${requiredName} is required`);
    }
  }
  for (const [name, propertySchema] of Object.entries(schema.properties ?? {})) {
    if (Object.hasOwn(value, name)) {
      problems.push(...validateValue(value[name], propertySchema, `${path}.${name}`));
    }
  }
  return problems;
}

// ---------- building inputs (R17, R19) ----------

/** Follows a field path through plain objects. found is false when a step is missing. */
export function selectPath(value: unknown, path: string[]): { found: boolean; value?: unknown } {
  let current = value;
  for (const field of path) {
    if (!isPlainObject(current) || !Object.hasOwn(current, field)) {
      return { found: false };
    }
    current = current[field];
  }
  return { found: true, value: current };
}

// A harness problem: the message starts with the infra marker.
function infraError(message: string): Error {
  return new Error(`${INFRA_MARKER} ${message}`);
}

// The schema a node declares for its output, or an infra error when the edge case does not hold it.
function outputSchemaOf(nodeId: string, edgeCase: EdgeCase): JsonSchema {
  const node = edgeCase.nodes[nodeId];
  if (node === undefined) {
    throw infraError(`edge case has no node "${nodeId}"`);
  }
  const schema = node.out_schema === undefined ? undefined : edgeCase.schemas[node.out_schema];
  if (schema === undefined) {
    throw infraError(`edge case has no output schema for node "${nodeId}"`);
  }
  return schema;
}

/**
 * Builds the inputs of a node. A binding to a producer that really ran takes the real output
 * selected by the path; a binding to any other producer takes a seeded sample of its schema.
 */
export function buildInputs(
  node: EdgeNode,
  edgeCase: EdgeCase,
  realOutputs: Record<string, unknown>,
  random: () => number,
  variant: SampleVariant,
): Record<string, unknown> {
  const inputs: Record<string, unknown> = {};
  for (const binding of node.inputs) {
    const source = Object.hasOwn(realOutputs, binding.producer)
      ? realOutputs[binding.producer]
      : generateSample(outputSchemaOf(binding.producer, edgeCase), random, variant);
    const selected = selectPath(source, binding.path);
    if (selected.found) {
      inputs[binding.input] = selected.value;
    }
  }
  return inputs;
}

// ---------- running nodes (R20) ----------

/** Runs a node through `src/main.ts --eval-node <id> --case <file>` in the project folder. */
export function evalNodeWithMain(projectDirectory: string, timeoutMs: number = EVAL_NODE_TIMEOUT_MS): EvalNode {
  return async (nodeId: string, inputs: Record<string, unknown>): Promise<EvalOutcome> => {
    const caseDirectory = await mkdtemp(join(tmpdir(), "forge-edge-case-"));
    try {
      const caseFile = join(caseDirectory, "case.json");
      await writeFile(caseFile, JSON.stringify({ inputs }));
      const run = await runMain(projectDirectory, nodeId, caseFile, timeoutMs);
      if (run.problem !== null) {
        return { error: `${INFRA_MARKER} ${run.problem}` };
      }
      return readEvalResult(nodeId, run.stdout);
    } finally {
      await rm(caseDirectory, { recursive: true, force: true });
    }
  };
}

interface MainRun {
  problem: string | null;
  stdout: string;
}

// Starts main.ts once. problem is set when it could not start, did not finish, or exited with a code other than 0.
function runMain(projectDirectory: string, nodeId: string, caseFile: string, timeoutMs: number): Promise<MainRun> {
  const mainArguments = ["src/main.ts", "--eval-node", nodeId, "--case", caseFile];
  // FORGE_EDGE_TEST keeps the step's own code away from the network (src/forge/offline_guard.ts).
  const env = { ...process.env, FORGE_EDGE_TEST: "1" };
  const options = { cwd: projectDirectory, env, timeout: timeoutMs, maxBuffer: MAX_OUTPUT_BYTES, encoding: "utf8" as const };
  return new Promise((resolve) => {
    execFile(process.execPath, mainArguments, options, (error, stdout) => {
      if (error === null) {
        resolve({ problem: null, stdout });
        return;
      }
      resolve({ problem: describeRunError(error, timeoutMs), stdout: "" });
    });
  });
}

// A short text for why main.ts did not run cleanly (never its output, which is data).
function describeRunError(error: NodeJS.ErrnoException & { killed?: boolean }, timeoutMs: number): string {
  if (error.killed === true) {
    return `src/main.ts did not finish within ${timeoutMs} ms`;
  }
  if (error.code === "ERR_CHILD_PROCESS_STDIO_MAXBUFFER") {
    return `src/main.ts printed more than ${MAX_OUTPUT_BYTES} bytes`;
  }
  if (typeof error.code === "number") {
    return `src/main.ts exited with code ${error.code}`;
  }
  return `src/main.ts could not be started (${error.code ?? "unknown error"})`;
}

// Reads the last non-empty stdout line, which must be S40's eval node result for this node.
function readEvalResult(nodeId: string, stdout: string): EvalOutcome {
  const lines = stdout.split("\n").map((line) => line.trim()).filter((line) => line.length > 0);
  if (lines.length === 0) {
    return { error: `${INFRA_MARKER} src/main.ts printed no result line` };
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(lines[lines.length - 1]);
  } catch {
    return { error: `${INFRA_MARKER} the last line of src/main.ts is not JSON` };
  }
  if (!isPlainObject(parsed) || parsed["node_id"] !== nodeId) {
    return { error: `${INFRA_MARKER} the last line of src/main.ts is not a result for node "${nodeId}"` };
  }
  return outcomeOfResultLine(parsed);
}

// Turns a result line into an outcome by its status.
function outcomeOfResultLine(resultLine: Record<string, unknown>): EvalOutcome {
  if (resultLine["status"] === "ok" && Object.hasOwn(resultLine, "output")) {
    return { output: resultLine["output"] };
  }
  if (resultLine["status"] === "node_error" && typeof resultLine["error"] === "string") {
    return { error: resultLine["error"] };
  }
  if (resultLine["status"] === "error_infra") {
    const infraText = typeof resultLine["infra_error"] === "string" ? ` ${resultLine["infra_error"]}` : "";
    return { error: `${INFRA_MARKER}${infraText}` };
  }
  return { error: `${INFRA_MARKER} the result line of src/main.ts has an unexpected status` };
}

// ---------- the edge test (R17 to R19) ----------

// Keeps an infra message as it is; wraps every other error text with the given sentence start.
function withContext(errorText: string, sentenceStart: string): string {
  return errorText.startsWith(INFRA_MARKER) ? errorText : `${sentenceStart}${errorText}`;
}

// Runs one node and returns its output, or throws with the failure text.
async function runNodeOrThrow(evalNode: EvalNode, nodeId: string, inputs: Record<string, unknown>, sentenceStart: string): Promise<unknown> {
  const outcome = await evalNode(nodeId, inputs);
  if ("error" in outcome) {
    throw new Error(withContext(outcome.error, sentenceStart));
  }
  return outcome.output;
}

/** Runs one sample of an edge: producer, then consumer on the producer's real output. Throws on any problem. */
export async function checkEdgeSample(edgeCase: EdgeCase, sampleIndex: number, evalNode: EvalNode, random: EdgeRandomSource): Promise<void> {
  const variant = sampleVariant(sampleIndex);
  const seededRandom = random.createSeededRandom(random.seedFromText(`${edgeCase.from}__${edgeCase.to}:${sampleIndex}`));
  const producer = edgeCase.nodes[edgeCase.from];
  const consumer = edgeCase.nodes[edgeCase.to];
  if (producer === undefined || consumer === undefined) {
    throw infraError("edge case is missing the producer or the consumer node");
  }

  // 1. Run the producer on seeded samples of its own producers' schemas.
  const producerInputs = buildInputs(producer, edgeCase, {}, seededRandom, variant);
  const producerOutput = await runNodeOrThrow(evalNode, edgeCase.from, producerInputs, `producer ${edgeCase.from} failed on sample ${sampleIndex}: `);

  // 2. Check the producer's real output against its declared schema.
  const producerSchema = outputSchemaOf(edgeCase.from, edgeCase);
  const producerProblems = validateValue(producerOutput, producerSchema, "$");
  if (producerProblems.length > 0) {
    throw new Error(`producer ${edgeCase.from} output does not match ${producer.out_schema}: ${producerProblems.join("; ")}`);
  }

  // 3. Feed the real output into the real consumer.
  const consumerInputs = buildInputs(consumer, edgeCase, { [edgeCase.from]: producerOutput }, seededRandom, variant);
  const consumerSentence = `consumer ${edgeCase.to} rejected the output of ${edgeCase.from} on sample ${sampleIndex}: `;
  const consumerOutput = await runNodeOrThrow(evalNode, edgeCase.to, consumerInputs, consumerSentence);

  // 4. Check the consumer's own output when it declares a schema.
  if (consumer.out_schema === undefined) {
    return;
  }
  const consumerProblems = validateValue(consumerOutput, outputSchemaOf(edgeCase.to, edgeCase), "$");
  if (consumerProblems.length > 0) {
    throw new Error(`consumer ${edgeCase.to} output does not match ${consumer.out_schema}: ${consumerProblems.join("; ")}`);
  }
}

/** Registers one node:test test per sample of the edge. */
export function runEdgeTest(edgeCase: EdgeCase, random: EdgeRandomSource, evalNode?: EvalNode): void {
  if (edgeCase.schema_version !== 1) {
    throw infraError(`unsupported edge case schema_version ${String(edgeCase.schema_version)}`);
  }
  const nodeRunner = evalNode ?? evalNodeWithMain(process.cwd());
  assert.ok(Number.isInteger(edgeCase.samples) && edgeCase.samples >= 1, "an edge case needs at least one sample");
  for (let sampleIndex = 0; sampleIndex < edgeCase.samples; sampleIndex += 1) {
    const variant = sampleVariant(sampleIndex);
    test(`${edgeCase.from} → ${edgeCase.to} sample ${sampleIndex} (${variant})`, async () => {
      await checkEdgeSample(edgeCase, sampleIndex, nodeRunner, random);
    });
  }
}
