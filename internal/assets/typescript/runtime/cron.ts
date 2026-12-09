// Schedules for generated triggers: read a schedule text, then list when it fires in a time zone.
// This is the TypeScript twin of the Go package internal/cron. Both pass internal/assets/conformance/cron_cases.json.
import { ScheduleError, ZoneError } from "./errors.ts";
import type { ScheduleErrorField } from "./errors.ts";

export type ScheduleForm = "cron" | "daily" | "weekday" | "every_minutes" | "every_hours";

/** A parsed schedule. Treat the fields as read-only. */
export interface Schedule {
  expression: string;
  form: ScheduleForm;
  canonical: string;
  minutes: number[];
  hours: number[];
  daysOfMonth: number[];
  months: number[];
  daysOfWeek: number[];
  dayOfMonthRestricted: boolean;
  dayOfWeekRestricted: boolean;
}

/** The longest expression (in UTF-8 bytes) that parseSchedule accepts. */
export const maxExpressionBytes = 256;

const cronFieldCount = 5;
const timeShorthandWordCount = 2;
const everyShorthandWordCount = 3;
const maxDigitsInNumber = 2;
const minutesInHour = 60;
const hoursInDay = 24;
const millisecondsInMinute = 60 * 1000;
const millisecondsInHour = 60 * millisecondsInMinute;
const millisecondsInDay = 24 * millisecondsInHour;
const largestDateMilliseconds = 8.64e15;
const probeDistanceMilliseconds = millisecondsInDay;

const allowedMinuteIntervals = [1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30];
const allowedHourIntervals = [1, 2, 3, 4, 6, 8, 12];
const longestDaysInMonth = [0, 31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];

interface FieldBounds {
  name: ScheduleErrorField;
  minimum: number;
  maximum: number;
  names: string[]; // names[i] means the value minimum + i
}

const minuteBounds: FieldBounds = { name: "minute", minimum: 0, maximum: 59, names: [] };
const hourBounds: FieldBounds = { name: "hour", minimum: 0, maximum: 23, names: [] };
const dayOfMonthBounds: FieldBounds = { name: "day_of_month", minimum: 1, maximum: 31, names: [] };
const monthBounds: FieldBounds = {
  name: "month",
  minimum: 1,
  maximum: 12,
  names: ["JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"],
};
const dayOfWeekBounds: FieldBounds = {
  name: "day_of_week",
  minimum: 0,
  maximum: 7,
  names: ["SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"],
};

/** Reads a schedule text: five cron fields, "daily HH:MM", "weekday HH:MM" or "every N minutes|hours". */
export function parseSchedule(expression: string): Schedule {
  // 1. Trim, then reject blank or too long input.
  const trimmedExpression = expression.replace(/^[ \t]+|[ \t]+$/g, "");
  if (isBlank(expression)) {
    throw new ScheduleError(expression, "expression", "empty", "the schedule is blank");
  }
  if (new TextEncoder().encode(trimmedExpression).length > maxExpressionBytes) {
    throw new ScheduleError(trimmedExpression, "expression", "too_long", `the schedule is longer than ${maxExpressionBytes} bytes`);
  }

  // 2. Split into words; only spaces and tabs may separate them.
  guardOnlySpacesAndTabsSeparate(trimmedExpression);
  const words = trimmedExpression.split(/[ \t]+/);
  const joinedExpression = words.join(" ");

  // 3. Send the words to the reader that knows this form.
  const firstWord = words[0].toLowerCase();
  if (firstWord === "daily" || firstWord === "weekday") {
    return parseDailyOrWeekday(joinedExpression, words);
  }
  if (firstWord === "every") {
    return parseEvery(joinedExpression, words);
  }
  if (firstWord.startsWith("@")) {
    throw new ScheduleError(joinedExpression, "expression", "syntax", 'macros like @daily are not supported; use "daily HH:MM"');
  }
  if (words.length === cronFieldCount) {
    return parseCronFields(joinedExpression, words);
  }
  throw new ScheduleError(joinedExpression, "expression", "field_count", "expected 5 fields: minute hour day-of-month month day-of-week");
}

// Says whether every character is white space, by Go's rules (not JavaScript's trim()).
function isBlank(text: string): boolean {
  for (const character of text) {
    if (!isGoSpace(character)) {
      return false;
    }
  }
  return true;
}

