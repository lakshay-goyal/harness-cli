"""Runs the shared node case files (tests/fixtures/<node>/cases and mutants) against a Python product.

The case JSON files are the same files the Node tests read (S39/S01 step 4): one file per case with inputs and
optional expected output, and one file per mutant with inputs that a check must catch.
"""

import dataclasses
import datetime
import json
import os

from .errors import WorkflowError
from .files import compact_json
from .llm_client import LlmResponse
from .node_context import NodeContext
from .run_node import run_node
from .workflow import BODY_KINDS, _import_body_module, body_function_name, check_workflow, load_workflow, prompt_file_of

TEST_RUN_ID = "run-20270104T090000-0a0b0c"
TEST_START = datetime.datetime(2027, 1, 4, 9, 0, 0, tzinfo=datetime.timezone.utc)


class _FixedClock:
    def __init__(self):
        self.moment = TEST_START

    def now(self):
        return self.moment

    def sleep(self, milliseconds):
        self.moment = self.moment + datetime.timedelta(milliseconds=milliseconds)


class _RefusingLlm:
    def complete(self, request):
        raise RuntimeError("node tests never call the LLM")


class _RefusingConnectors:
    def get(self, name):
        raise RuntimeError("node tests only hand out fixture clients")


class _FixtureConnector:
    """Returns the fixture result recorded for one action node call."""

    def __init__(self, config):
        self.config = config if isinstance(config, dict) else {}

    def call(self, operation, input, idempotency_key=None):
        if self.config.get("error"):
            raise RuntimeError(str(self.config["error"]))
        return self.config.get("result", {})


class _FixtureConnectors:
    """Hands out the fixture connector for action node cases."""

    def __init__(self, config):
        self.config = config if isinstance(config, dict) else {}

    def get(self, name):
        return _FixtureConnector(self.config)


class _RefusingGate:
    def perform(self, request):
        raise RuntimeError("node tests never write")


class _RefusingStore:
    def perform_once(self, key, replay, run_id, node_id, action):
        raise RuntimeError("node tests never write")


class _FixtureLlm:
    """The model answer a block fixture asks for, so node tests stay offline and repeatable."""

    def __init__(self, config):
        self.config = config if isinstance(config, dict) else {}

    def complete(self, request):
        if self.config.get("error"):
            raise RuntimeError(str(self.config["error"]))
        json_value = self.config.get("json")
        return LlmResponse(str(self.config.get("text", "model answer")), json_value, "fixture", "end_turn", 0, 0)


class _FixtureEffectGate:
    """Answers an email.send fixture from its connector result without writing outside the test."""

    def __init__(self, connector):
        self.connector = connector if isinstance(connector, dict) else {}

    def perform(self, request):
        if self.connector.get("error"):
            raise WorkflowError("send_failed", request.get("node_id", ""),
                                f"{request.get('connector', 'connector')} send failed: {self.connector['error']}")
        return {"result": self.connector.get("result", {"message_id": "m-1"})}


class _FixtureStore:
    """A no-op idempotency store for one fixture case."""

    def perform_once(self, key, replay, run_id, node_id, action):
        return "performed", action()


@dataclasses.dataclass
class CaseOutcome:
    cases: int = 0
    mutants: int = 0
    failures: list = dataclasses.field(default_factory=list)


def _fixture_files(project_directory, node_id, folder):
    directory = os.path.join(project_directory, "tests", "fixtures", node_id, folder)
    if not os.path.isdir(directory):
        return []
    return [os.path.join(directory, name) for name in sorted(os.listdir(directory)) if name.endswith(".json")]


def _read_json(path):
    with open(path, encoding="utf-8") as handle:
        return json.load(handle)


def _context_for(node_id, framework, project_directory, version):
    return NodeContext(
        run_id=TEST_RUN_ID, node_id=node_id, mode="simulate", framework=framework, clock=_FixedClock(),
        state_directory=os.path.join(project_directory, ".forge-test"), project_directory=project_directory,
        version=version, llm=_RefusingLlm(), connectors=_RefusingConnectors(), effect_gate=_RefusingGate(),
        idempotency_store=_RefusingStore(), outputs={}, seed_base=TEST_RUN_ID,
    )


def _apply_fixture_context(context, data, node_id, block):
    fixture_context = data.get("context") if isinstance(data, dict) else None
    if not isinstance(fixture_context, dict):
        return
    if "llm" in fixture_context:
        context.llm = _FixtureLlm(fixture_context.get("llm"))
    if "fetch" in fixture_context:
        fetch = fixture_context.get("fetch")
        responses = list(fetch) if isinstance(fetch, list) else None

        def fetch_text(_url, _options, fetch=fetch, responses=responses):
            if responses is not None:
                if not responses:
                    raise RuntimeError("no mocked response left")
                return responses.pop(0)
            return fetch

        context.fetch_text = fetch_text
    if isinstance(fixture_context.get("resolve"), list):
        addresses = list(fixture_context["resolve"])
        context.resolve_host = lambda _hostname, addresses=addresses: addresses[0] if addresses else []
    if "connector" in fixture_context or block == "email.send":
        connector = fixture_context.get("connector") or {}
        context.effect_gate = _FixtureEffectGate(connector)
        context.idempotency_store = _FixtureStore()
        context.connectors = _FixtureConnectors(connector)
    if isinstance(fixture_context.get("outputs"), dict):
        context.outputs = dict(fixture_context["outputs"])
    if isinstance(fixture_context.get("approval"), str):
        decision = fixture_context["approval"]
        context.decide_approval = lambda _question, decision=decision: decision


