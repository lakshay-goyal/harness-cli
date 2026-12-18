"""Tests for params validation of hello, agent.run, agent.fork and agent.abort (R07, R10, R20, R21, D04)."""

import pytest

from forge_sidecar.request_validation import (
    validate_abort_params,
    validate_agent_run_params,
    validate_fork_params,
    validate_hello_params,
)

REMOVE = object()

FULL_RUN_PARAMS = {
    "run_id": "run-20261128T090000-a1b2c3",
    "phase": "build",
    "profile_name": "builder",
    "system_prompt": "You build Forge workflows.",
    "prompt": "Write src/nodes/draft_post/body.ts",
    "model": "claude-opus-5-5",
    "allowed_tools": ["Read", "Write"],
    "write_allowlist": ["src/**"],
    "max_turns": 60,
    "token_budget": 300000,
    "working_directory": "/home/a/project",
}

REQUIRED_FIELDS = ("run_id", "phase", "profile_name", "prompt", "model")


def changed_run_params(**changes) -> dict:
    """FULL_RUN_PARAMS with fields replaced, or removed when the value is REMOVE."""
    params = dict(FULL_RUN_PARAMS)
    for name, value in changes.items():
        if value is REMOVE:
            params.pop(name, None)
        else:
            params[name] = value
    return params


def only_required_run_params() -> dict:
    """The five required fields only (the S09 transcript 02 shape)."""
    return {name: FULL_RUN_PARAMS[name] for name in REQUIRED_FIELDS}


# T11
@pytest.mark.parametrize(
    "case_name, params, expected_field, expected_message",
    [
        ("full valid request", changed_run_params(), None, None),
        ("only the five required fields", only_required_run_params(), None, None),
        ("unknown field is ignored", changed_run_params(extra="anything"), None, None),
        ("output_schema_json null", changed_run_params(output_schema_json=None), None, None),
        ("output_schema_json object", changed_run_params(output_schema_json={"type": "object"}), None, None),
        ("resume_session_id empty", changed_run_params(resume_session_id=""), None, None),
        ("resume_session_id valid", changed_run_params(resume_session_id="sess-1.a_b"), None, None),
        ("working_directory empty", changed_run_params(working_directory=""), None, None),
        ("blank run_id", changed_run_params(run_id="  "), "run_id",
         "invalid params: run_id must be a non-blank string of at most 128 characters"),
        ("missing run_id", changed_run_params(run_id=REMOVE), "run_id",
         "invalid params: run_id must be a non-blank string of at most 128 characters"),
        ("empty phase", changed_run_params(phase=""), "phase", "invalid params: phase must be a non-blank string"),
        ("missing profile_name", changed_run_params(profile_name=REMOVE), "profile_name",
         "invalid params: profile_name must be a non-blank string"),
        ("whitespace prompt", changed_run_params(prompt=" \n "), "prompt", "invalid params: prompt must be a non-blank string"),
        ("model not a string", changed_run_params(model=5), "model", "invalid params: model must be a non-blank string"),
        ("system_prompt not a string", changed_run_params(system_prompt=3), "system_prompt",
         "invalid params: system_prompt must be a string"),
        ("Bash is never allowed", changed_run_params(allowed_tools=["Bash"]), "allowed_tools",
         'invalid params: allowed_tools has unsupported tool "Bash"'),
        ("Agent is never allowed", changed_run_params(allowed_tools=["Read", "Agent"]), "allowed_tools",
         'invalid params: allowed_tools has unsupported tool "Agent"'),
        ("duplicate tool", changed_run_params(allowed_tools=["Read", "Read"]), "allowed_tools",
         'invalid params: allowed_tools has duplicate tool "Read"'),
        ("write_allowlist not a list", changed_run_params(write_allowlist="src/**"), "write_allowlist",
         "invalid params: write_allowlist must be an array of strings"),
        ("write_allowlist with a number", changed_run_params(write_allowlist=[1]), "write_allowlist",
         "invalid params: write_allowlist must be an array of strings"),
        ("max_turns true", changed_run_params(max_turns=True), "max_turns",
         "invalid params: max_turns must be an integer greater than 0"),
        ("max_turns zero", changed_run_params(max_turns=0), "max_turns",
         "invalid params: max_turns must be an integer greater than 0"),
        ("token_budget negative", changed_run_params(token_budget=-1), "token_budget",
         "invalid params: token_budget must be an integer greater than 0"),
        ("output_schema_json string", changed_run_params(output_schema_json="x"), "output_schema_json",
         "invalid params: output_schema_json must be a JSON object"),
        ("resume_session_id path", changed_run_params(resume_session_id="../state"), "resume_session_id",
         "invalid params: resume_session_id is not a valid session id"),
        ("working_directory relative", changed_run_params(working_directory="rel"), "working_directory",
         "invalid params: working_directory must be an absolute path"),
        ("first bad field wins", changed_run_params(run_id="", max_turns=0), "run_id",
         "invalid params: run_id must be a non-blank string of at most 128 characters"),
    ],
)
def test_validate_agent_run_params_rejects_each_bad_field(case_name, params, expected_field, expected_message):
    error = validate_agent_run_params(params)

    if expected_field is None:
        assert error is None, case_name
        return
    assert error.code == -32602, case_name
    assert error.message == expected_message, case_name
    assert error.data == {"field": expected_field}, case_name


