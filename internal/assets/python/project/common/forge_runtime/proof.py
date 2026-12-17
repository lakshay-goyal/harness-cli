"""Runs one shared proof case (`main.py --proof <case>`) with a fake clock, connectors and model answers.

The case JSON is shared by the Node and Python product runners (slice 18 adds the platform proof sheet).
"""

import datetime
import json
import os

from .errors import WorkflowError
from .files import compact_json
from .llm_client import LlmResponse
from .node_context import RunOptions


class _ProofClock:
    def __init__(self, start):
        self.moment = start

    def now(self):
        return self.moment

    def sleep(self, milliseconds):
        self.moment = self.moment + datetime.timedelta(milliseconds=milliseconds)


class _ProofConnector:
    def __init__(self, answers):
        self.answers = list(answers) if answers else [{"returns": {}}]

    def call(self, operation, input_value, idempotency_key=None):
        answer = self.answers.pop(0) if len(self.answers) > 1 else self.answers[0]
        if "fails" in answer:
            failure = answer["fails"]
            raise WorkflowError(failure.get("code", "connector_failed"), "proof", failure.get("message", "connector failed"))
        return answer.get("returns")


class _ProofConnectors:
    def __init__(self, answers_by_name):
        self.answers_by_name = answers_by_name

    def get(self, name):
        return _ProofConnector(self.answers_by_name.get(name, []))


class _ProofLlm:
    def __init__(self, answers):
        self.answers = list(answers) if answers else [{"returns": {"text": "", "json": None}}]

    def complete(self, request):
        answer = self.answers.pop(0) if len(self.answers) > 1 else self.answers[0]
        returns = answer.get("returns", {})
        if not isinstance(returns, dict):
            returns = {"text": str(returns), "json": None}
        return LlmResponse(returns.get("text", ""), returns.get("json"), "proof-model", "end_turn", 0, 0)


def _parse_now(text):
    if not text:
        return datetime.datetime(2026, 11, 28, 9, 0, 0, tzinfo=datetime.timezone.utc)
    return datetime.datetime.fromisoformat(text.replace("Z", "+00:00"))


def run_proof(project_directory, orchestrator, case_path):
    """Runs the workflow once with the case's fakes and returns (summary line, exit code)."""
    with open(case_path, encoding="utf-8") as handle:
        case = json.load(handle)
    if case.get("schema_version") != 1:
        raise WorkflowError("proof_case_invalid", "proof", "proof case must have schema_version 1")
    clock = _ProofClock(_parse_now(case.get("now")))
    answers = case.get("answers") or {}
    connectors = _ProofConnectors(answers.get("connectors") or {})
    model_answers = []
    for key in sorted((answers.get("models") or {}).keys()):
        model_answers.extend(answers["models"][key])
    from .workflow import check_workflow, load_node_bodies, load_workflow, require_prompt_files
    from .effect_gate import EffectGate
    from .idempotency_store import IdempotencyStore, idempotency_store_path
    from .tracing import run_trace_path
    from .files import new_run_id

    workflow = load_workflow(project_directory)
    check_workflow(workflow, orchestrator.FRAMEWORK)
    require_prompt_files(workflow, project_directory)
    bodies = load_node_bodies(workflow, project_directory)
    environment = case.get("environment") or {}
    state_directory = os.path.join(project_directory, ".forge-proof")
    os.makedirs(state_directory, exist_ok=True)
    run_id = case.get("run_id") or new_run_id(clock.now())
    options = RunOptions(
        run_id=run_id, clock=clock, state_directory=state_directory, project_directory=project_directory,
        version=workflow.version, llm=_ProofLlm(model_answers), connectors=connectors,
        effect_gate=EffectGate(connectors), idempotency_store=IdempotencyStore(idempotency_store_path(state_directory), clock),
        seed_base=run_id, trace_file=run_trace_path(state_directory, run_id), framework=orchestrator.FRAMEWORK,
        bodies=bodies, environment=environment,
    )
    summary = orchestrator.run(workflow, options)
    line = {
        "schema_version": 1, "case_id": case.get("id", ""), "framework": orchestrator.FRAMEWORK,
        "status": summary.get("status"), "nodes_run": summary.get("nodes_run", 0),
        "nodes_skipped": summary.get("nodes_skipped", 0), "framework_steps": 0,
    }
    expect = case.get("expect") or {}
    failed = any(summary.get(field) != value for field, value in expect.items())
    return line, (1 if failed else 0)
