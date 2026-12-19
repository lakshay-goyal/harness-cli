"""Runs one shared case for one framework: one child process per run (case_child.py), the "before" operations
between them, and the comparison of what happened with the case's "expect"."""

import concurrent.futures
import hashlib
import json
import os
import pathlib
import subprocess
import sys

from case_format import CASES_DIRECTORY, expect_field_names, operation_names, read_case

CHILD_PATH = pathlib.Path(__file__).resolve().parent / "case_child.py"
KILL_EXIT_CODE = 137
IMPLEMENTED_OPERATIONS = ["approve", "delete_file", "edit_approval_payload", "edit_file", "reject", "remove_approval_hash", "truncate_file", "write_file"]
IMPLEMENTED_EXPECTATIONS = [
    "approval_hash_valid", "approval_payload", "calls", "error_code", "failed_node", "files", "missing_outputs", "output_hashes_match_files",
    "outputs", "outputs_contain", "ran", "skipped", "span_outputs", "span_outputs_contain", "status", "throws",
]


def canonical_json(value):
    """JSON with sorted keys and no spaces, the way the runtime hashes a payload."""
    return json.dumps(value, separators=(",", ":"), ensure_ascii=False, sort_keys=True)


def sha256(content):
    if isinstance(content, str):
        content = content.encode("utf-8")
    return hashlib.sha256(content).hexdigest()


def read_json_lines(path):
    if not path.exists():
        return []
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line]


def fill_run_id(path, run_id):
    return path.replace("{run_id}", run_id)


def change_approval_entry(state, run_id, node_id, change):
    path = state / "approvals" / f"{run_id}.json"
    approval_file = json.loads(path.read_text(encoding="utf-8"))
    entry = [candidate for candidate in approval_file["entries"] if candidate["node_id"] == node_id][0]
    change(entry)
    path.write_text(json.dumps(approval_file, indent=2), encoding="utf-8")


def decide(entry, decision):
    entry["status"] = decision
    entry["decided_at"] = "2026-11-28T09:30:00.000Z"
    entry["decided_by"] = "case"


def edit_payload(entry, operation):
    target = entry["payload"]
    for key in operation["path"][:-1]:
        target = target[key]
    target[operation["path"][-1]] = operation["value"]


def apply_operation(operation, state, run_id):
    """Does one "before" operation on the state folder."""
    name = operation["op"]
    path = state / fill_run_id(operation["path"], run_id) if isinstance(operation.get("path"), str) else None
    if name in ("delete_file", "edit_file", "truncate_file"):
        assert path.exists(), f"before-operation {name}: {operation['path']} does not exist, the earlier run did not write it"
    if name == "approve":
        change_approval_entry(state, run_id, operation["node"], lambda entry: decide(entry, "approved"))
    elif name == "reject":
        change_approval_entry(state, run_id, operation["node"], lambda entry: decide(entry, "rejected"))
    elif name == "delete_file":
        path.unlink()
    elif name == "edit_file":
        text = path.read_text(encoding="utf-8")
        assert operation["find"] in text, f"edit_file: {operation['path']} does not hold {operation['find']}"
        path.write_text(text.replace(operation["find"], operation["replace"], 1), encoding="utf-8")
    elif name == "truncate_file":
        path.write_bytes(path.read_bytes()[: operation["keep_bytes"]])
    elif name == "write_file":
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(operation["text"], encoding="utf-8")
    elif name == "edit_approval_payload":
        change_approval_entry(state, run_id, operation["node"], lambda entry: edit_payload(entry, operation))
    elif name == "remove_approval_hash":
        change_approval_entry(state, run_id, operation["node"], lambda entry: entry.pop("payload_sha256", None))
    else:
        raise AssertionError(f"unknown operation {name}")


def start_child(framework, case_file, run_index, work, environment):
    return subprocess.Popen(
        [sys.executable, str(CHILD_PATH), framework, str(case_file), str(run_index), str(work)],
        env=dict(os.environ, PYTHONDONTWRITEBYTECODE="1", **environment), stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
    )


def observe(process, work, run_index, run_id, spans_before):
    """Waits for a child and collects what it left behind."""
    _, stderr = process.communicate()
    state = work / "state"
    observation = {
        "killed": process.returncode == KILL_EXIT_CODE,
        "spans": read_json_lines(state / "runs" / run_id / "trace.jsonl")[spans_before:],
        "calls": [call for call in read_json_lines(work / "calls.jsonl") if call["run"] == run_index],
        "stderr": stderr,
    }
    if observation["killed"]:
        return observation
    result_path = work / f"result-{run_index}.json"
    assert result_path.exists(), f"the child of run {run_index} wrote no result (exit {process.returncode}): {stderr}"
    observation.update(json.loads(result_path.read_text(encoding="utf-8")))
    return observation


