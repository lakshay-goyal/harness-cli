"""Runs one shared proof case (`main.py --proof <case>`) with a fake clock, connectors and model answers.

The case JSON is shared by the Node and Python product runners (slice 18 adds the platform proof sheet).
"""

import datetime
import json
import os
import shutil
import tempfile

from .errors import WorkflowError
from .files import new_run_id
from .llm_client import LlmResponse

_FRAMEWORK_NAMES = {"crewai": "CrewAI", "langgraph": "LangGraph", "agent-sdk": "Agent SDK", "python": "Python", "typescript": "TypeScript", "n8n": "n8n"}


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
        text = returns.get("text", "")
        json_value = returns.get("json")
        if json_value is None and isinstance(returns.get("json"), dict):
            json_value = returns["json"]
        if "json" in returns and returns["json"] is not None:
            json_value = returns["json"]
        return LlmResponse(text, json_value, "proof-model", "end_turn", 0, 0)


class _ProofEffectGate:
    """Captures simulated writes, counts send attempts, and refuses sends when the case asks for it."""

    def __init__(self, inner, sends, refusal):
        self.inner = inner
        self.sends = sends
        self.refusal = refusal

    def perform(self, request):
        if request.get("effects") in ("write", "external_write"):
            payload = request.get("payload") if isinstance(request.get("payload"), dict) else {}
            send = {
                "node_id": request.get("node_id", ""),
                "connector": request.get("connector", ""),
                "operation": request.get("operation", ""),
                "payload": payload,
                "refused": isinstance(self.refusal, dict),
            }
            self.sends.append(send)
            if isinstance(self.refusal, dict):
                raise WorkflowError(
                    self.refusal.get("code", "send_failed"), request.get("node_id", "send"), self.refusal.get("message", "send refused")
                )
        return self.inner.perform(request)


class _ProofFetcher:
    def __init__(self, feeds):
        self.feeds = feeds if isinstance(feeds, dict) else {}

    def __call__(self, url, options):
        response = self.feeds.get(url, self.feeds.get("*"))
        if response is None:
            raise RuntimeError(f"no proof fixture for {url}")
        if isinstance(response, dict) and isinstance(response.get("fails"), dict):
            raise RuntimeError(response["fails"].get("message", "fixture failed"))
        return response or {"status": 200, "headers": {}, "body": ""}


def _parse_now(text):
    if not text:
        return datetime.datetime(2026, 11, 28, 9, 0, 0, tzinfo=datetime.timezone.utc)
    return datetime.datetime.fromisoformat(text.replace("Z", "+00:00"))


def _read_outputs(state_directory, run_id):
    folder = os.path.join(state_directory, "runs", run_id, "outputs")
    outputs = {}
    if not os.path.isdir(folder):
        return outputs
    for name in sorted(os.listdir(folder)):
        if not name.endswith(".json"):
            continue
        try:
            with open(os.path.join(folder, name), encoding="utf-8") as handle:
                outputs[name[:-5]] = json.load(handle)
        except (OSError, ValueError):
            continue
    return outputs


def _count_failure_logs(state_directory):
    path = os.path.join(state_directory, "logs", "failures.log")
    if not os.path.isfile(path):
        return 0
    with open(path, encoding="utf-8") as handle:
        return len([line for line in handle.read().splitlines() if line.strip()])


def _approval_decision(answers):
    approval = answers.get("approval")
    if isinstance(approval, str):
        return lambda _question: approval
    if isinstance(approval, dict):
        return lambda question: approval.get(question.get("node_id") or question.get("nodeId"), "approved")
    return lambda _question: "approved"


def _run_specs(case):
    runs = case.get("runs")
    if isinstance(runs, list) and runs:
        return runs
    return [{"run_id": case.get("run_id"), "now": case.get("now")}]


