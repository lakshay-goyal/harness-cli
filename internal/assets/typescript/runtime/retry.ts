// Retry with backoff, jitter and Retry-After. The only waiting goes through the Clock that the caller passes in.
import type { Clock } from "./clock.ts";
import { ConnectorError, RetryExhaustedError, RetryPolicyError, TimeoutError } from "./errors.ts";

type RetryBackoff = "exponential" | "fixed" | "none";

/** How a failing call is retried. */
export interface RetryPolicy {
  retryOn: string[]; // "429" | "5xx" | "timeout" | "500"..."599"
  maxRetries: number; // retries after the first call, 0-10
  backoff: RetryBackoff;
  respectRetryAfter: boolean;
  baseDelayMilliseconds: number; // > 0 unless backoff is "none"
  maxDelayMilliseconds: number; // >= baseDelayMilliseconds
  maxRetryAfterSeconds: number; // >= 0
  seed: number; // integer; 32-bit unsigned after `>>> 0`
}

/** The failed attempt and the wait after it. */
export interface RetryRecord {
  attempt: number;
  delayMilliseconds: number;
  error: Error;
}

const maxAllowedRetries = 10;
const millisecondsInSecond = 1000;
const allowedBackoffs = ["exponential", "fixed", "none"];
const timeoutWord = "timeout";
const noBackoff = "none";
const fixedBackoff = "fixed";
const retryOnWords = ["429", "5xx", timeoutWord];
const imfFixdatePattern = /^(Mon|Tue|Wed|Thu|Fri|Sat|Sun), [0-9]{2} (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) [0-9]{4} [0-9]{2}:[0-9]{2}:[0-9]{2} GMT$/;

/** The policy that matches the spec's retry example. */
const defaultRetryPolicy: RetryPolicy = {
  retryOn: ["429", "5xx", "timeout"],
  maxRetries: 3,
  backoff: "exponential",
  respectRetryAfter: true,
  baseDelayMilliseconds: 1000,
  maxDelayMilliseconds: 60000,
  maxRetryAfterSeconds: 300,
  seed: 1,
};

/** Throws a RetryPolicyError that names the first bad field. */
function validateRetryPolicy(policy: RetryPolicy): void {
  if (!allowedBackoffs.includes(policy.backoff)) {
    throw new RetryPolicyError("backoff", "must be exponential, fixed or none");
  }
  for (const word of policy.retryOn) {
    if (!isKnownRetryOnWord(word)) {
      throw new RetryPolicyError("retryOn", `${JSON.stringify(word)} is not 429, 5xx, timeout or a code from 500 to 599`);
    }
  }
  if (!Number.isInteger(policy.maxRetries) || policy.maxRetries < 0 || policy.maxRetries > maxAllowedRetries) {
    throw new RetryPolicyError("maxRetries", `must be an integer from 0 to ${maxAllowedRetries}`);
  }
  if (policy.backoff !== noBackoff && (!Number.isInteger(policy.baseDelayMilliseconds) || policy.baseDelayMilliseconds <= 0)) {
    throw new RetryPolicyError("baseDelayMilliseconds", "must be a positive integer");
  }
  if (!(policy.maxDelayMilliseconds >= policy.baseDelayMilliseconds)) {
    throw new RetryPolicyError("maxDelayMilliseconds", "must not be below baseDelayMilliseconds");
  }
  if (!(policy.maxRetryAfterSeconds >= 0)) {
    throw new RetryPolicyError("maxRetryAfterSeconds", "must not be negative");
  }
  if (!Number.isInteger(policy.seed)) {
    throw new RetryPolicyError("seed", "must be an integer");
  }
}

// Says whether a retryOn word is one the runtime knows.
function isKnownRetryOnWord(word: string): boolean {
  return retryOnWords.includes(word) || /^5[0-9][0-9]$/.test(word);
}

/** True for 429, 5xx and timeouts, each only when its word is in retryOn. Everything else is never retried. */
export function isRetryableError(error: unknown, retryOn: string[]): boolean {
  if (error instanceof TimeoutError) {
    return retryOn.includes(timeoutWord);
  }
  if (!(error instanceof ConnectorError)) {
    return false;
  }
  if (error.status === 429) {
    return retryOn.includes("429");
  }
  if (error.status >= 500 && error.status <= 599) {
    return retryOn.includes("5xx") || retryOn.includes(String(error.status));
  }
  return false;
}

/** The wait before retry number retryNumber (1 for the first retry). Exponential backoff uses full jitter. */
export function backoffDelayMilliseconds(retryNumber: number, policy: RetryPolicy, random: () => number): number {
  if (policy.backoff === noBackoff) {
    return 0;
  }
  if (policy.backoff === fixedBackoff) {
    return policy.baseDelayMilliseconds;
  }
  const growth = policy.baseDelayMilliseconds * 2 ** (retryNumber - 1);
  const ceiling = Math.min(policy.maxDelayMilliseconds, growth);
  return Math.floor(random() * ceiling);
}

