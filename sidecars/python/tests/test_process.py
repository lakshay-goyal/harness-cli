"""Tests that start the real host with `python -m forge_sidecar` (R02, R07, R22, R23, R24, section 4.2)."""

import importlib.util
import json
import os
import pathlib
import select
import shutil
import signal
import subprocess
import sys
import time

import pytest

SIDECAR_FOLDER = pathlib.Path(__file__).resolve().parent.parent
HELLO_LINE = b'{"jsonrpc":"2.0","id":1,"method":"sidecar.hello","params":{"forge_version":"dev","protocol_version":1}}\n'
SHUTDOWN_LINE = b'{"jsonrpc":"2.0","id":2,"method":"sidecar.shutdown","params":{}}\n'
START_UP_SECONDS = 10.0
EXIT_SECONDS = 2.0


def start_sidecar(working_directory: pathlib.Path = SIDECAR_FOLDER, **popen_options) -> subprocess.Popen:
    """Starts the host the way S17 will: `<python> -m forge_sidecar` in the sidecar folder."""
    environment = dict(os.environ)
    environment.pop("PYTHONPATH", None)
    environment.pop("FORGE_LOG_LEVEL", None)
    options = {"stdin": subprocess.PIPE, "stdout": subprocess.PIPE, "stderr": subprocess.PIPE}
    options.update(popen_options)
    return subprocess.Popen(
        [sys.executable, "-m", "forge_sidecar"],
        cwd=working_directory,
        env=environment,
        **options,
    )


class ProcessLineReader:
    """Reads stdout lines of a child process with a timeout, so a broken host fails the test instead of hanging it."""

    def __init__(self, process: subprocess.Popen) -> None:
        self.process = process
        self.descriptor = process.stdout.fileno()
        self.buffer = b""

    def read_line(self, timeout_seconds: float) -> bytes:
        """Returns the next line without its newline, or fails the test."""
        deadline = time.monotonic() + timeout_seconds
        while b"\n" not in self.buffer:
            remaining = deadline - time.monotonic()
            ready, _, _ = select.select([self.descriptor], [], [], max(remaining, 0))
            if not ready:
                raise AssertionError(f"no stdout line within {timeout_seconds}s; stderr: {self.stderr_so_far()}")
            chunk = os.read(self.descriptor, 65536)
            if chunk == b"":
                raise AssertionError(f"stdout closed early; stderr: {self.stderr_so_far()}")
            self.buffer += chunk
        line, self.buffer = self.buffer.split(b"\n", 1)
        return line

    def read_rest(self) -> bytes:
        """Returns whatever stdout still holds after the process exited."""
        rest = self.buffer + self.process.stdout.read()
        self.buffer = b""
        return rest

    def stderr_so_far(self) -> str:
        """Kills the process and returns its stderr, for failure messages."""
        self.process.kill()
        return self.process.stderr.read().decode("utf-8", "replace")


def send(process: subprocess.Popen, line: bytes) -> None:
    """Writes one line to the host's stdin."""
    process.stdin.write(line)
    process.stdin.flush()


def stop_if_running(process: subprocess.Popen) -> None:
    """Kills a host a failed test left running."""
    if process.poll() is None:
        process.kill()
        process.wait()


# T28
def test_real_sidecar_answers_hello_and_shutdown_with_only_frames():
    process = start_sidecar()
    reader = ProcessLineReader(process)
    try:
        send(process, HELLO_LINE)
        hello_answer = json.loads(reader.read_line(START_UP_SECONDS))
        send(process, b"{not json\n")
        parse_error = json.loads(reader.read_line(EXIT_SECONDS))
        send(process, SHUTDOWN_LINE)
        shutdown_answer = json.loads(reader.read_line(EXIT_SECONDS))

        exit_code = process.wait(timeout=EXIT_SECONDS)
        rest_of_stdout = reader.read_rest()
        standard_error = process.stderr.read()
    finally:
        stop_if_running(process)

    sdk_installed = importlib.util.find_spec("claude_agent_sdk") is not None
    assert exit_code == 0
    assert hello_answer["id"] == 1
    assert hello_answer["result"]["protocol_version"] == 1
    assert hello_answer["result"]["language"] == "python"
    assert ("agent.run" in hello_answer["result"]["capabilities"]) is sdk_installed
    assert parse_error == {"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": "parse error"}}
    assert shutdown_answer == {"jsonrpc": "2.0", "id": 2, "result": {}}
    assert rest_of_stdout == b""
    if not sdk_installed:
        assert hello_answer["result"]["sdk_version"] == ""
        assert hello_answer["result"]["unavailable"] == {"code": "sdk_not_installed"}
        assert b"claude_agent_sdk" in standard_error


