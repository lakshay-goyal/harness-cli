"""The Python simulation driver for `main.py --simulate` (S35): plans fires, runs each once with fixture answers,
and writes summary.json, ledger.jsonl and transcript.jsonl under <project>/.forge/sim/<run-id>/."""

import datetime
import hashlib
import json
import os
import re
import sys

from . import trigger_window
from .errors import ForgeRuntimeError, WorkflowError, ZoneError, error_code_of
from .failure_log import hide_secrets, secret_values_of
from .files import RUN_ID_PATTERN, append_json_line, compact_json, format_time, new_run_id
from .fixture_runtime import (
    CONNECTOR_FIXTURE_FILE,
    LLM_FIXTURE_FILE,
    FixtureConnector,
    SimulatedEffectGate,
    empty_fixture_connector,
    fixture_llm_from_file,
    read_fixture_json,
)
from .idempotency_store import IdempotencyStore
from .node_context import RunOptions
from .run_workflow import run_workflow_once
from .workflow import check_workflow, load_node_bodies, load_workflow, require_prompt_files

TIME_ZONE_UTC = datetime.timezone.utc
WINDOW_PATTERN = re.compile(r"^([1-9][0-9]{0,3})(h|d)$")
SEED_PATTERN = re.compile(r"^[0-9]{1,10}$")
MAX_WINDOW_DAYS = 90
MAX_FIRES = 10000
MAX_FAILURE_TEXT_CHARACTERS = 300
VALUE_FLAGS = ("--window", "--start", "--run-id", "--faults", "--seed", "--project")
COMPLETED_EXIT = 0
ABORTED_EXIT = 1
REFUSED_EXIT = 2
RUNS_FAILED_EXIT = 4


class SimulationError(Exception):
    def __init__(self, code, message, exit_code=REFUSED_EXIT):
        super().__init__(message)
        self.code = code
        self.exit_code = exit_code


class VirtualClock:
    def __init__(self, moment):
        self.moment = moment

    def now(self):
        return self.moment

    def advance_to(self, moment):
        if moment > self.moment:
            self.moment = moment

    def sleep(self, milliseconds):
        self.moment = self.moment + datetime.timedelta(milliseconds=milliseconds)


def run_simulation_command(arguments, product_directory, orchestrator):
    """Reads the --simulate flags, runs the simulation, prints the result line and returns the exit code."""
    try:
        options = read_simulation_options(arguments, product_directory)
        options["product_directory"] = os.path.abspath(product_directory)
        result = run_simulation(options, orchestrator)
        if result["exit_code"] not in (COMPLETED_EXIT, ABORTED_EXIT):
            sys.stderr.write(f"simulation: {result['summary']['error']}\n")
        if result["exit_code"] != ABORTED_EXIT:
            sys.stdout.write(result_line(result["summary"]) + "\n")
        return result["exit_code"]
    except SimulationError as error:
        sys.stderr.write(f"simulation: {error}\n")
        return error.exit_code
    except Exception as error:  # noqa: BLE001 - an unexpected failure is an aborted simulation
        sys.stderr.write(f"simulation: {error}\n")
        return ABORTED_EXIT


def read_simulation_options(arguments, default_project_directory):
    flags = read_flags(arguments)
    if "--window" not in flags:
        raise SimulationError("invalid_window", "--window: required; use a number of hours or days such as 24h or 7d")
    window_text = flags["--window"]
    match = WINDOW_PATTERN.match(window_text)
    if match is None:
        raise SimulationError("invalid_window", f'invalid window "{window_text}": use a number of hours or days such as 24h or 7d')
    window_seconds = int(match.group(1)) * (3600 if match.group(2) == "h" else 86400)
    if window_seconds > MAX_WINDOW_DAYS * 86400:
        raise SimulationError("invalid_window", f'invalid window "{window_text}": the longest window is 90d')
    start_text = flags.get("--start")
    start = parse_start(start_text) if start_text is not None else whole_minute(datetime.datetime.now(TIME_ZONE_UTC))
    run_id = flags.get("--run-id")
    if run_id is None:
        run_id = new_run_id(start)
    elif RUN_ID_PATTERN.match(run_id) is None:
        raise SimulationError("invalid_arguments", f'--run-id: "{run_id}" must look like run-20261130T000000-a1b2c3')
    seed = read_seed(flags.get("--seed"))
    project = os.path.abspath(flags.get("--project") or default_project_directory)
    if not os.path.isdir(project):
        raise SimulationError("invalid_arguments", f'--project: "{flags.get("--project") or project}" is not an existing folder')
    fault_plan = read_fault_plan(flags.get("--faults"))
    if seed is None:
        seed = fault_plan.get("seed", 1)
    return {
        "window_text": window_text, "window_seconds": window_seconds, "start": start, "run_id": run_id,
        "seed": seed, "project_directory": project, "product_directory": default_project_directory, "fault_plan": fault_plan,
    }


