// fake_telemetry.ts sends telemetry the way the SDK's child process does: to the address in the run's environment.

// FakeApiRequest is one finished call to the model as the SDK logs it. "sdk" is the main loop, anything else a helper.
export type FakeApiRequest = { requestId: unknown; model: unknown; querySource: string };

// telemetryBody builds one OTLP log export. Every record also has the private fields the real SDK sends.
export function telemetryBody(apiRequests: FakeApiRequest[]): string {
  const logRecords = apiRequests.map((request) => logRecord("api_request", { request_id: request.requestId, model: request.model, query_source: request.querySource }));
  logRecords.unshift(logRecord("user_prompt", { prompt: "my secret prompt", request_id: "gen-not-a-call", model: "m/one", query_source: "helper" }));
  return JSON.stringify({ resourceLogs: [{ scopeLogs: [{ logRecords }] }] });
}

function logRecord(eventName: string, attributes: Record<string, unknown>): Record<string, unknown> {
  const allAttributes = { "event.name": eventName, "user.id": "my secret account", ...attributes };
  return { attributes: Object.entries(allAttributes).map(([key, value]) => ({ key, value: { stringValue: value } })) };
}

// postTelemetry posts a body to the receiver and returns the HTTP status.
export async function postTelemetry(environment: Record<string, string | undefined>, body: string): Promise<number> {
  const response = await fetch(String(environment.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT), { method: "POST", headers: { "Content-Type": "application/json" }, body });
  return response.status;
}

// postInChunks posts a body without its length, part by part, and returns the HTTP status.
export async function postInChunks(environment: Record<string, string | undefined>, parts: string[]): Promise<number> {
  const body = new ReadableStream({
    start(controller) {
      for (const part of parts) {
        controller.enqueue(new TextEncoder().encode(part));
      }
      controller.close();
    },
  });
  const response = await fetch(String(environment.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT), { method: "POST", body, duplex: "half" } as RequestInit);
  return response.status;
}
