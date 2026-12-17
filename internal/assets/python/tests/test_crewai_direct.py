"""Slice 20: direct CrewAI build runtime: named agents and tasks, one crew for neighbouring AI steps, tokens."""

import json
import types
from pathlib import Path

import pytest

from conftest import RUN_ID, FakeClock, load_orchestrator, node, read_trace, write_project
from forge_runtime.entrypoint import check_project, run_once
from forge_runtime.llm_client import CountingLlmClient, LlmRequest
from forge_runtime.proof import run_proof
from forge_runtime.workflow import load_workflow


class FakeUsage:
    def __init__(self, prompt_tokens=0, completion_tokens=0):
        self.prompt_tokens = prompt_tokens
        self.completion_tokens = completion_tokens
        self.total_tokens = prompt_tokens + completion_tokens


class FakeTask:
    def __init__(self, settings):
        self.settings = settings
        self.name = settings.get("name")


class FakeCrew:
    def __init__(self, settings, module):
        self.settings = settings
        self.module = module

    def kickoff(self):
        self.module.kickoffs += 1
        count = len(self.settings["tasks"])
        raws = [self.module.next_output() for _ in range(count)]
        return types.SimpleNamespace(
            raw=raws[-1],
            tasks_output=[types.SimpleNamespace(raw=raw) for raw in raws],
            token_usage=FakeUsage(*self.module.tokens),
        )


class FakeCrewAi:
    """A small stand-in for the crewai package that records what the orchestrator builds."""

    def __init__(self, outputs=None, tokens=(3, 2), error=None):
        self.outputs = list(outputs or [])
        self.tokens = tokens
        self.error = error
        self.kickoffs = 0
        self.llms = []
        self.agents = []
        self.tasks = []
        self.crews = []

    def next_output(self):
        return self.outputs.pop(0) if len(self.outputs) > 1 else (self.outputs[0] if self.outputs else "answer")

    def LLM(self, **settings):
        self.llms.append(settings)
        return types.SimpleNamespace(settings=settings)

    def Agent(self, **settings):
        agent = types.SimpleNamespace(**settings)
        self.agents.append(agent)
        return agent

    def Task(self, **settings):
        task = FakeTask(settings)
        self.tasks.append(task)
        return task

    def Crew(self, **settings):
        self.crews.append(settings)
        return FakeCrew(settings, self)


def block_body(block, settings):
    return (
        "from forge_runtime.blocks import run_block\n"
        f"SETTINGS = {settings!r}\n"
        "BLOCK_FRAMEWORK = 'crewai'\n"
        "def body(inputs, context):\n"
        f"    return run_block({block!r}, SETTINGS, inputs, context)\n"
    )


def ai_node(node_id, prompt, **fields):
    definition = node(node_id, "llm", block="text.write", settings={"prompt": prompt}, inputs={})
    definition.update(fields)
    return definition


def project_for(tmp_path, nodes, edges, fakes):
    project = write_project(tmp_path / "project", "crewai", nodes, edges, bodies=fakes.get("bodies", {}))
    state = tmp_path / "state"
    state.mkdir(exist_ok=True)
    (state / "credentials.json").write_text('{"schema_version": 1, "openrouter_api_key": "test-key"}')
    return project, state


def run_project(project, state, orchestrator, **kwargs):
    return run_once(str(project), orchestrator, run_id=RUN_ID, environment={"FORGE_DIR": str(state)}, clock=FakeClock(), **kwargs)


def test_crewai_reads_used_tokens_from_the_result_not_zero():
    orchestrator = load_orchestrator("crewai")
    fake = FakeCrewAi(outputs=['{"subject": "Referral"}'], tokens=(7, 3))
    client = orchestrator.CrewAiLlmClient("test-key", fake)

    response = client.complete(LlmRequest(prompt="Draft the mail", max_tokens=50))

    assert (response.input_tokens, response.output_tokens) == (7, 3)
    counting = CountingLlmClient(orchestrator.CrewAiLlmClient("test-key", fake))
    counting.complete(LlmRequest(prompt="Draft the mail", max_tokens=50))
    assert counting.tokens == 10


