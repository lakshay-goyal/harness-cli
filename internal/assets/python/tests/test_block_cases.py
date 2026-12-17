"""Runs every internal/assets/blocks/<block>/cases.json against the shared Python block runtime."""

import datetime
import json
import pathlib

import pytest

from forge_runtime.blocks import run_block
from forge_runtime.errors import ForgeRuntimeError, WorkflowError

BLOCKS_DIRECTORY = pathlib.Path(__file__).resolve().parent.parent.parent / "blocks"


def _canonical(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


class BlockClock:
    def __init__(self, moment):
        self.moment = moment

    def now(self):
        return self.moment

    def sleep(self, milliseconds):
        self.moment = self.moment + datetime.timedelta(milliseconds=milliseconds)


class BlockLlm:
    def __init__(self, config):
        self.config = config
        self.requests = []

    def complete(self, request):
        self.requests.append(request)
        if isinstance(self.config, dict) and self.config.get("error"):
            raise RuntimeError(self.config["error"])
        text = self.config.get("text", "model answer") if isinstance(self.config, dict) else "model answer"

        class Response:
            pass

        response = Response()
        response.text = text
        return response


class BlockConnector:
    def __init__(self, name, config):
        self.name = name
        self.config = config
        self.calls = []

    def call(self, operation, input, idempotency_key=None):
        self.calls.append({"operation": operation, "input": input})
        if isinstance(self.config, dict) and self.config.get("error"):
            raise RuntimeError(self.config["error"])
        return (self.config or {}).get("result", {"message_id": "m-1"})


class BlockConnectors:
    def __init__(self, config):
        self.config = config

    def get(self, name):
        return BlockConnector(name, self.config)


class BlockContext:
    def _write_email(self, config, payload):
        if isinstance(config, dict) and config.get("error"):
            raise WorkflowError("send_failed", self.node_id, f"gmail send failed: {config['error']}")
        return (config or {}).get("result", {"message_id": "m-1"})

    def _ask_approval(self, decision):
        if decision == "approved":
            return {"approved": True, "decided_by": "person"}
        if decision in ("rejected", "timed_out"):
            raise WorkflowError("approval_rejected", self.node_id, f"node {self.node_id} was not approved ({decision})")
        raise WorkflowError("awaiting_approval", self.node_id, f"node {self.node_id} is waiting for approval")

    def __init__(self, state_directory, case_context, outputs, moment):
        self.state_directory = str(state_directory)
        self.run_id = case_context.get("run_id", "run-20261217T070000-abcdef")
        self.node_id = case_context.get("node_id", "block")
        self.clock = BlockClock(moment)
        self.outputs = outputs
        self.environment = {}
        if "llm" in case_context:
            self.llm = BlockLlm(case_context["llm"])
        if "connector" in case_context:
            connector_config = case_context["connector"]
            self.write_email = lambda payload: self._write_email(connector_config, payload)
        self.ask_approval = lambda settings, inputs: self._ask_approval(case_context.get("approval"))
        decision = case_context.get("approval")
        if isinstance(decision, str) and decision != "pending":
            self.decide_approval = lambda question: decision
        if "fetch" in case_context:
            fetch = case_context["fetch"]
            responses = list(fetch) if isinstance(fetch, list) else None

            def fetch_text(url, options):
                if responses is not None:
                    if not responses:
                        raise RuntimeError("no mocked response left")
                    return responses.pop(0)
                if isinstance(fetch, dict) and fetch.get("hang"):
                    import time
                    time.sleep(30)
                if isinstance(fetch, dict) and fetch.get("error"):
                    raise RuntimeError(fetch["error"])
                return fetch

            self.fetch_text = fetch_text
        if isinstance(case_context.get("resolve"), list):
            addresses = list(case_context["resolve"])
            self.resolve_host = lambda hostname: addresses


def _seed_seen(state_directory, node_id, seen):
    folder = pathlib.Path(state_directory) / "blocks"
    folder.mkdir(parents=True, exist_ok=True)
    (folder / f"{node_id}.seen.json").write_text(json.dumps({"schema_version": 1, "keys": seen}), encoding="utf-8")


def _parse_moment(text):
    return datetime.datetime.fromisoformat(text.replace("Z", "+00:00"))


def _case_entries():
    entries = []
    for folder in sorted(BLOCKS_DIRECTORY.iterdir()):
        if not folder.is_dir():
            continue
        document = json.loads((folder / "cases.json").read_text(encoding="utf-8"))
        for block_case in document.get("cases", []):
            entries.append(pytest.param(folder.name, block_case, id=f"{folder.name}:{block_case['name']}"))
    return entries


@pytest.mark.parametrize("block_name, block_case", _case_entries())
def test_shared_block_case(block_name, block_case, tmp_path):
    if block_case.get("runtime") is False:
        pytest.skip("code.custom executes framework-specific source in its generated file")
    state_directory = tmp_path / "state"
    state_directory.mkdir()
    outputs = {}
    steps = block_case.get("steps") or [block_case]
    for step in steps:
        case_context = dict(block_case.get("context") or {})
        case_context.update(step.get("context") or {})
        node_id = case_context.get("node_id", "block")
        if isinstance(case_context.get("seen"), list):
            _seed_seen(state_directory, node_id, case_context["seen"])
        if isinstance(step.get("context", {}).get("outputs"), dict):
            outputs.update(step["context"]["outputs"])
        moment_text = case_context.get("now", "2026-12-17T07:00:00.000Z")
        context = BlockContext(state_directory, case_context, outputs, _parse_moment(moment_text))
        step_block = step.get("block", block_name)
        settings = step.get("settings", block_case.get("settings", {}))
        inputs = step.get("inputs", block_case.get("inputs", {}))
        expected_error = step.get("expect_error", block_case.get("expect_error"))
        if expected_error is not None:
            with pytest.raises(ForgeRuntimeError) as raised:
                run_block(step_block, settings, inputs, context)
            assert raised.value.code == expected_error, f"expected error {expected_error}, got {raised.value.code}: {raised.value}"
            continue
        actual = run_block(step_block, settings, inputs, context)
        expected = step.get("expect", block_case.get("expect"))
        assert _canonical(actual) == _canonical(expected), f"expected {_canonical(expected)}, got {_canonical(actual)}"