// Matches Go's unicode.IsSpace. JavaScript's /\s/ differs: it counts U+FEFF and misses U+0085.
function isGoSpace(character: string): boolean {
  const code = character.codePointAt(0)!;
  if ((code >= 0x09 && code <= 0x0d) || code === 0x20 || code === 0x85 || code === 0xa0 || code === 0x1680) {
    return true;
  }
  if (code >= 0x2000 && code <= 0x200a) {
    return true;
  }
  return code === 0x2028 || code === 0x2029 || code === 0x202f || code === 0x205f || code === 0x3000;
}

// Rejects newlines and other white space (besides space and tab) inside the expression.
function guardOnlySpacesAndTabsSeparate(expression: string): void {
  for (const character of expression) {
    if (isGoSpace(character) && character !== " " && character !== "\t") {
      throw new ScheduleError(expression, "expression", "syntax", "only spaces and tabs may separate fields");
    }
  }
}

// ---------------------------------------------------------------------------
// Cron fields
// ---------------------------------------------------------------------------

// Reads the five fields of a classic cron expression.
function parseCronFields(expression: string, words: string[]): Schedule {
  const minutes = parseField(expression, words[0], minuteBounds);
  const hours = parseField(expression, words[1], hourBounds);
  const daysOfMonth = parseField(expression, words[2], dayOfMonthBounds);
  const months = parseField(expression, words[3], monthBounds);
  const daysOfWeek = parseField(expression, words[4], dayOfWeekBounds);

  const schedule: Schedule = {
    expression,
    form: "cron",
    canonical: words.join(" ").toUpperCase(),
    minutes,
    hours,
    daysOfMonth,
    months,
    daysOfWeek: foldSundaySevenIntoZero(daysOfWeek),
    dayOfMonthRestricted: !words[2].startsWith("*"),
    dayOfWeekRestricted: !words[4].startsWith("*"),
  };
  guardScheduleCanFire(schedule);
  return schedule;
}

// Reads one whole field: a comma list of items. Returns sorted unique values.
function parseField(expression: string, text: string, bounds: FieldBounds): number[] {
  const isWanted: boolean[] = new Array(bounds.maximum + 1).fill(false);
  for (const part of text.split(",")) {
    for (const value of parseFieldPart(expression, part, bounds)) {
      isWanted[value] = true;
    }
  }
  const sortedValues: number[] = [];
  for (let value = bounds.minimum; value <= bounds.maximum; value = value + 1) {
    if (isWanted[value]) {
      sortedValues.push(value);
    }
  }
  return sortedValues;
}

// Reads one list item: *, n, a-b, */n or a-b/n.
function parseFieldPart(expression: string, part: string, bounds: FieldBounds): number[] {
  const slashIndex = part.indexOf("/");
  const hasStep = slashIndex >= 0;
  const baseText = hasStep ? part.slice(0, slashIndex) : part;
  const step = hasStep ? parseStep(expression, part.slice(slashIndex + 1), bounds) : 1;

  const [low, high] = parseRangeEnds(expression, baseText, hasStep, bounds);
  const values: number[] = [];
  for (let value = low; value <= high; value = value + step) {
    values.push(value);
  }
  return values;
}

// Turns the text before the "/" into its first and last value.
function parseRangeEnds(expression: string, baseText: string, hasStep: boolean, bounds: FieldBounds): [number, number] {
  if (baseText === "*") {
    return [bounds.minimum, bounds.maximum];
  }
  const dashIndex = baseText.indexOf("-");
  if (dashIndex < 0) {
    if (hasStep) {
      throw new ScheduleError(expression, bounds.name, "syntax", "a step needs * or a range before the /");
    }
    const value = parseFieldValue(expression, baseText, bounds);
    return [value, value];
  }
  const low = parseFieldValue(expression, baseText.slice(0, dashIndex), bounds);
  const high = parseFieldValue(expression, baseText.slice(dashIndex + 1), bounds);
  if (low > high) {
    throw new ScheduleError(expression, bounds.name, "reversed_range", `range ${JSON.stringify(baseText)} starts after it ends`);
  }
  return [low, high];
}