def read_flags(arguments):
    flags = {}
    index = 0
    while index < len(arguments):
        flag = arguments[index]
        if flag == "--simulate":
            index += 1
            continue
        if flag not in VALUE_FLAGS:
            what = "unknown flag" if flag.startswith("-") else "unexpected argument"
            raise SimulationError("invalid_arguments", f'{what} "{flag}"')
        if flag in flags:
            raise SimulationError("invalid_arguments", f"{flag}: given more than once")
        value = arguments[index + 1] if index + 1 < len(arguments) else None
        if value is None or value.startswith("--"):
            raise SimulationError("invalid_arguments", f"{flag}: needs a value")
        flags[flag] = value
        index += 2
    return flags


def parse_start(text):
    try:
        moment = datetime.datetime.fromisoformat(text.replace("Z", "+00:00"))
    except ValueError as cause:
        raise SimulationError("invalid_start", f'invalid start "{text}": use a full RFC 3339 date-time such as 2026-11-30T00:00:00Z') from cause
    if moment.tzinfo is None:
        raise SimulationError("invalid_start", f'invalid start "{text}": use a full RFC 3339 date-time such as 2026-11-30T00:00:00Z')
    return moment.astimezone(TIME_ZONE_UTC)


def whole_minute(moment):
    return moment.replace(second=0, microsecond=0)


def read_seed(text):
    if text is None:
        return None
    if SEED_PATTERN.match(text) is None or int(text) > 4294967295:
        raise SimulationError("invalid_arguments", "--seed: must be an integer from 0 to 4294967295")
    return int(text)


def read_fault_plan(path):
    if path is None:
        return {"faults": [], "approvals": {}}
    try:
        with open(path, encoding="utf-8") as handle:
            parsed = json.load(handle)
    except (OSError, ValueError) as cause:
        raise SimulationError("invalid_fault_plan", f"cannot read the fault plan: {cause}") from cause
    if not isinstance(parsed, dict):
        raise SimulationError("invalid_fault_plan", "the fault plan must be a JSON object")
    return parsed


def plan_fire_times(trigger, start, end):
    time_zone = trigger.get("time_zone") or "UTC"
    try:
        zone = trigger_window._zone(time_zone)
    except ZoneError as cause:
        raise SimulationError("invalid_workflow", f"invalid workflow trigger: {cause}") from cause
    trigger_type = trigger.get("type")
    if trigger_type in ("schedule", "poll"):
        schedule_text = (trigger.get("cron") or trigger.get("every") or "").strip()
        schedule = trigger_window._parse_schedule(schedule_text)
        if schedule is None:
            raise SimulationError("invalid_workflow", f"invalid workflow trigger: cannot parse schedule {schedule_text!r}")
        fires = trigger_window._next_fire_times(schedule, zone, start, end)
    elif trigger_type in ("webhook", "manual"):
        raise SimulationError("invalid_workflow", "invalid workflow trigger: events must be a list of RFC 3339 instants")
    else:
        raise SimulationError("invalid_workflow", f"invalid workflow trigger: unknown type {trigger_type!r}")
    if len(fires) > MAX_FIRES:
        raise SimulationError("too_many_fires", f"the window holds {len(fires)} fires; at most {MAX_FIRES} can be simulated")
    return fires


