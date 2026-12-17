// blocks.ts is the shared runtime of spec blocks for the Node family (typescript and agent-sdk).
// It mirrors internal/assets/python/project/common/forge_runtime/blocks.py; both pass every cases.json.

import { createHash } from "node:crypto";
import fs from "node:fs";
import { dirname, join } from "node:path";

import { approvalFilePath, checkApproval, requestApproval } from "./approvals.ts";
import { formatInTimeZone, nextFireTimes, parseSchedule } from "./cron.ts";
import type { Schedule } from "./cron.ts";

export class BlockError extends Error {
  readonly code: string;
  readonly nodeId: string;

  constructor(code: string, nodeId: string, message: string) {
    super(message);
    this.name = "BlockError";
    this.code = code;
    this.nodeId = nodeId;
  }
}

export interface BlockSettingsValue {
  [key: string]: unknown;
}

export interface BlockContext {
  runId?: string;
  nodeId?: string;
  framework?: string;
  stateDirectory?: string;
  clock?: { now(): Date };
  outputs?: Map<string, unknown> | Record<string, unknown>;
  llm?: { complete(request: any): Promise<any> | any };
  connectors?: { get(name: string): Promise<any> | any };
  decideApproval?: (question: { nodeId: string; summary: string }) => Promise<string> | string;
  surroundings?: { trigger?: any; firedAt?: Date };
  fetchText?: (url: string, options: { timeoutSeconds: number; maxBytes: number; method?: string; headers?: Record<string, string>; body?: string }) => Promise<any>;
  environment?: Record<string, string | undefined>;
}

const defaultMaxItems = 50;
const defaultTimeoutSeconds = 10;
const defaultMaxBytes = 500_000;
const defaultRunId = "run-20261217T070000-abcdef";
const defaultNodeId = "block";
const millisecondsInDay = 24 * 60 * 60 * 1000;
const lookBackDays = [2, 35, 400, 3700];

// resolveSettings replaces runtime binding objects with values from earlier outputs.
export function resolveSettings(value: unknown, context: BlockContext): unknown {
  if (Array.isArray(value)) {
    return value.map((item) => resolveSettings(item, context));
  }
  if (value !== null && typeof value === "object") {
    const record = value as Record<string, unknown>;
    if (typeof record.$node_binding === "string" || typeof record.$python_binding === "string") {
      const binding = (record.$node_binding ?? record.$python_binding) as string;
      return readBoundValue(binding, context);
    }
    if (Array.isArray(record.$node_template) || Array.isArray(record.$python_template)) {
      const parts = (record.$node_template ?? record.$python_template) as unknown[];
      return parts.map((part) => {
        const resolved = resolveSettings(part, context);
        return typeof resolved === "string" ? resolved : String(resolved);
      }).join("");
    }
    const resolved: Record<string, unknown> = {};
    for (const [key, child] of Object.entries(record)) {
      resolved[key] = resolveSettings(child, context);
    }
    return resolved;
  }
  return value;
}

// readBoundValue reads <node>.out.<field> from earlier node outputs.
export function readBoundValue(binding: string, context: BlockContext): unknown {
  const parts = binding.split(".");
  const nodeId = parts[0];
  let output: unknown;
  const outputs = context.outputs;
  if (outputs instanceof Map) {
    output = outputs.get(nodeId);
    if (!outputs.has(nodeId)) {
      throw new BlockError("missing_input", context.nodeId ?? defaultNodeId, `no output from node ${nodeId}`);
    }
  } else if (outputs !== undefined && Object.hasOwn(outputs, nodeId)) {
    output = (outputs as Record<string, unknown>)[nodeId];
  } else {
    throw new BlockError("missing_input", context.nodeId ?? defaultNodeId, `no output from node ${nodeId}`);
  }
  let current: unknown = output;
  for (const field of parts.slice(2)) {
    if (current === null || typeof current !== "object" || Array.isArray(current) || !Object.hasOwn(current as object, field)) {
      throw new BlockError("missing_input", context.nodeId ?? defaultNodeId, `node ${nodeId} has no field ${field}`);
    }
    current = (current as Record<string, unknown>)[field];
  }
  return current;
}