// Reads the number after a "/". It must be 1 or more and not larger than the field span.
function parseStep(expression: string, stepText: string, bounds: FieldBounds): number {
  if (!isShortNumber(stepText)) {
    throw new ScheduleError(expression, bounds.name, "syntax", `step ${JSON.stringify(stepText)} is not a number of 1 or 2 digits`);
  }
  const step = Number(stepText);
  if (step === 0) {
    throw new ScheduleError(expression, bounds.name, "syntax", "a step must be 1 or more");
  }
  const fieldSpan = bounds.maximum - bounds.minimum + 1;
  if (step > fieldSpan) {
    throw new ScheduleError(expression, bounds.name, "out_of_range", `step ${step} is larger than the field span ${fieldSpan}`);
  }
  return step;
}

// Reads one value: 1 or 2 ASCII digits, or a three-letter name in any case.
function parseFieldValue(expression: string, text: string, bounds: FieldBounds): number {
  if (isShortNumber(text)) {
    const value = Number(text);
    if (value < bounds.minimum || value > bounds.maximum) {
      throw new ScheduleError(expression, bounds.name, "out_of_range", `${value} is outside ${bounds.minimum}-${bounds.maximum}`);
    }
    return value;
  }
  const nameIndex = bounds.names.indexOf(text.toUpperCase());
  if (nameIndex >= 0) {
    return bounds.minimum + nameIndex;
  }
  throw new ScheduleError(expression, bounds.name, "syntax", `${JSON.stringify(text)} is not a number (1-2 digits) or a three-letter name`);
}

// True for 1 or 2 ASCII digits and nothing else (never Number() alone, which accepts "+5", "0x5" and "1e1").
function isShortNumber(text: string): boolean {
  return text.length > 0 && text.length <= maxDigitsInNumber && /^[0-9]+$/.test(text);
}

// Makes day 7 mean day 0, then sorts and removes duplicates.
function foldSundaySevenIntoZero(daysOfWeek: number[]): number[] {
  const isWanted: boolean[] = new Array(7).fill(false);
  for (const day of daysOfWeek) {
    isWanted[day % 7] = true;
  }
  const foldedDays: number[] = [];
  for (let day = 0; day < 7; day = day + 1) {
    if (isWanted[day]) {
      foldedDays.push(day);
    }
  }
  return foldedDays;
}

// Rejects a schedule whose day of month never exists in its months (like 30 February).
// It only checks when day of month is restricted and day of week is not, because otherwise the either-day rule applies.
function guardScheduleCanFire(schedule: Schedule): void {
  if (!schedule.dayOfMonthRestricted || schedule.dayOfWeekRestricted) {
    return;
  }
  for (const month of schedule.months) {
    for (const day of schedule.daysOfMonth) {
      if (day <= longestDaysInMonth[month]) {
        return;
      }
    }
  }
  throw new ScheduleError(schedule.expression, "day_of_month", "never_fires", `no selected month has the selected day of month ${schedule.daysOfMonth.join(",")}`);
}

// ---------------------------------------------------------------------------
// Shorthands: daily, weekday, every
// ---------------------------------------------------------------------------

// Reads "daily H:MM" or "weekday H:MM" (the words are the whole expression).
function parseDailyOrWeekday(expression: string, words: string[]): Schedule {
  if (words.length !== timeShorthandWordCount) {
    throw new ScheduleError(expression, "time", "syntax", `expected ${JSON.stringify(words[0])} followed by one time like 08:00`);
  }
  const [hour, minute] = parseTimeOfDay(expression, words[1]);
  const schedule: Schedule = {
    expression,
    form: "daily",
    canonical: `${minute} ${hour} * * *`,
    minutes: [minute],
    hours: [hour],
    daysOfMonth: integerRange(1, 31),
    months: integerRange(1, 12),
    daysOfWeek: integerRange(0, 6),
    dayOfMonthRestricted: false,
    dayOfWeekRestricted: false,
  };
  if (words[0].toLowerCase() === "weekday") {
    schedule.form = "weekday";
    schedule.canonical = `${minute} ${hour} * * 1-5`;
    schedule.daysOfWeek = integerRange(1, 5);
    schedule.dayOfWeekRestricted = true;
  }
  return schedule;
}

