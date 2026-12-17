"""Fixtures that every Python sidecar test gets."""

import os

import pytest

from fakes.fake_settings import EMPTY_HOME
from forge_sidecar.telemetry_settings import has_telemetry_name


@pytest.fixture(autouse=True)
def clean_environment(monkeypatch):
    """Gives every test a user without settings, telemetry or a proxy, so no result depends on the computer."""
    for name in list(os.environ):
        if has_telemetry_name([name]):
            monkeypatch.delenv(name)
    monkeypatch.delenv("CLAUDE_CONFIG_DIR", raising=False)
    monkeypatch.setenv("HOME", EMPTY_HOME)
