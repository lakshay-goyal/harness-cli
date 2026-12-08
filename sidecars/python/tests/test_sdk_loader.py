"""Tests for the one SDK bridge (R12, R25, D03, D05, D21)."""

import pathlib
import re
import sys

import pytest

from fakes.host_builder import build_test_services, memory_logger, run_params
from forge_sidecar.options_mapper import to_query_options
from forge_sidecar.sdk_loader import AgentSdkLoad, load_agent_sdk
from forge_sidecar.tool_gate import ToolGate

PACKAGE_FOLDER = pathlib.Path(__file__).resolve().parent.parent / "forge_sidecar"

SDK_IMPORT_PATTERN = re.compile(
    r"^\s*(from|import)\s+claude_agent_sdk\b|import_module\(\s*[\"']claude_agent_sdk",
    re.MULTILINE,
)


async def ignore_event(event_type: str, data: dict) -> None:
    """Gate events are not under test here."""
    return None


# T13
def test_sdk_bridge_builds_claude_agent_options():
    # Without the SDK installed this test is reported as SKIPPED, never as passed.
    pytest.importorskip("claude_agent_sdk")
    services, _, _ = build_test_services()
    params = run_params(allowed_tools=["Read"], max_turns=5, working_directory="/home/a/project")
    gate = ToolGate(services, params["run_id"], "build", "builder", ignore_event)
    logger, _ = memory_logger()
    load = load_agent_sdk()

    session = load.agent_sdk.open_session(to_query_options(params, gate, logger))
    options = session.client.options

    assert load.reason == ""
    assert isinstance(load.agent_sdk.version, str) and load.agent_sdk.version != ""
    assert list(options.allowed_tools) == []
    assert options.tools == ["Read"]
    assert options.permission_mode == "default"
    assert options.setting_sources == []
    assert options.max_turns == 5
    assert options.cwd == "/home/a/project"
    assert options.can_use_tool is not None
    assert len(options.hooks["PreToolUse"]) == 1
    hook_matcher = options.hooks["PreToolUse"][0]
    assert hook_matcher.matcher is None
    assert hook_matcher.on_failure == "block"
    assert hook_matcher.timeout == 10
    assert len(hook_matcher.hooks) == 1


# T41
def test_load_agent_sdk_reports_the_reason_and_is_the_only_sdk_import(monkeypatch):
    monkeypatch.setitem(sys.modules, "claude_agent_sdk", None)

    load = load_agent_sdk()

    assert isinstance(load, AgentSdkLoad)
    assert load.agent_sdk is None
    assert "claude_agent_sdk" in load.reason
    for source_file in sorted(PACKAGE_FOLDER.glob("*.py")):
        if source_file.name == "sdk_loader.py":
            continue
        assert SDK_IMPORT_PATTERN.search(source_file.read_text(encoding="utf-8")) is None, source_file.name