# T39
@pytest.mark.parametrize(
    "case_name, params, expected_field",
    [
        ("run_id of 128 characters", changed_run_params(run_id="r" * 128), None),
        ("run_id of 129 characters", changed_run_params(run_id="r" * 129), "run_id"),
        ("run_id not a string", changed_run_params(run_id=7), "run_id"),
        ("unicode run_id", changed_run_params(run_id="run-é-1"), None),
        ("resume_session_id of 128 characters", changed_run_params(resume_session_id="s" * 128), None),
        ("resume_session_id of 129 characters", changed_run_params(resume_session_id="s" * 129), "resume_session_id"),
        ("resume_session_id starting with a dot", changed_run_params(resume_session_id=".sess"), "resume_session_id"),
        ("resume_session_id starting with a dash", changed_run_params(resume_session_id="-sess"), "resume_session_id"),
        ("resume_session_id not a string", changed_run_params(resume_session_id=5), "resume_session_id"),
        ("max_turns float", changed_run_params(max_turns=3.0), "max_turns"),
        ("max_turns numeric string", changed_run_params(max_turns="3"), "max_turns"),
        ("max_turns huge", changed_run_params(max_turns=10**12), None),
        ("token_budget true", changed_run_params(token_budget=True), "token_budget"),
        ("allowed_tools not a list", changed_run_params(allowed_tools="Read"), "allowed_tools"),
        ("allowed_tools with a number", changed_run_params(allowed_tools=[1]), "allowed_tools"),
        ("allowed_tools lower case", changed_run_params(allowed_tools=["read"]), "allowed_tools"),
        ("allowed_tools empty name", changed_run_params(allowed_tools=[""]), "allowed_tools"),
        ("allowed_tools every supported tool", changed_run_params(
            allowed_tools=["Read", "Write", "Edit", "NotebookEdit", "Glob", "Grep", "WebSearch", "WebFetch"]), None),
        ("allowed_tools Forge read_page and search_web", changed_run_params(
            allowed_tools=["read_page", "search_web"]), None),
        ("output_schema_json empty object", changed_run_params(output_schema_json={}), None),
        ("output_schema_json array", changed_run_params(output_schema_json=[]), "output_schema_json"),
        ("working_directory with dot dot", changed_run_params(working_directory="/home/a/../b"), None),
        ("working_directory with trailing slash", changed_run_params(working_directory="/home/a/"), None),
        ("working_directory with spaces", changed_run_params(working_directory="/home/a/my project"), None),
        ("working_directory not a string", changed_run_params(working_directory=5), "working_directory"),
        ("system_prompt empty", changed_run_params(system_prompt=""), None),
    ],
)
def test_validate_agent_run_params_checks_boundaries(case_name, params, expected_field):
    error = validate_agent_run_params(params)

    if expected_field is None:
        assert error is None, case_name
        return
    assert error.code == -32602, case_name
    assert error.message.startswith("invalid params: " + expected_field), case_name
    assert error.data == {"field": expected_field}, case_name


# T40
@pytest.mark.parametrize(
    "case_name, validate, params, expected_field, expected_message",
    [
        ("hello valid", validate_hello_params, {"forge_version": "dev", "protocol_version": 1}, None, None),
        ("hello protocol_version bool", validate_hello_params, {"forge_version": "dev", "protocol_version": True},
         "protocol_version", "invalid params: protocol_version must be an integer"),
        ("hello forge_version number", validate_hello_params, {"forge_version": 5, "protocol_version": 1},
         "forge_version", None),
        ("hello forge_version missing", validate_hello_params, {"protocol_version": 1}, "forge_version", None),
        ("abort valid", validate_abort_params, {"run_id": "run-1"}, None, None),
        ("abort missing run_id", validate_abort_params, {}, "run_id", None),
        ("abort blank run_id", validate_abort_params, {"run_id": "  "}, "run_id", None),
        ("abort run_id not a string", validate_abort_params, {"run_id": 5}, "run_id", None),
        ("fork valid", validate_fork_params, {"session_id": "sess-1"}, None, None),
        ("fork valid with directory", validate_fork_params, {"session_id": "sess-1", "working_directory": "/w"}, None, None),
        ("fork blank session_id", validate_fork_params, {"session_id": " "}, "session_id", None),
        ("fork missing session_id", validate_fork_params, {}, "session_id", None),
        ("fork path-like session_id", validate_fork_params, {"session_id": "../x"}, "session_id",
         "invalid params: session_id is not a valid session id"),
        ("fork relative directory", validate_fork_params, {"session_id": "sess-1", "working_directory": "rel"},
         "working_directory", "invalid params: working_directory must be an absolute path"),
    ],
)
def test_validate_hello_abort_and_fork_params(case_name, validate, params, expected_field, expected_message):
    error = validate(params)

    if expected_field is None:
        assert error is None, case_name
        return
    assert error.code == -32602, case_name
    assert expected_field in error.message, case_name
    if expected_message is not None:
        assert error.message == expected_message, case_name


def test_validate_agent_run_params_accepts_thinking_levels_and_refuses_others():
    for level in ("off", "low", "medium", "high"):
        assert validate_agent_run_params(changed_run_params(thinking_level=level)) is None
    error = validate_agent_run_params(changed_run_params(thinking_level="max"))
    assert error is not None and error.code == -32602 and "thinking_level" in error.message


def test_validate_agent_run_params_checks_thinking_token_limit():
    for limit in (1000, 4000, 8000, 16000):
        assert validate_agent_run_params(changed_run_params(thinking_level="high", thinking_token_limit=limit)) is None
    for bad_limit in (0, -1, 1.5, "1000"):
        error = validate_agent_run_params(changed_run_params(thinking_token_limit=bad_limit))
        assert error is not None and error.code == -32602 and "thinking_token_limit" in error.message
