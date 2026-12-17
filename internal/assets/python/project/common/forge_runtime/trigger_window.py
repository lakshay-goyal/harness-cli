"""Builds what a trigger hands to the workflow: when it fired, its id, its local date and the time window it covers.

The window starts where the last successful run ended, or one interval before fired_at on a first run, so nothing
between two runs is missed also when a run in between failed or was late.
"""

import datetime
import math
import os
import re
from zoneinfo import ZoneInfo

from .errors import ZoneError
from .files import RUN_ID_PATTERN, format_time, is_iso_time, parse_time, read_json_file

DEFAULT_TIME_ZONE = "UTC"
MILLISECONDS_IN_DAY = 24 * 60 * 60 * 1000
_DURATION_PATTERN = re.compile(r"^(?:[0-9]+(?:\.[0-9]+)?(?:ms|s|m|h))+$")
_DURATION_PART_PATTERN = re.compile(r"([0-9]+(?:\.[0-9]+)?)(ms|s|m|h)")
_MILLISECONDS_PER_UNIT = {"ms": 1, "s": 1000, "m": 60000, "h": 3600000}
_LOCAL_DATE_LENGTH = 10
_LOOK_BACK_DAYS = (2, 35, 400, 3700)
_FIELD_BOUNDS = {
    "minute": (0, 59, []),
    "hour": (0, 23, []),
    "day_of_month": (1, 31, []),
    "month": (1, 12, ["JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"]),
    "day_of_week": (0, 7, ["SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"]),
}
_ALLOWED_MINUTE_INTERVALS = (1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30)
_ALLOWED_HOUR_INTERVALS = (1, 2, 3, 4, 6, 8, 12)
_LONGEST_DAYS_IN_MONTH = (0, 31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31)
_DAYS_OF_WEEK = ["SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"]


def build_trigger_output(trigger, fired_at, run_id, state_directory=None):
    """Returns the five fields every trigger step gives."""
    trigger = trigger or {}
    time_zone = trigger.get("time_zone") or DEFAULT_TIME_ZONE
    window_start = _last_good_window_end(state_directory, run_id, fired_at)
    if window_start is None:
        window_start = _first_window_start(trigger, time_zone, fired_at)
    return {
        "fired_at": format_time(fired_at),
        "run_id": run_id,
        "run_date": _local_date(fired_at, time_zone),
        "window_start": format_time(window_start),
        "window_end": format_time(fired_at),
    }


def _zone(time_zone):
    if not isinstance(time_zone, str) or time_zone.strip() == "":
        raise ZoneError(time_zone, "time zone is blank")
    if time_zone == "Local":
        raise ZoneError(time_zone, '"Local" depends on the host; name an IANA zone')
    if time_zone.startswith("+") or time_zone.startswith("-"):
        raise ZoneError(time_zone, "offset time zones are not supported; name an IANA zone")
    try:
        return ZoneInfo(time_zone)
    except Exception as cause:
        raise ZoneError(time_zone, "unknown time zone") from cause


def _local_date(moment, time_zone):
    return moment.astimezone(_zone(time_zone)).date().isoformat()[:_LOCAL_DATE_LENGTH]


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
        try:
            record = read_json_file(os.path.join(runs_directory, candidate_id, "run.json"))
        except Exception:
            continue
        if record is None or record.get("status") != "succeeded":
            continue
        fired_text = record.get("fired_at") or record.get("started_at")
        if not is_iso_time(fired_text):
            continue
        end = parse_time(fired_text)
        if end <= fired_at:
            return end
    return None


def _first_window_start(trigger, time_zone, fired_at):
    """One interval back, the planned time before this one, or 24 hours back when there is no schedule."""
    expression = (trigger.get("cron") or trigger.get("every") or "").strip()
    milliseconds = _duration_milliseconds(expression)
    if milliseconds is not None:
        return fired_at - datetime.timedelta(milliseconds=milliseconds)
    planned = _previous_planned_time(expression, time_zone, fired_at)
    if planned is not None:
        return planned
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


