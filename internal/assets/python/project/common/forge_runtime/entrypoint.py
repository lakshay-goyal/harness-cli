"""What main.py runs: --check and --run-once, with the same output lines and exit codes as `node src/main.ts`.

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

USAGE_TEXT = "usage: python3 main.py --check | --run-once [--run-id <id>]"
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
        if mode == "--run-once":
            summary = run_once(project_directory, orchestrator, read_run_id(arguments[1:]))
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


def run_once(project_directory, orchestrator, run_id=None, environment=None, clock=None, connector_factory=None, llm_client=None):
    """Runs the workflow once, live, and returns the run summary. Tests pass a fake clock, connectors and LLM."""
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
    connectors = ConnectorRegistry(project_directory, connector_factory)
    if llm_client is None:
        llm_client = LazyLlmClient(lambda: build_llm_client(orchestrator, credentials_directory(state_directory, environment)))
    options = RunOptions(
        run_id=run_id,
        clock=clock,
        state_directory=state_directory,
        project_directory=project_directory,
        version=workflow.version,
        llm=llm_client,
        connectors=connectors,
        effect_gate=EffectGate(connectors),
        idempotency_store=IdempotencyStore(idempotency_store_path(state_directory), clock),
        seed_base=run_id,
        trace_file=run_trace_path(state_directory, run_id),
        framework=orchestrator.FRAMEWORK,
        bodies=load_node_bodies(workflow, project_directory),
        environment=environment,
    )
    # 5. Let the orchestrator run the nodes, then stop every connector it started.
    try:
        return orchestrator.run(workflow, options)
    except FrameworkNotInstalledError:
        return _framework_missing_summary(workflow, state_directory, run_id, clock, orchestrator.FRAMEWORK)
    finally:
        connectors.close_all()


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
