"""S07 step 4: the Python node test helper reads the shared JSON value rules and respects format."""

import importlib.util
import json
import pathlib
import random

import pytest
from conftest import copy_runnable_project, load_orchestrator, node, write_project
from forge_runtime.node_cases import run_shared_cases

ASSETS_DIRECTORY = pathlib.Path(__file__).resolve().parent.parent
HELPER_PATH = ASSETS_DIRECTORY / "project" / "common" / "tests" / "nodes" / "support" / "node_test_kit.py"
SHARED_RULES_PATH = ASSETS_DIRECTORY.parent / "typescript" / "tests" / "nodes" / "support" / "tests" / "nodes" / "support" / "value_rules.json"


def load_helper():
    specification = importlib.util.spec_from_file_location("forge_node_test_kit", HELPER_PATH)
    module = importlib.util.module_from_spec(specification)
    specification.loader.exec_module(module)
    return module


node_test_kit = load_helper()
FORMATS = ["date", "date-time", "uri", "email"]
BAD_VALUES = ["yesterday", "2026-13-45", "not a url", "not-an-email", "xk2q", "2026-01-15\n", "2026-01-15T09:30:00Z\n", "https://example.com/a\n", "person@example.com\n"]


def test_the_shared_json_file_holds_every_format():
    rules = json.loads(SHARED_RULES_PATH.read_text(encoding="utf-8"))

    assert rules["schema_version"] == 1
    for format_name in FORMATS:
        assert rules["formats"][format_name]["pattern"]
        assert rules["formats"][format_name]["samples"]


def test_sample_text_and_sample_from_schema_respect_format():
    rules = node_test_kit.load_value_rules(SHARED_RULES_PATH)

    for format_name in FORMATS:
        schema = {"type": "string", "format": format_name}
        sample = node_test_kit.sample_text(schema, rules)
        assert node_test_kit.validate_against_schema(sample, schema, rules) == []
        assert node_test_kit.sample_from_schema(schema, rules) == sample


def test_random_text_and_random_from_schema_give_valid_values():
    rules = node_test_kit.load_value_rules(SHARED_RULES_PATH)

    for format_name in FORMATS:
        schema = {"type": "string", "format": format_name}
        for seed in range(20):
            value = node_test_kit.random_text(schema, random.Random(seed), rules)
            assert node_test_kit.validate_against_schema(value, schema, rules) == [], f"{format_name} seed {seed}: {value}"
            from_schema = node_test_kit.random_from_schema(schema, random.Random(seed), rules)
            assert node_test_kit.validate_against_schema(from_schema, schema, rules) == []


def test_validate_against_schema_rejects_wrong_formats_and_ignores_unknown_ones():
    rules = node_test_kit.load_value_rules(SHARED_RULES_PATH)

    for format_name in FORMATS:
        schema = {"type": "string", "format": format_name}
        for bad in BAD_VALUES:
            assert node_test_kit.validate_against_schema(bad, schema, rules) != [], f"{format_name} accepted {bad}"
    assert node_test_kit.validate_against_schema("anything", {"type": "string", "format": "hostname"}, rules) == []


def test_objects_and_arrays_are_checked_recursively():
    schema = {
        "type": "object",
        "required": ["published_at", "items"],
        "properties": {
            "published_at": {"type": "string", "format": "date"},
            "items": {"type": "array", "items": {"type": "string", "format": "email"}},
        },
    }

    problems = node_test_kit.validate_against_schema({"published_at": "xk2q", "items": ["ok@example.com", "bad"]}, schema, node_test_kit.load_value_rules(SHARED_RULES_PATH))

    assert len(problems) == 2
    assert any("published_at" in problem for problem in problems)
    assert any("items[1]" in problem for problem in problems)


def failures_of_case(tmp_path, body_source, case):
    """Runs one shared case of a transform step with this body and returns the failure lines."""
    copy_runnable_project(tmp_path, "python")
    nodes = [node("tick", "trigger"), node("draft", "transform", inputs={"tick": {"node": "tick"}})]
    project = write_project(tmp_path, "python", nodes, [["tick", "draft"]], bodies={"draft": body_source})
    cases = project / "tests" / "fixtures" / "draft" / "cases"
    cases.mkdir(parents=True)
    (cases / "one.json").write_text(json.dumps(case), encoding="utf-8")
    _line, failures = run_shared_cases(str(project), load_orchestrator("python"), ["draft"])
    return failures


# Forge's build reads these lines to tell a code failure from a broken test (failure_cause.go), so the texts are fixed.
@pytest.mark.parametrize(
    "body_source, case, expected",
    [
        (
            'def body(inputs, context):\n    return {"count": 3}\n',
            {"inputs": {}, "expected": {"count": 2}},
            'node draft case one: expected {"count":2}, got {"count":3}',
        ),
        (
            'def body(inputs, context):\n    return {"count": inputs["rows"]}\n',
            {"inputs": {}},
            "node draft case one: KeyError: 'rows'",
        ),
        (
            'def body(inputs, context):\n    return {}\n',
            {"inputs": None},
            "node draft case one: inputs must be a JSON object",
        ),
    ],
)
def test_a_failed_shared_case_says_what_went_wrong(tmp_path, body_source, case, expected):
    assert failures_of_case(tmp_path, body_source, case) == [expected]