# T29
@pytest.mark.parametrize("ending", ["stdin closed", "SIGTERM", "SIGINT", "SIGTERM twice"])
def test_real_sidecar_exits_zero_when_stdin_closes(ending):
    process = start_sidecar()
    reader = ProcessLineReader(process)
    try:
        send(process, HELLO_LINE)
        reader.read_line(START_UP_SECONDS)

        if ending == "stdin closed":
            process.stdin.close()
        if ending in ("SIGTERM", "SIGTERM twice"):
            process.send_signal(signal.SIGTERM)
        if ending == "SIGTERM twice":
            process.send_signal(signal.SIGTERM)
        if ending == "SIGINT":
            process.send_signal(signal.SIGINT)
        exit_code = process.wait(timeout=EXIT_SECONDS)
        rest_of_stdout = reader.read_rest()
        standard_error = process.stderr.read()
    finally:
        stop_if_running(process)

    assert exit_code == 0, ending
    assert rest_of_stdout == b"", ending
    assert b"Traceback" not in standard_error, ending


@pytest.mark.parametrize("stop_signal", [signal.SIGTERM, signal.SIGINT])
def test_real_sidecar_exits_zero_when_signals_keep_coming_until_it_is_gone(stop_signal):
    # A signal at any moment of the shutdown, also the last one, must not end the process in another way.
    process = start_sidecar()
    reader = ProcessLineReader(process)
    try:
        send(process, HELLO_LINE)
        reader.read_line(START_UP_SECONDS)

        deadline = time.monotonic() + EXIT_SECONDS
        while process.poll() is None and time.monotonic() < deadline:
            process.send_signal(stop_signal)
            time.sleep(0.0005)
        exit_code = process.poll()
        standard_error = process.stderr.read() if exit_code is not None else b""
    finally:
        stop_if_running(process)

    assert exit_code == 0
    assert b"Traceback" not in standard_error


# T54
def test_real_sidecar_exits_one_when_start_up_fails():
    # The same host starts normally first, so exit 1 below comes from the failed start-up, not a missing package.
    healthy_process = start_sidecar()
    try:
        healthy_output, _ = healthy_process.communicate(HELLO_LINE, timeout=START_UP_SECONDS)
    finally:
        stop_if_running(healthy_process)
    # With stderr (fd 2) closed the stdout guard cannot point fd 1 at it, so start-up fails.
    broken_process = start_sidecar(stderr=None, preexec_fn=lambda: os.close(2))
    try:
        broken_output, _ = broken_process.communicate(HELLO_LINE, timeout=START_UP_SECONDS)
    finally:
        stop_if_running(broken_process)

    assert healthy_process.returncode == 0
    assert json.loads(healthy_output.splitlines()[0])["result"]["language"] == "python"
    assert broken_process.returncode == 1
    assert broken_output == b""


# T55
def test_real_sidecar_runs_from_a_folder_with_spaces(tmp_path):
    sidecar_home = tmp_path / "forge sidecar home" / "python"
    shutil.copytree(
        SIDECAR_FOLDER / "forge_sidecar",
        sidecar_home / "forge_sidecar",
        ignore=shutil.ignore_patterns("__pycache__"),
    )
    process = start_sidecar(sidecar_home)
    reader = ProcessLineReader(process)
    try:
        send(process, HELLO_LINE)
        hello_answer = json.loads(reader.read_line(START_UP_SECONDS))
        send(process, SHUTDOWN_LINE)
        shutdown_answer = json.loads(reader.read_line(EXIT_SECONDS))
        exit_code = process.wait(timeout=EXIT_SECONDS)
    finally:
        stop_if_running(process)

    assert hello_answer["result"]["language"] == "python"
    assert shutdown_answer == {"jsonrpc": "2.0", "id": 2, "result": {}}
    assert exit_code == 0
