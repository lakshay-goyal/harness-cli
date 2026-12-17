"""Answers one question: is the telemetry of the SDK's child process unused, so that Forge may listen to it for one run?

Telemetry that the user or an administrator set up comes first. Forge must not switch it on, send it somewhere else or
take it away. When a place cannot be read, the answer is no, and the cost of helper calls is an estimate. The places are
the ones Claude Code 2.1 reads although Forge loads no settings files for it.
"""

from __future__ import annotations

import json
import os
import platform
import re
import sys
from collections.abc import Iterable, Mapping
from dataclasses import dataclass
from pathlib import Path

# The variables of telemetry, and a proxy, which could carry the telemetry away from this computer.
TELEMETRY_NAME_PATTERN = re.compile(
    r"(ANT_)?OTEL_.*|CLAUDE_CODE_ENABLE_TELEMETRY|CLAUDE_CODE_ENHANCED_TELEMETRY_BETA|BETA_TRACING_ENDPOINT"
    r"|ENABLE_BETA_TRACING_DETAILED|HTTPS?_PROXY|ALL_PROXY",
    re.IGNORECASE,
)
# These name a program that makes settings or telemetry headers. Forge does not run it, so it cannot know.
PROGRAM_SETTINGS = ("policyHelper", "otelHeadersHelper")
# The policy a company's device management puts on a Mac.
DEVICE_POLICY_FILE = "com.anthropic.claudecode.plist"
# Claude Code's copies of settings that a server sent. The server can have newer ones.
SERVER_SETTINGS_FILES = ("remote-settings.json", "state/hybrid-settings.json")
# The names of the user's global config. The second one belongs to a custom login address.
GLOBAL_CONFIG_FILES = (".claude.json", ".claude-custom-oauth.json")


@dataclass(frozen=True)
class PolicyPlaces:
    """The folders an administrator writes to. device_policy_folder is None on a system without one."""

    managed_folder: Path
    device_policy_folder: Path | None


def policy_places_of_system(system: str = sys.platform, kernel_release: str | None = None) -> PolicyPlaces | None:
    """The folders of this system.

    None on Windows and WSL: their policy can be in the Windows registry, which Forge does not read.
    """
    kernel = platform.release() if kernel_release is None else kernel_release
    if system == "win32" or "microsoft" in kernel.lower():
        return None
    if system == "darwin":
        return PolicyPlaces(Path("/Library/Application Support/ClaudeCode"), Path("/Library/Managed Preferences"))
    return PolicyPlaces(Path("/etc/claude-code"), None)


def telemetry_is_unused(environment: Mapping[str, str], places: PolicyPlaces | None) -> bool:
    """True when no place the child process reads has a telemetry setting, and every place could be read."""
    # 1. The environment, which the child process gets too. A blank variable is not set.
    if has_telemetry_name(name for name, value in environment.items() if value != ""):
        return False
    # 2. The policy of an administrator.
    if places is None or has_device_policy(places.device_policy_folder) or not managed_settings_allow_it(places.managed_folder):
        return False
    # 3. The settings a server sent, and the user's global config.
    home = Path(environment.get("HOME") or os.path.expanduser("~"))
    moved_folder = environment.get("CLAUDE_CONFIG_DIR", "")
    config_folder = Path(moved_folder) if moved_folder != "" else home / ".claude"
    if not config_folder.is_absolute() or any(may_exist(config_folder / name) for name in SERVER_SETTINGS_FILES):
        return False
    global_config_folder = Path(moved_folder) if moved_folder != "" else home
    config_paths = [config_folder / ".config.json", *(global_config_folder / name for name in GLOBAL_CONFIG_FILES)]
    return all(file_allows_it(path) for path in config_paths)


def has_telemetry_name(names: Iterable[str]) -> bool:
    """True when one of the names is a telemetry or proxy variable."""
    return any(TELEMETRY_NAME_PATTERN.fullmatch(name) for name in names)


def has_device_policy(device_policy_folder: Path | None) -> bool:
    """True when device management has a policy for Claude Code, for the computer or for a user of it.

    The file is binary, so Forge only looks whether it is there.
    """
    if device_policy_folder is None:
        return False
    entry_names = names_in(device_policy_folder)
    if entry_names is None:
        return True
    return any(name == DEVICE_POLICY_FILE or may_exist(device_policy_folder / name / DEVICE_POLICY_FILE) for name in entry_names)


def managed_settings_allow_it(managed_folder: Path) -> bool:
    """Checks managed-settings.json and the drop-in files next to it. Claude Code skips hidden files and other endings."""
    drop_in_folder = managed_folder / "managed-settings.d"
    drop_in_names = names_in(drop_in_folder)
    if drop_in_names is None or not file_allows_it(managed_folder / "managed-settings.json"):
        return False
    return all(file_allows_it(drop_in_folder / name) for name in drop_in_names if name.endswith(".json") and not name.startswith("."))


def file_allows_it(path: Path) -> bool:
    """True when the file is missing, or is a settings file without a telemetry setting."""
    try:
        content = path.read_bytes()
    except OSError as error:
        return is_missing(error)
    settings = parsed_settings(content)
    if not isinstance(settings, dict) or any(name in settings for name in PROGRAM_SETTINGS):
        return False
    variables = settings.get("env")
    return variables is None or (isinstance(variables, dict) and not has_telemetry_name(variables))


def parsed_settings(content: bytes) -> object:
    """Reads the JSON of a settings file; None when it is broken. A file can start with a byte order mark."""
    try:
        return json.loads(content.decode("utf-8-sig", errors="replace"))
    except (ValueError, RecursionError):
        return None


def names_in(folder: Path) -> list[str] | None:
    """Lists a folder. A missing folder is empty, and None means that it cannot be read."""
    try:
        return os.listdir(folder)
    except OSError as error:
        return [] if is_missing(error) else None


def may_exist(path: Path) -> bool:
    """True when the file is there, and also when nobody can say."""
    try:
        path.lstat()
    except OSError as error:
        return not is_missing(error)
    return True


def is_missing(error: OSError) -> bool:
    """True when the error says that the file or a folder of its path is not there."""
    return isinstance(error, (FileNotFoundError, NotADirectoryError))
