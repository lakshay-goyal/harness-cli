"""Tests for the file-descriptor-level stdout guard (R02, D12)."""

import json
import pathlib
import subprocess
import sys
import textwrap

SIDECAR_FOLDER = pathlib.Path(__file__).resolve().parent.parent


# T05
def test_stdio_guard_sends_print_and_fd1_writes_to_stderr():
    child_program = textwrap.dedent(
        """
        import os, subprocess, sys
        from forge_sidecar.stdio_guard import install_stdio_guard
        private_stdout = install_stdio_guard()
        print("hi from print")
        sys.stdout.flush()
        os.write(1, b"hi from fd one\\n")
        subprocess.run([sys.executable, "-c", "print('hi from a child process')"], check=True)
        os.write(private_stdout, b'{"jsonrpc":"2.0","method":"agent.event","params":{}}\\n')
        """
    )

    completed = subprocess.run(
        [sys.executable, "-c", child_program],
        cwd=SIDECAR_FOLDER,
        capture_output=True,
        timeout=20,
    )

    assert completed.returncode == 0, completed.stderr.decode("utf-8", "replace")
    assert completed.stdout == b'{"jsonrpc":"2.0","method":"agent.event","params":{}}\n'
    assert json.loads(completed.stdout)["method"] == "agent.event"
    assert b"hi from print" in completed.stderr
    assert b"hi from fd one" in completed.stderr
    assert b"hi from a child process" in completed.stderr
