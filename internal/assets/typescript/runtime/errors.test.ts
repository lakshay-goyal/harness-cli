import { test } from "node:test";
import assert from "node:assert/strict";
import {
  ConnectorError,
  LlmConfigurationError,
  LlmOutputError,
  LlmRequestError,
  MalformedResponseError,
  RetryExhaustedError,
  RetryPolicyError,
  ScheduleError,
  TimeoutError,
  ZoneError,
} from "./errors.ts";

// T01 (R01): each runtime error has its name, code, fields and cause.
test("each runtime error has its name, code, fields and cause", () => {
  const cause = new Error("original");

  const connector = new ConnectorError({ connector: "anthropic", operation: "messages.create", status: 429, retryAfterSeconds: 7, cause });
  assert.equal(connector.name, "ConnectorError");
  assert.equal(connector.code, "connector_error");
  assert.equal(connector.connector, "anthropic");
  assert.equal(connector.operation, "messages.create");
  assert.equal(connector.status, 429);
  assert.equal(connector.retryAfterSeconds, 7);
  assert.equal(connector.cause, cause);
  assert.ok(connector instanceof Error);

  const timeout = new TimeoutError({ connector: "anthropic", operation: "messages.create", timeoutMilliseconds: 20000, cause });
  assert.equal(timeout.name, "TimeoutError");
  assert.equal(timeout.code, "timeout");
  assert.equal(timeout.connector, "anthropic");
  assert.equal(timeout.operation, "messages.create");
  assert.equal(timeout.timeoutMilliseconds, 20000);
  assert.equal(timeout.cause, cause);

  const malformed = new MalformedResponseError({ connector: "anthropic", operation: "messages.create", reason: "output is not valid JSON", cause });
  assert.equal(malformed.name, "MalformedResponseError");
  assert.equal(malformed.code, "malformed_response");
  assert.equal(malformed.reason, "output is not valid JSON");
  assert.equal(malformed.cause, cause);

  const lastError = new ConnectorError({ connector: "anthropic", operation: "messages.create", status: 503 });
  const exhausted = new RetryExhaustedError({ attempts: 4, reason: "attempts_exhausted", lastError });
  assert.equal(exhausted.name, "RetryExhaustedError");
  assert.equal(exhausted.code, "retry_exhausted");
  assert.equal(exhausted.attempts, 4);
  assert.equal(exhausted.reason, "attempts_exhausted");
  assert.equal(exhausted.lastError, lastError);
  assert.equal(exhausted.cause, lastError);

  const policy = new RetryPolicyError("maxRetries", "must be an integer from 0 to 10");
  assert.equal(policy.name, "RetryPolicyError");
  assert.equal(policy.code, "invalid_retry_policy");
  assert.equal(policy.field, "maxRetries");
  assert.equal(policy.reason, "must be an integer from 0 to 10");

  const schedule = new ScheduleError("60 * * * *", "minute", "out_of_range", "60 is outside 0-59");
  assert.equal(schedule.name, "ScheduleError");
  assert.equal(schedule.code, "invalid_schedule");
  assert.equal(schedule.expression, "60 * * * *");
  assert.equal(schedule.field, "minute");
  assert.equal(schedule.kind, "out_of_range");
  assert.equal(schedule.reason, "60 is outside 0-59");

  const zone = new ZoneError("Mars/Base", "unknown time zone", cause);
  assert.equal(zone.name, "ZoneError");
  assert.equal(zone.code, "invalid_time_zone");
  assert.equal(zone.timeZone, "Mars/Base");
  assert.equal(zone.reason, "unknown time zone");
  assert.equal(zone.cause, cause);

  const configuration = new LlmConfigurationError("sdk_missing", "live mode needs the SDK", cause);
  assert.equal(configuration.name, "LlmConfigurationError");
  assert.equal(configuration.code, "llm_not_configured");
  assert.equal(configuration.reason, "sdk_missing");
  assert.equal(configuration.message, "live mode needs the SDK");
  assert.equal(configuration.cause, cause);

  const request = new LlmRequestError("prompt", "must not be blank");
  assert.equal(request.name, "LlmRequestError");
  assert.equal(request.code, "invalid_llm_request");
  assert.equal(request.field, "prompt");
  assert.equal(request.reason, "must not be blank");

  const output = new LlmOutputError("refusal", "refusal");
  assert.equal(output.name, "LlmOutputError");
  assert.equal(output.code, "llm_output_unusable");
  assert.equal(output.stopReason, "refusal");
  assert.equal(output.reason, "refusal");
});

