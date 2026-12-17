"""Fixtures that every Python sidecar test gets."""

import os
import re

import pytest

from fakes.fake_settings import EMPTY_HOME, FORGE_PROVIDER
from forge_sidecar.telemetry_settings import has_telemetry_name


@pytest.fixture(autouse=True)
def clean_environment(monkeypatch):
    """Gives every test a user without settings, telemetry or a proxy, and Forge's address with a test key.

    So no result depends on the computer.
    """
    for name in list(os.environ):
        if has_telemetry_name([name]) or re.search("^ANTHROPIC_|CLAUDE_CODE_", name, re.IGNORECASE):
            monkeypatch.delenv(name)
    monkeypatch.delenv("CLAUDE_CONFIG_DIR", raising=False)
    for name, value in {**FORGE_PROVIDER, "HOME": EMPTY_HOME}.items():
        monkeypatch.setenv(name, value)
