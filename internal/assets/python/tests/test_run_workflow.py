"""One live run in process: node order, spans, writes once, approvals, branches, checks, retries and notices."""

import json

from conftest import (
    RUN_ID,
    SECOND_RUN_ID,
    FakeConnector,
    FakeLlm,
    connector_factory,
    node,
    read_run_record,
    read_trace,
    render_stub,
    retry_policy,
    status_failure,
    write_project,
)
from forge_runtime.approvals import approval_file_path, decide_approval
from forge_runtime.entrypoint import run_once

DRAFT_BODY = """
def body(inputs, context):
    return {"to": inputs["contact"]["email"], "subject": "Referral request", "seen_rows": len(context.outputs)}
"""


def referral_nodes(send_key=None):
    """trigger, read the contact, draft the mail, send it (a write keyed on the recipient)."""
    send_key = send_key or [{"node": "draft", "field": "to"}]
    return [
        node("tick", "trigger"),
        node("lookup", "action", effects="read", connector="sheets", operation="get_contact", inputs={"tick": {"node": "tick"}}),
        node("draft", "transform", inputs={"contact": {"node": "lookup"}}),
        node(
            "send",
            "action",
            effects="external_write",
            connector="gmail",
            operation="send_mail",
            replay="unsafe",
            inputs={"mail": {"node": "draft"}},
            idempotency_key=send_key,
        ),
    ]


REFERRAL_EDGES = [["tick", "lookup"], ["lookup", "draft"], ["draft", "send"]]


def referral_fakes():
    return {
        "sheets": FakeConnector("sheets", [{"email": "referrer@example.com"}]),
        "gmail": FakeConnector("gmail", [{"message_id": "m-1"}]),
    }


def run(project, fakes, clock, state_directory, run_id=RUN_ID, orchestrator=None, llm=None):
    from conftest import load_orchestrator

    return run_once(
        str(project),
        orchestrator or load_orchestrator("python"),
        run_id=run_id,
        environment={"FORGE_DIR": str(state_directory)},
        clock=clock,
        connector_factory=connector_factory(fakes),
        llm_client=llm or FakeLlm(),
    )


def test_a_sequential_run_calls_every_node_in_order_and_records_it(tmp_path, clock):
    project = write_project(tmp_path / "project", "python", referral_nodes(), REFERRAL_EDGES, bodies={"draft": DRAFT_BODY}, connectors=["sheets", "gmail"])
    fakes = referral_fakes()
    state = tmp_path / "state"

    summary = run(project, fakes, clock, state)

    assert summary == {"run_id": RUN_ID, "status": "succeeded", "nodes_run": 4, "nodes_skipped": 0}
    assert fakes["sheets"].calls[0]["operation"] == "get_contact"
    assert fakes["gmail"].calls == [
        {
            "operation": "send_mail",
            "input": {"mail": {"to": "referrer@example.com", "subject": "Referral request", "seen_rows": 2}},
            "idempotency_key": fakes["gmail"].calls[0]["idempotency_key"],
        }
    ]
    assert len(fakes["gmail"].calls[0]["idempotency_key"]) == 64
    spans = read_trace(state, RUN_ID)
    assert [(span["node_id"], span["status"]) for span in spans] == [
        ("tick", "ok"), ("lookup", "ok"), ("draft", "ok"), ("send", "ok"),
    ]
    assert spans[0]["output"] == {
        "fired_at": "2026-11-28T09:00:00.000Z",
        "run_id": RUN_ID,
        "run_date": "2026-11-28",
        "window_start": "2026-11-28T08:00:00.000Z",
        "window_end": "2026-11-28T09:00:00.000Z",
    }
    record = read_run_record(state, RUN_ID)
    assert record["status"] == "succeeded"
    assert record["mode"] == "live"
    assert record["started_at"] == "2026-11-28T09:00:00.000Z"
    assert record["finished_at"] == "2026-11-28T09:00:00.000Z"


