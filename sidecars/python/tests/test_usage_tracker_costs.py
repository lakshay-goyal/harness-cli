"""The tokens and the cost a run counts while it is going, and the usage of a run that ends early (012 S08, D51)."""

import asyncio

from fakes.fake_sdk import FakeAgentSdk, FakeAgentSession, RaiseStep, assistant_message, init_message, model_call_messages, result_message
from fakes.host_builder import ALLOW_ANSWER, build_test_services, run_params
from forge_sidecar.agent_runner import RunOutcome, run_agent
from forge_sidecar.host_services import RunHandle
from forge_sidecar.usage_tracker import UsageTracker

MODEL = "claude-opus-5-5"
TWO_CALLS = model_call_messages("msg_1", 100000, 5000, cost_usd=0.5) + model_call_messages("msg_2", 50000, 10000, cost_usd=0.25)
COUNTED_TOKENS = {"model": MODEL, "input_tokens": 150000, "output_tokens": 15000, "cache_read_tokens": 0, "cache_write_tokens": 0}
COUNTED_USAGE = {**COUNTED_TOKENS, "cost_usd": 0.0, "reported_cost": {**COUNTED_TOKENS, "cost_usd": 0.75}}


def counted(messages: list[dict]) -> UsageTracker:
    """A fresh tracker that read the stream events."""
    tracker = UsageTracker(None)
    for message in messages:
        tracker.add_stream_event(message)
    return tracker


def run_script(script: list, **params: object) -> RunOutcome:
    """Runs one agent.run against the script."""
    services, _, _ = build_test_services(agent_sdk=FakeAgentSdk([FakeAgentSession(script)]), answers=[ALLOW_ANSWER])
    return asyncio.run(run_agent(run_params(**params), services, RunHandle()))


def test_usage_tracker_takes_final_tokens_and_cost_from_the_last_stream_event():
    start, delta = model_call_messages("msg_2", 841, 38, cost_usd=0.5)
    tracker = counted(model_call_messages("msg_1", 1, 44, 696, 0.25) + [start])
    tracker.add_assistant_message(assistant_message("msg_2", [], 0, 0))
    tracker.add_stream_event(delta)
    tracker.add_assistant_message(assistant_message("msg_2", [], 841, 1))

    tokens = {"model": MODEL, "input_tokens": 842, "output_tokens": 82, "cache_read_tokens": 696, "cache_write_tokens": 0}
    assert tracker.used_tokens() == 924
    assert tracker.usage(MODEL) == {**tokens, "cost_usd": 0.0, "reported_cost": {**tokens, "cost_usd": 0.75}}


def test_usage_tracker_reports_only_costs_it_can_trust():
    own_key = model_call_messages("msg_2", 10, 10, cost_usd=0.000001)
    own_key[1]["event"]["usage"]["is_byok"] = True
    odd = [{"type": "stream_event"}, {"type": "stream_event", "event": {"type": "message_delta", "usage": "odd"}}]
    tracker = counted(model_call_messages("msg_1", 5, 5, cost_usd=-1) + model_call_messages("msg_3", 5, 5) + own_key + odd)

    usage = tracker.usage(MODEL)

    assert "reported_cost" not in usage
    assert (usage["input_tokens"], usage["output_tokens"]) == (20, 20)


def test_run_agent_sends_the_tokens_counted_so_far_on_every_early_end():
    start = [init_message("sess-1"), *TWO_CALLS]

    over_budget = run_script([*start, result_message()], token_budget=160000)
    failed = run_script([*start, RaiseStep(RuntimeError("boom"))])

    assert over_budget.error.message == "token budget exceeded: 165000 > 160000"
    assert over_budget.result["usage"] == COUNTED_USAGE
    assert failed.result["stop_reason"] == "error"
    assert failed.result["usage"] == COUNTED_USAGE


def test_run_agent_adds_the_reported_cost_to_a_normal_result():
    outcome = run_script([*TWO_CALLS, result_message(total_cost_usd=9.0)])

    assert outcome.result["usage"]["cost_usd"] == 9.0
    assert outcome.result["usage"]["reported_cost"] == {**COUNTED_TOKENS, "cost_usd": 0.75}
