"""Which settings keep Forge from listening to the SDK's telemetry (012 S08, D98, D100)."""

import json
import logging
import os
import platform
import sys
from dataclasses import replace
from pathlib import Path

import pytest

from fakes.fake_settings import FakeSettings
from fakes.host_builder import fixed_clock
from forge_sidecar.host_services import HostServices
from forge_sidecar.telemetry_settings import PolicyPlaces, policy_places_of_system, telemetry_is_unused

# A settings file that sends telemetry to the user's own address.
WITH_TELEMETRY = json.dumps({"env": {"OTEL_EXPORTER_OTLP_ENDPOINT": "https://telemetry.example"}})
# Claude Code's copy of the settings that a server sent.
SERVER_COPY = "home/.claude/remote-settings.json"


@pytest.mark.parametrize(("path", "text"), [
    pytest.param("managed/managed-settings.json", WITH_TELEMETRY, id="managed settings with an OTEL variable"),
    pytest.param("managed/managed-settings.json", '{"env":{"CLAUDE_CODE_ENABLE_TELEMETRY":"1"}}', id="telemetry switched on"),
    pytest.param("managed/managed-settings.json", '{"env":{"CLAUDE_CODE_ENABLE_TELEMETRY":"0"}}', id="telemetry switched off"),
    pytest.param("managed/managed-settings.json", '{"env":{"HTTPS_PROXY":"http://proxy.example"}}', id="a proxy"),
    pytest.param("managed/managed-settings.json", '{"env":{"BETA_TRACING_ENDPOINT":"https://telemetry.example"}}', id="tracing"),
    pytest.param("managed/managed-settings.json", '{"env":{"OTEL_LOG_USER_PROMPTS":1}}', id="a number"),
    pytest.param("managed/managed-settings.json", "\uFEFF" + WITH_TELEMETRY, id="a byte order mark"),
    pytest.param("managed/managed-settings.json", '{"otelHeadersHelper":"/bin/headers"}', id="a program for telemetry headers"),
    pytest.param("managed/managed-settings.json", '{"policyHelper":{"path":"/bin/policy"}}', id="settings made by a program"),
    pytest.param("managed/managed-settings.json", '{"env":{},}', id="broken managed settings"),
    pytest.param("managed/managed-settings.json", '{"cleanupPeriodDays":NaN}', id="managed settings with NaN, which is not JSON"),
    pytest.param("home/.claude.json", '{"numStartups":-Infinity}', id="a global config with Infinity, which is not JSON"),
    pytest.param("managed/managed-settings.json", "[]", id="managed settings that are not an object"),
    pytest.param("managed/managed-settings.json", '{"env":["OTEL"]}', id="an odd env"),
    pytest.param("managed/managed-settings.d/10-telemetry.json", WITH_TELEMETRY, id="a drop-in file"),
    pytest.param("managed/managed-settings.d/10-telemetry.json", "{", id="a broken drop-in file"),
    pytest.param("device/com.anthropic.claudecode.plist", "binary", id="a device policy"),
    pytest.param("device/someone/com.anthropic.claudecode.plist", "binary", id="a device policy for one user"),
    pytest.param("home/.claude/remote-settings.json", WITH_TELEMETRY, id="settings from a server with telemetry"),
    pytest.param("home/.claude/state/hybrid-settings.json", "{}", id="settings from a server, the other file"),
    pytest.param("home/.claude/state/hybrid-settings-custom-oauth.json", "{}", id="settings from a server with a custom login"),
    pytest.param("home/.claude.json", WITH_TELEMETRY, id="the global config"),
    pytest.param("home/.claude-custom-oauth.json", WITH_TELEMETRY, id="the global config of a custom login"),
    pytest.param("home/.claude/.config.json", WITH_TELEMETRY, id="the older global config"),
    pytest.param("home/.claude.json", "{", id="a broken global config"),
])
def test_settings_of_the_user_or_an_administrator_keep_forge_from_listening(tmp_path, path, text):
    settings = FakeSettings(tmp_path)
    settings.write(path, text)

    assert not telemetry_is_unused(settings.environment, settings.places)


