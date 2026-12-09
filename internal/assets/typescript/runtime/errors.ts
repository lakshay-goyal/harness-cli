// Typed errors of the Forge TypeScript runtime.
// Only erasable TypeScript syntax is used (no enum, no parameter properties) so Node can strip the types.
// Messages hold fixed text plus names, numbers and JSON-quoted input. They never hold bodies, prompts or secrets.

const maxQuotedExpressionCharacters = 80;

// Quotes an expression as JSON and cuts it to 80 characters, never splitting a surrogate pair.
function quoteExpression(expression: string): string {
  const characters = Array.from(expression);
  if (characters.length <= maxQuotedExpressionCharacters) {
    return JSON.stringify(expression);
  }
  const shortened = characters.slice(0, maxQuotedExpressionCharacters).join("");
  return JSON.stringify(shortened) + "…";
}

// Sets the standard cause property only when a cause was given (a falsy cause still counts).
function attachCause(error: Error, hasCause: boolean, cause: unknown): void {
  if (hasCause) {
    Object.defineProperty(error, "cause", { value: cause, writable: true, configurable: true, enumerable: false });
  }
}

/** A connector (HTTP service) answered with an error status. */
export class ConnectorError extends Error {
  readonly name: string;
  readonly code: string;
  readonly connector: string;
  readonly operation: string;
  readonly status: number;
  readonly retryAfterSeconds: number | undefined;

  constructor(details: { connector: string; operation: string; status: number; retryAfterSeconds?: number; cause?: unknown }) {
    super(`${details.connector}.${details.operation} failed with status ${details.status}`);
    this.name = "ConnectorError";
    this.code = details.status === 401 || details.status === 403 ? "unauthorized" : "connector_error";
    this.connector = details.connector;
    this.operation = details.operation;
    this.status = details.status;
    this.retryAfterSeconds = details.retryAfterSeconds;
    attachCause(this, "cause" in details, details.cause);
  }
}

/** A connector call took too long. */
export class TimeoutError extends Error {
  readonly name: string;
  readonly code: string;
  readonly connector: string;
  readonly operation: string;
  readonly timeoutMilliseconds: number | undefined;

  constructor(details: { connector: string; operation: string; timeoutMilliseconds?: number; cause?: unknown }) {
    const afterText = details.timeoutMilliseconds === undefined ? "" : ` after ${details.timeoutMilliseconds} ms`;
    super(`${details.connector}.${details.operation} timed out${afterText}`);
    this.name = "TimeoutError";
    this.code = "timeout";
    this.connector = details.connector;
    this.operation = details.operation;
    this.timeoutMilliseconds = details.timeoutMilliseconds;
    attachCause(this, "cause" in details, details.cause);
  }
}

/** A connector answered, but the answer cannot be used. */
export class MalformedResponseError extends Error {
  readonly name: string;
  readonly code: string;
  readonly connector: string;
  readonly operation: string;
  readonly reason: string;

  constructor(details: { connector: string; operation: string; reason: string; cause?: unknown }) {
    super(`${details.connector}.${details.operation} returned a malformed response: ${details.reason}`);
    this.name = "MalformedResponseError";
    this.code = "malformed_response";
    this.connector = details.connector;
    this.operation = details.operation;
    this.reason = details.reason;
    attachCause(this, "cause" in details, details.cause);
  }
}

type RetryStopReason = "attempts_exhausted" | "retry_after_too_long";

/** withRetry stopped retrying. The last error is kept as lastError and as cause. */
export class RetryExhaustedError extends Error {
  readonly name: string;
  readonly code: string;
  readonly attempts: number;
  readonly reason: RetryStopReason;
  readonly lastError: unknown;