def test_a_second_run_never_sends_the_same_mail_twice(tmp_path, clock):
    project = write_project(tmp_path / "project", "python", referral_nodes(), REFERRAL_EDGES, bodies={"draft": DRAFT_BODY}, connectors=["sheets", "gmail"])
    fakes = referral_fakes()
    state = tmp_path / "state"

    first = run(project, fakes, clock, state, RUN_ID)
    second = run(project, fakes, clock, state, SECOND_RUN_ID)

    assert first["status"] == "succeeded"
    assert second["status"] == "succeeded"
    assert len(fakes["gmail"].calls) == 1
    log = [json.loads(line) for line in (state / "idempotency.jsonl").read_text().splitlines()]
    assert [record["state"] for record in log] == ["begun", "committed"]
    assert log[1]["outcome"] == {"message_id": "m-1"}
    assert read_trace(state, SECOND_RUN_ID)[-1]["output"] == {"message_id": "m-1"}


def test_a_write_keyed_on_the_run_id_happens_once_per_run(tmp_path, clock):
    nodes = referral_nodes(send_key=[{"run_id": True}])
    project = write_project(tmp_path / "project", "python", nodes, REFERRAL_EDGES, bodies={"draft": DRAFT_BODY}, connectors=["sheets", "gmail"])
    fakes = referral_fakes()
    state = tmp_path / "state"

    run(project, fakes, clock, state, RUN_ID)
    run(project, fakes, clock, state, RUN_ID)
    run(project, fakes, clock, state, SECOND_RUN_ID)

    assert len(fakes["gmail"].calls) == 2


def test_a_begun_unsafe_write_from_a_crash_is_not_sent_again(tmp_path, clock):
    project = write_project(tmp_path / "project", "python", referral_nodes(), REFERRAL_EDGES, bodies={"draft": DRAFT_BODY}, connectors=["sheets", "gmail"])
    fakes = referral_fakes()
    fakes["gmail"] = FakeConnector("gmail", [status_failure("gmail", "send_mail", 503)])
    state = tmp_path / "state"

    summary = run(project, fakes, clock, state)

    assert summary["status"] == "failed"
    assert summary["failed_node"] == "send"
    assert summary["error_code"] == "idempotency_error"
    assert len(fakes["gmail"].calls) == 1


def test_a_429_on_a_read_is_retried_after_the_retry_after_wait(tmp_path, clock):
    nodes = referral_nodes()
    nodes[1]["retry"] = retry_policy(max_retries=2, respect_retry_after=True)
    project = write_project(tmp_path / "project", "python", nodes, REFERRAL_EDGES, bodies={"draft": DRAFT_BODY}, connectors=["sheets", "gmail"])
    fakes = referral_fakes()
    fakes["sheets"] = FakeConnector("sheets", [status_failure("sheets", "get_contact", 429, 2), {"email": "referrer@example.com"}])
    state = tmp_path / "state"

    summary = run(project, fakes, clock, state)

    assert summary["status"] == "succeeded"
    assert len(fakes["sheets"].calls) == 2
    assert clock.sleeps == [2000]


def test_a_429_on_a_write_releases_the_key_and_the_retry_sends_it(tmp_path, clock):
    project = write_project(tmp_path / "project", "python", referral_nodes(), REFERRAL_EDGES, bodies={"draft": DRAFT_BODY}, connectors=["sheets", "gmail"])
    fakes = referral_fakes()
    fakes["gmail"] = FakeConnector("gmail", [status_failure("gmail", "send_mail", 429), {"message_id": "m-2"}])
    state = tmp_path / "state"

    summary = run(project, fakes, clock, state)

    assert summary["status"] == "succeeded"
    assert len(fakes["gmail"].calls) == 2
    log = [json.loads(line)["state"] for line in (state / "idempotency.jsonl").read_text().splitlines()]
    assert log == ["begun", "released", "begun", "committed"]


