import { test } from "node:test";
import assert from "node:assert/strict";
import { checkTimeZone, countFireTimes, formatInTimeZone, nextFireTimes, parseSchedule } from "./cron.ts";
import { ScheduleError, ZoneError } from "./errors.ts";

// Returns the fire times of an expression as RFC 3339 text in the zone.
function cronTestFireTexts(expression: string, timeZone: string, from: string, until: string): string[] {
  const schedule = parseSchedule(expression);
  const instants = nextFireTimes(schedule, timeZone, new Date(from), new Date(until));
  return instants.map((instant) => formatInTimeZone(instant, timeZone));
}

// Asserts that an expression fails with a ScheduleError of the given field and kind.
function cronTestAssertScheduleError(expression: string, field: string, kind: string): void {
  assert.throws(
    () => parseSchedule(expression),
    (error: unknown) => {
      assert.ok(error instanceof ScheduleError, `${JSON.stringify(expression)} must throw ScheduleError`);
      assert.equal(error.field, field, `${JSON.stringify(expression)} field`);
      assert.equal(error.kind, kind, `${JSON.stringify(expression)} kind`);
      return true;
    },
  );
}

function cronTestRange(first: number, last: number): number[] {
  const values: number[] = [];
  for (let value = first; value <= last; value = value + 1) {
    values.push(value);
  }
  return values;
}

// T06 (R06): parseSchedule reads cron fields like the Go package.
test("parseSchedule reads cron fields like the Go package", () => {
  const prd = parseSchedule("  0 9,13,18  * * 1-5 ");
  assert.equal(prd.expression, "0 9,13,18 * * 1-5");
  assert.equal(prd.form, "cron");
  assert.equal(prd.canonical, "0 9,13,18 * * 1-5");
  assert.deepEqual(prd.minutes, [0]);
  assert.deepEqual(prd.hours, [9, 13, 18]);
  assert.deepEqual(prd.daysOfMonth, cronTestRange(1, 31));
  assert.deepEqual(prd.months, cronTestRange(1, 12));
  assert.deepEqual(prd.daysOfWeek, [1, 2, 3, 4, 5]);
  assert.equal(prd.dayOfMonthRestricted, false);
  assert.equal(prd.dayOfWeekRestricted, true);

  const named = parseSchedule("0 9 * jan-Mar mon-fri");
  assert.equal(named.canonical, "0 9 * JAN-MAR MON-FRI");
  assert.deepEqual(named.months, [1, 2, 3]);
  assert.deepEqual(named.daysOfWeek, [1, 2, 3, 4, 5]);

  assert.deepEqual(parseSchedule("1,1,1 * * * *").minutes, [1]);
  assert.deepEqual(parseSchedule("3,1,2 * * * *").minutes, [1, 2, 3]);

  assert.deepEqual(parseSchedule("0 9 * * 7").daysOfWeek, [0]);
  assert.deepEqual(parseSchedule("0 9 * * 0-7").daysOfWeek, cronTestRange(0, 6));
  const everyOther = parseSchedule("0 9 * * */2");
  assert.deepEqual(everyOther.daysOfWeek, [0, 2, 4, 6]);
  assert.equal(everyOther.dayOfWeekRestricted, false);

  const bothDays = parseSchedule("0 0 31 2 1");
  assert.equal(bothDays.dayOfMonthRestricted, true);
  assert.equal(bothDays.dayOfWeekRestricted, true);
});

// T07 (R06): parseSchedule reads daily weekday and every shorthands.
test("parseSchedule reads daily weekday and every shorthands", () => {
  const daily = parseSchedule("Daily 7:05");
  assert.equal(daily.form, "daily");
  assert.equal(daily.canonical, "5 7 * * *");
  assert.deepEqual(daily.minutes, [5]);
  assert.deepEqual(daily.hours, [7]);
  assert.equal(parseSchedule("daily 09:00").canonical, "0 9 * * *");
  assert.equal(parseSchedule("DAILY 9:00").canonical, "0 9 * * *");

  const weekday = parseSchedule("weekday 08:00");
  assert.equal(weekday.form, "weekday");
  assert.equal(weekday.canonical, "0 8 * * 1-5");
  assert.deepEqual(weekday.daysOfWeek, [1, 2, 3, 4, 5]);

  const allowedMinutes = [1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30];
  for (const interval of allowedMinutes) {
    const expectedCanonical = interval === 1 ? "* * * * *" : `*/${interval} * * * *`;
    const word = interval === 1 ? "minute" : "minutes";
    const schedule = parseSchedule(`every ${interval} ${word}`);
    assert.equal(schedule.form, "every_minutes");
    assert.equal(schedule.canonical, expectedCanonical);
    // plural and singular are both accepted for every N
    assert.equal(parseSchedule(`Every ${interval} MINUTES`).canonical, expectedCanonical);
    assert.equal(parseSchedule(`every ${interval} minute`).canonical, expectedCanonical);
  }
  const allowedHours = [1, 2, 3, 4, 6, 8, 12];
  for (const interval of allowedHours) {
    const expectedCanonical = interval === 1 ? "0 * * * *" : `0 */${interval} * * *`;
    const schedule = parseSchedule(`every ${interval} hours`);
    assert.equal(schedule.form, "every_hours");
    assert.equal(schedule.canonical, expectedCanonical);
    assert.equal(parseSchedule(`every ${interval} hour`).canonical, expectedCanonical);
  }
});

