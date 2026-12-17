"""Shared runtime of spec blocks for the Python family (python, crewai and langgraph).

It mirrors internal/assets/typescript/runtime/blocks.ts; both runtimes pass every internal/assets/blocks/<name>/cases.json.
"""

import datetime
import email.utils
import ipaddress
import json
import os
import re
import socket
import urllib.error
import urllib.parse
import urllib.request

from .approvals import approval_file_path, check_approval, request_approval
from .errors import WorkflowError
from .files import format_time, parse_time
from .llm_client import LlmRequest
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
            return "".join(_text(resolve_settings(part, context)) for part in template)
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
    if block == "list.filter":
        return _run_list_filter(settings, inputs, node_id)
    if block == "list.limit":
        return _run_list_limit(settings, inputs, node_id)
    if block == "list.combine":
        return _run_list_combine(settings, inputs, node_id)
    if block == "fields.set":
        return _run_fields_set(settings, inputs, node_id)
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
    if block in ("text.write", "agent.task"):
        return _run_text_write(settings, inputs, context, node_id)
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
    host = (hostname or "").lower().strip("[]")
    if host == "" or host == "localhost" or host.endswith(".localhost") or host.endswith(".local"):
        return True
    try:
        address = ipaddress.ip_address(host)
    except ValueError:
        return False
    if address.is_loopback or address.is_private or address.is_link_local or address.is_unspecified or address.is_multicast:
        return True
    return isinstance(address, ipaddress.IPv6Address) and address.is_reserved


def guard_safe_url(url_text, node_id):
    parsed = urllib.parse.urlsplit(url_text)
    if parsed.scheme not in ("http", "https") or not parsed.hostname:
        raise _error("unsafe_url", node_id, "url must be an http or https URL")
    if _is_local_hostname(parsed.hostname):
        raise _error("unsafe_url", node_id, "url must not point to a local or private address")
    return parsed


def _response_headers(headers):
    normalized = {}
    for key in sorted(headers.keys()):
        normalized[str(key).lower()] = str(headers[key])
    return normalized


def _safe_fetch(url_text, settings, context, node_id, method, headers, body):
    guard_safe_url(url_text, node_id)
    timeout_seconds = _number_setting(settings, "timeout_seconds", DEFAULT_TIMEOUT_SECONDS)
    max_bytes = int(_number_setting(settings, "max_bytes", DEFAULT_MAX_BYTES))
    fetch_text = getattr(context, "fetch_text", None)
    if fetch_text is not None:
        try:
            response = fetch_text(url_text, {"timeout_seconds": timeout_seconds, "max_bytes": max_bytes, "method": method, "headers": headers, "body": body})
        except Exception as cause:
            raise _error("fetch_failed", node_id, f"could not read {url_text}: {cause}") from cause
    else:
        request = urllib.request.Request(url_text, data=(body.encode("utf-8") if body is not None else None), headers=headers, method=method)
        try:
            with urllib.request.urlopen(request, timeout=timeout_seconds) as opened:
                status = opened.status
                raw_headers = dict(opened.headers.items())
                data = opened.read(max_bytes + 1)
        except urllib.error.HTTPError as cause:
            status = cause.code
            raw_headers = dict(cause.headers.items()) if cause.headers else {}
            data = cause.read(max_bytes + 1)
        except Exception as cause:
            raise _error("fetch_failed", node_id, f"could not read {url_text}: {cause}") from cause
        if len(data) > max_bytes:
            raise _error("response_too_large", node_id, f"response from {url_text} is larger than {max_bytes} bytes")
        response = {"status": status, "headers": raw_headers, "body": data.decode("utf-8", errors="replace")}
    response_body = response.get("body") if isinstance(response, dict) else ""
    if not isinstance(response_body, str):
        response_body = str(response_body or "")
    if len(response_body.encode("utf-8")) > max_bytes:
        raise _error("response_too_large", node_id, f"response from {url_text} is larger than {max_bytes} bytes")
    if re.search(r"<!doctype", response_body, re.IGNORECASE):
        raise _error("doctype_refused", node_id, "XML with a DOCTYPE is not accepted")
    response_headers_raw = response.get("headers") if isinstance(response, dict) and isinstance(response.get("headers"), dict) else {}
    return {
        "status": int(response.get("status", 200)) if isinstance(response, dict) else 200,
        "headers": _response_headers(response_headers_raw),
        "body": response_body,
    }


