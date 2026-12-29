"""Runs one node on one eval case for `main.py --eval-node <id> --case <file>` (S40 §4.4)."""

import json
import os
import re

from .effect_gate import EffectGate
from .errors import (
    ConnectorCallError,
    ConnectorConfigurationError,
    ConnectorError,
    ConnectorTimeoutError,
    FrameworkNotInstalledError,
    LlmConfigurationError,
    LlmRequestError,
    MalformedResponseError,
    WorkflowError,
)
from .fixture_runtime import CONNECTOR_FIXTURE_FILE, FixtureConnector, SimulatedEffectGate, fixture_llm_from_file, read_fixture_json
from .files import compact_json, new_run_id
from .idempotency_store import IdempotencyStore
from .llm_client import LlmRequest, LlmResponse, OpenRouterLlmClient, read_saved_openrouter_api_key
from .node_context import RunOptions, create_node_context
from .offline_guard import run_forge_call
from .run_node import run_node
from .tracing import run_trace_path
from .workflow import BODY_KINDS, body_function_name, check_workflow, load_node_bodies, load_workflow, prompt_file_of

USAGE_TEXT = "usage: python3 main.py --eval-node <node-id> --case <case-file>"
NODE_ID_PATTERN = re.compile(r"^[a-z][a-z0-9_]*$")
EVAL_FIXTURE_ENVIRONMENT_NAME = "FORGE_EVAL_LLM_FIXTURE"
INFRA_ERRORS = (LlmRequestError, LlmConfigurationError, ConnectorTimeoutError, ConnectorError, MalformedResponseError)
FALLBACK_CASE_ID = "case"


def parse_eval_arguments(arguments):
    node_id, case_path = None, None
    if len(arguments) != 4:
        return None
    for index in range(0, len(arguments), 2):
        flag, value = arguments[index], arguments[index + 1]
        if value == "" or value.startswith("--"):
            return None
        if flag == "--eval-node" and node_id is None:
            node_id = value
        elif flag == "--case" and case_path is None:
            case_path = value
        else:
            return None
    if node_id is None or case_path is None or NODE_ID_PATTERN.match(node_id) is None:
        return None
    return node_id, case_path


def run_eval_command(arguments, project_directory, orchestrator):
    """Runs the eval mode: prints one JSON line and returns 0, or usage to stderr and returns 2."""
    parsed = parse_eval_arguments(arguments)
    if parsed is None:
        import sys
        sys.stderr.write(USAGE_TEXT + "\n")
        return 2
    node_id, case_path = parsed
    try:
        line = run_eval_case(project_directory, orchestrator, node_id, case_path)
    except Exception as error:  # noqa: BLE001 - an infrastructure failure is one JSON line
        line = {"schema_version": 1, "node_id": node_id, "case_id": "", "status": "error_infra", "infra_error": describe_error(error)}
    print(compact_json(line), flush=True)
    return 0


def run_eval_case(project_directory, orchestrator, node_id, case_path):
    case_file, problem = read_case_file(case_path)
    if problem is not None:
        return infra_output(node_id, "", problem)
    case_id = case_file.get("case_id", "")
    if case_file.get("node_id") is not None and case_file.get("node_id") != node_id:
        return infra_output(node_id, case_id, f"the case file is for node {case_file['node_id']}, not {node_id}")
    workflow = load_workflow(project_directory)
    check_workflow(workflow, orchestrator.FRAMEWORK)
    if node_id not in workflow.nodes:
        return infra_output(node_id, case_id, f"node {node_id} is not part of this workflow")
    bodies = load_node_bodies(workflow, project_directory)
    definition = workflow.nodes[node_id]
    kind = definition.get("kind")
    body = bodies.get(node_id) if kind in BODY_KINDS or definition.get("block") else None
    options = build_eval_options(project_directory, workflow, node_id, case_id, orchestrator)
    outputs = stand_in_key_outputs(definition, f"eval:{case_id or FALLBACK_CASE_ID}")
    surroundings = {"trigger": workflow.trigger, "fired_at": options.clock.now()} if kind == "trigger" else {}
    context = create_node_context(options, node_id, outputs, surroundings)
    try:
        output = run_node(definition, context, case_file["inputs"], body, workflow.schemas)
        return {"schema_version": 1, "node_id": node_id, "case_id": case_id, "status": "ok", "output": output}
    except Exception as error:  # noqa: BLE001 - classify the node failure
        if is_infra_error(error):
            return infra_output(node_id, case_id, describe_error(error))
        return {"schema_version": 1, "node_id": node_id, "case_id": case_id, "status": "node_error", "error": describe_error(error)}


