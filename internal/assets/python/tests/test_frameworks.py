"""The crewai and langgraph orchestrators, with small fakes of each framework, and their missing-framework failure."""

import importlib.metadata
import os
import sys
import types
from pathlib import Path

import pytest

from conftest import RUN_ID, FakeClock, FakeConnector, connector_factory, load_orchestrator, node, read_run_record, write_project
from forge_runtime.entrypoint import run_once
from forge_runtime.errors import ConnectorError, MalformedResponseError
from forge_runtime.llm_client import LlmRequest

ECHO_BODY = "def body(inputs, context):\n    return context.framework\n"
APPROVAL_NODES = [
    node("tick", "trigger"),
    node("draft", "transform"),
    node("review", "human", inputs={"draft": {"node": "draft"}}, human={"channel": "cli", "timeout_ms": 60000}),
    node("send", "action", effects="external_write", connector="gmail", operation="send_mail",
         inputs={"mail": {"node": "review"}}, idempotency_key=[{"run_id": True}]),
]
APPROVAL_EDGES = [["tick", "draft"], ["draft", "review"], ["review", "send"]]


class FakeStateGraph:
    """Enough of langgraph.graph.StateGraph to walk a graph the way LangGraph does."""

    def __init__(self, state_schema):
        self.state_schema = state_schema
        self.nodes = {}
        self.edges = {}
        self.conditional_edges = {}
        self.invocations = []

    def add_node(self, name, action):
        if name in self.state_schema.__annotations__:
            raise ValueError(f"'{name}' is already being used as a state key")
        self.nodes[name] = action

    def add_edge(self, start, end):
        self.edges[start] = end

    def add_conditional_edges(self, source, path, path_map):
        self.conditional_edges[source] = (path, path_map)

    def compile(self):
        return self

    def invoke(self, state, config):
        self.invocations.append(config)
        waiting = [self.edges["__start__"]]
        steps = 0
        while waiting:
            current = waiting.pop(0)
            if current == "__end__":
                continue
            steps += 1
            assert steps <= config["recursion_limit"]
            state = dict(state, **self.nodes[current](state))
            path, path_map = self.conditional_edges[current]
            route = path(state)
            for target in (route if isinstance(route, list) else [route]):
                waiting.append(path_map[target])
        return state


def fake_graph_module(graphs):
    def build(state_schema):
        graph = FakeStateGraph(state_schema)
        graphs.append(graph)
        return graph

    return types.SimpleNamespace(StateGraph=build, START="__start__", END="__end__")


def run_framework(project, framework, state, orchestrator, fakes=None):
    return run_once(
        str(project), orchestrator, run_id=RUN_ID, environment={"FORGE_DIR": str(state)}, clock=FakeClock(),
        connector_factory=connector_factory(fakes or {}),
    )


