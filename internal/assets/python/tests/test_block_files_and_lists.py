"""Checks what cases.json cannot: where file.write writes (sandbox or real path), which URLs http.read_each asks
for and in what order, and that text.format copies values literally."""

import datetime
import os
import types

import pytest

from forge_runtime.blocks import run_block, sandbox_file_path
from forge_runtime.errors import WorkflowError

_START = datetime.datetime(2026, 1, 1, tzinfo=datetime.timezone.utc)


def _context(**fields):
    defaults = {"node_id": "save", "run_id": "run-20261217T070000-abcdef"}
    defaults.update(fields)
    return types.SimpleNamespace(**defaults)


def _recording_fetch(urls, bodies):
    def fetch_text(url, _options):
        urls.append(url)
        return {"status": 200, "headers": {}, "body": bodies.pop(0)}

    return fetch_text


@pytest.mark.parametrize("mode", ["simulate", None])
def test_file_write_outside_a_live_run_writes_into_the_sandbox_only(tmp_path, mode):
    state_directory = tmp_path / "state"
    real_path = tmp_path / "real" / "data" / "report.md"
    context = _context(state_directory=str(state_directory), mode=mode)

    output = run_block("file.write", {"path": str(real_path)}, {"text": "# Report\n"}, context)

    assert output == {"path": str(real_path), "bytes_written": 9, "sandboxed": True}
    assert not real_path.exists()
    with open(sandbox_file_path(context, str(real_path)), encoding="utf-8") as handle:
        assert handle.read() == "# Report\n"


def test_file_write_in_a_live_mode_run_without_live_files_still_writes_the_sandbox(tmp_path):
    context = _context(state_directory=str(tmp_path / ".forge"), project_directory=str(tmp_path), mode="live")

    output = run_block("file.write", {"path": "out/report.md"}, {"text": "x"}, context)

    assert output["sandboxed"] is True
    assert not (tmp_path / "out" / "report.md").exists()


@pytest.mark.parametrize("path", ["a\nb.md", "a\rb.md", "a\x00b.md"])
def test_file_write_refuses_a_path_with_a_new_line_or_nul(tmp_path, path):
    context = _context(state_directory=str(tmp_path), live_files=True)

    with pytest.raises(WorkflowError) as raised:
        run_block("file.write", {"path": path}, {"text": "x"}, context)

    assert raised.value.code == "invalid_path"


def test_file_write_removes_the_temp_file_when_the_rename_fails(tmp_path):
    (tmp_path / "taken").mkdir()
    context = _context(project_directory=str(tmp_path), live_files=True)

    with pytest.raises(WorkflowError) as raised:
        run_block("file.write", {"path": "taken"}, {"text": "x"}, context)

    assert raised.value.code == "write_failed"
    assert [entry.name for entry in tmp_path.iterdir()] == ["taken"]


def test_http_read_each_stops_when_the_whole_step_takes_longer_than_120_seconds():
    moments = iter(range(0, 1000, 100))
    clock = types.SimpleNamespace(now=lambda: _START + datetime.timedelta(seconds=next(moments)))
    urls = []
    context = _context(node_id="stories", clock=clock, fetch_text=_recording_fetch(urls, ["{}", "{}", "{}"]))

    with pytest.raises(WorkflowError) as raised:
        run_block("http.read_each", {"url": "https://example.com/item/{id}", "max_items": 5}, {"items": [1, 2, 3, 4]}, context)

    assert raised.value.code == "read_limit"
    assert len(urls) == 1


def test_http_read_each_stops_when_the_answers_are_larger_than_10_mb_in_total():
    big_body = '"' + "x" * 1_900_000 + '"'
    urls = []
    context = _context(node_id="stories", fetch_text=_recording_fetch(urls, [big_body] * 10))
    settings = {"url": "https://example.com/item/{id}", "max_items": 10, "max_bytes": 2_000_000}

    with pytest.raises(WorkflowError) as raised:
        run_block("http.read_each", settings, {"items": list(range(10))}, context)

    assert raised.value.code == "read_limit"
    assert len(urls) == 6


def test_file_write_sandbox_keeps_dot_dot_and_drive_letters_inside_the_sandbox():
    context = _context(state_directory="state")
    sandbox_root = os.path.join("state", "sandbox", "files")

    climbing = sandbox_file_path(context, "../../etc/passwd")
    windows = sandbox_file_path(context, "C:\\reports\\week.md")

    assert climbing == os.path.join(sandbox_root, "etc", "passwd")
    assert windows == os.path.join(sandbox_root, "reports", "week.md")
    with pytest.raises(WorkflowError) as raised:
        sandbox_file_path(context, "/")
    assert raised.value.code == "invalid_path"


