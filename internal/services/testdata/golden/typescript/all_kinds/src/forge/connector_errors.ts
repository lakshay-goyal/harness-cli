// connector_errors.ts turns the errors a connector client throws into the errors the runtime understands
// (spec S34 R29): withRetry retries ConnectorError and TimeoutError, and performOnce releases a key on a 4xx.

import { ConnectorCallError } from "../runtime/connector_client.ts";
import { ConnectorError, MalformedResponseError, TimeoutError } from "../runtime/errors.ts";

// malformedReason is the reason every malformed connector answer carries.
const malformedReason = "connector returned a malformed result";

// toRuntimeError maps a ConnectorCallError to ConnectorError, TimeoutError or MalformedResponseError.
// tool_error, invalid_input and every other error are returned unchanged.
export function toRuntimeError(error: unknown): unknown {
  if (!(error instanceof ConnectorCallError)) {
    return error;
  }
  const where = { connector: error.connector, operation: error.operation };
  if (error.kind === "status") {
    return new ConnectorError({ ...where, status: error.status ?? 0, retryAfterSeconds: error.retryAfterSeconds, cause: error });
  }
  if (error.kind === "timeout") {
    return new TimeoutError({ ...where, cause: error });
  }
  if (error.kind === "malformed") {
    return new MalformedResponseError({ ...where, reason: malformedReason, cause: error });
  }
  return error;
}

// callMapped awaits the operation and throws any ConnectorCallError as its runtime error.
export async function callMapped(operation: () => Promise<unknown>): Promise<unknown> {
  try {
    return await operation();
  } catch (error) {
    throw toRuntimeError(error);
  }
}
