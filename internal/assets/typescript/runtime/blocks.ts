// blocks.ts is the shared runtime of spec blocks for the Node family (typescript and agent-sdk).
// It mirrors internal/assets/python/project/common/forge_runtime/blocks.py; both pass every cases.json.

import { createHash } from "node:crypto";
import { lookup } from "node:dns/promises";
import fs from "node:fs";
import { isIP } from "node:net";
import { dirname, isAbsolute, join, posix } from "node:path";

import { formatInTimeZone, nextFireTimes, parseSchedule } from "./cron.ts";
import type { Schedule } from "./cron.ts";
import { runForgeCall } from "./forge_calls.ts";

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
  fetchText?: (url: string, options: { timeoutSeconds: number; maxBytes: number; method?: string; headers?: Record<string, string> }) => Promise<any>;
  resolveHost?: (hostname: string) => Promise<string[]> | string[];
  // readOnce is set only in a simulation: it does the read of one key once and then answers from memory, so a week of
  // virtual runs calls a website once. A failed read is remembered too.
  readOnce?: <T>(key: string, read: () => Promise<T>) => Promise<T>;
  writeEmail?: (payload: Record<string, unknown>) => Promise<unknown> | unknown;
  askApproval?: (settings: Record<string, unknown>, inputs: Record<string, unknown>) => Promise<unknown> | unknown;
  environment?: Record<string, string | undefined>;
  // projectDirectory is the product folder a relative file.write path starts from.
  projectDirectory?: string;
  // liveFiles is true only in a live run: then file.write writes the real path. Every other run (tests, proofs,
  // simulations, evaluations) writes under <stateDirectory>/sandbox/files instead.
  liveFiles?: boolean;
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
      return parts.map((part) => bindingTemplateText(resolveSettings(part, context))).join("");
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
    case "http.read_each":
      return runHttpReadEach(settings, inputs, context, nodeId);
    case "list.filter":
      return runListFilter(settings, inputs, nodeId);
    case "list.limit":
      return runListLimit(settings, inputs, nodeId);
    case "list.combine":
      return runListCombine(settings, inputs, nodeId);
    case "fields.set":
      return runFieldsSet(settings, inputs, nodeId);
    case "text.format":
      return runTextFormat(settings, inputs, nodeId);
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
    case "file.write":
      return runFileWrite(settings, inputs, context, nodeId);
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

function isLocalIPv4(host: string): boolean {
  const ipv4 = host.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/);
  if (ipv4 === null) {
    return true;
  }
  const parts = [Number(ipv4[1]), Number(ipv4[2]), Number(ipv4[3]), Number(ipv4[4])];
  if (parts.some((part) => part > 255)) {
    return true;
  }
  const first = parts[0];
  const second = parts[1];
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
  if (first === 100 && second >= 64 && second <= 127) {
    return true;
  }
  return first >= 224;
}

function mappedIPv4FromIPv6(host: string): string | undefined {
  const dotted = host.match(/^::ffff:(\d+\.\d+\.\d+\.\d+)$/);
  if (dotted !== null) {
    return dotted[1];
  }
  const hex = host.match(/^::ffff:([0-9a-f]{1,4}):([0-9a-f]{1,4})$/);
  if (hex !== null) {
    const high = parseInt(hex[1], 16);
    const low = parseInt(hex[2], 16);
    return `${high >> 8}.${high & 255}.${low >> 8}.${low & 255}`;
  }
  return undefined;
}

// privateIPv6Pattern matches private (fc, fd), link-local (fe8 to feb) and multicast (ff) IPv6 addresses.
const privateIPv6Pattern = /^(f[cd]|fe[89ab]|ff)/;

export function isLocalHostname(hostname: string): boolean {
  const host = hostname.toLowerCase().replace(/^\[|\]$/g, "").replace(/\.+$/, "");
  if (host === "" || host === "localhost" || host === "ip6-localhost" || host === "ip6-loopback" || host.endsWith(".localhost") || host.endsWith(".local") || host.endsWith(".localdomain")) {
    return true;
  }
  const mapped = mappedIPv4FromIPv6(host);
  if (mapped !== undefined) {
    return isLocalIPv4(mapped);
  }
  // The first letters say something only for an IPv6 address: fda.gov is an ordinary public name.
  if (isIP(host) === 6) {
    return host === "::1" || host === "::" || host.startsWith("::ffff:") || privateIPv6Pattern.test(host);
  }
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(host)) {
    return isLocalIPv4(host);
  }
  if (/^\d+(\.\d+){0,3}$/.test(host) || host.startsWith("0x")) {
    return true;
  }
  return false;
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

