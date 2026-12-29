"""Runs one shared proof case (`main.py --proof <case>`) with a fake clock, connectors and model answers.

The case JSON is shared by the Node and Python product runners (slice 18 adds the platform proof sheet).
"""

import datetime
import json
import os
import shutil
import sys
import tempfile
import urllib.parse
import urllib.request

from .approvals import approval_file_path, decide_approval
from .errors import WorkflowError
from .failure_log import hide_secrets, secret_values_of
from .files import new_run_id
from .llm_client import LlmResponse
from .tracing import run_trace_path

_FRAMEWORK_NAMES = {"crewai": "CrewAI", "langgraph": "LangGraph", "agent-sdk": "Agent SDK", "python": "Python", "typescript": "TypeScript", "n8n": "n8n"}


class _ProofClock:
    def __init__(self, start):
        self.moment = start

    def now(self):
        return self.moment

    def sleep(self, milliseconds):
        self.moment = self.moment + datetime.timedelta(milliseconds=milliseconds)


class _ProofConnectorForNode:
    def __init__(self, name, answers_by_name, sample_by_operation, sample_stubs, stand_in=""):
        self.name = name
        self.stand_in = stand_in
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
        if self.stand_in:
            url = f"{self.stand_in}/connector/{urllib.parse.quote(self.name, safe='')}/{urllib.parse.quote(str(operation or ''), safe='')}"
            request = urllib.request.Request(
                url, data=json.dumps({"input": input_value}).encode("utf-8"),
                headers={"content-type": "application/json"}, method="POST",
            )
            with urllib.request.urlopen(request, timeout=10) as response:
                body = json.loads(response.read().decode("utf-8"))
            return body.get("returns", body) if isinstance(body, dict) else body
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
    def __init__(self, answers_by_name, workflow=None, sample_stubs=False, stand_in=""):
        self.answers_by_name = answers_by_name
        self.workflow = workflow
        self.sample_stubs = sample_stubs
        self.stand_in = stand_in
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
        return _ProofConnectorForNode(name, self.answers_by_name, self.sample_by_operation, self.sample_stubs, self.stand_in)


class _ProofLlm:
    def __init__(self, answers, stand_in=""):
        self.answers = list(answers) if answers else [{"returns": {"text": "", "json": None}}]
        self.stand_in = stand_in

    def complete(self, request):
        if self.stand_in:
            payload = {
                "prompt": getattr(request, "prompt", ""),
                "model": getattr(request, "model", None),
                "output_schema": getattr(request, "output_schema", None),
            }
            http_request = urllib.request.Request(
                self.stand_in + "/model", data=json.dumps(payload).encode("utf-8"),
                headers={"content-type": "application/json"}, method="POST",
            )
            with urllib.request.urlopen(http_request, timeout=10) as response:
                returns = json.loads(response.read().decode("utf-8"))
            if not isinstance(returns, dict):
                returns = {"text": str(returns), "json": None}
            return LlmResponse(returns.get("text", ""), returns.get("json"), "proof-model", "end_turn", 0, 0)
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
    def __init__(self, feeds, stand_in=""):
        self.feeds = feeds if isinstance(feeds, dict) else {}
        self.stand_in = stand_in

    def __call__(self, url, options):
        if self.stand_in:
            request_url = f"{self.stand_in}/feed?url={urllib.parse.quote(str(url), safe='')}"
            with urllib.request.urlopen(request_url, timeout=10) as response:
                return json.loads(response.read().decode("utf-8"))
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


def _has_approval_step(workflow):
    for definition in workflow.nodes.values():
        if definition.get("kind") == "human" or definition.get("block") == "approval.ask":
            return True
    return False


def _approval_answer_is_approved(answers):
    approval = answers.get("approval")
    if approval is None:
        return True
    if isinstance(approval, str):
        return approval == "approved"
    if isinstance(approval, dict):
        return all(value == "approved" for value in approval.values())
    return False


def _should_resume_for_langgraph(framework, workflow, answers, run_specs):
    return (
        framework == "langgraph"
        and len(run_specs) == 1
        and _has_approval_step(workflow)
        and _approval_answer_is_approved(answers)
    )


def _read_trace_lines(state_directory, run_id):
    path = run_trace_path(state_directory, run_id)
    if not os.path.isfile(path):
        return []
    with open(path, encoding="utf-8") as handle:
        return [json.loads(line) for line in handle.read().splitlines() if line.strip()]


def _approve_pending_entries(state_directory, run_id, clock):
    path = approval_file_path(state_directory, run_id)
    if not os.path.isfile(path):
        return []
    with open(path, encoding="utf-8") as handle:
        stored = json.load(handle)
    approved = []
    for entry in stored.get("entries", []):
        if entry.get("status") != "pending":
            continue
        decide_approval(path, run_id, entry["node_id"], "approved", "proof", clock)
        approved.append(entry["node_id"])
    return approved


