"""The host's logger: stderr only, at the level FORGE_LOG_LEVEL names (R26)."""

import logging
from typing import TextIO

LOGGER_NAME = "forge_sidecar"
LOG_FORMAT = "forge-sidecar %(levelname)s %(message)s"

# FORGE_LOG_LEVEL values, matched exactly. Anything else means warn.
LOG_LEVELS_BY_NAME = {
    "debug": logging.DEBUG,
    "info": logging.INFO,
    "warn": logging.WARNING,
    "error": logging.ERROR,
}
DEFAULT_LOG_LEVEL = logging.WARNING


def create_logger(level_name: str | None, stream: TextIO) -> logging.Logger:
    """Returns the host's logger, writing to stream at the named level (warn when the name is unknown)."""
    level = LOG_LEVELS_BY_NAME.get(level_name or "", DEFAULT_LOG_LEVEL)
    logger = logging.getLogger(LOGGER_NAME)
    logger.handlers.clear()
    handler = logging.StreamHandler(stream)
    handler.setFormatter(logging.Formatter(LOG_FORMAT))
    logger.addHandler(handler)
    logger.setLevel(level)
    # The root logger may write elsewhere; the host's logs go to this stream only.
    logger.propagate = False
    return logger