// T08 (R07): parseSchedule rejects blank long and wrong-count expressions.
test("parseSchedule rejects blank long and wrong-count expressions", () => {
  for (const blank of ["", "   ", "\t", " ", "　", " \t 　 "]) {
    cronTestAssertScheduleError(blank, "expression", "empty");
  }
  cronTestAssertScheduleError("0 0 0 * * *", "expression", "field_count");
  cronTestAssertScheduleError("0 0 *", "expression", "field_count");
  cronTestAssertScheduleError("x ".repeat(300), "expression", "too_long");

  // E06: bytes, not UTF-16 units.
  cronTestAssertScheduleError("é".repeat(129), "expression", "too_long");
});

// T09 (R08): parseSchedule rejects bad fields with the Go field and kind.
test("parseSchedule rejects bad fields with the Go field and kind", () => {
  const table: Array<[string, string, string]> = [
    ["60 * * * *", "minute", "out_of_range"],
    ["* 24 * * *", "hour", "out_of_range"],
    ["* * 0 * *", "day_of_month", "out_of_range"],
    ["* * 32 * *", "day_of_month", "out_of_range"],
    ["* * * 13 *", "month", "out_of_range"],
    ["* * * * 8", "day_of_week", "out_of_range"],
    ["*/61 * * * *", "minute", "out_of_range"],
    ["5-1 * * * *", "minute", "reversed_range"],
    ["0 0 * * FRI-MON", "day_of_week", "reversed_range"],
    ["*/0 * * * *", "minute", "syntax"],
    ["5/15 * * * *", "minute", "syntax"],
    ["1,,2 * * * *", "minute", "syntax"],
    ["1, * * * *", "minute", "syntax"],
    ["+5 * * * *", "minute", "syntax"],
    ["0x5 * * * *", "minute", "syntax"],
    ["1e1 * * * *", "minute", "syntax"],
    ["005 * * * *", "minute", "syntax"],
    ["0 0 * * MONDAY", "day_of_week", "syntax"],
    ["0 0 L * *", "day_of_month", "syntax"],
    ["0 0 * * 1#2", "day_of_week", "syntax"],
    ["0 0 ? * *", "day_of_month", "syntax"],
    ["0 0 30 2 *", "day_of_month", "never_fires"],
    ["0 0 31 4,6,9,11 *", "day_of_month", "never_fires"],
    ["daily 24:00", "time", "out_of_range"],
    ["daily 08:60", "time", "out_of_range"],
    ["daily 8:5", "time", "syntax"],
    ["weekday 8.00", "time", "syntax"],
    ["every 0 minutes", "interval", "out_of_range"],
    ["every 5 days", "interval", "syntax"],
    ["every 7 minutes", "interval", "uneven_interval"],
    ["every 45 minutes", "interval", "uneven_interval"],
    ["every 60 minutes", "interval", "uneven_interval"],
    ["every 5 hours", "interval", "uneven_interval"],
    ["every 24 hours", "interval", "uneven_interval"],
    // E07 of this spec: Number() alone would accept these.
    ["+5 * * * *", "minute", "syntax"],
  ];
  for (const [expression, field, kind] of table) {
    cronTestAssertScheduleError(expression, field, kind);
  }

  assert.throws(
    () => parseSchedule("every 7 minutes"),
    (error: unknown) => {
      assert.ok(error instanceof ScheduleError);
      assert.ok(error.reason.includes("15") && error.reason.includes("30"), "reason lists the allowed values");
      return true;
    },
  );
});