async function resolveAddresses(hostname: string, context: BlockContext): Promise<string[]> {
  const host = hostname.replace(/^\[|\]$/g, "");
  if (isIP(host) !== 0) {
    return [host];
  }
  if (context.resolveHost !== undefined) {
    const addresses = await context.resolveHost(host);
    return Array.isArray(addresses) ? addresses.map(String) : [];
  }
  if (context.fetchText !== undefined) {
    return [];
  }
  try {
    const records = await lookup(host, { all: true });
    return records.map((record) => record.address);
  } catch (error) {
    throw new BlockError("fetch_failed", context.nodeId ?? defaultNodeId, `could not resolve ${host}: ${error instanceof Error ? error.message : String(error)}`);
  }
}

async function guardResolvedURL(url: URL, context: BlockContext, nodeId: string): Promise<void> {
  guardSafeURL(url.toString(), nodeId);
  const addresses = await resolveAddresses(url.hostname, context);
  for (const address of addresses) {
    if (isLocalHostname(address)) {
      throw new BlockError("unsafe_url", nodeId, "url resolves to a local or private address");
    }
  }
}

async function withTimeout<T>(operation: Promise<T>, timeoutSeconds: number, nodeId: string): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new BlockError("timeout", nodeId, `reading took longer than ${timeoutSeconds} seconds`)), timeoutSeconds * 1000);
  });
  try {
    return await Promise.race([operation, timeout]);
  } finally {
    if (timer !== undefined) {
      clearTimeout(timer);
    }
  }
}

function responseHeader(headers: unknown, wanted: string): string | undefined {
  if (!isObject(headers)) {
    return undefined;
  }
  const lowered = wanted.toLowerCase();
  for (const [key, value] of Object.entries(headers)) {
    if (key.toLowerCase() === lowered) {
      return String(value);
    }
  }
  return undefined;
}

async function fetchOneHop(url: URL, headers: Record<string, string>, timeoutSeconds: number, maxBytes: number, context: BlockContext, nodeId: string): Promise<{ status: number; headers: Record<string, string>; body: string }> {
  if (context.fetchText !== undefined) {
    const operation = Promise.resolve().then(() => context.fetchText!(url.toString(), { timeoutSeconds, maxBytes, method: "GET", headers }));
    const response = await withTimeout(operation, timeoutSeconds, nodeId);
    const responseBody = typeof response?.body === "string" ? response.body : String(response?.body ?? "");
    const rawHeaders = isObject(response?.headers) ? response.headers : {};
    const normalized: Record<string, string> = {};
    for (const key of Object.keys(rawHeaders).sort()) {
      normalized[key.toLowerCase()] = String(rawHeaders[key]);
    }
    return { status: Number(response?.status ?? 200), headers: normalized, body: responseBody };
  }
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutSeconds * 1000);
  try {
    const fetched = await fetch(url.toString(), { method: "GET", headers, redirect: "manual", signal: controller.signal });
    const responseHeaders: Record<string, string> = {};
    fetched.headers.forEach((value, key) => { responseHeaders[key.toLowerCase()] = value; });
    const chunks: Uint8Array[] = [];
    let total = 0;
    if (fetched.body !== null) {
      for await (const chunk of fetched.body as any) {
        total += chunk.length;
        if (total > maxBytes) {
          throw new BlockError("response_too_large", nodeId, `response from ${url.toString()} is larger than ${maxBytes} bytes`);
        }
        chunks.push(chunk);
      }
    }
    return { status: fetched.status, headers: responseHeaders, body: Buffer.concat(chunks).toString("utf8") };
  } catch (error) {
    if (error instanceof BlockError) {
      throw error;
    }
    if (error instanceof Error && error.name === "AbortError") {
      throw new BlockError("timeout", nodeId, `reading took longer than ${timeoutSeconds} seconds`);
    }
    throw new BlockError("fetch_failed", nodeId, `could not read ${url.toString()}: ${error instanceof Error ? error.message : String(error)}`);
  } finally {
    clearTimeout(timer);
  }
}