export async function runBlock(block: string, rawSettings: unknown, rawInputs: unknown, context: BlockContext): Promise<unknown> {
  const settings = resolveSettings(rawSettings, context) as Record<string, unknown>;
  const inputs = (resolveSettings(rawInputs, context) ?? {}) as Record<string, unknown>;
  const nodeId = context.nodeId ?? defaultNodeId;
  switch (block) {
    case "trigger.schedule":
      return runTriggerSchedule(settings, context, nodeId);
    case "trigger.webhook":
      return {
        body: isObject(inputs.body) ? inputs.body : {},
        headers: isObject(inputs.headers) ? inputs.headers : {},
      };
    case "feed.read":
      return runFeedRead(settings, context, nodeId);
    case "http.read":
      return runHttpRead(settings, context, nodeId);
    case "list.filter":
      return runListFilter(settings, inputs, nodeId);
    case "list.limit":
      return runListLimit(settings, inputs, nodeId);
    case "list.combine":
      return runListCombine(settings, inputs, nodeId);
    case "fields.set":
      return runFieldsSet(settings, inputs, nodeId);
    case "list.new_only":
      return runListNewOnly(settings, inputs, context, nodeId);
    case "flow.condition":
      return runFlowCondition(settings, inputs, nodeId);
    case "email.send":
      return runEmailSend(settings, context, nodeId);
    case "approval.ask":
      return runApprovalAsk(settings, inputs, context, nodeId);
    case "log.write":
      return runLogWrite(settings, context, nodeId);
    case "text.write":
    case "agent.task":
      return runTextWrite(settings, inputs, context, nodeId);
    case "code.custom":
      return runCodeCustom(settings, inputs, nodeId);
  }
  throw new BlockError("unknown_block", nodeId, `unknown block ${block}`);
}

function isObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function numberSetting(settings: Record<string, unknown>, key: string, fallback: number): number {
  const value = settings[key];
  if (typeof value === "number" && Number.isFinite(value)) {
    return value;
  }
  if (typeof value === "string" && value.trim() !== "" && Number.isFinite(Number(value))) {
    return Number(value);
  }
  return fallback;
}

function hasOwn(object: Record<string, unknown>, key: string): boolean {
  return Object.hasOwn(object, key);
}

// ---------------------------------------------------------------------------
// trigger.schedule
// ---------------------------------------------------------------------------

function runTriggerSchedule(settings: Record<string, unknown>, context: BlockContext, nodeId: string): unknown {
  const now = context.clock?.now() ?? new Date();
  const firedAt = context.surroundings?.firedAt ?? now;
  const timeZone = typeof settings.tz === "string" && settings.tz.trim() !== "" ? settings.tz : "UTC";
  const cron = typeof settings.cron === "string" ? settings.cron : "";
  const windowStart = previousPlannedTime(cron, timeZone, firedAt) ?? new Date(firedAt.getTime() - millisecondsInDay);
  return {
    fired_at: firedAt.toISOString(),
    run_id: context.runId ?? defaultRunId,
    run_date: formatInTimeZone(firedAt, timeZone).slice(0, 10),
    window_start: windowStart.toISOString(),
    window_end: firedAt.toISOString(),
  };
}

function previousPlannedTime(expression: string, timeZone: string, firedAt: Date): Date | undefined {
  let schedule: Schedule;
  try {
    schedule = parseSchedule(expression);
  } catch {
    return undefined;
  }
  for (const days of lookBackDays) {
    const from = new Date(firedAt.getTime() - days * millisecondsInDay);
    const planned = nextFireTimes(schedule, timeZone, from, firedAt);
    if (planned.length > 1) {
      return planned[planned.length - 2];
    }
  }
  return undefined;
}

// ---------------------------------------------------------------------------
// Safe reading: feed.read and http.read
// ---------------------------------------------------------------------------

function isLocalHostname(hostname: string): boolean {
  const host = hostname.toLowerCase().replace(/^\[|\]$/g, "");
  if (host === "" || host === "localhost" || host.endsWith(".localhost") || host.endsWith(".local")) {
    return true;
  }
  if (host === "::1" || host === "::" || host.startsWith("fe80:") || host.startsWith("fc") || host.startsWith("fd")) {
    return true;
  }
  const ipv4 = host.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/);
  if (ipv4 === null) {
    return false;
  }
  const first = Number(ipv4[1]);
  const second = Number(ipv4[2]);
  if (first === 0 || first === 10 || first === 127) {
    return true;
  }
  if (first === 169 && second === 254) {
    return true;
  }
  if (first === 172 && second >= 16 && second <= 31) {
    return true;
  }
  if (first === 192 && second === 168) {
    return true;
  }
  return first === 100 && second >= 64 && second <= 127;
}