// T10 (R09): day matching uses either rule only when both day fields are restricted.
test("day matching uses either rule only when both day fields are restricted", () => {
  const either = parseSchedule("30 4 1,15 * 5");
  assert.equal(countFireTimes(either, "UTC", new Date("2026-12-01T00:00:00Z"), new Date("2027-01-01T00:00:00Z")), 6);

  const februaryMondays = cronTestFireTexts("0 0 31 2 1", "UTC", "2026-02-01T00:00:00Z", "2026-03-01T00:00:00Z");
  assert.deepEqual(februaryMondays, [
    "2026-02-02T00:00:00Z",
    "2026-02-09T00:00:00Z",
    "2026-02-16T00:00:00Z",
    "2026-02-23T00:00:00Z",
  ]);

  // "*/2" starts with "*", so day of month is unrestricted and both fields must match.
  const bothMustMatch = parseSchedule("0 0 */2 * 1");
  assert.equal(bothMustMatch.dayOfMonthRestricted, false);
  assert.deepEqual(
    cronTestFireTexts("0 0 */2 * 1", "UTC", "2026-12-01T00:00:00Z", "2027-01-01T00:00:00Z"),
    ["2026-12-07T00:00:00Z", "2026-12-21T00:00:00Z"],
  );
  // "1-31" starts with a digit, so it is restricted.
  assert.equal(parseSchedule("0 0 1-31 * *").dayOfMonthRestricted, true);
});

// T11 (R10): nextFireTimes returns ascending whole minutes in a half-open window.
test("nextFireTimes returns ascending whole minutes in a half-open window", () => {
  const schedule = parseSchedule("daily 09:00");
  const nine = new Date("2026-06-01T09:00:00Z");

  // E10: 08:59:30 to 09:00:00 includes 09:00:00 (until is inclusive).
  assert.deepEqual(nextFireTimes(schedule, "UTC", new Date("2026-06-01T08:59:30Z"), nine), [nine]);
  assert.deepEqual(nextFireTimes(schedule, "UTC", new Date("2026-06-01T08:59:30.500Z"), nine), [nine]);
  // from is exclusive on a whole minute.
  assert.deepEqual(nextFireTimes(schedule, "UTC", nine, new Date("2026-06-01T10:00:00Z")), []);

  // E09: empty windows.
  assert.deepEqual(nextFireTimes(schedule, "UTC", nine, nine), []);
  assert.deepEqual(nextFireTimes(schedule, "UTC", nine, new Date("2026-05-01T00:00:00Z")), []);
  assert.equal(countFireTimes(schedule, "UTC", nine, nine), 0);

  const quarter = parseSchedule("*/15 * * * *");
  const first = new Date("2026-06-01T00:00:00Z");
  const middle = new Date("2026-06-01T07:20:00Z");
  const last = new Date("2026-06-02T00:00:00Z");
  const all = nextFireTimes(quarter, "UTC", first, last);
  const before = nextFireTimes(quarter, "UTC", first, middle);
  const after = nextFireTimes(quarter, "UTC", middle, last);
  assert.equal(before.length + after.length, all.length);
  assert.equal(all.length, 96);
  for (let index = 0; index < all.length; index = index + 1) {
    assert.equal(all[index]!.getTime() % 60000, 0);
    if (index > 0) {
      assert.ok(all[index]!.getTime() > all[index - 1]!.getTime(), "strictly ascending");
    }
  }
});

