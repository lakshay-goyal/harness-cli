"""Shared runtime of spec blocks for the Python family (python, crewai and langgraph).

It mirrors internal/assets/typescript/runtime/blocks.ts; both runtimes pass every internal/assets/blocks/<name>/cases.json.
"""

import datetime
import email.utils
import ipaddress
import json
import os
import posixpath
import re
import socket
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

from .errors import MalformedResponseError, WorkflowError
from .files import format_time, parse_time
from .llm_client import LlmRequest
from .offline_guard import run_forge_call
from .trigger_window import build_trigger_output

DEFAULT_MAX_ITEMS = 50
DEFAULT_TIMEOUT_SECONDS = 10
DEFAULT_MAX_BYTES = 500000
DEFAULT_RUN_ID = "run-20261217T070000-abcdef"
DEFAULT_NODE_ID = "block"
_DURATION_PATTERN = re.compile(r"^(?:[0-9]+(?:\.[0-9]+)?(?:ms|s|m|h))+$")
_DURATION_PART = re.compile(r"([0-9]+(?:\.[0-9]+)?)(ms|s|m|h)")
_UNIT_MILLISECONDS = {"ms": 1, "s": 1000, "m": 60000, "h": 3600000}


def _error(code, node_id, message):
    return WorkflowError(code, node_id, message)


def resolve_settings(value, context):
    """Replaces runtime binding objects with values from earlier outputs."""
    if isinstance(value, list):
        return [resolve_settings(item, context) for item in value]
    if isinstance(value, dict):
        binding = value.get("$python_binding", value.get("$node_binding"))
        if isinstance(binding, str):
            return read_bound_value(binding, context)
        template = value.get("$python_template", value.get("$node_template"))
        if isinstance(template, list):
            return "".join(_binding_template_text(resolve_settings(part, context)) for part in template)
        return {key: resolve_settings(child, context) for key, child in value.items()}
    return value


def _text(value):
    if isinstance(value, str):
        return value
    if value is None:
        return "None"
    if isinstance(value, bool):
        return "True" if value else "False"
    return str(value)


def _binding_template_text(value):
    if isinstance(value, str):
        return value
    return _canonical_item(value)


def read_bound_value(binding, context):
    """Reads <node>.out.<field> from earlier node outputs."""
    parts = binding.split(".")
    node_id = parts[0]
    outputs = getattr(context, "outputs", {}) or {}
    if node_id not in outputs:
        raise _error("missing_input", getattr(context, "node_id", DEFAULT_NODE_ID), f"no output from node {node_id}")
    current = outputs[node_id]
    for field in parts[2:]:
        if not isinstance(current, dict) or field not in current:
            raise _error("missing_input", getattr(context, "node_id", DEFAULT_NODE_ID), f"node {node_id} has no field {field}")
        current = current[field]
    return current


def run_block(block, raw_settings, raw_inputs, context):
    """Runs one block with runtime-form settings and inputs."""
    settings = resolve_settings(raw_settings, context)
    inputs = resolve_settings(raw_inputs, context) or {}
    node_id = getattr(context, "node_id", DEFAULT_NODE_ID)
    if block == "trigger.schedule":
        return _run_trigger_schedule(settings, context)
    if block == "trigger.webhook":
        body = inputs.get("body") if isinstance(inputs, dict) and isinstance(inputs.get("body"), dict) else {}
        headers = inputs.get("headers") if isinstance(inputs, dict) and isinstance(inputs.get("headers"), dict) else {}
        return {"body": body, "headers": headers}
    if block == "feed.read":
        return _run_feed_read(settings, context, node_id)
    if block == "http.read":
        return _run_http_read(settings, context, node_id)
    if block == "http.read_each":
        return _run_http_read_each(settings, inputs, context, node_id)
    if block == "list.filter":
        return _run_list_filter(settings, inputs, node_id)
    if block == "list.limit":
        return _run_list_limit(settings, inputs, node_id)
    if block == "list.combine":
        return _run_list_combine(settings, inputs, node_id)
    if block == "fields.set":
        return _run_fields_set(settings, inputs, node_id)
    if block == "text.format":
        return _run_text_format(settings, inputs, node_id)
    if block == "list.new_only":
        return _run_list_new_only(settings, inputs, context, node_id)
    if block == "flow.condition":
        return _run_flow_condition(settings, inputs)
    if block == "email.send":
        return _run_email_send(settings, context, node_id)
    if block == "approval.ask":
        return _run_approval_ask(settings, inputs, context, node_id)
    if block == "log.write":
        return _run_log_write(settings, context, node_id)
    if block == "file.write":
        return _run_file_write(settings, inputs, context, node_id)
    if block == "text.write":
        return _run_text_write(settings, inputs, context, node_id)
    if block == "agent.task":
        return _run_agent_task(settings, inputs, context, node_id)
    if block == "code.custom":
        raise _error("code_custom_written", node_id, "code.custom source runs from its generated file, not run_block")
    raise _error("unknown_block", node_id, f"unknown block {block}")


