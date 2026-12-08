// json_rpc.ts reads one stdin line into a JSON-RPC 2.0 frame and builds the frames the host writes.
// The envelope rules are in sidecars/protocol/README.md §1; the error codes are sidecars/protocol/error_codes.json.

// The error codes of the protocol, in the order of error_codes.json.
export const errorCodeParse = -32700;
export const errorCodeInvalidRequest = -32600;
export const errorCodeMethodNotFound = -32601;
export const errorCodeInvalidParams = -32602;
export const errorCodeInternal = -32603;
export const errorCodeCapabilityNotSupported = -32001;
export const errorCodeRunAborted = -32002;
export const errorCodeUpstreamSdk = -32003;
export const errorCodeBudgetExceeded = -32004;

// RequestId is the id of a request: a JSON string or integer.
export type RequestId = string | number;

// RpcError is the "error" member of a JSON-RPC response.
export type RpcError = { code: number; message: string; data?: unknown };

// IncomingFrame is what one stdin line turned out to be.
export type IncomingFrame =
  | { kind: "request"; id: RequestId; method: string; params: Record<string, unknown> }
  | { kind: "notification"; method: string; params: Record<string, unknown> }
  | { kind: "response"; id: RequestId; result?: unknown; error?: RpcError }
  | { kind: "invalid"; id: RequestId | null; code: number; message: string };

const jsonRpcVersion = "2.0";
const parseErrorMessage = "parse error";
const invalidRequestMessage = "invalid request";

// parseFrame turns one line into a request, a notification, a response or an invalid frame.
// It never throws: every bad line becomes an "invalid" frame the host answers.
export function parseFrame(line: string): IncomingFrame {
  let value: unknown;
  try {
    value = JSON.parse(line);
  } catch {
    return invalidFrame(null, errorCodeParse, parseErrorMessage);
  }
  if (!isPlainObject(value)) {
    return invalidFrame(null, errorCodeInvalidRequest, invalidRequestMessage);
  }
  const hasId = "id" in value;
  if (hasId && !isRequestId(value.id)) {
    return invalidFrame(null, errorCodeInvalidRequest, invalidRequestMessage);
  }
  const id = hasId ? (value.id as RequestId) : null;
  if (value.jsonrpc !== jsonRpcVersion) {
    return invalidFrame(id, errorCodeInvalidRequest, invalidRequestMessage);
  }
  if (!("method" in value)) {
    return responseOrInvalid(value, id);
  }
  return requestOrInvalid(value, id);
}

// responseOrInvalid reads a frame without "method": a response carries an id and exactly one of result and error.
function responseOrInvalid(value: Record<string, unknown>, id: RequestId | null): IncomingFrame {
  const hasResult = "result" in value;
  const hasError = "error" in value;
  if (hasResult && hasError) {
    return invalidFrame(null, errorCodeInvalidRequest, invalidRequestMessage);
  }
  if (!hasResult && !hasError) {
    return invalidFrame(id, errorCodeInvalidRequest, invalidRequestMessage);
  }
  if (id === null) {
    return invalidFrame(null, errorCodeInvalidRequest, invalidRequestMessage);
  }
  return { kind: "response", id, result: value.result, error: value.error as RpcError | undefined };
}

// requestOrInvalid reads a frame with "method": a request has an id, a notification has none.
function requestOrInvalid(value: Record<string, unknown>, id: RequestId | null): IncomingFrame {
  if (typeof value.method !== "string") {
    return invalidFrame(id, errorCodeInvalidRequest, invalidRequestMessage);
  }
  if ("params" in value && !isPlainObject(value.params)) {
    return invalidFrame(id, errorCodeInvalidRequest, invalidRequestMessage);
  }
  const params = isPlainObject(value.params) ? value.params : {};
  if (id === null) {
    return { kind: "notification", method: value.method, params };
  }
  return { kind: "request", id, method: value.method, params };
}

function invalidFrame(id: RequestId | null, code: number, message: string): IncomingFrame {
  return { kind: "invalid", id, code, message };
}

// isRequestId accepts a string or an integer; a float, a boolean, an object or null is not an id.
function isRequestId(value: unknown): boolean {
  return typeof value === "string" || Number.isSafeInteger(value);
}

// isPlainObject is true for a JSON object: not null and not an array.
export function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

// resultFrame builds a successful response.
export function resultFrame(id: RequestId, result: unknown): object {
  return { jsonrpc: jsonRpcVersion, id, result };
}

// errorFrame builds an error response; "data" is written only when the error has it.
export function errorFrame(id: RequestId | null, error: RpcError): object {
  const errorMember: RpcError = { code: error.code, message: error.message };
  if (error.data !== undefined) {
    errorMember.data = error.data;
  }
  return { jsonrpc: jsonRpcVersion, id, error: errorMember };
}

// requestFrame builds a request the host sends to Forge.
export function requestFrame(id: number, method: string, params: object): object {
  return { jsonrpc: jsonRpcVersion, id, method, params };
}

// notificationFrame builds a notification (no id, never answered).
export function notificationFrame(method: string, params: object): object {
  return { jsonrpc: jsonRpcVersion, method, params };
}
