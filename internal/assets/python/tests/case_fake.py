"""The fakes of one run of a shared case: connectors, model and node bodies that answer from the case file.

case_child.py calls configure() once. Every fake call is first appended to <work>/calls.jsonl, so a later process
(after a kill) continues counting. An answer {"kill": true} ends the process at once, like a kill -9 (exit 137)."""

import json
import os
import pathlib
import re

from forge_runtime.errors import ConnectorCallError
from forge_runtime.llm_client import LlmResponse

KILL_EXIT_CODE = 137
_state = {}


class CaseError(Exception):
    """The error a fake raises when the case says a step or model fails."""

    def __init__(self, code, message):
        super().__init__(message)
        self.code = code


def configure(case_data, run_index, work_directory):
    _state.update(case=case_data, run_index=run_index, calls_path=pathlib.Path(work_directory) / "calls.jsonl")


def _earlier_call_count(target):
    path = _state["calls_path"]
    if not path.exists():
        return 0
    lines = [line for line in path.read_text(encoding="utf-8").splitlines() if line]
    return len([line for line in lines if json.loads(line)["target"] == target])


def _next_answer(group, key, target, input_value):
    answers = _state["case"].get("answers", {}).get(group, {}).get(key)
    if answers is None:
        raise RuntimeError(f"the case has no answers for {target}")
    answer = answers[min(_earlier_call_count(target), len(answers) - 1)]
    with open(_state["calls_path"], "a", encoding="utf-8") as handle:
        handle.write(json.dumps({"run": _state["run_index"], "target": target, "input": input_value}) + "\n")
        handle.flush()
        os.fsync(handle.fileno())
    if answer.get("kill") is True:
        os._exit(KILL_EXIT_CODE)
    return answer


def _failure_of(fails):
    return CaseError(fails.get("code", "fake_failed"), fails.get("message", "the fake failed"))


def step_answer(node_id, inputs):
    """The answer of the fake body of an agent, transform, check or branch node."""
    answer = _next_answer("steps", node_id, f"step:{node_id}", inputs)
    if "fails" in answer:
        raise _failure_of(answer["fails"])
    return json.loads(json.dumps(answer["returns"]))


class FakeConnector:
    """The fake client of one connector."""

    def __init__(self, name):
        self.name = name

    def call(self, operation, input, idempotency_key=None):
        target = f"{self.name}.{operation}"
        answer = _next_answer("connectors", target, target, input)
        fails = answer.get("fails")
        if fails is not None and "status" in fails:
            raise ConnectorCallError(self.name, operation, "status", fails["status"], None)
        if fails is not None:
            raise _failure_of(fails)
        return json.loads(json.dumps(answer["returns"]))

    def close(self):
        pass


def connector_factory(name, command, args):
    return FakeConnector(name)


class FakeLlm:
    """The fake model: it finds its node from the prompt file, which holds "node:<id>"."""

    def complete(self, request):
        node_id = re.match(r"node:([a-z0-9_]+)", request.prompt).group(1)
        answer = _next_answer("models", node_id, f"model:{node_id}", request.prompt)
        if "fails" in answer:
            raise _failure_of(answer["fails"])
        returned = answer["returns"]
        return LlmResponse(returned.get("text", ""), returned.get("json"), "fake-model", "end_turn", 1, 1)
