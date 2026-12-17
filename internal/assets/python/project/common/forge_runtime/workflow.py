"""Loads and checks forge_workflow.json, the node bodies and the prompt files of an exported project.

forge_workflow.json is written by `forge build`:
{"schema_version": 1, "framework": "python", "spec_id": ..., "spec_hash": <64 hex>, "version": ..., "trigger": {...},
 "order": [node ids in run order], "edges": [[from, to], ...], "schemas": {name: JSON Schema},
 "notify_target": "slack:#ops" or "", "nodes": [node definitions in run order]}
A node definition has the same fields as the TypeScript runtime's NodeDefinition.
"""

import dataclasses
import importlib.util
import json
import os
import re
import sys

from .errors import ProjectCheckError

WORKFLOW_FILE_NAME = "forge_workflow.json"
NODES_FOLDER = "nodes"
BODY_FILE_SUFFIX = "_body.py"
BODY_KINDS = ("llm", "agent", "transform", "check", "branch")
_SPEC_HASH_PATTERN = re.compile(r"^[0-9a-f]{64}$")
_WORKFLOW_SCHEMA_VERSION = 1


@dataclasses.dataclass
class Workflow:
    """The compiled workflow an exported project runs."""

    framework: str
    spec_id: str
    spec_hash: str
    version: str
    trigger: dict
    order: list
    edges: list
    schemas: dict
    notify_target: str
    secrets: list
    nodes: dict


def load_workflow(project_directory):
    """Reads forge_workflow.json, or raises ProjectCheckError."""
    path = os.path.join(project_directory, WORKFLOW_FILE_NAME)
    try:
        with open(path, encoding="utf-8") as handle:
            stored = json.load(handle)
    except (OSError, ValueError) as cause:
        raise ProjectCheckError(f"cannot read {WORKFLOW_FILE_NAME}: {cause}") from cause
    if not isinstance(stored, dict) or stored.get("schema_version") != _WORKFLOW_SCHEMA_VERSION:
        raise ProjectCheckError(f"{WORKFLOW_FILE_NAME} must be an object with schema_version 1")
    return Workflow(
        framework=str(stored.get("framework", "")),
        spec_id=str(stored.get("spec_id", "")),
        spec_hash=str(stored.get("spec_hash", "")),
        version=str(stored.get("version", "")),
        trigger=stored.get("trigger") or {},
        order=list(stored.get("order") or []),
        edges=[list(edge) for edge in stored.get("edges") or []],
        schemas=stored.get("schemas") or {},
        notify_target=str(stored.get("notify_target") or ""),
        secrets=list(stored.get("secrets") or []),
        nodes=_nodes_by_id(stored.get("nodes") or []),
    )


def _nodes_by_id(definitions):
    nodes = {}
    for definition in definitions:
        node_id = definition.get("id") if isinstance(definition, dict) else None
        if not isinstance(node_id, str) or node_id in nodes:
            raise ProjectCheckError(f"{WORKFLOW_FILE_NAME} has a node without an id, or the same id twice")
        nodes[node_id] = definition
    return nodes


def check_workflow(workflow, framework):
    """Raises ProjectCheckError unless the workflow is for this framework, its hash is 64 lowercase hex, the run order
    lists every node once and every edge names known nodes."""
    if workflow.framework != framework:
        raise ProjectCheckError(f"{WORKFLOW_FILE_NAME} is for {workflow.framework!r}, but this project runs {framework!r}")
    if _SPEC_HASH_PATTERN.match(workflow.spec_hash) is None:
        raise ProjectCheckError("the workflow spec hash is not 64 lowercase hex characters")
    if not workflow.version.strip():
        raise ProjectCheckError("the workflow version is blank")
    if len(set(workflow.order)) != len(workflow.order) or set(workflow.order) != set(workflow.nodes):
        raise ProjectCheckError("the run order must list every node exactly once")
    for edge in workflow.edges:
        if len(edge) != 2 or edge[0] not in workflow.nodes or edge[1] not in workflow.nodes:
            raise ProjectCheckError(f"edge {edge} names an unknown node")


def body_function_name(kind):
    """An llm node's body file defines build_prompt; every other body file defines body."""
    if kind == "llm":
        return "build_prompt"
    return "body"


def load_node_bodies(workflow, project_directory):
    """Imports nodes/<id>_body.py of every node that has a body (or a block) and returns {node id: function}."""
    bodies = {}
    for node_id in workflow.order:
        definition = workflow.nodes[node_id]
        kind = definition.get("kind")
        is_block = bool(definition.get("block"))
        if kind not in BODY_KINDS and not is_block:
            continue
        module = _import_body_module(project_directory, node_id)
        function_name = "body" if is_block else body_function_name(kind)
        function = getattr(module, function_name, None)
        if not callable(function):
            raise ProjectCheckError(f"{NODES_FOLDER}/{node_id}{BODY_FILE_SUFFIX} must define {function_name}")
        bodies[node_id] = function
    return bodies


def _import_body_module(project_directory, node_id):
    path = os.path.join(project_directory, NODES_FOLDER, node_id + BODY_FILE_SUFFIX)
    if not os.path.isfile(path):
        raise ProjectCheckError(f"{NODES_FOLDER}/{node_id}{BODY_FILE_SUFFIX} is missing")
    module_name = f"{NODES_FOLDER}.{node_id}_body"
    specification = importlib.util.spec_from_file_location(module_name, path)
    module = importlib.util.module_from_spec(specification)
    sys.modules[module_name] = module
    try:
        specification.loader.exec_module(module)
    except Exception as cause:
        del sys.modules[module_name]
        raise ProjectCheckError(f"{NODES_FOLDER}/{node_id}{BODY_FILE_SUFFIX} cannot be loaded: {cause}") from cause
    return module


def prompt_file_of(definition):
    """The prompt file of an llm node, relative to the project folder."""
    return definition.get("prompt_file") or f"prompts/{definition['id']}.md"


def require_prompt_files(workflow, project_directory):
    """Raises ProjectCheckError when an llm node's prompt file is missing."""
    for node_id in workflow.order:
        definition = workflow.nodes[node_id]
        if definition.get("kind") != "llm" or definition.get("block"):
            continue
        if not os.path.isfile(os.path.join(project_directory, prompt_file_of(definition))):
            raise ProjectCheckError(f"{prompt_file_of(definition)} is missing")
