"""Reads the shared runtime cases (internal/assets/conformance/runtime_cases) and refuses any field that format.json
does not list. The TypeScript runner does the same, so a case that only one side can read fails."""

import json
import pathlib

CASES_DIRECTORY = pathlib.Path(__file__).resolve().parents[2] / "conformance" / "runtime_cases"
FORMAT = json.loads((CASES_DIRECTORY / "format.json").read_text(encoding="utf-8"))


def known_fields(object_name):
    return FORMAT["objects"][object_name]


def operation_names():
    return sorted(FORMAT["ops"])


def expect_field_names():
    return sorted(known_fields("expect"))


def require_known_fields(value, allowed, where):
    """Raises ValueError unless value is an object that holds only the allowed fields."""
    if not isinstance(value, dict):
        raise ValueError(f"{where} must be an object")
    for field in value:
        if field not in allowed:
            raise ValueError(f'{where} has the field "{field}", which format.json does not list')


def _check_node(node, where):
    require_known_fields(node, known_fields("node"), where)
    inputs = node.get("inputs", {})
    require_known_fields(inputs, list(inputs), f"{where}.inputs")
    for input_name, binding in inputs.items():
        require_known_fields(binding, known_fields("binding"), f"{where}.inputs.{input_name}")
    for index, part in enumerate(node.get("idempotency_key", [])):
        require_known_fields(part, known_fields("key_part"), f"{where}.idempotency_key[{index}]")
    if "human" in node:
        require_known_fields(node["human"], known_fields("human"), f"{where}.human")


def _check_answers(answers, where):
    require_known_fields(answers, known_fields("answers"), where)
    for group, by_target in answers.items():
        for target, answer_list in by_target.items():
            for index, answer in enumerate(answer_list):
                label = f"{where}.{group}.{target}[{index}]"
                require_known_fields(answer, known_fields("answer"), label)
                if "fails" in answer:
                    require_known_fields(answer["fails"], known_fields("fails"), label + ".fails")


def _check_operation(operation, where):
    names = list(FORMAT["ops"])
    if operation.get("op") not in names:
        raise ValueError(f'{where} has the operation "{operation.get("op")}", which format.json does not list')
    require_known_fields(operation, ["op"] + FORMAT["ops"][operation["op"]], where)


def _check_expect(expect, where):
    require_known_fields(expect, known_fields("expect"), where)
    if "throws" in expect:
        require_known_fields(expect["throws"], known_fields("throws"), where + ".throws")
    for index, call in enumerate(expect.get("calls", [])):
        require_known_fields(call, known_fields("call"), f"{where}.calls[{index}]")
    for path, file_expectation in expect.get("files", {}).items():
        require_known_fields(file_expectation, known_fields("file"), f"{where}.files.{path}")


def check_case(data, where):
    """Raises ValueError on the first field that format.json does not list."""
    require_known_fields(data, known_fields("case"), where)
    require_known_fields(data["workflow"], known_fields("workflow"), where + ".workflow")
    if "trigger" in data["workflow"]:
        require_known_fields(data["workflow"]["trigger"], known_fields("trigger"), where + ".workflow.trigger")
    for index, node in enumerate(data["workflow"]["nodes"]):
        _check_node(node, f"{where}.workflow.nodes[{index}]")
    _check_answers(data.get("answers", {}), where + ".answers")
    for index, run in enumerate(data["runs"]):
        require_known_fields(run, known_fields("run"), f"{where}.runs[{index}]")
        for operation_index, operation in enumerate(run.get("before", [])):
            _check_operation(operation, f"{where}.runs[{index}].before[{operation_index}]")
        _check_expect(run["expect"], f"{where}.runs[{index}].expect")


def read_case(path):
    """Reads one case file, checks every field and returns it."""
    data = json.loads(pathlib.Path(path).read_text(encoding="utf-8"))
    check_case(data, str(path))
    return data


def read_index():
    return json.loads((CASES_DIRECTORY / "index.json").read_text(encoding="utf-8"))
