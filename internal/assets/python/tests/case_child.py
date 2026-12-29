"""Runs ONE run of a shared case in its own process, so a kill is a real process exit.

    python case_child.py <framework> <case file> <run index> <work folder>

It writes the project files a product has (forge_workflow.json, node bodies, prompts, connectors.json), then calls
the real run_once of forge_runtime.entrypoint with the orchestrator of the framework. Only connectors, model, node
bodies and clock are fakes (case_fake.py). The result goes to <work>/result-<run index>.json."""

import datetime
import importlib.util
import json
import os
import pathlib
import sys
import types

TESTS_DIRECTORY = pathlib.Path(__file__).resolve().parent
PROJECT_DIRECTORY = TESTS_DIRECTORY.parent / "project"
_CASE_FRAMEWORK = sys.argv[1] if len(sys.argv) > 1 else ""
RENDERED_PRODUCT = os.environ.get(f"FORGE_RENDERED_{_CASE_FRAMEWORK.upper()}_PRODUCT")
if RENDERED_PRODUCT:
    sys.path.insert(0, RENDERED_PRODUCT)
else:
    sys.path.insert(0, str(PROJECT_DIRECTORY / "common"))
sys.path.insert(0, str(TESTS_DIRECTORY))

import case_fake  # noqa: E402
from forge_runtime.entrypoint import run_once  # noqa: E402
from forge_runtime.errors import error_code_of  # noqa: E402


class FakeClock:
    """A clock that starts at the run's `now` and only moves when the runtime sleeps."""

    def __init__(self, start):
        self.moment = datetime.datetime.fromisoformat(start.replace("Z", "+00:00"))

    def now(self):
        return self.moment

    def sleep(self, milliseconds):
        self.moment = self.moment + datetime.timedelta(milliseconds=milliseconds)


class FakeStateGraph:
    """Enough of langgraph.graph.StateGraph to walk a graph the way LangGraph does."""

    def __init__(self, state_schema):
        self.nodes = {}
        self.edges = {}
        self.conditional_edges = {}

    def add_node(self, name, action):
        self.nodes[name] = action

    def add_edge(self, start, end):
        self.edges[start] = end

    def add_conditional_edges(self, source, path, path_map):
        self.conditional_edges[source] = (path, path_map)

    def compile(self):
        return self

    def invoke(self, state, config):
        waiting = [self.edges["__start__"]]
        steps = 0
        while waiting:
            current = waiting.pop(0)
            if current == "__end__":
                continue
            steps += 1
            if steps > config["recursion_limit"]:
                raise RuntimeError("recursion limit")
            state = dict(state, **self.nodes[current](state))
            path, path_map = self.conditional_edges[current]
            route = path(state)
            for target in (route if isinstance(route, list) else [route]):
                waiting.append(path_map[target])
        return state


class FakeUsage:
    def __init__(self):
        self.prompt_tokens = 1
        self.completion_tokens = 1
        self.total_tokens = 2


class FakeCrewAiBaseLLM:
    def __init__(self, **settings):
        self.settings = settings

    def _track_token_usage_internal(self, usage):
        self.usage = usage


class FakeCrewAiAgent:
    def __init__(self, **settings):
        self.__dict__.update(settings)


class FakeCrewAiTask:
    def __init__(self, **settings):
        self.__dict__.update(settings)
        self.agent = settings.get("agent")
        self.name = settings.get("name")
        self.description = settings.get("description", "")


class FakeCrewAiCrew:
    def __init__(self, **settings):
        self.agents = settings.get("agents", [])
        self.tasks = settings.get("tasks", [])

    def kickoff(self):
        raws = []
        for task in self.tasks:
            text = task.agent.llm.call(messages=[{"role": "user", "content": task.description}])
            raws.append(str(text))
        return types.SimpleNamespace(
            raw=raws[-1] if raws else "",
            tasks_output=[types.SimpleNamespace(raw=raw) for raw in raws],
            token_usage=FakeUsage(),
        )


def fake_crewai_module():
    return types.SimpleNamespace(
        BaseLLM=FakeCrewAiBaseLLM,
        LLM=lambda **settings: types.SimpleNamespace(settings=settings),
        Agent=FakeCrewAiAgent,
        Task=FakeCrewAiTask,
        Crew=FakeCrewAiCrew,
    )


def load_orchestrator(framework):
    if RENDERED_PRODUCT:
        path = pathlib.Path(RENDERED_PRODUCT) / "orchestrator.py"
    else:
        path = PROJECT_DIRECTORY / framework / "orchestrator.py"
    specification = importlib.util.spec_from_file_location(f"case_orchestrator_{framework}", path)
    module = importlib.util.module_from_spec(specification)
    specification.loader.exec_module(module)
    if framework != "python":
        module.framework_available = lambda: True
    if framework == "crewai":
        module._import_crewai = fake_crewai_module
    if framework == "langgraph":
        module._import_graph_module = lambda: types.SimpleNamespace(StateGraph=FakeStateGraph, START="__start__", END="__end__")
    return module