def _unique_span_nodes(spans):
    ran, skipped = [], []
    for span in spans:
        node_id = span.get("node_id")
        if not node_id:
            continue
        if span.get("status") == "skipped":
            if node_id not in skipped:
                skipped.append(node_id)
        elif node_id not in ran:
            ran.append(node_id)
    return ran, skipped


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
    stand_in = str(case.get("stand_in_server") or "").strip().rstrip("/")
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
    last_branches = {}
    last_conditional_routes = {}
    any_resumed = False
    last_rerun_steps = []
    try:
        for spec in _run_specs(case):
            for key in ("graph_nodes", "graph_edges", "branches", "conditional_routes"):
                framework_metrics.pop(key, None)
            moment = _parse_now(spec.get("now") or case.get("now"))
            clock = _ProofClock(moment)
            run_id = spec.get("run_id") or case.get("run_id") or new_run_id(moment)
            connectors = _ProofConnectors(answers.get("connectors") or {}, workflow, case.get("sample_stubs") is True, stand_in)
            proof_environment = dict(environment)
            proof_environment["FORGE_DIR"] = state_directory
            stub_nodes = case.get("stub_nodes")
            secret_values = secret_values_of(workflow.secrets, {**os.environ, **proof_environment}, state_directory)

            def report_node_failure(node_id, error):
                """Prints why a step failed: the proof line names only the step, and forge build shows this text to
                the model that repairs the step."""
                message = hide_secrets(f"{type(error).__name__}: {error}", secret_values)
                sys.stderr.write(f"step {node_id} failed: {message}\n")

            def run_attempt(run_sends, decide):
                def proof_gate_factory(run_workflow, _connectors, clock, directory):
                    inner_gate = SimulatedEffectGate(run_workflow, os.path.join(directory, "ledger.jsonl"), clock)
                    return _ProofEffectGate(inner_gate, run_sends, refusal)

                try:
                    return run_once(
                        project_directory, orchestrator, run_id=run_id, environment=proof_environment, clock=clock,
                        llm_client=_ProofLlm(model_answers, stand_in), connectors_registry=connectors,
                        effect_gate_factory=proof_gate_factory,
                        decide_approval=decide, fetch_text=_ProofFetcher(answers.get("feeds"), stand_in),
                        sample_stubs=case.get("sample_stubs") is True,
                        stub_nodes=stub_nodes if isinstance(stub_nodes, list) else None,
                        stub_outputs=case.get("stub_outputs") if isinstance(case.get("stub_outputs"), dict) else {},
                        framework_metrics=framework_metrics,
                        report_node_failure=report_node_failure,
                    )
                except Exception as error:  # noqa: BLE001 - a failed product run is reported as an outcome
                    sys.stderr.write(f"{hide_secrets(str(error), secret_values)}\n")
                    return {"status": "failed", "nodes_run": 0, "nodes_skipped": 0, "error_code": "uncaught_error", "message": str(error)}

            run_sends = []
            resumed_after_approval = False
            rerun_steps = []
            if _should_resume_for_langgraph(framework, workflow, answers, _run_specs(case)):
                summary = run_attempt(run_sends, None)
                if summary.get("status") == "waiting_approval":
                    _approve_pending_entries(state_directory, run_id, clock)
                    trace_before = _read_trace_lines(state_directory, run_id)
                    second_sends = []
                    summary = run_attempt(second_sends, None)
                    trace_after = _read_trace_lines(state_directory, run_id)
                    new_spans = trace_after[len(trace_before):]
                    finished_before = {span["node_id"] for span in trace_before if span.get("status") == "ok"}
                    rerun_steps = []
                    for span in new_spans:
                        if span.get("status") != "skipped" and span.get("node_id") in finished_before and span["node_id"] not in rerun_steps:
                            rerun_steps.append(span["node_id"])
                    run_sends = run_sends + second_sends
                    resumed_after_approval = True
                    trace_all = trace_after
                    ran_nodes, skipped_nodes = _unique_span_nodes(trace_all)
                    summary = dict(summary, nodes_run=len(ran_nodes), nodes_skipped=len(skipped_nodes))
            else:
                summary = run_attempt(run_sends, _approval_decision(answers))
            sends.extend(run_sends)
            outputs = _read_outputs(state_directory, run_id)
            run_line = {
                "run_id": run_id, "status": summary.get("status"), "nodes_run": summary.get("nodes_run", 0),
                "nodes_skipped": summary.get("nodes_skipped", 0), "outputs": outputs,
                "sends": run_sends,
            }
            if summary.get("failed_node") is not None:
                run_line["failed_node"] = summary.get("failed_node")
            if summary.get("error_code") is not None:
                run_line["error_code"] = summary.get("error_code")
            if framework == "langgraph":
                last_branches = {
                    node_id: list(targets)
                    for node_id, targets in (framework_metrics.get("branches") or {}).items()
                }
                last_conditional_routes = {
                    node_id: list(targets)
                    for node_id, targets in (framework_metrics.get("conditional_routes") or {}).items()
                }
                any_resumed = any_resumed or resumed_after_approval
                last_rerun_steps = rerun_steps
                run_line["branches"] = last_branches
                run_line["conditional_routes"] = last_conditional_routes
                run_line["resumed_after_approval"] = resumed_after_approval
                run_line["rerun_steps"] = rerun_steps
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
    if framework == "langgraph":
        line["graph_nodes"] = [str(node_id) for node_id in framework_metrics.get("graph_nodes", [])]
        line["graph_edges"] = [list(edge) for edge in framework_metrics.get("graph_edges", [])]
        line["branches"] = last_branches
        line["conditional_routes"] = last_conditional_routes
        line["resumed_after_approval"] = any_resumed
        line["rerun_steps"] = last_rerun_steps
    if last.get("failed_node") is not None:
        line["failed_node"] = last.get("failed_node")
    if last.get("error_code") is not None:
        line["error_code"] = last.get("error_code")
    expect = case.get("expect") or {}
    failed = any(line.get(field) != value and last.get(field) != value for field, value in expect.items())
    return line, (1 if failed else 0)
