"""Runs every shared runtime case (internal/assets/conformance/runtime_cases) through the real Python runtime, for
python, crewai and langgraph (spec S06 part 1, slice 14a, rows T1 and T9). The TypeScript runtime runs the same files
in internal/assets/typescript/tests/runtime_cases/. crewai and langgraph run with the small fakes of their packages
that test_frameworks.py also uses, so no framework needs to be installed."""

import copy
import json

import pytest

from case_format import CASES_DIRECTORY, check_case, read_case, read_index
from case_runner import assert_runner_knows_the_whole_format, case_files, run_all

FRAMEWORKS = ["python", "crewai", "langgraph"]


@pytest.fixture(scope="module")
def results(tmp_path_factory):
    return run_all(FRAMEWORKS, tmp_path_factory.mktemp("runtime-cases"))


def test_the_index_lists_exactly_the_case_files_of_the_folder_and_counts_them():
    index = read_index()

    assert sorted(path.name for path in case_files()) == sorted(index["cases"])
    assert index["count"] == len(index["cases"])
    assert index["count"] >= 40


def test_the_runner_implements_exactly_the_fields_of_format_json():
    assert_runner_knows_the_whole_format()


@pytest.mark.parametrize(
    "label, mutate",
    [
        ("top level", lambda data: data.update(surprise=1)),
        ("workflow", lambda data: data["workflow"].update(surprise=1)),
        ("node", lambda data: data["workflow"]["nodes"][1].update(surprise=1)),
        ("binding", lambda data: data["workflow"]["nodes"][2]["inputs"]["seen"].update(surprise=1)),
        ("answer", lambda data: data["answers"]["steps"]["after"][0].update(surprise=1)),
        ("run", lambda data: data["runs"][0].update(surprise=1)),
        ("expect", lambda data: data["runs"][0]["expect"].update(surprise=1)),
        ("call", lambda data: data["runs"][0]["expect"]["calls"][0].update(surprise=1)),
    ],
)
def test_a_case_with_a_field_the_format_does_not_list_is_refused(label, mutate):
    good = json.loads((CASES_DIRECTORY / "route-success-never-runs-the-failure-step.json").read_text(encoding="utf-8"))
    changed = copy.deepcopy(good)

    mutate(changed)

    with pytest.raises(ValueError, match="format.json does not list"):
        check_case(changed, label)


@pytest.mark.parametrize("framework", FRAMEWORKS)
@pytest.mark.parametrize("case_file", case_files(), ids=lambda path: path.stem)
def test_shared_case(results, framework, case_file):
    assert read_case(case_file)["id"] == case_file.stem

    failure = results[(framework, case_file.stem)]

    if failure is not None:
        pytest.fail(failure, pytrace=False)
