"""The short real start of a product's Python: can this Python import what the product needs?

Forge runs it as `python -I -c <this file> <package>==<version>:<module> ...`. It prints the Python version first, then
checks every package: the installed version must be the pinned one, and the module must import. A version or a module
that is left out is not checked. Exit 0 means yes. Exit 3 means no, and the last line of stderr says why. It opens no
network connection: an attempt is refused.
"""

import importlib
import importlib.metadata
import os
import platform
import sys

NOT_READY_EXIT_CODE = 3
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


def main(wanted_packages):
    """Checks every package and returns the exit code."""
    print("Python " + platform.python_version(), flush=True)
    sys.addaudithook(refuse_network)
    for wanted in wanted_packages:
        problem = problem_of(wanted)
        if problem:
            print(problem, file=sys.stderr, flush=True)
            return NOT_READY_EXIT_CODE
    return 0


# os._exit: threads that a package started while loading must not keep this check running.
os._exit(main(sys.argv[1:]))
