// telemetry_receiver.ts finds the calls the SDK makes on its own, such as reading a web page for the model.
// They are not in the SDK's messages, but the SDK's child process can log every call to a telemetry address. For one run
// this is a small server on this computer. It keeps the generation id and the model of those helper calls and nothing
// else, so Forge can ask OpenRouter what they cost.

import { randomUUID } from "node:crypto";
import { createServer } from "node:http";
import type { IncomingMessage, Server, ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { isPlainObject } from "./json_rpc.ts";
import type { HelperCall } from "./protocol_types.ts";
import { policyPlacesOfSystem, telemetryIsUnused } from "./telemetry_settings.ts";
import type { PolicyPlaces } from "./telemetry_settings.ts";

const localAddress = "127.0.0.1";
// maxExportBytes is the largest export the receiver reads. A larger one is dropped.
export const maxExportBytes = 4 * 1024 * 1024;
// mainLoopSource marks the calls the host already sees in the SDK's messages.
const mainLoopSource = "sdk";
// generationIdPattern is what OpenRouter's ids look like. Other providers have no cost record to ask for.
const generationIdPattern = /^gen-[A-Za-z0-9-]+$/;

// TelemetryReceiver is a running receiver. hasUnreadableCalls is true after a helper call, or an export that can hold one,
// that could not be read: its cost is missing (D103). openExportCount is how many exports of this run are being read right
// now; close() treats those as unreadable, because it does not wait for them. environment holds the variables for the SDK's
// child process only.
export type TelemetryReceiver = { helperCalls: HelperCall[]; hasUnreadableCalls: boolean; openExportCount: number; environment: Record<string, string>; close: () => void };

// startTelemetryReceiver starts a receiver on a free port, with a secret path, so an export of another run or another
// program is never counted here. It gives null when the user or an administrator has telemetry or a proxy
// (telemetry_settings.ts), or when no port can be opened; Forge then estimates the cost of helper calls.
export async function startTelemetryReceiver(userEnvironment: Record<string, string | undefined>, policyPlaces: PolicyPlaces | null = policyPlacesOfSystem()): Promise<TelemetryReceiver | null> {
  if (!telemetryIsUnused(userEnvironment, policyPlaces)) {
    return null;
  }
  const logsPath = `/${randomUUID()}/v1/logs`;
  const server = createServer((request, response) => void answerExport(request, response, logsPath, receiver));
  const close = (): void => {
    if (receiver.openExportCount > 0) {
      receiver.hasUnreadableCalls = true;
    }
    server.close();
    server.closeAllConnections();
  };
  const receiver: TelemetryReceiver = { helperCalls: [], hasUnreadableCalls: false, openExportCount: 0, environment: {}, close };
  const isListening = await listenOnFreePort(server);
  if (!isListening) {
    return null;
  }
  receiver.environment = telemetryEnvironment(`http://${localAddress}:${(server.address() as AddressInfo).port}${logsPath}`);
  return receiver;
}

// listenOnFreePort is true once the server listens on this computer's own address.
function listenOnFreePort(server: Server): Promise<boolean> {
  return new Promise((resolve) => {
    server.once("error", () => resolve(false));
    server.listen(0, localAddress, () => resolve(true));
    server.unref(); // a receiver never keeps the host running
  });
}

// telemetryEnvironment sends the SDK's log events, and nothing but these, to the receiver. The options that log prompts or
// answers stay off.
function telemetryEnvironment(logsAddress: string): Record<string, string> {
  return {
    CLAUDE_CODE_ENABLE_TELEMETRY: "1",
    OTEL_LOGS_EXPORTER: "otlp",
    OTEL_EXPORTER_OTLP_LOGS_PROTOCOL: "http/json",
    OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: logsAddress,
    OTEL_LOGS_EXPORT_INTERVAL: "100",
  };
}

// answerExport answers one request. An export of this run counts as open until its helper calls are kept, so close() never
// misses a call that is read but not kept yet.
async function answerExport(request: IncomingMessage, response: ServerResponse, logsPath: string, receiver: TelemetryReceiver): Promise<void> {
  if (request.method !== "POST" || request.url !== logsPath) {
    await readBody(request);
    answer(response, request.method !== "POST" ? 501 : 404);
    return;
  }
  receiver.openExportCount += 1;
  try {
    answer(response, await keepExport(request, receiver));
  } finally {
    receiver.openExportCount -= 1;
  }
}

// keepExport reads an export of this run, keeps its helper calls and gives the status of the answer.
async function keepExport(request: IncomingMessage, receiver: TelemetryReceiver): Promise<number> {
  const body = await readBody(request);
  if (body === null) {
    receiver.hasUnreadableCalls = true;
    return 413;
  }
  keepHelperCalls(receiver, body);
  return 200;
}

// answer sends an empty answer.
function answer(response: ServerResponse, status: number): void {
  response.writeHead(status, { "Content-Type": "application/json" });
  response.end("{}");
}

// readBody reads the whole request, or gives null when it is too large. A broken connection gives "".
async function readBody(request: IncomingMessage): Promise<string | null> {
  const chunks: Buffer[] = [];
  let byteCount = 0;
  try {
    for await (const chunk of request) {
      byteCount += (chunk as Buffer).length;
      if (byteCount <= maxExportBytes) {
        chunks.push(chunk as Buffer);
      }
    }
  } catch {
    return "";
  }
  return byteCount <= maxExportBytes ? Buffer.concat(chunks).toString("utf8") : null;
}

// keepHelperCalls adds the helper calls of an export that are not in the list yet, and notes one it cannot read. The SDK
// sends an export again when it got no answer.
function keepHelperCalls(receiver: TelemetryReceiver, body: string): void {
  let logsExport: unknown;
  try {
    logsExport = JSON.parse(body);
  } catch {
    receiver.hasUnreadableCalls = true;
    return;
  }
  for (const logRecord of logRecordsOf(logsExport).filter(isHelperCall)) {
    const newCall = helperCallOf(logRecord);
    if (newCall === null) {
      receiver.hasUnreadableCalls = true;
    } else if (!receiver.helperCalls.some((call) => call.generation_id === newCall.generation_id)) {
      receiver.helperCalls.push(newCall);
    }
  }
}

// logRecordsOf lists the log records of one export (OTLP: resourceLogs, scopeLogs, logRecords).
function logRecordsOf(logsExport: unknown): unknown[] {
  const scopeLogs = listIn(logsExport, "resourceLogs").flatMap((resourceLog) => listIn(resourceLog, "scopeLogs"));
  return scopeLogs.flatMap((scopeLog) => listIn(scopeLog, "logRecords"));
}

// isHelperCall is true for a call to a model that the SDK made on its own.
function isHelperCall(logRecord: unknown): boolean {
  return textAttribute(logRecord, "event.name") === "api_request" && textAttribute(logRecord, "query_source") !== mainLoopSource;
}

// helperCallOf reads the record of a helper call, or gives null when it has no OpenRouter id or no model.
function helperCallOf(logRecord: unknown): HelperCall | null {
  const generationId = textAttribute(logRecord, "request_id");
  const model = textAttribute(logRecord, "model");
  if (!generationIdPattern.test(generationId) || model.trim() === "") {
    return null;
  }
  return { generation_id: generationId, model };
}

// textAttribute reads one text attribute of a log record, "" when it is missing or not text.
function textAttribute(logRecord: unknown, name: string): string {
  for (const attribute of listIn(logRecord, "attributes")) {
    if (isPlainObject(attribute) && attribute.key === name && isPlainObject(attribute.value)) {
      return typeof attribute.value.stringValue === "string" ? attribute.value.stringValue : "";
    }
  }
  return "";
}

// listIn returns the list under the name, or an empty list.
function listIn(value: unknown, name: string): unknown[] {
  const list = isPlainObject(value) ? value[name] : undefined;
  return Array.isArray(list) ? list : [];
}
