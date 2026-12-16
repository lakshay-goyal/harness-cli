// Reads and checks a fault plan file (spec S35 §4.4, rows P01–P11).
// Every refusal is a SimulationError "invalid_fault_plan" whose message starts with the JSON path of the bad value.
import { readFileSync, statSync } from "node:fs";

import { nodeIdPattern } from "../ledger.ts";
import { SimulationError, quoteUserValue } from "./simulation_errors.ts";
import type { ApprovalDecision, FaultKind, FaultPlan, FaultRule } from "./simulation_types.ts";

export type { FaultKind, FaultPlan, FaultRule } from "./simulation_types.ts";

/** The most rules a plan may hold. */
export const maxFaultRules = 100;
/** The largest plan file, in bytes. */
export const maxFaultPlanBytes = 1024 * 1024;
/** How long an injected timeout takes when its rule names no timeout_seconds. */
export const defaultTimeoutSeconds = 30;

/** The largest seed, from the plan or the --seed flag: an unsigned 32-bit integer. */
export const maxSeed = 4294967295;

/** The plan used when no --faults file is given: no faults, every approval "approved". */
export const emptyFaultPlan: FaultPlan = { faults: [], approvals: {} };

const faultPlanSchemaVersion = 1;
const maxFilterCharacters = 100;
const maxRetryAfterSeconds = 3600;
const maxTimeoutSeconds = 600;
const maxPathKeyCharacters = 80;
const rootKeys = ["schema_version", "seed", "faults", "approvals"];
const ruleKeys = ["kind", "probability", "fire", "call", "from_fire", "skip_unsafe_writes", "connector", "operation", "retry_after_seconds", "timeout_seconds"];
const faultKinds = ["429", "timeout", "kill"];
const approvalDecisions = ["approved", "rejected", "timed_out"];

/** Reads a fault plan from JSON text; throws SimulationError invalid_fault_plan naming the bad JSON path. */
export function parseFaultPlan(text: string): FaultPlan {
  // 1. The text must be JSON whose root is an object with known keys only.
  const root = parseJsonText(text);
  if (!isPlainObject(root)) {
    throw refusePlan("root", "must be a JSON object");
  }
  requireOnlyKnownKeys(root, rootKeys, "");
  // 2. Read each root field; a missing optional field gets its default.
  requireSchemaVersion(root.schema_version);
  const plan: FaultPlan = { faults: readFaultRules(root.faults), approvals: readApprovals(root.approvals) };
  if (root.seed !== undefined) {
    plan.seed = readSeed(root.seed);
  }
  return plan;
}

/** Reads a fault plan file: at most 1 MiB of UTF-8 JSON, then parseFaultPlan. */
export function readFaultPlanFile(path: string): FaultPlan {
  requireSmallFile(path);
  let bytes: Buffer;
  try {
    bytes = readFileSync(path);
  } catch (cause) {
    throw refusePlan("file", `cannot read ${quoteUserValue(path)}`, cause);
  }
  let text: string;
  try {
    // ignoreBOM keeps a byte order mark in the text, so JSON.parse refuses it.
    text = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(bytes);
  } catch (cause) {
    throw refusePlan("file", `${quoteUserValue(path)} is not UTF-8 text`, cause);
  }
  return parseFaultPlan(text);
}

// requireSmallFile refuses a path that is not a file, or a file above 1 MiB, before any byte is read.
function requireSmallFile(path: string): void {
  let size: number;
  let isFile: boolean;
  try {
    const status = statSync(path);
    size = status.size;
    isFile = status.isFile();
  } catch (cause) {
    throw refusePlan("file", `cannot read ${quoteUserValue(path)}`, cause);
  }
  if (!isFile) {
    throw refusePlan("file", `${quoteUserValue(path)} is not a file`);
  }
  if (size > maxFaultPlanBytes) {
    throw refusePlan("file", `${quoteUserValue(path)} is larger than 1 MiB`);
  }
}

// refusePlan builds the invalid_fault_plan error for one JSON path.
function refusePlan(path: string, reason: string, cause?: unknown): SimulationError {
  return new SimulationError("invalid_fault_plan", `invalid fault plan: ${path}: ${reason}`, cause);
}

// parseJsonText parses the whole text, or refuses it with the path "json".
function parseJsonText(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch (cause) {
    throw refusePlan("json", "not valid JSON", cause);
  }
}

