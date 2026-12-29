"""The product modes verify and simulate use: --eval-node and --simulate."""

import json
import os
import subprocess
import sys

from conftest import copy_runnable_project, node, write_project

TRANSFORM_BODY = """
def body(inputs, context):
    return {"ok": True, "seen": inputs.get("seed", "")}
"""

PROMPT = "Say hello.\n"
LLM_CASE = {"node_id": "draft", "case_id": "case-1", "inputs": {}}


def block_body(block, settings):
    return (
        "from forge_runtime.blocks import run_block\n"
        f"SETTINGS = {settings!r}\n"
        "BLOCK_FRAMEWORK = 'python'\n"
        "def body(inputs, context):\n"
        f"    return run_block({block!r}, SETTINGS, inputs, context)\n"
    )


def run_main(project_directory, *arguments, extra_environment=None):
    environment = dict(os.environ, PYTHONDONTWRITEBYTECODE="1")
    if extra_environment:
        environment.update(extra_environment)
    return subprocess.run(
        [sys.executable, "main.py", *arguments],
        cwd=project_directory,
        env=environment,
        capture_output=True,
        text=True,
        timeout=60,
    )


def test_eval_node_prints_one_ok_line_with_the_output(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    nodes = [node("shape", "transform", inputs={"seed": {"node": "start", "field": "run_id"}})]
    write_project(project, "python", nodes, [], bodies={"shape": TRANSFORM_BODY})
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps({"node_id": "shape", "case_id": "c1", "inputs": {"seed": "hello"}}), encoding="utf-8")

    result = run_main(project, "--eval-node", "shape", "--case", str(case_path))

    assert result.returncode == 0, result.stderr
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line == {"schema_version": 1, "node_id": "shape", "case_id": "c1", "status": "ok", "output": {"ok": True, "seen": "hello"}}


def test_eval_node_answers_a_llm_node_from_the_fixture(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    schemas = {"Draft": {"type": "object", "additionalProperties": False, "properties": {"text": {"type": "string"}}}}
    nodes = [node("draft", "llm", prompt_file="prompts/draft.md", output_schema="Draft", inputs={})]
    write_project(project, "python", nodes, [], bodies={"draft": "def build_prompt(prompt_text, inputs):\n    return prompt_text\n"},
                  prompts={"draft": PROMPT}, schemas=schemas)
    fixture_path = tmp_path / "llm_fixture.json"
    fixture_path.write_text(json.dumps([{"text": "{\"text\": \"hi\"}", "json": {"text": "hi"}, "model": "fixture",
                                         "stop_reason": "end_turn", "input_tokens": 1, "output_tokens": 1}]), encoding="utf-8")
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps(LLM_CASE), encoding="utf-8")

    result = run_main(project, "--eval-node", "draft", "--case", str(case_path),
                      extra_environment={"FORGE_EVAL_LLM_FIXTURE": str(fixture_path)})

    assert result.returncode == 0, result.stderr
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line["status"] == "ok" and line["output"] == {"text": "hi"}


def test_eval_node_reports_a_node_error_as_one_json_line(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    nodes = [node("shape", "transform", inputs={})]
    write_project(project, "python", nodes, [], bodies={"shape": "def body(inputs, context):\n    raise ValueError(\"boom\")\n"})
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps({"inputs": {}}), encoding="utf-8")

    result = run_main(project, "--eval-node", "shape", "--case", str(case_path))

    assert result.returncode == 0, result.stderr
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line["status"] == "node_error" and "boom" in line["error"]


