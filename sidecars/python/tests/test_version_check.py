"""Tests for the old-Python refusal (R24, D22)."""

import ast
import pathlib
import subprocess
import sys
import textwrap

import pytest

from forge_sidecar.version_check import is_supported_python

SIDECAR_FOLDER = pathlib.Path(__file__).resolve().parent.parent
PACKAGE_FOLDER = SIDECAR_FOLDER / "forge_sidecar"


# T01
@pytest.mark.parametrize(
    "version_info, expected",
    [
        ((3, 10, 14), False),
        ((2, 7, 18), False),
        ((3, 11, 0), True),
        ((3, 14, 6), True),
    ],
)
def test_is_supported_python_accepts_3_11_and_later(version_info, expected):
    supported = is_supported_python(version_info)

    assert supported is expected


# T31
def test_main_module_refuses_an_old_python_without_touching_stdout():
    # The version check runs before anything else, so it must parse on old interpreters (no match, no walrus).
    for file_name in ("__main__.py", "version_check.py"):
        source = (PACKAGE_FOLDER / file_name).read_text(encoding="utf-8")
        ast.parse(source, filename=file_name, feature_version=(3, 7))
    pretend_old_python = textwrap.dedent(
        """
        import collections, runpy, sys
        VersionInfo = collections.namedtuple("VersionInfo", "major minor micro releaselevel serial")
        sys.version_info = VersionInfo(3, 10, 14, "final", 0)
        runpy.run_module("forge_sidecar", run_name="__main__", alter_sys=True)
        """
    )

    completed = subprocess.run(
        [sys.executable, "-c", pretend_old_python],
        cwd=SIDECAR_FOLDER,
        capture_output=True,
        timeout=20,
    )

    assert completed.returncode == 1
    assert completed.stdout == b""
    assert b"forge-sidecar: Python >= 3.11 is required, found 3.10" in completed.stderr
