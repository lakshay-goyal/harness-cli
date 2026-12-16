"""The plain message dicts the SDK bridge (sdk_loader.py) produces from SDK message objects (spec section 4.7).

The rest of the host only ever sees these dicts, never an SDK class, so tests can feed the same shapes.
"""

from typing import NotRequired, TypedDict


class SystemInitMessage(TypedDict):
    """From SystemMessage with subtype "init"."""

    type: str  # "system"
    subtype: str
    session_id: str
    model: str


class AssistantMessageDict(TypedDict):
    """From AssistantMessage: content blocks are {"type": "text"|"tool_use"|"thinking", ...}."""

    type: str  # "assistant"
    message_id: str | None
    usage: dict | None
    content: list[dict]


class UserMessageDict(TypedDict):
    """From UserMessage: tool results are {"type": "tool_result", "tool_use_id", "content", "is_error"}."""

    type: str  # "user"
    content: list[dict]


class StreamEventDict(TypedDict):
    """From StreamEvent: one raw event of a streamed answer; message_start and message_delta carry its usage."""

    type: str  # "stream_event"
    event: dict


class ResultMessageDict(TypedDict):
    """From ResultMessage, or from a ResultError raised before any result (then only subtype, is_error, session_id)."""

    type: str  # "result"
    subtype: str
    is_error: bool
    session_id: str
    num_turns: NotRequired[int]
    total_cost_usd: NotRequired[float | None]
    usage: NotRequired[dict | None]
    model_usage: NotRequired[dict | None]  # model id -> its totals over the whole session
    result: NotRequired[str | None]
    structured_output: NotRequired[object]