// Reads "H:MM" or "HH:MM" into an hour and a minute.
function parseTimeOfDay(expression: string, text: string): [number, number] {
  const parts = text.split(":");
  const looksLikeTime = parts.length === 2 && isShortNumber(parts[0]) && parts[1].length === 2 && isShortNumber(parts[1]);
  if (!looksLikeTime) {
    throw new ScheduleError(expression, "time", "syntax", `${JSON.stringify(text)} is not a time like 8:00 or 08:00`);
  }
  const hour = Number(parts[0]);
  const minute = Number(parts[1]);
  if (hour > hourBounds.maximum || minute > minuteBounds.maximum) {
    throw new ScheduleError(expression, "time", "out_of_range", `${JSON.stringify(text)} is outside 00:00-23:59`);
  }
  return [hour, minute];
}

// Reads "every N minutes" or "every N hours" (the words are the whole expression).
function parseEvery(expression: string, words: string[]): Schedule {
  if (words.length !== everyShorthandWordCount) {
    throw new ScheduleError(expression, "interval", "syntax", 'expected "every N minutes" or "every N hours"');
  }
  const unit = words[2].toLowerCase();
  const isMinutes = unit === "minute" || unit === "minutes";
  const isHours = unit === "hour" || unit === "hours";
  if (!isMinutes && !isHours) {
    throw new ScheduleError(expression, "interval", "syntax", `unit ${JSON.stringify(words[2])} must be minutes or hours`);
  }
  const interval = parseInterval(expression, words[1]);
  if (isMinutes) {
    return buildEveryMinutes(expression, interval);
  }
  return buildEveryHours(expression, interval);
}

// Reads the N of "every N ..." as a whole number of 1 or more.
function parseInterval(expression: string, text: string): number {
  if (!/^[0-9]+$/.test(text)) {
    throw new ScheduleError(expression, "interval", "syntax", `${JSON.stringify(text)} is not a whole number`);
  }
  const interval = Number(text);
  if (interval === 0) {
    throw new ScheduleError(expression, "interval", "out_of_range", `${JSON.stringify(text)} must be a whole number of 1 or more`);
  }
  return interval;
}

// Makes the schedule for "every N minutes".
function buildEveryMinutes(expression: string, interval: number): Schedule {
  guardIntervalIsAllowed(expression, interval, "minutes", allowedMinuteIntervals);
  return {
    expression,
    form: "every_minutes",
    canonical: interval === 1 ? "* * * * *" : `*/${interval} * * * *`,
    minutes: integerSteps(interval, minutesInHour),
    hours: integerRange(0, 23),
    daysOfMonth: integerRange(1, 31),
    months: integerRange(1, 12),
    daysOfWeek: integerRange(0, 6),
    dayOfMonthRestricted: false,
    dayOfWeekRestricted: false,
  };
}

// Makes the schedule for "every N hours".
function buildEveryHours(expression: string, interval: number): Schedule {
  guardIntervalIsAllowed(expression, interval, "hours", allowedHourIntervals);
  return {
    expression,
    form: "every_hours",
    canonical: interval === 1 ? "0 * * * *" : `0 */${interval} * * *`,
    minutes: [0],
    hours: integerSteps(interval, hoursInDay),
    daysOfMonth: integerRange(1, 31),
    months: integerRange(1, 12),
    daysOfWeek: integerRange(0, 6),
    dayOfMonthRestricted: false,
    dayOfWeekRestricted: false,
  };
}

// Rejects an N that does not divide 60 (minutes) or 24 (hours), and lists the allowed values.
function guardIntervalIsAllowed(expression: string, interval: number, unit: string, allowedIntervals: number[]): void {
  if (allowedIntervals.includes(interval)) {
    return;
  }
  throw new ScheduleError(expression, "interval", "uneven_interval", `every ${interval} ${unit} does not divide evenly; allowed values are ${allowedIntervals.join(", ")}`);
}

// Returns lowest, lowest+1, ... highest.
function integerRange(lowest: number, highest: number): number[] {
  const values: number[] = [];
  for (let value = lowest; value <= highest; value = value + 1) {
    values.push(value);
  }
  return values;
}

// Returns 0, step, 2*step ... below limit.
function integerSteps(step: number, limit: number): number[] {
  const values: number[] = [];
  for (let value = 0; value < limit; value = value + step) {
    values.push(value);
  }
  return values;
}

