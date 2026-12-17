"""Maps agent.run params to the SDK-neutral QueryOptions the bridge turns into ClaudeAgentOptions (R12, section 4.6).

There is deliberately no allowed_tools and no permission_mode here: the bridge always uses permission_mode
"default" and never pre-approves a tool, so every tool call reaches Forge's gate (D02, D05).
"""

import functools
import logging
from collections.abc import Awaitable, Callable
from dataclasses import dataclass

from forge_sidecar.protocol_types import AgentRunParams
from forge_sidecar.tool_gate import GateDecision, ToolGate

# Answer budget kept above the thinking token limit (S09 step 7).
THINKING_ANSWER_ROOM_TOKENS = 1024


@dataclass(frozen=True)
class QueryOptions:
    """Everything one SDK session needs; None means "not set"."""

    tools: list[str]
    system_prompt: str | None
    model: str
    max_turns: int | None
    output_schema: dict | None
    resume: str | None
    cwd: str | None
    pre_tool_use_hook: Callable[[dict, str | None], Awaitable[GateDecision]]
    can_use_tool: Callable[[str, dict, str], Awaitable[GateDecision]]
    on_sdk_stderr: Callable[[str], None]
    # The fixed thinking level as SDK options: thinking config and effort, or None when absent/off.
    thinking: dict | None = None
    effort: str | None = None
    max_tokens: int | None = None
    # Variables added to the environment of the SDK's child process.
    environment: dict[str, str] | None = None


def to_query_options(params: AgentRunParams, gate: ToolGate, logger: logging.Logger) -> QueryOptions:
    """Builds the session options of one validated agent.run; blank optional fields are left unset."""
    return QueryOptions(
        tools=list(params.get("allowed_tools", [])),
        system_prompt=params.get("system_prompt") or None,
        model=params["model"],
        max_turns=params.get("max_turns"),
        output_schema=without_schema_dialect(params.get("output_schema_json")),
        resume=params.get("resume_session_id") or None,
        cwd=params.get("working_directory") or None,
        pre_tool_use_hook=gate.decide_for_hook,
        can_use_tool=gate.decide,
        on_sdk_stderr=functools.partial(log_sdk_stderr, logger),
        **thinking_options(params.get("thinking_level"), params.get("thinking_token_limit")),
    )


def thinking_options(level: str | None, token_limit: int | None = None) -> dict:
    """Maps the fixed thinking level and limit to the same SDK options as the TypeScript host; absent leaves them unset."""
    if level is None:
        return {}
    if level == "off":
        return {"thinking": {"type": "disabled"}}
    if token_limit is not None and token_limit > 0:
        return {
            "thinking": {"type": "enabled", "budgetTokens": token_limit},
            "max_tokens": token_limit + THINKING_ANSWER_ROOM_TOKENS,
        }
    return {"thinking": {"type": "adaptive"}, "effort": level}


def without_schema_dialect(schema: dict | None) -> dict | None:
    """Returns a copy of the schema without its top-level "$schema" key, or None when there is no schema.

    Claude Code checks --json-schema with a validator that knows no draft 2020-12 meta-schema, so a declared
    dialect fails the run before the model is called. The keywords Forge's output schemas use mean the same
    without it.
    """
    if schema is None:
        return None
    return {key: value for key, value in schema.items() if key != "$schema"}


def log_sdk_stderr(logger: logging.Logger, data: str) -> None:
    """Logs only the size of the SDK's stderr output: its content may hold prompts or file text (R26)."""
    logger.debug("sdk stderr bytes=%d", len(data))
