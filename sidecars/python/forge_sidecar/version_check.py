"""Checks the interpreter version before anything else is imported.

This file must stay readable by old Pythons: no `match`, no `:=`, nothing newer than Python 3.7.
"""

MINIMUM_PYTHON = (3, 11)


def is_supported_python(version_info):
    """Returns True when version_info (like sys.version_info) is Python 3.11 or later."""
    major_and_minor = tuple(version_info[:2])
    return major_and_minor >= MINIMUM_PYTHON
