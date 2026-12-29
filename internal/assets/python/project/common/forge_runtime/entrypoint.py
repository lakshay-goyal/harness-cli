"""What main.py runs: --check, --test, --proof, --eval-node, --simulate and --run-once.

--check    prints {"check":"ok","framework":...,"nodes":N,"spec_hash":...,"framework_available":true|false}, exit 0;
           crewai and langgraph add "framework_version", the installed version ("" when not installed)
--run-once prints the run summary as its last line; exit 0 succeeded, 3 waiting_approval, 1 failed
Any other mode prints the usage to stderr, exit 2. An error before the run starts prints to stderr, exit 1.
"""

import os
import sys

from .clock import SystemClock
from .connectors import ConnectorRegistry
from .effect_gate import EffectGate
from .errors import FrameworkNotInstalledError
from .files import compact_json, format_time, new_run_id, require_run_id
from .idempotency_store import IdempotencyStore, idempotency_store_path
from .llm_client import LazyLlmClient, OpenRouterLlmClient, credentials_directory, read_saved_openrouter_api_key
from .node_context import RunOptions
from .tracing import run_record_path, run_trace_path, write_run_record
from .workflow import check_workflow, load_node_bodies, load_workflow, require_prompt_files

USAGE_TEXT = "usage: python3 main.py --check | --test [--test-node <id>] | --proof <case> | --eval-node <id> --case <file> | --edge-test <case-file> | --simulate --window <n>h|<n>d | --run-once [--run-id <id>]"
DEFAULT_STATE_FOLDER = ".forge"
EXIT_SUCCEEDED = 0
EXIT_FAILED = 1
EXIT_USAGE = 2
EXIT_WAITING_APPROVAL = 3


def main(arguments, project_directory, orchestrator):
    """Runs one mode and returns the exit code. Output lines go to stdout, errors to stderr."""
    mode = arguments[0] if arguments else ""
    try:
        if mode == "--check":
            print(compact_json(check_project(project_directory, orchestrator)), flush=True)
            return EXIT_SUCCEEDED
        if mode == "--test" or mode == "--test-node":
            from .node_cases import run_shared_cases
            node_ids, valid = read_test_node_ids(mode, arguments[1:])
            if not valid:
                sys.stderr.write(USAGE_TEXT + "\n")
                return EXIT_USAGE
            line, failures = run_shared_cases(project_directory, orchestrator, node_ids)
            print(compact_json(line), flush=True)
            if failures:
                for failure in failures:
                    sys.stderr.write(failure + "\n")
                return EXIT_FAILED
            return EXIT_SUCCEEDED
        if mode == "--proof":
            if len(arguments) < 2:
                sys.stderr.write(USAGE_TEXT + "\n")
                return EXIT_USAGE
            from .proof import run_proof
            line, proof_exit = run_proof(project_directory, orchestrator, arguments[1])
            print(compact_json(line), flush=True)
            return proof_exit
        if mode == "--eval-node":
            from .eval_node import run_eval_command
            return run_eval_command(arguments, project_directory, orchestrator)
        if mode == "--edge-test":
            if len(arguments) != 2 or arguments[1].startswith("-"):
                sys.stderr.write(USAGE_TEXT + "\n")
                return EXIT_USAGE
            from .edge_case import run_edge_case
            line, edge_exit = run_edge_case(project_directory, orchestrator, arguments[1])
            print(compact_json(line), flush=True)
            return edge_exit
        if mode == "--simulate":
            from .simulate import run_simulation_command
            return run_simulation_command(arguments[1:], project_directory, orchestrator)
        if mode == "--run-once":
            summary = run_once(project_directory, orchestrator, read_run_id(arguments[1:]), live_files=True)
            print(compact_json(summary), flush=True)
            return exit_code_for_status(summary["status"])
    except Exception as error:
        sys.stderr.write(f"{error}\n")
        return EXIT_FAILED
    sys.stderr.write(USAGE_TEXT + "\n")
    return EXIT_USAGE


def check_project(project_directory, orchestrator):
    """Loads the workflow, the prompt files and every node body, and returns the check line."""
    workflow = load_workflow(project_directory)
    check_workflow(workflow, orchestrator.FRAMEWORK)
    require_prompt_files(workflow, project_directory)
    load_node_bodies(workflow, project_directory)
    check_line = {
        "check": "ok",
        "framework": workflow.framework,
        "nodes": len(workflow.order),
        "spec_hash": workflow.spec_hash,
        "framework_available": bool(orchestrator.framework_available()),
    }
    # Plain python has no framework package, so it has no version to report.
    if hasattr(orchestrator, "framework_version"):
        check_line["framework_version"] = orchestrator.framework_version()
    return check_line