def check_subset(actual, expected, where):
    for key, value in expected.items():
        found = actual.get(key) if isinstance(actual, dict) else None
        assert found == value, f"{where}.{key}: expected {value!r}, got {found!r}"


def check_calls(observed, expected, where):
    assert [call["target"] for call in observed] == [call["target"] for call in expected], \
        f"{where}: the calls: expected {[call['target'] for call in expected]}, got {[call['target'] for call in observed]}"
    for index, call in enumerate(expected):
        if "input" in call:
            assert observed[index]["input"] == call["input"], f"{where}: input of call {index} {call['target']}: expected {call['input']!r}, got {observed[index]['input']!r}"
        for text in call.get("input_contains", []):
            shown = canonical_json(observed[index]["input"])
            assert text in shown, f"{where}: call {index} {call['target']} input must contain {text}, got {shown}"


def check_files(files, state, run_id, where):
    for relative_path, expected in files.items():
        path = state / fill_run_id(relative_path, run_id)
        assert path.exists() == expected.get("exists", True), f"{where}: {relative_path} exists"
        if not path.exists():
            continue
        text = path.read_text(encoding="utf-8")
        if "lines" in expected:
            assert len([line for line in text.split("\n") if line]) == expected["lines"], f"{where}: lines of {relative_path}: {text!r}"
        for part in expected.get("contains", []):
            assert part in text, f"{where}: {relative_path} must contain {part}, got {text}"
        for part in expected.get("not_contains", []):
            assert part not in text, f"{where}: {relative_path} must not contain {part}"


def check_span_outputs(expect, spans, where):
    def output_of(node_id):
        matching = [span for span in spans if span["node_id"] == node_id and span["status"] == "ok"]
        assert matching, f"{where}: step {node_id} has no ok span in this process"
        return matching[-1]["output"]

    for node_id, value in expect.get("span_outputs", {}).items():
        assert output_of(node_id) == value, f"{where}: span output of {node_id}: expected {value!r}, got {output_of(node_id)!r}"
    for node_id, fields in expect.get("span_outputs_contain", {}).items():
        check_subset(output_of(node_id), fields, f"{where}: span output of {node_id}")


def check_outputs(expect, state, run_id, where):
    outputs_directory = state / "runs" / run_id / "outputs"

    def read_output(node_id):
        path = outputs_directory / f"{node_id}.json"
        assert path.exists(), f"{where}: the output file runs/{run_id}/outputs/{node_id}.json was not written"
        return json.loads(path.read_text(encoding="utf-8"))

    for node_id, value in expect.get("outputs", {}).items():
        assert read_output(node_id) == value, f"{where}: output file of {node_id}: expected {value!r}, got {read_output(node_id)!r}"
    for node_id, fields in expect.get("outputs_contain", {}).items():
        check_subset(read_output(node_id), fields, f"{where}: output file of {node_id}")
    for node_id in expect.get("missing_outputs", []):
        assert not (outputs_directory / f"{node_id}.json").exists(), f"{where}: {node_id} must have no output file"
    if expect.get("output_hashes_match_files") is True:
        hashes = json.loads((state / "runs" / run_id / "run.json").read_text(encoding="utf-8")).get("output_hashes")
        assert outputs_directory.exists(), f"{where}: the folder runs/{run_id}/outputs was not written"
        files = sorted(outputs_directory.glob("*.json"))
        assert files, f"{where}: there are no output files"
        for file in files:
            assert (hashes or {}).get(file.stem) == sha256(file.read_bytes()), f"{where}: hash of {file.name} in run.json"


def check_approvals(expect, state, run_id, where):
    approval_file = json.loads((state / "approvals" / f"{run_id}.json").read_text(encoding="utf-8"))
    entries = {entry["node_id"]: entry for entry in approval_file["entries"]}
    for node_id, payload in expect.get("approval_payload", {}).items():
        assert entries[node_id]["payload"] == payload, f"{where}: approval payload of {node_id}: expected {payload!r}, got {entries[node_id]['payload']!r}"
    for node_id in expect.get("approval_hash_valid", []):
        entry = entries[node_id]
        assert entry.get("payload_sha256") == sha256(canonical_json(entry["payload"])), f"{where}: payload_sha256 of {node_id}"


