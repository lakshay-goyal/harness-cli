"""Tests for the agent.run params to QueryOptions mapping (R12, section 4.6, D02, D05)."""

import asyncio

from fakes.host_builder import ALLOW_ANSWER, build_test_services, memory_logger, run_params
from forge_sidecar.options_mapper import to_query_options
from forge_sidecar.tool_gate import ToolGate

FULL_PARAMS = run_params(
    system_prompt="You build Forge workflows.",
    allowed_tools=["Read", "Write"],
    write_allowlist=["src/**"],
    max_turns=60,
    token_budget=300000,
    output_schema_json={"type": "object"},
    resume_session_id="sess-0",
    working_directory="/home/a/project",
)


async def record_event(event_type: str, data: dict) -> None:
    """Gate events are not under test here."""
    return None


# T12
def test_to_query_options_maps_request_and_never_preapproves_tools():
    services, forge, _ = build_test_services(answers=[ALLOW_ANSWER, ALLOW_ANSWER])
    gate = ToolGate(services, FULL_PARAMS["run_id"], "build", "builder", record_event)
    logger, log = memory_logger()

    full = to_query_options(FULL_PARAMS, gate, logger)
    minimal = to_query_options(run_params(), gate, logger)
    blanks = to_query_options(
        run_params(system_prompt="", resume_session_id="", working_directory="", output_schema_json=None),
        gate,
        logger,
    )

    async def ask_through_both_callbacks():
        from_can_use_tool = await full.can_use_tool("Read", {"file_path": "spec.yaml"}, "toolu_1")
        hook_input = {"hook_event_name": "PreToolUse", "tool_name": "Write", "tool_input": {"file_path": "src/a.ts"}}
        from_hook = await full.pre_tool_use_hook(hook_input, "toolu_2")
        return from_can_use_tool, from_hook

    from_can_use_tool, from_hook = asyncio.run(ask_through_both_callbacks())
    full.on_sdk_stderr("secret stderr text")

    assert full.tools == ["Read", "Write"]
    assert full.system_prompt == "You build Forge workflows."
    assert full.model == "claude-opus-5-5"
    assert full.max_turns == 60
    assert full.output_schema == {"type": "object"}
    assert full.resume == "sess-0"
    assert full.cwd == "/home/a/project"
    assert not hasattr(full, "allowed_tools")
    assert not hasattr(full, "permission_mode")
    assert (minimal.tools, minimal.system_prompt, minimal.max_turns) == ([], None, None)
    assert (minimal.output_schema, minimal.resume, minimal.cwd) == (None, None, None)
    assert (blanks.system_prompt, blanks.resume, blanks.cwd, blanks.output_schema) == (None, None, None, None)
    assert from_can_use_tool.allow is True
    assert from_hook.allow is True
    assert [params["tool_name"] for method, params in forge.asks] == ["Read", "Write"]
    assert [method for method, params in forge.asks] == ["gate.decide_tool_call", "gate.decide_tool_call"]
    assert "sdk stderr bytes=18" in log.text()
    assert "secret stderr text" not in log.text()


def test_output_schema_dialect_is_dropped_and_the_rest_is_kept():
    output_schema = {
        "$schema": "https://json-schema.org/draft/2020-12/schema",
        "$id": "urn:forge:schema:verdict:1",
        "type": "object",
        "properties": {"verdict": {"type": "string", "$schema": "kept-when-nested"}},
    }
    services, _, _ = build_test_services(answers=[])
    gate = ToolGate(services, FULL_PARAMS["run_id"], "build", "builder", record_event)
    logger, _ = memory_logger()

    options = to_query_options(run_params(output_schema_json=output_schema), gate, logger)

    # Claude Code's --json-schema check knows no 2020-12 meta-schema, so a declared dialect fails the whole run.
    assert options.output_schema == {
        "$id": "urn:forge:schema:verdict:1",
        "type": "object",
        "properties": {"verdict": {"type": "string", "$schema": "kept-when-nested"}},
    }
    assert output_schema["$schema"] == "https://json-schema.org/draft/2020-12/schema"


def test_to_query_options_sends_the_fixed_thinking_level_and_absent_leaves_todays_options():
    services, _, _ = build_test_services(answers=[])
    gate = ToolGate(services, run_params()["run_id"], "build", "builder", record_event)
    logger, _ = memory_logger()

    off = to_query_options(run_params(thinking_level="off"), gate, logger)
    low = to_query_options(run_params(thinking_level="low"), gate, logger)
    medium = to_query_options(run_params(thinking_level="medium"), gate, logger)
    high = to_query_options(run_params(thinking_level="high"), gate, logger)
    absent = to_query_options(run_params(), gate, logger)

    assert (off.thinking, off.effort) == ({"type": "disabled"}, None)
    assert (low.thinking, low.effort) == ({"type": "adaptive"}, "low")
    assert (medium.thinking, medium.effort) == ({"type": "adaptive"}, "medium")
    assert (high.thinking, high.effort) == ({"type": "adaptive"}, "high")
    assert (absent.thinking, absent.effort) == (None, None)


def test_thinking_token_limit_reaches_sdk_budget_with_answer_room():
    services, _, _ = build_test_services(answers=[])
    gate = ToolGate(services, run_params()["run_id"], "build", "builder", record_event)
    logger, _ = memory_logger()
    for limit in (1000, 4000, 8000, 16000):
        options = to_query_options(run_params(thinking_level="high", thinking_token_limit=limit), gate, logger)
        assert options.thinking == {"type": "enabled", "budgetTokens": limit}
        assert options.max_tokens == limit + 1024
    off = to_query_options(run_params(thinking_level="off", thinking_token_limit=1000), gate, logger)
    assert off.thinking == {"type": "disabled"}
    assert off.max_tokens is None
