"""Entry point of `python -m forge_sidecar`.

The version check comes first and uses only syntax that old Pythons can parse, so an old interpreter gets a clear
message on stderr (and nothing on stdout) instead of a syntax error.
"""

import sys

from forge_sidecar.version_check import is_supported_python

EXIT_CODE_OLD_PYTHON = 1

if not is_supported_python(sys.version_info):
    found_version = ".".join(str(part) for part in tuple(sys.version_info[:3]))
    sys.stderr.write("forge-sidecar: Python >= 3.11 is required, found " + found_version + "\n")
    sys.exit(EXIT_CODE_OLD_PYTHON)

from forge_sidecar.main import main  # noqa: E402 (imported only after the version check)

sys.exit(main())
