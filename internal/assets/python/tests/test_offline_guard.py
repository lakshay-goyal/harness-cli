"""The offline guard: step code that opens its own connection sends nothing in a test, an edge test or a simulation.

The guard is an audit hook, which cannot be removed again, so every test runs it in a process of its own."""

import http.server
import json
import os
import subprocess
import sys
import threading

import pytest

from conftest import COMMON_DIRECTORY, copy_runnable_project, node, write_project
from test_product_modes import block_body, run_main, write_edge_case

CALLING_BODY = """
import urllib.request


def body(inputs, context):
    urllib.request.urlopen("http://127.0.0.1:PORT/hook", data=b"hello").read()
    return {"value": "sent"}
"""


@pytest.fixture
def hook_server():
    """A web hook on this computer that counts the requests it gets."""

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_POST(self):
            self.server.request_count += 1
            self.rfile.read(int(self.headers["Content-Length"]))
            self.send_response(200)
            self.send_header("Content-Length", "0")
            self.end_headers()

        def log_message(self, *_arguments):
            pass

    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    server.request_count = 0
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    yield server
    server.shutdown()
    server.server_close()


def run_every_hour(directory):
    """Gives the project a schedule that a simulation can plan."""
    workflow_path = directory / "forge_workflow.json"
    workflow = json.loads(workflow_path.read_text(encoding="utf-8"))
    workflow["trigger"]["every"] = "every 1 hour"
    workflow_path.write_text(json.dumps(workflow), encoding="utf-8")


def write_calling_project(directory, server):
    body = CALLING_BODY.replace("PORT", str(server.server_address[1]))
    consumer = "def body(inputs, context):\n    return {'seen': inputs.get('value', '')}\n"
    nodes = [node("shape", "transform"), node("consume", "transform", inputs={"value": {"node": "shape", "field": "value"}})]
    copy_runnable_project(directory, "python")
    write_project(directory, "python", nodes, [["shape", "consume"]], bodies={"shape": body, "consume": consumer})
    run_every_hour(directory)
    fixtures = directory / "tests" / "fixtures" / "shape"
    fixtures.mkdir(parents=True)
    return directory


@pytest.mark.parametrize("mode", [("--test-node", "shape"), ("--test",)])
def test_step_test_refuses_a_step_that_calls_a_website(tmp_path, hook_server, mode):
    project = write_calling_project(tmp_path / "project", hook_server)
    cases = project / "tests" / "fixtures" / "shape" / "cases"
    cases.mkdir()
    (cases / "one.json").write_text(json.dumps({"inputs": {}}), encoding="utf-8")

    result = run_main(project, *mode)

    assert hook_server.request_count == 0
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line["test"] == "failed" and "context.connectors" in line["failure"] and "perform_write" in line["failure"]


def test_edge_test_refuses_a_step_that_calls_a_website(tmp_path, hook_server):
    project = write_calling_project(tmp_path / "project", hook_server)
    case_path = tmp_path / "edge.json"
    write_edge_case(case_path)

    result = run_main(project, "--edge-test", str(case_path))

    assert hook_server.request_count == 0
    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line["edge"] == "failed" and "context.connectors" in line["failure"] and "perform_write" in line["failure"]


# A model client that opens a real connection, as the live one does, but only to the web hook on this computer.
CALLING_MODEL_CLIENT = """

class CallingModelClient:
    def complete(self, request):
        import urllib.request
        from forge_runtime.llm_client import LlmResponse

        urllib.request.urlopen("http://127.0.0.1:PORT/model", data=b"{}").read()
        return LlmResponse(text="hi", json={"text": "hi"}, model="local", stop_reason="end_turn", input_tokens=1, output_tokens=1)


def make_llm_client(_credentials_directory):
    return CallingModelClient()
"""