// T02 (R02): error messages quote input and never include bodies.
test("error messages quote input and never include bodies", () => {
  const longExpression = "x".repeat(200) + "\nsecond line";
  const scheduleError = new ScheduleError(longExpression, "expression", "too_long", "too long");
  assert.ok(!scheduleError.message.includes("\n"), "newline must be JSON-escaped");
  assert.ok(scheduleError.message.includes("…"), "long expressions are cut with an ellipsis");
  assert.ok(!scheduleError.message.includes("x".repeat(100)), "cut to about 80 characters");
  assert.ok(scheduleError.message.startsWith("invalid schedule "));

  const withNewline = new ScheduleError("0 0 *\n* *", "expression", "syntax", "bad");
  assert.ok(withNewline.message.includes("\\n"));
  assert.ok(!withNewline.message.includes("\n"));

  const shortMessage = new ScheduleError("60 * * * *", "minute", "out_of_range", "60 is outside 0-59");
  assert.equal(shortMessage.message, 'invalid schedule "60 * * * *": minute: 60 is outside 0-59');

  const connector = new ConnectorError({ connector: "anthropic", operation: "messages.create", status: 429 });
  assert.equal(connector.message, "anthropic.messages.create failed with status 429");
  assert.ok(!("body" in connector));

  const timeoutWithTime = new TimeoutError({ connector: "anthropic", operation: "messages.create", timeoutMilliseconds: 20000 });
  assert.equal(timeoutWithTime.message, "anthropic.messages.create timed out after 20000 ms");
  const timeoutWithoutTime = new TimeoutError({ connector: "anthropic", operation: "messages.create" });
  assert.equal(timeoutWithoutTime.message, "anthropic.messages.create timed out");

  const malformed = new MalformedResponseError({ connector: "anthropic", operation: "messages.create", reason: "output is not valid JSON" });
  assert.equal(malformed.message, "anthropic.messages.create returned a malformed response: output is not valid JSON");

  const lastError = new ConnectorError({ connector: "anthropic", operation: "messages.create", status: 503 });
  const exhausted = new RetryExhaustedError({ attempts: 4, reason: "attempts_exhausted", lastError });
  assert.equal(exhausted.message, "gave up after 4 attempts: anthropic.messages.create failed with status 503");

  assert.equal(new RetryPolicyError("maxRetries", "must be an integer from 0 to 10").message, "invalid retry policy: maxRetries: must be an integer from 0 to 10");
  assert.equal(new ZoneError("Mars/Base", "unknown time zone").message, 'invalid time zone "Mars/Base": unknown time zone');
});

// T42 (R33): every runtime module loads under type stripping.
test("every S26 runtime module loads under type stripping", async () => {
  const errorsModule = await import("./errors.ts");
  const clockModule = await import("./clock.ts");
  const cronModule = await import("./cron.ts");
  const retryModule = await import("./retry.ts");
  const llmModule = await import("./llm_client.ts");
  assert.equal(typeof errorsModule.ConnectorError, "function");
  assert.equal(typeof clockModule.VirtualClock, "function");
  assert.equal(typeof cronModule.parseSchedule, "function");
  assert.equal(typeof retryModule.withRetry, "function");
  assert.equal(typeof llmModule.createAnthropicLlmClient, "function");
});

// T44 (R34): ConnectorError code is unauthorized for 401 and 403.
test("ConnectorError code is unauthorized for 401 and 403", () => {
  const expectedCodes: Array<[number, string]> = [
    [401, "unauthorized"],
    [403, "unauthorized"],
    [400, "connector_error"],
    [429, "connector_error"],
    [500, "connector_error"],
  ];
  for (const [status, expectedCode] of expectedCodes) {
    const error = new ConnectorError({ connector: "gmail", operation: "send", status });
    assert.equal(error.code, expectedCode, `status ${status}`);
  }
});

// T54 (E-H06; R01): no cause is given, no own cause property exists; a cause of any kind is kept; RetryExhaustedError keeps lastError.
test("errors only set cause when one is given and keep falsy or non-Error causes", () => {
  const withoutCause = new ConnectorError({ connector: "gmail", operation: "send", status: 500 });
  assert.equal(Object.hasOwn(withoutCause, "cause"), false);
  assert.equal(Object.hasOwn(new ZoneError("x", "y"), "cause"), false);
  assert.equal(Object.hasOwn(new LlmConfigurationError("not_live", "m"), "cause"), false);

  const zeroCause = new ConnectorError({ connector: "gmail", operation: "send", status: 500, cause: 0 });
  assert.equal(zeroCause.cause, 0);
  const emptyStringCause = new ConnectorError({ connector: "gmail", operation: "send", status: 500, cause: "" });
  assert.equal(emptyStringCause.cause, "");

  const stringExhausted = new RetryExhaustedError({ attempts: 1, reason: "attempts_exhausted", lastError: "boom" });
  assert.equal(stringExhausted.lastError, "boom");
  assert.equal(stringExhausted.cause, "boom");

  // The name must survive class-field initialisation under type stripping.
  assert.equal(new ScheduleError("x", "expression", "syntax", "r").name, "ScheduleError");
  assert.equal(new LlmOutputError("a", "b").name, "LlmOutputError");
});

// T55 (E-H07; R02): the 80 character cut never splits a surrogate pair.
test("a cut expression never ends in half of a surrogate pair", () => {
  for (let prefixLength = 76; prefixLength <= 82; prefixLength = prefixLength + 1) {
    const expression = "a".repeat(prefixLength) + "😀".repeat(20);
    const error = new ScheduleError(expression, "expression", "syntax", "bad");
    assert.ok(error.message.isWellFormed(), `prefix ${prefixLength} must give well-formed text`);
  }
});