export function guardSafeURL(urlText: string, nodeId: string): URL {
  let parsed: URL;
  try {
    parsed = new URL(urlText);
  } catch {
    throw new BlockError("unsafe_url", nodeId, "url must be an http or https URL");
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    throw new BlockError("unsafe_url", nodeId, "url must use http or https");
  }
  if (isLocalHostname(parsed.hostname)) {
    throw new BlockError("unsafe_url", nodeId, "url must not point to a local or private address");
  }
  return parsed;
}

async function safeFetch(urlText: string, settings: Record<string, unknown>, context: BlockContext, nodeId: string, method: string, headers: Record<string, string>, body: string | undefined): Promise<{ status: number; headers: Record<string, string>; body: string }> {
  guardSafeURL(urlText, nodeId);
  const timeoutSeconds = numberSetting(settings, "timeout_seconds", defaultTimeoutSeconds);
  const maxBytes = numberSetting(settings, "max_bytes", defaultMaxBytes);
  let response: any;
  if (context.fetchText !== undefined) {
    try {
      response = await context.fetchText(urlText, { timeoutSeconds, maxBytes, method, headers, body });
    } catch (error) {
      throw new BlockError("fetch_failed", nodeId, `could not read ${urlText}: ${error instanceof Error ? error.message : String(error)}`);
    }
  } else {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), timeoutSeconds * 1000);
    try {
      const fetched = await fetch(urlText, { method, headers, body, signal: controller.signal });
      const chunks: Uint8Array[] = [];
      let total = 0;
      if (fetched.body !== null) {
        for await (const chunk of fetched.body as any) {
          total += chunk.length;
          if (total > maxBytes) {
            throw new BlockError("response_too_large", nodeId, `response from ${urlText} is larger than ${maxBytes} bytes`);
          }
          chunks.push(chunk);
        }
      }
      const responseHeaders: Record<string, string> = {};
      fetched.headers.forEach((value, key) => { responseHeaders[key.toLowerCase()] = value; });
      response = { status: fetched.status, headers: responseHeaders, body: Buffer.concat(chunks).toString("utf8") };
    } catch (error) {
      if (error instanceof BlockError) {
        throw error;
      }
      throw new BlockError("fetch_failed", nodeId, `could not read ${urlText}: ${error instanceof Error ? error.message : String(error)}`);
    } finally {
      clearTimeout(timer);
    }
  }
  const responseBody = typeof response?.body === "string" ? response.body : String(response?.body ?? "");
  if (Buffer.byteLength(responseBody, "utf8") > maxBytes) {
    throw new BlockError("response_too_large", nodeId, `response from ${urlText} is larger than ${maxBytes} bytes`);
  }
  if (/<!doctype/i.test(responseBody)) {
    throw new BlockError("doctype_refused", nodeId, "XML with a DOCTYPE is not accepted");
  }
  const normalizedHeaders: Record<string, string> = {};
  const rawHeaders = isObject(response?.headers) ? response.headers : {};
  for (const key of Object.keys(rawHeaders).sort()) {
    normalizedHeaders[key.toLowerCase()] = String(rawHeaders[key]);
  }
  return { status: Number(response?.status ?? 200), headers: normalizedHeaders, body: responseBody };
}

async function runHttpRead(settings: Record<string, unknown>, context: BlockContext, nodeId: string): Promise<unknown> {
  const urlText = String(settings.url ?? "");
  const method = typeof settings.method === "string" ? settings.method.toUpperCase() : "GET";
  const rawHeaders = isObject(settings.headers) ? settings.headers : {};
  const headers: Record<string, string> = {};
  for (const key of Object.keys(rawHeaders).sort()) {
    headers[String(key)] = String(rawHeaders[key]);
  }
  const body = typeof settings.body === "string" ? settings.body : undefined;
  return safeFetch(urlText, settings, context, nodeId, method, headers, body);
}

async function runFeedRead(settings: Record<string, unknown>, context: BlockContext, nodeId: string): Promise<unknown> {
  const urlText = String(settings.url ?? "");
  const response = await safeFetch(urlText, settings, context, nodeId, "GET", {}, undefined);
  const items = parseFeedXML(response.body);
  const maxItems = numberSetting(settings, "max_items", defaultMaxItems);
  return { items: items.slice(0, Math.max(0, Math.floor(maxItems))) };
}

