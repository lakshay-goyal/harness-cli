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

const localAddress = "127.0.0.1";
// maxExportBytes is the largest export the receiver reads. A larger one is dropped.
export const maxExportBytes = 4 * 1024 * 1024;
// mainLoopSource marks the calls the host already sees in the SDK's messages.
const mainLoopSource = "sdk";
// generationIdPattern is what OpenRouter's ids look like. Other providers have no cost record to ask for.
const generationIdPattern = /^gen-[A-Za-z0-9-]+$/;
// userSettingPattern finds telemetry the user has set up, which must not be redirected, and a proxy, which could
// carry the telemetry away from this computer.
const userSettingPattern = /^(OTEL_.*|CLAUDE_CODE_ENABLE_TELEMETRY|HTTPS?_PROXY|ALL_PROXY)$/i;

// TelemetryReceiver is a running receiver. environment holds the variables for the SDK's child process only.
export type TelemetryReceiver = { helperCalls: HelperCall[]; environment: Record<string, string>; close: () => void };

// startTelemetryReceiver starts a receiver on a free port, with a secret path, so an export of another run or another
// program is never counted here. It gives null when the user has telemetry or a proxy, or when
// no port can be opened; Forge then estimates the cost of helper calls.
export async function startTelemetryReceiver(userEnvironment: Record<string, string | undefined>): Promise<TelemetryReceiver | null> {
  const userHasSettings = Object.entries(userEnvironment).some(([name, value]) => userSettingPattern.test(name) && value !== undefined && value !== "");
  if (userHasSettings) {
    return null;
  }
  const helperCalls: HelperCall[] = [];
  const logsPath = `/${randomUUID()}/v1/logs`;
  const server = createServer((request, response) => void answerExport(request, response, logsPath, helperCalls));
  const isListening = await listenOnFreePort(server);
  if (!isListening) {
    return null;
  }
  const close = (): void => {
    server.close();
    server.closeAllConnections();
  };
  return { helperCalls, environment: telemetryEnvironment(`http://${localAddress}:${(server.address() as AddressInfo).port}${logsPath}`), close };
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

// answerExport reads one export of this run, keeps its helper calls and drops the rest.
async function answerExport(request: IncomingMessage, response: ServerResponse, logsPath: string, helperCalls: HelperCall[]): Promise<void> {
  const body = await readBody(request);
  let status = 200;
  if (request.url !== logsPath) {
    status = 404;
  } else if (body === null) {
    status = 413;
  } else {
    keepNewCalls(helperCalls, helperCallsIn(body));
  }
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

// keepNewCalls adds the calls that are not in the list yet. The SDK sends an export again when it got no answer.
function keepNewCalls(helperCalls: HelperCall[], newCalls: HelperCall[]): void {
  for (const newCall of newCalls) {
    if (!helperCalls.some((call) => call.generation_id === newCall.generation_id)) {
      helperCalls.push(newCall);
    }
  }
}

// helperCallsIn reads the helper calls from the text of an export. Odd text has none: a missing id only means an
// estimated cost.
function helperCallsIn(body: string): HelperCall[] {
  try {
    return helperCallsOf(JSON.parse(body));
  } catch {
    return [];
  }
}

// helperCallsOf finds the helper calls in one export (OTLP: resourceLogs, scopeLogs, logRecords).
function helperCallsOf(logsExport: unknown): HelperCall[] {
  const helperCalls: HelperCall[] = [];
  for (const resourceLog of listIn(logsExport, "resourceLogs")) {
    for (const scopeLog of listIn(resourceLog, "scopeLogs")) {
      for (const logRecord of listIn(scopeLog, "logRecords")) {
        const helperCall = helperCallOf(logRecord);
        if (helperCall !== null) {
          helperCalls.push(helperCall);
        }
      }
    }
  }
  return helperCalls;
}

// helperCallOf reads one log record, or gives null when it is not a helper call with an OpenRouter id.
function helperCallOf(logRecord: unknown): HelperCall | null {
  if (textAttribute(logRecord, "event.name") !== "api_request" || textAttribute(logRecord, "query_source") === mainLoopSource) {
    return null;
  }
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