def retry_policy(retries):
    return {"retryOn": ["429", "5xx", "timeout"], "maxRetries": retries, "backoff": "none", "respectRetryAfter": False,
            "baseDelayMilliseconds": 1, "maxDelayMilliseconds": 1, "maxRetryAfterSeconds": 10, "seed": 1}


def definition_of(node):
    definition = {"id": node["id"], "kind": node["kind"], "effects": node.get("effects", "none"), "inputs": node.get("inputs", {}),
                  "replay": node.get("replay", "safe"), "retry": retry_policy(node.get("retries", 0))}
    for field in ("connector", "operation", "idempotency_key", "on_fail", "output_schema", "human", "timeout_ms", "model", "block", "settings"):
        if field in node:
            definition[field] = node[field]
    return definition


def connector_names(case_data):
    names = {target.split(".")[0] for target in case_data.get("answers", {}).get("connectors", {})}
    names.update(node["connector"] for node in case_data["workflow"]["nodes"] if "connector" in node)
    notify_target = case_data["workflow"].get("notify_target", "")
    if ":" in notify_target and notify_target.split(":")[0] not in ("", "log"):
        names.add(notify_target.split(":")[0])
    return sorted(names)


def write_project(case_data, framework, project_directory):
    """Writes the files of an exported project: the workflow, a body per node that needs one, prompts, connectors."""
    (project_directory / "nodes").mkdir(parents=True, exist_ok=True)
    (project_directory / "prompts").mkdir(exist_ok=True)
    workflow = case_data["workflow"]
    stored = {
        "schema_version": 1, "framework": framework, "spec_id": "runtime_case", "spec_hash": "a" * 64, "version": "1.0.0",
        "trigger": workflow.get("trigger", {"type": "manual"}), "order": [node["id"] for node in workflow["nodes"]],
        "edges": workflow["edges"], "schemas": workflow.get("schemas", {}), "notify_target": workflow.get("notify_target", ""),
        "secrets": workflow.get("secrets", []), "nodes": [definition_of(node) for node in workflow["nodes"]],
    }
    (project_directory / "forge_workflow.json").write_text(json.dumps(stored), encoding="utf-8")
    for node in workflow["nodes"]:
        if "block" in node:
            body = ("from forge_runtime.blocks import run_block\n\n\ndef body(inputs, context):\n"
                    f"    return run_block({node['block']!r}, {node.get('settings', {})!r}, inputs, context)\n")
        elif node["kind"] == "llm":
            (project_directory / "prompts" / f"{node['id']}.md").write_text(f"node:{node['id']}\n", encoding="utf-8")
            body = "def build_prompt(prompt_text, inputs):\n    return prompt_text\n"
        elif node["kind"] in ("agent", "transform", "check", "branch"):
            body = f"import case_fake\n\n\ndef body(inputs, context):\n    return case_fake.step_answer({node['id']!r}, inputs)\n"
        else:
            continue
        (project_directory / "nodes" / f"{node['id']}_body.py").write_text(body, encoding="utf-8")
    starts = {name: {"command": "fake-mcp-server", "args": []} for name in connector_names(case_data)}
    (project_directory / "connectors.json").write_text(json.dumps({"schema_version": 1, "connectors": starts}), encoding="utf-8")


def main(arguments):
    framework, case_file, run_index_text, work_text = arguments
    work_directory = pathlib.Path(work_text)
    case_data = json.loads(pathlib.Path(case_file).read_text(encoding="utf-8"))
    run_index = int(run_index_text)
    run = case_data["runs"][run_index]
    case_fake.configure(case_data, run_index, work_directory)
    project_directory = work_directory / "project"
    write_project(case_data, framework, project_directory)
    os.environ.update(run.get("environment", {}))
    environment = dict(os.environ, FORGE_DIR=str(work_directory / "state"))
    try:
        summary = run_once(str(project_directory), load_orchestrator(framework), run_id=run["run_id"], environment=environment,
                           clock=FakeClock(run["now"]), connector_factory=case_fake.connector_factory, llm_client=case_fake.FakeLlm())
        result = {"summary": summary}
    except Exception as error:  # a refusal is part of what a case can expect
        code = error_code_of(error)
        result = {"thrown": {"code": code, "message": str(error)}}
    (work_directory / f"result-{run_index}.json").write_text(json.dumps(result), encoding="utf-8")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