def check_expectations(expect, observation, state, run_id, where):
    """Compares one run with its "expect"."""
    summary = observation.get("summary") or {}
    thrown = observation.get("thrown")
    hint = f" (stderr: {observation['stderr'][:300]})" if observation["stderr"] else ""
    status = "killed" if observation["killed"] else ("refused" if thrown is not None else summary["status"])
    if "status" in expect:
        assert status == expect["status"], f"{where}: status: expected {expect['status']}, got {status} {thrown or summary}{hint}"
    for field in ("failed_node", "error_code"):
        if field in expect:
            assert summary.get(field) == expect[field], f"{where}: {field}: expected {expect[field]}, got {summary.get(field)}{hint}"
    if "throws" in expect:
        assert thrown is not None, f"{where}: the run must be refused with {expect['throws']['code']}, got {summary}"
        assert thrown["code"] == expect["throws"]["code"], f"{where}: code of the refusal: expected {expect['throws']['code']}, got {thrown['code']}"
        for text in expect["throws"].get("message_contains", []):
            assert text in thrown["message"], f"{where}: the refusal must name {text}, got {thrown['message']}"
    spans = observation["spans"]
    if "ran" in expect:
        ran = [span["node_id"] for span in spans if span["status"] != "skipped"]
        assert ran == expect["ran"], f"{where}: steps that ran: expected {expect['ran']}, got {ran}"
    if "skipped" in expect:
        skipped = [span["node_id"] for span in spans if span["status"] == "skipped"]
        assert skipped == expect["skipped"], f"{where}: steps skipped: expected {expect['skipped']}, got {skipped}"
    check_span_outputs(expect, spans, where)
    if "calls" in expect:
        check_calls(observation["calls"], expect["calls"], where)
    check_files(expect.get("files", {}), state, run_id, where)
    check_outputs(expect, state, run_id, where)
    if "approval_payload" in expect or "approval_hash_valid" in expect:
        check_approvals(expect, state, run_id, where)


def assert_runner_knows_the_whole_format():
    """Fails when format.json lists a field this runner does not implement."""
    assert sorted(IMPLEMENTED_OPERATIONS) == operation_names(), "operations of format.json and of case_runner.py"
    assert sorted(IMPLEMENTED_EXPECTATIONS) == expect_field_names(), "expect fields of format.json and of case_runner.py"


def run_case(framework, case_file, work):
    """Runs every run of one case for one framework and raises AssertionError on the first difference."""
    data = read_case(case_file)
    work.mkdir(parents=True, exist_ok=True)
    state = work / "state"
    where = lambda run: f"{framework}: {data['id']} / {run['name']}"  # noqa: E731
    if data.get("parallel_runs") is True:
        processes = [start_child(framework, case_file, index, work, run.get("environment", {})) for index, run in enumerate(data["runs"])]
        observations = [observe(process, work, index, data["runs"][index]["run_id"], 0) for index, process in enumerate(processes)]
        for index, run in enumerate(data["runs"]):
            check_expectations(run["expect"], observations[index], state, run["run_id"], where(run))
        return
    for index, run in enumerate(data["runs"]):
        for operation in run.get("before", []):
            apply_operation(operation, state, run["run_id"])
        spans_before = len(read_json_lines(state / "runs" / run["run_id"] / "trace.jsonl"))
        process = start_child(framework, case_file, index, work, run.get("environment", {}))
        check_expectations(run["expect"], observe(process, work, index, run["run_id"], spans_before), state, run["run_id"], where(run))


def case_files():
    return sorted(path for path in CASES_DIRECTORY.glob("*.json") if path.name not in ("index.json", "format.json"))


def run_all(frameworks, root, workers=8):
    """Runs every case for every framework in parallel and returns {(framework, case id): error text or None}."""

    def run_one(framework, case_file):
        try:
            run_case(framework, case_file, root / framework / case_file.stem)
            return None
        except AssertionError as error:
            return str(error)
        except Exception as error:  # a broken runner or case must show as a failed test, not hide
            return f"{type(error).__name__}: {error}"

    results = {}
    with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
        futures = {(framework, path.stem): pool.submit(run_one, framework, path) for framework in frameworks for path in case_files()}
        for key, future in futures.items():
            results[key] = future.result()
    return results