def _number_setting(settings, key, fallback):
    value = settings.get(key)
    if isinstance(value, bool):
        return fallback
    if isinstance(value, (int, float)):
        return float(value)
    if isinstance(value, str) and value.strip():
        try:
            return float(value)
        except ValueError:
            return fallback
    return fallback


def _run_trigger_schedule(settings, context):
    clock = getattr(context, "clock", None)
    fired_at = getattr(context, "fired_at", None) or (clock.now() if clock is not None else datetime.datetime.now(datetime.timezone.utc))
    trigger = {"cron": settings.get("cron", ""), "time_zone": settings.get("tz") or "UTC"}
    return build_trigger_output(trigger, fired_at, getattr(context, "run_id", DEFAULT_RUN_ID), getattr(context, "state_directory", None))


# ---------------------------------------------------------------------------
# Safe reading
# ---------------------------------------------------------------------------

def _is_local_hostname(hostname):
    host = (hostname or "").lower().strip("[]").rstrip(".")
    if host == "" or host in ("localhost", "ip6-localhost", "ip6-loopback") or host.endswith(".localhost") or host.endswith(".local") or host.endswith(".localdomain"):
        return True
    try:
        address = ipaddress.ip_address(host)
    except ValueError:
        if re.fullmatch(r"\d+(\.\d+){0,3}", host) or host.startswith("0x"):
            return True
        return False
    if isinstance(address, ipaddress.IPv6Address) and address.ipv4_mapped is not None:
        return _is_local_hostname(str(address.ipv4_mapped))
    return (
        address.is_loopback
        or address.is_private
        or address.is_link_local
        or address.is_unspecified
        or address.is_multicast
        or address.is_reserved
    )


def guard_safe_url(url_text, node_id):
    parsed = urllib.parse.urlsplit(url_text)
    if parsed.scheme not in ("http", "https") or not parsed.hostname or parsed.username or parsed.password:
        raise _error("unsafe_url", node_id, "url must be an http or https URL")
    if _is_local_hostname(parsed.hostname):
        raise _error("unsafe_url", node_id, "url must not point to a local or private address")
    return parsed


def _response_headers(headers):
    normalized = {}
    for key in sorted(headers.keys()):
        normalized[str(key).lower()] = str(headers[key])
    return normalized


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def _resolve_addresses(hostname, context):
    host = hostname.strip("[]")
    try:
        ipaddress.ip_address(host)
        return [host]
    except ValueError:
        pass
    resolver = getattr(context, "resolve_host", None)
    if resolver is not None:
        return [str(address) for address in (resolver(host) or [])]
    if getattr(context, "fetch_text", None) is not None:
        return []
    try:
        return [info[4][0] for info in socket.getaddrinfo(host, None)]
    except OSError as cause:
        raise _error("fetch_failed", getattr(context, "node_id", DEFAULT_NODE_ID), f"could not resolve {host}: {cause}") from cause


def _guard_resolved_url(url_text, context, node_id):
    parsed = guard_safe_url(url_text, node_id)
    for address in _resolve_addresses(parsed.hostname, context):
        if _is_local_hostname(address):
            raise _error("unsafe_url", node_id, "url resolves to a local or private address")


def _call_with_timeout(operation, timeout_seconds, node_id):
    outcome = {}

    def worker():
        try:
            outcome["value"] = operation()
        except BaseException as cause:  # noqa: BLE001 - passed to the caller
            outcome["error"] = cause

    thread = threading.Thread(target=worker, daemon=True)
    thread.start()
    thread.join(timeout_seconds)
    if thread.is_alive():
        raise _error("timeout", node_id, f"reading took longer than {timeout_seconds} seconds")
    if "error" in outcome:
        cause = outcome["error"]
        if isinstance(cause, (TimeoutError, socket.timeout)):
            raise _error("timeout", node_id, f"reading took longer than {timeout_seconds} seconds") from cause
        raise cause
    return outcome.get("value")


def _redirect_location(headers):
    for key, value in headers.items():
        if str(key).lower() == "location":
            return str(value)
    return None


