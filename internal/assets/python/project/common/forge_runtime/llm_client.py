"""The LLM client: Anthropic's Messages API through OpenRouter, with the key `forge login` saved.

It uses only the standard library (urllib), so the python export needs no SDK for llm nodes. Bodies call
context.llm.complete(LlmRequest(prompt=..., max_tokens=...)) and get an LlmResponse back.
"""

import dataclasses
import datetime
import json
import os
import re
import socket
import urllib.error
import urllib.request

from .errors import (
    ConnectorError,
    ConnectorTimeoutError,
    LlmConfigurationError,
    LlmOutputError,
    LlmRequestError,
    MalformedResponseError,
)
from .retry import parse_retry_after_seconds

DEFAULT_LLM_MODEL = "claude-opus-5-5"
OPENROUTER_BASE_URL = "https://openrouter.ai/api"
OPENROUTER_OPENAI_BASE_URL = "https://openrouter.ai/api/v1"
CREDENTIALS_FILE_NAME = "credentials.json"
NOT_LOGGED_IN_MESSAGE = "live mode needs your OpenRouter API key: run `forge login` in the project folder"
ANTHROPIC_CONNECTOR_NAME = "anthropic"
ANTHROPIC_OPERATION_NAME = "messages.create"
_ANTHROPIC_VERSION = "2023-06-01"
_DEFAULT_TIMEOUT_SECONDS = 600
_STOP_REASONS_THAT_FAIL_CLOSED = ("refusal", "max_tokens")
_SNAPSHOT_DATE_PATTERN = re.compile(r"^\d{8}$")
_VERSION_NUMBER_PATTERN = re.compile(r"^\d+$")


@dataclasses.dataclass
class LlmRequest:
    """One question to the model. output_schema is a JSON Schema whose root is an object with
    additionalProperties false; when it is given the answer is parsed into LlmResponse.json."""

    prompt: str
    max_tokens: int
    system: str | None = None
    model: str | None = None
    output_schema: dict | None = None


@dataclasses.dataclass
class LlmResponse:
    """The model's answer. text joins the text blocks with newlines; json is set only with an output_schema."""

    text: str
    json: object
    model: str
    stop_reason: str
    input_tokens: int
    output_tokens: int


def credentials_directory(state_directory, environment):
    """The folder that holds credentials.json: FORGE_CREDENTIALS_DIR when set, else the state folder."""
    return environment.get("FORGE_CREDENTIALS_DIR") or state_directory


def read_saved_openrouter_api_key(forge_directory):
    """Returns the key saved in <forge_directory>/credentials.json, or raises LlmConfigurationError."""
    try:
        with open(os.path.join(forge_directory, CREDENTIALS_FILE_NAME), encoding="utf-8") as handle:
            credentials = json.load(handle)
    except (OSError, ValueError) as cause:
        raise LlmConfigurationError("missing_api_key", NOT_LOGGED_IN_MESSAGE) from cause
    if not isinstance(credentials, dict) or credentials.get("schema_version") != 1:
        raise LlmConfigurationError("missing_api_key", NOT_LOGGED_IN_MESSAGE)
    api_key = credentials.get("openrouter_api_key")
    if not isinstance(api_key, str) or api_key.strip() == "":
        raise LlmConfigurationError("missing_api_key", NOT_LOGGED_IN_MESSAGE)
    return api_key


def to_openrouter_model(model):
    """Turns a Forge model id into an OpenRouter id: claude-opus-5-5 becomes anthropic/claude-opus-5.5."""
    trimmed_model = model.strip()
    if trimmed_model == "" or "/" in trimmed_model or not trimmed_model.startswith("claude-"):
        return trimmed_model
    return "anthropic/" + _dotted_version(trimmed_model)


def _dotted_version(model):
    parts = model.split("-")
    if _SNAPSHOT_DATE_PATTERN.match(parts[-1]):
        parts = parts[:-1]
    if len(parts) < 3:
        return "-".join(parts)
    major_version = parts[-2]
    minor_version = parts[-1]
    if not _VERSION_NUMBER_PATTERN.match(major_version) or not _VERSION_NUMBER_PATTERN.match(minor_version):
        return "-".join(parts)
    return "-".join(parts[:-2]) + f"-{major_version}.{minor_version}"


def require_valid_request(request):
    """Raises LlmRequestError for a blank prompt, a bad max_tokens or an output schema that is not a closed object."""
    if not isinstance(request.prompt, str) or request.prompt.strip() == "":
        raise LlmRequestError("prompt", "must not be blank")
    if isinstance(request.max_tokens, bool) or not isinstance(request.max_tokens, int) or request.max_tokens <= 0:
        raise LlmRequestError("max_tokens", "must be a positive integer")
    schema = request.output_schema
    if schema is not None and (schema.get("type") != "object" or schema.get("additionalProperties") is not False):
        raise LlmRequestError("output_schema", 'the root must be type "object" with additionalProperties false')


