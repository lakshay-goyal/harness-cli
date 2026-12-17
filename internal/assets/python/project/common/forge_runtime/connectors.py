"""Connectors: the MCP servers a workflow reads from and writes to.

connectors.json says how to start each one, the same file the TypeScript project uses. It is read from the export
folder when the user put one there, else from the Forge project folder (FORGE_PROJECT_DIR), where the TypeScript
project keeps it, so one file serves both runtimes:
{"schema_version": 1, "connectors": {"gmail": {"command": "npx", "args": ["-y", "some-gmail-mcp-server"]}}}

A connector client has a `name` and `call(operation, input, idempotency_key=None)`. The MCP client starts the
server for each call and stops it after, which keeps the runtime synchronous and needs no background loop.
"""

import asyncio
import importlib
import json
import os

from .errors import (
    ConnectorCallError,
    ConnectorConfigurationError,
    ConnectorError,
    ConnectorTimeoutError,
    MalformedResponseError,
    WorkflowError,
)
from .files import is_blank_text, is_json_value

CONNECTORS_FILE_NAME = "connectors.json"
PROJECT_DIRECTORY_ENVIRONMENT_NAME = "FORGE_PROJECT_DIR"
_REGISTRY_ERROR_NODE = "connectors"
_MCP_PACKAGE = "mcp"
_MCP_MISSING_MESSAGE = "live mode needs the Python package mcp; run .venv/bin/python -m pip install -r requirements.txt"
_MALFORMED_REASON = "connector returned a malformed result"


class ConnectorRegistry:
    """Starts each connector the first time a node asks for it.

    client_factory(name, command, args) builds a client; it defaults to the MCP client. Tests pass a fake.
    """

    def __init__(self, project_directory, client_factory=None):
        self.project_directory = project_directory
        self.client_factory = client_factory or McpConnector
        self.started_clients = {}
        self.starts = None

    def get(self, name):
        started = self.started_clients.get(name)
        if started is not None:
            return started
        if self.starts is None:
            self.starts = _read_connector_starts(self.project_directory)
        command, args = _require_connector_start(self.starts, name)
        client = self.client_factory(name, command, args)
        self.started_clients[name] = client
        return client

    def close_all(self):
        for client in self.started_clients.values():
            close = getattr(client, "close", None)
            if close is not None:
                close()


def connectors_file_path(project_directory, environment=None):
    """The connectors.json to read: the export folder's own, else the Forge project folder's, else the export's path."""
    environment = os.environ if environment is None else environment
    own_path = os.path.join(project_directory, CONNECTORS_FILE_NAME)
    if os.path.isfile(own_path):
        return own_path
    forge_project_directory = environment.get(PROJECT_DIRECTORY_ENVIRONMENT_NAME, "")
    if is_blank_text(forge_project_directory):
        return own_path
    project_path = os.path.join(forge_project_directory, CONNECTORS_FILE_NAME)
    if os.path.isfile(project_path):
        return project_path
    return own_path


def _read_connector_starts(project_directory):
    path = connectors_file_path(project_directory)
    try:
        with open(path, encoding="utf-8") as handle:
            parsed = json.load(handle)
    except (OSError, ValueError) as cause:
        raise WorkflowError(
            "connector_not_configured",
            _REGISTRY_ERROR_NODE,
            f"cannot read {CONNECTORS_FILE_NAME}; copy connectors.example.json and fill it in",
        ) from cause
    if not isinstance(parsed, dict) or parsed.get("schema_version") != 1 or not isinstance(parsed.get("connectors"), dict):
        raise WorkflowError(
            "connector_not_configured",
            _REGISTRY_ERROR_NODE,
            f"{CONNECTORS_FILE_NAME} must hold schema_version 1 and a connectors object",
        )
    return parsed["connectors"]


def _require_connector_start(starts, name):
    start = starts.get(name)
    if not isinstance(start, dict) or not isinstance(start.get("command"), str) or not isinstance(start.get("args"), list):
        raise WorkflowError(
            "connector_not_configured", _REGISTRY_ERROR_NODE, f"connector {name} has no command in {CONNECTORS_FILE_NAME}"
        )
    return start["command"], [str(argument) for argument in start["args"]]


def to_runtime_error(error):
    """Turns a ConnectorCallError into the error retry understands: ConnectorError, ConnectorTimeoutError or
    MalformedResponseError. Any other error is returned unchanged."""
    if not isinstance(error, ConnectorCallError):
        return error
    if error.kind == "status":
        return ConnectorError(error.connector, error.operation, error.status or 0, error.retry_after_seconds)
    if error.kind == "timeout":
        return ConnectorTimeoutError(error.connector, error.operation)
    if error.kind == "malformed":
        return MalformedResponseError(error.connector, error.operation, _MALFORMED_REASON)
    return error


def call_mapped(operation):
    """Calls operation() and raises connector failures as runtime errors (see to_runtime_error)."""
    try:
        return operation()
    except ConnectorCallError as error:
        mapped = to_runtime_error(error)
        if mapped is error:
            raise
        raise mapped from error


class McpConnector:
    """Calls one tool of an MCP server over stdio. The mcp package is imported only when a connector starts."""

    def __init__(self, name, command, args):
        if is_blank_text(command):
            raise ConnectorConfigurationError("invalid_command", f"connector {name}: the MCP server command is blank")
        self.name = name
        self.command = command
        self.args = args
        self.mcp = _import_mcp()

    def call(self, operation, input, idempotency_key=None):
        if not isinstance(input, dict) or not is_json_value(input):
            raise ConnectorCallError(self.name, operation, "invalid_input")
        result = asyncio.run(self._call_tool(operation, input))
        if getattr(result, "isError", False):
            raise ConnectorCallError(self.name, operation, "tool_error")
        return result.model_dump(mode="json", by_alias=True, exclude_none=True)

    async def _call_tool(self, operation, arguments):
        stdio = importlib.import_module("mcp.client.stdio")
        parameters = self.mcp.StdioServerParameters(command=self.command, args=self.args)
        async with stdio.stdio_client(parameters) as (read_stream, write_stream):
            async with self.mcp.ClientSession(read_stream, write_stream) as session:
                await session.initialize()
                return await session.call_tool(operation, arguments)

    def close(self):
        return None


def _import_mcp():
    try:
        return importlib.import_module(_MCP_PACKAGE)
    except ImportError as cause:
        raise ConnectorConfigurationError("sdk_missing", _MCP_MISSING_MESSAGE) from cause