function decodeXMLText(text: string): string {
  let value = text.trim();
  if (value.startsWith("<![CDATA[") && value.endsWith("]]>")) {
    value = value.slice(9, -3);
  }
  return value
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;|&apos;/g, "'")
    .replace(/&#x([0-9a-fA-F]+);/g, (_, hex) => String.fromCodePoint(parseInt(hex, 16)))
    .replace(/&#([0-9]+);/g, (_, dec) => String.fromCodePoint(parseInt(dec, 10)))
    .replace(/&amp;/g, "&");
}

function xmlTag(block: string, tagName: string): string | undefined {
  const match = block.match(new RegExp(`<${tagName}\\b[^>]*>([\\s\\S]*?)<\\/${tagName}>`, "i"));
  return match === null ? undefined : decodeXMLText(match[1]);
}

function xmlLink(block: string): string {
  const plain = xmlTag(block, "link");
  if (plain !== undefined && plain !== "") {
    return plain;
  }
  const href = block.match(/<link\b[^>]*href\s*=\s*"([^"]*)"/i) ?? block.match(/<link\b[^>]*href\s*=\s*'([^']*)'/i);
  return href === null ? "" : decodeXMLText(href[1]);
}

function normalizeDate(text: string | undefined): string | undefined {
  if (text === undefined || text.trim() === "") {
    return undefined;
  }
  const milliseconds = Date.parse(text.trim());
  if (Number.isNaN(milliseconds)) {
    return undefined;
  }
  return new Date(milliseconds).toISOString();
}

function parseFeedXML(xml: string): Array<Record<string, unknown>> {
  const items: Array<Record<string, unknown>> = [];
  const pattern = /<(item|entry)\b[^>]*>([\s\S]*?)<\/\1>/gi;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(xml)) !== null) {
    const block = match[2];
    const title = xmlTag(block, "title") ?? "";
    const link = xmlLink(block);
    const dateText = xmlTag(block, "pubDate") ?? xmlTag(block, "published") ?? xmlTag(block, "updated");
    const item: Record<string, unknown> = { title, link };
    const published = normalizeDate(dateText);
    if (published !== undefined) {
      item.published_at = published;
    }
    items.push(item);
  }
  return items;
}

// ---------------------------------------------------------------------------
// Lists and fields
// ---------------------------------------------------------------------------

function inputItems(inputs: Record<string, unknown>, nodeId: string): unknown[] {
  const items = inputs.items ?? inputs.list;
  if (!Array.isArray(items)) {
    throw new BlockError("missing_input", nodeId, "this block needs an items list");
  }
  return items;
}

function getField(item: unknown, field: string): unknown {
  if (item === null || typeof item !== "object" || Array.isArray(item)) {
    return undefined;
  }
  const record = item as Record<string, unknown>;
  if (hasOwn(record, field)) {
    return record[field];
  }
  let current: unknown = record;
  for (const part of field.split(".")) {
    if (current === null || typeof current !== "object" || Array.isArray(current) || !hasOwn(current as Record<string, unknown>, part)) {
      return undefined;
    }
    current = (current as Record<string, unknown>)[part];
  }
  return current;
}

function canonicalSorted(value: unknown): string {
  if (Array.isArray(value)) {
    return `[${value.map(canonicalSorted).join(",")}]`;
  }
  if (value !== null && typeof value === "object") {
    const record = value as Record<string, unknown>;
    return `{${Object.keys(record).sort().map((key) => `${JSON.stringify(key)}:${canonicalSorted(record[key])}`).join(",")}}`;
  }
  return JSON.stringify(value);
}

function deeplyEqual(left: unknown, right: unknown): boolean {
  if (left === right) {
    return true;
  }
  return canonicalSorted(left) === canonicalSorted(right);
}

function conditionMatches(value: unknown, settings: Record<string, unknown>): boolean {
  if (typeof settings.exists === "boolean") {
    const present = value !== undefined && value !== null;
    if (present !== settings.exists) {
      return false;
    }
  }
  if (hasOwn(settings, "equals") && !deeplyEqual(value, settings.equals)) {
    return false;
  }
  if (hasOwn(settings, "not_equals") && deeplyEqual(value, settings.not_equals)) {
    return false;
  }
  if (typeof settings.contains === "string") {
    if (typeof value === "string" && !value.includes(settings.contains)) {
      return false;
    }
    if (Array.isArray(value) && !value.some((item) => deeplyEqual(item, settings.contains))) {
      return false;
    }
    if (typeof value !== "string" && !Array.isArray(value)) {
      return false;
    }
  }
  return true;
}

