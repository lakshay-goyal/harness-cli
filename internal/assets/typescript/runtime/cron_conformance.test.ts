import { describe, test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { countFireTimes, formatInTimeZone, nextFireTimes, parseSchedule } from "./cron.ts";
import { ScheduleError } from "./errors.ts";

interface ConformanceParseCase {
  id: string;
  expression: string;
  expect_canonical?: string;
  expect_error?: { field: string; kind: string };
}
interface ConformanceFireCase {
  id: string;
  expression: string;
  timezone: string;
  from: string;
  until: string;
  expect_count: number;
  expect_fire_times?: string[];
}
interface ConformanceFile {
  schema_version: number;
  rules: Record<string, string>;
  parse_cases: ConformanceParseCase[];
  fire_cases: ConformanceFireCase[];
}

// Checks the shape of a parsed cron_cases.json and returns it. Fails loudly, never silently passes.
function loadConformanceCases(parsed: unknown): ConformanceFile {
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
    throw new Error("cron_cases.json must be a JSON object");
  }
  const file = parsed as Record<string, unknown>;
  if (file["schema_version"] !== 1) {
    throw new Error(`unsupported cron_cases.json schema_version ${String(file["schema_version"])}`);
  }
  if (typeof file["rules"] !== "object" || file["rules"] === null) {
    throw new Error("cron_cases.json has no rules");
  }
  const parseCases = file["parse_cases"];
  const fireCases = file["fire_cases"];
  if (!Array.isArray(parseCases) || parseCases.length === 0) {
    throw new Error("cron_cases.json has no parse_cases");
  }
  if (!Array.isArray(fireCases) || fireCases.length === 0) {
    throw new Error("cron_cases.json has no fire_cases");
  }
  for (const parseCase of parseCases as ConformanceParseCase[]) {
    const hasCanonical = parseCase.expect_canonical !== undefined;
    const hasError = parseCase.expect_error !== undefined;
    if (hasCanonical === hasError) {
      throw new Error(`parse case ${parseCase.id} needs exactly one of expect_canonical and expect_error`);
    }
  }
  return file as unknown as ConformanceFile;
}

const conformancePath = fileURLToPath(new URL("../../conformance/cron_cases.json", import.meta.url));
const conformanceFile = loadConformanceCases(JSON.parse(readFileSync(conformancePath, "utf8")));

// T16 (R16): the runtime passes every shared cron parse and fire case.
describe("the runtime passes every shared cron parse and fire case", () => {
  for (const parseCase of conformanceFile.parse_cases) {
    test(`parse case ${parseCase.id}`, () => {
      if (parseCase.expect_canonical !== undefined) {
        assert.equal(parseSchedule(parseCase.expression).canonical, parseCase.expect_canonical);
        return;
      }
      const expected = parseCase.expect_error!;
      assert.throws(
        () => parseSchedule(parseCase.expression),
        (error: unknown) => {
          assert.ok(error instanceof ScheduleError);
          assert.equal(error.field, expected.field);
          assert.equal(error.kind, expected.kind);
          return true;
        },
      );
    });
  }
  for (const fireCase of conformanceFile.fire_cases) {
    test(`fire case ${fireCase.id}`, () => {
      const schedule = parseSchedule(fireCase.expression);
      const from = new Date(fireCase.from);
      const until = new Date(fireCase.until);
      const instants = nextFireTimes(schedule, fireCase.timezone, from, until);
      assert.equal(instants.length, fireCase.expect_count);
      assert.equal(countFireTimes(schedule, fireCase.timezone, from, until), fireCase.expect_count);
      if (fireCase.expect_fire_times === undefined) {
        return;
      }
      assert.equal(instants.length, fireCase.expect_fire_times.length);
      for (let index = 0; index < instants.length; index = index + 1) {
        const expectedText = fireCase.expect_fire_times[index]!;
        assert.equal(instants[index]!.getTime(), new Date(expectedText).getTime(), `${fireCase.id} instant ${index}`);
        assert.equal(formatInTimeZone(instants[index]!, fireCase.timezone), expectedText);
      }
    });
  }
});

// T17 (R16): the conformance test refuses an unknown schema version.
test("the conformance test refuses an unknown schema version", () => {
  const goodParseCase = { id: "a", expression: "0 0 * * *", expect_canonical: "0 0 * * *" };
  const goodFireCase = { id: "b", expression: "0 0 * * *", timezone: "UTC", from: "2026-01-01T00:00:00Z", until: "2026-01-02T00:00:00Z", expect_count: 1 };
  const good = { schema_version: 1, rules: {}, parse_cases: [goodParseCase], fire_cases: [goodFireCase] };
  assert.doesNotThrow(() => loadConformanceCases(good));

  assert.throws(() => loadConformanceCases({ ...good, schema_version: 2 }), /unsupported cron_cases\.json schema_version 2/);
  assert.throws(() => loadConformanceCases({ ...good, schema_version: "1" }), /unsupported cron_cases\.json schema_version 1/);
  const withoutVersion: Record<string, unknown> = { ...good };
  delete withoutVersion["schema_version"];
  assert.throws(() => loadConformanceCases(withoutVersion), /schema_version/);
});

// T49 (E-D01, E-D02): a corrupt, empty or ambiguous conformance file fails loudly.
test("the conformance loader fails on empty, ambiguous or malformed files", () => {
  const goodParseCase = { id: "a", expression: "0 0 * * *", expect_canonical: "0 0 * * *" };
  const goodFireCase = { id: "b", expression: "0 0 * * *", timezone: "UTC", from: "2026-01-01T00:00:00Z", until: "2026-01-02T00:00:00Z", expect_count: 1 };
  const good = { schema_version: 1, rules: {}, parse_cases: [goodParseCase], fire_cases: [goodFireCase] };

  assert.throws(() => loadConformanceCases({ ...good, parse_cases: [] }), /parse_cases/);
  assert.throws(() => loadConformanceCases({ ...good, fire_cases: [] }), /fire_cases/);
  assert.throws(() => loadConformanceCases({ ...good, fire_cases: undefined }), /fire_cases/);
  assert.throws(() => loadConformanceCases({ ...good, parse_cases: [{ id: "x", expression: "60 * * * *" }] }), /exactly one/);
  assert.throws(
    () => loadConformanceCases({ ...good, parse_cases: [{ ...goodParseCase, expect_error: { field: "minute", kind: "syntax" } }] }),
    /exactly one/,
  );
  assert.throws(() => loadConformanceCases(null), /JSON object/);
  assert.throws(() => loadConformanceCases([]), /JSON object/);
  assert.throws(() => JSON.parse("{not json"), SyntaxError);

  // The real file is not vacuous.
  assert.ok(conformanceFile.parse_cases.length > 0);
  assert.ok(conformanceFile.fire_cases.length > 0);
});
