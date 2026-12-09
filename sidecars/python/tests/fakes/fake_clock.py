"""A fixed clock, so event timestamps never depend on the real time."""

from datetime import datetime, timedelta, timezone

# The same instant as FixedTime in internal/testutil/testutil.go.
FIXED_TIME = datetime(2026, 11, 28, 9, 0, 0, tzinfo=timezone.utc)

# FIXED_TIME written the way every agent.event "at" field must be written.
FIXED_TIME_TEXT = "2026-11-28T09:00:00.000Z"


def fixed_clock() -> datetime:
    """Returns FIXED_TIME in UTC."""
    return FIXED_TIME


def fixed_clock_one_hour_east() -> datetime:
    """Returns FIXED_TIME written in a +01:00 zone (the same instant)."""
    return FIXED_TIME.astimezone(timezone(timedelta(hours=1)))