// T12 (R11): fire times move past DST gaps and fire once in repeats.
test("fire times move past DST gaps and fire once in repeats", () => {
  assert.deepEqual(
    cronTestFireTexts("30 2 * * *", "America/New_York", "2026-03-07T00:00:00-05:00", "2026-03-10T00:00:00-04:00"),
    ["2026-03-07T02:30:00-05:00", "2026-03-08T03:00:00-04:00", "2026-03-09T02:30:00-04:00"],
  );
  assert.deepEqual(
    cronTestFireTexts("30 1 * * *", "America/New_York", "2026-10-31T00:00:00-04:00", "2026-11-03T00:00:00-05:00"),
    ["2026-10-31T01:30:00-04:00", "2026-11-01T01:30:00-04:00", "2026-11-02T01:30:00-05:00"],
  );
  assert.deepEqual(
    cronTestFireTexts("30 2 * * *", "Europe/Berlin", "2026-03-28T12:00:00+01:00", "2026-03-30T12:00:00+02:00"),
    ["2026-03-29T03:00:00+02:00", "2026-03-30T02:30:00+02:00"],
  );
  assert.deepEqual(
    cronTestFireTexts("15 2 * * *", "Australia/Lord_Howe", "2026-10-03T12:00:00+10:30", "2026-10-05T12:00:00+11:00"),
    ["2026-10-04T02:30:00+11:00", "2026-10-05T02:15:00+11:00"],
  );
  assert.deepEqual(
    cronTestFireTexts("45 1 * * *", "Australia/Lord_Howe", "2026-04-04T12:00:00+11:00", "2026-04-06T12:00:00+10:30"),
    ["2026-04-05T01:45:00+11:00", "2026-04-06T01:45:00+10:30"],
  );
  assert.deepEqual(
    cronTestFireTexts("daily 09:00", "Pacific/Apia", "2011-12-29T00:00:00-10:00", "2012-01-01T00:00:00+14:00"),
    ["2011-12-29T09:00:00-10:00", "2011-12-31T00:00:00+14:00", "2011-12-31T09:00:00+14:00"],
  );
  // Two wall times in the gap move to the same instant and fire once.
  assert.deepEqual(
    cronTestFireTexts("0,30 2 * * *", "America/New_York", "2026-03-08T00:00:00-05:00", "2026-03-08T12:00:00-04:00"),
    ["2026-03-08T03:00:00-04:00"],
  );
});

// T13 (R12): day 31 and 29 February fire only when the day exists.
test("day 31 and 29 February fire only when the day exists", () => {
  const day31 = parseSchedule("0 0 31 * *");
  const from2026 = new Date("2026-01-01T00:00:00Z");
  const until2026 = new Date("2027-01-01T00:00:00Z");
  const fires = nextFireTimes(day31, "UTC", from2026, until2026);
  assert.equal(fires.length, 7);
  assert.equal(countFireTimes(day31, "UTC", from2026, until2026), fires.length);

  const leapDay = parseSchedule("0 12 29 2 *");
  const leapFires = nextFireTimes(leapDay, "UTC", new Date("2096-01-01T00:00:00Z"), new Date("2105-01-01T00:00:00Z"));
  assert.deepEqual(
    leapFires.map((instant) => instant.toISOString()),
    ["2096-02-29T12:00:00.000Z", "2104-02-29T12:00:00.000Z"],
  );
  assert.equal(countFireTimes(leapDay, "UTC", new Date("2100-01-01T00:00:00Z"), new Date("2101-01-01T00:00:00Z")), 0);
});

// T14 (R13, R14): checkTimeZone rejects names Go rejects and fire functions check the zone.
test("checkTimeZone rejects names Go rejects and fire functions check the zone", () => {
  assert.equal(checkTimeZone("UTC"), "UTC");
  assert.equal(checkTimeZone("America/New_York"), "America/New_York");
  assert.equal(checkTimeZone("Europe/London"), "Europe/London");

  for (const badName of ["", "  ", "Local", "Mars/Base", "../etc/passwd", "america/new_york"]) {
    assert.throws(() => checkTimeZone(badName), ZoneError, JSON.stringify(badName));
  }
  assert.throws(
    () => checkTimeZone("Mars/Base"),
    (error: unknown) => {
      assert.ok(error instanceof ZoneError);
      assert.ok(error.cause instanceof RangeError, "unknown names keep the RangeError cause");
      return true;
    },
  );
  assert.throws(
    () => checkTimeZone("america/new_york"),
    (error: unknown) => {
      assert.ok(error instanceof ZoneError);
      assert.ok(error.reason.includes("America/New_York"));
      return true;
    },
  );

  const schedule = parseSchedule("daily 09:00");
  const from = new Date("2026-06-01T00:00:00Z");
  const until = new Date("2026-06-02T00:00:00Z");
  assert.throws(() => nextFireTimes(schedule, "Mars/Base", from, until), ZoneError);
  assert.throws(() => countFireTimes(schedule, "Local", from, until), ZoneError);

  // E11
  assert.throws(() => nextFireTimes(schedule, "UTC", new Date("bad"), until), RangeError);
  assert.throws(() => nextFireTimes(schedule, "UTC", from, new Date("bad")), RangeError);
  assert.throws(() => countFireTimes(schedule, "UTC", new Date("bad"), until), RangeError);
  assert.throws(() => countFireTimes(schedule, "UTC", from, new Date("bad")), RangeError);
});