def test_two_neighbouring_ai_steps_form_one_crew_with_two_named_agents_and_tasks(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    fake = FakeCrewAi(outputs=['{"text": "First summary"}', '{"text": "Second summary"}'], tokens=(7, 3))
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: fake)
    first = ai_node("first", "Summarise the news.")
    second = ai_node("second", "Polish the summary.", inputs={"text": {"node": "first", "field": "text"}},
                     role="Copy editor", goal="Polish the text.", backstory="You are a careful copy editor.")
    nodes = [node("start", "trigger"), first, second]
    bodies = {"first": block_body("text.write", {"prompt": "Summarise the news."}),
              "second": block_body("text.write", {"prompt": "Polish the summary."})}
    project, state = project_for(tmp_path, nodes, [["start", "first"], ["first", "second"]], {"bodies": bodies})

    summary = run_project(project, state, orchestrator)

    assert summary["status"] == "succeeded"
    assert fake.kickoffs == 1
    assert len(fake.crews) == 1 and len(fake.crews[0]["tasks"]) == 2
    assert [agent.role for agent in fake.agents] == ["News editor", "Copy editor"]
    assert fake.agents[0].goal == "Write clear, accurate text for the workflow step and answer in the requested form."
    assert fake.agents[0].backstory.startswith("You are an editor")
    assert fake.agents[1].goal == "Polish the text." and fake.agents[1].backstory == "You are a careful copy editor."
    assert all(agent.allow_delegation is False for agent in fake.agents)
    assert [task.name for task in fake.tasks] == ["first", "second"]
    assert all(task.settings["expected_output"] for task in fake.tasks)
    assert all('"text"' in task.settings["description"] for task in fake.tasks)
    assert "context" not in fake.tasks[0].settings
    assert fake.tasks[1].settings["context"] == [fake.tasks[0]]
    spans = {span["node_id"]: span for span in read_trace(state, RUN_ID)}
    assert spans["first"]["tokens"] == 10
    assert spans["first"]["cost_source"] == "unknown"


def test_an_approval_ends_the_crew_and_starts_another(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    fake = FakeCrewAi(outputs=['{"text": "Draft one"}', '{"text": "Draft two"}'])
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: fake)
    nodes = [
        node("start", "trigger"),
        ai_node("first", "Write the first draft."),
        node("ask", "human", block="approval.ask", settings={"channel": "cli"}, inputs={}),
        ai_node("second", "Write the second draft.", inputs={"draft": {"node": "first", "field": "text"}}),
    ]
    bodies = {
        "first": block_body("text.write", {"prompt": "Write the first draft."}),
        "ask": block_body("approval.ask", {"channel": "cli"}),
        "second": block_body("text.write", {"prompt": "Write the second draft."}),
    }
    project, state = project_for(tmp_path, nodes, [["start", "first"], ["first", "ask"], ["ask", "second"]], {"bodies": bodies})

    summary = run_project(project, state, orchestrator, decide_approval=lambda question: "approved")

    assert summary["status"] == "succeeded"
    assert fake.kickoffs == 2
    assert [[task.name for task in crew["tasks"]] for crew in fake.crews] == [["first"], ["second"]]
    assert [span["node_id"] for span in read_trace(state, RUN_ID) if span["status"] == "ok"] == ["start", "first", "ask", "second"]


def test_a_check_and_a_send_also_end_the_crew(tmp_path):
    orchestrator = load_orchestrator("crewai")
    nodes = {
        "ai_one": ai_node("ai_one", "one"),
        "check": node("check", "check"),
        "ai_two": ai_node("ai_two", "two", inputs={"in": {"node": "ai_one", "field": "text"}}),
        "send": node("send", "action", effects="external_write", connector="gmail", operation="send"),
        "ai_three": ai_node("ai_three", "three", inputs={"in": {"node": "send", "field": "text"}}),
    }
    workflow = types.SimpleNamespace(
        nodes=nodes,
        order=["ai_one", "check", "ai_two", "send", "ai_three"],
        edges=[["ai_one", "check"], ["check", "ai_two"], ["ai_two", "send"], ["send", "ai_three"]],
    )

    assert orchestrator.crew_groups(workflow) == [["ai_one"], ["ai_two"], ["ai_three"]]