def _fetch_one_hop(url_text, headers, timeout_seconds, max_bytes, context, node_id):
    fetch_text = getattr(context, "fetch_text", None)
    if fetch_text is not None:
        try:
            response = _call_with_timeout(
                lambda: fetch_text(url_text, {"timeout_seconds": timeout_seconds, "max_bytes": max_bytes, "method": "GET", "headers": headers}),
                timeout_seconds,
                node_id,
            )
        except Exception as cause:
            if getattr(cause, "code", None) == "timeout":
                raise
            if isinstance(cause, (TimeoutError, socket.timeout)):
                raise _error("timeout", node_id, f"reading took longer than {timeout_seconds} seconds") from cause
            raise _error("fetch_failed", node_id, f"could not read {url_text}: {cause}") from cause
        body_text = response.get("body") if isinstance(response, dict) else ""
        if not isinstance(body_text, str):
            body_text = str(body_text or "")
        raw_headers = response.get("headers") if isinstance(response, dict) and isinstance(response.get("headers"), dict) else {}
        return {
            "status": int(response.get("status", 200)) if isinstance(response, dict) else 200,
            "headers": _response_headers(raw_headers),
            "body": body_text,
        }
    request = urllib.request.Request(url_text, headers=headers, method="GET")
    opener = urllib.request.build_opener(_NoRedirect())
    try:
        with opener.open(request, timeout=timeout_seconds) as opened:
            status = opened.status
            raw_headers = dict(opened.headers.items())
            data = opened.read(max_bytes + 1)
    except urllib.error.HTTPError as cause:
        status = cause.code
        raw_headers = dict(cause.headers.items()) if cause.headers else {}
        try:
            data = cause.read(max_bytes + 1)
        except Exception:
            data = b""
    except (TimeoutError, socket.timeout) as cause:
        raise _error("timeout", node_id, f"reading took longer than {timeout_seconds} seconds") from cause
    except urllib.error.URLError as cause:
        if isinstance(cause.reason, (TimeoutError, socket.timeout)):
            raise _error("timeout", node_id, f"reading took longer than {timeout_seconds} seconds") from cause
        raise _error("fetch_failed", node_id, f"could not read {url_text}: {cause}") from cause
    except Exception as cause:
        raise _error("fetch_failed", node_id, f"could not read {url_text}: {cause}") from cause
    if len(data) > max_bytes:
        raise _error("response_too_large", node_id, f"response from {url_text} is larger than {max_bytes} bytes")
    return {"status": status, "headers": _response_headers(raw_headers), "body": data.decode("utf-8", errors="replace")}


def _safe_fetch(url_text, settings, context, node_id, headers):
    """Reads one URL safely. In a simulation the answer comes from memory when an earlier run already read it."""

    def read():
        return run_forge_call(lambda: _fetch_following_redirects(url_text, settings, context, node_id, headers))

    read_once = getattr(context, "read_once", None)
    if read_once is None:
        return read()
    # The key holds everything that can change the answer.
    key = json.dumps([url_text, headers, settings.get("timeout_seconds"), settings.get("max_bytes")])
    try:
        answer = read_once(key, read)
    except WorkflowError as cause:
        # The remembered failure may belong to another step that read the same address, so name this one.
        raise _error(cause.code, node_id, str(cause)) from cause
    # Hand out a copy: a later step may change its input.
    return {"status": answer["status"], "headers": dict(answer["headers"]), "body": answer["body"]}


def _fetch_following_redirects(url_text, settings, context, node_id, headers):
    guard_safe_url(url_text, node_id)
    timeout_seconds = _number_setting(settings, "timeout_seconds", DEFAULT_TIMEOUT_SECONDS)
    max_bytes = int(_number_setting(settings, "max_bytes", DEFAULT_MAX_BYTES))
    current_url = url_text
    for redirects in range(6):
        _guard_resolved_url(current_url, context, node_id)
        response = _fetch_one_hop(current_url, headers, timeout_seconds, max_bytes, context, node_id)
        if response["status"] in (301, 302, 303, 307, 308):
            location = _redirect_location(response["headers"])
            if location:
                if redirects == 5:
                    raise _error("fetch_failed", node_id, "too many redirects")
                current_url = urllib.parse.urljoin(current_url, location)
                continue
        if len(response["body"].encode("utf-8")) > max_bytes:
            raise _error("response_too_large", node_id, f"response from {current_url} is larger than {max_bytes} bytes")
        if re.search(r"<!doctype", response["body"], re.IGNORECASE):
            raise _error("doctype_refused", node_id, "XML with a DOCTYPE is not accepted")
        return {
            "status": response["status"],
            "headers": _response_headers(response["headers"]),
            "body": response["body"],
        }
    raise _error("fetch_failed", node_id, "too many redirects")


def _run_http_read(settings, context, node_id):
    url_text = str(settings.get("url", ""))
    # The block's effect is "read", so no approval protects it: any method that could send data is refused here.
    method = str(settings.get("method") or "GET")
    if method != "GET":
        raise _error("invalid_settings", node_id, f"http.read only reads, so method must be GET, not {method}")
    raw_headers = settings.get("headers") if isinstance(settings.get("headers"), dict) else {}
    headers = {str(key): str(raw_headers[key]) for key in sorted(raw_headers.keys())}
    return _safe_fetch(url_text, settings, context, node_id, headers)


# The whole http.read_each step may take at most 120 seconds and read at most 10 MB, whatever max_items says.
READ_EACH_TOTAL_SECONDS = 120
READ_EACH_TOTAL_BYTES = 10_000_000