function runListFilter(settings: Record<string, unknown>, inputs: Record<string, unknown>, nodeId: string): unknown {
  const items = inputItems(inputs, nodeId);
  const field = String(settings.field ?? "");
  return { items: items.filter((item) => conditionMatches(getField(item, field), settings)) };
}

function runListLimit(settings: Record<string, unknown>, inputs: Record<string, unknown>, nodeId: string): unknown {
  const items = inputItems(inputs, nodeId);
  const max = Math.max(0, Math.floor(numberSetting(settings, "max", items.length)));
  if (settings.from_end === true) {
    return { items: items.slice(Math.max(0, items.length - max)) };
  }
  return { items: items.slice(0, max) };
}

function runListCombine(settings: Record<string, unknown>, inputs: Record<string, unknown>, nodeId: string): unknown {
  let combined: unknown[] = [];
  if (Array.isArray(inputs.lists)) {
    for (const list of inputs.lists) {
      if (!Array.isArray(list)) {
        throw new BlockError("missing_input", nodeId, "list.combine needs lists of items");
      }
      combined = combined.concat(list);
    }
  } else {
    const first = inputs.first ?? inputs.a ?? inputs.items ?? [];
    const second = inputs.second ?? inputs.b ?? [];
    if (!Array.isArray(first) || !Array.isArray(second)) {
      throw new BlockError("missing_input", nodeId, "list.combine needs two lists");
    }
    combined = [...first, ...second];
  }
  if (settings.unique !== true) {
    return { items: combined };
  }
  const key = typeof settings.key === "string" && settings.key !== "" ? settings.key : undefined;
  const seen = new Set<string>();
  const uniqueItems: unknown[] = [];
  for (const item of combined) {
    const keyText = key !== undefined ? String(getField(item, key) ?? "") : canonicalSorted(item);
    if (seen.has(keyText)) {
      continue;
    }
    seen.add(keyText);
    uniqueItems.push(item);
  }
  return { items: uniqueItems };
}

function runFieldsSet(settings: Record<string, unknown>, inputs: Record<string, unknown>, nodeId: string): unknown {
  const fields = settings.fields;
  if (!isObject(fields)) {
    throw new BlockError("invalid_settings", nodeId, "fields.set needs a fields object");
  }
  let base: Record<string, unknown>;
  if (isObject(inputs.item)) {
    base = { ...inputs.item };
  } else if (Array.isArray(inputs.items)) {
    return { items: inputs.items.map((item) => ({ ...(isObject(item) ? item : {}), ...fields })) };
  } else {
    base = { ...inputs };
  }
  return { ...base, ...fields };
}

// ---------------------------------------------------------------------------
// list.new_only: pending keys are committed only after a successful email.send
// ---------------------------------------------------------------------------

function statePath(context: BlockContext, ...parts: string[]): string {
  return join(context.stateDirectory ?? ".forge", "blocks", ...parts);
}

function readSeenKeys(context: BlockContext, nodeId: string): string[] {
  const filePath = statePath(context, `${nodeId}.seen.json`);
  if (!fs.existsSync(filePath)) {
    return [];
  }
  const parsed = JSON.parse(fs.readFileSync(filePath, "utf8"));
  return Array.isArray(parsed?.keys) ? parsed.keys.map((key: unknown) => String(key)) : [];
}

function writeJSONFile(filePath: string, value: unknown): void {
  fs.mkdirSync(dirname(filePath), { recursive: true });
  fs.writeFileSync(filePath, `${JSON.stringify(value)}\n`, "utf8");
}

function runListNewOnly(settings: Record<string, unknown>, inputs: Record<string, unknown>, context: BlockContext, nodeId: string): unknown {
  const items = inputItems(inputs, nodeId);
  const keyField = String(settings.key ?? "link");
  const seen = new Set(readSeenKeys(context, nodeId));
  const newItems: unknown[] = [];
  const keys: string[] = [];
  for (const item of items) {
    const rawKey = getField(item, keyField);
    const key = rawKey === undefined || rawKey === null ? canonicalSorted(item) : String(rawKey);
    if (seen.has(key)) {
      continue;
    }
    seen.add(key);
    keys.push(key);
    newItems.push(item);
  }
  writeJSONFile(statePath(context, `${nodeId}.pending.json`), {
    schema_version: 1,
    run_id: context.runId ?? defaultRunId,
    keys,
  });
  return { items: newItems, seen_keys: keys };
}