def _run_body(node_id, kind, definition, workflow, body, inputs, framework, project_directory, data):
    if definition.get("block"):
        context = _context_for(node_id, framework, project_directory, workflow.version)
        if definition.get("block") == "approval.ask":
            context.decide_approval = lambda _question: "approved"
        _apply_fixture_context(context, data, node_id, definition.get("block"))
        return run_node(definition, context, inputs, body, workflow.schemas)
    if kind == "llm":
        path = os.path.join(project_directory, prompt_file_of(definition))
        prompt_text = ""
        if os.path.isfile(path):
            with open(path, encoding="utf-8") as handle:
                prompt_text = handle.read()
        return body(prompt_text, inputs)
    context = _context_for(node_id, framework, project_directory, workflow.version)
    _apply_fixture_context(context, data, node_id, definition.get("block"))
    if body is None:
        return run_node(definition, context, inputs, None, workflow.schemas)
    return body(inputs, context)


def _is_caught(result, error):
    if error is not None:
        return getattr(error, "code", None) == "check_failed"
    return isinstance(result, dict) and result.get("passed") is False


def _run_one_node(workflow, orchestrator, project_directory, node_id, outcome):
    definition = workflow.nodes[node_id]
    kind = definition.get("kind")
    is_block = bool(definition.get("block"))
    body = None
    if kind in BODY_KINDS or is_block:
        module = _import_body_module(project_directory, node_id)
        function_name = "body" if is_block else body_function_name(kind)
        function = getattr(module, function_name, None)
        if not callable(function):
            outcome.failures.append(f"node {node_id}: no {function_name} function")
            return
        body = function
    for path in _fixture_files(project_directory, node_id, "cases"):
        outcome.cases += 1
        name = os.path.splitext(os.path.basename(path))[0]
        data = _read_json(path)
        inputs = data.get("inputs")
        if not isinstance(inputs, dict):
            outcome.failures.append(f"node {node_id} case {name}: inputs must be a JSON object")
            continue
        try:
            result = _run_body(node_id, kind, definition, workflow, body, inputs, orchestrator.FRAMEWORK, project_directory, data)
        except Exception as error:  # noqa: BLE001 - report any body failure as a case failure
            outcome.failures.append(f"node {node_id} case {name}: {type(error).__name__}: {error}")
            continue
        if kind == "check" and isinstance(result, dict) and result.get("passed") is False:
            outcome.failures.append(f"node {node_id} case {name}: known-good input was rejected: {result.get('failures')}")
            continue
        expected = data.get("expected")
        if expected is not None and result != expected:
            outcome.failures.append(f"node {node_id} case {name}: expected {compact_json(expected)}, got {compact_json(result)}")
    for path in _fixture_files(project_directory, node_id, "mutants"):
        outcome.mutants += 1
        name = os.path.splitext(os.path.basename(path))[0]
        data = _read_json(path)
        inputs = data.get("inputs")
        if not isinstance(inputs, dict):
            outcome.failures.append(f"node {node_id} mutant {name}: inputs must be a JSON object")
            continue
        result, error = None, None
        try:
            result = _run_body(node_id, kind, definition, workflow, body, inputs, orchestrator.FRAMEWORK, project_directory, data)
        except Exception as caught:  # noqa: BLE001 - a check failure is a caught mutant
            error = caught
        if not _is_caught(result, error):
            outcome.failures.append(f"node {node_id} mutant {name}: known-bad input was not caught")


def run_shared_cases(project_directory, orchestrator, node_ids=None):
    """Runs the shared case files of the chosen nodes (or every node), returning a dict for one JSON output line."""
    workflow = load_workflow(project_directory)
    check_workflow(workflow, orchestrator.FRAMEWORK)
    selected = workflow.order if node_ids is None else node_ids
    outcome = CaseOutcome()
    for node_id in selected:
        if node_id not in workflow.nodes:
            outcome.failures.append(f"node {node_id}: not in the workflow")
            continue
        _run_one_node(workflow, orchestrator, project_directory, node_id, outcome)
    line = {"test": "ok" if not outcome.failures else "failed", "cases": outcome.cases, "mutants": outcome.mutants}
    if outcome.failures:
        line["failure"] = outcome.failures[0]
    return line, outcome.failures
