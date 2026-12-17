"""Runs one shared proof case (`main.py --proof <case>`) with a fake clock, connectors and model answers.

The case JSON is shared by the Node and Python product runners (slice 18 adds the platform proof sheet).
"""

import datetime
import json
import os
import shutil
import tempfile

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


class _ProofConnectorForNode:
    def __init__(self, name, answers_by_name, sample_by_operation, sample_stubs):
        self.name = name
        self.answers = None
        for key in (f"{name}", name):
            if key in answers_by_name and answers_by_name[key]:
                self.answers = list(answers_by_name[key])
                break
        if self.answers is None:
            # Also look for keys whose prefix is "<connector>." or "<name>."
            for key in sorted(answers_by_name):
                if key.endswith("." + name) or key.startswith(name + "."):
                    self.answers = list(answers_by_name[key])
                    break
        self.by_operation = {}
        for key in sorted(answers_by_name):
            if "." in key:
                connector, operation = key.split(".", 1)
                if connector == name:
                    self.by_operation[operation] = list(answers_by_name[key])
        self.sample_by_operation = sample_by_operation
        self.sample_stubs = sample_stubs

    def call(self, operation, input_value, idempotency_key=None):
        answers = self.by_operation.get(operation, self.answers)
        if answers:
            answer = answers.pop(0) if len(answers) > 1 else answers[0]
            if "fails" in answer:
                failure = answer["fails"]
                raise WorkflowError(failure.get("code", "connector_failed"), "proof", failure.get("message", "connector failed"))
            return answer.get("returns")
        if self.sample_stubs and operation in self.sample_by_operation:
            return self.sample_by_operation[operation]
        return {}


class _ProofConnectors:
    def __init__(self, answers_by_name, workflow=None, sample_stubs=False):
        self.answers_by_name = answers_by_name
        self.workflow = workflow
        self.sample_stubs = sample_stubs
        self.sample_by_operation = {}
        if workflow is not None:
            from .sample_data import sample_from_schema
            for definition in workflow.nodes.values():
                operation = definition.get("operation")
                if operation is None:
                    continue
                schema_name = definition.get("output_schema")
                schema = (workflow.schemas or {}).get(schema_name) if schema_name else None
                self.sample_by_operation[operation] = sample_from_schema(schema, None, definition.get("id", ""))

    def get(self, name):
        return _ProofConnectorForNode(name, self.answers_by_name, self.sample_by_operation, self.sample_stubs)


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
    from .workflow import check_workflow, load_node_bodies, load_workflow, require_prompt_files
    from .idempotency_store import IdempotencyStore, idempotency_store_path
    from .tracing import run_trace_path
    from .files import new_run_id
    from .fixture_runtime import SimulatedEffectGate

    workflow = load_workflow(project_directory)
    connectors = _ProofConnectors(answers.get("connectors") or {}, workflow, case.get("sample_stubs") is True)
    model_answers = []
    for key in sorted((answers.get("models") or {}).keys()):
        model_answers.extend(answers["models"][key])
    check_workflow(workflow, orchestrator.FRAMEWORK)
    require_prompt_files(workflow, project_directory)
    bodies = load_node_bodies(workflow, project_directory)
    environment = case.get("environment") or {}
    state_directory = tempfile.mkdtemp(prefix="forge-proof-")
    try:
        run_id = case.get("run_id") or new_run_id(clock.now())
        options = RunOptions(
            run_id=run_id, clock=clock, state_directory=state_directory, project_directory=project_directory,
            version=workflow.version, llm=_ProofLlm(model_answers), connectors=connectors,
            effect_gate=SimulatedEffectGate(workflow, os.path.join(state_directory, "ledger.jsonl"), clock),
            idempotency_store=IdempotencyStore(idempotency_store_path(state_directory), clock),
            seed_base=run_id, trace_file=run_trace_path(state_directory, run_id), framework=orchestrator.FRAMEWORK,
            bodies=bodies, environment=environment, sample_stubs=case.get("sample_stubs") is True,
            mode="simulate", decide_approval=lambda _question: "approved",
        )
        summary = orchestrator.run(workflow, options)
    finally:
        shutil.rmtree(state_directory, ignore_errors=True)
    line = {
        "schema_version": 1, "case_id": case.get("id", ""), "framework": orchestrator.FRAMEWORK,
        "status": summary.get("status"), "nodes_run": summary.get("nodes_run", 0),
        "nodes_skipped": summary.get("nodes_skipped", 0), "framework_steps": 0,
    }
    if summary.get("failed_node") is not None:
        line["failed_node"] = summary.get("failed_node")
    if summary.get("error_code") is not None:
        line["error_code"] = summary.get("error_code")
    expect = case.get("expect") or {}
    failed = any(summary.get(field) != value for field, value in expect.items())
    return line, (1 if failed else 0)
