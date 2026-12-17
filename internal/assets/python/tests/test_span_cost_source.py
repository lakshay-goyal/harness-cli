"""T8: a span says where its cost came from. A model call with 0 tokens is "unknown", never free."""

import types

import pytest

from conftest import RUN_ID, FakeClock, FakeLlm, node, read_trace, write_project
from forge_runtime.entrypoint import run_once
from forge_runtime.errors import TraceError
from forge_runtime.llm_client import CountingLlmClient, LlmRequest
from forge_runtime.tracing import OpenSpan
from test_frameworks import FakeCrewAi, load_orchestrator


def open_span():
    return OpenSpan(RUN_ID, "draft", "v1", {"topic": "week 49"}, FakeClock())


def test_a_span_without_a_model_call_has_no_cost_source():
    span = open_span().finish("ok", {"text": "x"})

    assert "cost_source" not in span


@pytest.mark.parametrize("cost_source", ["openrouter_list_price", "claude_list_price", "unknown"])
def test_a_span_carries_the_cost_source_it_is_given(cost_source):
    span = open_span().finish("ok", {"text": "x"}, cost_source=cost_source)

    assert span["cost_source"] == cost_source


@pytest.mark.parametrize("bad_source", ["", "free", "legacy_sdk", 7])
def test_a_span_refuses_a_cost_source_that_is_not_in_the_list(bad_source):
    with pytest.raises(TraceError) as raised:
        open_span().finish("ok", {"text": "x"}, cost_source=bad_source)

    assert raised.value.field == "cost_source"


def test_a_crewai_model_call_with_0_tokens_is_unknown_in_the_trace(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    crewai = FakeCrewAi(raw_output="Dear referrer")
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: crewai)
    stub = "def build_prompt(prompt_text, inputs):\n    return prompt_text\n"
    nodes = [node("tick", "trigger"), node("write_mail", "llm", model="claude-haiku-5-5")]
    project = write_project(tmp_path / "project", "crewai", nodes, [["tick", "write_mail"]], bodies={"write_mail": stub}, prompts={"write_mail": "Write it."})
    state = tmp_path / "state"
    state.mkdir()
    (state / "credentials.json").write_text('{"schema_version": 1, "openrouter_api_key": "test-key"}')

    summary = run_once(str(project), orchestrator, run_id=RUN_ID, environment={"FORGE_DIR": str(state)}, clock=FakeClock())

    assert summary["status"] == "succeeded"
    spans = {span["node_id"]: span for span in read_trace(state, RUN_ID)}
    assert spans["write_mail"]["cost_source"] == "unknown"
    assert spans["write_mail"]["model_calls"] == [{"model": "claude-haiku-5-5", "input_tokens": 0, "output_tokens": 0}]
    assert "model_calls" not in spans["tick"]
    assert "cost_source" not in spans["tick"]


# Slice 20 decision: CrewAI results carry token_usage (prompt_tokens, completion_tokens, total_tokens). The orchestrator
# reads it and the span records those tokens with cost_source "unknown" (D31); a result without usage stays 0/unknown.
def test_a_crewai_model_call_reads_used_tokens_into_the_span(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    usage = types.SimpleNamespace(prompt_tokens=7, completion_tokens=3, total_tokens=10)
    crewai = FakeCrewAi(raw_output="Dear referrer", token_usage=usage)
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: crewai)
    stub = "def build_prompt(prompt_text, inputs):\n    return prompt_text\n"
    nodes = [node("tick", "trigger"), node("write_mail", "llm", model="claude-haiku-5-5")]
    project = write_project(tmp_path / "project", "crewai", nodes, [["tick", "write_mail"]], bodies={"write_mail": stub}, prompts={"write_mail": "Write it."})
    state = tmp_path / "state"
    state.mkdir()
    (state / "credentials.json").write_text('{"schema_version": 1, "openrouter_api_key": "test-key"}')

    summary = run_once(str(project), orchestrator, run_id=RUN_ID, environment={"FORGE_DIR": str(state)}, clock=FakeClock())

    assert summary["status"] == "succeeded"
    spans = {span["node_id"]: span for span in read_trace(state, RUN_ID)}
    assert spans["write_mail"]["cost_source"] == "unknown"
    assert spans["write_mail"]["tokens"] == 10
    assert spans["write_mail"]["model_calls"] == [{"model": "claude-haiku-5-5", "input_tokens": 7, "output_tokens": 3}]


class FailingLlm:
    """A model client whose every call fails."""

    def complete(self, request):
        raise RuntimeError("the model is down")


def test_the_counting_client_counts_calls_and_tokens():
    counting_client = CountingLlmClient(FakeLlm())

    counting_client.complete(LlmRequest(prompt="x", max_tokens=10))
    counting_client.complete(LlmRequest(prompt="x", max_tokens=10))

    assert (counting_client.calls, counting_client.tokens) == (2, 4)


def test_a_failed_model_call_still_counts_as_a_call():
    counting_client = CountingLlmClient(FailingLlm())

    with pytest.raises(RuntimeError):
        counting_client.complete(LlmRequest(prompt="x", max_tokens=10))

    assert (counting_client.calls, counting_client.tokens) == (1, 0)


def test_the_counting_client_adds_up_the_tokens_of_each_model():
    """D40: Forge prices the tokens per model. A node without a model uses the default one."""
    counting_client = CountingLlmClient(FakeLlm())

    counting_client.complete(LlmRequest(prompt="x", max_tokens=10, model="qwen/qwen4-35b-a3b"))
    counting_client.complete(LlmRequest(prompt="x", max_tokens=10))
    counting_client.complete(LlmRequest(prompt="x", max_tokens=10, model="qwen/qwen4-35b-a3b"))

    assert counting_client.model_calls == [
        {"model": "qwen/qwen4-35b-a3b", "input_tokens": 2, "output_tokens": 2},
        {"model": "claude-opus-5-5", "input_tokens": 1, "output_tokens": 1},
    ]