def test_file_write_in_a_live_run_overwrites_then_appends_to_the_real_file(tmp_path):
    context = _context(state_directory=str(tmp_path / ".forge"), project_directory=str(tmp_path), mode="live", live_files=True)

    run_block("file.write", {"path": "out/report.md"}, {"text": "old text\n"}, context)
    run_block("file.write", {"path": "out/report.md", "mode": "overwrite"}, {"text": "one\n"}, context)
    appended = run_block("file.write", {"path": "out/report.md", "mode": "append"}, {"text": "two\n"}, context)

    assert appended == {"path": "out/report.md", "bytes_written": 4, "sandboxed": False}
    assert (tmp_path / "out" / "report.md").read_text(encoding="utf-8") == "one\ntwo\n"
    assert not (tmp_path / ".forge" / "sandbox").exists()


def test_file_write_turns_a_file_system_failure_into_write_failed(tmp_path):
    context = _context(project_directory=str(tmp_path), mode="live", live_files=True)
    run_block("file.write", {"path": "taken"}, {"text": "a file, not a folder"}, context)

    with pytest.raises(WorkflowError) as raised:
        run_block("file.write", {"path": "taken/report.md"}, {"text": "x"}, context)

    assert raised.value.code == "write_failed"


def test_http_read_each_asks_for_one_encoded_url_per_item_in_item_order():
    urls = []
    context = _context(node_id="stories", fetch_text=_recording_fetch(urls, ['{"n":1}', '{"n":2}', '{"n":3}']))
    settings = {"url": "https://hacker-news.firebaseio.com/v0/item/{id}.json", "max_items": 3}

    output = run_block("http.read_each", settings, {"items": [{"id": 30}, {"id": "a/b c"}, 7]}, context)

    assert output == {"items": [{"n": 1}, {"n": 2}, {"n": 3}]}
    assert urls == [
        "https://hacker-news.firebaseio.com/v0/item/30.json",
        "https://hacker-news.firebaseio.com/v0/item/a%2Fb%20c.json",
        "https://hacker-news.firebaseio.com/v0/item/7.json",
    ]


def test_http_read_each_stops_at_the_first_failed_read():
    urls = []

    def fetch_text(url, _options):
        urls.append(url)
        return {"status": 404, "headers": {}, "body": "null"} if len(urls) == 1 else {"status": 200, "headers": {}, "body": "{}"}

    context = _context(node_id="stories", fetch_text=fetch_text)

    with pytest.raises(WorkflowError) as raised:
        run_block("http.read_each", {"url": "https://example.com/item/{id}", "max_items": 5}, {"items": [1, 2]}, context)

    assert raised.value.code == "fetch_failed"
    assert urls == ["https://example.com/item/1"]


def test_text_format_copies_values_literally_and_writes_numbers_like_node():
    output = run_block("text.format", {"item": r"{a}|{b}|{c}"}, {"items": [{"a": r"\1 \g<0>", "b": 1.5, "c": 2.0}]}, _context())

    assert output == {"text": r"\1 \g<0>|1.5|2"}


def test_the_hn_digest_chain_without_ai_writes_a_sandboxed_report(tmp_path):
    answers = {
        "https://hacker-news.firebaseio.com/v0/topstories.json": "[8863, 8864, 8865]",
        "https://hacker-news.firebaseio.com/v0/item/8863.json": '{"id":8863,"title":"First","url":"https://a.example","score":10}',
        "https://hacker-news.firebaseio.com/v0/item/8864.json": '{"id":8864,"title":"Second","score":5}',
    }
    outputs = {}

    def context(node_id):
        return _context(node_id=node_id, state_directory=str(tmp_path), outputs=outputs, mode="simulate",
                        fetch_text=lambda url, _options: {"status": 200, "headers": {}, "body": answers.get(url, "missing")})

    outputs["top_ids"] = run_block("http.read", {"url": "https://hacker-news.firebaseio.com/v0/topstories.json"}, {}, context("top_ids"))
    outputs["stories"] = run_block("http.read_each", {"url": "https://hacker-news.firebaseio.com/v0/item/{id}.json", "max_items": 2},
                                   {"items": {"$python_binding": "top_ids.out.body"}}, context("stories"))
    outputs["report"] = run_block("text.format", {"item": "- [{title}]({url}) — {score} points", "header": "# Top stories\n\n", "footer": "\n"},
                                  {"items": {"$python_binding": "stories.out.items"}}, context("report"))
    saved = run_block("file.write", {"path": "/data/report.md"}, {"text": {"$python_binding": "report.out.text"}}, context("save"))

    assert saved["sandboxed"] is True
    with open(sandbox_file_path(context("save"), "/data/report.md"), encoding="utf-8") as handle:
        assert handle.read() == "# Top stories\n\n- [First](https://a.example) — 10 points\n- [Second]() — 5 points\n"


def test_a_node_context_writes_real_files_only_when_the_run_options_say_live_files():
    from forge_runtime.node_context import RunOptions, create_node_context

    fields = {name: None for name in ("clock", "llm", "connectors", "effect_gate", "idempotency_store")}
    fields.update(run_id="run-1", state_directory="s", project_directory="p", version="v", seed_base="r", trace_file="t", framework="python", bodies={})

    default_context = create_node_context(RunOptions(**fields), "save", {})
    live_context = create_node_context(RunOptions(**fields, live_files=True), "save", {})

    assert default_context.mode == "live"
    assert default_context.live_files is False
    assert live_context.live_files is True