def run_simulation(options, orchestrator):
    project_directory = options["project_directory"]
    product_directory = options["product_directory"]
    workflow = load_workflow(product_directory)
    check_workflow(workflow, orchestrator.FRAMEWORK)
    require_prompt_files(workflow, product_directory)
    bodies = load_node_bodies(workflow, product_directory)
    start = options["start"]
    end = start + datetime.timedelta(seconds=options["window_seconds"])
    fires = plan_fire_times(workflow.trigger, start, end)
    run_id = options["run_id"]
    run_directory = os.path.join(project_directory, ".forge", "sim", run_id)
    if os.path.exists(run_directory):
        raise SimulationError("run_exists", f"run directory .forge/sim/{run_id} already exists")
    os.makedirs(run_directory)
    transcript_path = os.path.join(run_directory, "transcript.jsonl")
    ledger_path = os.path.join(run_directory, "ledger.jsonl")
    idempotency_path = os.path.join(run_directory, "idempotency.jsonl")
    open(ledger_path, "w", encoding="utf-8").close()
    clock = VirtualClock(start)
    transcript = TranscriptWriter(transcript_path, clock)
    transcript.append("simulation_started", {
        "run_id": run_id, "workflow": workflow.spec_id, "workflow_version": workflow.version,
        "window": options["window_text"], "start": format_time(start), "end": format_time(end),
        "seed": options["seed"], "time_zone": workflow.trigger.get("time_zone") or "UTC", "planned_fires": len(fires),
    })
    fixtures_directory = os.path.join(project_directory, "tests", "fixtures")
    connector_client = load_connector(fixtures_directory)
    llm_client = fixture_llm_from_file(os.path.join(fixtures_directory, LLM_FIXTURE_FILE))
    options["run_product_directory"] = product_directory
    options["read_once"] = ReadMemory().read_once
    forge_directory = os.path.abspath(os.path.join(project_directory, os.environ.get("FORGE_DIR") or ".forge"))
    options["secret_values"] = secret_values_of(workflow.secrets, os.environ, forge_directory)
    succeeded, failures, waiting = run_fires(
        workflow, bodies, orchestrator, options, fires, clock, transcript, run_directory, ledger_path,
        idempotency_path, connector_client, llm_client,
    )
    failed = len(failures)
    has_failed = succeeded == 0 or failed > 0
    status = "failed" if has_failed else "completed"
    error_text = failed_runs_text(succeeded, len(fires), failures) if has_failed else ""
    stats = ledger_stats(ledger_path)
    clock.advance_to(end)
    transcript.append("simulation_finished", {"run_id": run_id, "status": status, "fires_succeeded": succeeded, "fires_failed": failed})
    summary = {
        "schema_version": 1, "run_id": run_id, "workflow": workflow.spec_id, "workflow_version": workflow.version,
        "status": status, "window": options["window_text"], "start": format_time(start), "end": format_time(end),
        "time_zone": workflow.trigger.get("time_zone") or "UTC", "seed": options["seed"],
        "fires": {"planned": len(fires), "succeeded": succeeded, "failed": failed, "waiting_approval": waiting},
        "restarts": 0, "faults_injected": {"429": 0, "timeout": 0, "kill": 0}, "ledger": stats,
        "failures": failures, "error": error_text,
    }
    with open(os.path.join(run_directory, "summary.json"), "w", encoding="utf-8") as handle:
        json.dump(summary, handle, indent=2)
        handle.write("\n")
    return {"exit_code": COMPLETED_EXIT if status == "completed" else RUNS_FAILED_EXIT, "summary": summary}


def run_fires(workflow, bodies, orchestrator, options, fires, clock, transcript, run_directory, ledger_path, idempotency_path, connector_client, llm_client):
    succeeded, failures, waiting = 0, [], 0
    for index, scheduled_at in enumerate(fires, start=1):
        fire_run_id = fire_run_id_of(options["run_id"], index, scheduled_at)
        clock.advance_to(scheduled_at)
        transcript.append("fire_started", {
            "fire": index, "fire_run_id": fire_run_id, "attempt": 1,
            "scheduled_at": format_time(scheduled_at), "late_by_ms": 0,
        })
        summary = run_one_fire(workflow, bodies, orchestrator, options, fire_run_id, index, clock, run_directory, ledger_path, idempotency_path, connector_client, llm_client)
        if summary.get("status") == "succeeded":
            succeeded += 1
            transcript.append("fire_finished", {"fire": index, "fire_run_id": fire_run_id, "attempt": 1, "status": "succeeded"})
            continue
        if summary.get("status") == "waiting_approval":
            waiting += 1
        failures.append({
            "fire": index, "fire_run_id": fire_run_id, "scheduled_at": format_time(scheduled_at),
            "reason": "workflow_failed",
            "message": f"{summary.get('failed_node', 'workflow')}: {summary.get('error_code') or summary.get('failure_text') or summary.get('status')}",
            "node_id": summary.get("failed_node"), "error_code": summary.get("error_code"),
            "fault_injected": False,
        })
        transcript.append("fire_finished", {
            "fire": index, "fire_run_id": fire_run_id, "attempt": 1, "status": "failed",
            "reason": "workflow_failed", "message": failures[-1]["message"],
        })
    return succeeded, failures, waiting