function commitPendingSeen(context: BlockContext): void {
  const folder = statePath(context);
  if (!fs.existsSync(folder)) {
    return;
  }
  const runId = context.runId ?? defaultRunId;
  for (const fileName of fs.readdirSync(folder).filter((name) => name.endsWith(".pending.json")).sort()) {
    const pendingPath = join(folder, fileName);
    const pending = JSON.parse(fs.readFileSync(pendingPath, "utf8"));
    if (pending?.run_id !== runId || !Array.isArray(pending?.keys)) {
      continue;
    }
    const nodeId = fileName.slice(0, -".pending.json".length);
    const seenPath = join(folder, `${nodeId}.seen.json`);
    const existing = readSeenKeys(context, nodeId);
    const merged = [...existing];
    for (const key of pending.keys.map((value: unknown) => String(value))) {
      if (!merged.includes(key)) {
        merged.push(key);
      }
    }
    writeJSONFile(seenPath, { schema_version: 1, keys: merged });
    fs.unlinkSync(pendingPath);
  }
}

// ---------------------------------------------------------------------------
// flow.condition
// ---------------------------------------------------------------------------

function runFlowCondition(settings: Record<string, unknown>, inputs: Record<string, unknown>, nodeId: string): unknown {
  const base = isObject(inputs.item) ? inputs.item : inputs;
  const field = String(settings.field ?? "");
  const passed = conditionMatches(getField(base, field), settings);
  const take: string[] = [];
  const target = passed ? settings.true_node : settings.false_node;
  if (typeof target === "string" && target !== "") {
    take.push(target);
  }
  return { passed, take };
}

// ---------------------------------------------------------------------------
// email.send: Gmail connector and commit pending seen keys only after success
// ---------------------------------------------------------------------------

async function runEmailSend(settings: Record<string, unknown>, context: BlockContext, nodeId: string): Promise<unknown> {
  const to = String(settings.to ?? "");
  const subject = String(settings.subject ?? "");
  const body = String(settings.body ?? "");
  if (context.connectors === undefined) {
    throw new BlockError("connector_not_configured", nodeId, "email.send needs the gmail connector");
  }
  let connector: any;
  try {
    connector = await context.connectors.get("gmail");
  } catch (error) {
    throw new BlockError("connector_not_configured", nodeId, `gmail connector failed: ${error instanceof Error ? error.message : String(error)}`);
  }
  let result: any;
  try {
    result = await connector.call("send", { to, subject, body });
  } catch (error) {
    throw new BlockError("send_failed", nodeId, `gmail send failed: ${error instanceof Error ? error.message : String(error)}`);
  }
  commitPendingSeen(context);
  const messageId = isObject(result) && typeof result.message_id === "string" ? result.message_id : undefined;
  const output: Record<string, unknown> = { sent: true, to, subject };
  if (messageId !== undefined) {
    output.message_id = messageId;
  }
  return output;
}

// ---------------------------------------------------------------------------
// approval.ask: existing approval file, waits until approved
// ---------------------------------------------------------------------------

function parseDurationMilliseconds(text: string): number {
  const pattern = /^(?:[0-9]+(?:\.[0-9]+)?(?:ms|s|m|h))+$/;
  if (!pattern.test(text.trim())) {
    return -1;
  }
  const units: Record<string, number> = { ms: 1, s: 1000, m: 60_000, h: 3_600_000 };
  let total = 0;
  for (const match of text.trim().matchAll(/([0-9]+(?:\.[0-9]+)?)(ms|s|m|h)/g)) {
    total += Number(match[1]) * units[match[2]];
  }
  return Math.round(total);
}