// isPlainObject reports whether a value is a JSON object: not null, not an array.
function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

// isWholeNumber reports whether a value is a safe integer from min to max.
function isWholeNumber(value: unknown, min: number, max: number): boolean {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= min && value <= max;
}

// pathKey shortens a key from the file so a message never repeats more than 80 of its characters.
function pathKey(key: string): string {
  const characters = Array.from(key);
  if (characters.length <= maxPathKeyCharacters) {
    return key;
  }
  return characters.slice(0, maxPathKeyCharacters).join("") + "…";
}

// requireOnlyKnownKeys refuses the first key of an object that is not in the allowed list.
function requireOnlyKnownKeys(value: Record<string, unknown>, allowedKeys: string[], pathPrefix: string): void {
  for (const key of Object.keys(value)) {
    if (!allowedKeys.includes(key)) {
      throw refusePlan(pathPrefix + pathKey(key), "unknown key");
    }
  }
}

// requireSchemaVersion refuses anything but schema_version 1 (P02).
function requireSchemaVersion(value: unknown): void {
  if (value !== faultPlanSchemaVersion) {
    throw refusePlan("schema_version", `must be ${faultPlanSchemaVersion}`);
  }
}

// readSeed returns the plan's seed, an integer from 0 to 4294967295 (P03).
function readSeed(value: unknown): number {
  if (!isWholeNumber(value, 0, maxSeed)) {
    throw refusePlan("seed", `must be an integer from 0 to ${maxSeed}`);
  }
  return value as number;
}

// readFaultRules returns the plan's rules; a missing list is empty (P04).
function readFaultRules(value: unknown): FaultRule[] {
  if (value === undefined) {
    return [];
  }
  if (!Array.isArray(value)) {
    throw refusePlan("faults", "must be an array of rules");
  }
  if (value.length > maxFaultRules) {
    throw refusePlan("faults", `must hold at most ${maxFaultRules} rules`);
  }
  const rules: FaultRule[] = [];
  for (let index = 0; index < value.length; index += 1) {
    rules.push(readFaultRule(value[index], `faults[${index}]`));
  }
  return rules;
}

// readFaultRule checks one rule, row by row (P05–P09), and returns it with camelCase fields.
function readFaultRule(value: unknown, path: string): FaultRule {
  if (!isPlainObject(value)) {
    throw refusePlan(path, "must be an object");
  }
  requireOnlyKnownKeys(value, ruleKeys, `${path}.`);
  const rule: FaultRule = { kind: readKind(value.kind, path) };
  readTargeting(value, rule, path);
  readCallFilters(value, rule, path);
  readKindSettings(value, rule, path);
  return rule;
}

// readKind returns "429", "timeout" or "kill" (P05).
function readKind(value: unknown, path: string): FaultKind {
  if (typeof value !== "string" || !faultKinds.includes(value)) {
    throw refusePlan(`${path}.kind`, 'must be "429", "timeout" or "kill"');
  }
  return value as FaultKind;
}

// readTargeting sets exactly one of probability or the pair fire + call; a kill needs fire + call (P06). The optional
// from_fire keeps the fires before it free of the rule.
function readTargeting(value: Record<string, unknown>, rule: FaultRule, path: string): void {
  const hasProbability = value.probability !== undefined;
  if (hasProbability) {
    rule.probability = readProbability(value.probability, path);
  }
  if (value.fire !== undefined) {
    rule.fire = readCounter(value.fire, `${path}.fire`);
  }
  if (value.call !== undefined) {
    rule.call = readCounter(value.call, `${path}.call`);
  }
  if (value.from_fire !== undefined) {
    rule.fromFire = readCounter(value.from_fire, `${path}.from_fire`);
  }
  if (hasProbability && rule.kind === "kill") {
    throw refusePlan(`${path}.probability`, "a kill rule needs fire and call, not probability");
  }
  if (hasProbability && (rule.fire !== undefined || rule.call !== undefined)) {
    throw refusePlan(`${path}.probability`, "use either probability or fire and call, not both");
  }
  if (!hasProbability && rule.fire === undefined) {
    throw refusePlan(`${path}.fire`, "a rule needs probability, or fire and call");
  }
  if (!hasProbability && rule.call === undefined) {
    throw refusePlan(`${path}.call`, "a rule needs probability, or fire and call");
  }
}

