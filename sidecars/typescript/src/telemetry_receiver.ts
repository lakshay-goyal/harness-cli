// telemetry_receiver.ts finds the calls the SDK makes on its own, such as reading a web page for the model.
// They are not in the SDK's messages, but the SDK's child process can log every call to a telemetry address. For one run
// this is a small server on this computer. It keeps the generation id and the model of those helper calls and nothing
// else, so Forge can ask OpenRouter what they cost.

import { createServer } from "node:http";
import type { IncomingMessage, Server, ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { isPlainObject } from "./json_rpc.ts";
import type { HelperCall } from "./protocol_types.ts";

const localAddress = "127.0.0.1";
// mainLoopSource marks the calls the host already sees in the SDK's messages.
const mainLoopSource = "sdk";
// generationIdPattern is what OpenRouter's ids look like. Other providers have no cost record to ask for.
const generationIdPattern = /^gen-[A-Za-z0-9-]+$/;
// userSettingPattern finds telemetry the user has set up, which must not be redirected, and a proxy, which could
// carry the telemetry away from this computer.
const userSettingPattern = /^(OTEL_.*|CLAUDE_CODE_ENABLE_TELEMETRY|HTTPS?_PROXY|ALL_PROXY)$/i;

// TelemetryReceiver is a running receiver. environment holds the variables for the SDK's child process only.
export type TelemetryReceiver = { helperCalls: HelperCall[]; environment: Record<string, string>; close: () => void };

// startTelemetryReceiver starts a receiver on a free port. It gives null when the user has telemetry or a proxy, or when
// no port can be opened; Forge then estimates the cost of helper calls.
export async function startTelemetryReceiver(userEnvironment: Record<string, string | undefined>): Promise<TelemetryReceiver | null> {
  const userHasSettings = Object.entries(userEnvironment).some(([name, value]) => userSettingPattern.test(name) && value !== undefined && value !== "");
  if (userHasSettings) {
    return null;
  }
  const helperCalls: HelperCall[] = [];
  const server = createServer((request, response) => void receiveLogs(request, response, helperCalls));
  const isListening = await listenOnFreePort(server);
  if (!isListening) {
    return null;
  }
  const close = (): void => {
    server.close();
    server.closeAllConnections();
  };
  return { helperCalls, environment: telemetryEnvironment((server.address() as AddressInfo).port), close };
}

// listenOnFreePort is true once the server listens on this computer's own address.
function listenOnFreePort(server: Server): Promise<boolean> {
  return new Promise((resolve) => {
    server.once("error", () => resolve(false));
    server.listen(0, localAddress, () => resolve(true));
    server.unref(); // a receiver never keeps the host running
  });
}

// telemetryEnvironment sends the SDK's log events to the receiver. The options that log prompts or answers stay off.
function telemetryEnvironment(port: number): Record<string, string> {
  return {
    CLAUDE_CODE_ENABLE_TELEMETRY: "1",
    OTEL_LOGS_EXPORTER: "otlp",
    OTEL_EXPORTER_OTLP_PROTOCOL: "http/json",
    OTEL_EXPORTER_OTLP_ENDPOINT: `http://${localAddress}:${port}`,
    OTEL_LOGS_EXPORT_INTERVAL: "100",
  };
}

// receiveLogs reads one export, keeps its helper calls and drops the rest.
async function receiveLogs(request: IncomingMessage, response: ServerResponse, helperCalls: HelperCall[]): Promise<void> {
  try {
    const chunks: Buffer[] = [];
    for await (const chunk of request) {
      chunks.push(chunk as Buffer);
    }
    helperCalls.push(...helperCallsOf(JSON.parse(Buffer.concat(chunks).toString("utf8"))));
  } catch {
    // Odd telemetry is dropped: a missing id only means an estimated cost.
  }
  response.writeHead(200, { "Content-Type": "application/json" });
  response.end("{}");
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