def _run_http_read_each(settings, inputs, context, node_id):
    """Reads one URL per list item, one after the other, so the answers keep the item order.

    Each URL is the url template with its {field} placeholder filled from the item; any failed read fails the step.
    """
    items = _list_or_json_list_input(inputs, node_id)
    max_items = max(0, int(_number_setting(settings, "max_items", DEFAULT_MAX_ITEMS)))
    reads_json = settings.get("response") != "text"
    clock = getattr(context, "clock", None)
    started_at = clock.now() if clock is not None else datetime.datetime.now(datetime.timezone.utc)
    total_bytes = 0
    answers = []
    for item in items[:max_items]:
        moment = clock.now() if clock is not None else datetime.datetime.now(datetime.timezone.utc)
        if (moment - started_at).total_seconds() > READ_EACH_TOTAL_SECONDS:
            raise _error("read_limit", node_id, f"reading the list took longer than {READ_EACH_TOTAL_SECONDS} seconds")
        url_text = _fill_url_template(str(settings.get("url", "")), item, node_id)
        response = _safe_fetch(url_text, settings, context, node_id, {})
        total_bytes += len(response["body"].encode("utf-8"))
        if total_bytes > READ_EACH_TOTAL_BYTES:
            raise _error("read_limit", node_id, f"the answers are larger than {READ_EACH_TOTAL_BYTES} bytes in total")
        answers.append(_read_each_answer(response, url_text, reads_json, node_id))
    return {"items": answers}


def _fill_url_template(template, item, node_id):
    """Puts one item's value into every {field}, URL-encoded so a value can never change the host or the path."""

    def replace(match):
        value = _placeholder_value(item, match.group(1))
        if value is None or isinstance(value, (dict, list)):
            raise _error("missing_input", node_id, f"a list item has no plain value for {{{match.group(1)}}}")
        return urllib.parse.quote(_plain_text(value), safe="!'()*")

    return _PLACEHOLDER_PATTERN.sub(replace, template)


def _read_each_answer(response, url_text, reads_json, node_id):
    """Turns one response into the list entry: the parsed JSON body, or the body text."""
    if response["status"] < 200 or response["status"] > 299:
        raise _error("fetch_failed", node_id, f"reading {url_text} answered status {response['status']}")
    if not reads_json:
        return response["body"]
    try:
        return json.loads(response["body"])
    except ValueError as cause:
        raise _error("invalid_json", node_id, f"the answer from {url_text} is not JSON") from cause


def _run_feed_read(settings, context, node_id):
    response = _safe_fetch(str(settings.get("url", "")), settings, context, node_id, {})
    items = _parse_feed_xml(response["body"])
    max_items = int(_number_setting(settings, "max_items", DEFAULT_MAX_ITEMS))
    return {"items": items[: max(0, max_items)]}


def _decode_xml_text(text):
    value = text.strip()
    if value.startswith("<![CDATA[") and value.endswith("]]>"):
        value = value[9:-3]
    value = value.replace("&lt;", "<").replace("&gt;", ">").replace("&quot;", '"')
    value = re.sub(r"&#39;|&apos;", "'", value)
    value = re.sub(r"&#x([0-9a-fA-F]+);", lambda match: chr(int(match.group(1), 16)), value)
    value = re.sub(r"&#([0-9]+);", lambda match: chr(int(match.group(1), 10)), value)
    return value.replace("&amp;", "&")


def _xml_tag(block, tag_name):
    match = re.search(rf"<{tag_name}\b[^>]*>([\s\S]*?)</{tag_name}>", block, re.IGNORECASE)
    return None if match is None else _decode_xml_text(match.group(1))


def _xml_link(block):
    plain = _xml_tag(block, "link")
    if plain:
        return plain
    href = re.search(r'<link\b[^>]*href\s*=\s*"([^"]*)"', block, re.IGNORECASE) or re.search(
        r"<link\b[^>]*href\s*=\s*'([^']*)'", block, re.IGNORECASE
    )
    return "" if href is None else _decode_xml_text(href.group(1))


def _normalize_date(text):
    if not text or not text.strip():
        return None
    value = text.strip()
    try:
        moment = datetime.datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        try:
            moment = email.utils.parsedate_to_datetime(value)
        except (TypeError, ValueError):
            return None
    if moment is None:
        return None
    if moment.tzinfo is None:
        moment = moment.replace(tzinfo=datetime.timezone.utc)
    return format_time(moment)


def _parse_feed_xml(xml):
    items = []
    for match in re.finditer(r"<(item|entry)\b[^>]*>([\s\S]*?)</\1>", xml, re.IGNORECASE):
        block = match.group(2)
        title = _xml_tag(block, "title") or ""
        link = _xml_link(block)
        date_text = _xml_tag(block, "pubDate") or _xml_tag(block, "published") or _xml_tag(block, "updated")
        item = {"title": title, "link": link}
        published = _normalize_date(date_text)
        if published is not None:
            item["published_at"] = published
        items.append(item)
    return items


# ---------------------------------------------------------------------------
# Lists and fields
# ---------------------------------------------------------------------------

def _input_items(inputs, node_id):
    items = inputs.get("items", inputs.get("list")) if isinstance(inputs, dict) else None
    if not isinstance(items, list):
        raise _error("missing_input", node_id, "this block needs an items list")
    return items


def _list_or_json_list_input(inputs, node_id):
    """Reads in.items: a list, or a text that holds a JSON list (such as an http.read body)."""
    raw = inputs.get("items", inputs.get("list")) if isinstance(inputs, dict) else None
    if isinstance(raw, list):
        return raw
    if isinstance(raw, str):
        try:
            parsed = json.loads(raw)
        except ValueError:
            parsed = None
        if isinstance(parsed, list):
            return parsed
    raise _error("missing_input", node_id, "this block needs an items list (a list, or a text holding a JSON list)")


