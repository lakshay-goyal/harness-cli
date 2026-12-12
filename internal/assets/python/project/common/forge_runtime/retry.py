"""Retry with backoff, jitter and Retry-After, the same policy fields and random source as the TypeScript runtime.

A policy is the "retry" object of a node definition in forge_workflow.json:
{"retryOn": ["429", "5xx", "timeout"], "maxRetries": 3, "backoff": "exponential", "respectRetryAfter": true,
 "baseDelayMilliseconds": 1000, "maxDelayMilliseconds": 60000, "maxRetryAfterSeconds": 300, "seed": 1}
"""

import datetime
import email.utils
import math
import re

from .errors import ConnectorError, ConnectorTimeoutError, RetryExhaustedError, RetryPolicyError

_MAX_ALLOWED_RETRIES = 10
_MILLISECONDS_IN_SECOND = 1000
_ALLOWED_BACKOFFS = ("exponential", "fixed", "none")
_RETRY_ON_WORDS = ("429", "5xx", "timeout")
_STATUS_CODE_PATTERN = re.compile(r"^5[0-9][0-9]$")
_IMF_FIXDATE_PATTERN = re.compile(
    r"^(Mon|Tue|Wed|Thu|Fri|Sat|Sun), [0-9]{2} (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) [0-9]{4} "
    r"[0-9]{2}:[0-9]{2}:[0-9]{2} GMT$"
)
_UINT32_MASK = 0xFFFFFFFF

DEFAULT_RETRY_POLICY = {
    "retryOn": ["429", "5xx", "timeout"],
    "maxRetries": 3,
    "backoff": "exponential",
    "respectRetryAfter": True,
    "baseDelayMilliseconds": 1000,
    "maxDelayMilliseconds": 60000,
    "maxRetryAfterSeconds": 300,
    "seed": 1,
}


def validate_retry_policy(policy):
    """Raises RetryPolicyError naming the first bad field."""
    if policy.get("backoff") not in _ALLOWED_BACKOFFS:
        raise RetryPolicyError("backoff", "must be exponential, fixed or none")
    for word in policy.get("retryOn", []):
        if word not in _RETRY_ON_WORDS and _STATUS_CODE_PATTERN.match(str(word)) is None:
            raise RetryPolicyError("retryOn", f"{word!r} is not 429, 5xx, timeout or a code from 500 to 599")
    max_retries = policy.get("maxRetries")
    if not _is_whole_number(max_retries) or max_retries < 0 or max_retries > _MAX_ALLOWED_RETRIES:
        raise RetryPolicyError("maxRetries", f"must be an integer from 0 to {_MAX_ALLOWED_RETRIES}")
    base_delay = policy.get("baseDelayMilliseconds")
    if policy["backoff"] != "none" and (not _is_whole_number(base_delay) or base_delay <= 0):
        raise RetryPolicyError("baseDelayMilliseconds", "must be a positive integer")
    if not policy.get("maxDelayMilliseconds", 0) >= (base_delay or 0):
        raise RetryPolicyError("maxDelayMilliseconds", "must not be below baseDelayMilliseconds")
    if not policy.get("maxRetryAfterSeconds", 0) >= 0:
        raise RetryPolicyError("maxRetryAfterSeconds", "must not be negative")
    if not _is_whole_number(policy.get("seed")):
        raise RetryPolicyError("seed", "must be an integer")


def _is_whole_number(value):
    return isinstance(value, int) and not isinstance(value, bool)


def is_retryable_error(error, retry_on):
    """True for 429, 5xx and timeouts, each only when its word is in retry_on. Everything else is never retried."""
    if isinstance(error, ConnectorTimeoutError):
        return "timeout" in retry_on
    if not isinstance(error, ConnectorError):
        return False
    if error.status == 429:
        return "429" in retry_on
    if 500 <= error.status <= 599:
        return "5xx" in retry_on or str(error.status) in retry_on
    return False


def backoff_delay_milliseconds(retry_number, policy, random):
    """The wait before retry number retry_number (1 for the first retry). Exponential backoff uses full jitter."""
    if policy["backoff"] == "none":
        return 0
    if policy["backoff"] == "fixed":
        return policy["baseDelayMilliseconds"]
    growth = policy["baseDelayMilliseconds"] * 2 ** (retry_number - 1)
    ceiling = min(policy["maxDelayMilliseconds"], growth)
    return math.floor(random() * ceiling)


def _multiply_32(first, second):
    return ((first & _UINT32_MASK) * (second & _UINT32_MASK)) & _UINT32_MASK


class SeededRandom:
    """A small seeded random source (mulberry32), the same sequence as the TypeScript runtime. Values are in [0, 1)."""

    def __init__(self, seed):
        self.state = seed & _UINT32_MASK

    def __call__(self):
        self.state = (self.state + 0x6D2B79F5) & _UINT32_MASK
        mixed = _multiply_32(self.state ^ (self.state >> 15), self.state | 1)
        mixed = ((mixed + _multiply_32(mixed ^ (mixed >> 7), mixed | 61)) & _UINT32_MASK) ^ mixed
        return ((mixed ^ (mixed >> 14)) & _UINT32_MASK) / 4294967296


def seed_from_text(text):
    """A 32-bit FNV-1a hash of the UTF-8 bytes of the text, used to derive a seed per run and node."""
    hash_value = 2166136261
    for byte in text.encode("utf-8"):
        hash_value = _multiply_32(hash_value ^ byte, 16777619)
    return hash_value


def parse_retry_after_seconds(value, now):
    """Reads a Retry-After header: whole seconds, or an HTTP date turned into seconds from now. Else None."""
    if value is None:
        return None
    text = value.strip()
    if text.isdigit():
        return int(text)
    if _IMF_FIXDATE_PATTERN.match(text) is None:
        return None
    try:
        moment = email.utils.parsedate_to_datetime(text)
    except (TypeError, ValueError):
        return None
    seconds = (moment - now.astimezone(datetime.timezone.utc)).total_seconds()
    return max(0, math.ceil(seconds))


def with_retry(operation, policy, clock):
    """Calls operation(), retrying retryable failures with waits on the given clock."""
    validate_retry_policy(policy)
    random = SeededRandom(policy["seed"])
    total_attempts = policy["maxRetries"] + 1
    for attempt in range(1, total_attempts + 1):
        try:
            return operation()
        except Exception as error:
            if not is_retryable_error(error, policy["retryOn"]):
                raise
            if attempt == total_attempts:
                raise RetryExhaustedError(attempt, "attempts_exhausted", error) from error
            if _retry_after_is_too_long(error, policy):
                raise RetryExhaustedError(attempt, "retry_after_too_long", error) from error
            clock.sleep(_choose_delay_milliseconds(error, attempt, policy, random))
    raise RuntimeError("unreachable: the retry loop ended without a result")


def _usable_retry_after_seconds(error, policy):
    if not policy.get("respectRetryAfter") or not isinstance(error, ConnectorError):
        return None
    seconds = error.retry_after_seconds
    if seconds is None or not math.isfinite(seconds) or seconds < 0:
        return None
    return seconds


def _retry_after_is_too_long(error, policy):
    seconds = _usable_retry_after_seconds(error, policy)
    return seconds is not None and seconds > policy["maxRetryAfterSeconds"]


def _choose_delay_milliseconds(error, retry_number, policy, random):
    backoff_delay = backoff_delay_milliseconds(retry_number, policy, random)
    seconds = _usable_retry_after_seconds(error, policy)
    if seconds is None:
        return backoff_delay
    return max(math.ceil(seconds * _MILLISECONDS_IN_SECOND), backoff_delay)