def _previous_planned_time(expression, time_zone, fired_at):
    schedule = _parse_schedule(expression)
    if schedule is None:
        return None
    zone = _zone(time_zone)
    for days in _LOOK_BACK_DAYS:
        from_moment = fired_at - datetime.timedelta(days=days)
        planned = _next_fire_times(schedule, zone, from_moment, fired_at)
        if len(planned) > 1:
            return planned[-2]
    return None


def _parse_schedule(expression):
    words = expression.split()
    if not words:
        return None
    first = words[0].lower()
    if first in ("daily", "weekday"):
        if len(words) != 2 or ":" not in words[1]:
            return None
        parts = words[1].split(":")
        if len(parts) != 2 or not parts[0].isdigit() or not parts[1].isdigit():
            return None
        hour, minute = int(parts[0]), int(parts[1])
        if hour > 23 or minute > 59:
            return None
        schedule = _all_days_schedule([minute], [hour])
        if first == "weekday":
            schedule["days_of_week"] = list(range(1, 6))
            schedule["day_of_week_restricted"] = True
        return schedule
    if first == "every":
        if len(words) != 3 or not words[1].isdigit() or int(words[1]) == 0:
            return None
        interval = int(words[1])
        unit = words[2].lower()
        if unit in ("minute", "minutes") and interval in _ALLOWED_MINUTE_INTERVALS:
            return _all_days_schedule(list(range(0, 60, interval)), list(range(0, 24)))
        if unit in ("hour", "hours") and interval in _ALLOWED_HOUR_INTERVALS:
            return _all_days_schedule([0], list(range(0, 24, interval)))
        return None
    if len(words) != 5:
        return None
    minutes = _parse_cron_field(words[0], "minute")
    hours = _parse_cron_field(words[1], "hour")
    days_of_month = _parse_cron_field(words[2], "day_of_month")
    months = _parse_cron_field(words[3], "month")
    days_of_week = _parse_cron_field(words[4], "day_of_week")
    if None in (minutes, hours, days_of_month, months, days_of_week):
        return None
    days_of_week = sorted({day % 7 for day in days_of_week})
    schedule = {
        "minutes": minutes,
        "hours": hours,
        "days_of_month": days_of_month,
        "months": months,
        "days_of_week": days_of_week,
        "day_of_month_restricted": not words[2].startswith("*"),
        "day_of_week_restricted": not words[4].startswith("*"),
    }
    if not _schedule_can_fire(schedule):
        return None
    return schedule


def _all_days_schedule(minutes, hours):
    return {
        "minutes": minutes,
        "hours": hours,
        "days_of_month": list(range(1, 32)),
        "months": list(range(1, 13)),
        "days_of_week": list(range(0, 7)),
        "day_of_month_restricted": False,
        "day_of_week_restricted": False,
    }


def _parse_cron_field(text, field_name):
    minimum, maximum, names = _FIELD_BOUNDS[field_name]
    wanted = set()
    for part in text.split(","):
        values = _parse_cron_part(part, minimum, maximum, names)
        if values is None:
            return None
        wanted.update(values)
    if not wanted:
        return None
    return sorted(wanted)


def _parse_cron_part(part, minimum, maximum, names):
    if "/" in part:
        base_text, step_text = part.split("/", 1)
        if not step_text.isdigit() or len(step_text) > 2 or int(step_text) == 0:
            return None
        step = int(step_text)
        if step > maximum - minimum + 1:
            return None
    else:
        base_text, step = part, 1
    if base_text == "*":
        low, high = minimum, maximum
    elif "-" in base_text:
        before, after = base_text.split("-", 1)
        low, high = _parse_cron_value(before, minimum, maximum, names), _parse_cron_value(after, minimum, maximum, names)
        if low is None or high is None or low > high:
            return None
    else:
        if "/" in part:
            return None
        value = _parse_cron_value(base_text, minimum, maximum, names)
        if value is None:
            return None
        low = high = value
    return list(range(low, high + 1, step))


