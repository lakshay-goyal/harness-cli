"""Keeps every finished step's output in runs/<run-id>/outputs/<node>.json, so a stopped run goes on from there.

run.json holds the SHA-256 of each file; a file that changed after the run wrote it is refused.
"""

import hashlib
import json
import os

from .errors import WorkflowError
from .files import compact_json, write_text_file_atomically
from .tracing import run_output_path


def save_step_output(state_directory, run_id, node_id, output):
    """Writes one step's output and returns the stored value and the SHA-256 of its bytes."""
    try:
        text = compact_json(output)
    except (TypeError, ValueError, RecursionError) as cause:
        raise WorkflowError("bad_output_shape", node_id, f"node {node_id} gave an output that cannot be written as JSON") from cause
    write_text_file_atomically(run_output_path(state_directory, run_id, node_id), text)
    return {"output": json.loads(text), "hash": hashlib.sha256(text.encode("utf-8")).hexdigest()}


def load_step_outputs(state_directory, run_id, output_hashes):
    """Reads finished step outputs; a missing file is left out, a changed file raises output_file_edited."""
    saved = {}
    for node_id, expected_hash in (output_hashes or {}).items():
        path = run_output_path(state_directory, run_id, node_id)
        if not os.path.exists(path):
            continue
        with open(path, "rb") as handle:
            content = handle.read()
        if hashlib.sha256(content).hexdigest() != expected_hash:
            raise WorkflowError(
                "output_file_edited", node_id,
                f"runs/{run_id}/outputs/{node_id}.json was changed after the run wrote it; "
                "delete the file to run the step again, or start a new run",
            )
        saved[node_id] = {"output": json.loads(content.decode("utf-8")), "hash": expected_hash}
    return saved