def test_a_read_that_keeps_failing_stops_the_run_with_retry_exhausted(tmp_path, clock):
    project = write_project(tmp_path / "project", "python", referral_nodes(), REFERRAL_EDGES, bodies={"draft": DRAFT_BODY}, connectors=["sheets", "gmail"])
    fakes = referral_fakes()
    fakes["sheets"] = FakeConnector("sheets", [status_failure("sheets", "get_contact", 503)])
    state = tmp_path / "state"

    summary = run(project, fakes, clock, state)

    assert summary == {"run_id": RUN_ID, "status": "failed", "nodes_run": 2, "nodes_skipped": 0, "failed_node": "lookup", "error_code": "retry_exhausted"}
    assert len(fakes["sheets"].calls) == 3
    assert read_trace(state, RUN_ID)[-1]["error_code"] == "retry_exhausted"
    assert read_run_record(state, RUN_ID)["status"] == "failed"


def test_a_missing_connector_in_connectors_json_fails_closed(tmp_path, clock):
    project = write_project(tmp_path / "project", "python", referral_nodes(), REFERRAL_EDGES, bodies={"draft": DRAFT_BODY}, connectors=["sheets"])
    state = tmp_path / "state"

    summary = run(project, referral_fakes(), clock, state)

    assert summary["failed_node"] == "send"
    assert summary["error_code"] == "connector_not_configured"


def approval_nodes():
    return [
        node("tick", "trigger"),
        node("review", "human", inputs={"tick": {"node": "tick"}}, human={"channel": "cli", "timeout_ms": 3600000}),
        node(
            "send",
            "action",
            effects="external_write",
            connector="gmail",
            operation="send_mail",
            replay="unsafe",
            inputs={"approved": {"node": "review"}},
            idempotency_key=[{"run_id": True}],
        ),
    ]


def test_a_human_node_stops_the_run_until_approved_then_the_same_run_resumes(tmp_path, clock):
    project = write_project(tmp_path / "project", "python", approval_nodes(), [["tick", "review"], ["review", "send"]], connectors=["gmail"])
    fakes = {"gmail": FakeConnector("gmail", [{"message_id": "m-1"}])}
    state = tmp_path / "state"

    waiting = run(project, fakes, clock, state)
    approvals = json.loads((state / "approvals" / f"{RUN_ID}.json").read_text())
    decide_approval(approval_file_path(str(state), RUN_ID), RUN_ID, "review", "approved", "reviewer", clock)
    resumed = run(project, fakes, clock, state)

    assert waiting == {"run_id": RUN_ID, "status": "waiting_approval", "nodes_run": 2, "nodes_skipped": 0}
    assert approvals["entries"][0]["status"] == "pending"
    assert approvals["entries"][0]["timeout_at"] == "2026-11-28T10:00:00.000Z"
    assert resumed["status"] == "succeeded"
    assert len(fakes["gmail"].calls) == 1


def test_a_rejected_approval_fails_the_run_without_sending(tmp_path, clock):
    project = write_project(tmp_path / "project", "python", approval_nodes(), [["tick", "review"], ["review", "send"]], connectors=["gmail"])
    fakes = {"gmail": FakeConnector("gmail", [{"message_id": "m-1"}])}
    state = tmp_path / "state"

    run(project, fakes, clock, state)
    decide_approval(approval_file_path(str(state), RUN_ID), RUN_ID, "review", "rejected", "reviewer", clock)
    summary = run(project, fakes, clock, state)

    assert summary["error_code"] == "approval_rejected"
    assert fakes["gmail"].calls == []


def test_an_approval_that_timed_out_fails_closed(tmp_path, clock):
    project = write_project(tmp_path / "project", "python", approval_nodes(), [["tick", "review"], ["review", "send"]], connectors=["gmail"])
    fakes = {"gmail": FakeConnector("gmail", [{"message_id": "m-1"}])}
    state = tmp_path / "state"

    run(project, fakes, clock, state)
    clock.sleep(3600000)
    summary = run(project, fakes, clock, state)

    assert summary["error_code"] == "approval_rejected"
    assert fakes["gmail"].calls == []