# The {field} placeholders of http.read_each and text.format templates.
_PLACEHOLDER_PATTERN = re.compile(r"\{([A-Za-z_][A-Za-z0-9_.]*)\}")


def _placeholder_value(item, field):
    """Reads one {field} of a list item: a dict gives its (dotted) field, a plain value stands for itself."""
    if isinstance(item, dict):
        return _get_field(item, field)
    return item


def _plain_text(value):
    """Writes a value the same way as the Node runtime: text as is, None as "", lists and dicts as JSON."""
    if value is None:
        return ""
    if isinstance(value, str):
        return value
    if isinstance(value, bool):
        return "true" if value else "false"
    if isinstance(value, float) and value.is_integer():
        return str(int(value))
    if isinstance(value, (int, float)):
        return str(value)
    return json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":"))


def _get_field(item, field):
    if not isinstance(item, dict):
        return None
    if field in item:
        return item[field]
    current = item
    for part in field.split("."):
        if not isinstance(current, dict) or part not in current:
            return None
        current = current[part]
    return current


def _deeply_equal(left, right):
    if isinstance(left, bool) != isinstance(right, bool):
        return False
    return json.dumps(left, sort_keys=True, ensure_ascii=False) == json.dumps(right, sort_keys=True, ensure_ascii=False)


def _condition_matches(value, settings):
    if isinstance(settings.get("exists"), bool):
        present = value is not None
        if present != settings["exists"]:
            return False
    if "equals" in settings and not _deeply_equal(value, settings["equals"]):
        return False
    if "not_equals" in settings and _deeply_equal(value, settings["not_equals"]):
        return False
    if isinstance(settings.get("contains"), str):
        wanted = settings["contains"]
        if isinstance(value, str):
            if wanted not in value:
                return False
        elif isinstance(value, list):
            if not any(_deeply_equal(item, wanted) for item in value):
                return False
        else:
            return False
    return True


def _run_list_filter(settings, inputs, node_id):
    items = _input_items(inputs, node_id)
    field = str(settings.get("field", ""))
    return {"items": [item for item in items if _condition_matches(_get_field(item, field), settings)]}


def _run_list_limit(settings, inputs, node_id):
    items = _input_items(inputs, node_id)
    maximum = max(0, int(_number_setting(settings, "max", len(items))))
    if settings.get("from_end") is True:
        return {"items": items[max(0, len(items) - maximum):]}
    return {"items": items[:maximum]}


def _run_list_combine(settings, inputs, node_id):
    if isinstance(inputs.get("lists"), list):
        combined = []
        for sublist in inputs["lists"]:
            if not isinstance(sublist, list):
                raise _error("missing_input", node_id, "list.combine needs lists of items")
            combined.extend(sublist)
    else:
        first = inputs.get("first", inputs.get("a", inputs.get("items", [])))
        second = inputs.get("second", inputs.get("b", []))
        if not isinstance(first, list) or not isinstance(second, list):
            raise _error("missing_input", node_id, "list.combine needs two lists")
        combined = list(first) + list(second)
    if settings.get("unique") is not True:
        return {"items": combined}
    key = settings.get("key") if isinstance(settings.get("key"), str) and settings.get("key") else None
    seen = set()
    unique_items = []
    for item in combined:
        if key is not None:
            raw_key = _get_field(item, key)
            key_text = "" if raw_key is None else _text(raw_key)
        else:
            key_text = _canonical_item(item)
        if key_text in seen:
            continue
        seen.add(key_text)
        unique_items.append(item)
    return {"items": unique_items}


def _canonical_item(item):
    if isinstance(item, str):
        return item
    return json.dumps(item, sort_keys=True, ensure_ascii=False, separators=(",", ":"))


def _run_fields_set(settings, inputs, node_id):
    fields = settings.get("fields")
    if not isinstance(fields, dict):
        raise _error("invalid_settings", node_id, "fields.set needs a fields object")
    if isinstance(inputs.get("item"), dict):
        base = dict(inputs["item"])
        base.update(fields)
        return base
    if isinstance(inputs.get("items"), list):
        return {"items": [dict(item if isinstance(item, dict) else {}, **fields) for item in inputs["items"]]}
    base = dict(inputs)
    base.update(fields)
    return base


def _run_text_format(settings, inputs, node_id):
    """Renders every item with the item template and joins them: header + items + footer, no model."""
    items = _list_or_json_list_input(inputs, node_id)
    max_items = max(0, int(_number_setting(settings, "max_items", len(items))))
    template = str(settings.get("item", ""))
    separator = settings["separator"] if isinstance(settings.get("separator"), str) else "\n"
    header = settings["header"] if isinstance(settings.get("header"), str) else ""
    footer = settings["footer"] if isinstance(settings.get("footer"), str) else ""
    lines = []
    for item in items[:max_items]:
        lines.append(_PLACEHOLDER_PATTERN.sub(lambda match, item=item: _plain_text(_placeholder_value(item, match.group(1))), template))
    return {"text": header + separator.join(lines) + footer}


# ---------------------------------------------------------------------------
# list.new_only
# ---------------------------------------------------------------------------

