"""One run of the workflow: the run record, a span per node, branch, check and failure routing, and the failure notice.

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

import json
import os
import re
import sys

from .approval_payload import approvers_of, next_writes_of
from .errors import WorkflowError, error_code_of
from .failure_log import append_failure_line, failure_log_path, hide_secrets, secret_values_of
from .failure_route import failure_route_of, route_target_of
from .files import (
    canonical_json,
    format_time,
    parse_time,
    read_json_file,
    sha256_hex,
    write_json_file_atomically,
    write_text_file_atomically,
)
from .input_bindings import resolve_inputs
from .llm_client import CountingLlmClient
from .node_context import create_node_context
from .output_shape import require_output_shape
from .run_node import run_node
from .step_outputs import load_step_outputs, save_step_output
from .tracing import COST_SOURCE_UNKNOWN, OpenSpan, append_span, run_record_path, write_run_record

_NOTIFY_NODE_ID = "on_error"
_NOTIFY_OPERATION = "notify"
_NOTIFY_KEY_PREFIX = "notify_failure"
_FAILURE_LOG_BLOCK = "log.write"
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
        existing_record = read_json_file(self.record_path)
        self.output_hashes = dict((existing_record or {}).get("output_hashes") or {})
        self.saved_outputs = load_step_outputs(options.state_directory, options.run_id, self.output_hashes)
        self.fired_at = parse_time(existing_record["fired_at"]) if existing_record and existing_record.get("fired_at") else None
        self.failures = list((existing_record or {}).get("failures") or [])
        self.failure_nodes = {failure.get("failed_node") for failure in self.failures}
        if self.failures:
            first_failure = self.failures[0]
            self.failure = first_failure.get("message", "")
            self.summary["status"] = "failed"
            self.summary["failed_node"] = first_failure.get("failed_node")
            if first_failure.get("error_code") is not None:
                self.summary["error_code"] = first_failure.get("error_code")

    def start(self):
        """Writes run.json with status running and loads the edges of finished steps."""
        _ensure_state_gitignore(self.options.state_directory)
        moment = self.options.clock.now()
        if self.fired_at is None:
            self.fired_at = moment
        self.record = {
            "schema_version": 1,
            "run_id": self.options.run_id,
            "version": self.workflow.version,
            "spec_hash": self.workflow.spec_hash,
            "mode": getattr(self.options, "mode", "live"),
            "status": "running",
            "started_at": format_time(moment),
            "fired_at": format_time(self.fired_at),
            "output_hashes": self.output_hashes,
        }
        if self.failures:
            self.record["failures"] = self.failures
        write_run_record(self.record_path, self.record)
        for node_id in self.workflow.order:
            saved = self.saved_outputs.get(node_id)
            if saved is None:
                continue
            self.outputs[node_id] = saved["output"]
            if node_id in self.failure_nodes:
                route_target = route_target_of(self.workflow.nodes[node_id])
                if route_target is not None:
                    self.active_edges.add((node_id, route_target))
                continue
            self._activate_outgoing_edges(node_id, saved["output"])

    def step(self, node_id):
        """Runs or skips one node. Returns False when the run stopped (a failure or a pending approval)."""
        if node_id in self.saved_outputs:
            return True
        if self._is_skipped(node_id):
            self._record_skipped_node(node_id)
            self.summary["nodes_skipped"] += 1
            return True
        self.summary["nodes_run"] += 1
        succeeded, result = self._run_one_node(node_id)
        if succeeded:
            saved = save_step_output(self.options.state_directory, self.options.run_id, node_id, result)
            self.output_hashes[node_id] = saved["hash"]
            write_json_file_atomically(self.record_path, dict(self.record, schema_version=1))
            self.outputs[node_id] = saved["output"]
            self._activate_outgoing_edges(node_id, saved["output"])
            return True
        definition = self.workflow.nodes[node_id]
        error_code = error_code_of(result)
        if self.options.report_node_failure is not None:
            self.options.report_node_failure(node_id, result)
        if self.failure is None:
            self.failure = result
            self._mark_stopped(node_id, result)
        if self.summary["status"] == "waiting_approval":
            return False
        route_target = failure_route_of(definition, error_code)
        if route_target is not None:
            error_output = {
                "error_code": error_code or "workflow_failed",
                "message": str(result),
                "failed_node": node_id,
            }
            saved = save_step_output(self.options.state_directory, self.options.run_id, node_id, error_output)
            self.output_hashes[node_id] = saved["hash"]
            self.outputs[node_id] = saved["output"]
            self.failures.append({"failed_node": node_id, "error_code": error_code, "message": str(result)})
            self.failure_nodes.add(node_id)
            self.record["failures"] = self.failures
            write_json_file_atomically(self.record_path, dict(self.record, schema_version=1))
            self.active_edges.add((node_id, route_target))
            return True
        return False

    def finish(self):
        """Writes the final run.json, reports the failed run to the notify target, and returns the summary."""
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

    def _surroundings_for(self, definition):
        if definition["kind"] == "trigger":
            return {
                "trigger": self.workflow.trigger,
                "fired_at": self.fired_at if self.fired_at is not None else self.options.clock.now(),
            }
        if definition["kind"] == "human":
            return {"next_writes": next_writes_of(self.workflow, definition["id"])}
        if definition.get("effects") == "external_write":
            return {"approvers": approvers_of(self.workflow, definition["id"])}
        return {}

    def _run_one_node(self, node_id):
        definition = self.workflow.nodes[node_id]
        span = OpenSpan(self.options.run_id, node_id, self.workflow.version, self._inputs_for_span(definition), self.options.clock)
        node_llm = self.options.llm
        for_node = getattr(node_llm, "for_node", None)
        if for_node is not None:
            node_llm = for_node(node_id)
        counting_client = CountingLlmClient(node_llm)
        try:
            inputs = resolve_inputs(definition, self.outputs)
            context = create_node_context(self.options, node_id, self.outputs, self._surroundings_for(definition))
            context.llm = counting_client
            stub_nodes = getattr(self.options, "stub_nodes", None)
            should_stub = definition.get("kind") not in ("trigger", "human") and (
                getattr(self.options, "sample_stubs", False)
                or (stub_nodes is not None and node_id in stub_nodes)
            )
            if should_stub:
                from .sample_data import stub_output_for
                output = stub_output_for(
                    definition, self.workflow, self.options.clock.now(), getattr(self.options, "stub_outputs", None)
                )
            else:
                output = run_node(definition, context, inputs, self.options.bodies.get(node_id), self.workflow.schemas)
            require_output_shape(definition, context, output, self.workflow.schemas)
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
        route_target = route_target_of(definition)
        if definition["kind"] == "branch" and isinstance(output, dict) and isinstance(output.get("take"), list):
            taken = [successor for successor in successors if successor in output["take"]]
            return _without_failure_route(taken, route_target)
        if definition["kind"] == "check" and isinstance(output, dict) and output.get("passed") is False:
            return [successor for successor in successors if successor == route_target]
        return _without_failure_route(successors, route_target)

    def _mark_stopped(self, node_id, error):
        if isinstance(error, WorkflowError) and error.code == "awaiting_approval":
            self.summary["status"] = "waiting_approval"
            return
        self.summary["status"] = "failed"
        self.summary["failed_node"] = node_id
        code = error_code_of(error)
        if code is not None:
            self.summary["error_code"] = code

    def _failure_logged_by_step(self):
        """True when a log.write step on a failure route already wrote the line of this failed run.

        A failure step is entered only through route(x) edges and other failure steps, so a step the normal path also
        enters ends the route. A failure step counts when a failed step led to it; a check that did not pass is not a
        failure of the run. Only the saved outputs and open edges are read, so a resumed run gives the same answer. One
        pass is enough, because the run order lists a step after the steps it follows.
        """
        failure_steps = set()
        steps_after_failure = set()
        for node_id in self.workflow.order:
            previous_nodes = [edge[0] for edge in self.workflow.edges if edge[1] == node_id]
            is_failure_step = all(
                previous in failure_steps or route_target_of(self.workflow.nodes[previous]) == node_id
                for previous in previous_nodes
            )
            if not previous_nodes or not is_failure_step:
                continue
            failure_steps.add(node_id)
            opened_by = [previous for previous in previous_nodes if (previous, node_id) in self.active_edges]
            is_after_failure = any(
                previous in self.failure_nodes or previous in steps_after_failure for previous in opened_by
            )
            if not is_after_failure or node_id not in self.outputs:
                continue
            steps_after_failure.add(node_id)
            if self.workflow.nodes[node_id].get("block") == _FAILURE_LOG_BLOCK and node_id not in self.failure_nodes:
                return True
        return False

    def _notify_failure(self):
        """Reports a failed run to the built-in log target, unless a step already logged the failure, or to a connector
        through the effect gate, once per run."""
        target = self.workflow.notify_target
        run_id = self.options.run_id
        key = sha256_hex(canonical_json([_NOTIFY_KEY_PREFIX, run_id]))
        if target.strip().startswith("log:"):
            if self._failure_logged_by_step():
                return
            message = str(self.failure)
            safe_message = hide_secrets(
                message, secret_values_of(self.workflow.secrets, self.options.environment, self.options.state_directory)
            )

            def append_line():
                append_failure_line(
                    failure_log_path(self.options.state_directory), self.options.clock.now(), run_id,
                    self.summary.get("failed_node") or "-", self.summary.get("error_code"), safe_message,
                )
                return None

            try:
                self.options.idempotency_store.perform_once(key, "unsafe", run_id, _NOTIFY_NODE_ID, append_line)
            except Exception as error:
                sys.stderr.write(f"could not write the failure log of run {run_id}: {error}\n")
            return
        separator_index = target.find(":")
        connector = target[:separator_index].strip()
        if separator_index < 0 or not _is_notify_connector_name(connector):
            return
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


def _without_failure_route(successors, route_target):
    """Remove the failure route target when another successor is opened; keep it when it is the only successor."""
    if route_target is None:
        return successors
    without_route = [successor for successor in successors if successor != route_target]
    return without_route if without_route else successors


def _ensure_state_gitignore(state_directory):
    """Adds the runs/ and logs/ lines to <state>/.gitignore when they are not there yet."""
    path = os.path.join(state_directory, ".gitignore")
    existing = ""
    if os.path.exists(path):
        with open(path, encoding="utf-8") as handle:
            existing = handle.read()
    lines = [line.strip() for line in existing.split("\n")]
    missing = [line for line in ("runs/", "logs/") if line not in lines]
    if not missing:
        return
    prefix = existing if existing == "" or existing.endswith("\n") else existing + "\n"
    write_text_file_atomically(path, prefix + "\n".join(missing) + "\n")


def model_cost_of(counting_client):
    """The cost fields of a span: unknown, with the models and tokens, because a product has no price list."""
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