BRANCH_BODY = """
def body(inputs, context):
    return {"take": ["polite"]}
"""

ECHO_BODY = """
def body(inputs, context):
    return context.node_id
"""


def test_a_branch_skips_the_successors_it_did_not_take(tmp_path, clock):
    nodes = [
        node("tick", "trigger"),
        node("choose", "branch"),
        node("polite", "transform"),
        node("pushy", "transform"),
        node("after_pushy", "transform"),
        node("join", "transform"),
    ]
    edges = [["tick", "choose"], ["choose", "polite"], ["choose", "pushy"], ["pushy", "after_pushy"], ["polite", "join"], ["after_pushy", "join"]]
    bodies = {"choose": BRANCH_BODY, "polite": ECHO_BODY, "pushy": ECHO_BODY, "after_pushy": ECHO_BODY, "join": ECHO_BODY}
    project = write_project(tmp_path / "project", "python", nodes, edges, bodies=bodies)
    state = tmp_path / "state"

    summary = run(project, {}, clock, state)

    assert summary == {"run_id": RUN_ID, "status": "succeeded", "nodes_run": 4, "nodes_skipped": 2}
    statuses = {span["node_id"]: span["status"] for span in read_trace(state, RUN_ID)}
    assert statuses == {"tick": "ok", "choose": "ok", "polite": "ok", "pushy": "skipped", "after_pushy": "skipped", "join": "ok"}


def test_a_branch_that_takes_a_node_it_cannot_reach_fails(tmp_path, clock):
    bad_branch = 'def body(inputs, context):\n    return {"take": ["tick"]}\n'
    nodes = [node("tick", "trigger"), node("choose", "branch"), node("polite", "transform")]
    project = write_project(tmp_path / "project", "python", nodes, [["tick", "choose"], ["choose", "polite"]], bodies={"choose": bad_branch, "polite": ECHO_BODY})

    summary = run(project, {}, clock, tmp_path / "state")

    assert summary["error_code"] == "bad_branch_result"


def test_a_failed_check_with_a_route_runs_only_the_route_target(tmp_path, clock):
    failing_check = 'def body(inputs, context):\n    return {"passed": False, "failures": ["too long"]}\n'
    nodes = [node("tick", "trigger"), node("lint", "check", on_fail="route(fix)"), node("fix", "transform"), node("send", "transform")]
    edges = [["tick", "lint"], ["lint", "fix"], ["lint", "send"]]
    project = write_project(tmp_path / "project", "python", nodes, edges, bodies={"lint": failing_check, "fix": ECHO_BODY, "send": ECHO_BODY})
    state = tmp_path / "state"

    summary = run(project, {}, clock, state)

    assert summary["status"] == "succeeded"
    statuses = {span["node_id"]: span["status"] for span in read_trace(state, RUN_ID)}
    assert statuses["fix"] == "ok"
    assert statuses["send"] == "skipped"


def test_a_failed_check_without_a_route_fails_the_run(tmp_path, clock):
    failing_check = 'def body(inputs, context):\n    return {"passed": False, "failures": ["too long"]}\n'
    project = write_project(tmp_path / "project", "python", [node("tick", "trigger"), node("lint", "check")], [["tick", "lint"]], bodies={"lint": failing_check})

    summary = run(project, {}, clock, tmp_path / "state")

    assert summary["error_code"] == "check_failed"


def test_an_unwritten_body_stub_fails_closed_with_not_built(tmp_path, clock):
    stub = render_stub("draft", "transform", "the drafted mail")
    project = write_project(tmp_path / "project", "python", [node("tick", "trigger"), node("draft", "transform")], [["tick", "draft"]], bodies={"draft": stub})

    summary = run(project, {}, clock, tmp_path / "state")

    assert summary["failed_node"] == "draft"
    assert summary["error_code"] == "not_built"


