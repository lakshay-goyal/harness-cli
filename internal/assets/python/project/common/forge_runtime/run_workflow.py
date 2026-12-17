"""One run of the workflow: the run record, a span per node, branch and check routing, and the failure notice.

WorkflowRun is the shared engine every orchestrator drives:
    workflow_run = WorkflowRun(workflow, options)
    workflow_run.start()
    for node_id in workflow.order:          # the python and crewai orchestrators loop; langgraph walks a StateGraph
        if not workflow_run.step(node_id):
            break
    summary = workflow_run.finish()
The summary is {"run_id", "status": succeeded|failed|waiting_approval, "nodes_run", "nodes_skipped",
"failed_node"?, "error_code"?}, the RunSummary of the TypeScript runtime.
"""

import re
import sys

from .errors import WorkflowError, error_code_of
from .files import canonical_json, format_time, sha256_hex
from .llm_client import CountingLlmClient
from .node_context import create_node_context
from .run_node import check_route_target, resolve_inputs, run_node
from .tracing import COST_SOURCE_UNKNOWN, OpenSpan, append_span, run_record_path, write_run_record

_NOTIFY_NODE_ID = "on_error"
_NOTIFY_OPERATION = "notify"
_NOTIFY_KEY_PREFIX = "notify_failure"
_MAX_NOTIFY_MESSAGE_LENGTH = 500
_NOTIFY_CONNECTOR_PATTERN = re.compile(r"^[a-z][a-z0-9_-]*$")