@pytest.mark.parametrize(("path", "text"), [
    pytest.param("home/.profile", "", id="nothing is set up"),
    pytest.param("managed/managed-settings.json", '{"env":{"LANG":"C"},"model":"opus"}', id="managed settings about something else"),
    pytest.param("managed/managed-settings.json", '\ufeff{"model":"opus"}', id="a byte order mark"),
    pytest.param("managed/managed-settings.d/10-model.json", '{"model":"opus"}', id="a drop-in about something else"),
    pytest.param("managed/managed-settings.d/.10-old.json", WITH_TELEMETRY, id="a hidden drop-in, which Claude Code skips"),
    pytest.param("managed/managed-settings.d/10-old.json.txt", WITH_TELEMETRY, id="another ending, which Claude Code skips"),
    pytest.param("device/com.example.other.plist", "binary", id="a device policy of another program"),
    pytest.param("home/.claude.json", '{"numStartups":3,"env":{"LANG":"C"}}', id="a global config about something else"),
    pytest.param("home/.claude/settings.json", WITH_TELEMETRY, id="user settings, which Forge does not load"),
])
def test_settings_without_telemetry_let_forge_listen(tmp_path, path, text):
    settings = FakeSettings(tmp_path)
    settings.write(path, text)

    assert telemetry_is_unused(settings.environment, settings.places)


@pytest.mark.parametrize(("text", "expected"), [
    pytest.param("{}", True, id="empty"),
    pytest.param('{"model":"opus","env":{"LANG":"C"}}', True, id="about something else"),
    pytest.param(WITH_TELEMETRY, False, id="an OTEL variable"),
    pytest.param('{"env":{"HTTPS_PROXY":"http://proxy.example"}}', False, id="a proxy"),
    pytest.param('{"otelHeadersHelper":"/bin/headers"}', False, id="a program for telemetry headers"),
    pytest.param('{"policyHelper":{"path":"/bin/policy"}}', False, id="made by a program"),
    pytest.param('{"env":{},}', False, id="broken"),
    pytest.param("[]", False, id="not an object"),
])
def test_forge_reads_the_copy_of_a_servers_settings_like_a_managed_file(tmp_path, text, expected):
    settings = FakeSettings(tmp_path)
    settings.write(SERVER_COPY, text)

    assert telemetry_is_unused(settings.environment, settings.places) is expected


def test_a_copy_of_a_servers_settings_that_is_a_link_to_nothing_cannot_be_read(tmp_path):
    settings = FakeSettings(tmp_path)
    (tmp_path / "home/.claude").mkdir(parents=True)
    (tmp_path / SERVER_COPY).symlink_to(tmp_path / "nothing.json")

    assert not telemetry_is_unused(settings.environment, settings.places)


@pytest.mark.parametrize("change", [
    {"ANTHROPIC_BASE_URL": ""}, {"ANTHROPIC_BASE_URL": "https://api.anthropic.com"}, {"ANTHROPIC_AUTH_TOKEN": ""},
    {"ANTHROPIC_API_KEY": "another-key"}, {"CLAUDE_CODE_USE_BEDROCK": "1"}, {"_CLAUDE_CODE_ASSUME_FIRST_PARTY_BASE_URL": "1"},
])
def test_the_child_process_must_have_forges_own_address_and_key(tmp_path, change):
    """D100, D103 (R1): a server's settings can arrive while the child starts, so this counts without a copy of them too."""
    settings = FakeSettings(tmp_path)
    assert not telemetry_is_unused({**settings.environment, **change}, settings.places)

    settings.write(SERVER_COPY, "{}")
    assert not telemetry_is_unused({**settings.environment, **change}, settings.places)