def test_langgraph_walks_one_graph_node_per_workflow_node_and_stops_at_an_approval(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    graphs = []
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_graph_module", lambda: fake_graph_module(graphs))
    project = write_project(tmp_path / "project", "langgraph", APPROVAL_NODES, APPROVAL_EDGES, bodies={"draft": ECHO_BODY}, connectors=["gmail"])
    fakes = {"gmail": FakeConnector("gmail", [{"message_id": "m-1"}])}

    summary = run_framework(project, "langgraph", tmp_path / "state", orchestrator, fakes)

    assert summary == {"run_id": RUN_ID, "status": "waiting_approval", "nodes_run": 3, "nodes_skipped": 0}
    graph = graphs[0]
    assert list(graph.nodes) == ["workflow_node_tick", "workflow_node_draft", "workflow_node_review", "workflow_node_send"]
    assert graph.edges == {"__start__": "workflow_node_tick"}
    assert graph.conditional_edges["workflow_node_review"][1] == {"send": "workflow_node_send", "__end__": "__end__"}
    assert graph.conditional_edges["workflow_node_send"][1] == {"__end__": "__end__"}
    assert graph.invocations == [{"recursion_limit": 14}]
    assert fakes["gmail"].calls == []


def test_langgraph_runs_a_whole_workflow_and_bodies_see_the_framework(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_graph_module", lambda: fake_graph_module([]))
    nodes = [node("tick", "trigger"), node("draft", "transform")]
    project = write_project(tmp_path / "project", "langgraph", nodes, [["tick", "draft"]], bodies={"draft": ECHO_BODY})
    state = tmp_path / "state"

    summary = run_framework(project, "langgraph", state, orchestrator)

    assert summary["status"] == "succeeded"
    assert read_run_record(state, RUN_ID)["status"] == "succeeded"


def test_langgraph_runs_a_workflow_node_named_like_the_state_key(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_graph_module", lambda: fake_graph_module([]))
    nodes = [node("tick", "trigger"), node("stopped", "transform")]
    bodies = {"stopped": ECHO_BODY}
    project = write_project(tmp_path / "project", "langgraph", nodes, [["tick", "stopped"]], bodies=bodies)
    state = tmp_path / "state"

    summary = run_framework(project, "langgraph", state, orchestrator)

    assert summary["status"] == "succeeded"
    assert summary["nodes_run"] == 2


@pytest.mark.parametrize("framework", ["crewai", "langgraph"])
def test_a_missing_framework_fails_the_run_with_framework_not_installed(tmp_path, monkeypatch, framework):
    monkeypatch.setitem(sys.modules, framework, None)
    orchestrator = load_orchestrator(framework)
    project = write_project(tmp_path / "project", framework, [node("tick", "trigger"), node("draft", "transform")], [["tick", "draft"]], bodies={"draft": ECHO_BODY})
    state = tmp_path / "state"

    summary = run_framework(project, framework, state, orchestrator)

    assert summary == {"run_id": RUN_ID, "status": "failed", "nodes_run": 0, "nodes_skipped": 0, "error_code": "framework_not_installed"}
    assert read_run_record(state, RUN_ID)["status"] == "failed"
    assert not (state / "runs" / RUN_ID / "trace.jsonl").exists()


class FakeCrewAi:
    """Enough of the crewai package to see what the orchestrator builds."""

    def __init__(self, raw_output="", error=None, token_usage=None):
        self.raw_output = raw_output
        self.error = error
        self.token_usage = token_usage
        self.built = {}

    def LLM(self, **settings):
        self.built["llm"] = settings
        return "llm"

    def Agent(self, **settings):
        self.built["agent"] = settings
        return "agent"

    def Task(self, **settings):
        self.built["task"] = settings
        return "task"

    def Crew(self, **settings):
        self.built["crew"] = settings
        return self

    def kickoff(self):
        if self.error is not None:
            raise self.error
        return types.SimpleNamespace(raw=self.raw_output, token_usage=self.token_usage)


def test_crewai_runs_a_model_call_as_a_one_agent_crew_on_openrouter():
    orchestrator = load_orchestrator("crewai")
    crewai = FakeCrewAi(raw_output='```json\n{"subject": "Referral"}\n```')
    schema = {"type": "object", "additionalProperties": False, "properties": {"subject": {"type": "string"}}}

    response = orchestrator.CrewAiLlmClient("test-key", crewai).complete(LlmRequest(prompt="Draft {the} mail", max_tokens=50, output_schema=schema))

    assert response.json == {"subject": "Referral"}
    assert crewai.built["llm"] == {"model": "openrouter/anthropic/claude-opus-5.5", "base_url": "https://openrouter.ai/api/v1", "api_key": "test-key", "max_tokens": 50}
    assert crewai.built["agent"]["allow_delegation"] is False
    assert crewai.built["task"]["description"].startswith("Draft {the} mail\n\nAnswer with one JSON object only")
    assert crewai.built["crew"]["tasks"] == ["task"]


def test_crewai_turns_an_http_status_into_a_retryable_connector_error():
    orchestrator = load_orchestrator("crewai")
    rate_limited = RuntimeError("rate limited")
    rate_limited.status_code = 429

    with pytest.raises(ConnectorError) as raised:
        orchestrator.CrewAiLlmClient("test-key", FakeCrewAi(error=rate_limited)).complete(LlmRequest(prompt="Draft", max_tokens=5))

    assert raised.value.status == 429


def test_crewai_refuses_an_answer_that_is_not_the_json_asked_for():
    orchestrator = load_orchestrator("crewai")
    schema = {"type": "object", "additionalProperties": False}

    with pytest.raises(MalformedResponseError):
        orchestrator.CrewAiLlmClient("test-key", FakeCrewAi(raw_output="Sure! Here it is.")).complete(
            LlmRequest(prompt="Draft", max_tokens=5, output_schema=schema)
        )


def test_crewai_llm_nodes_use_the_crew_client_built_from_the_saved_key(tmp_path, monkeypatch):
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
    assert crewai.built["llm"]["model"] == "openrouter/anthropic/claude-haiku-5.5"
    assert crewai.built["task"]["description"] == "Write it."


def test_crewai_keeps_its_own_files_inside_the_export(monkeypatch):
    """D87: every run Forge starts puts CrewAI's own files inside the project, even when an old variable is set."""
    orchestrator = load_orchestrator("crewai")
    monkeypatch.setattr(orchestrator.importlib, "import_module", lambda name: types.ModuleType(name))
    monkeypatch.setenv("CREWAI_STORAGE_DIR", "/somewhere/else")

    orchestrator._import_crewai()
    assert Path(os.environ["CREWAI_STORAGE_DIR"]) == Path(orchestrator.__file__).resolve().parent / ".crewai"

    monkeypatch.delenv("CREWAI_STORAGE_DIR")
    orchestrator._import_crewai()
    assert Path(os.environ["CREWAI_STORAGE_DIR"]) == Path(orchestrator.__file__).resolve().parent / ".crewai"


@pytest.mark.parametrize("framework", ["crewai", "langgraph"])
def test_framework_version_is_the_installed_version_or_empty(monkeypatch, framework):
    orchestrator = load_orchestrator(framework)
    monkeypatch.setattr(importlib.metadata, "version", lambda package: "9.9.9" if package == framework else "")
    assert orchestrator.framework_version() == "9.9.9"

    def not_installed(package):
        raise importlib.metadata.PackageNotFoundError(package)

    monkeypatch.setattr(importlib.metadata, "version", not_installed)
    assert orchestrator.framework_version() == ""