class WorkflowRun:
    """Runs the nodes of one workflow run, one step at a time."""

    def __init__(self, workflow, options):
        self.workflow = workflow
        self.options = options
        self.record_path = run_record_path(options.state_directory, options.run_id)
        self.outputs = {}
        self.active_edges = set()
        self.failure = None
        self.summary = {"run_id": options.run_id, "status": "succeeded", "nodes_run": 0, "nodes_skipped": 0}
        self.record = None

    def start(self):
        """Writes run.json with status running."""
        self.record = {
            "schema_version": 1,
            "run_id": self.options.run_id,
            "version": self.workflow.version,
            "spec_hash": self.workflow.spec_hash,
            "mode": "live",
            "status": "running",
            "started_at": format_time(self.options.clock.now()),
        }
        write_run_record(self.record_path, self.record)

    def step(self, node_id):
        """Runs or skips one node. Returns False when the run stopped (a failure or a pending approval)."""
        if self._is_skipped(node_id):
            self._record_skipped_node(node_id)
            self.summary["nodes_skipped"] += 1
            return True
        self.summary["nodes_run"] += 1
        succeeded, result = self._run_one_node(node_id)
        if succeeded:
            self.outputs[node_id] = result
            self._activate_outgoing_edges(node_id, result)
            return True
        self.failure = result
        self._mark_stopped(node_id, result)
        return False

    def finish(self):
        """Writes the final run.json, sends the failure notice when the run failed, and returns the summary."""
        finished_record = dict(self.record, status=self.summary["status"], finished_at=format_time(self.options.clock.now()))
        write_run_record(self.record_path, finished_record)
        if self.summary["status"] == "failed":
            self._notify_failure()
        return self.summary

    def _is_skipped(self, node_id):
        incoming = [edge for edge in self.workflow.edges if edge[1] == node_id]
        if not incoming:
            return False
        return all((edge[0], edge[1]) not in self.active_edges for edge in incoming)

    def _record_skipped_node(self, node_id):
        span = OpenSpan(self.options.run_id, node_id, self.workflow.version, {}, self.options.clock)
        append_span(self.options.trace_file, span.finish("skipped", None))

    def _run_one_node(self, node_id):
        definition = self.workflow.nodes[node_id]
        span = OpenSpan(self.options.run_id, node_id, self.workflow.version, self._inputs_for_span(definition), self.options.clock)
        counting_client = CountingLlmClient(self.options.llm)
        try:
            inputs = resolve_inputs(definition, self.outputs)
            context = create_node_context(self.options, node_id, self.outputs)
            context.llm = counting_client
            output = run_node(definition, context, inputs, self.options.bodies.get(node_id), self.workflow.schemas)
            self._require_direct_successors(definition, output)
        except Exception as error:
            append_span(self.options.trace_file, span.finish("error", None, error_code_of(error), **model_cost_of(counting_client)))
            return False, error
        append_span(self.options.trace_file, span.finish("ok", output, **model_cost_of(counting_client)))
        return True, output

    def _inputs_for_span(self, definition):
        try:
            return resolve_inputs(definition, self.outputs)
        except WorkflowError:
            return {}

    def _successors_of(self, node_id):
        return [edge[1] for edge in self.workflow.edges if edge[0] == node_id]

    def _require_direct_successors(self, definition, output):
        if definition["kind"] != "branch" or not isinstance(output, dict) or not isinstance(output.get("take"), list):
            return
        successors = self._successors_of(definition["id"])
        for taken in output["take"]:
            if taken not in successors:
                raise WorkflowError(
                    "bad_branch_result", definition["id"], f"branch {definition['id']} took {taken}, which is not a direct successor"
                )

    def _activate_outgoing_edges(self, node_id, output):
        for successor in self._opened_successors(self.workflow.nodes[node_id], output):
            self.active_edges.add((node_id, successor))

    def _opened_successors(self, definition, output):
        successors = self._successors_of(definition["id"])
        if definition["kind"] == "branch" and isinstance(output, dict) and isinstance(output.get("take"), list):
            return [successor for successor in successors if successor in output["take"]]
        if definition["kind"] == "check" and isinstance(output, dict) and output.get("passed") is False:
            route_target = check_route_target(definition)
            return [successor for successor in successors if successor == route_target]
        return successors

    def _mark_stopped(self, node_id, error):
        if isinstance(error, WorkflowError) and error.code == "awaiting_approval":
            self.summary["status"] = "waiting_approval"
            return
        self.summary["status"] = "failed"
        self.summary["failed_node"] = node_id
        code = error_code_of(error)
        if code is not None:
            self.summary["error_code"] = code

    def _notify_failure(self):
        """Sends one failure notice to the notify target ("slack:#ops") through the effect gate, at most once per run."""
        target = self.workflow.notify_target
        separator_index = target.find(":")
        connector = target[:separator_index].strip()
        if separator_index < 0 or not _is_notify_connector_name(connector):
            return
        run_id = self.options.run_id
        key = sha256_hex(canonical_json([_NOTIFY_KEY_PREFIX, run_id]))
        request = {
            "run_id": run_id,
            "node_id": _NOTIFY_NODE_ID,
            "connector": connector,
            "operation": _NOTIFY_OPERATION,
            "effects": "external_write",
            "payload": {
                "run_id": run_id,
                "failed_node": self.summary.get("failed_node"),
                "error_code": self.summary.get("error_code"),
                "message": str(self.failure)[:_MAX_NOTIFY_MESSAGE_LENGTH],
                "target": target[separator_index + 1 :].strip(),
            },
            "idempotency_key": key,
        }
        try:
            self.options.idempotency_store.perform_once(
                key, "unsafe", run_id, _NOTIFY_NODE_ID, lambda: self.options.effect_gate.perform(request)["result"]
            )
        except Exception as error:
            sys.stderr.write(f"could not send the failure notice of run {run_id} to {connector}: {error}\n")


def model_cost_of(counting_client):
    """The cost fields of a span: unknown, with the models and tokens, because a product has no price list; Forge
    prices them later. A node that called no model has none."""
    if counting_client.calls == 0:
        return {}
    return {
        "cost_source": COST_SOURCE_UNKNOWN,
        "tokens": counting_client.tokens,
        "model_calls": counting_client.model_calls,
    }


def _is_notify_connector_name(connector):
    return _NOTIFY_CONNECTOR_PATTERN.match(connector) is not None


def run_workflow_once(workflow, options):
    """Runs every node in run order and returns the run summary."""
    workflow_run = WorkflowRun(workflow, options)
    workflow_run.start()
    for node_id in workflow.order:
        if not workflow_run.step(node_id):
            break
    return workflow_run.finish()
