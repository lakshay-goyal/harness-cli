"""Fixtures that every Python sidecar test gets."""

import pytest

from fakes.fake_settings import EMPTY_HOME


@pytest.fixture(autouse=True)
def empty_home(monkeypatch):
    """Gives every test a user without settings, so the settings of this computer never change a result."""
    monkeypatch.setenv("HOME", EMPTY_HOME)
    monkeypatch.delenv("CLAUDE_CONFIG_DIR", raising=False)
