"""The text.extract capability (S31 R09, spec section 4.5): the visible text of an HTML page.

It follows the same rules as Forge's Go extractor (ExtractTextFromHTML), so either one gives the same text:
comments and hidden elements are dropped, the first title is kept apart, block tags become line breaks,
entities are decoded and each line's whitespace is tidied. It needs no Agent SDK.
"""

import re
from dataclasses import dataclass
from html.parser import HTMLParser

from forge_sidecar.host_services import HostServices

MAX_EXTRACT_HTML_BYTES = 1024 * 1024

# Elements whose content is never visible text. The head is handled apart, because its title is kept.
HIDDEN_ELEMENTS = frozenset({"script", "style", "noscript", "template", "svg"})

# Start tags that may appear inside the head without closing it. The html and head tags are listed too,
# because a browser ignores them there.
HEAD_ELEMENTS = frozenset(
    {"html", "head", "title", "meta", "link", "base", "style", "script", "noscript", "template"}
)

# Tags that start a new line (section 4.5).
BLOCK_TAGS = frozenset(
    {
        "address", "article", "aside", "blockquote", "br", "dd", "div", "dl", "dt", "figcaption", "figure",
        "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hr", "li", "main", "nav", "ol", "p",
        "pre", "section", "table", "td", "th", "tr", "ul",
    }
)

# Only ASCII whitespace is collapsed. A no-break space stays, as in Go; quote matching normalises it later.
ASCII_WHITESPACE_RUN = re.compile(r"[ \t\n\r\f\v]+")


class TextExtractParamsError(ValueError):
    """The text.extract params are not usable. The message is "invalid params: <field> <reason>"."""


@dataclass(frozen=True)
class ExtractResult:
    """The visible text of one page and its title."""

    text: str
    title: str


class _VisibleTextParser(HTMLParser):
    """Collects visible text while the standard parser walks the page; it tolerates any tag soup."""

    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.text_parts: list[str] = []
        self.title_parts: list[str] = []
        self.hidden_depth = 0
        self.inside_head = False
        self.inside_title = False
        self.title_found = False

    def handle_starttag(self, tag: str, attrs: list) -> None:
        self._close_head_unless_allowed(tag)
        if tag == "title":
            self.inside_title = True
        elif tag == "head":
            self.inside_head = True
        elif tag == "body":
            self.inside_head = False
        elif tag in HIDDEN_ELEMENTS:
            self.hidden_depth += 1
        self._add_separator(tag)

    def handle_startendtag(self, tag: str, attrs: list) -> None:
        # A tag like <svg/> has no content, so it opens nothing.
        self._close_head_unless_allowed(tag)
        self._add_separator(tag)

    def handle_endtag(self, tag: str) -> None:
        if tag == "title" and self.inside_title:
            self.inside_title = False
            self.title_found = True
        elif tag == "head":
            self.inside_head = False
        elif tag in HIDDEN_ELEMENTS and self.hidden_depth > 0:
            self.hidden_depth -= 1
        self._add_separator(tag)

    def handle_data(self, data: str) -> None:
        if self.inside_title:
            if not self.title_found:
                self.title_parts.append(data)
            return
        if self.hidden_depth > 0 or self.inside_head:
            return
        self.text_parts.append(ASCII_WHITESPACE_RUN.sub(" ", data))

    def _close_head_unless_allowed(self, tag: str) -> None:
        # HTML5 lets a page leave out </head> and <body>; like a browser, the first tag that cannot live
        # in the head closes it, so the page's text is not lost.
        if tag not in HEAD_ELEMENTS:
            self.inside_head = False

    def _add_separator(self, tag: str) -> None:
        self.text_parts.append("\n" if tag in BLOCK_TAGS else " ")


def extract_text(html: str) -> ExtractResult:
    """Returns the visible text and the first title of an HTML page. It never raises on malformed html."""
    parser = _VisibleTextParser()
    parser.feed(html)
    parser.close()
    return ExtractResult(text=_tidy_lines("".join(parser.text_parts)), title=_collapse_line("".join(parser.title_parts)))


async def handle_text_extract(services: HostServices, params: dict) -> dict:
    """Answers text.extract {html, url} with {text, title}, or raises TextExtractParamsError for bad params."""
    html = params.get("html")
    if not isinstance(html, str):
        raise TextExtractParamsError("invalid params: html must be a string")
    if not isinstance(params.get("url"), str):
        raise TextExtractParamsError("invalid params: url must be a string")
    if len(html.encode("utf-8")) > MAX_EXTRACT_HTML_BYTES:
        raise TextExtractParamsError(f"invalid params: html is over {MAX_EXTRACT_HTML_BYTES} bytes")
    result = extract_text(html)
    return {"text": result.text, "title": result.title}


def _tidy_lines(text: str) -> str:
    """Collapses the whitespace inside every line, drops empty lines and joins the rest with line breaks."""
    lines = [_collapse_line(line) for line in text.split("\n")]
    return "\n".join(line for line in lines if line)


def _collapse_line(line: str) -> str:
    """Turns every ASCII whitespace run into one space and trims the ends."""
    return ASCII_WHITESPACE_RUN.sub(" ", line).strip(" ")
