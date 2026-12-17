"""The short real start: it says yes only when every package has its version and imports, and it never opens the network."""

import shutil
import subprocess
import venv
from pathlib import Path

import pytest

START_SCRIPT = (Path(__file__).resolve().parent.parent / "environment_start.py").read_text(encoding="utf-8")


@pytest.fixture
def environment(tmp_path):
    """A real, empty virtual environment, and a function that writes one package into it."""
    directory = tmp_path / "environment"
    venv.create(directory, with_pip=False, symlinks=True)
    site_packages = next(directory.glob("lib/python*/site-packages"), directory / "Lib" / "site-packages")

    def add_package(name, version, code, requires=()):
        (site_packages / name).mkdir()
        (site_packages / name / "__init__.py").write_text(code, encoding="utf-8")
        information = site_packages / f"{name}-{version}.dist-info"
        information.mkdir()
        requirements = "".join(f"Requires-Dist: {requirement}\n" for requirement in requires)
        (information / "METADATA").write_text(f"Metadata-Version: 2.1\nName: {name}\nVersion: {version}\n{requirements}", encoding="utf-8")
        (information / "RECORD").write_text(f"{name}/__init__.py,,\n", encoding="utf-8")

    program = next(path for path in (directory / "bin" / "python", directory / "Scripts" / "python.exe") if path.exists())
    return program, add_package


def start(program, *packages):
    result = subprocess.run([str(program), "-I", "-c", START_SCRIPT, *packages], capture_output=True, text=True, timeout=60, check=False)
    return result.returncode, result.stdout, result.stderr.strip().splitlines()


def test_a_package_with_its_version_that_imports_is_ready(environment):
    program, add_package = environment
    add_package("demo", "1.2.3", "")

    for wanted in ("demo==1.2.3:demo", "demo:demo", "demo==1.2.3"):
        exit_code, output, errors = start(program, wanted)
        assert (exit_code, errors) == (0, [])
        assert output.startswith("Python 3.")


@pytest.mark.parametrize(
    ("code", "wanted", "problem"),
    [
        ("", "other==1.0:other", "other is not installed"),
        ("", "demo==9.9:demo", "demo is installed as 1.2.3, not 9.9"),
        ("import pydantic", "demo==1.2.3:demo", "demo cannot be imported: ModuleNotFoundError: No module named 'pydantic'"),
        ("", "demo==1.2.3:demo.client", "demo cannot be imported: ModuleNotFoundError: No module named 'demo.client'"),
        (
            "import socket\nsocket.create_connection(('127.0.0.1', 9), 1)",
            "demo==1.2.3:demo",
            "demo cannot be imported: PermissionError: the start check opens no network connection",
        ),
    ],
)
def test_a_package_that_does_not_work_is_the_last_line_of_stderr(environment, code, wanted, problem):
    program, add_package = environment
    add_package("demo", "1.2.3", code)

    exit_code, _, errors = start(program, wanted)

    assert exit_code == 3
    assert errors[-1] == problem


def test_a_thread_of_a_package_does_not_keep_the_start_running(environment):
    program, add_package = environment
    add_package("demo", "1.2.3", "import threading, time\nthreading.Thread(target=time.sleep, args=(600,)).start()\n")

    assert start(program, "demo==1.2.3:demo")[0] == 0


def test_a_late_package_is_looked_up_with_everything_it_requires_and_never_imported(environment):
    program, add_package = environment
    add_package("client", "2.0", "raise RuntimeError('imported')", requires=["wire<2,>=1", "extra-part>=1; extra == 'more'", "old-python; python_version < '3'"])
    add_package("wire", "1.5", "")

    assert start(program, "--late=client")[0] == 0

    for folder in program.parent.parent.glob("**/site-packages/wire-1.5.dist-info"):
        shutil.rmtree(folder)
    exit_code, _, errors = start(program, "--late=client")
    assert (exit_code, errors[-1]) == (3, "wire is not installed, and an AI step needs it")


def test_a_late_package_without_its_files_is_not_ready(environment):
    program, add_package = environment
    add_package("client", "2.0", "")
    for module in program.parent.parent.glob("**/site-packages/client/__init__.py"):
        module.unlink()

    exit_code, _, errors = start(program, "--late=client")

    assert (exit_code, errors[-1]) == (3, "client is not complete, and an AI step needs it")


def test_a_package_that_only_a_notice_needs_is_said_and_does_not_fail(environment):
    program, add_package = environment
    add_package("demo", "1.2.3", "")

    exit_code, output, errors = start(program, "demo:demo", "--notice=mcp:mcp.client.stdio", "--notice=demo:demo")

    assert (exit_code, errors) == (0, [])
    assert output.splitlines()[1:] == ["notice: mcp is not installed"]