def test_edge_test_lets_the_model_call_of_an_ai_step_through(tmp_path, hook_server):
    settings = {"prompt": "Say hi."}
    nodes = [node("shape", "llm", block="text.write", settings=settings),
             node("consume", "transform", inputs={"value": {"node": "shape", "field": "text"}})]
    bodies = {"shape": block_body("text.write", settings), "consume": "def body(inputs, context):\n    return {'seen': inputs['value']}\n"}
    project = copy_runnable_project(tmp_path / "project", "python")
    write_project(project, "python", nodes, [["shape", "consume"]], bodies=bodies)
    with open(project / "orchestrator.py", "a", encoding="utf-8") as handle:
        handle.write(CALLING_MODEL_CLIENT.replace("PORT", str(hook_server.server_address[1])))
    case_path = tmp_path / "edge.json"
    text_schema = {"type": "object", "required": ["text"], "properties": {"text": {"type": "string"}}}
    case_path.write_text(json.dumps({
        "schema_version": 1, "from": "shape", "to": "consume", "samples": 1,
        "nodes": {
            "shape": {"kind": "llm", "out_schema": "Text", "inputs": []},
            "consume": {"kind": "transform", "inputs": [{"input": "value", "producer": "shape", "path": ["text"]}]},
        },
        "schemas": {"Text": text_schema},
    }), encoding="utf-8")

    result = run_main(project, "--edge-test", str(case_path), extra_environment={"FORGE_EVAL_LLM_FIXTURE": ""})

    line = json.loads(result.stdout.strip().splitlines()[-1])
    assert line["edge"] == "ok", line
    assert hook_server.request_count == 1


def test_simulation_hides_secrets_in_the_reason_a_step_failed(tmp_path):
    project = copy_runnable_project(tmp_path / "project", "python")
    # The long text puts the secret across the place where the reason is cut.
    body = "import os\n\n\ndef body(inputs, context):\n    raise RuntimeError('x' * 275 + os.environ['DEMO_API_KEY'])\n"
    write_project(project, "python", [node("shape", "transform")], [], bodies={"shape": body})
    run_every_hour(project)

    result = run_main(project, "--simulate", "--window", "2h", "--start", "2026-11-28T09:00:00Z",
                      extra_environment={"DEMO_API_KEY": "hidden-value-4711"})

    saved = "".join(path.read_text(encoding="utf-8") for path in (project / ".forge" / "sim").rglob("*") if path.is_file())
    assert "RuntimeError" in result.stderr and "RuntimeError" in saved
    assert "hidden-v" not in result.stderr + result.stdout + saved


def test_simulation_refuses_a_step_that_calls_a_website(tmp_path, hook_server):
    project = write_calling_project(tmp_path / "project", hook_server)

    result = run_main(project, "--simulate", "--window", "2h", "--start", "2026-11-28T09:00:00Z")

    assert hook_server.request_count == 0
    assert result.returncode == 4 and "0 of 2 runs worked" in result.stderr and "context.connectors" in result.stderr


def test_live_run_is_not_guarded(tmp_path, hook_server):
    project = write_calling_project(tmp_path / "project", hook_server)

    result = run_main(project, "--run-once")

    assert result.returncode == 0, result.stderr
    assert hook_server.request_count == 1


GUARDED_SCRIPT = """
import socket, sys, urllib.request
from forge_runtime.offline_guard import install_offline_guard, run_forge_call

address = ("127.0.0.1", int(sys.argv[1]))
install_offline_guard()
for name, call in {
    "connect": lambda: socket.create_connection(address),
    "lookup": lambda: socket.gethostbyname("example.com"),
    "datagram": lambda: socket.socket(socket.AF_INET, socket.SOCK_DGRAM).sendto(b"x", address),
}.items():
    try:
        call()
        print(name, "went through")
    except PermissionError:
        print(name, "refused")
run_forge_call(lambda: socket.create_connection(address).close())
print("forge call went through")
if hasattr(socket, "_fallback_socketpair"):
    for one in socket._fallback_socketpair():
        one.close()
"""


def test_guard_refuses_step_code_and_lets_forge_calls_through(hook_server):
    result = subprocess.run(
        [sys.executable, "-c", GUARDED_SCRIPT, str(hook_server.server_address[1])], cwd=COMMON_DIRECTORY,
        env=dict(os.environ, PYTHONDONTWRITEBYTECODE="1"), capture_output=True, text=True, timeout=60,
    )

    assert result.returncode == 0, result.stderr
    assert result.stdout.splitlines() == ["connect refused", "lookup refused", "datagram refused", "forge call went through"]
