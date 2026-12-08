"""Tests for the stderr logger and FORGE_LOG_LEVEL (R26)."""

import io
import logging

import pytest

from forge_sidecar.logger import create_logger


# T06
@pytest.mark.parametrize(
    "level_name, expected_level",
    [
        ("debug", logging.DEBUG),
        ("info", logging.INFO),
        ("warn", logging.WARNING),
        ("error", logging.ERROR),
        (None, logging.WARNING),
        ("", logging.WARNING),
        ("verbose", logging.WARNING),
        ("DEBUG", logging.WARNING),
        (" debug ", logging.WARNING),
    ],
)
def test_create_logger_uses_level_and_defaults_to_warn(level_name, expected_level):
    stream = io.StringIO()

    logger = create_logger(level_name, stream)
    logger.log(expected_level, "message at the chosen level")
    logger.log(expected_level - 5, "message below the chosen level")

    assert logger.getEffectiveLevel() == expected_level
    assert "message at the chosen level" in stream.getvalue()
    assert "message below the chosen level" not in stream.getvalue()
