"""A source of time and a way to wait. Every wait in the runtime goes through a Clock, so tests can pass a fake."""

import datetime
import time

_MILLISECONDS_IN_SECOND = 1000


def require_sleep_milliseconds(milliseconds):
    """Raises ValueError unless milliseconds is a whole number that is not negative."""
    if isinstance(milliseconds, bool) or not isinstance(milliseconds, int) or milliseconds < 0:
        raise ValueError("milliseconds must be a whole number that is not negative")


class SystemClock:
    """The real clock: the current UTC time, and waits that use time.sleep."""

    def now(self):
        return datetime.datetime.now(datetime.timezone.utc)

    def sleep(self, milliseconds):
        require_sleep_milliseconds(milliseconds)
        time.sleep(milliseconds / _MILLISECONDS_IN_SECOND)
