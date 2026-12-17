"""The short real start of a product's Python: can this Python import what the product needs?

Forge runs it as `python -I -c <this file> <package>==<version>:<module> ...`. It prints the Python version first, then
checks every package: the installed version must be the pinned one, and the module must import. A version or a module
that is left out is not checked. Two more kinds of argument:

  --late=<package>          an AI step imports this package only when it runs. Importing it here would double the time of
                            the check, so only the files of it and of everything it requires are looked up.
  --notice=<package>:<module>  only the notice of a failed run needs this package: a problem is printed on stdout as
                            "notice: <problem>" and does not fail the check.

Exit 0 means yes. Exit 3 means no, and the last line of stderr says why. It opens no network connection: an attempt is
refused.
"""

import csv
import importlib
import importlib.metadata
import os
import platform
import re
import sys

NOT_READY_EXIT_CODE = 3
LATE_ARGUMENT = "--late="
NOTICE_ARGUMENT = "--notice="
NOTICE_LINE = "notice: "
NETWORK_EVENTS = ("socket.connect", "socket.getaddrinfo", "socket.gethostbyname", "socket.sendto", "socket.sendmsg")


def refuse_network(event, _arguments):
    """Stops any try to reach the network while the packages load."""
    if event in NETWORK_EVENTS:
        raise PermissionError("the start check opens no network connection")


def problem_of(wanted):
    """What is wrong with one package, or "" when it has the pinned version and imports."""
    package_and_version, _, module = wanted.partition(":")
    package, _, version = package_and_version.partition("==")
    try:
        installed_version = importlib.metadata.version(package)
    except importlib.metadata.PackageNotFoundError:
        return package + " is not installed"
    if version and installed_version != version:
        return package + " is installed as " + str(installed_version) + ", not " + version
    if not module:
        return ""
    try:
        importlib.import_module(module)
    except Exception as error:  # any failure while loading means the product cannot start either
        return package + " cannot be imported: " + type(error).__name__ + ": " + " ".join(str(error).split())
    return ""


def problem_of_late_package(package):
    """What is missing of a package that an AI step imports late, or of anything it requires. "" when nothing is."""
    waiting, seen = [package], set()
    while waiting:
        name = waiting.pop()
        if name in seen:
            continue
        seen.add(name)
        try:
            distribution = importlib.metadata.distribution(name)
        except importlib.metadata.PackageNotFoundError:
            return name + " is not installed, and an AI step needs it"
        if has_missing_file(distribution):
            return name + " is not complete, and an AI step needs it"
        waiting.extend(required_packages(distribution))
    return ""


def required_packages(distribution):
    """The packages that are always required. One with a condition (an extra, another system) may rightly be missing."""
    requirements = distribution.requires or []
    return [re.match(r"[A-Za-z0-9._-]+", requirement).group().lower() for requirement in requirements if ";" not in requirement]


def has_missing_file(distribution):
    """True when a Python file that the installer wrote is gone. distribution.files would leave those out itself, so this
    reads the installer's own list. A package without that list has none."""
    installed_files = csv.reader((distribution.read_text("RECORD") or "").splitlines())
    names = [row[0] for row in installed_files if row and row[0].endswith(".py")]
    return not all(distribution.locate_file(name).exists() for name in names)


def problem_of_argument(argument):
    """What is wrong with the package of one argument, or "" when it can be used."""
    if argument.startswith(LATE_ARGUMENT):
        return problem_of_late_package(argument[len(LATE_ARGUMENT):])
    return problem_of(argument)


def main(arguments):
    """Checks every package and returns the exit code."""
    print("Python " + platform.python_version(), flush=True)
    sys.addaudithook(refuse_network)
    for argument in arguments:
        if argument.startswith(NOTICE_ARGUMENT):
            problem = problem_of(argument[len(NOTICE_ARGUMENT):])
            if problem:
                print(NOTICE_LINE + problem, flush=True)
            continue
        problem = problem_of_argument(argument)
        if problem:
            print(problem, file=sys.stderr, flush=True)
            return NOT_READY_EXIT_CODE
    return 0


# os._exit: threads that a package started while loading must not keep this check running.
os._exit(main(sys.argv[1:]))