def parse_json_object(text, connector=ANTHROPIC_CONNECTOR_NAME, operation=ANTHROPIC_OPERATION_NAME):
    """Parses the model's text as one JSON object, or raises MalformedResponseError."""
    if text is None:
        raise MalformedResponseError(connector, operation, "output has no text block")
    try:
        parsed = json.loads(text)
    except ValueError as cause:
        raise MalformedResponseError(connector, operation, "output is not valid JSON") from cause
    if not isinstance(parsed, dict):
        raise MalformedResponseError(connector, operation, "output is not a JSON object")
    return parsed


class OpenRouterLlmClient:
    """Sends a request to OpenRouter's Anthropic-compatible /v1/messages endpoint."""

    def __init__(self, api_key, timeout_seconds=_DEFAULT_TIMEOUT_SECONDS, send=None):
        self.api_key = api_key
        self.timeout_seconds = timeout_seconds
        self.send = send or _send_with_urllib

    def complete(self, request):
        require_valid_request(request)
        body = _build_create_parameters(request)
        message = self.send(OPENROUTER_BASE_URL + "/v1/messages", self._headers(), body, self.timeout_seconds)
        stop_reason = message.get("stop_reason") or ""
        if stop_reason in _STOP_REASONS_THAT_FAIL_CLOSED:
            raise LlmOutputError(stop_reason, stop_reason)
        text_blocks = [block["text"] for block in message.get("content", []) if block.get("type") == "text"]
        parsed = None
        if request.output_schema is not None:
            parsed = parse_json_object(text_blocks[0] if text_blocks else None)
        usage = message.get("usage", {})
        return LlmResponse(
            text="\n".join(text_blocks),
            json=parsed,
            model=message.get("model", ""),
            stop_reason=stop_reason,
            input_tokens=usage.get("input_tokens", 0),
            output_tokens=usage.get("output_tokens", 0),
        )

    def _headers(self):
        return {
            "authorization": f"Bearer {self.api_key}",
            "anthropic-version": _ANTHROPIC_VERSION,
            "content-type": "application/json",
        }


def _build_create_parameters(request):
    parameters = {
        "model": to_openrouter_model(request.model or DEFAULT_LLM_MODEL),
        "max_tokens": request.max_tokens,
        "messages": [{"role": "user", "content": request.prompt}],
    }
    if request.system is not None:
        parameters["system"] = request.system
    if request.output_schema is not None:
        parameters["output_config"] = {"format": {"type": "json_schema", "schema": request.output_schema}}
    return parameters


def _send_with_urllib(url, headers, body, timeout_seconds):
    data = json.dumps(body).encode("utf-8")
    http_request = urllib.request.Request(url, data=data, headers=headers, method="POST")
    try:
        with urllib.request.urlopen(http_request, timeout=timeout_seconds) as response:
            return json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as error:
        retry_after = parse_retry_after_seconds(error.headers.get("retry-after"), _utc_now())
        raise ConnectorError(ANTHROPIC_CONNECTOR_NAME, ANTHROPIC_OPERATION_NAME, error.code, retry_after) from None
    except (socket.timeout, TimeoutError) as error:
        raise ConnectorTimeoutError(ANTHROPIC_CONNECTOR_NAME, ANTHROPIC_OPERATION_NAME) from error
    except urllib.error.URLError as error:
        if isinstance(error.reason, (socket.timeout, TimeoutError)):
            raise ConnectorTimeoutError(ANTHROPIC_CONNECTOR_NAME, ANTHROPIC_OPERATION_NAME) from error
        raise
    except ValueError as error:
        raise MalformedResponseError(ANTHROPIC_CONNECTOR_NAME, ANTHROPIC_OPERATION_NAME, "body is not JSON") from error


def _utc_now():
    return datetime.datetime.now(datetime.timezone.utc)


class LazyLlmClient:
    """Builds the real client on the first complete(), so a run whose nodes never call a model needs no key."""

    def __init__(self, build_client):
        self.build_client = build_client
        self.client = None

    def complete(self, request):
        if self.client is None:
            self.client = self.build_client()
        return self.client.complete(request)


class CountingLlmClient:
    """Passes every request on and counts the model calls and their tokens, so one node's span can report them."""

    def __init__(self, client):
        self.client = client
        self.calls = 0
        self.tokens = 0
        self.model_calls = []  # the same tokens, one entry per model, so Forge can price them

    def complete(self, request):
        # The call is counted before it runs: a call that fails may still have cost money.
        self.calls += 1
        model_call = self._model_call_of(request.model or DEFAULT_LLM_MODEL)
        response = self.client.complete(request)
        self.tokens += response.input_tokens + response.output_tokens
        model_call["input_tokens"] += response.input_tokens
        model_call["output_tokens"] += response.output_tokens
        return response

    def _model_call_of(self, model):
        for model_call in self.model_calls:
            if model_call["model"] == model:
                return model_call
        new_call = {"model": model, "input_tokens": 0, "output_tokens": 0}
        self.model_calls.append(new_call)
        return new_call
