"""The agent capabilities: agent.run, agent.fork and agent.abort (R10, R11, R20, R21).

Each handler gets the host's services and the request params, returns the result dict, or raises RequestFailed
to answer with an error.
"""

import asyncio

from forge_sidecar.agent_runner import run_agent, upstream_error_message
from forge_sidecar.host_services import (
    ABORT_REASON_ABORTED,
    GATE_DENY_RUN_ABORTED,
    HostServices,
    RunHandle,
    request_run_abort,
)
from forge_sidecar.json_rpc import ERROR_CODE_UPSTREAM_SDK, RequestFailed, RpcError
from forge_sidecar.request_validation import (
    invalid_params,
    validate_abort_params,
    validate_agent_run_params,
    validate_fork_params,
)


async def handle_agent_run(services: HostServices, params: dict) -> dict:
    """Runs one agent session for Forge and answers with its result, or with the run's error."""
    # 1. Check the params and that no run with this id is still going.
    validation_error = validate_agent_run_params(params)
    if validation_error is not None:
        raise RequestFailed(validation_error)
    run_id = params["run_id"]
    if run_id in services.running_runs:
        raise RequestFailed(invalid_params("run_id", "is already running"))
    # 2. Register the run, so agent.abort and shutdown can stop it.
    handle = RunHandle(task=asyncio.current_task())
    services.running_runs[run_id] = handle
    # 3. Run it; the run id is free again as soon as the run ends.
    try:
        outcome = await run_agent(params, services, handle)
    finally:
        services.running_runs.pop(run_id, None)
        if services.reject_run_requests is not None:
            services.reject_run_requests(run_id)
    # 4. Answer with the result, or with the error that carries it.
    if outcome.error is not None:
        raise RequestFailed(outcome.error)
    return outcome.result


async def handle_agent_fork(services: HostServices, params: dict) -> dict:
    """Forks a saved SDK session and answers with the new session id."""
    validation_error = validate_fork_params(params)
    if validation_error is not None:
        raise RequestFailed(validation_error)
    directory = params.get("working_directory") or None
    try:
        new_session_id = services.agent_sdk.fork_session(params["session_id"], directory)
    except Exception as error:
        message = upstream_error_message(type(error).__name__, str(error))
        raise RequestFailed(RpcError(ERROR_CODE_UPSTREAM_SDK, message)) from error
    return {"session_id": new_session_id}


async def handle_agent_abort(services: HostServices, params: dict) -> dict:
    """Stops a running run; answers aborted false for an unknown, finished or already stopping run.

    Forge may have stopped waiting for the run's own answer, so this one already has the usage counted so far.
    """
    validation_error = validate_abort_params(params)
    if validation_error is not None:
        raise RequestFailed(validation_error)
    handle = services.running_runs.get(params["run_id"])
    if handle is None:
        return {"aborted": False}
    aborted = request_run_abort(handle, ABORT_REASON_ABORTED, GATE_DENY_RUN_ABORTED)
    usage = handle.usage_so_far() if aborted and handle.usage_so_far is not None else None
    if usage is None:
        return {"aborted": aborted}
    return {"aborted": aborted, "usage": usage}
