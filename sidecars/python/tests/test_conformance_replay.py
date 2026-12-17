"""Replays every S09 conformance transcript against SidecarHost with the SDK stubbed from fake_core (R27)."""

import asyncio
import json
import pathlib
import re

import pytest

from fakes.fake_core_sdk import fake_agent_sdk_from_fake_core
from fakes.host_builder import build_test_host
from forge_sidecar.capabilities import announced_methods

CONFORMANCE_FOLDER = pathlib.Path(__file__).resolve().parent.parent.parent / "protocol" / "conformance"
TRANSCRIPT_FILES = sorted(CONFORMANCE_FOLDER.glob("*.json"))
RFC3339_PATTERN = re.compile(r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$")
PLACEHOLDER_START = "$any_"


def placeholder_matches(placeholder: str, actual: object) -> bool:
    """Reports whether actual is a value of the kind the placeholder names (S09 section 4.5)."""
    if placeholder == "$any_string":
        return isinstance(actual, str)
    if placeholder == "$any_timestamp":
        return isinstance(actual, str) and RFC3339_PATTERN.match(actual) is not None
    if placeholder == "$any_number":
        return isinstance(actual, (int, float)) and not isinstance(actual, bool)
    if placeholder == "$any_array":
        return isinstance(actual, list)
    if placeholder == "$any_object":
        return isinstance(actual, dict)
    raise ValueError("unknown placeholder " + placeholder)


def conformance_mismatches(expected: object, actual: object, path: str, strict_keys: bool) -> list[str]:
    """Lists every way actual differs from the recorded expected value; extra keys count only when strict_keys."""
    if isinstance(expected, str) and expected.startswith(PLACEHOLDER_START):
        if placeholder_matches(expected, actual):
            return []
        return [f"{path}: {actual!r} is not {expected}"]
    if isinstance(expected, dict):
        return dict_mismatches(expected, actual, path, strict_keys)
    if isinstance(expected, list):
        if not isinstance(actual, list) or len(actual) != len(expected):
            return [f"{path}: expected {expected!r}, got {actual!r}"]
        problems = []
        for index, item in enumerate(expected):
            problems += conformance_mismatches(item, actual[index], f"{path}[{index}]", strict_keys)
        return problems
    if type(expected) is bool or type(actual) is bool or expected is None:
        same = type(expected) is type(actual) and expected == actual
    else:
        same = expected == actual
    return [] if same else [f"{path}: expected {expected!r}, got {actual!r}"]


def dict_mismatches(expected: dict, actual: object, path: str, strict_keys: bool) -> list[str]:
    """Compares two objects key by key; the top-level result of a sidecar message allows no extra keys."""
    if not isinstance(actual, dict):
        return [f"{path}: expected an object, got {actual!r}"]
    problems = []
    for key, value in expected.items():
        if key not in actual:
            problems.append(f"{path}.{key}: missing")
            continue
        key_is_strict = strict_keys or (path == "message" and key == "result")
        problems += conformance_mismatches(value, actual[key], f"{path}.{key}", key_is_strict)
    if strict_keys:
        extra_keys = sorted(set(actual) - set(expected))
        if extra_keys:
            problems.append(f"{path}: unexpected keys {extra_keys}")
    return problems


async def replay(steps: list[dict], under_test) -> None:
    """Sends the forge steps and checks each sidecar step against the next frame the host wrote."""
    expected_frame_count = 0
    for step in steps:
        if step["from"] == "forge":
            line = step["raw"].encode("utf-8") if "raw" in step else json.dumps(step["message"]).encode("utf-8")
            await under_test.host.handle_line(line)
            continue
        expected_frame_count += 1
        frames = await under_test.writer.wait_for_frame_count(expected_frame_count)
        actual = frames[expected_frame_count - 1]
        problems = conformance_mismatches(step["message"], actual, "message", False)
        assert problems == [], f"step {expected_frame_count}: {problems}"
    await asyncio.sleep(0.05)
    assert len(under_test.writer.frames) == expected_frame_count, under_test.writer.describe()


# T24
@pytest.mark.parametrize("transcript_file", TRANSCRIPT_FILES, ids=[transcript_file.stem for transcript_file in TRANSCRIPT_FILES])
def test_conformance_transcripts_replay_exactly(transcript_file):
    transcript = json.loads(transcript_file.read_text(encoding="utf-8"))
    announced = announced_methods(True)
    missing = [method for method in transcript["requires_capabilities"] if method not in announced]
    if missing:
        pytest.skip(f"{transcript_file.name} ({transcript['name']}) needs {missing}, which this host does not announce")
    sdk_unavailable = transcript.get("sdk_unavailable")
    if sdk_unavailable is not None:
        under_test = build_test_host(None, sdk_reason=sdk_unavailable, sdk_code=sdk_unavailable, gate_timeout_seconds=2.0, shutdown_wait_seconds=0.5)
    else:
        agent_sdk = fake_agent_sdk_from_fake_core(transcript["fake_core"])
        under_test = build_test_host(agent_sdk, gate_timeout_seconds=2.0, shutdown_wait_seconds=0.5)
    forge_methods = [step["message"].get("method") for step in transcript["steps"] if step["from"] == "forge" and "message" in step]

    async def scenario() -> tuple[bool, int]:
        await replay(transcript["steps"], under_test)
        wants_to_stop = under_test.host.wants_to_stop()
        return wants_to_stop, await under_test.host.handle_end()

    wants_to_stop, exit_code = asyncio.run(scenario())

    assert wants_to_stop is ("sidecar.shutdown" in forge_methods)
    assert exit_code == 0