def run_once(project_directory, orchestrator, run_id=None, environment=None, clock=None, connector_factory=None, llm_client=None,
             connectors_registry=None, effect_gate_factory=None, fetch_text=None, resolve_host=None, decide_approval=None,
             sample_stubs=False, stub_nodes=None, stub_outputs=None, framework_metrics=None, live_files=False,
             report_node_failure=None):
    """Runs the workflow once and returns the run summary. Tests and --proof pass a fake clock, connectors and LLM.

    connectors_registry replaces the ConnectorRegistry; effect_gate_factory(workflow, connectors, clock, state_directory)
    replaces the live effect gate and selects simulate mode; the remaining options configure a proof or test run.
    """
    # 1. Read the settings of this run.
    environment = os.environ if environment is None else environment
    clock = clock or SystemClock()
    run_id = run_id or new_run_id(clock.now())
    require_run_id(run_id)
    state_directory = state_directory_of(project_directory, environment)
    # 2. Load and check the workflow.
    workflow = load_workflow(project_directory)
    check_workflow(workflow, orchestrator.FRAMEWORK)
    # 3. A framework that is not installed fails the run before any node runs.
    if not orchestrator.framework_available():
        return _framework_missing_summary(workflow, state_directory, run_id, clock, orchestrator.FRAMEWORK)
    # 4. Build the run's connectors, LLM client, effect gate and idempotency store.
    connectors = connectors_registry or ConnectorRegistry(project_directory, connector_factory)
    if llm_client is None:
        llm_client = LazyLlmClient(lambda: build_llm_client(orchestrator, credentials_directory(state_directory, environment)))
    mode = "live"
    effect_gate = EffectGate(connectors)
    if effect_gate_factory is not None:
        mode = "simulate"
        effect_gate = effect_gate_factory(workflow, connectors, clock, state_directory)
    options = RunOptions(
        run_id=run_id,
        clock=clock,
        state_directory=state_directory,
        project_directory=project_directory,
        version=workflow.version,
        llm=llm_client,
        connectors=connectors,
        effect_gate=effect_gate,
        idempotency_store=IdempotencyStore(idempotency_store_path(state_directory), clock),
        seed_base=run_id,
        trace_file=run_trace_path(state_directory, run_id),
        framework=orchestrator.FRAMEWORK,
        bodies=load_node_bodies(workflow, project_directory),
        environment=environment,
        mode=mode,
        live_files=live_files and mode == "live",
        decide_approval=decide_approval,
        fetch_text=fetch_text,
        resolve_host=resolve_host,
        sample_stubs=sample_stubs,
        stub_nodes=stub_nodes,
        stub_outputs=stub_outputs,
        framework_metrics=framework_metrics,
        report_node_failure=report_node_failure,
    )
    # 5. Let the orchestrator run the nodes, then stop every connector it started.
    try:
        return orchestrator.run(workflow, options)
    except FrameworkNotInstalledError:
        return _framework_missing_summary(workflow, state_directory, run_id, clock, orchestrator.FRAMEWORK)
    finally:
        if connectors_registry is None:
            connectors.close_all()


def read_test_node_ids(mode, mode_arguments):
    """Returns (node_ids, valid) for --test / --test-node; node_ids None means every node."""
    if mode == "--test-node":
        if not mode_arguments or any(argument.startswith("-") for argument in mode_arguments):
            return None, False
        return list(mode_arguments), True
    if not mode_arguments:
        return None, True
    if mode_arguments[0] != "--test-node":
        return None, False
    node_ids = mode_arguments[1:]
    if not node_ids or any(node_id.startswith("-") for node_id in node_ids):
        return None, False
    return list(node_ids), True


def read_run_id(mode_arguments):
    """Returns the value after --run-id, or None."""
    if "--run-id" not in mode_arguments:
        return None
    flag_index = mode_arguments.index("--run-id")
    if flag_index + 1 >= len(mode_arguments):
        return None
    return mode_arguments[flag_index + 1]


def state_directory_of(project_directory, environment):
    """The state folder: FORGE_DIR (absolute, or relative to the project folder), else <project>/.forge."""
    return os.path.abspath(os.path.join(project_directory, environment.get("FORGE_DIR") or DEFAULT_STATE_FOLDER))


def build_llm_client(orchestrator, credentials_folder):
    """The orchestrator's own LLM client (crewai), or the OpenRouter client every other export uses."""
    make_llm_client = getattr(orchestrator, "make_llm_client", None)
    if make_llm_client is not None:
        return make_llm_client(credentials_folder)
    return OpenRouterLlmClient(read_saved_openrouter_api_key(credentials_folder))


def exit_code_for_status(status):
    if status == "succeeded":
        return EXIT_SUCCEEDED
    if status == "waiting_approval":
        return EXIT_WAITING_APPROVAL
    return EXIT_FAILED


def _framework_missing_summary(workflow, state_directory, run_id, clock, framework):
    error = FrameworkNotInstalledError(framework)
    sys.stderr.write(f"{error}\n")
    now = format_time(clock.now())
    write_run_record(
        run_record_path(state_directory, run_id),
        {
            "schema_version": 1,
            "run_id": run_id,
            "version": workflow.version,
            "spec_hash": workflow.spec_hash,
            "mode": "live",
            "status": "failed",
            "started_at": now,
            "finished_at": now,
        },
    )
    return {"run_id": run_id, "status": "failed", "nodes_run": 0, "nodes_skipped": 0, "error_code": error.code}