def test_eval_node_usage_error_exits_two(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    write_project(project, "python", [node("shape", "transform")], [], bodies={"shape": TRANSFORM_BODY})

    result = run_main(project, "--eval-node", "shape")

    assert result.returncode == 2 and result.stderr.startswith("usage: python3 main.py")


def test_simulate_runs_the_fires_and_writes_summary_ledger_and_transcript(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    write_project(project, "python", [node("shape", "transform", inputs={})], [], bodies={"shape": TRANSFORM_BODY})
    workflow_path = project / "forge_workflow.json"
    workflow = json.loads(workflow_path.read_text(encoding="utf-8"))
    workflow["trigger"]["every"] = "every 1 hour"
    workflow_path.write_text(json.dumps(workflow), encoding="utf-8")
    (project / "tests" / "fixtures").mkdir(parents=True, exist_ok=True)
    run_id = "run-20261128T090000-0a1b2c"

    result = run_main(project, "--simulate", "--window", "2h", "--start", "2026-11-28T09:00:00Z",
                      "--run-id", run_id, "--seed", "1", "--project", str(project))

    assert result.returncode == 0, result.stderr
    assert result.stdout.startswith(f"simulation {run_id} completed: 2 fires, 2 succeeded, 0 failed")
    run_dir = project / ".forge" / "sim" / run_id
    summary = json.loads((run_dir / "summary.json").read_text(encoding="utf-8"))
    assert summary["schema_version"] == 1 and summary["status"] == "completed"
    assert summary["fires"] == {"planned": 2, "succeeded": 2, "failed": 0, "waiting_approval": 0}
    events = [json.loads(line) for line in (run_dir / "transcript.jsonl").read_text(encoding="utf-8").splitlines() if line]
    finished = [event for event in events if event["type"] == "fire_finished"]
    assert [event["data"]["fire"] for event in finished] == [1, 2]
    assert all(event["data"]["status"] == "succeeded" for event in finished)
    assert (run_dir / "ledger.jsonl").exists()


def test_simulate_refuses_a_bad_window_with_exit_two(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    write_project(project, "python", [node("shape", "transform")], [], bodies={"shape": TRANSFORM_BODY})

    result = run_main(project, "--simulate", "--window", "soon")

    assert result.returncode == 2 and "invalid window" in result.stderr


def test_simulate_runs_approval_and_a_simulated_write_into_the_ledger(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    schemas = {"Post": {"type": "object", "required": ["post_id"], "properties": {"post_id": {"type": "string"}}}}
    nodes = [
        node("tick", "trigger"),
        node("shape", "transform", inputs={}),
        node("ask", "human", inputs={"shape": {"node": "shape"}}, human={"channel": "cli", "timeout_ms": 60000}),
        node("send", "action", effects="external_write", connector="gmail", operation="send_mail",
             inputs={"mail": {"node": "ask"}}, idempotency_key=[{"run_id": True}], output_schema="Post"),
    ]
    write_project(project, "python", nodes, [["tick", "shape"], ["shape", "ask"], ["ask", "send"]],
                  bodies={"shape": TRANSFORM_BODY}, schemas=schemas)
    workflow_path = project / "forge_workflow.json"
    workflow = json.loads(workflow_path.read_text(encoding="utf-8"))
    workflow["trigger"]["every"] = "every 1 hour"
    workflow_path.write_text(json.dumps(workflow), encoding="utf-8")
    run_id = "run-20261128T090000-0a1b2c"

    result = run_main(project, "--simulate", "--window", "1h", "--start", "2026-11-28T09:00:00Z",
                      "--run-id", run_id, "--seed", "1", "--project", str(project))

    assert result.returncode == 0, result.stderr
    run_dir = project / ".forge" / "sim" / run_id
    summary = json.loads((run_dir / "summary.json").read_text(encoding="utf-8"))
    assert summary["status"] == "completed" and summary["fires"]["succeeded"] == 1
    ledger = [json.loads(line) for line in (run_dir / "ledger.jsonl").read_text(encoding="utf-8").splitlines() if line]
    assert len(ledger) == 1 and ledger[0]["node_id"] == "send" and ledger[0]["effects"] == "external_write"


def test_proof_cleans_its_state_folder_from_the_product(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    nodes = [node("start", "trigger"), node("shape", "transform", inputs={})]
    write_project(project, "python", nodes, [["start", "shape"]], bodies={"shape": TRANSFORM_BODY})
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps({"schema_version": 1, "id": "one", "expect": {"status": "succeeded"}}), encoding="utf-8")

    result = run_main(project, "--proof", str(case_path))

    assert result.returncode == 0, result.stderr
    assert not (project / ".forge-proof").exists()


def test_proof_reports_failed_when_an_earlier_run_failed_and_the_last_succeeded(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    body = (
        "def body(inputs, context):\n"
        "    if context.run_id.endswith('000001'):\n"
        "        raise RuntimeError('first run fails')\n"
        "    return {'ok': True}\n"
    )
    nodes = [node("start", "trigger"), node("shape", "transform", inputs={})]
    write_project(project, "python", nodes, [["start", "shape"]], bodies={"shape": body})
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps({
        "schema_version": 1, "id": "two-runs",
        "runs": [
            {"run_id": "run-20270104T090000-000001", "now": "2027-01-04T09:00:00Z"},
            {"run_id": "run-20270104T090001-000002", "now": "2027-01-04T09:00:01Z"},
        ],
    }), encoding="utf-8")

    result = run_main(project, "--proof", str(case_path))

    assert result.returncode == 0, result.stderr
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line["status"] == "failed"
    assert [run["status"] for run in line["runs"]] == ["failed", "succeeded"]


def test_proof_routes_through_the_shared_run_once_seam(tmp_path, monkeypatch):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    nodes = [node("start", "trigger"), node("shape", "transform", inputs={})]
    write_project(project, "python", nodes, [["start", "shape"]], bodies={"shape": TRANSFORM_BODY})
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps({
        "schema_version": 1, "id": "seam",
        "runs": [{"run_id": "run-20270104T090000-000001", "now": "2027-01-04T09:00:00Z"}],
    }), encoding="utf-8")
    import forge_runtime.entrypoint as entrypoint
    calls = []

    def fake_run_once(project_directory, orchestrator, **kwargs):
        calls.append(kwargs)
        return {"status": "succeeded", "nodes_run": 2, "nodes_skipped": 0}

    monkeypatch.setattr(entrypoint, "run_once", fake_run_once)
    from conftest import load_orchestrator
    from forge_runtime.proof import run_proof

    line, code = run_proof(str(project), load_orchestrator("python"), str(case_path))

    assert code == 0 and line["status"] == "succeeded"
    assert len(calls) == 1
    kwargs = calls[0]
    for key in ("clock", "llm_client", "connectors_registry", "effect_gate_factory", "fetch_text", "decide_approval"):
        assert kwargs.get(key) is not None, key


def write_edge_case(path, from_id="shape", to_id="consume", samples=3):
    path.write_text(json.dumps({
        "schema_version": 1, "from": from_id, "to": to_id, "samples": samples,
        "nodes": {
            from_id: {"kind": "transform", "out_schema": "Shape", "inputs": []},
            to_id: {"kind": "transform", "inputs": [{"input": "value", "producer": from_id, "path": ["value"]}]},
        },
        "schemas": {"Shape": {"type": "object", "required": ["value"], "properties": {"value": {"type": "string", "minLength": 1}}}},
    }), encoding="utf-8")


def test_edge_test_runs_producer_and_consumer_on_every_sample(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    producer = "def body(inputs, context):\n    return {'value': 'made-' + str(len(inputs))}\n"
    consumer = "def body(inputs, context):\n    if not inputs.get('value','').startswith('made-'):\n        raise ValueError('bad input')\n    return {'seen': inputs['value']}\n"
    nodes = [node("shape", "transform", inputs={}), node("consume", "transform", inputs={"value": {"node": "shape", "field": "value"}})]
    write_project(project, "python", nodes, [["shape", "consume"]], bodies={"shape": producer, "consume": consumer})
    case_path = tmp_path / "edge.json"
    write_edge_case(case_path)

    result = run_main(project, "--edge-test", str(case_path))

    assert result.returncode == 0, result.stderr
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line["edge"] == "ok" and line["samples"] == 3


def test_edge_test_reports_a_producer_that_violates_its_schema(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    nodes = [node("shape", "transform", inputs={}), node("consume", "transform", inputs={"value": {"node": "shape", "field": "value"}})]
    bodies = {"shape": "def body(inputs, context):\n    return {'value': 7}\n", "consume": "def body(inputs, context):\n    return {}\n"}
    write_project(project, "python", nodes, [["shape", "consume"]], bodies=bodies)
    case_path = tmp_path / "edge.json"
    write_edge_case(case_path)

    result = run_main(project, "--edge-test", str(case_path))

    assert result.returncode == 1
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line["edge"] == "failed" and "does not match Shape" in line["failure"]


def test_edge_test_without_a_case_exits_two_with_usage(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    write_project(project, "python", [node("shape", "transform")], [])
    result = run_main(project, "--edge-test")
    assert result.returncode == 2 and result.stderr.startswith("usage: python3 main.py")


def test_edge_test_runs_a_feed_read_block_producer_and_consumer(tmp_path, monkeypatch):
    from conftest import load_orchestrator
    from forge_runtime import blocks
    from forge_runtime.edge_case import run_edge_case

    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    feed = node("feed", "action", block="feed.read", settings={"url": "https://example.com/feed.xml"}, effects="read", inputs={})
    consume_body = (
        "def body(inputs, context):\n"
        "    items = inputs['items']\n"
        "    return {'seen': items[0]['title']}\n"
    )
    consume = node("consume", "transform", inputs={"items": {"node": "feed", "field": "items"}})
    bodies = {
        "feed": block_body("feed.read", {"url": "https://example.com/feed.xml"}),
        "consume": consume_body,
    }
    write_project(project, "python", [feed, consume], [["feed", "consume"]], bodies=bodies)
    xml = '<?xml version="1.0"?><rss><channel><item><title>Fresh news</title><link>https://example.com/a</link></item></channel></rss>'
    monkeypatch.setattr(blocks, "_safe_fetch", lambda *_args, **_kwargs: {"status": 200, "headers": {}, "body": xml})
    case_path = tmp_path / "edge.json"
    case_path.write_text(json.dumps({
        "schema_version": 1, "from": "feed", "to": "consume", "samples": 1,
        "nodes": {
            "feed": {"kind": "action", "out_schema": "Feed", "inputs": []},
            "consume": {"kind": "transform", "out_schema": "Seen", "inputs": [{"input": "items", "producer": "feed", "path": ["items"]}]},
        },
        "schemas": {
            "Feed": {"type": "object", "required": ["items"], "properties": {"items": {"type": "array", "items": {
                "type": "object", "required": ["title", "link"], "properties": {"title": {"type": "string"}, "link": {"type": "string"}}}}}},
            "Seen": {"type": "object", "required": ["seen"], "properties": {"seen": {"type": "string"}}},
        },
    }), encoding="utf-8")

    line, code = run_edge_case(str(project), load_orchestrator("python"), str(case_path))

    assert code == 0 and line["edge"] == "ok", line


def test_edge_test_runs_a_text_write_block_producer_and_consumer(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    settings = {"prompt": "Summarise the news."}
    write = node("write", "llm", block="text.write", settings=settings, inputs={})
    consume_body = "def body(inputs, context):\n    return {'seen': inputs['text']}\n"
    consume = node("consume", "transform", inputs={"text": {"node": "write", "field": "text"}})
    bodies = {"write": block_body("text.write", settings), "consume": consume_body}
    write_project(project, "python", [write, consume], [["write", "consume"]], bodies=bodies)
    fixture_path = tmp_path / "llm_fixture.json"
    fixture_path.write_text(json.dumps([{"text": "Fresh summary", "json": {"text": "Fresh summary"}, "model": "fixture",
                                         "stop_reason": "end_turn", "input_tokens": 1, "output_tokens": 1}]), encoding="utf-8")
    case_path = tmp_path / "edge.json"
    case_path.write_text(json.dumps({
        "schema_version": 1, "from": "write", "to": "consume", "samples": 1,
        "nodes": {
            "write": {"kind": "llm", "out_schema": "Text", "inputs": []},
            "consume": {"kind": "transform", "out_schema": "Seen", "inputs": [{"input": "text", "producer": "write", "path": ["text"]}]},
        },
        "schemas": {
            "Text": {"type": "object", "required": ["text"], "properties": {"text": {"type": "string"}}},
            "Seen": {"type": "object", "required": ["seen"], "properties": {"seen": {"type": "string"}}},
        },
    }), encoding="utf-8")

    result = run_main(project, "--edge-test", str(case_path), extra_environment={"FORGE_EVAL_LLM_FIXTURE": str(fixture_path)})

    assert result.returncode == 0, result.stderr
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line["edge"] == "ok", line


def test_edge_test_runs_an_approval_ask_block_producer_and_consumer(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    settings = {"channel": "cli", "message": "Send it?"}
    ask = node("ask", "human", block="approval.ask", settings=settings, human={"channel": "cli", "timeout_ms": 60000}, inputs={})
    consume_body = "def body(inputs, context):\n    if not inputs.get('approved'):\n        raise ValueError('not approved')\n    return {'seen': 'yes'}\n"
    consume = node("consume", "transform", inputs={"approved": {"node": "ask", "field": "approved"}})
    bodies = {"ask": block_body("approval.ask", settings), "consume": consume_body}
    write_project(project, "python", [ask, consume], [["ask", "consume"]], bodies=bodies)
    case_path = tmp_path / "edge.json"
    case_path.write_text(json.dumps({
        "schema_version": 1, "from": "ask", "to": "consume", "samples": 1,
        "nodes": {
            "ask": {"kind": "human", "out_schema": "Approval", "inputs": []},
            "consume": {"kind": "transform", "out_schema": "Seen", "inputs": [{"input": "approved", "producer": "ask", "path": ["approved"]}]},
        },
        "schemas": {
            "Approval": {"type": "object", "required": ["approved"], "properties": {"approved": {"type": "boolean"}, "decided_by": {"type": "string"}}},
            "Seen": {"type": "object", "required": ["seen"], "properties": {"seen": {"type": "string"}}},
        },
    }), encoding="utf-8")

    result = run_main(project, "--edge-test", str(case_path))

    assert result.returncode == 0, result.stderr
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line["edge"] == "ok", line


def test_test_node_routes_approval_ask_block_cases_through_the_engine(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    settings = {"channel": "cli", "message": "Send it?"}
    ask = node("ask", "human", block="approval.ask", settings=settings, human={"channel": "cli", "timeout_ms": 60000}, inputs={})
    write_project(project, "python", [ask], [], bodies={"ask": block_body("approval.ask", settings)})
    fixtures = project / "tests" / "fixtures" / "ask" / "cases"
    fixtures.mkdir(parents=True)
    (fixtures / "approved.json").write_text(json.dumps({
        "inputs": {}, "expected": {"approved": True, "decided_by": "person"},
    }), encoding="utf-8")

    result = run_main(project, "--test-node", "ask")

    assert result.returncode == 0, result.stderr
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line == {"test": "ok", "cases": 1, "mutants": 0}


def test_test_node_routes_feed_text_and_email_block_cases_through_the_engine(tmp_path):
    cases = [
        (
            "feed", "action", "feed.read", {"url": "https://example.com/feed.xml"},
            {"fetch": {"status": 200, "headers": {},
                       "body": "<rss><channel><item><title>Fresh</title><link>https://example.com/a</link></item></channel></rss>"}},
            {"items": [{"title": "Fresh", "link": "https://example.com/a"}]},
        ),
        (
            "write", "llm", "text.write", {"prompt": "Say hi"},
            {"llm": {"text": "Hi"}},
            {"text": "Hi"},
        ),
        (
            "send", "action", "email.send",
            {"to": "news@example.com", "subject": "News", "body": "Summary"},
            {"connector": {"result": {"message_id": "m-1"}}},
            {"sent": True, "to": "news@example.com", "subject": "News", "message_id": "m-1"},
        ),
    ]
    for node_id, kind, block, settings, context, expected in cases:
        project = tmp_path / node_id
        copy_runnable_project(project, "python")
        extra_fields = {"connector": "gmail"} if block == "email.send" else {}
        definition = node(node_id, kind, block=block, settings=settings, inputs={}, **extra_fields)
        write_project(project, "python", [definition], [], bodies={node_id: block_body(block, settings)})
        fixtures = project / "tests" / "fixtures" / node_id / "cases"
        fixtures.mkdir(parents=True)
        (fixtures / "case.json").write_text(json.dumps({
            "inputs": {}, "context": context, "expected": expected,
        }), encoding="utf-8")

        result = run_main(project, "--test-node", node_id)

        assert result.returncode == 0, (block, result.stderr)
        line = json.loads(result.stdout.strip().splitlines()[-1])
        assert line == {"test": "ok", "cases": 1, "mutants": 0}, (block, line)


EDGE_VECTOR_SCHEMA = {
    "type": "object",
    "required": ["a", "f"],
    "properties": {
        "a": {"type": "string", "minLength": 2, "maxLength": 10},
        "b": {"type": "integer"},
        "c": {"type": "boolean"},
        "d": {"type": "array", "items": {"type": "string", "minLength": 1, "maxLength": 4}},
        "e": {"type": "string", "enum": ["alpha", "beta", "gamma"]},
        "f": {"type": "string", "format": "date-time"},
        "g": {"type": "string", "format": "uri", "maxLength": 30},
        "h": {"type": "string", "format": "email", "minLength": 30},
        "i": {"type": "number"},
        "j": {"type": "string"},
        "k": {"type": "string", "maxLength": 0},
    },
}

EDGE_VECTOR = [
    {
        "sample": 0, "seed": 614065355, "variant": "typical",
        "value": {
            "a": "sxcpjesi", "b": 1, "c": True, "d": ["trpg"], "e": "beta",
            "f": "2026-11-06T19:47:00.000Z", "g": "https://example.com/y",
            "h": "vezzbvjvgxyfinlpzltuata@example.com", "i": 91.1,
            "j": "tqsxrbkfggkwdptlbuyixeuctoexygfttr", "k": "",
        },
    },
    {
        "sample": 1, "seed": 597287736, "variant": "minimal",
        "value": {"a": "ff", "f": "2026-08-04T11:21:00.000Z"},
    },
    {
        "sample": 2, "seed": 647620593, "variant": "maximal",
        "value": {
            "a": "cbmlrahipw", "b": 688, "c": True, "d": ["oddh", "xihh", "kfbb"], "e": "alpha",
            "f": "2026-06-14T19:30:00.000Z", "g": "https://example.com/qlakrrblmg",
            "h": "wrfnezyjrqgftvucgyvurdbrlbmhmewbewddwjqvkrrebqlpwswe@example.com", "i": 98.2,
            "j": "kgwulacflxibettxzzsopfgmnffkyexvfukrhdecqaeexqjrnumoxgjiqgltbabk", "k": "",
        },
    },
]


def test_python_edge_samples_match_the_typescript_runtime_vector():
    from forge_runtime import edge_case, retry

    assert edge_case.SeededRandom is retry.SeededRandom
    assert edge_case.seed_from_text is retry.seed_from_text
    edge_case_data = {
        "schema_version": 1, "from": "draft", "to": "publish", "samples": 3,
        "nodes": {
            "source": {"kind": "action", "out_schema": "Shape", "inputs": []},
            "draft": {"kind": "llm", "out_schema": "Shape",
                      "inputs": [{"input": "row", "producer": "source", "path": []}]},
        },
        "schemas": {"Shape": EDGE_VECTOR_SCHEMA},
    }
    for vector in EDGE_VECTOR:
        seed = edge_case.seed_from_text(f"draft__publish:{vector['sample']}")
        assert seed == vector["seed"]
        random_source = edge_case.SeededRandom(seed)
        assert edge_case.sample_variant(vector["sample"]) == vector["variant"]
        assert edge_case.generate_sample(EDGE_VECTOR_SCHEMA, random_source, vector["variant"]) == vector["value"]
        input_source = edge_case.SeededRandom(seed)
        assert edge_case.build_inputs(edge_case_data["nodes"]["draft"], edge_case_data, {}, input_source, vector["variant"]) == {
            "row": vector["value"],
        }


def test_edge_validation_matches_the_typescript_rules_for_offsets_and_uris():
    from forge_runtime.edge_case import validate_value

    date_time = {"type": "string", "format": "date-time"}
    uri = {"type": "string", "format": "uri"}
    for good in ["2026-01-01T00:00:00Z", "2026-01-01T00:00:00+23:59", "2026-01-01T00:00:00.123-05:30"]:
        assert validate_value(good, date_time, "$") == [], good
    for bad in ["2026-01-01T00:00:00+24:00", "2026-01-01T00:00:00+99:99", "2026-01-01T00:00:00-00:60",
                "2026-12-31T23:59:60Z", "2026-13-01T00:00:00Z", "2026-01-01"]:
        assert validate_value(bad, date_time, "$") != [], bad
    for good in ["https://example.com/a?b=1", "mailto:a@b.co", "urn:isbn:123", "file:///tmp/x"]:
        assert validate_value(good, uri, "$") == [], good
    for bad in ["example.com/a", "http://", "a b", "/relative"]:
        assert validate_value(bad, uri, "$") != [], bad


def test_test_node_action_write_resolves_idempotency_key_from_context_outputs(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    schemas = {"Post": {"type": "object", "required": ["post_id"], "properties": {"post_id": {"type": "string"}}}}
    publish = node("publish", "action", effects="external_write", connector="x", operation="create_post",
                   inputs={"text": {"node": "draft", "field": "text"}},
                   idempotency_key=[{"node": "next_post", "field": "row_id"}],
                   output_schema="Post", replay="unsafe")
    write_project(project, "python", [publish], [], schemas=schemas)
    fixtures = project / "tests" / "fixtures" / "publish" / "cases"
    fixtures.mkdir(parents=True)
    (fixtures / "case.json").write_text(json.dumps({
        "inputs": {"text": "Hi"},
        "context": {"connector": {"result": {"post_id": "p1"}},
                    "outputs": {"next_post": {"row_id": "row-1"}}},
        "expected": {"post_id": "p1"},
    }), encoding="utf-8")

    result = run_main(project, "--test-node", "publish")

    assert result.returncode == 0, result.stderr
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line == {"test": "ok", "cases": 1, "mutants": 0}


def test_proof_prints_why_a_step_failed_without_the_secret(tmp_path):
    project = tmp_path / "project"
    copy_runnable_project(project, "python")
    body = 'def body(inputs, context):\n    raise ValueError("no headlines for secret-value-123")\n'
    write_project(project, "python", [node("start", "trigger"), node("shape", "transform", inputs={"seed": {"node": "start"}})],
                  [["start", "shape"]], bodies={"shape": body})
    case_path = tmp_path / "case.json"
    case_path.write_text(json.dumps({"schema_version": 1, "id": "sample"}), encoding="utf-8")

    result = run_main(project, "--proof", str(case_path), extra_environment={"DEMO_API_KEY": "secret-value-123"})

    assert "step shape failed: ValueError: no headlines for" in result.stderr, result.stderr
    assert "secret-value-123" not in result.stderr