def test_agent_task_block_builds_an_agent_with_the_listed_tools(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    fake = FakeCrewAi(outputs=['{"text": "Found three stories."}'])
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: fake)
    settings = {"prompt": "Find today's news.", "tools": ["web_search", "http_read"], "step_cap": 5}
    task = node("research", "agent", block="agent.task", settings=settings, inputs={})
    project, state = project_for(tmp_path, [node("start", "trigger"), task], [["start", "research"]],
                                 {"bodies": {"research": block_body("agent.task", settings)}})

    summary = run_project(project, state, orchestrator)

    assert summary["status"] == "succeeded"
    agent = fake.agents[0]
    tool_names = [getattr(tool, "name", getattr(tool, "__name__", tool)) for tool in agent.tools]
    assert tool_names == ["web_search", "http_read"]
    assert agent.max_iter == 5
    span = {item["node_id"]: item for item in read_trace(state, RUN_ID)}["research"]
    assert span["output"] == {"text": "Found three stories."}


def test_agent_task_tools_use_crewai_tools_base_tool(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")

    class BaseTool:
        def __init__(self, name, description):
            self.name = name
            self.description = description

    class Agent:
        def __init__(self, **settings):
            for tool in settings.get("tools", []):
                assert isinstance(tool, BaseTool), "CrewAI Agent only accepts BaseTool instances"
            self.__dict__.update(settings)

    class FakeWithTools(FakeCrewAi):
        tools = types.SimpleNamespace(BaseTool=BaseTool)

        def Agent(self, **settings):
            agent = Agent(**settings)
            self.agents.append(agent)
            return agent

    fake = FakeWithTools(outputs=['{"text": "Found three stories."}'])
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: fake)
    settings = {"prompt": "Find today's news.", "tools": ["web_search", "http_read"], "step_cap": 5}
    task = node("research", "agent", block="agent.task", settings=settings, inputs={})
    project, state = project_for(tmp_path, [node("start", "trigger"), task], [["start", "research"]],
                                 {"bodies": {"research": block_body("agent.task", settings)}})

    summary = run_project(project, state, orchestrator)

    assert summary["status"] == "succeeded"
    assert [tool.name for tool in fake.agents[0].tools] == ["web_search", "http_read"]
    assert all(isinstance(tool, BaseTool) for tool in fake.agents[0].tools)


def test_block_tasks_enforce_their_output_schema(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    fake = FakeCrewAi(outputs=['{"text": "A written summary"}'])
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: fake)
    settings = {"prompt": "Summarise the news."}
    project, state = project_for(tmp_path, [node("start", "trigger"), ai_node("write", "Summarise the news.", inputs={})],
                                 [["start", "write"]], {"bodies": {"write": block_body("text.write", settings)}})

    summary = run_project(project, state, orchestrator)

    assert summary["status"] == "succeeded"
    task_settings = fake.tasks[0].settings
    assert task_settings["expected_output"] == orchestrator._JSON_EXPECTED_OUTPUT
    assert "Answer with one JSON object only" in task_settings["description"]
    assert '"text"' in task_settings["description"]
    span = {item["node_id"]: item for item in read_trace(state, RUN_ID)}["write"]
    assert span["output"] == {"text": "A written summary"}


def test_approval_ask_block_works_in_crewai(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: FakeCrewAi())
    nodes = [node("start", "trigger"), node("ask", "human", block="approval.ask", settings={"channel": "cli"}, inputs={},
                                             human={"channel": "cli", "timeout_ms": 60000})]
    bodies = {"ask": block_body("approval.ask", {"channel": "cli"})}
    project, state = project_for(tmp_path, nodes, [["start", "ask"]], {"bodies": bodies})

    waiting = run_project(project, state, orchestrator)

    assert waiting["status"] == "waiting_approval"
    approved = run_project(project, state, orchestrator, decide_approval=lambda question: "approved")
    assert approved["status"] == "succeeded"
    outputs = {item["node_id"]: item["output"] for item in read_trace(state, RUN_ID) if item["status"] == "ok" and item["output"]}
    assert outputs["ask"] == {"approved": True, "decided_by": "person"}