def _state_path(context, *parts):
    return os.path.join(getattr(context, "state_directory", None) or ".forge", "blocks", *parts)


def _read_seen_keys(context, node_id):
    path = _state_path(context, f"{node_id}.seen.json")
    if not os.path.isfile(path):
        return []
    with open(path, encoding="utf-8") as handle:
        parsed = json.load(handle)
    keys = parsed.get("keys") if isinstance(parsed, dict) else []
    return [str(key) for key in keys] if isinstance(keys, list) else []


def _write_json_file(path, value):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as handle:
        handle.write(json.dumps(value, ensure_ascii=False, separators=(",", ":")) + "\n")


def _run_list_new_only(settings, inputs, context, node_id):
    items = _input_items(inputs, node_id)
    key_field = str(settings.get("key", "link"))
    seen = set(_read_seen_keys(context, node_id))
    new_items = []
    keys = []
    for item in items:
        raw_key = _get_field(item, key_field)
        key = _canonical_item(item) if raw_key is None else _text(raw_key)
        if key in seen:
            continue
        seen.add(key)
        keys.append(key)
        new_items.append(item)
    _write_json_file(
        _state_path(context, f"{node_id}.pending.json"),
        {"schema_version": 1, "run_id": getattr(context, "run_id", DEFAULT_RUN_ID) or DEFAULT_RUN_ID, "keys": keys},
    )
    return {"items": new_items, "seen_keys": keys}


def commit_pending_seen(context):
    """Commits pending new_only keys after a successful email send."""
    _commit_pending_seen(context)


def _commit_pending_seen(context):
    folder = _state_path(context)
    if not os.path.isdir(folder):
        return
    run_id = getattr(context, "run_id", DEFAULT_RUN_ID) or DEFAULT_RUN_ID
    for file_name in sorted(name for name in os.listdir(folder) if name.endswith(".pending.json")):
        pending_path = os.path.join(folder, file_name)
        with open(pending_path, encoding="utf-8") as handle:
            pending = json.load(handle)
        if not isinstance(pending, dict) or pending.get("run_id") != run_id or not isinstance(pending.get("keys"), list):
            continue
        node_id = file_name[: -len(".pending.json")]
        merged = _read_seen_keys(context, node_id)
        for key in [str(value) for value in pending["keys"]]:
            if key not in merged:
                merged.append(key)
        _write_json_file(os.path.join(folder, f"{node_id}.seen.json"), {"schema_version": 1, "keys": merged})
        os.unlink(pending_path)


# ---------------------------------------------------------------------------
# flow.condition and email.send
# ---------------------------------------------------------------------------

def _run_flow_condition(settings, inputs):
    base = inputs["item"] if isinstance(inputs, dict) and isinstance(inputs.get("item"), dict) else inputs
    field = str(settings.get("field", ""))
    passed = _condition_matches(_get_field(base, field), settings)
    take = []
    target = settings.get("true_node") if passed else settings.get("false_node")
    if isinstance(target, str) and target:
        take.append(target)
    return {"passed": passed, "take": take}


def _run_email_send(settings, context, node_id):
    to = str(settings.get("to", ""))
    subject = str(settings.get("subject", ""))
    body = str(settings.get("body", ""))
    write_email = getattr(context, "write_email", None)
    if write_email is None:
        raise _error("connector_not_configured", node_id, "email.send needs the engine write helper")
    result = write_email({"to": to, "subject": subject, "body": body})
    _commit_pending_seen(context)
    output = {"sent": True, "to": to, "subject": subject}
    if isinstance(result, dict) and isinstance(result.get("message_id"), str):
        output["message_id"] = result["message_id"]
    return output


# ---------------------------------------------------------------------------
# approval.ask: routed through the engine's human node helper
# ---------------------------------------------------------------------------

def _run_approval_ask(settings, inputs, context, node_id):
    ask_approval = getattr(context, "ask_approval", None)
    if ask_approval is None:
        raise _error("approval_not_configured", node_id, "approval.ask needs the engine approval helper")
    return ask_approval(settings, inputs)


# ---------------------------------------------------------------------------
# log.write
# ---------------------------------------------------------------------------

def _run_log_write(settings, context, node_id):
    message = " ".join(str(settings.get("message", "")).split())
    level = settings.get("level") if isinstance(settings.get("level"), str) else "info"
    clock = getattr(context, "clock", None)
    moment = clock.now() if clock is not None else datetime.datetime.now(datetime.timezone.utc)
    run_id = getattr(context, "run_id", DEFAULT_RUN_ID) or DEFAULT_RUN_ID
    line = f"{format_time(moment)} {run_id} {node_id} log.write {level} {message}\n"
    path = os.path.join(getattr(context, "state_directory", None) or ".forge", "logs", "failures.log")
    os.makedirs(os.path.dirname(path), exist_ok=True)
    descriptor = os.open(path, os.O_WRONLY | os.O_APPEND | os.O_CREAT, 0o644)
    try:
        os.write(descriptor, line.encode("utf-8"))
        os.fsync(descriptor)
    finally:
        os.close(descriptor)
    return {"logged": True, "path": "logs/failures.log"}