// ---------------------------------------------------------------------------
// Time zones
// ---------------------------------------------------------------------------

/** Returns the zone name when it is an IANA name (or UTC) that Intl knows. Stricter than Intl, never looser than Go. */
export function checkTimeZone(timeZone: string): string {
  if (timeZone.trim() === "") {
    throw new ZoneError(timeZone, "time zone is blank");
  }
  if (timeZone === "Local") {
    throw new ZoneError(timeZone, '"Local" depends on the host; name an IANA zone');
  }
  if (timeZone.startsWith("+") || timeZone.startsWith("-")) {
    throw new ZoneError(timeZone, "offset time zones are not supported; name an IANA zone");
  }
  let resolvedName = "";
  try {
    resolvedName = new Intl.DateTimeFormat("en-US", { timeZone }).resolvedOptions().timeZone;
  } catch (error) {
    throw new ZoneError(timeZone, "unknown time zone", error);
  }
  if (resolvedName !== timeZone && resolvedName.toLowerCase() === timeZone.toLowerCase()) {
    throw new ZoneError(timeZone, `time zone names are case-sensitive; use "${resolvedName}"`);
  }
  return timeZone;
}

// ---------------------------------------------------------------------------
// Fire times
// ---------------------------------------------------------------------------

/** Lists every instant t with from < t <= until at which the schedule fires in the zone, ascending, once each. */
export function nextFireTimes(schedule: Schedule, timeZone: string, from: Date, until: Date): Date[] {
  // 1. Check the inputs and stop early when there is nothing to do.
  checkTimeZone(timeZone);
  guardDatesAreValid(from, until);
  const fireTimes: Date[] = [];
  if (until.getTime() <= from.getTime() || schedule.minutes.length === 0 || schedule.hours.length === 0) {
    return fireTimes;
  }

  // 2. Walk each local calendar date of the window, one day wider on each side (a skipped day can move a match into the window).
  const firstDay = readWallClock(from.getTime(), timeZone);
  const lastDay = readWallClock(until.getTime(), timeZone);
  const lastDayMilliseconds = utcMilliseconds(lastDay.year, lastDay.month, lastDay.day, 12, 0) + millisecondsInDay;
  let dayMilliseconds = utcMilliseconds(firstDay.year, firstDay.month, firstDay.day, 12, 0) - millisecondsInDay;
  while (dayMilliseconds <= lastDayMilliseconds && Math.abs(dayMilliseconds) <= largestDateMilliseconds) {
    const day = new Date(dayMilliseconds);
    if (dayMatches(schedule, day.getUTCFullYear(), day.getUTCMonth() + 1, day.getUTCDate())) {
      appendFireTimesOfDay(fireTimes, schedule, timeZone, day, from.getTime(), until.getTime());
    }
    dayMilliseconds = dayMilliseconds + millisecondsInDay;
  }
  return fireTimes;
}

/** Returns how many times the schedule fires in (from, until]. */
export function countFireTimes(schedule: Schedule, timeZone: string, from: Date, until: Date): number {
  return nextFireTimes(schedule, timeZone, from, until).length;
}

/** Writes an instant as RFC 3339 text in the zone, with "Z" when the offset is zero (like Go's time.RFC3339). */
export function formatInTimeZone(instant: Date, timeZone: string): string {
  checkTimeZone(timeZone);
  guardDatesAreValid(instant);
  const wallClock = readWallClock(instant.getTime(), timeZone);
  const offsetMinutes = Math.trunc(zoneOffsetMilliseconds(instant.getTime(), timeZone) / millisecondsInMinute);
  const dateText = `${padNumber(wallClock.year, 4)}-${padNumber(wallClock.month, 2)}-${padNumber(wallClock.day, 2)}`;
  const timeText = `${padNumber(wallClock.hour, 2)}:${padNumber(wallClock.minute, 2)}:${padNumber(wallClock.second, 2)}`;
  if (offsetMinutes === 0) {
    return `${dateText}T${timeText}Z`;
  }
  const sign = offsetMinutes < 0 ? "-" : "+";
  const absoluteMinutes = Math.abs(offsetMinutes);
  const offsetText = `${padNumber(Math.floor(absoluteMinutes / 60), 2)}:${padNumber(absoluteMinutes % 60, 2)}`;
  return `${dateText}T${timeText}${sign}${offsetText}`;
}