def run_proof(project_directory, orchestrator, case_path):
    """Runs the workflow once per case run with the case's fakes and returns (summary line, exit code)."""
    with open(case_path, encoding="utf-8") as handle:
        case = json.load(handle)
    if case.get("schema_version") != 1:
        raise WorkflowError("proof_case_invalid", "proof", "proof case must have schema_version 1")
    framework = orchestrator.FRAMEWORK
    if not getattr(orchestrator, "framework_available", lambda: True)():
        display = _FRAMEWORK_NAMES.get(framework, framework)
        reason = f"not done: {display} is not installed"
        line = {
            "schema_version": 1, "case_id": case.get("id", ""), "framework": framework, "framework_steps": 0,
            "agents": [], "tokens": 0,
            "status": "not_done", "error_code": "framework_not_installed", "reason": reason,
            "nodes_run": 0, "nodes_skipped": 0, "sends": [], "failure_logs": 0, "runs": [],
        }
        return line, 0
    answers = case.get("answers") or {}
    from .workflow import check_workflow, load_workflow, require_prompt_files
    from .entrypoint import run_once
    from .fixture_runtime import SimulatedEffectGate

    workflow = load_workflow(project_directory)
    check_workflow(workflow, framework)
    require_prompt_files(workflow, project_directory)
    environment = case.get("environment") or {}
    state_directory = tempfile.mkdtemp(prefix="forge-proof-")
    sends = []
    runs = []
    model_answers = []
    for key in sorted((answers.get("models") or {}).keys()):
        model_answers.extend(answers["models"][key])
    refusal = None
    if isinstance(answers.get("email"), dict):
        refusal = answers["email"]
        if isinstance(refusal.get("fails"), dict):
            refusal = refusal["fails"]
    if not isinstance(refusal, dict) and answers.get("refuse_sends") is True:
        refusal = {"code": "send_failed", "message": "the email was refused"}
    failure_logs = 0
    framework_metrics = {"framework_steps": 0, "agents": [], "tokens": 0}
    try:
        for spec in _run_specs(case):
            moment = _parse_now(spec.get("now") or case.get("now"))
            clock = _ProofClock(moment)
            run_id = spec.get("run_id") or case.get("run_id") or new_run_id(moment)
            run_sends = []
            connectors = _ProofConnectors(answers.get("connectors") or {}, workflow, case.get("sample_stubs") is True)
            proof_environment = dict(environment)
            proof_environment["FORGE_DIR"] = state_directory
            stub_nodes = case.get("stub_nodes")

            def proof_gate_factory(run_workflow, _connectors, clock, directory):
                inner_gate = SimulatedEffectGate(run_workflow, os.path.join(directory, "ledger.jsonl"), clock)
                return _ProofEffectGate(inner_gate, run_sends, refusal)

            try:
                summary = run_once(
                    project_directory, orchestrator, run_id=run_id, environment=proof_environment, clock=clock,
                    llm_client=_ProofLlm(model_answers), connectors_registry=connectors,
                    effect_gate_factory=proof_gate_factory,
                    decide_approval=_approval_decision(answers), fetch_text=_ProofFetcher(answers.get("feeds")),
                    sample_stubs=case.get("sample_stubs") is True,
                    stub_nodes=stub_nodes if isinstance(stub_nodes, list) else None,
                    stub_outputs=case.get("stub_outputs") if isinstance(case.get("stub_outputs"), dict) else {},
                    framework_metrics=framework_metrics,
                )
            except Exception as error:  # noqa: BLE001 - a failed product run is reported as an outcome
                summary = {"status": "failed", "nodes_run": 0, "nodes_skipped": 0, "error_code": "uncaught_error", "message": str(error)}
            sends.extend(run_sends)
            run_line = {
                "run_id": run_id, "status": summary.get("status"), "nodes_run": summary.get("nodes_run", 0),
                "nodes_skipped": summary.get("nodes_skipped", 0), "outputs": _read_outputs(state_directory, run_id),
                "sends": run_sends,
            }
            if summary.get("failed_node") is not None:
                run_line["failed_node"] = summary.get("failed_node")
            if summary.get("error_code") is not None:
                run_line["error_code"] = summary.get("error_code")
            runs.append(run_line)
        failure_logs = _count_failure_logs(state_directory)
    finally:
        shutil.rmtree(state_directory, ignore_errors=True)
    last = runs[-1] if runs else {"status": "failed", "nodes_run": 0, "nodes_skipped": 0}
    status = "succeeded" if runs and all(run.get("status") == "succeeded" for run in runs) else "failed"
    line = {
        "schema_version": 1, "case_id": case.get("id", ""), "framework": framework,
        "framework_steps": framework_metrics.get("framework_steps", 0),
        "agents": framework_metrics.get("agents", []), "tokens": framework_metrics.get("tokens", 0),
        "status": status, "nodes_run": last.get("nodes_run", 0), "nodes_skipped": last.get("nodes_skipped", 0),
        "sends": sends, "failure_logs": failure_logs, "runs": runs,
        "outputs": last.get("outputs", {}),
    }
    if last.get("failed_node") is not None:
        line["failed_node"] = last.get("failed_node")
    if last.get("error_code") is not None:
        line["error_code"] = last.get("error_code")
    expect = case.get("expect") or {}
    failed = any(line.get(field) != value and last.get(field) != value for field, value in expect.items())
    return line, (1 if failed else 0)