async function runApprovalAsk(settings: Record<string, unknown>, inputs: Record<string, unknown>, context: BlockContext, nodeId: string): Promise<unknown> {
  const channel = String(settings.channel ?? "");
  const summary = typeof settings.message === "string" && settings.message.trim() !== ""
    ? settings.message
    : `approve what node ${nodeId} passes on`;
  const timeoutText = typeof settings.timeout === "string" && settings.timeout.trim() !== "" ? settings.timeout.trim() : "24h";
  const timeoutMilliseconds = parseDurationMilliseconds(timeoutText);
  if (timeoutMilliseconds <= 0) {
    throw new BlockError("invalid_settings", nodeId, "approval timeout must be a duration such as 30m or 24h");
  }
  if (context.decideApproval !== undefined) {
    const decision = await context.decideApproval({ nodeId, summary });
    if (decision === "approved") {
      return { approved: true, decided_by: "person" };
    }
    throw new BlockError("approval_rejected", nodeId, `node ${nodeId} was not approved (${decision})`);
  }
  const runId = context.runId ?? defaultRunId;
  const clock = context.clock ?? { now: () => new Date() };
  const path = approvalFilePath(context.stateDirectory ?? ".forge", runId);
  const entry = checkApproval(path, nodeId, () => clock.now());
  if (entry === undefined) {
    requestApproval(path, {
      run_id: runId,
      node_id: nodeId,
      channel,
      summary,
      payload: inputs,
      timeoutMilliseconds,
    }, () => clock.now());
  }
  if (entry === undefined || entry.status === "pending") {
    throw new BlockError("awaiting_approval", nodeId, `node ${nodeId} is waiting for approval`);
  }
  if (entry.status !== "approved") {
    throw new BlockError("approval_rejected", nodeId, `node ${nodeId} was not approved (${entry.status})`);
  }
  return { approved: true, decided_by: entry.decided_by ?? "person" };
}

// ---------------------------------------------------------------------------
// log.write: append one line to logs/failures.log
// ---------------------------------------------------------------------------

function runLogWrite(settings: Record<string, unknown>, context: BlockContext, nodeId: string): unknown {
  const message = String(settings.message ?? "").split(/\s+/).filter((part) => part !== "").join(" ");
  const level = typeof settings.level === "string" ? settings.level : "info";
  const clock = context.clock ?? { now: () => new Date() };
  const now = clock.now().toISOString();
  const line = `${now} ${context.runId ?? defaultRunId} ${nodeId} log.write ${level} ${message}\n`;
  const filePath = join(context.stateDirectory ?? ".forge", "logs", "failures.log");
  fs.mkdirSync(dirname(filePath), { recursive: true });
  const descriptor = fs.openSync(filePath, "a");
  try {
    fs.writeSync(descriptor, line);
    fs.fsyncSync(descriptor);
  } finally {
    fs.closeSync(descriptor);
  }
  return { logged: true, path: "logs/failures.log" };
}

// ---------------------------------------------------------------------------
// text.write and agent.task: one model call (framework-specific wrappers use the same engine step)
// ---------------------------------------------------------------------------

async function runTextWrite(settings: Record<string, unknown>, inputs: Record<string, unknown>, context: BlockContext, nodeId: string): Promise<unknown> {
  if (context.llm === undefined) {
    throw new BlockError("llm_not_configured", nodeId, "this block needs a model client");
  }
  let prompt = String(settings.prompt ?? "");
  if (Object.keys(inputs).length > 0) {
    prompt += "\n\nInput data:\n" + canonicalSorted(inputs);
  }
  const request: Record<string, unknown> = { prompt, maxTokens: 4096 };
  if (typeof settings.model === "string" && settings.model !== "") {
    request.model = settings.model;
  }
  if (typeof settings.system === "string" && settings.system !== "") {
    request.system = settings.system;
  }
  let response: any;
  try {
    response = await context.llm.complete(request);
  } catch (error) {
    throw new BlockError("llm_failed", nodeId, `model call failed: ${error instanceof Error ? error.message : String(error)}`);
  }
  const text = typeof response === "string" ? response : typeof response?.text === "string" ? response.text : "";
  return { text };
}

function runCodeCustom(settings: Record<string, unknown>, inputs: Record<string, unknown>, nodeId: string): unknown {
  const language = typeof settings.language === "string" ? settings.language : "typescript";
  if (language === "typescript" || language === "javascript") {
    throw new BlockError("code_custom_written", nodeId, "code.custom source runs from its generated file, not runBlock");
  }
  if (language === "python") {
    throw new BlockError("code_custom_written", nodeId, "code.custom source runs from its generated file, not runBlock");
  }
  throw new BlockError("invalid_settings", nodeId, `unknown language ${language}`);
}