/** A small seeded random source (mulberry32). Values are in [0, 1). Never uses Math.random. */
export function createSeededRandom(seed: number): () => number {
  let state = seed >>> 0;
  return (): number => {
    state = (state + 0x6d2b79f5) >>> 0;
    let mixed = Math.imul(state ^ (state >>> 15), state | 1);
    mixed = (mixed + Math.imul(mixed ^ (mixed >>> 7), mixed | 61)) ^ mixed;
    return ((mixed ^ (mixed >>> 14)) >>> 0) / 4294967296;
  };
}

/** A 32-bit FNV-1a hash of the UTF-8 bytes of the text, used to derive a seed per run and node. */
export function seedFromText(text: string): number {
  let hash = 2166136261;
  for (const byte of new TextEncoder().encode(text)) {
    hash = Math.imul(hash ^ byte, 16777619) >>> 0;
  }
  return hash;
}

/** Reads a Retry-After header: whole seconds, or an HTTP date turned into seconds from now. Anything else is undefined. */
export function parseRetryAfterSeconds(value: string | null | undefined, now: Date): number | undefined {
  if (value === null || value === undefined) {
    return undefined;
  }
  const text = value.trim();
  if (/^[0-9]+$/.test(text)) {
    return Number(text);
  }
  if (!imfFixdatePattern.test(text)) {
    return undefined;
  }
  const dateMilliseconds = Date.parse(text);
  if (Number.isNaN(dateMilliseconds)) {
    return undefined;
  }
  return Math.max(0, Math.ceil((dateMilliseconds - now.getTime()) / millisecondsInSecond));
}

/** Calls the operation, retrying retryable failures with waits on the given clock. */
export async function withRetry<T>(
  operation: (attempt: number) => Promise<T>,
  policy: RetryPolicy,
  clock: Clock,
  onRetry?: (record: RetryRecord) => void,
): Promise<T> {
  validateRetryPolicy(policy);
  const random = createSeededRandom(policy.seed);
  const totalAttempts = policy.maxRetries + 1;
  for (let attempt = 1; attempt <= totalAttempts; attempt = attempt + 1) {
    try {
      return await operation(attempt);
    } catch (error) {
      if (!isRetryableError(error, policy.retryOn)) {
        throw error;
      }
      const failure = error as ConnectorError | TimeoutError;
      if (attempt === totalAttempts) {
        throw new RetryExhaustedError({ attempts: attempt, reason: "attempts_exhausted", lastError: failure });
      }
      if (retryAfterIsTooLong(failure, policy)) {
        throw new RetryExhaustedError({ attempts: attempt, reason: "retry_after_too_long", lastError: failure });
      }
      const delayMilliseconds = chooseDelayMilliseconds(failure, attempt, policy, random);
      onRetry?.({ attempt, delayMilliseconds, error: failure });
      await clock.sleep(delayMilliseconds);
    }
  }
  throw new RetryPolicyError("maxRetries", "the retry loop ended without a result");
}

// Returns the Retry-After seconds of a failure when the policy respects them and the value is usable.
function usableRetryAfterSeconds(failure: ConnectorError | TimeoutError, policy: RetryPolicy): number | undefined {
  if (!policy.respectRetryAfter || !(failure instanceof ConnectorError)) {
    return undefined;
  }
  const seconds = failure.retryAfterSeconds;
  if (seconds === undefined || !Number.isFinite(seconds) || seconds < 0) {
    return undefined;
  }
  return seconds;
}

// Says whether the server asked for a longer wait than the policy allows.
function retryAfterIsTooLong(failure: ConnectorError | TimeoutError, policy: RetryPolicy): boolean {
  const seconds = usableRetryAfterSeconds(failure, policy);
  return seconds !== undefined && seconds > policy.maxRetryAfterSeconds;
}

// Picks the wait: the larger of the Retry-After header and the backoff delay, always whole milliseconds.
function chooseDelayMilliseconds(failure: ConnectorError | TimeoutError, retryNumber: number, policy: RetryPolicy, random: () => number): number {
  const backoffDelay = backoffDelayMilliseconds(retryNumber, policy, random);
  const seconds = usableRetryAfterSeconds(failure, policy);
  if (seconds === undefined) {
    return backoffDelay;
  }
  return Math.max(Math.ceil(seconds * millisecondsInSecond), backoffDelay);
}

// Declarations whose bodies start with a quoted text are exported here, so every export line stays easy to scan.
export { defaultRetryPolicy, validateRetryPolicy };
export type { RetryBackoff };