def test_an_llm_node_sends_the_built_prompt_with_its_schema_and_returns_the_json(tmp_path, clock):
    stub = render_stub("write_mail", "llm", "the prompt text")
    schema = {"type": "object", "additionalProperties": False, "properties": {"subject": {"type": "string"}}}
    nodes = [node("tick", "trigger"), node("write_mail", "llm", model="tier:smart", output_schema="mail", inputs={"tick": {"node": "tick"}})]
    project = write_project(
        tmp_path / "project", "python", nodes, [["tick", "write_mail"]],
        bodies={"write_mail": stub}, prompts={"write_mail": "Ask for a referral.\n"}, schemas={"mail": schema},
    )
    llm = FakeLlm(text='{"subject": "Hi"}', json_value={"subject": "Hi"})
    state = tmp_path / "state"

    summary = run(project, {}, clock, state, llm=llm)

    assert summary["status"] == "succeeded"
    request = llm.requests[0]
    assert request.prompt.startswith("Ask for a referral.\n\n<<<FORGE_INPUT_DATA\n")
    assert '"fired_at": "2026-11-28T09:00:00.000Z"' in request.prompt
    assert request.max_tokens == 4096
    assert request.model is None
    assert request.output_schema == schema
    assert read_trace(state, RUN_ID)[-1]["output"] == {"subject": "Hi"}
    # A product has no price list, so the cost is unknown and the tokens of the call are kept.
    assert (read_trace(state, RUN_ID)[-1]["cost_source"], read_trace(state, RUN_ID)[-1]["tokens"]) == ("unknown", 2)


def test_a_store_node_remembers_keys_across_runs(tmp_path, clock):
    nodes = [node("tick", "trigger"), node("remember", "store", idempotency_key=[{"node": "tick", "field": "fired_at"}])]
    project = write_project(tmp_path / "project", "python", nodes, [["tick", "remember"]])
    state = tmp_path / "state"

    run(project, {}, clock, state, RUN_ID)
    run(project, {}, clock, state, SECOND_RUN_ID)

    outputs = [read_trace(state, run_id)[-1]["output"]["seen"] for run_id in (RUN_ID, SECOND_RUN_ID)]
    assert outputs == [False, True]


def test_a_map_node_refuses_more_than_a_thousand_items(tmp_path, clock):
    many = 'def body(inputs, context):\n    return list(range(1001))\n'
    nodes = [node("tick", "trigger"), node("rows", "transform"), node("each", "map", inputs={"items": {"node": "rows"}})]
    project = write_project(tmp_path / "project", "python", nodes, [["tick", "rows"], ["rows", "each"]], bodies={"rows": many})

    summary = run(project, {}, clock, tmp_path / "state")

    assert summary["error_code"] == "fan_out_too_large"


def test_a_failed_run_sends_one_notice_to_the_notify_target(tmp_path, clock):
    failing = 'from forge_runtime import WorkflowError\n\ndef body(inputs, context):\n    raise WorkflowError("check_failed", context.node_id, "empty draft")\n'
    project = write_project(
        tmp_path / "project", "python", [node("tick", "trigger"), node("draft", "transform")], [["tick", "draft"]],
        bodies={"draft": failing}, notify_target="slack:#ops", connectors=["slack"],
    )
    fakes = {"slack": FakeConnector("slack", [{"ok": True}])}
    state = tmp_path / "state"

    run(project, fakes, clock, state)
    run(project, fakes, clock, state)

    assert len(fakes["slack"].calls) == 1
    notice = fakes["slack"].calls[0]
    assert notice["operation"] == "notify"
    assert notice["input"] == {"run_id": RUN_ID, "failed_node": "draft", "error_code": "check_failed", "message": "empty draft", "target": "#ops"}
