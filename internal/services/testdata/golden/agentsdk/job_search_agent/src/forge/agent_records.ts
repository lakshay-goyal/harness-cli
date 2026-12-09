// agent_records.ts — the run record of a compiled agent: events, summary, secrets and caps (spec S58 R28, R29).
// Everything lives in <FORGE_DIR>/runs/<run-id>/: agent_events.jsonl (one event per line) and agent_run.json.
import { randomBytes } from "node:crypto";
import { appendFileSync, mkdirSync, renameSync, unlinkSync, writeFileSync } from "node:fs";
import { join } from "node:path";

import type { AgentRunSummary, ForgeEvent } from "./agent_types.ts";

// redactionMarker replaces every secret value.
export const redactionMarker = "[REDACTED]";

// The caps of D17: event text, and the JSON of a tool input.
export const maxEventTextCharacters = 8192;
export const maxToolInputBytes = 32768;

// truncatedMarker ends a text that was cut.
const truncatedMarker = "…[truncated]";

// minimumSecretLength: shorter values would blank out ordinary text, so they are never redacted.
const minimumSecretLength = 4;

// File names inside the run folder.
const eventsFileName = "agent_events.jsonl";
const summaryFileName = "agent_run.json";

// runIdPattern is the run id form of the contracts: run-<UTC yyyymmddThhmmss>-<6 hex>.
export const runIdPattern: RegExp = /^run-\d{8}T\d{6}-[0-9a-f]{6}$/;

// agentRunDirectory is the folder of one run.
export function agentRunDirectory(stateDirectory: string, runId: string): string {
  return join(stateDirectory, "runs", runId);
}

// newRunId makes a run id from the time and three random bytes.
export function newRunId(now: Date): string {
  const timePart = now.toISOString().replace(/[-:]/g, "").slice(0, 15);
  return `run-${timePart}-${randomBytes(3).toString("hex")}`;
}

// secretValues returns the values of the named environment variables that are long enough, longest first.
export function secretValues(names: string[], environment: Record<string, string | undefined>): string[] {
  const values: string[] = [];
  for (const name of names) {
    const value = environment[name];
    if (typeof value === "string" && value.length >= minimumSecretLength && !values.includes(value)) {
      values.push(value);
    }
  }
  return values.sort((left, right) => right.length - left.length);
}

// redactText replaces every secret value in a text.
export function redactText(text: string, values: string[]): string {
  let redacted = text;
  for (const value of values) {
    redacted = redacted.split(value).join(redactionMarker);
  }
  return redacted;
}

// capText cuts a text that is longer than the limit and marks the cut.
export function capText(text: string, limit: number): string {
  if (text.length <= limit) {
    return text;
  }
  return text.slice(0, limit) + truncatedMarker;
}

// redactValue returns a copy of a JSON value with every secret value in every string replaced.
export function redactValue<Value>(value: Value, values: string[]): Value {
  return mapStrings(value, (text) => redactText(text, values)) as Value;
}

// appendEvent adds one event as one line. Texts are redacted, then capped; a huge tool input becomes capped text.
export function appendEvent(directory: string, event: ForgeEvent, values: string[]): void {
  const data = capToolInput(event.data, values);
  const cleanData = mapStrings(data, (text) => capText(redactText(text, values), maxEventTextCharacters)) as Record<string, unknown>;
  const line = JSON.stringify({ ...event, data: cleanData });
  mkdirSync(directory, { recursive: true });
  appendFileSync(join(directory, eventsFileName), `${line}\n`);
}

// writeRunSummary writes agent_run.json through a temp file and a rename, so a reader never sees half a file.
export function writeRunSummary(directory: string, summary: AgentRunSummary, values: string[]): void {
  mkdirSync(directory, { recursive: true });
  const finalPath = join(directory, summaryFileName);
  const temporaryPath = `${finalPath}.${process.pid}.tmp`;
  try {
    writeFileSync(temporaryPath, `${JSON.stringify(redactValue(summary, values), null, 2)}\n`);
    renameSync(temporaryPath, finalPath);
  } catch (cause) {
    removeQuietly(temporaryPath);
    throw cause;
  }
}

// capToolInput replaces a tool input whose JSON is over the byte cap with its capped, redacted JSON text.
function capToolInput(data: Record<string, unknown>, values: string[]): Record<string, unknown> {
  if (data.input === undefined) {
    return data;
  }
  const inputText = JSON.stringify(data.input) ?? "";
  if (Buffer.byteLength(inputText, "utf8") <= maxToolInputBytes) {
    return data;
  }
  return { ...data, input: capText(redactText(inputText, values), maxToolInputBytes) };
}

// mapStrings returns a copy of a JSON value with a function applied to every string in it.
function mapStrings(value: unknown, change: (text: string) => string): unknown {
  if (typeof value === "string") {
    return change(value);
  }
  if (Array.isArray(value)) {
    return value.map((item) => mapStrings(item, change));
  }
  if (typeof value === "object" && value !== null) {
    const copy: Record<string, unknown> = {};
    for (const [key, item] of Object.entries(value)) {
      copy[key] = mapStrings(item, change);
    }
    return copy;
  }
  return value;
}

// removeQuietly deletes a file and ignores a failure: the original error is the one worth reporting.
function removeQuietly(filePath: string): void {
  try {
    unlinkSync(filePath);
  } catch {
    // nothing to remove
  }
}
