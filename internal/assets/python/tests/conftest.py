"""Shared helpers of the Python export runtime tests: a project writer, a fake clock, fake connectors and a fake LLM."""

import datetime
import importlib.util
import json
import pathlib
import re
import shutil
import sys

import pytest

ASSETS_DIRECTORY = pathlib.Path(__file__).resolve().parent.parent
PROJECT_DIRECTORY = ASSETS_DIRECTORY / "project"
COMMON_DIRECTORY = PROJECT_DIRECTORY / "common"
STUB_TEMPLATE_PATH = ASSETS_DIRECTORY / "node_body_stub.py.tmpl"
SPEC_HASH = "a" * 64
RUN_ID = "run-20261128T090000-3fa9c1"
SECOND_RUN_ID = "run-20261128T100000-0b1c2d"

if str(COMMON_DIRECTORY) not in sys.path:
    sys.path.insert(0, str(COMMON_DIRECTORY))

from forge_runtime.errors import ConnectorCallError  # noqa: E402
from forge_runtime.llm_client import LlmResponse  # noqa: E402


def load_orchestrator(framework):
    """Imports project/<framework>/orchestrator.py under a unique module name."""
    path = PROJECT_DIRECTORY / framework / "orchestrator.py"
    specification = importlib.util.spec_from_file_location(f"forge_test_orchestrator_{framework}", path)
    module = importlib.util.module_from_spec(specification)
    specification.loader.exec_module(module)
    return module


def retry_policy(max_retries=2, respect_retry_after=False):
    """A retry policy that never waits on backoff, so tests only see Retry-After waits."""
    return {
        "retryOn": ["429", "5xx", "timeout"],
        "maxRetries": max_retries,
        "backoff": "none",
        "respectRetryAfter": respect_retry_after,
        "baseDelayMilliseconds": 1,
        "maxDelayMilliseconds": 1,
        "maxRetryAfterSeconds": 10,
        "seed": 1,
    }


def node(node_id, kind, **fields):
    """A node definition with the TypeScript NodeDefinition fields and safe defaults."""
    definition = {"id": node_id, "kind": kind, "effects": "none", "inputs": {}, "replay": "safe", "retry": retry_policy()}
    definition.update(fields)
    return definition


def write_project(directory, framework, nodes, edges, bodies=None, prompts=None, schemas=None, notify_target="", connectors=None):
    """Writes forge_workflow.json, nodes/<id>_body.py, prompts/<id>.md and connectors.json into directory."""
    directory = pathlib.Path(directory)
    (directory / "nodes").mkdir(parents=True, exist_ok=True)
    (directory / "prompts").mkdir(parents=True, exist_ok=True)
    workflow = {
        "schema_version": 1,
        "framework": framework,
        "spec_id": "referral_mail",
        "spec_hash": SPEC_HASH,
        "version": "1.0.0",
        "trigger": {"type": "schedule", "every": "1h", "time_zone": "UTC"},
        "order": [definition["id"] for definition in nodes],
        "edges": edges,
        "schemas": schemas or {},
        "notify_target": notify_target,
        "nodes": nodes,
    }
    (directory / "forge_workflow.json").write_text(json.dumps(workflow), encoding="utf-8")
    for node_id, source in (bodies or {}).items():
        (directory / "nodes" / f"{node_id}_body.py").write_text(source, encoding="utf-8")
    for node_id, text in (prompts or {}).items():
        (directory / "prompts" / f"{node_id}.md").write_text(text, encoding="utf-8")
    starts = {name: {"command": "fake-mcp-server", "args": []} for name in (connectors or [])}
    (directory / "connectors.json").write_text(json.dumps({"schema_version": 1, "connectors": starts}), encoding="utf-8")
    return directory


def copy_runnable_project(directory, framework):
    """Copies main.py, forge_runtime, nodes/__init__.py and the framework's orchestrator into directory."""
    directory = pathlib.Path(directory)
    shutil.copytree(COMMON_DIRECTORY, directory, dirs_exist_ok=True, ignore=shutil.ignore_patterns("__pycache__"))
    shutil.copy(PROJECT_DIRECTORY / framework / "orchestrator.py", directory / "orchestrator.py")
    return directory


def render_stub(node_id, kind, return_contract):
    """Renders node_body_stub.py.tmpl the way Go's text/template does for its few actions."""
    text = STUB_TEMPLATE_PATH.read_text(encoding="utf-8")
    pattern = re.compile(r'<% if eq \.Kind "llm" %>(.*?)<% else %>(.*?)<% end %>', re.DOTALL)
    match = pattern.search(text)
    chosen = match.group(1) if kind == "llm" else match.group(2)
    text = text[: match.start()] + chosen + text[match.end() :]
    return text.replace("<% .ID %>", node_id).replace("<% .Kind %>", kind).replace("<% .ReturnContract %>", return_contract)


class FakeClock:
    """A clock that starts at a fixed time and only moves when sleep is called."""

    def __init__(self):
        self.moment = datetime.datetime(2026, 11, 28, 9, 0, 0, tzinfo=datetime.timezone.utc)
        self.sleeps = []

    def now(self):
        return self.moment

    def sleep(self, milliseconds):
        self.sleeps.append(milliseconds)
        self.moment = self.moment + datetime.timedelta(milliseconds=milliseconds)


class FakeConnector:
    """Answers calls from a list of results; an Exception in the list is raised instead. The last one repeats."""

    def __init__(self, name, results):
        self.name = name
        self.results = list(results)
        self.calls = []

    def call(self, operation, input, idempotency_key=None):
        self.calls.append({"operation": operation, "input": input, "idempotency_key": idempotency_key})
        result = self.results.pop(0) if len(self.results) > 1 else self.results[0]
        if isinstance(result, Exception):
            raise result
        return result


def status_failure(connector, operation, status, retry_after_seconds=None):
    """The error an MCP connector raises for an HTTP status."""
    return ConnectorCallError(connector, operation, "status", status, retry_after_seconds)


def connector_factory(fakes):
    """A ConnectorRegistry client_factory that hands out the fake connectors by name."""

    def build(name, command, args):
        return fakes[name]

    return build


class FakeLlm:
    """Answers every request with the same text (and json), and records the requests."""

    def __init__(self, text="drafted", json_value=None):
        self.text = text
        self.json_value = json_value
        self.requests = []

    def complete(self, request):
        self.requests.append(request)
        return LlmResponse(self.text, self.json_value, "fake-model", "end_turn", 1, 1)


def read_trace(state_directory, run_id):
    path = pathlib.Path(state_directory) / "runs" / run_id / "trace.jsonl"
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines()]


def read_run_record(state_directory, run_id):
    return json.loads((pathlib.Path(state_directory) / "runs" / run_id / "run.json").read_text(encoding="utf-8"))


@pytest.fixture
def python_orchestrator():
    return load_orchestrator("python")


@pytest.fixture
def clock():
    return FakeClock()
