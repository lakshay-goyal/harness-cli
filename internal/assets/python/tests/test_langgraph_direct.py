"""Slice 21: direct LangGraph runtime: real graph from design edges, shared engine steps, approval state, blocks."""

import importlib.util
import json
import os
import types
from pathlib import Path

import pytest

from conftest import (
    RUN_ID,
    FakeClock,
    FakeConnector,
    connector_factory,
    load_orchestrator,
    node,
    read_run_record,
    read_trace,
    write_project,
)
from forge_runtime.approvals import approval_file_path, approval_payload_hash, decide_approval
from forge_runtime.blocks import _agent_tool_config_problem, _read_only_operation_problem
from forge_runtime.entrypoint import check_project, run_once
from forge_runtime.llm_client import LlmResponse
from forge_runtime.proof import run_proof
from forge_runtime.workflow import load_workflow


class RecordingGraph:
    """A small stand-in for langgraph.graph.StateGraph that records the graph and walks every conditional edge."""

    def __init__(self, state_schema):
        self.state_schema = state_schema
        self.nodes = {}
        self.edges = []
        self.conditional_edges = {}
        self.invocations = []

    def add_node(self, name, action):
        if name in self.state_schema.__annotations__:
            raise ValueError(f"'{name}' is already being used as a state key")
        self.nodes[name] = action

    def add_edge(self, start, end):
        self.edges.append((start, end))

    def add_conditional_edges(self, source, path, path_map):
        self.conditional_edges[source] = (path, path_map)

    def compile(self):
        return self

    def invoke(self, state, config):
        self.invocations.append(config)
        waiting = [end for start, end in self.edges if start == "__start__"]
        steps = 0
        while waiting:
            current = waiting.pop(0)
            if current == "__end__":
                continue
            steps += 1
            assert steps <= config["recursion_limit"]
            update = self.nodes[current](state)
            state = dict(state, **update)
            path, path_map = self.conditional_edges[current]
            route = path(state)
            for target in (route if isinstance(route, list) else [route]):
                waiting.append(path_map[target])
        return state


def fake_graph_module(graphs):
    def build(state_schema):
        graph = RecordingGraph(state_schema)
        graphs.append(graph)
        return graph

    return types.SimpleNamespace(StateGraph=build, START="__start__", END="__end__")


def block_body(block, settings):
    return (
        "from forge_runtime.blocks import run_block\n"
        f"SETTINGS = {settings!r}\n"
        "BLOCK_FRAMEWORK = 'langgraph'\n"
        "def body(inputs, context):\n"
        f"    return run_block({block!r}, SETTINGS, inputs, context)\n"
    )


def run_project(project, state, orchestrator, **kwargs):
    return run_once(str(project), orchestrator, run_id=RUN_ID, environment={"FORGE_DIR": str(state)}, clock=FakeClock(), **kwargs)


def use_fake_graph(monkeypatch, orchestrator):
    graphs = []
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_graph_module", lambda: fake_graph_module(graphs))
    return graphs


CHAIN_WORKFLOW = types.SimpleNamespace(
    order=["start", "choose", "no", "yes"],
    edges=[["start", "choose"], ["choose", "yes"], ["choose", "no"]],
    nodes={
        "start": {"id": "start", "kind": "trigger"},
        "choose": {"id": "choose", "kind": "branch", "inputs": {}, "retry": {}},
        "yes": {"id": "yes", "kind": "transform", "inputs": {}, "retry": {}},
        "no": {"id": "no", "kind": "transform", "inputs": {}, "retry": {}},
    },
)


# T1: build_graph uses spec edges; a design branch gives a graph branch; no straight-line chain.
def test_build_graph_uses_design_edges_and_makes_branch_and_route_conditional_edges():
    orchestrator = load_orchestrator("langgraph")
    graphs = []
    graph_module = fake_graph_module(graphs)

    graph = orchestrator.build_graph(graph_module, CHAIN_WORKFLOW, None)

    assert list(graph.nodes) == ["workflow_node_start", "workflow_node_choose", "workflow_node_no", "workflow_node_yes"]
    assert graph.edges == [("__start__", "workflow_node_start")]
    assert graph.conditional_edges["workflow_node_start"][1] == {"choose": "workflow_node_choose", "__end__": "__end__"}
    choose_map = graph.conditional_edges["workflow_node_choose"][1]
    assert choose_map == {"yes": "workflow_node_yes", "no": "workflow_node_no", "__end__": "__end__"}
    # The order has "no" right after choose, but start does not chain to it: the graph follows edges only.
    assert "no" not in graph.conditional_edges["workflow_node_start"][1]

    routed = types.SimpleNamespace(
        order=["start", "guard", "fix", "publish"],
        edges=[["start", "guard"], ["guard", "fix"], ["guard", "publish"]],
        nodes={
            "start": {"id": "start", "kind": "trigger"},
            "guard": {"id": "guard", "kind": "check", "on_fail": "route(fix)"},
            "fix": {"id": "fix", "kind": "transform"},
            "publish": {"id": "publish", "kind": "transform"},
        },
    )
    check_graph = orchestrator.build_graph(graph_module, routed, None)
    assert check_graph.conditional_edges["workflow_node_guard"][1] == {
        "fix": "workflow_node_fix",
        "publish": "workflow_node_publish",
        "__end__": "__end__",
    }