// safeFetch reads one URL safely. In a simulation the answer comes from memory when an earlier run already read it.
async function safeFetch(urlText: string, settings: Record<string, unknown>, context: BlockContext, nodeId: string, headers: Record<string, string>): Promise<{ status: number; headers: Record<string, string>; body: string }> {
  const read = () => runForgeCall(() => fetchFollowingRedirects(urlText, settings, context, nodeId, headers));
  if (context.readOnce === undefined) {
    return read();
  }
  // The key holds everything that can change the answer.
  const key = JSON.stringify([urlText, headers, settings.timeout_seconds ?? null, settings.max_bytes ?? null]);
  try {
    const answer = await context.readOnce(key, read);
    // Hand out a copy: a later step may change its input.
    return { status: answer.status, headers: { ...answer.headers }, body: answer.body };
  } catch (error) {
    // The remembered failure may belong to another step that read the same address, so name this one.
    if (error instanceof BlockError) {
      throw new BlockError(error.code, nodeId, error.message);
    }
    throw error;
  }
}

async function fetchFollowingRedirects(urlText: string, settings: Record<string, unknown>, context: BlockContext, nodeId: string, headers: Record<string, string>): Promise<{ status: number; headers: Record<string, string>; body: string }> {
  guardSafeURL(urlText, nodeId);
  const timeoutSeconds = numberSetting(settings, "timeout_seconds", defaultTimeoutSeconds);
  const maxBytes = numberSetting(settings, "max_bytes", defaultMaxBytes);
  let currentURL = new URL(urlText);
  for (let redirects = 0; redirects <= 5; redirects++) {
    await guardResolvedURL(currentURL, context, nodeId);
    let response: { status: number; headers: Record<string, string>; body: string };
    try {
      response = await fetchOneHop(currentURL, headers, timeoutSeconds, maxBytes, context, nodeId);
    } catch (error) {
      if (error instanceof BlockError) {
        throw error;
      }
      throw new BlockError("fetch_failed", nodeId, `could not read ${currentURL.toString()}: ${error instanceof Error ? error.message : String(error)}`);
    }
    if ([301, 302, 303, 307, 308].includes(response.status)) {
      const location = responseHeader(response.headers, "location");
      if (location !== undefined && location !== "") {
        if (redirects === 5) {
          throw new BlockError("fetch_failed", nodeId, "too many redirects");
        }
        currentURL = new URL(location, currentURL);
        continue;
      }
    }
    if (Buffer.byteLength(response.body, "utf8") > maxBytes) {
      throw new BlockError("response_too_large", nodeId, `response from ${currentURL.toString()} is larger than ${maxBytes} bytes`);
    }
    if (/<!doctype/i.test(response.body)) {
      throw new BlockError("doctype_refused", nodeId, "XML with a DOCTYPE is not accepted");
    }
    const normalizedHeaders: Record<string, string> = {};
    for (const key of Object.keys(response.headers).sort()) {
      normalizedHeaders[key.toLowerCase()] = response.headers[key];
    }
    return { status: response.status, headers: normalizedHeaders, body: response.body };
  }
  throw new BlockError("fetch_failed", nodeId, "too many redirects");
}

async function runHttpRead(settings: Record<string, unknown>, context: BlockContext, nodeId: string): Promise<unknown> {
  const urlText = String(settings.url ?? "");
  // The block's effect is "read", so no approval protects it: any method that could send data is refused here.
  const method = String(settings.method || "GET");
  if (method !== "GET") {
    throw new BlockError("invalid_settings", nodeId, `http.read only reads, so method must be GET, not ${method}`);
  }
  const rawHeaders = isObject(settings.headers) ? settings.headers : {};
  const headers: Record<string, string> = {};
  for (const key of Object.keys(rawHeaders).sort()) {
    headers[String(key)] = String(rawHeaders[key]);
  }
  return safeFetch(urlText, settings, context, nodeId, headers);
}

// The whole http.read_each step may take at most 120 seconds and read at most 10 MB, whatever max_items says.
const readEachTotalSeconds = 120;
const readEachTotalBytes = 10_000_000;

// runHttpReadEach reads one URL per list item, one after the other, so the answers keep the item order. Each URL is
// the url template with its {field} placeholder filled from the item; any failed read fails the whole step.
async function runHttpReadEach(settings: Record<string, unknown>, inputs: Record<string, unknown>, context: BlockContext, nodeId: string): Promise<unknown> {
  const items = listOrJSONListInput(inputs, nodeId);
  const maxItems = Math.max(0, Math.floor(numberSetting(settings, "max_items", defaultMaxItems)));
  const readsJSON = settings.response !== "text";
  const clock = context.clock ?? { now: () => new Date() };
  const startedAt = clock.now().getTime();
  let totalBytes = 0;
  const answers: unknown[] = [];
  for (const item of items.slice(0, maxItems)) {
    if (clock.now().getTime() - startedAt > readEachTotalSeconds * 1000) {
      throw new BlockError("read_limit", nodeId, `reading the list took longer than ${readEachTotalSeconds} seconds`);
    }
    const urlText = fillURLTemplate(String(settings.url ?? ""), item, nodeId);
    const response = await safeFetch(urlText, settings, context, nodeId, {});
    totalBytes += Buffer.byteLength(response.body, "utf8");
    if (totalBytes > readEachTotalBytes) {
      throw new BlockError("read_limit", nodeId, `the answers are larger than ${readEachTotalBytes} bytes in total`);
    }
    answers.push(readEachAnswer(response, urlText, readsJSON, nodeId));
  }
  return { items: answers };
}

