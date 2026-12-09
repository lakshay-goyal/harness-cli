"""Tests for the text.extract capability (S31 R09, spec section 4.5): the same rules as the Go extractor."""

import asyncio

import pytest

from fakes.host_builder import build_test_services
from forge_sidecar.capabilities import announced_methods, find_announced_capability
from forge_sidecar.text_extract import (
    MAX_EXTRACT_HTML_BYTES,
    ExtractResult,
    TextExtractParamsError,
    extract_text,
    handle_text_extract,
)

# The same table as the Go test T11 (TestExtractTextFromHTMLKeepsVisibleTextOnly): html, text, title.
TEXT_EXTRACT_CASES = [
    (
        "<p>Bulk&nbsp;senders <b>must</b></p><script>x()</script><li>one-click</li>",
        "Bulk\u00a0senders must\none-click",
        "",
    ),
    ('<p>Visible</p><script>var quote = "hidden quote";</script>', "Visible", ""),
    ("<script>if (a</b) {}</script><p>after</p>", "after", ""),
    ("<p>open <b>never closed", "open never closed", ""),
    ("<p>Tom &amp; Jerry &lt;3 &#169; &copy;</p>", "Tom & Jerry <3 © ©", ""),
    ("<p>a <!-- hidden words --> b</p>", "a b", ""),
    (
        '<html><head><title>The Title</title><meta name="x" content="meta words"><style>p{color:red}</style></head>'
        "<body><h1>Heading</h1><p>Body</p></body></html>",
        "Heading\nBody",
        "The Title",
    ),
    ("<div>one</div><div>two</div><span>three</span> <span>four</span>", "one\ntwo\nthree four", ""),
    ("<p>one<br>two</p>", "one\ntwo", ""),
    ("<p>x</p><noscript>n</noscript><template>t</template><svg><text>s</text></svg><style>q</style>", "x", ""),
    ("<p>  lots   of \n\t space  </p><div>  </div><p>next</p>", "lots of space\nnext", ""),
    ('<!DOCTYPE html><?xml version="1.0"?><p>doc</p>', "doc", ""),
    ("<P>Up</P><SCRIPT>hidden()</SCRIPT>", "Up", ""),
    (
        "<!doctype html><html><head><meta charset=utf-8><title>T</title><p>Bulk senders must support one-click unsubscribe",
        "Bulk senders must support one-click unsubscribe",
        "T",
    ),
    ("", "", ""),
]

TEXT_EXTRACT_CASE_NAMES = [
    "spec_example",
    "script_hidden",
    "script_text_like_a_tag",
    "malformed",
    "entities",
    "comments",
    "title_apart_head_skipped",
    "block_tags_lines",
    "br_breaks_line",
    "other_hidden_elements",
    "whitespace_collapse",
    "doctype_and_pi",
    "upper_case_tags",
    "body_content_tag_ends_open_head",
    "empty",
]


# T32
@pytest.mark.parametrize("html, expected_text, expected_title", TEXT_EXTRACT_CASES, ids=TEXT_EXTRACT_CASE_NAMES)
def test_extract_text_matches_the_go_rules(html, expected_text, expected_title):
    result = extract_text(html)

    assert result == ExtractResult(text=expected_text, title=expected_title)


TEXT_EXTRACT_INVALID_PARAMS = [
    {"html": 5, "url": "https://a.example"},
    {"html": "<p>x</p>"},
    {"url": "https://a.example"},
    {"html": "<p>x</p>", "url": 7},
    {"html": "é" * (MAX_EXTRACT_HTML_BYTES // 2 + 1), "url": "https://a.example"},
]


# T33
def test_text_extract_handler_validates_params_and_is_announced_without_sdk():
    services, _, _ = build_test_services()

    answer = asyncio.run(handle_text_extract(services, {"html": "<title>T</title><p>Hi</p>", "url": "https://a.example"}))
    at_limit = asyncio.run(handle_text_extract(services, {"html": "a" * MAX_EXTRACT_HTML_BYTES, "url": "https://a.example"}))

    assert answer == {"text": "Hi", "title": "T"}
    assert at_limit == {"text": "a" * MAX_EXTRACT_HTML_BYTES, "title": ""}
    assert MAX_EXTRACT_HTML_BYTES == 1024 * 1024
    for params in TEXT_EXTRACT_INVALID_PARAMS:
        with pytest.raises(TextExtractParamsError) as raised:
            asyncio.run(handle_text_extract(services, params))
        assert str(raised.value).startswith("invalid params: ")
    assert issubclass(TextExtractParamsError, ValueError)
    assert announced_methods(False) == ["text.extract"]
    assert announced_methods(True) == ["agent.run", "agent.fork", "agent.abort", "text.extract"]
    capability = find_announced_capability("text.extract", False)
    assert capability is not None
    assert capability.handler is handle_text_extract
    assert capability.needs_agent_sdk is False
    assert capability.runs_as_task is True