# T1/T2: a branch in the design runs only the chosen graph branch; the shared engine records the skipped branch.
def test_a_design_branch_picks_only_the_taken_graph_branch(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    choose_body = 'def body(inputs, context):\n    return {"take": ["yes"]}\n'
    nodes = [node("start", "trigger"), node("choose", "branch", inputs={}), node("yes", "transform"), node("no", "transform")]
    bodies = {"choose": choose_body, "yes": 'def body(inputs, context):\n    return {"chosen": "yes"}\n',
              "no": 'def body(inputs, context):\n    return {"chosen": "no"}\n'}
    project = write_project(tmp_path / "project", "langgraph", nodes,
                            [["start", "choose"], ["choose", "yes"], ["choose", "no"]], bodies=bodies)
    state = tmp_path / "state"

    summary = run_project(project, state, orchestrator)

    assert summary == {"run_id": RUN_ID, "status": "succeeded", "nodes_run": 3, "nodes_skipped": 1}
    spans = {span["node_id"]: span for span in read_trace(state, RUN_ID)}
    assert spans["yes"]["status"] == "ok" and spans["no"]["status"] == "skipped"
    assert spans["yes"]["output"] == {"chosen": "yes"}


# T2: each graph node calls the shared engine step and records LangGraph framework steps.
def test_graph_node_calls_the_shared_engine_step_and_counts_framework_steps():
    orchestrator = load_orchestrator("langgraph")
    calls = []

    class SpyRun:
        def __init__(self):
            self.workflow = types.SimpleNamespace(nodes={"a": {"id": "a"}, "b": {"id": "b"}}, order=["a", "b"], edges=[["a", "b"]])
            self.active_edges = {("a", "b")}
            self.outputs = {}
            self.options = types.SimpleNamespace(framework_metrics={"framework_steps": 0})
            self.last_stopped_node = None

        def step(self, node_id):
            calls.append(node_id)
            return True

        def _is_skipped(self, node_id):
            return False

    spy = SpyRun()
    update = orchestrator.NodeStep(spy, "a")({})

    assert calls == ["a"]
    assert update["stopped"] is False
    assert update["routes"] == {"a": ["b"]}
    assert spy.options.framework_metrics["framework_steps"] == 1


class ScriptedLlm:
    """Answers each model call from a script of texts or JSON objects."""

    def __init__(self, answers):
        self.answers = list(answers)
        self.requests = []

    def complete(self, request):
        self.requests.append(request)
        answer = self.answers.pop(0) if self.answers else "done"
        if isinstance(answer, dict):
            return LlmResponse("", answer, "fake-model", "end_turn", 1, 1)
        return LlmResponse(answer, None, "fake-model", "end_turn", 1, 1)


class FakeToolRegistry:
    def __init__(self, connector):
        self.connector = connector

    def get(self, name):
        return self.connector

    def close_all(self):
        pass


# T2: text.write, agent.task, approval.ask and code.custom run as LangGraph graph nodes.
def test_langgraph_blocks_text_write_agent_task_approval_and_code_custom(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    text_settings = {"prompt": "Summarise the news."}
    task_settings = {"prompt": "Find the news.", "tools": ["web_search"], "step_cap": 4}
    ask_settings = {"channel": "cli", "message": "Send it?"}
    source = "def body(inputs, context):\n    return {\"ok\": True}\n"
    nodes = [
        node("start", "trigger"),
        node("write", "llm", block="text.write", settings=text_settings, inputs={}),
        node("research", "agent", block="agent.task", settings=task_settings, inputs={"text": {"node": "write", "field": "text"}}),
        node("ask", "human", block="approval.ask", settings=ask_settings, inputs={"text": {"node": "research", "field": "text"}},
             human={"channel": "cli", "timeout_ms": 60000, "message": "Send it?"}),
        node("shape", "transform", block="code.custom", settings={"source": source, "language": "python"}, inputs={}),
    ]
    bodies = {
        "write": block_body("text.write", text_settings),
        "research": block_body("agent.task", task_settings),
        "ask": block_body("approval.ask", ask_settings),
        "shape": source,
    }
    project = write_project(tmp_path / "project", "langgraph", nodes,
                            [["start", "write"], ["write", "research"], ["research", "ask"], ["ask", "shape"]], bodies=bodies)
    state = tmp_path / "state"
    llm = ScriptedLlm(["A summary of the news.", '{"tool": "web_search", "input": {"query": "ai"}}', "Found the stories."])
    tool = FakeConnector("web_search", [{"results": ["story one"]}])

    summary = run_project(project, state, orchestrator, llm_client=llm,
                          connectors_registry=FakeToolRegistry(tool), decide_approval=lambda question: "approved")

    assert summary["status"] == "succeeded"
    spans = {span["node_id"]: span for span in read_trace(state, RUN_ID) if span["status"] == "ok"}
    assert spans["write"]["output"] == {"text": "A summary of the news."}
    assert spans["research"]["output"] == {"text": "Found the stories."}
    assert spans["ask"]["output"] == {"approved": True, "decided_by": "person"}
    assert spans["shape"]["output"] == {"ok": True}
    assert len(llm.requests) == 3
    assert tool.calls and tool.calls[0]["input"] == {"query": "ai"}
    assert len(tool.calls) == 1


# T2: agent.task stops at its step cap instead of looping forever.
def test_agent_task_uses_a_limited_tool_loop(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    settings = {"prompt": "Keep searching.", "tools": ["web_search"], "step_cap": 2}
    nodes = [node("start", "trigger"), node("research", "agent", block="agent.task", settings=settings, inputs={})]
    project = write_project(tmp_path / "project", "langgraph", nodes, [["start", "research"]],
                            bodies={"research": block_body("agent.task", settings)})
    state = tmp_path / "state"
    tool_call = {"tool": "web_search", "input": {"query": "more"}}
    llm = ScriptedLlm([tool_call, tool_call, tool_call])
    tool = FakeConnector("web_search", [{"results": []}])

    summary = run_project(project, state, orchestrator, llm_client=llm, connectors_registry=FakeToolRegistry(tool))

    assert summary["status"] == "succeeded"
    assert len(tool.calls) == 2
    assert len(llm.requests) == 3  # two tool turns, then one final answer turn without tools


NEWS_BODY = """
import os


def body(inputs, context):
    folder = context.state_directory
    os.makedirs(folder, exist_ok=True)
    with open(os.path.join(folder, "news_calls.txt"), "a", encoding="utf-8") as handle:
        handle.write("called\\n")
    text_path = os.path.join(folder, "news_text.txt")
    text = "first text"
    if os.path.isfile(text_path):
        with open(text_path, encoding="utf-8") as handle:
            text = handle.read()
    return {"text": text}
"""

APPROVAL_NODES = [
    node("start", "trigger"),
    node("news", "transform", inputs={"tick": {"node": "start"}}),
    node("ask", "human", inputs={"text": {"node": "news", "field": "text"}},
         human={"channel": "cli", "timeout_ms": 60000, "message": "Send?"}),
    node("send", "action", effects="external_write", connector="gmail", operation="send_mail",
         inputs={"approved": {"node": "ask"}}, idempotency_key=[{"run_id": True}]),
]
APPROVAL_EDGES = [["start", "news"], ["news", "ask"], ["ask", "send"]]


def approval_project(tmp_path):
    project = write_project(tmp_path / "project", "langgraph", APPROVAL_NODES, APPROVAL_EDGES,
                            bodies={"news": NEWS_BODY}, connectors=["gmail"])
    return project, tmp_path / "state"


# T3: approval saves graph/workflow state, ends the graph, and resumes later without calling news again.
def test_approval_saves_state_ends_graph_and_resumes_without_running_news_again(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    project, state = approval_project(tmp_path)
    gmail = FakeConnector("gmail", [{"message_id": "m-1"}])
    fakes = {"gmail": gmail}

    waiting = run_project(project, state, orchestrator, connector_factory=connector_factory(fakes))

    assert waiting == {"run_id": RUN_ID, "status": "waiting_approval", "nodes_run": 3, "nodes_skipped": 0}
    assert (state / "news_calls.txt").read_text(encoding="utf-8").count("called") == 1
    checkpoint = json.loads((state / "runs" / RUN_ID / "checkpoint.json").read_text(encoding="utf-8"))
    assert checkpoint["status"] == "waiting_approval"
    assert checkpoint["entry_nodes"] == ["ask"]
    assert checkpoint["graph_state"]["routes"]["ask"] == []
    checkpoint_mtime = (state / "runs" / RUN_ID / "checkpoint.json").stat().st_mtime_ns
    clock = FakeClock()
    decide_approval(approval_file_path(str(state), RUN_ID), RUN_ID, "ask", "approved", "person", clock)

    resumed = run_project(project, state, orchestrator, connector_factory=connector_factory(fakes))

    assert resumed["status"] == "succeeded"
    assert (state / "news_calls.txt").read_text(encoding="utf-8").count("called") == 1
    assert len(gmail.calls) == 1
    spans = read_trace(state, RUN_ID)
    assert [span["node_id"] for span in spans if span["status"] == "ok" and span["node_id"] == "news"] == ["news"]
    checkpoint = json.loads((state / "runs" / RUN_ID / "checkpoint.json").read_text(encoding="utf-8"))
    assert checkpoint["status"] == "succeeded"
    assert checkpoint_mtime != 0


# T3: an approval.ask block output feeds a downstream write binding and survives the approval resume.
def test_approval_ask_block_output_binds_to_a_downstream_write_after_resume(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    ask_settings = {"channel": "cli", "message": "Send?"}
    news_body = 'def body(inputs, context):\n    return {"text": "hello"}\n'
    nodes = [
        node("start", "trigger"),
        node("news", "transform"),
        node("ask", "human", block="approval.ask", settings=ask_settings,
             inputs={"text": {"node": "news", "field": "text"}},
             human={"channel": "cli", "timeout_ms": 60000, "message": "Send?"}),
        node("send", "action", effects="external_write", connector="gmail", operation="send_mail",
             inputs={"approved": {"node": "ask", "field": "approved"}, "decision": {"node": "ask"}},
             idempotency_key=[{"run_id": True}]),
    ]
    edges = [["start", "news"], ["news", "ask"], ["ask", "send"]]
    project = write_project(tmp_path / "project", "langgraph", nodes, edges,
                            bodies={"news": news_body, "ask": block_body("approval.ask", ask_settings)},
                            connectors=["gmail"])
    state = tmp_path / "state"
    gmail = FakeConnector("gmail", [{"message_id": "m-1"}])
    fakes = {"gmail": gmail}

    waiting = run_project(project, state, orchestrator, connector_factory=connector_factory(fakes))
    assert waiting["status"] == "waiting_approval"
    decide_approval(approval_file_path(str(state), RUN_ID), RUN_ID, "ask", "approved", "person", FakeClock())
    resumed = run_project(project, state, orchestrator, connector_factory=connector_factory(fakes))

    assert resumed["status"] == "succeeded"
    assert len(gmail.calls) == 1
    assert gmail.calls[0]["input"] == {"approved": True, "decision": {"approved": True, "decided_by": "person"}}


# M1: the approval.ask output preview equals the post-approval output for cli/proof deciders and every binding.
@pytest.mark.parametrize("decider", ["cli", "proof"])
def test_approval_ask_output_preview_matches_after_cli_or_proof_decision(tmp_path, monkeypatch, decider):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    ask_settings = {"channel": "cli", "message": "Send?"}
    news_body = 'def body(inputs, context):\n    return {"text": "hello"}\n'
    nodes = [
        node("start", "trigger"),
        node("news", "transform"),
        node("ask", "human", block="approval.ask", settings=ask_settings,
             inputs={"text": {"node": "news", "field": "text"}},
             human={"channel": "cli", "timeout_ms": 60000, "message": "Send?"}),
        node("send", "action", effects="external_write", connector="gmail", operation="send_mail",
             inputs={"approved": {"node": "ask", "field": "approved"},
                     "decision": {"node": "ask"},
                     "decider": {"node": "ask", "field": "decided_by"}},
             idempotency_key=[{"run_id": True}]),
    ]
    edges = [["start", "news"], ["news", "ask"], ["ask", "send"]]
    project = write_project(tmp_path / "project", "langgraph", nodes, edges,
                            bodies={"news": news_body, "ask": block_body("approval.ask", ask_settings)},
                            connectors=["gmail"])
    state = tmp_path / "state"
    gmail = FakeConnector("gmail", [{"message_id": "m-1"}])
    fakes = {"gmail": gmail}

    waiting = run_project(project, state, orchestrator, connector_factory=connector_factory(fakes))
    assert waiting["status"] == "waiting_approval"
    path = approval_file_path(str(state), RUN_ID)
    preview = json.loads(Path(path).read_text(encoding="utf-8"))["entries"][0]["payload"]
    decide_approval(path, RUN_ID, "ask", "approved", decider, FakeClock())
    resumed = run_project(project, state, orchestrator, connector_factory=connector_factory(fakes))

    assert resumed["status"] == "succeeded"
    assert len(gmail.calls) == 1
    assert gmail.calls[0]["input"] == {
        "approved": preview["approved"], "decision": preview["decision"], "decider": preview["decider"],
    }


# m1: resuming after an approval starts every active step whose saved output is missing, including a sibling branch.
def test_resume_after_approval_runs_sibling_branch_descendant_with_missing_output(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    choose_body = 'def body(inputs, context):\n    return {"take": ["ask", "sibling"]}\n'
    sibling_body = 'def body(inputs, context):\n    return {"sibling": True}\n'
    child_body = 'def body(inputs, context):\n    return {"child": True}\n'
    nodes = [
        node("start", "trigger"),
        node("choose", "branch", inputs={}),
        node("ask", "human", human={"channel": "cli", "timeout_ms": 60000, "message": "Send?"}),
        node("sibling", "transform"),
        node("child", "transform"),
    ]
    edges = [["start", "choose"], ["choose", "ask"], ["choose", "sibling"], ["sibling", "child"]]
    bodies = {"choose": choose_body, "sibling": sibling_body, "child": child_body}
    project = write_project(tmp_path / "project", "langgraph", nodes, edges, bodies=bodies)
    state = tmp_path / "state"

    waiting = run_project(project, state, orchestrator)
    assert waiting["status"] == "waiting_approval"
    assert (state / "runs" / RUN_ID / "outputs" / "sibling.json").exists()
    (state / "runs" / RUN_ID / "outputs" / "child.json").unlink()
    decide_approval(approval_file_path(str(state), RUN_ID), RUN_ID, "ask", "approved", "cli", FakeClock())

    resumed = run_project(project, state, orchestrator)

    assert resumed["status"] == "succeeded"
    assert resumed["nodes_run"] == 2
    assert (state / "runs" / RUN_ID / "outputs" / "child.json").exists()
    assert (state / "runs" / RUN_ID / "outputs" / "ask.json").exists()
    spans = [span for span in read_trace(state, RUN_ID) if span["node_id"] == "child" and span["status"] == "ok"]
    assert spans[-1]["output"] == {"child": True}


# T3: a changed payload after approval stops with approval_mismatch and sends nothing.
def test_a_changed_payload_after_approval_stops_with_approval_mismatch(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    project, state = approval_project(tmp_path)
    gmail = FakeConnector("gmail", [{"message_id": "m-1"}])
    fakes = {"gmail": gmail}
    waiting = run_project(project, state, orchestrator, connector_factory=connector_factory(fakes))
    assert waiting["status"] == "waiting_approval"
    clock = FakeClock()
    decide_approval(approval_file_path(str(state), RUN_ID), RUN_ID, "ask", "approved", "person", clock)
    # The approved payload is edited with a valid hash, so the send must notice it is not what was approved.
    path = Path(approval_file_path(str(state), RUN_ID))
    approval_file = json.loads(path.read_text(encoding="utf-8"))
    entry = approval_file["entries"][0]
    entry["payload"]["text"] = "changed text"
    entry["payload_sha256"] = approval_payload_hash(entry["payload"])
    path.write_text(json.dumps(approval_file), encoding="utf-8")

    summary = run_project(project, state, orchestrator, connector_factory=connector_factory(fakes))

    assert summary["status"] == "failed"
    assert summary["error_code"] == "approval_mismatch"
    assert gmail.calls == []
    assert (state / "news_calls.txt").read_text(encoding="utf-8").count("called") == 1


# T3: a missing finished output is run again, and the changed news value then stops the send as approval_mismatch.
def test_resume_with_a_missing_output_runs_that_step_and_refuses_a_changed_send(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    project, state = approval_project(tmp_path)
    gmail = FakeConnector("gmail", [{"message_id": "m-1"}])
    fakes = {"gmail": gmail}
    waiting = run_project(project, state, orchestrator, connector_factory=connector_factory(fakes))
    assert waiting["status"] == "waiting_approval"
    clock = FakeClock()
    decide_approval(approval_file_path(str(state), RUN_ID), RUN_ID, "ask", "approved", "person", clock)
    (state / "news_text.txt").write_text("changed text", encoding="utf-8")
    (state / "runs" / RUN_ID / "outputs" / "news.json").unlink()

    summary = run_project(project, state, orchestrator, connector_factory=connector_factory(fakes))

    assert summary["status"] == "failed"
    assert summary["error_code"] == "approval_mismatch"
    assert gmail.calls == []
    assert (state / "news_calls.txt").read_text(encoding="utf-8").count("called") == 2


# T1/T5: --check uses the metadata check and never imports langgraph.
def test_check_reports_langgraph_version_without_importing_it(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "framework_version", lambda: "1.3.4")
    monkeypatch.setattr(orchestrator.importlib, "import_module", lambda name: (_ for _ in ()).throw(AssertionError("imported langgraph")))
    project = write_project(tmp_path / "project", "langgraph", [node("start", "trigger")], [])

    line = check_project(str(project), orchestrator)

    assert line["framework"] == "langgraph" and line["framework_available"] is True and line["framework_version"] == "1.3.4"


def real_langgraph_installed():
    return importlib.util.find_spec("langgraph") is not None


def real_proof_project(tmp_path):
    feed_settings = {"url": "https://example.com/feed.xml"}
    branch_settings = {"field": "items", "not_equals": [], "true_node": "write_summary", "false_node": "nothing_new"}
    write_settings = {"prompt": "Summarise the news items."}
    ask_settings = {"channel": "cli", "message": "Send the news email?"}
    send_settings = {"to": "owner@example.com", "subject": "Daily news", "body": {"$python_binding": "write_summary.out.text"}}
    log_settings = {"message": "nothing new", "level": "info"}
    nodes = [
        node("start", "trigger"),
        node("fetch_news", "action", block="feed.read", settings=feed_settings, inputs={}),
        node("has_news", "branch", block="flow.condition", settings=branch_settings, inputs={"items": {"node": "fetch_news", "field": "items"}}),
        node("write_summary", "llm", block="text.write", settings=write_settings, inputs={"items": {"node": "fetch_news", "field": "items"}}),
        node("ask", "human", block="approval.ask", settings=ask_settings, inputs={"text": {"node": "write_summary", "field": "text"}},
             human={"channel": "cli", "timeout_ms": 600000, "when": "before the next step", "message": "Send the news email?"}),
        node("send_email", "action", block="email.send", effects="external_write", connector="gmail", operation="send",
             idempotency_key=[{"run_id": True}, {"literal": "send_email"}], settings=send_settings, inputs={}),
        node("nothing_new", "action", block="log.write", settings=log_settings, inputs={}),
    ]
    edges = [["start", "fetch_news"], ["fetch_news", "has_news"], ["has_news", "write_summary"],
             ["has_news", "nothing_new"], ["write_summary", "ask"], ["ask", "send_email"]]
    bodies = {
        "fetch_news": block_body("feed.read", feed_settings),
        "has_news": block_body("flow.condition", branch_settings),
        "write_summary": block_body("text.write", write_settings),
        "ask": block_body("approval.ask", ask_settings),
        "send_email": block_body("email.send", send_settings),
        "nothing_new": block_body("log.write", log_settings),
    }
    return write_project(tmp_path / "project", "langgraph", nodes, edges, bodies=bodies, connectors=["gmail"]), edges, nodes


def proof_case(feed_body, case_id):
    return {
        "schema_version": 1, "id": case_id, "now": "2027-01-04T09:00:00Z",
        "answers": {
            "approval": "approved",
            "feeds": {"*": {"status": 200, "headers": {"content-type": "application/rss+xml"}, "body": feed_body}},
            "models": {"*": [{"returns": {"text": "Summary of Proof News: AI agents ship"}}]},
            "connectors": {"gmail.send": [{"returns": {"message_id": "m-1"}}]},
        },
    }


# T4: the real LangGraph package runs the proof, takes the branch, resumes after approval without rerunning old steps.
@pytest.mark.skipif(not real_langgraph_installed(), reason="not done: LangGraph is not installed")
def test_real_langgraph_package_proof_takes_branch_and_resumes_after_approval(tmp_path):
    orchestrator = load_orchestrator("langgraph")
    assert orchestrator.framework_available()
    project, edges, nodes = real_proof_project(tmp_path)
    feed_body = (
        '<?xml version="1.0"?><rss version="2.0"><channel><item>'
        "<title>Proof News: AI agents ship</title><link>https://example.com/news/1</link>"
        "</item></channel></rss>"
    )
    case_path = tmp_path / "full.json"
    case_path.write_text(json.dumps(proof_case(feed_body, "full")), encoding="utf-8")

    line, exit_code = run_proof(str(project), orchestrator, str(case_path))

    assert exit_code == 0 and line["status"] == "succeeded"
    assert line["framework"] == "langgraph" and line["framework_steps"] > 0
    assert line["graph_nodes"] == [item["id"] for item in nodes]
    assert line["graph_edges"] == edges
    assert line["branches"] == {"has_news": ["write_summary"]}
    assert line["resumed_after_approval"] is True
    assert line["rerun_steps"] == []
    assert len(line["sends"]) == 1 and line["sends"][0]["connector"] == "gmail"
    assert "Summary of Proof News: AI agents ship" in json.dumps(line["outputs"])

    empty_body = '<?xml version="1.0"?><rss version="2.0"><channel></channel></rss>'
    empty_case_path = tmp_path / "empty.json"
    empty_case_path.write_text(json.dumps(proof_case(empty_body, "empty")), encoding="utf-8")
    empty_line, empty_exit = run_proof(str(project), orchestrator, str(empty_case_path))
    assert empty_exit == 0 and empty_line["status"] == "succeeded"
    assert empty_line["branches"] == {"has_news": ["nothing_new"]}
    assert empty_line["resumed_after_approval"] is False
    assert empty_line["sends"] == []


# M1: the compiled graph records its nodes, edges and actual conditional routes in framework_metrics.
def test_build_graph_records_compiled_nodes_edges_and_taken_routes_in_metrics(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    choose_body = 'def body(inputs, context):\n    return {"take": ["yes"]}\n'
    nodes = [node("start", "trigger"), node("choose", "branch", inputs={}),
             node("yes", "transform"), node("no", "transform")]
    bodies = {"choose": choose_body, "yes": 'def body(inputs, context):\n    return {"chosen": "yes"}\n',
              "no": 'def body(inputs, context):\n    return {"chosen": "no"}\n'}
    project = write_project(tmp_path / "project", "langgraph", nodes,
                            [["start", "choose"], ["choose", "yes"], ["choose", "no"]], bodies=bodies)
    state = tmp_path / "state"
    metrics = {"framework_steps": 0}

    summary = run_project(project, state, orchestrator, framework_metrics=metrics)

    assert summary["status"] == "succeeded"
    assert metrics["graph_nodes"] == ["start", "choose", "yes", "no"]
    assert metrics["graph_edges"] == [["start", "choose"], ["choose", "yes"], ["choose", "no"]]
    assert metrics["conditional_routes"]["choose"] == ["yes"]
    assert metrics["branches"] == {"choose": ["yes"]}


# M1: proof emits graph nodes/edges/branches from the orchestrator's recorded metrics, never from workflow metadata.
def test_proof_reports_no_graph_evidence_when_the_orchestrator_records_none(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    original_build_graph = orchestrator.build_graph
    original_route_after_node = orchestrator.route_after_node

    def route_without_recording(node_id, metrics=None, record_branch=False):
        return original_route_after_node(node_id)

    def build_graph_without_metrics(graph_module, workflow, workflow_run, entry_nodes=None):
        graph = original_build_graph(graph_module, workflow, workflow_run, entry_nodes)
        metrics = getattr(getattr(workflow_run, "options", None), "framework_metrics", None)
        if isinstance(metrics, dict):
            for key in ("graph_nodes", "graph_edges", "branches", "conditional_routes"):
                metrics.pop(key, None)
        return graph

    monkeypatch.setattr(orchestrator, "route_after_node", route_without_recording)
    monkeypatch.setattr(orchestrator, "build_graph", build_graph_without_metrics)
    choose_body = 'def body(inputs, context):\n    return {"take": ["yes"]}\n'
    nodes = [node("start", "trigger"), node("choose", "branch", inputs={}),
             node("yes", "transform"), node("no", "transform")]
    bodies = {"choose": choose_body, "yes": 'def body(inputs, context):\n    return {"chosen": "yes"}\n',
              "no": 'def body(inputs, context):\n    return {"chosen": "no"}\n'}
    project = write_project(tmp_path / "project", "langgraph", nodes,
                            [["start", "choose"], ["choose", "yes"], ["choose", "no"]], bodies=bodies)
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps({
        "schema_version": 1, "id": "full", "run_id": "run-20270104T090000-000001",
        "now": "2027-01-04T09:00:00Z", "answers": {},
    }), encoding="utf-8")

    line, exit_code = run_proof(str(project), orchestrator, str(case_path))

    assert exit_code == 0 and line["status"] == "succeeded"
    assert line["graph_nodes"] == []
    assert line["graph_edges"] == []
    assert line["branches"] == {}


# m1: skipped steps after a waiting-approval terminal node are not counted, matching the sequential runtime.
def test_langgraph_does_not_mark_steps_after_a_terminal_approval_as_skipped(tmp_path, monkeypatch):
    choose_body = 'def body(inputs, context):\n    return {"take": ["ask"]}\n'
    later_body = 'def body(inputs, context):\n    return {"later": True}\n'
    nodes = [
        node("start", "trigger"),
        node("choose", "branch", inputs={}),
        node("ask", "human", human={"channel": "cli", "timeout_ms": 60000, "message": "Send?"}),
        node("later", "transform"),
    ]
    edges = [["start", "choose"], ["choose", "ask"], ["choose", "later"]]
    bodies = {"choose": choose_body, "later": later_body}
    langgraph_orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, langgraph_orchestrator)
    langgraph_project = write_project(tmp_path / "langgraph-project", "langgraph", nodes, edges, bodies=bodies)
    python_project = write_project(tmp_path / "python-project", "python", nodes, edges, bodies=bodies)

    langgraph_summary = run_project(langgraph_project, tmp_path / "langgraph-state", langgraph_orchestrator)
    python_orchestrator = load_orchestrator("python")
    python_summary = run_once(
        str(python_project), python_orchestrator, run_id=RUN_ID,
        environment={"FORGE_DIR": str(tmp_path / "python-state")}, clock=FakeClock(),
    )

    assert langgraph_summary["status"] == "waiting_approval"
    assert langgraph_summary == python_summary
    assert langgraph_summary["nodes_skipped"] == 0


# M3: agent.task refuses a send/write tool in its settings and a model-chosen write operation at runtime.
def test_agent_task_refuses_write_tools_and_operations(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    settings = {"prompt": "Send the news.", "tools": ["gmail.send"], "step_cap": 3}
    nodes = [node("start", "trigger"),
             node("research", "agent", block="agent.task", settings=settings, inputs={})]
    project = write_project(tmp_path / "write-project", "langgraph", nodes, [["start", "research"]],
                            bodies={"research": block_body("agent.task", settings)}, connectors=["gmail"])
    gmail = FakeConnector("gmail", [{"message_id": "m-1"}])

    summary = run_project(project, tmp_path / "write-state", orchestrator, llm_client=ScriptedLlm(["unused"]),
                          connectors_registry=FakeToolRegistry(gmail))

    assert summary["status"] == "failed" and summary["error_code"] == "tool_not_allowed"
    assert gmail.calls == []

    read_settings = {"prompt": "Read the news.", "tools": ["gmail"], "step_cap": 3}
    read_nodes = [node("start", "trigger"),
                  node("research", "agent", block="agent.task", settings=read_settings, inputs={})]
    read_project = write_project(tmp_path / "operation-project", "langgraph", read_nodes, [["start", "research"]],
                                 bodies={"research": block_body("agent.task", read_settings)}, connectors=["gmail"])
    read_gmail = FakeConnector("gmail", [{"messages": []}])
    llm = ScriptedLlm(['{"tool": "gmail", "input": {"operation": "send", "to": "x@example.com"}}'])

    read_summary = run_project(read_project, tmp_path / "operation-state", orchestrator, llm_client=llm,
                               connectors_registry=FakeToolRegistry(read_gmail))

    assert read_summary["status"] == "failed" and read_summary["error_code"] == "tool_not_allowed"
    assert read_gmail.calls == []


# m2: the Python and Go read-only tool word splitters agree on digit-containing names and stay safe.
@pytest.mark.parametrize(
    "name, operation_result, tool_result",
    [
        ("list2items", "ok", "ok"),
        ("list2Items", "ok", "ok"),
        ("list_2_items", "ok", "ok"),
        ("gmail.list2items", "ok", "ok"),
        ("2list", "ok", "ok"),
        ("HTTP2Server", "not_read", "ok"),
        ("v2", "not_read", "ok"),
        ("send2list", "changes", "write"),
        ("SEND2list", "changes", "write"),
        ("list2send", "changes", "write"),
        ("list2SEND", "changes", "write"),
        ("read2write", "changes", "write"),
        ("delete2item", "changes", "write"),
        ("gmail.send2list", "changes", "refused"),
    ],
)
def test_read_only_tool_word_splitting_parity_table(name, operation_result, tool_result):
    operation_problem = _read_only_operation_problem(name)
    if operation_result == "ok":
        assert operation_problem == ""
    elif operation_result == "changes":
        assert "changes data" in operation_problem
    else:
        assert "is not a read operation" in operation_problem

    tool_problem = _agent_tool_config_problem(name)
    if tool_result == "ok":
        assert tool_problem == ""
    elif tool_result == "write":
        assert "not read-only" in tool_problem
    else:
        assert "is refused" in tool_problem and "changes data" in tool_problem


# n1: proof emits conditional routes, including check failure route targets, and judges them.
def test_proof_emits_conditional_routes_including_check_failure_route(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("langgraph")
    use_fake_graph(monkeypatch, orchestrator)
    check_body = 'def body(inputs, context):\n    return {"passed": False, "failures": ["bad"]}\n'
    fix_body = 'def body(inputs, context):\n    return {"fixed": True}\n'
    good_body = 'def body(inputs, context):\n    return {"good": True}\n'
    nodes = [
        node("start", "trigger"),
        node("check", "check", on_fail="route(fix)"),
        node("good", "transform"),
        node("fix", "transform"),
    ]
    edges = [["start", "check"], ["check", "good"], ["check", "fix"]]
    bodies = {"check": check_body, "fix": fix_body, "good": good_body}
    project = write_project(tmp_path / "project", "langgraph", nodes, edges, bodies=bodies)
    expected_routes = {"start": ["check"], "check": ["fix"], "fix": []}
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps({
        "schema_version": 1, "id": "routes", "run_id": RUN_ID,
        "now": "2027-01-04T09:00:00Z", "answers": {},
        "expect": {"conditional_routes": expected_routes},
    }), encoding="utf-8")

    line, exit_code = run_proof(str(project), orchestrator, str(case_path))

    assert exit_code == 0 and line["status"] == "succeeded"
    assert line["conditional_routes"] == expected_routes
    assert line["runs"][0]["conditional_routes"] == expected_routes