def _run_http_read(settings, context, node_id):
    url_text = str(settings.get("url", ""))
    method = str(settings.get("method", "GET")).upper()
    raw_headers = settings.get("headers") if isinstance(settings.get("headers"), dict) else {}
    headers = {str(key): str(raw_headers[key]) for key in sorted(raw_headers.keys())}
    body = settings.get("body") if isinstance(settings.get("body"), str) else None
    return _safe_fetch(url_text, settings, context, node_id, method, headers, body)


def _run_feed_read(settings, context, node_id):
    response = _safe_fetch(str(settings.get("url", "")), settings, context, node_id, "GET", {}, None)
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
    connectors = getattr(context, "connectors", None)
    if connectors is None:
        raise _error("connector_not_configured", node_id, "email.send needs the gmail connector")
    try:
        connector = connectors.get("gmail")
    except Exception as cause:
        raise _error("connector_not_configured", node_id, f"gmail connector failed: {cause}") from cause
    try:
        result = connector.call("send", {"to": to, "subject": subject, "body": body})
    except Exception as cause:
        raise _error("send_failed", node_id, f"gmail send failed: {cause}") from cause
    _commit_pending_seen(context)
    output = {"sent": True, "to": to, "subject": subject}
    if isinstance(result, dict) and isinstance(result.get("message_id"), str):
        output["message_id"] = result["message_id"]
    return output


# ---------------------------------------------------------------------------
# approval.ask
# ---------------------------------------------------------------------------

def _parse_duration_milliseconds(text):
    if not isinstance(text, str) or _DURATION_PATTERN.match(text.strip()) is None:
        return -1
    total = 0.0
    for amount, unit in _DURATION_PART.findall(text.strip()):
        total += float(amount) * _UNIT_MILLISECONDS[unit]
    return int(round(total))


def _run_approval_ask(settings, inputs, context, node_id):
    channel = str(settings.get("channel", ""))
    message = settings.get("message")
    summary = message if isinstance(message, str) and message.strip() else f"approve what node {node_id} passes on"
    timeout_text = settings.get("timeout") if isinstance(settings.get("timeout"), str) and settings.get("timeout").strip() else "24h"
    timeout_milliseconds = _parse_duration_milliseconds(timeout_text)
    if timeout_milliseconds <= 0:
        raise _error("invalid_settings", node_id, "approval timeout must be a duration such as 30m or 24h")
    decide = getattr(context, "decide_approval", None)
    if decide is not None:
        decision = decide({"nodeId": node_id, "summary": summary}) if callable(decide) else decide
        if decision == "approved":
            return {"approved": True, "decided_by": "person"}
        raise _error("approval_rejected", node_id, f"node {node_id} was not approved ({decision})")
    run_id = getattr(context, "run_id", DEFAULT_RUN_ID) or DEFAULT_RUN_ID
    clock = getattr(context, "clock", None)
    path = approval_file_path(getattr(context, "state_directory", None) or ".forge", run_id)
    entry = check_approval(path, node_id, clock)
    if entry is None:
        request_approval(path, run_id, node_id, channel, summary, inputs, timeout_milliseconds, clock)
    if entry is None or entry["status"] == "pending":
        raise _error("awaiting_approval", node_id, f"node {node_id} is waiting for approval")
    if entry["status"] != "approved":
        raise _error("approval_rejected", node_id, f"node {node_id} was not approved ({entry['status']})")
    return {"approved": True, "decided_by": entry.get("decided_by") or "person"}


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
# text.write and agent.task
# ---------------------------------------------------------------------------

def _run_text_write(settings, inputs, context, node_id):
    llm = getattr(context, "llm", None)
    if llm is None:
        raise _error("llm_not_configured", node_id, "this block needs a model client")
    prompt = str(settings.get("prompt", ""))
    if isinstance(inputs, dict) and inputs:
        prompt += "\n\nInput data:\n" + _canonical_item(inputs)
    request = LlmRequest(prompt=prompt, max_tokens=4096)
    if isinstance(settings.get("model"), str) and settings.get("model"):
        request.model = settings["model"]
    if isinstance(settings.get("system"), str) and settings.get("system"):
        request.system = settings["system"]
    try:
        response = llm.complete(request)
    except Exception as cause:
        raise _error("llm_failed", node_id, f"model call failed: {cause}") from cause
    if isinstance(response, str):
        text = response
    else:
        text = getattr(response, "text", "") or ""
    return {"text": text}
