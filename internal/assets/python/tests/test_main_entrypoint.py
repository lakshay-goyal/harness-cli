"""main.py run as a real program: the check line, the usage error and the run summary as the last line."""

import importlib.util
import json
import os
import subprocess
import sys

from conftest import SPEC_HASH, copy_runnable_project, node, write_project

TRANSFORM_BODY = """
def body(inputs, context):
    print("a body may print; the summary still comes last")
    return {"subject": "Referral request", "fired_at": inputs["tick"]["fired_at"]}
"""

FAILING_BODY = """
from forge_runtime import WorkflowError


def body(inputs, context):
    raise WorkflowError("check_failed", context.node_id, "the draft is empty")
"""


def run_main(project_directory, *arguments, state_directory=None):
    environment = dict(os.environ, PYTHONDONTWRITEBYTECODE="1")
    if state_directory is not None:
        environment["FORGE_DIR"] = str(state_directory)
    return subprocess.run(
        [sys.executable, "main.py", *arguments],
        cwd=project_directory,
        env=environment,
        capture_output=True,
        text=True,
        timeout=60,
    )


def write_two_node_project(directory, framework, body_source):
    copy_runnable_project(directory, framework)
    nodes = [node("tick", "trigger"), node("draft", "transform", inputs={"tick": {"node": "tick"}})]
    return write_project(directory, framework, nodes, [["tick", "draft"]], bodies={"draft": body_source})


def test_check_prints_one_ok_line_and_exits_zero(tmp_path):
    project = write_two_node_project(tmp_path, "python", TRANSFORM_BODY)

    result = run_main(project, "--check")

    assert result.returncode == 0, result.stderr
    assert result.stdout.splitlines() == [
        json.dumps(
            {"check": "ok", "framework": "python", "nodes": 2, "spec_hash": SPEC_HASH, "framework_available": True},
            separators=(",", ":"),
        )
    ]


def test_check_reports_whether_crewai_is_installed(tmp_path):
    project = write_two_node_project(tmp_path, "crewai", TRANSFORM_BODY)

    result = run_main(project, "--check")

    assert result.returncode == 0, result.stderr
    check_line = json.loads(result.stdout.splitlines()[-1])
    assert check_line["framework"] == "crewai"
    assert check_line["framework_available"] == (importlib.util.find_spec("crewai") is not None)


def test_check_fails_when_a_node_body_is_missing(tmp_path):
    project = write_two_node_project(tmp_path, "python", TRANSFORM_BODY)
    (project / "nodes" / "draft_body.py").unlink()

    result = run_main(project, "--check")

    assert result.returncode == 1
    assert "nodes/draft_body.py is missing" in result.stderr
    assert result.stdout == ""


def test_check_fails_when_the_workflow_is_for_another_framework(tmp_path):
    project = write_two_node_project(tmp_path, "python", TRANSFORM_BODY)
    workflow = json.loads((project / "forge_workflow.json").read_text())
    workflow["framework"] = "langgraph"
    (project / "forge_workflow.json").write_text(json.dumps(workflow))

    result = run_main(project, "--check")

    assert result.returncode == 1
    assert "is for 'langgraph'" in result.stderr


def test_check_fails_on_a_bad_spec_hash(tmp_path):
    project = write_two_node_project(tmp_path, "python", TRANSFORM_BODY)
    workflow = json.loads((project / "forge_workflow.json").read_text())
    workflow["spec_hash"] = "ABC"
    (project / "forge_workflow.json").write_text(json.dumps(workflow))

    result = run_main(project, "--check")

    assert result.returncode == 1
    assert "spec hash" in result.stderr


def test_an_unknown_mode_prints_the_usage_and_exits_two(tmp_path):
    project = write_two_node_project(tmp_path, "python", TRANSFORM_BODY)

    result = run_main(project, "--unknown-mode")

    assert result.returncode == 2
    assert result.stderr.startswith("usage: python3 main.py")


def test_run_once_prints_the_run_summary_as_the_last_line(tmp_path):
    project = write_two_node_project(tmp_path / "project", "python", TRANSFORM_BODY)
    state_directory = tmp_path / "state"

    result = run_main(project, "--run-once", "--run-id", "run-20261128T090000-3fa9c1", state_directory=state_directory)

    assert result.returncode == 0, result.stderr
    lines = result.stdout.splitlines()
    assert lines[0] == "a body may print; the summary still comes last"
    assert json.loads(lines[-1]) == {
        "run_id": "run-20261128T090000-3fa9c1",
        "status": "succeeded",
        "nodes_run": 2,
        "nodes_skipped": 0,
    }
    assert (state_directory / "runs" / "run-20261128T090000-3fa9c1" / "run.json").is_file()


def test_run_once_exits_one_with_the_failed_node_in_the_summary(tmp_path):
    project = write_two_node_project(tmp_path / "project", "python", FAILING_BODY)

    result = run_main(project, "--run-once", state_directory=tmp_path / "state")

    assert result.returncode == 1
    summary = json.loads(result.stdout.splitlines()[-1])
    assert summary["status"] == "failed"
    assert summary["failed_node"] == "draft"
    assert summary["error_code"] == "check_failed"
    assert summary["run_id"].startswith("run-")


def test_run_once_refuses_a_run_id_of_the_wrong_shape(tmp_path):
    project = write_two_node_project(tmp_path / "project", "python", TRANSFORM_BODY)

    result = run_main(project, "--run-once", "--run-id", "../../escape", state_directory=tmp_path / "state")

    assert result.returncode == 1
    assert "run id does not match" in result.stderr
    assert not (tmp_path / "state").exists()


def test_test_node_without_an_id_exits_two_with_usage(tmp_path):
    project = write_two_node_project(tmp_path, "python", TRANSFORM_BODY)

    result = run_main(project, "--test-node")

    assert result.returncode == 2
    assert result.stderr.startswith("usage: python3 main.py")


def test_test_modes_reject_unknown_flags(tmp_path):
    project = write_two_node_project(tmp_path, "python", TRANSFORM_BODY)

    for arguments in (("--test-node", "--bogus"), ("--test", "--bogus"), ("--test", "--test-node")):
        result = run_main(project, *arguments)

        assert result.returncode == 2, arguments
        assert result.stderr.startswith("usage: python3 main.py"), arguments


def test_test_node_with_an_id_runs_only_that_nodes_cases(tmp_path):
    project = write_two_node_project(tmp_path, "python", 'def body(inputs, context):\n    return {"ok": True}\n')
    fixtures = project / "tests" / "fixtures" / "draft" / "cases"
    fixtures.mkdir(parents=True)
    (fixtures / "good.json").write_text(json.dumps({"inputs": {}, "expected": {"ok": True}}), encoding="utf-8")

    result = run_main(project, "--test-node", "draft")

    assert result.returncode == 0, result.stderr
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line == {"test": "ok", "cases": 1, "mutants": 0}