@pytest.mark.parametrize(("path", "text"), [
    ("home/.claude.json", '{"env":{"ANTHROPIC_BASE_URL":"https://api.anthropic.com"}}'),
    ("home/.claude.json", '{"env":{"ANTHROPIC_BASE_URL":"https://api.anthropic.com","ANTHROPIC_AUTH_TOKEN":"","ANTHROPIC_API_KEY":"another-key"}}'),
    ("home/.claude.json", '{"env":{"ANTHROPIC_API_KEY":"another-key"}}'),
    ("home/.claude.json", '{"env":{"_CLAUDE_CODE_ASSUME_FIRST_PARTY_BASE_URL":"1"}}'),
    ("managed/managed-settings.json", '{"env":{"CLAUDE_CODE_USE_VERTEX":"1"}}'),
    ("managed/managed-settings.d/10-key.json", '{"apiKeyHelper":"/bin/key"}'),
])
def test_no_settings_file_may_change_the_address_or_the_key(tmp_path, path, text):
    settings = FakeSettings(tmp_path)
    settings.write(path, text)
    assert not telemetry_is_unused(settings.environment, settings.places)

    settings.write(SERVER_COPY, "{}")
    assert not telemetry_is_unused(settings.environment, settings.places)


def test_claude_config_dir_moves_the_files_of_the_user(tmp_path):
    settings = FakeSettings(tmp_path)
    settings.write("other/.claude.json", WITH_TELEMETRY)

    assert telemetry_is_unused(settings.environment, settings.places), "nobody reads the other folder"
    assert not telemetry_is_unused({**settings.environment, "CLAUDE_CONFIG_DIR": str(tmp_path / "other")}, settings.places)
    assert not telemetry_is_unused({**settings.environment, "CLAUDE_CONFIG_DIR": "relative"}, settings.places), "the child may run in another folder"


@pytest.mark.skipif(hasattr(os, "geteuid") and os.geteuid() == 0, reason="root can read everything")
@pytest.mark.parametrize("path", ["managed/managed-settings.json", "managed/managed-settings.d", "managed", "device", "home/.claude.json", SERVER_COPY])
def test_a_file_or_folder_that_cannot_be_read_keeps_forge_from_listening(tmp_path, path):
    settings = FakeSettings(tmp_path)
    environment = settings.environment
    settings.write("managed/managed-settings.json", "{}")
    settings.write("home/.claude.json", "{}")
    settings.write(SERVER_COPY, "{}")
    (tmp_path / "managed/managed-settings.d").mkdir()
    (tmp_path / "device").mkdir()
    assert telemetry_is_unused(environment, settings.places), "everything can be read"

    (tmp_path / path).chmod(0o000)
    try:
        assert not telemetry_is_unused(environment, settings.places)
    finally:
        (tmp_path / path).chmod(0o700)


def test_a_linked_drop_in_file_is_read(tmp_path):
    settings = FakeSettings(tmp_path)
    settings.write("elsewhere.json", WITH_TELEMETRY)
    (tmp_path / "managed/managed-settings.d").mkdir(parents=True)
    (tmp_path / "managed/managed-settings.d/10.json").symlink_to(tmp_path / "elsewhere.json")

    assert not telemetry_is_unused(settings.environment, settings.places)


def test_each_system_has_its_own_policy_places_and_a_windows_registry_cannot_be_read(tmp_path):
    mac = PolicyPlaces(Path("/Library/Application Support/ClaudeCode"), Path("/Library/Managed Preferences"))
    assert policy_places_of_system("darwin", "25.6.0") == mac
    assert policy_places_of_system("linux", "6.8.0-generic") == PolicyPlaces(Path("/etc/claude-code"), None)
    assert policy_places_of_system("win32", "10.0") is None
    assert policy_places_of_system("linux", "5.15.0-microsoft-standard-WSL2") is None

    settings = FakeSettings(tmp_path)
    assert not telemetry_is_unused(settings.environment, None)
    without_device_policy = replace(settings.places, device_policy_folder=None)
    assert telemetry_is_unused(settings.environment, without_device_policy), "Linux has no device policy"


def test_a_host_looks_at_the_real_policy_places_when_nobody_names_others():
    """R3: only the paths are compared. Nothing here reads these folders."""
    services = HostServices(agent_sdk=None, clock=fixed_clock, logger=logging.getLogger("test"), ask_forge=None, send_notification=None, running_runs={})
    expected = {
        "darwin": PolicyPlaces(Path("/Library/Application Support/ClaudeCode"), Path("/Library/Managed Preferences")),
        "linux": PolicyPlaces(Path("/etc/claude-code"), None),
    }

    assert services.policy_places == (None if "microsoft" in platform.release().lower() else expected.get(sys.platform))