// readProbability returns a number above 0 and at most 1.
function readProbability(value: unknown, path: string): number {
  if (typeof value !== "number" || !(value > 0 && value <= 1)) {
    throw refusePlan(`${path}.probability`, "must be above 0 and at most 1");
  }
  return value;
}

// readCounter returns a fire, from_fire or call number: a safe integer of at least 1.
function readCounter(value: unknown, path: string): number {
  if (!isWholeNumber(value, 1, Number.MAX_SAFE_INTEGER)) {
    throw refusePlan(path, "must be an integer of at least 1");
  }
  return value as number;
}

// readCallFilters sets the optional connector and operation filters (P07).
function readCallFilters(value: Record<string, unknown>, rule: FaultRule, path: string): void {
  if (value.connector !== undefined) {
    rule.connector = readFilterText(value.connector, `${path}.connector`);
  }
  if (value.operation !== undefined) {
    rule.operation = readFilterText(value.operation, `${path}.operation`);
  }
}

// readFilterText returns a non-blank string of at most 100 characters.
function readFilterText(value: unknown, path: string): string {
  if (typeof value !== "string" || value.trim() === "" || Array.from(value).length > maxFilterCharacters) {
    throw refusePlan(path, `must be a non-blank string of at most ${maxFilterCharacters} characters`);
  }
  return value;
}

// readKindSettings sets retry_after_seconds (429 only, P08), timeout_seconds (timeout only, default 30, P09) and
// skip_unsafe_writes (kill only).
function readKindSettings(value: Record<string, unknown>, rule: FaultRule, path: string): void {
  if (value.skip_unsafe_writes !== undefined) {
    if (rule.kind !== "kill") {
      throw refusePlan(`${path}.skip_unsafe_writes`, "is only allowed on a kill rule");
    }
    rule.skipUnsafeWrites = readBoolean(value.skip_unsafe_writes, `${path}.skip_unsafe_writes`);
  }
  if (value.retry_after_seconds !== undefined) {
    if (rule.kind !== "429") {
      throw refusePlan(`${path}.retry_after_seconds`, "is only allowed on a 429 rule");
    }
    rule.retryAfterSeconds = readSeconds(value.retry_after_seconds, 0, maxRetryAfterSeconds, `${path}.retry_after_seconds`);
  }
  if (value.timeout_seconds !== undefined && rule.kind !== "timeout") {
    throw refusePlan(`${path}.timeout_seconds`, "is only allowed on a timeout rule");
  }
  if (rule.kind === "timeout") {
    rule.timeoutSeconds = value.timeout_seconds === undefined ? defaultTimeoutSeconds : readSeconds(value.timeout_seconds, 1, maxTimeoutSeconds, `${path}.timeout_seconds`);
  }
}

// readBoolean returns true or false.
function readBoolean(value: unknown, path: string): boolean {
  if (typeof value !== "boolean") {
    throw refusePlan(path, "must be true or false");
  }
  return value;
}

// readSeconds returns a whole number of seconds from min to max.
function readSeconds(value: unknown, min: number, max: number, path: string): number {
  if (!isWholeNumber(value, min, max)) {
    throw refusePlan(path, `must be an integer from ${min} to ${max}`);
  }
  return value as number;
}

// readApprovals returns the plan's approval decisions by node id; a missing object is empty (P10).
function readApprovals(value: unknown): Record<string, ApprovalDecision> {
  if (value === undefined) {
    return {};
  }
  if (!isPlainObject(value)) {
    throw refusePlan("approvals", "must be an object of node id to decision");
  }
  const approvals: Record<string, ApprovalDecision> = {};
  for (const nodeId of Object.keys(value)) {
    const path = `approvals.${pathKey(nodeId)}`;
    if (!nodeIdPattern.test(nodeId)) {
      throw refusePlan(path, "a node id is a lower-case letter, then lower-case letters, digits or _");
    }
    const decision = value[nodeId];
    if (typeof decision !== "string" || !approvalDecisions.includes(decision)) {
      throw refusePlan(path, 'must be "approved", "rejected" or "timed_out"');
    }
    approvals[nodeId] = decision as ApprovalDecision;
  }
  return approvals;
}
