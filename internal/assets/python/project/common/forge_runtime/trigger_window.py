"""Builds what a trigger hands to the workflow: when it fired, its id, its local date and the time window it covers.

The window starts where the last successful run ended, or one interval before fired_at on a first run, so nothing
between two runs is missed also when a run in between failed or was late.
"""

import datetime
import os
import re
from zoneinfo import ZoneInfo

from .files import RUN_ID_PATTERN, format_time, is_iso_time, parse_time, read_json_file

DEFAULT_TIME_ZONE = "UTC"
MILLISECONDS_IN_DAY = 24 * 60 * 60 * 1000
_DURATION_PATTERN = re.compile(r"^(?:[0-9]+(?:\.[0-9]+)?(?:ms|s|m|h))+$")
_DURATION_PART_PATTERN = re.compile(r"([0-9]+(?:\.[0-9]+)?)(ms|s|m|h)")
_MILLISECONDS_PER_UNIT = {"ms": 1, "s": 1000, "m": 60000, "h": 3600000}
_LOCAL_DATE_LENGTH = 10


def build_trigger_output(trigger, fired_at, run_id, state_directory=None):
    """Returns the five fields every trigger step gives."""
    trigger = trigger or {}
    time_zone = trigger.get("time_zone") or DEFAULT_TIME_ZONE
    window_start = _last_good_window_end(state_directory, run_id, fired_at)
    if window_start is None:
        window_start = _first_window_start(trigger, fired_at)
    return {
        "fired_at": format_time(fired_at),
        "run_id": run_id,
        "run_date": _local_date(fired_at, time_zone),
        "window_start": format_time(window_start),
        "window_end": format_time(fired_at),
    }


def _local_date(moment, time_zone):
    try:
        local_zone = ZoneInfo(time_zone)
    except Exception:
        local_zone = datetime.timezone.utc
    return moment.astimezone(local_zone).date().isoformat()[:_LOCAL_DATE_LENGTH]


def _last_good_window_end(state_directory, run_id, fired_at):
    """Where the newest run that succeeded before this one ended, or None when there is none."""
    if state_directory is None:
        return None
    runs_directory = os.path.join(state_directory, "runs")
    if not os.path.isdir(runs_directory):
        return None
    run_ids = [name for name in os.listdir(runs_directory) if RUN_ID_PATTERN.match(name)]
    for candidate_id in sorted(run_ids, reverse=True):
        if candidate_id == run_id:
            continue
        record = read_json_file(os.path.join(runs_directory, candidate_id, "run.json"))
        if record is None or record.get("status") != "succeeded":
            continue
        fired_text = record.get("fired_at") or record.get("started_at")
        if not is_iso_time(fired_text):
            continue
        end = parse_time(fired_text)
        if end <= fired_at:
            return end
    return None


def _first_window_start(trigger, fired_at):
    """One interval before fired_at, or 24 hours back when the trigger has no readable schedule."""
    expression = (trigger.get("cron") or trigger.get("every") or "").strip()
    milliseconds = _duration_milliseconds(expression)
    if milliseconds is not None:
        return fired_at - datetime.timedelta(milliseconds=milliseconds)
    return fired_at - datetime.timedelta(milliseconds=MILLISECONDS_IN_DAY)


def _duration_milliseconds(text):
    if _DURATION_PATTERN.match(text) is None:
        return None
    total = 0.0
    for amount, unit in _DURATION_PART_PATTERN.findall(text):
        total += float(amount) * _MILLISECONDS_PER_UNIT[unit]
    if total <= 0:
        return None
    return total