// Throws a RangeError when any of the dates is invalid.
function guardDatesAreValid(...dates: Date[]): void {
  for (const date of dates) {
    if (Number.isNaN(date.getTime())) {
      throw new RangeError("date must be valid");
    }
  }
}

// Adds the fire times of one matching date (held at noon UTC) that are inside the window.
function appendFireTimesOfDay(fireTimes: Date[], schedule: Schedule, timeZone: string, day: Date, fromMilliseconds: number, untilMilliseconds: number): void {
  const year = day.getUTCFullYear();
  const month = day.getUTCMonth() + 1;
  const dayOfMonth = day.getUTCDate();
  const steadyOffset = findSteadyOffsetMilliseconds(year, month, dayOfMonth, timeZone);
  for (const hour of schedule.hours) {
    for (const minute of schedule.minutes) {
      const wallMilliseconds = utcMilliseconds(year, month, dayOfMonth, hour, minute);
      const instant = steadyOffset === undefined ? resolveWallClock(year, month, dayOfMonth, hour, minute, timeZone) : wallMilliseconds - steadyOffset;
      if (instant <= fromMilliseconds || instant > untilMilliseconds) {
        continue;
      }
      // Two matches inside a daylight saving gap land on the same instant; fire once.
      const lastFireTime = fireTimes[fireTimes.length - 1];
      if (lastFireTime !== undefined && lastFireTime.getTime() === instant) {
        continue;
      }
      fireTimes.push(new Date(instant));
    }
  }
}

// Returns the zone offset when it does not change anywhere near this date, so every minute can use plain arithmetic.
// Returns undefined near a daylight saving change, where resolveWallClock must look closer.
function findSteadyOffsetMilliseconds(year: number, month: number, day: number, timeZone: string): number | undefined {
  const noon = utcMilliseconds(year, month, day, 12, 0);
  const margin = millisecondsInDay + 12 * millisecondsInHour;
  const offsetBefore = zoneOffsetMilliseconds(noon - margin, timeZone);
  const offsetMiddle = zoneOffsetMilliseconds(noon, timeZone);
  const offsetAfter = zoneOffsetMilliseconds(noon + margin, timeZone);
  if (offsetBefore === offsetMiddle && offsetMiddle === offsetAfter) {
    return offsetMiddle;
  }
  return undefined;
}

// Says whether the schedule allows this calendar date.
// When both day fields are restricted, either one matching is enough. Otherwise both must match.
function dayMatches(schedule: Schedule, year: number, month: number, day: number): boolean {
  if (!schedule.months.includes(month)) {
    return false;
  }
  const weekday = new Date(utcMilliseconds(year, month, day, 12, 0)).getUTCDay();
  const dayOfMonthMatches = schedule.daysOfMonth.includes(day);
  const dayOfWeekMatches = schedule.daysOfWeek.includes(weekday);
  if (schedule.dayOfMonthRestricted && schedule.dayOfWeekRestricted) {
    return dayOfMonthMatches || dayOfWeekMatches;
  }
  return dayOfMonthMatches && dayOfWeekMatches;
}

// ---------------------------------------------------------------------------
// Wall clock <-> instant
// ---------------------------------------------------------------------------

interface WallClock {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  second: number;
}

const formatterByZone = new Map<string, Intl.DateTimeFormat>();

// Returns one cached formatter per zone (building a formatter is slow).
function formatterForZone(timeZone: string): Intl.DateTimeFormat {
  const cachedFormatter = formatterByZone.get(timeZone);
  if (cachedFormatter !== undefined) {
    return cachedFormatter;
  }
  const formatter = new Intl.DateTimeFormat("en-US", {
    timeZone,
    hourCycle: "h23",
    era: "narrow",
    year: "numeric",
    month: "numeric",
    day: "numeric",
    hour: "numeric",
    minute: "numeric",
    second: "numeric",
  });
  formatterByZone.set(timeZone, formatter);
  return formatter;
}

// Milliseconds of a UTC date made from the numbers, correct for years 0-99 too.
function utcMilliseconds(year: number, month: number, day: number, hour: number, minute: number): number {
  const date = new Date(0);
  date.setUTCFullYear(year, month - 1, day);
  date.setUTCHours(hour, minute, 0, 0);
  return date.getTime();
}