// T15 (R15): formatInTimeZone writes RFC 3339 like Go.
test("formatInTimeZone writes RFC 3339 like Go", () => {
  assert.equal(formatInTimeZone(new Date("2026-01-15T09:00:00Z"), "UTC"), "2026-01-15T09:00:00Z");
  assert.equal(formatInTimeZone(new Date("2026-01-15T09:00:00Z"), "Europe/London"), "2026-01-15T09:00:00Z");
  assert.equal(formatInTimeZone(new Date("2026-03-08T07:00:00Z"), "America/New_York"), "2026-03-08T03:00:00-04:00");
  assert.equal(formatInTimeZone(new Date("2026-01-15T14:00:00Z"), "America/New_York"), "2026-01-15T09:00:00-05:00");
  assert.equal(formatInTimeZone(new Date("2026-07-01T00:00:00Z"), "Australia/Lord_Howe"), "2026-07-01T10:30:00+10:30");
  assert.equal(formatInTimeZone(new Date("2025-12-31T10:00:00Z"), "Pacific/Kiritimati"), "2026-01-01T00:00:00+14:00");
});

// T45 (E-A01..E-A07, E-A09; R06-R08): parse edge cases around Unicode, length, ranges with 7, and dispatch order.
test("parseSchedule handles unicode, byte lengths, ranges with 7 and dispatch order", () => {
  // White space follows Go's unicode.IsSpace: U+FEFF is not space, U+0085 is.
  cronTestAssertScheduleError("\uFEFF", "expression", "field_count");
  cronTestAssertScheduleError("0 0 * * *\uFEFF", "day_of_week", "syntax");
  cronTestAssertScheduleError("0 0 * * *\u0085", "expression", "syntax");
  // The 256 byte boundary, measured after trimming, in UTF-8 bytes.
  const longMinuteField = "1" + ",1".repeat(122) + ",10";
  const exactly256 = `${longMinuteField} * * * *`;
  assert.equal(new TextEncoder().encode(exactly256).length, 256);
  assert.doesNotThrow(() => parseSchedule(exactly256));
  assert.doesNotThrow(() => parseSchedule(`  ${exactly256}  `), "padding is trimmed before counting");
  cronTestAssertScheduleError(`${longMinuteField}0 * * * *`, "expression", "too_long");
  // 128 two-byte letters are exactly 256 bytes: not too long, but not a valid field either.
  assert.throws(
    () => parseSchedule("é".repeat(128)),
    (error: unknown) => {
      assert.ok(error instanceof ScheduleError);
      assert.notEqual(error.kind, "too_long");
      return true;
    },
  );

  // Non-ASCII digits and emoji are syntax errors on the right field.
  cronTestAssertScheduleError("５ * * * *", "minute", "syntax");
  cronTestAssertScheduleError("0 😀 * * *", "hour", "syntax");
  const mixedCase = parseSchedule("0 9 * jAn MoN");
  assert.equal(mixedCase.canonical, "0 9 * JAN MON");
  assert.deepEqual(mixedCase.months, [1]);
  assert.deepEqual(mixedCase.daysOfWeek, [1]);

  // Steps, ranges and Sunday written as 7.
  cronTestAssertScheduleError("1-5/0 * * * *", "minute", "syntax");
  cronTestAssertScheduleError("5-1/2 * * * *", "minute", "reversed_range");
  cronTestAssertScheduleError("0-60 * * * *", "minute", "out_of_range");
  assert.deepEqual(parseSchedule("0 0 * * 5-7").daysOfWeek, [0, 5, 6]);
  assert.deepEqual(parseSchedule("0 0 * * 7-7").daysOfWeek, [0]);
  assert.deepEqual(parseSchedule("0 0 * * 0,7").daysOfWeek, [0]);

  // "@" is checked before the field count.
  cronTestAssertScheduleError("@daily", "expression", "syntax");
  cronTestAssertScheduleError("@reboot", "expression", "syntax");
  cronTestAssertScheduleError("@daily x y z w", "expression", "syntax");

  // Wrong word counts for shorthands are always a ScheduleError.
  for (const expression of ["daily", "daily 09:00 extra", "every 5", "every 5 minutes now", "weekday 9:00 x"]) {
    assert.throws(() => parseSchedule(expression), ScheduleError, expression);
  }
  assert.equal(parseSchedule("every 1 minute").canonical, "* * * * *");
});

