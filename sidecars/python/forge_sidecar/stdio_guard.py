"""Keeps stdout for protocol frames only, at the file-descriptor level (R02, D12)."""

import os
import sys

STDOUT_DESCRIPTOR = 1
STDERR_DESCRIPTOR = 2


def install_stdio_guard() -> int:
    """Moves the real stdout to a private descriptor and points fd 1 at stderr; returns the private descriptor.

    After this, print(), C extensions and child processes that write to fd 1 land on stderr, and only the host's
    FrameWriter (on the returned descriptor) can write to Forge.
    """
    # Fails with OSError when stderr is closed: pointing stdout at a closed descriptor would hide every log.
    os.fstat(STDERR_DESCRIPTOR)
    if sys.stderr is None:
        raise OSError("stderr is not available")
    sys.stdout.flush()
    private_stdout = os.dup(STDOUT_DESCRIPTOR)
    os.dup2(STDERR_DESCRIPTOR, STDOUT_DESCRIPTOR)
    sys.stdout = sys.stderr
    return private_stdout