# ---------------------------------------------------------------------------
# file.write: the real path only in a live run, the run's sandbox folder otherwise
# ---------------------------------------------------------------------------

def _run_file_write(settings, inputs, context, node_id):
    requested_path = settings.get("path") if isinstance(settings.get("path"), str) else ""
    if not requested_path.strip() or any(character in requested_path for character in "\x00\r\n"):
        raise _error("invalid_path", node_id, "file.write needs a file path on one line")
    text = inputs.get("text") if isinstance(inputs, dict) else None
    if not isinstance(text, str):
        raise _error("missing_input", node_id, "file.write needs in.text, the text to write")
    # Only a live run writes real files; tests, proofs, simulations and evaluations write into the run's sandbox.
    sandboxed = getattr(context, "live_files", False) is not True
    if sandboxed:
        target_path = sandbox_file_path(context, requested_path, node_id)
    else:
        target_path = _live_file_path(context, requested_path)
    _write_text_file(target_path, text, settings.get("mode") == "append", node_id)
    return {"path": requested_path, "bytes_written": len(text.encode("utf-8")), "sandboxed": sandboxed}


def sandbox_file_path(context, requested_path, node_id=DEFAULT_NODE_ID):
    """Maps any path (absolute, relative, with .. or a drive letter) to a file under <state>/sandbox/files."""
    without_drive = re.sub(r"^[A-Za-z]:", "", requested_path.replace("\\", "/"))
    relative = posixpath.normpath("/" + without_drive).lstrip("/")
    if relative in ("", "."):
        raise _error("invalid_path", node_id, f"file.write path {requested_path} names no file")
    state_directory = getattr(context, "state_directory", None) or ".forge"
    return os.path.join(state_directory, "sandbox", "files", *relative.split("/"))


def _live_file_path(context, requested_path):
    """The path as written; a relative path starts at the product folder."""
    if os.path.isabs(requested_path):
        return requested_path
    return os.path.join(getattr(context, "project_directory", None) or os.getcwd(), requested_path)


def _write_and_replace(temporary_path, path, text):
    """Writes and syncs the temp file, then renames it over the target; the temp file is removed when that fails."""
    try:
        with open(temporary_path, "w", encoding="utf-8", newline="") as handle:
            handle.write(text)
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(temporary_path, path)
    except OSError:
        if os.path.exists(temporary_path):
            os.remove(temporary_path)
        raise


def _write_text_file(path, text, append, node_id):
    """Replaces the file atomically (synced temp file, then rename; a symlink at the target is replaced) or appends and syncs."""
    try:
        os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
        if append:
            descriptor = os.open(path, os.O_WRONLY | os.O_APPEND | os.O_CREAT, 0o644)
            try:
                os.write(descriptor, text.encode("utf-8"))
                os.fsync(descriptor)
            finally:
                os.close(descriptor)
            return
        temporary_path = f"{path}.forge-{os.getpid()}.tmp"
        _write_and_replace(temporary_path, path, text)
    except OSError as cause:
        raise _error("write_failed", node_id, f"could not write {path}: {cause}") from cause


# ---------------------------------------------------------------------------
# text.write and agent.task
# ---------------------------------------------------------------------------

def _start_prompt(settings, inputs):
    prompt = str(settings.get("prompt", ""))
    if isinstance(inputs, dict) and inputs:
        prompt += "\n\nInput data:\n" + _canonical_item(inputs)
    return prompt


def _llm_request(settings, prompt):
    request = LlmRequest(prompt=prompt, max_tokens=4096)
    if isinstance(settings.get("model"), str) and settings.get("model"):
        request.model = settings["model"]
    if isinstance(settings.get("system"), str) and settings.get("system"):
        request.system = settings["system"]
    return request


def _complete_once(llm, request, node_id):
    try:
        response = llm.complete(request)
    except MalformedResponseError:
        raise
    except Exception as cause:
        raise _error("llm_failed", node_id, f"model call failed: {cause}") from cause
    return response


def _answer_text(response):
    parsed = getattr(response, "json", None) if not isinstance(response, str) else None
    if isinstance(parsed, dict) and isinstance(parsed.get("text"), str):
        return parsed["text"]
    if isinstance(response, str):
        return response
    return getattr(response, "text", "") or ""


def _json_answer(response):
    parsed = getattr(response, "json", None) if not isinstance(response, str) else None
    if isinstance(parsed, dict):
        return parsed
    text = response if isinstance(response, str) else (getattr(response, "text", "") or "")
    candidate = text.strip()
    if candidate.startswith("```"):
        lines = candidate.split("\n")
        if len(lines) >= 2 and lines[-1].strip() == "```":
            candidate = "\n".join(lines[1:-1]).strip()
    if not candidate.startswith("{"):
        return None
    try:
        loaded = json.loads(candidate)
    except (TypeError, ValueError):
        return None
    return loaded if isinstance(loaded, dict) else None


