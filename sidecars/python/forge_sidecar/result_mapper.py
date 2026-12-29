"""Builds the agent.run result from the SDK's result message (R14, spec section 4.8, S07 section 4.1)."""

import math
from dataclasses import dataclass

from forge_sidecar.host_services import ABORT_REASON_BUDGET
from forge_sidecar.usage_tracker import UsageTracker, count_or, whole_token_count

STOP_REASON_COMPLETED = "completed"
STOP_REASON_MAX_TURNS = "max_turns"
STOP_REASON_BUDGET = "budget"
STOP_REASON_ABORTED = "aborted"
STOP_REASON_ERROR = "error"
STOP_REASON_LENGTH = "length"

# The model used up the SDK's tries for an answer in the asked JSON form; the provider itself works.
SUBTYPE_ANSWER_FORMAT_FAILED = "error_max_structured_output_retries"
ERROR_REASON_ANSWER_FORMAT = "answer_format"

# SDK result subtypes with their own stop reason; every other subtype is an error (D09).
STOP_REASON_BY_SUBTYPE = {
    "success": STOP_REASON_COMPLETED,
    "error_max_turns": STOP_REASON_MAX_TURNS,
    "error_max_budget_usd": STOP_REASON_BUDGET,
}

# SDK usage keys and the AgentRunResult usage keys they fill.
USAGE_FIELDS = (
    ("input_tokens", "input_tokens"),
    ("output_tokens", "output_tokens"),
    ("cache_read_input_tokens", "cache_read_tokens"),
    ("cache_creation_input_tokens", "cache_write_tokens"),
)

# SDK model_usage keys (session totals, camelCase) and the session_models keys they fill.
SESSION_MODEL_FIELDS = (
    ("inputTokens", "input_tokens"),
    ("outputTokens", "output_tokens"),
    ("thinkingTokens", "thinking_tokens"),
    ("cacheReadInputTokens", "cache_read_tokens"),
    ("cacheCreationInputTokens", "cache_write_tokens"),
)


@dataclass
class RunState:
    """What the run learned before its result: the model asked for, the init message, any abort reason, the tokens so far."""

    model: str
    init_model: str = ""
    init_session_id: str = ""
    resume_session_id: str = ""
    abort_reason: str = ""
    usage_tracker: UsageTracker | None = None


def to_agent_run_result(result_message: dict | None, run_state: RunState) -> dict:
    """Builds the AgentRunResult; result_message is None when the SDK never sent one."""
    message = result_message if result_message is not None else {}
    result = {
        "session_id": result_session_id(message, run_state),
        "final_text": result_final_text(message),
        "usage": result_usage(message, run_state),
        "stop_reason": result_stop_reason(result_message, run_state),
    }
    if result_message is not None:
        result["num_turns"] = count_or(message.get("num_turns"), 0)
    if result["stop_reason"] == STOP_REASON_ERROR and message.get("subtype") == SUBTYPE_ANSWER_FORMAT_FAILED:
        result["error_reason"] = ERROR_REASON_ANSWER_FORMAT
    if message.get("structured_output") is not None:
        result["structured_output_json"] = message["structured_output"]
    return result


def result_session_id(message: dict, run_state: RunState) -> str:
    """The result's session id, else the init session id, else the resumed one, else ""."""
    session_id = message.get("session_id")
    if isinstance(session_id, str) and session_id != "":
        return session_id
    if run_state.init_session_id != "":
        return run_state.init_session_id
    return run_state.resume_session_id


def result_final_text(message: dict) -> str:
    """The model's final answer, only for a success that is not flagged as an error."""
    if message.get("subtype") != "success" or message.get("is_error") is True:
        return ""
    final_text = message.get("result")
    if not isinstance(final_text, str):
        return ""
    return final_text


def result_usage(message: dict, run_state: RunState) -> dict:
    """Tokens and cost from the result message; anything missing or not a valid number counts as 0.

    Without a usage in the result (the run was stopped, or the SDK failed) it is what the host counted.
    """
    model = run_state.init_model or run_state.model
    sdk_usage = message.get("usage")
    if not isinstance(sdk_usage, dict):
        if run_state.usage_tracker is not None:
            return run_state.usage_tracker.usage(model)
        sdk_usage = {}
    usage: dict = {"model": model}
    for sdk_key, result_key in USAGE_FIELDS:
        usage[result_key] = whole_token_count(sdk_usage.get(sdk_key))
    usage["cost_usd"] = valid_cost(message.get("total_cost_usd"))
    session_models = result_session_models(message.get("model_usage"))
    if session_models:
        usage["session_models"] = session_models
    reported_cost = run_state.usage_tracker.reported_cost(model) if run_state.usage_tracker is not None else None
    if reported_cost is not None:
        usage["reported_cost"] = reported_cost
    if run_state.usage_tracker is not None:
        usage.update(run_state.usage_tracker.helper_call_usage())
    over_budget_tokens = run_state.usage_tracker.over_budget_tokens() if run_state.usage_tracker is not None else 0
    if over_budget_tokens > 0:
        usage["over_budget_tokens"] = over_budget_tokens
    return usage


def result_session_models(model_usage: object) -> list[dict]:
    """The session totals of every model. Anything but a dict gives none; an entry without a model or a dict is skipped."""
    if not isinstance(model_usage, dict):
        return []
    session_models = []
    for model, totals in model_usage.items():
        if not isinstance(model, str) or model.strip() == "" or not isinstance(totals, dict):
            continue
        session_model: dict = {"model": model}
        for sdk_key, result_key in SESSION_MODEL_FIELDS:
            session_model[result_key] = whole_token_count(totals.get(sdk_key))
        raw_thinking = totals.get("thinkingTokens")
        session_model["thinking_tokens_known"] = (
            isinstance(raw_thinking, int) and not isinstance(raw_thinking, bool) and raw_thinking >= 0
        )
        web_search_requests = whole_token_count(totals.get("webSearchRequests"))
        if web_search_requests > 0:
            session_model["web_search_requests"] = web_search_requests
        session_models.append(session_model)
    return session_models


def valid_cost(value: object) -> float:
    """Returns value as a float when it is a finite number >= 0 (never a bool), else 0.0."""
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        return 0.0
    if not math.isfinite(value) or value < 0:
        return 0.0
    return float(value)


def is_length_finish(result_message: dict) -> bool:
    """Reports whether the result was cut at the output limit."""
    subtype = result_message.get("subtype")
    finish_reason = result_message.get("finish_reason")
    stop_reason = result_message.get("stop_reason")
    return subtype in ("error_max_tokens", "max_tokens", "length") or finish_reason in ("length", "max_tokens") or stop_reason in ("length", "max_tokens")


def result_stop_reason(result_message: dict | None, run_state: RunState) -> str:
    """Why the run stopped: an abort reason wins, then the result subtype (D09); no result at all is an error."""
    if run_state.abort_reason == ABORT_REASON_BUDGET:
        return STOP_REASON_BUDGET
    if run_state.abort_reason != "":
        return STOP_REASON_ABORTED
    if result_message is None:
        return STOP_REASON_ERROR
    if is_length_finish(result_message):
        return STOP_REASON_LENGTH
    stop_reason = STOP_REASON_BY_SUBTYPE.get(result_message.get("subtype"), STOP_REASON_ERROR)
    # A "success" flagged as an error fails closed (Q02).
    if stop_reason == STOP_REASON_COMPLETED and result_message.get("is_error") is True:
        return STOP_REASON_ERROR
    return stop_reason