def read_case_file(case_path):
    try:
        with open(case_path, encoding="utf-8") as handle:
            parsed = json.load(handle)
    except (OSError, ValueError) as error:
        return {}, f"cannot read the case file: {error}"
    if not isinstance(parsed, dict) or not isinstance(parsed.get("inputs"), dict):
        return {}, "the case file must be an object with an inputs object"
    if parsed.get("node_id") is not None and not isinstance(parsed.get("node_id"), str):
        return {}, "node_id and case_id must be strings when present"
    if parsed.get("case_id") is not None and not isinstance(parsed.get("case_id"), str):
        return {}, "node_id and case_id must be strings when present"
    return parsed, None


def stand_in_key_outputs(definition, seed_base):
    outputs = {}
    for part in definition.get("idempotency_key") or []:
        if part.get("run_id"):
            continue
        node = part.get("node")
        field = part.get("field")
        if field is None:
            outputs[node] = seed_base
            continue
        earlier = outputs.get(node)
        fields = dict(earlier) if isinstance(earlier, dict) else {}
        fields[field] = seed_base
        outputs[node] = fields
    return outputs


def build_eval_options(project_directory, workflow, node_id, case_id, orchestrator):
    from .clock import SystemClock
    clock = SystemClock()
    environment = os.environ
    forge_folder = os.path.abspath(os.path.join(project_directory, environment.get("FORGE_DIR") or ".forge"))
    state_directory = os.path.join(forge_folder, "evals", node_id, "run")
    credentials_folder = environment.get("FORGE_CREDENTIALS_DIR") or forge_folder
    run_id = new_run_id(clock.now())
    return RunOptions(
        run_id=run_id, clock=clock, state_directory=state_directory,
        project_directory=project_directory, version=workflow.version,
        llm=eval_llm_client(credentials_folder, orchestrator), connectors=EvalConnectors(project_directory, node_id),
        effect_gate=SimulatedEffectGate(workflow, os.path.join(state_directory, "ledger.jsonl"), clock),
        idempotency_store=IdempotencyStore(os.path.join(state_directory, "idempotency.jsonl"), clock),
        seed_base=f"eval:{case_id or FALLBACK_CASE_ID}", trace_file=run_trace_path(state_directory, run_id),
        framework=orchestrator.FRAMEWORK, bodies={}, environment=dict(environment), mode="simulate",
        decide_approval=lambda _question: "approved",
    )


class LazyEvalLlm:
    """Builds the live client only when the evaluated node first calls the model."""

    def __init__(self, credentials_folder, orchestrator):
        self.credentials_folder = credentials_folder
        self.orchestrator = orchestrator
        self.client = None

    def complete(self, request):
        if self.client is None:
            make_client = getattr(self.orchestrator, "make_llm_client", None)
            if make_client is not None:
                self.client = make_client(self.credentials_folder)
            else:
                self.client = OpenRouterLlmClient(read_saved_openrouter_api_key(self.credentials_folder))
        # An edge test keeps step code offline, but Forge's own model call goes through.
        return run_forge_call(lambda: self.client.complete(request))


def eval_llm_client(credentials_folder, orchestrator):
    fixture_path = os.environ.get(EVAL_FIXTURE_ENVIRONMENT_NAME, "")
    if fixture_path != "":
        return fixture_llm_from_file(fixture_path)
    return LazyEvalLlm(credentials_folder, orchestrator)


class EvalConnectors:
    """Hands out one connector from tests/fixtures/connector_responses.json, or fails closed."""

    def __init__(self, project_directory, node_id):
        self.project_directory = project_directory
        self.node_id = node_id
        self.client = None

    def get(self, name):
        path = os.path.join(self.project_directory, "tests", "fixtures", CONNECTOR_FIXTURE_FILE)
        if not os.path.isfile(path):
            raise WorkflowError("connector_not_configured", self.node_id, f"connector {name} is not available in an eval run")
        if self.client is None:
            self.client = FixtureConnector(read_fixture_json(path, {}))
        return self.client


def is_infra_error(error):
    if isinstance(error, INFRA_ERRORS):
        return True
    if isinstance(error, WorkflowError) and error.code == "connector_not_configured":
        return True
    return False


def infra_output(node_id, case_id, reason):
    return {"schema_version": 1, "node_id": node_id, "case_id": case_id, "status": "error_infra", "infra_error": reason}


def describe_error(error):
    code = getattr(error, "code", None)
    suffix = f" [{code}]" if isinstance(code, str) else ""
    return f"{type(error).__name__}: {error}{suffix}"