def _run_text_write(settings, inputs, context, node_id):
    llm = getattr(context, "llm", None)
    if llm is None:
        raise _error("llm_not_configured", node_id, "this block needs a model client")
    request = _llm_request(settings, _start_prompt(settings, inputs))
    response = _complete_once(llm, request, node_id)
    return {"text": _answer_text(response)}


_READ_TOOL_WORDS = frozenset({
    "call", "check", "count", "describe", "download", "fetch", "find", "get", "inspect", "list", "load",
    "lookup", "query", "read", "retrieve", "scan", "search", "show", "view",
})
_WRITE_TOOL_WORDS = frozenset({
    "add", "append", "apply", "approve", "archive", "cancel", "change", "clear", "comment", "copy",
    "create", "delete", "disable", "drop", "edit", "enable", "execute", "forward", "insert", "invite",
    "mark", "modify", "move", "mutate", "patch", "post", "publish", "put", "reject", "remove", "rename",
    "replace", "reply", "reset", "run", "save", "schedule", "send", "set", "share", "store", "submit",
    "transfer", "trash", "trigger", "truncate", "update", "upload", "write",
})
_TOOL_WORD_PATTERN = re.compile(r"[A-Za-z0-9]+")


def _tool_words(text):
    words = []
    for part in _TOOL_WORD_PATTERN.findall(text or ""):
        words.extend(piece.lower() for piece in re.findall(r"[A-Z]+(?=[A-Z][a-z]|[0-9]|$)|[A-Z]?[a-z]+|[0-9]+", part))
    return words


def _read_only_operation_problem(operation):
    words = _tool_words(operation)
    if any(word in _WRITE_TOOL_WORDS for word in words):
        return f"operation {operation!r} changes data; agent.task tools may only read"
    if not words or not any(word in _READ_TOOL_WORDS for word in words):
        return f"operation {operation!r} is not a read operation; agent.task tools may only read"
    return ""


def _agent_tool_config_problem(tool_name):
    if "." in tool_name:
        _connector, operation = tool_name.split(".", 1)
        problem = _read_only_operation_problem(operation)
        if problem:
            return f"agent.task tool {tool_name!r} is refused: {problem}"
        return ""
    words = _tool_words(tool_name)
    if any(word in _WRITE_TOOL_WORDS for word in words):
        return f"agent.task tool {tool_name!r} is not read-only; agent.task tools may only read"
    return ""


def _run_agent_task(settings, inputs, context, node_id):
    llm = getattr(context, "llm", None)
    if llm is None:
        raise _error("llm_not_configured", node_id, "this block needs a model client")
    tools = [str(tool) for tool in settings.get("tools", []) if isinstance(tool, str) and tool]
    for tool in tools:
        problem = _agent_tool_config_problem(tool)
        if problem:
            raise _error("tool_not_allowed", node_id, problem)
    step_cap = settings.get("step_cap")
    if isinstance(step_cap, bool) or not isinstance(step_cap, int) or step_cap < 1:
        step_cap = max(1, len(tools) or 5)
    prompt = _start_prompt(settings, inputs)
    for _step in range(step_cap):
        response = _complete_once(llm, _llm_request(settings, prompt), node_id)
        tool_call = _tool_call_of(response, tools)
        if tool_call is None:
            return {"text": _answer_text(response)}
        tool_name, tool_input = tool_call
        tool_result = _call_agent_tool(tool_name, tool_input, context, node_id)
        prompt += "\n\nTool result for " + tool_name + ":\n" + _canonical_item(tool_result)
    final_response = _complete_once(llm, _llm_request(settings, prompt + "\n\nStep limit reached. Answer with what you have."), node_id)
    return {"text": _answer_text(final_response)}


def _tool_call_of(response, tools):
    candidate = _json_answer(response)
    if not isinstance(candidate, dict):
        return None
    tool_name = candidate.get("tool") or candidate.get("tool_name")
    if not isinstance(tool_name, str) or tool_name not in tools:
        return None
    tool_input = candidate.get("input", candidate.get("arguments", {}))
    if not isinstance(tool_input, dict):
        tool_input = {"value": tool_input}
    return tool_name, tool_input


def _call_agent_tool(tool_name, tool_input, context, node_id):
    operation = tool_input.get("operation") if isinstance(tool_input.get("operation"), str) else "call"
    arguments = {key: value for key, value in tool_input.items() if key != "operation"}
    connector_name = tool_name
    if "." in tool_name:
        connector_name, operation = tool_name.split(".", 1)
    problem = _read_only_operation_problem(operation)
    if problem:
        raise _error("tool_not_allowed", node_id, f"agent.task tool {tool_name!r} is refused: {problem}")
    connectors = getattr(context, "connectors", None)
    if connectors is None:
        return {"tool": tool_name, "error": "tool is not available in this offline environment"}
    try:
        connector = connectors.get(connector_name)
        return connector.call(operation, arguments)
    except WorkflowError as cause:
        if cause.code in ("connector_not_configured", "sdk_missing"):
            return {"tool": tool_name, "error": "tool is not available in this offline environment"}
        raise
    except Exception as cause:  # noqa: BLE001 - the agent gets the tool failure as its next input
        return {"tool": tool_name, "error": f"{type(cause).__name__}: {cause}"}