def run_one_fire(workflow, bodies, orchestrator, options, fire_run_id, fire_index, clock, run_directory, ledger_path, idempotency_path, connector_client, llm_client):
    connectors = SimulationConnectors(connector_client)
    failure_texts = []

    def report_node_failure(_node_id, error):
        failure_texts.append(hide_secrets(f"{type(error).__name__}: {error}", options["secret_values"]))

    run_options = RunOptions(
        run_id=fire_run_id, clock=clock, state_directory=run_directory, project_directory=options["run_product_directory"],
        version=workflow.version, llm=llm_client, connectors=connectors,
        effect_gate=SimulatedEffectGate(workflow, ledger_path, clock),
        idempotency_store=IdempotencyStore(idempotency_path, clock), seed_base=str(options["seed"]),
        trace_file=os.path.join(run_directory, "trace.jsonl"), framework=orchestrator.FRAMEWORK, bodies=bodies,
        environment=os.environ, mode="simulate", decide_approval=lambda _question: "approved",
        read_once=options["read_once"],
        report_node_failure=report_node_failure,
    )
    try:
        summary = orchestrator.run(workflow, run_options)
        if failure_texts:
            # An error without a code, such as a mistake in a step body, is only explained by its text.
            summary["failure_text"] = failure_texts[0][:MAX_FAILURE_TEXT_CHARACTERS]
        return summary
    except ForgeRuntimeError as error:
        return {"status": "failed", "failed_node": getattr(error, "node_id", None), "error_code": error_code_of(error), "error": str(error)}
    except Exception as error:  # noqa: BLE001 - a fire failure is recorded in the summary
        return {"status": "failed", "error_code": "uncaught_error", "error": str(error)}


class ReadMemory:
    """The answers of one simulation: every virtual run shares them, so a website is called once per address, not once
    per run. A failed read is remembered too, so a site that is down is not called again. These
    reads are the only network use of a simulation."""

    def __init__(self):
        self.answers = {}
        self.failures = {}

    def read_once(self, key, read):
        if key in self.failures:
            raise self.failures[key]
        if key not in self.answers:
            try:
                self.answers[key] = read()
            except WorkflowError as failure:
                self.failures[key] = failure
                raise
        return self.answers[key]


class SimulationConnectors:
    def __init__(self, client):
        self.client = client

    def get(self, name):
        return self.client


def load_connector(fixtures_directory):
    path = os.path.join(fixtures_directory, CONNECTOR_FIXTURE_FILE)
    if not os.path.isfile(path):
        return empty_fixture_connector()
    return FixtureConnector(read_fixture_json(path, {}))


class TranscriptWriter:
    def __init__(self, path, clock):
        self.path = path
        self.clock = clock
        self.sequence = 0

    def append(self, event_type, data):
        self.sequence += 1
        append_json_line(self.path, {
            "schema_version": 1, "seq": self.sequence, "at": format_time(self.clock.now()),
            "type": event_type, "data": data,
        })


def fire_run_id_of(simulation_run_id, fire, scheduled_at):
    digest = hashlib.sha256(f"{simulation_run_id}:{fire}".encode("utf-8")).hexdigest()[:6]
    compact = scheduled_at.astimezone(TIME_ZONE_UTC).strftime("%Y%m%dT%H%M%S")
    return f"run-{compact}-{digest}"


def ledger_stats(path):
    entries = []
    if os.path.isfile(path):
        with open(path, encoding="utf-8") as handle:
            entries = [json.loads(line) for line in handle.read().splitlines() if line]
    without_key = 0
    counts = {}
    for entry in entries:
        key = entry.get("idempotency_key")
        if not isinstance(key, str) or key == "":
            without_key += 1
            continue
        counts[key] = counts.get(key, 0) + 1
    duplicates = sorted(key for key, count in counts.items() if count > 1)
    return {"entries": len(entries), "entries_without_key": without_key, "duplicate_keys": duplicates}


def failed_runs_text(succeeded, planned, failures):
    count_text = f"{succeeded} of {planned} runs worked"
    if not failures:
        return f"{count_text}. No run was planned in this time window, so nothing was tested"
    first = failures[0]
    step = f"step `{first['node_id']}`: " if first.get("node_id") else ""
    code = first.get("error_code") or first.get("reason")
    message = " ".join(str(first.get("message", "")).split())
    return f"{count_text}. First problem: {step}{code}: {message}"


def result_line(summary):
    fires = summary["fires"]
    return (
        f"simulation {summary['run_id']} {summary['status']}: {fires['planned']} fires, {fires['succeeded']} succeeded, "
        f"{fires['failed']} failed, {summary['ledger']['entries']} ledger entries in .forge/sim/{summary['run_id']}"
    )