def test_check_and_missing_package_proof_are_not_done_without_importing_crewai(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "framework_version", lambda: "1.15.52")
    monkeypatch.setattr(orchestrator.importlib, "import_module", lambda name: (_ for _ in ()).throw(AssertionError("imported crewai")))
    project = write_project(tmp_path / "project", "crewai", [node("start", "trigger")], [])
    line = check_project(str(project), orchestrator)
    assert line["framework_available"] is True and line["framework_version"] == "1.15.52"

    monkeypatch.setattr(orchestrator, "framework_available", lambda: False)
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps({"schema_version": 1, "id": "one", "expect": {"status": "succeeded"}}), encoding="utf-8")
    proof_line, proof_exit = run_proof(str(project), orchestrator, str(case_path))
    assert proof_exit == 0 and proof_line["status"] == "not_done"
    assert proof_line["reason"] == "not done: CrewAI is not installed"
    assert proof_line["framework_steps"] == 0 and proof_line["tokens"] == 0


def test_proof_model_wrapper_takes_the_injected_answer_and_reports_usage():
    orchestrator = load_orchestrator("crewai")

    class BaseLLM:
        def __init__(self, **settings):
            self.settings = settings
            self.usage = {}

        def _track_token_usage_internal(self, usage):
            self.usage = usage

    class AnsweringClient:
        def __init__(self, answer):
            self.answer = answer

        def complete(self, request):
            return self.answer

    fake = types.SimpleNamespace(BaseLLM=BaseLLM)
    from forge_runtime.llm_client import LlmResponse
    model = orchestrator.proof_model_factory(AnsweringClient(LlmResponse("Summary of Proof News", None, "m", "end_turn", 0, 0)))(
        fake, LlmRequest(prompt="Summarise", max_tokens=10))
    assert model.call(messages=[{"role": "user", "content": "Summarise"}]) == "Summary of Proof News"
    assert model.usage == {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}
    json_model = orchestrator.proof_model_factory(AnsweringClient(LlmResponse("x", {"title": "T"}, "m", "end_turn", 2, 1)))(
        fake, LlmRequest(prompt="Summarise", max_tokens=10))
    assert json_model.call(messages="Summarise") == '{"title": "T"}'


def test_proof_reports_agents_steps_and_tokens_with_the_injected_model_answer(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    fake = FakeCrewAi(outputs=['{"text": "Summary of Proof News: AI agents ship"}'], tokens=(4, 2))
    fake.BaseLLM = type("BaseLLM", (), {"__init__": lambda self, **kwargs: None})
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: fake)
    settings = {"prompt": "Summarise the news items."}
    nodes = [node("start", "trigger"), node("write_summary", "llm", block="text.write", settings=settings, inputs={})]
    project, _state = project_for(tmp_path, nodes, [["start", "write_summary"]],
                                  {"bodies": {"write_summary": block_body("text.write", settings)}})
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps({
        "schema_version": 1, "id": "full", "expect": {"status": "succeeded"},
        "answers": {"models": {"*": [{"returns": {"text": "Summary of Proof News: AI agents ship"}}]}},
    }), encoding="utf-8")

    line, exit_code = run_proof(str(project), orchestrator, str(case_path))

    assert exit_code == 0 and line["status"] == "succeeded"
    assert line["framework_steps"] == 1
    assert line["agents"] == ["News editor"]
    assert line["tokens"] == 6


def test_the_code_custom_python_body_runs_in_crewai(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: FakeCrewAi())
    source = "def body(inputs, context):\n    return {\"ok\": True}\n"
    nodes = [node("start", "trigger"), node("shape", "transform", block="code.custom",
                                               settings={"source": source, "language": "python"}, inputs={})]
    project, state = project_for(tmp_path, nodes, [["start", "shape"]], {"bodies": {"shape": source}})

    summary = run_project(project, state, orchestrator)

    assert summary["status"] == "succeeded"
    span = {item["node_id"]: item for item in read_trace(state, RUN_ID)}["shape"]
    assert span["output"] == {"ok": True}