// T46 (E-B02, E-B03, E-B06, E-B08, E-H08; R10-R12): window boundaries, speed, extreme dates, ahead-of-UTC zones, purity.
test("fire windows stay correct and fast at extremes and give the same answer twice", () => {
  // A year of every-minute fire times is counted quickly.
  const everyMinute = parseSchedule("every 1 minute");
  const startedAt = Date.now();
  const yearCount = countFireTimes(everyMinute, "America/New_York", new Date("2026-01-01T00:00:00Z"), new Date("2027-01-01T00:00:00Z"));
  // R11: a wall-clock time that happens twice fires once. On 2026-11-01 New York repeats 01:00-01:59, so 60 minutes
  // fire once: 525600 - 60 = 525540. Go's cron.CountFireTimes gives the same number.
  assert.equal(yearCount, 525540);
  const utcYearCount = countFireTimes(everyMinute, "UTC", new Date("2026-01-01T00:00:00Z"), new Date("2027-01-01T00:00:00Z"));
  assert.equal(utcYearCount, 525600);
  assert.ok(Date.now() - startedAt < 10000, "a year of minutes must be counted in seconds, not minutes");

  // The earliest and the latest representable days do not overflow.
  const daily = parseSchedule("daily 09:00");
  const earliest = nextFireTimes(daily, "UTC", new Date("0001-01-01T00:00:00Z"), new Date("0001-01-03T12:00:00Z"));
  assert.equal(earliest.length, 3);
  const latestUntil = new Date(8.64e15);
  const latest = nextFireTimes(daily, "UTC", new Date(8.64e15 - 3 * 86400000), latestUntil);
  for (const instant of latest) {
    assert.ok(instant.getTime() <= latestUntil.getTime());
  }

  // Zones far ahead of and behind UTC around a new year.
  assert.deepEqual(
    cronTestFireTexts("0 0 1 1 *", "Pacific/Kiritimati", "2025-12-30T00:00:00Z", "2026-01-02T00:00:00Z"),
    ["2026-01-01T00:00:00+14:00"],
  );
  assert.deepEqual(
    cronTestFireTexts("0 0 31 12 *", "Pacific/Pago_Pago", "2025-12-30T00:00:00Z", "2026-01-01T00:00:00Z"),
    ["2025-12-31T00:00:00-11:00"],
  );

  // Pure: the same call twice gives the same answer.
  const schedule = parseSchedule("*/30 8-10 * * 1-5");
  const first = nextFireTimes(schedule, "Europe/Berlin", new Date("2026-03-27T00:00:00Z"), new Date("2026-04-01T00:00:00Z"));
  const second = nextFireTimes(schedule, "Europe/Berlin", new Date("2026-03-27T00:00:00Z"), new Date("2026-04-01T00:00:00Z"));
  assert.deepEqual(first, second);
});

// T47 (E-C01..E-C03; R14, D05): zone name edge cases, TS never looser than Go.
test("checkTimeZone is never looser than Go for odd names", () => {
  assert.equal(checkTimeZone("Etc/UTC"), "Etc/UTC");
  assert.equal(checkTimeZone("US/Pacific"), "US/Pacific", "link names are valid in Go");
  assert.equal(checkTimeZone("Etc/GMT+5"), "Etc/GMT+5");
  for (const badName of ["utc", " UTC", "UTC ", "UTC\n", "+05:30", "Z", "ａmerica/New_York", "A".repeat(10000)]) {
    assert.throws(() => checkTimeZone(badName), ZoneError, JSON.stringify(badName.slice(0, 20)));
  }
  assert.throws(
    () => checkTimeZone("A".repeat(10000)),
    (error: unknown) => {
      assert.ok(error instanceof ZoneError);
      assert.ok(error.message.length < 400, "the message quotes and cuts the name");
      return true;
    },
  );
});

// T48 (E-C05, E-C06; R15): formatInTimeZone with a 45 minute offset, an invalid Date, and sub-hour zones.
test("formatInTimeZone writes a 45 minute offset and refuses an invalid Date", () => {
  assert.equal(formatInTimeZone(new Date("2026-01-01T00:00:00Z"), "Asia/Kathmandu"), "2026-01-01T05:45:00+05:45");
  assert.equal(formatInTimeZone(new Date("2026-01-01T00:00:00Z"), "Asia/Kolkata"), "2026-01-01T05:30:00+05:30");
  assert.ok(!formatInTimeZone(new Date("2026-01-01T00:00:00Z"), "UTC").includes("-00:00"));
  assert.throws(() => formatInTimeZone(new Date("bad"), "UTC"), RangeError);
  assert.throws(() => formatInTimeZone(new Date("2026-01-01T00:00:00Z"), "america/new_york"), ZoneError);
});