// Reads what the clock on the wall of the zone shows at an instant. Instants outside the Date range are pulled to its edge.
function readWallClock(instantMilliseconds: number, timeZone: string): WallClock {
  const limitedMilliseconds = Math.max(-largestDateMilliseconds, Math.min(largestDateMilliseconds, instantMilliseconds));
  const numbers: Record<string, string> = {};
  for (const part of formatterForZone(timeZone).formatToParts(new Date(limitedMilliseconds))) {
    numbers[part.type] = part.value;
  }
  // The era tells years before year 1 apart: 1 BC is year 0, 2 BC is year -1.
  const yearOfEra = Number(numbers.year);
  const year = numbers.era.startsWith("B") ? 1 - yearOfEra : yearOfEra;
  return {
    year,
    month: Number(numbers.month),
    day: Number(numbers.day),
    hour: Number(numbers.hour) % 24,
    minute: Number(numbers.minute),
    second: Number(numbers.second),
  };
}

// Returns the zone's offset from UTC at an instant, in milliseconds (whole seconds).
function zoneOffsetMilliseconds(instantMilliseconds: number, timeZone: string): number {
  const wall = readWallClock(instantMilliseconds, timeZone);
  const wallAsUtc = utcMilliseconds(wall.year, wall.month, wall.day, wall.hour, wall.minute) + wall.second * 1000;
  const wholeSeconds = Math.floor(instantMilliseconds / 1000) * 1000;
  return wallAsUtc - wholeSeconds;
}

// Turns a local wall clock time into one instant (milliseconds), even at a daylight saving change.
// A time that happens twice gives the earlier instant. A time that never happens (a gap) gives the first instant after the gap.
function resolveWallClock(year: number, month: number, day: number, hour: number, minute: number, timeZone: string): number {
  const wallAsUtc = utcMilliseconds(year, month, day, hour, minute);
  const offsetBefore = zoneOffsetMilliseconds(wallAsUtc - probeDistanceMilliseconds, timeZone);
  const offsetAfter = zoneOffsetMilliseconds(wallAsUtc + probeDistanceMilliseconds, timeZone);

  // Try both offsets and keep the instants whose local reading is the wall clock.
  const candidateOffsets = offsetBefore === offsetAfter ? [offsetBefore] : [offsetBefore, offsetAfter];
  let earliestMatch: number | undefined;
  for (const offset of candidateOffsets) {
    const instant = wallAsUtc - offset;
    if (!readsAsWallClock(instant, wallAsUtc, timeZone)) {
      continue;
    }
    if (earliestMatch === undefined || instant < earliestMatch) {
      earliestMatch = instant;
    }
  }
  if (earliestMatch !== undefined) {
    return earliestMatch;
  }

  // No match means the clock jumped over this time: use the first instant after the gap.
  return findFirstMinuteAfterGap(wallAsUtc, offsetBefore, timeZone);
}

// Says whether the instant shows the wanted wall clock time (to the minute) in the zone.
function readsAsWallClock(instantMilliseconds: number, wallAsUtc: number, timeZone: string): boolean {
  const local = readWallClock(instantMilliseconds, timeZone);
  return utcMilliseconds(local.year, local.month, local.day, local.hour, local.minute) === wallAsUtc;
}

// Binary search, one minute at a time, for the first minute whose offset is no longer the offset from before the gap.
function findFirstMinuteAfterGap(wallAsUtc: number, offsetBefore: number, timeZone: string): number {
  let lowMinute = Math.floor((wallAsUtc - probeDistanceMilliseconds) / millisecondsInMinute); // still the old offset
  let highMinute = Math.ceil((wallAsUtc - offsetBefore) / millisecondsInMinute); // already the new offset
  while (highMinute - lowMinute > 1) {
    const middleMinute = Math.floor((lowMinute + highMinute) / 2);
    if (zoneOffsetMilliseconds(middleMinute * millisecondsInMinute, timeZone) === offsetBefore) {
      lowMinute = middleMinute;
    } else {
      highMinute = middleMinute;
    }
  }
  return highMinute * millisecondsInMinute;
}

// Pads a number with leading zeros.
function padNumber(value: number, width: number): string {
  return String(value).padStart(width, "0");
}