// fillURLTemplate puts one item's value into every {field} of the url template, URL-encoded so a value can never
// change the host or the path around it.
function fillURLTemplate(template: string, item: unknown, nodeId: string): string {
  return template.replace(placeholderPattern, (_match, field: string) => {
    const value = placeholderValue(item, field);
    if (value === undefined || value === null || typeof value === "object") {
      throw new BlockError("missing_input", nodeId, `a list item has no plain value for {${field}}`);
    }
    return encodeURIComponent(plainText(value));
  });
}

// readEachAnswer turns one response into the list entry: the parsed JSON body, or the body text.
function readEachAnswer(response: { status: number; body: string }, urlText: string, readsJSON: boolean, nodeId: string): unknown {
  if (response.status < 200 || response.status > 299) {
    throw new BlockError("fetch_failed", nodeId, `reading ${urlText} answered status ${response.status}`);
  }
  if (!readsJSON) {
    return response.body;
  }
  try {
    return JSON.parse(response.body);
  } catch {
    throw new BlockError("invalid_json", nodeId, `the answer from ${urlText} is not JSON`);
  }
}

async function runFeedRead(settings: Record<string, unknown>, context: BlockContext, nodeId: string): Promise<unknown> {
  const urlText = String(settings.url ?? "");
  const response = await safeFetch(urlText, settings, context, nodeId, {});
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

// listOrJSONListInput reads in.items: a list, or a text that holds a JSON list (such as an http.read body).
function listOrJSONListInput(inputs: Record<string, unknown>, nodeId: string): unknown[] {
  const raw = inputs.items ?? inputs.list;
  if (Array.isArray(raw)) {
    return raw;
  }
  if (typeof raw === "string") {
    let parsed: unknown;
    try {
      parsed = JSON.parse(raw);
    } catch {
      parsed = undefined;
    }
    if (Array.isArray(parsed)) {
      return parsed;
    }
  }
  throw new BlockError("missing_input", nodeId, "this block needs an items list (a list, or a text holding a JSON list)");
}

// placeholderPattern finds the {field} placeholders of http.read_each and text.format templates.
const placeholderPattern = /\{([A-Za-z_][A-Za-z0-9_.]*)\}/g;

// placeholderValue reads one {field} of a list item: an object gives its (dotted) field, a plain value stands for itself.
function placeholderValue(item: unknown, field: string): unknown {
  if (isObject(item)) {
    return getField(item, field);
  }
  return item;
}

// plainText writes a value the same way in both runtimes: text as is, missing or null as "", lists and objects as JSON.
function plainText(value: unknown): string {
  if (value === undefined || value === null) {
    return "";
  }
  if (typeof value === "string") {
    return value;
  }
  if (typeof value === "number" || typeof value === "boolean") {
    return String(value);
  }
  return canonicalSorted(value);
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

function bindingTemplateText(value: unknown): string {
  if (typeof value === "string") {
    return value;
  }
  return canonicalSorted(value);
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

// runTextFormat renders every item with the item template and joins them: header + items + footer, no model.
function runTextFormat(settings: Record<string, unknown>, inputs: Record<string, unknown>, nodeId: string): unknown {
  const items = listOrJSONListInput(inputs, nodeId);
  const maxItems = Math.max(0, Math.floor(numberSetting(settings, "max_items", items.length)));
  const template = String(settings.item ?? "");
  const separator = typeof settings.separator === "string" ? settings.separator : "\n";
  const header = typeof settings.header === "string" ? settings.header : "";
  const footer = typeof settings.footer === "string" ? settings.footer : "";
  const lines = items.slice(0, maxItems).map((item) => template.replace(placeholderPattern, (_match, field: string) => plainText(placeholderValue(item, field))));
  return { text: header + lines.join(separator) + footer };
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
  if (context.writeEmail === undefined) {
    throw new BlockError("connector_not_configured", nodeId, "email.send needs the engine write helper");
  }
  const result: any = await context.writeEmail({ to, subject, body });
  commitPendingSeen(context);
  const messageId = isObject(result) && typeof result.message_id === "string" ? result.message_id : undefined;
  const output: Record<string, unknown> = { sent: true, to, subject };
  if (messageId !== undefined) {
    output.message_id = messageId;
  }
  return output;
}

// ---------------------------------------------------------------------------
// approval.ask: routed through the engine's human node helper
// ---------------------------------------------------------------------------

async function runApprovalAsk(settings: Record<string, unknown>, inputs: Record<string, unknown>, context: BlockContext, nodeId: string): Promise<unknown> {
  if (context.askApproval === undefined) {
    throw new BlockError("approval_not_configured", nodeId, "approval.ask needs the engine approval helper");
  }
  const result: any = await context.askApproval(settings, inputs);
  if (isObject(result) && typeof result.decidedBy === "string") {
    return { approved: true, decided_by: result.decidedBy };
  }
  return result;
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
// file.write: the real path only in a live run, the run's sandbox folder otherwise
// ---------------------------------------------------------------------------

function runFileWrite(settings: Record<string, unknown>, inputs: Record<string, unknown>, context: BlockContext, nodeId: string): unknown {
  const requestedPath = typeof settings.path === "string" ? settings.path : "";
  if (requestedPath.trim() === "" || /[\0\r\n]/.test(requestedPath)) {
    throw new BlockError("invalid_path", nodeId, "file.write needs a file path on one line");
  }
  if (typeof inputs.text !== "string") {
    throw new BlockError("missing_input", nodeId, "file.write needs in.text, the text to write");
  }
  const sandboxed = context.liveFiles !== true;
  const targetPath = sandboxed ? sandboxFilePath(context, requestedPath, nodeId) : liveFilePath(context, requestedPath);
  writeTextFile(targetPath, inputs.text, settings.mode === "append", nodeId);
  return { path: requestedPath, bytes_written: Buffer.byteLength(inputs.text, "utf8"), sandboxed };
}

// sandboxFilePath maps any path (absolute, relative, with .. or a drive letter) to a file under
// <stateDirectory>/sandbox/files, so a test or simulation can never write outside it.
export function sandboxFilePath(context: BlockContext, requestedPath: string, nodeId: string): string {
  const withoutDrive = requestedPath.replace(/\\/g, "/").replace(/^[A-Za-z]:/, "");
  const relative = posix.normalize(`/${withoutDrive}`).replace(/^\/+/, "");
  if (relative === "" || relative === ".") {
    throw new BlockError("invalid_path", nodeId, `file.write path ${requestedPath} names no file`);
  }
  return join(context.stateDirectory ?? ".forge", "sandbox", "files", ...relative.split("/"));
}

// liveFilePath is the path as written; a relative path starts at the product folder.
function liveFilePath(context: BlockContext, requestedPath: string): string {
  if (isAbsolute(requestedPath)) {
    return requestedPath;
  }
  return join(context.projectDirectory ?? process.cwd(), requestedPath);
}

// writeTextFile replaces the file atomically (temp file synced, then rename; a symlink at the target is replaced, not
// followed; the temp file is removed when writing or renaming fails) or appends and syncs.
function writeTextFile(filePath: string, text: string, append: boolean, nodeId: string): void {
  try {
    fs.mkdirSync(dirname(filePath), { recursive: true });
    if (append) {
      appendTextFile(filePath, text);
      return;
    }
    const temporaryPath = `${filePath}.forge-${process.pid}.tmp`;
    writeAndRename(temporaryPath, filePath, text);
  } catch (error) {
    throw new BlockError("write_failed", nodeId, `could not write ${filePath}: ${error instanceof Error ? error.message : String(error)}`);
  }
}

function writeAndRename(temporaryPath: string, filePath: string, text: string): void {
  try {
    const descriptor = fs.openSync(temporaryPath, "w");
    try {
      fs.writeSync(descriptor, text);
      fs.fsyncSync(descriptor);
    } finally {
      fs.closeSync(descriptor);
    }
    fs.renameSync(temporaryPath, filePath);
  } catch (error) {
    fs.rmSync(temporaryPath, { force: true });
    throw error;
  }
}

function appendTextFile(filePath: string, text: string): void {
  const descriptor = fs.openSync(filePath, "a");
  try {
    fs.writeSync(descriptor, text);
    fs.fsyncSync(descriptor);
  } finally {
    fs.closeSync(descriptor);
  }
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
