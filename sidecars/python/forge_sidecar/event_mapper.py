"""Turns the SDK bridge's message dicts into Forge agent.event payloads (R13, spec section 4.7, D20)."""

import json
from collections.abc import Callable
from datetime import datetime, timezone

EVENT_SCHEMA_VERSION = 2
MAX_EVENT_TEXT_CHARACTERS = 8192
MAX_EVENT_INPUT_BYTES = 32768
MAX_FULL_TEXT_BYTES = 256 * 1024
TRUNCATED_SUFFIX = "…[truncated]"

EVENT_ASSISTANT_TEXT = "assistant_text"
EVENT_TOOL_CALL = "tool_call"
EVENT_TOOL_RESULT = "tool_result"


def to_forge_events(message: dict, run_id: str, clock: Callable[[], datetime]) -> list[dict]:
    """Returns the events one SDK message produces: assistant and user messages only, others produce none."""
    message_type = message.get("type")
    if message_type == "assistant":
        return assistant_message_events(message, run_id, clock)
    if message_type == "user":
        return user_message_events(message, run_id, clock)
    return []


def build_forge_event(run_id: str, event_type: str, data: dict, clock: Callable[[], datetime]) -> dict:
    """Builds one ForgeEvent stamped with the clock's time in UTC."""
    return {"at": utc_timestamp(clock()), "run_id": run_id, "type": event_type, "data": data, "schema_version": EVENT_SCHEMA_VERSION}


def utc_timestamp(moment: datetime) -> str:
    """Writes moment as RFC 3339 UTC with milliseconds, for example 2026-11-28T09:00:00.000Z."""
    return moment.astimezone(timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def assistant_message_events(message: dict, run_id: str, clock: Callable[[], datetime]) -> list[dict]:
    """One assistant_text event per text block and one tool_call event per tool_use block, in order."""
    events = []
    for block in content_blocks(message):
        block_type = block.get("type")
        if block_type == "text":
            data = text_event_data(str(block.get("text", "")))
            events.append(build_forge_event(run_id, EVENT_ASSISTANT_TEXT, data, clock))
        if block_type == "tool_use":
            data = {"tool_use_id": block.get("id", ""), "tool_name": block.get("name", ""), "input": event_input(block.get("input"))}
            events.append(build_forge_event(run_id, EVENT_TOOL_CALL, data, clock))
    return events


def user_message_events(message: dict, run_id: str, clock: Callable[[], datetime]) -> list[dict]:
    """One tool_result event per tool_result block."""
    events = []
    for block in content_blocks(message):
        if block.get("type") != "tool_result":
            continue
        data = {
            "tool_use_id": block.get("tool_use_id", ""),
            "is_error": block.get("is_error") is True,
            **text_event_data(tool_result_text(block.get("content"))),
        }
        events.append(build_forge_event(run_id, EVENT_TOOL_RESULT, data, clock))
    return events


def content_blocks(message: dict) -> list[dict]:
    """Returns the message's content blocks that are dicts (a plain string content has none)."""
    content = message.get("content")
    if not isinstance(content, list):
        return []
    return [block for block in content if isinstance(block, dict)]


def tool_result_text(content: object) -> str:
    """The text of a tool result: the string itself, or its text parts joined with newlines, others as [<type>]."""
    if isinstance(content, str):
        return content
    if not isinstance(content, list):
        return ""
    parts = []
    for part in content:
        if not isinstance(part, dict):
            continue
        if part.get("type") == "text":
            parts.append(str(part.get("text", "")))
        else:
            parts.append(f"[{part.get('type')}]")
    return "\n".join(parts)


def text_event_data(text: str) -> dict:
    """The event text fields: a short text as it is; long text cut with full_text once when it fits in one line,
    else marked text_too_long."""
    if len(text) <= MAX_EVENT_TEXT_CHARACTERS:
        return {"text": text}
    data: dict = {"text": cut_text(text)}
    if len(text.encode("utf-8", "surrogatepass")) <= MAX_FULL_TEXT_BYTES:
        data["full_text"] = text
    else:
        data["text_too_long"] = True
    return data


def cut_text(text: str) -> str:
    """Cuts text to MAX_EVENT_TEXT_CHARACTERS characters and marks the cut."""
    if len(text) <= MAX_EVENT_TEXT_CHARACTERS:
        return text
    return text[:MAX_EVENT_TEXT_CHARACTERS] + TRUNCATED_SUFFIX


def event_input(tool_input: object) -> object:
    """The tool input for the event, or {"truncated": true, "bytes": n} when its JSON is over MAX_EVENT_INPUT_BYTES."""
    encoded = json.dumps(tool_input, separators=(",", ":"), ensure_ascii=False)
    byte_count = len(encoded.encode("utf-8", "surrogatepass"))
    if byte_count <= MAX_EVENT_INPUT_BYTES:
        return tool_input
    return {"truncated": True, "bytes": byte_count}