  constructor(details: { attempts: number; reason: RetryStopReason; lastError: unknown }) {
    const lastMessage = details.lastError instanceof Error ? details.lastError.message : String(details.lastError);
    super(`gave up after ${details.attempts} attempts: ${lastMessage}`);
    this.name = "RetryExhaustedError";
    this.code = "retry_exhausted";
    this.attempts = details.attempts;
    this.reason = details.reason;
    this.lastError = details.lastError;
    attachCause(this, true, details.lastError);
  }
}

/** A retry policy has a bad field. */
export class RetryPolicyError extends Error {
  readonly name: string;
  readonly code: string;
  readonly field: string;
  readonly reason: string;

  constructor(field: string, reason: string) {
    super(`invalid retry policy: ${field}: ${reason}`);
    this.name = "RetryPolicyError";
    this.code = "invalid_retry_policy";
    this.field = field;
    this.reason = reason;
  }
}

type ScheduleErrorField = "expression" | "minute" | "hour" | "day_of_month" | "month" | "day_of_week" | "time" | "interval";
type ScheduleErrorKind = "empty" | "too_long" | "field_count" | "syntax" | "out_of_range" | "reversed_range" | "never_fires" | "uneven_interval";

/** A schedule expression is invalid. The field and kind use the same strings as the Go cron package. */
export class ScheduleError extends Error {
  readonly name: string;
  readonly code: string;
  readonly expression: string;
  readonly field: ScheduleErrorField;
  readonly kind: ScheduleErrorKind;
  readonly reason: string;

  constructor(expression: string, field: ScheduleErrorField, kind: ScheduleErrorKind, reason: string) {
    super(`invalid schedule ${quoteExpression(expression)}: ${field}: ${reason}`);
    this.name = "ScheduleError";
    this.code = "invalid_schedule";
    this.expression = expression;
    this.field = field;
    this.kind = kind;
    this.reason = reason;
  }
}

/** A time zone name is not usable. */
export class ZoneError extends Error {
  readonly name: string;
  readonly code: string;
  readonly timeZone: string;
  readonly reason: string;

  constructor(timeZone: string, reason: string, cause?: unknown) {
    super(`invalid time zone ${quoteExpression(timeZone)}: ${reason}`);
    this.name = "ZoneError";
    this.code = "invalid_time_zone";
    this.timeZone = timeZone;
    this.reason = reason;
    attachCause(this, cause !== undefined, cause);
  }
}

type LlmConfigurationReason = "not_live" | "missing_api_key" | "sdk_missing";

/** The LLM client cannot be built (not live mode, no key, or no SDK). */
export class LlmConfigurationError extends Error {
  readonly name: string;
  readonly code: string;
  readonly reason: LlmConfigurationReason;

  constructor(reason: LlmConfigurationReason, message: string, cause?: unknown) {
    super(message);
    this.name = "LlmConfigurationError";
    this.code = "llm_not_configured";
    this.reason = reason;
    attachCause(this, cause !== undefined, cause);
  }
}

/** An LLM request has a bad field. */
export class LlmRequestError extends Error {
  readonly name: string;
  readonly code: string;
  readonly field: string;
  readonly reason: string;

  constructor(field: string, reason: string) {
    super(`invalid LLM request: ${field}: ${reason}`);
    this.name = "LlmRequestError";
    this.code = "invalid_llm_request";
    this.field = field;
    this.reason = reason;
  }
}

/** The model refused, ran out of tokens, or a fixture ran out of responses. */
export class LlmOutputError extends Error {
  readonly name: string;
  readonly code: string;
  readonly stopReason: string;
  readonly reason: string;

  constructor(stopReason: string, reason: string) {
    super(`LLM output is unusable: ${reason} (stop reason ${JSON.stringify(stopReason)})`);
    this.name = "LlmOutputError";
    this.code = "llm_output_unusable";
    this.stopReason = stopReason;
    this.reason = reason;
  }
}

// The types are exported here, after their declarations, so every export line in this folder is easy to scan.
export type { RetryStopReason, ScheduleErrorField, ScheduleErrorKind, LlmConfigurationReason };