def test_system_instruction_reaches_the_crew_agent_and_task(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    fake = FakeCrewAi(outputs=['{"text": "First draft"}', '{"text": "Polished draft"}'])
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: fake)
    first_settings = {"prompt": "Write the first draft.", "system": "Always cite sources."}
    second_settings = {"prompt": "Polish the draft.", "system": "Keep the tone neutral."}
    first = node("first", "llm", block="text.write", settings=first_settings, inputs={})
    second = node("second", "llm", block="text.write", settings=second_settings,
                  inputs={"text": {"node": "first", "field": "text"}})
    bodies = {"first": block_body("text.write", first_settings), "second": block_body("text.write", second_settings)}
    project, state = project_for(tmp_path, [node("start", "trigger"), first, second],
                                 [["start", "first"], ["first", "second"]], {"bodies": bodies})

    summary = run_project(project, state, orchestrator)

    assert summary["status"] == "succeeded"
    assert "Always cite sources." in fake.agents[0].backstory
    assert "Always cite sources." in fake.tasks[0].settings["description"]
    assert "Keep the tone neutral." in fake.agents[1].backstory
    assert "Keep the tone neutral." in fake.tasks[1].settings["description"]


def test_later_crew_block_task_keeps_its_input_context(tmp_path, monkeypatch):
    orchestrator = load_orchestrator("crewai")
    fake = FakeCrewAi(outputs=['{"text": "First draft"}', '{"text": "Polished draft"}'])
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: fake)
    first_settings = {"prompt": "Write the first draft."}
    second_settings = {"prompt": "Polish the draft."}
    first = node("first", "llm", block="text.write", settings=first_settings, inputs={})
    second = node("second", "llm", block="text.write", settings=second_settings,
                  inputs={"text": {"node": "first", "field": "text"}})
    bodies = {"first": block_body("text.write", first_settings), "second": block_body("text.write", second_settings)}
    project, state = project_for(tmp_path, [node("start", "trigger"), first, second],
                                 [["start", "first"], ["first", "second"]], {"bodies": bodies})

    summary = run_project(project, state, orchestrator)

    assert summary["status"] == "succeeded"
    second_description = fake.tasks[1].settings["description"]
    assert "Input data" in second_description
    assert fake.tasks[1].settings["context"] == [fake.tasks[0]]


@pytest.mark.parametrize("answer", ["plain text, not JSON", '{"wrong": "shape"}', '{"text": 7}'])
def test_block_task_rejects_an_answer_that_is_not_the_blocks_json_schema(tmp_path, monkeypatch, answer):
    orchestrator = load_orchestrator("crewai")
    fake = FakeCrewAi(outputs=[answer])
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: fake)
    settings = {"prompt": "Summarise the news."}
    project, state = project_for(tmp_path, [node("start", "trigger"), ai_node("write", "Summarise the news.", inputs={})],
                                 [["start", "write"]], {"bodies": {"write": block_body("text.write", settings)}})

    summary = run_project(project, state, orchestrator)

    assert summary["status"] == "failed"
    assert summary["failed_node"] == "write"
    assert summary["error_code"] == "malformed_response"


@pytest.mark.parametrize("block, kind", [("text.write", "llm"), ("agent.task", "agent")])
def test_later_crew_block_task_validates_the_fixed_block_schema_with_a_user_output_schema(tmp_path, monkeypatch, block, kind):
    orchestrator = load_orchestrator("crewai")
    fake = FakeCrewAi(outputs=['{"text": "First draft"}', '{"wrong": "shape"}'], tokens=(7, 3))
    monkeypatch.setattr(orchestrator, "framework_available", lambda: True)
    monkeypatch.setattr(orchestrator, "_import_crewai", lambda: fake)
    first_settings = {"prompt": "Write the first draft."}
    second_settings = {"prompt": "Polish the draft."}
    first = node("first", "llm", block="text.write", settings=first_settings, inputs={})
    second = node("second", kind, block=block, settings=second_settings,
                  inputs={"text": {"node": "first", "field": "text"}}, output_schema="Draft")
    schemas = {"Draft": {"type": "object", "required": ["text"], "properties": {"text": {"type": "string"}}}}
    bodies = {"first": block_body("text.write", first_settings), "second": block_body(block, second_settings)}
    project = write_project(tmp_path / "project", "crewai", [node("start", "trigger"), first, second],
                            [["start", "first"], ["first", "second"]], bodies=bodies, schemas=schemas)
    state = tmp_path / "state"
    state.mkdir(exist_ok=True)
    (state / "credentials.json").write_text('{"schema_version": 1, "openrouter_api_key": "test-key"}')

    summary = run_project(project, state, orchestrator)

    assert summary["status"] == "failed"
    assert summary["error_code"] == "malformed_response"