def _parse_cron_value(text, minimum, maximum, names):
    if text.isdigit() and len(text) <= 2:
        value = int(text)
        if minimum <= value <= maximum:
            return value
        return None
    upper = text.upper()
    if upper in names:
        return minimum + names.index(upper)
    return None


def _schedule_can_fire(schedule):
    if not schedule["day_of_month_restricted"] or schedule["day_of_week_restricted"]:
        return True
    for month in schedule["months"]:
        for day in schedule["days_of_month"]:
            if day <= _LONGEST_DAYS_IN_MONTH[month]:
                return True
    return False


def _next_fire_times(schedule, zone, from_moment, until_moment):
    fire_times = []
    if until_moment <= from_moment or not schedule["minutes"] or not schedule["hours"]:
        return fire_times
    first_day = from_moment.astimezone(zone).date() - datetime.timedelta(days=1)
    last_day = until_moment.astimezone(zone).date() + datetime.timedelta(days=1)
    day = first_day
    while day <= last_day:
        if _day_matches(schedule, day):
            for hour in schedule["hours"]:
                for minute in schedule["minutes"]:
                    instant = _local_to_utc(zone, day.year, day.month, day.day, hour, minute)
                    if instant <= from_moment or instant > until_moment:
                        continue
                    if fire_times and fire_times[-1] == instant:
                        continue
                    fire_times.append(instant)
        day = day + datetime.timedelta(days=1)
    return fire_times


def _day_matches(schedule, day):
    if day.month not in schedule["months"]:
        return False
    weekday = (day.weekday() + 1) % 7
    day_of_month_matches = day.day in schedule["days_of_month"]
    day_of_week_matches = weekday in schedule["days_of_week"]
    if schedule["day_of_month_restricted"] and schedule["day_of_week_restricted"]:
        return day_of_month_matches or day_of_week_matches
    return day_of_month_matches and day_of_week_matches


def _local_to_utc(zone, year, month, day, hour, minute):
    """Turns a local wall clock time into one instant; a gap time maps to the first instant after the gap."""
    wall_as_utc = datetime.datetime(year, month, day, hour, minute, tzinfo=datetime.timezone.utc)
    probe_distance = datetime.timedelta(days=1)
    offset_before = _zone_offset_at(wall_as_utc - probe_distance, zone)
    offset_after = _zone_offset_at(wall_as_utc + probe_distance, zone)
    candidate_offsets = [offset_before] if offset_before == offset_after else [offset_before, offset_after]
    earliest_match = None
    for offset in candidate_offsets:
        instant = wall_as_utc - offset
        local = instant.astimezone(zone)
        if (local.year, local.month, local.day, local.hour, local.minute) != (year, month, day, hour, minute):
            continue
        if earliest_match is None or instant < earliest_match:
            earliest_match = instant
    if earliest_match is not None:
        return earliest_match
    return _first_minute_after_gap(wall_as_utc, offset_before, zone)


def _zone_offset_at(instant, zone):
    offset = instant.astimezone(zone).utcoffset()
    return offset if offset is not None else datetime.timedelta(0)


def _first_minute_after_gap(wall_as_utc, offset_before, zone):
    """Binary search, one minute at a time, for the first minute whose offset is no longer the old one."""
    epoch = datetime.datetime(1970, 1, 1, tzinfo=datetime.timezone.utc)
    low_seconds = (wall_as_utc - datetime.timedelta(days=1) - epoch).total_seconds()
    high_seconds = (wall_as_utc - offset_before - epoch).total_seconds()
    low_minute = int(math.floor(low_seconds / 60))
    high_minute = int(math.ceil(high_seconds / 60))
    while high_minute - low_minute > 1:
        middle_minute = (low_minute + high_minute) // 2
        instant = epoch + datetime.timedelta(minutes=middle_minute)
        if _zone_offset_at(instant, zone) == offset_before:
            low_minute = middle_minute
        else:
            high_minute = middle_minute
    return epoch + datetime.timedelta(minutes=high_minute)
