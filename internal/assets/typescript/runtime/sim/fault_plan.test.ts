// Tests of the fault plan reader (spec S35 §4.4, rows P01–P11).
import { after, describe, test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { defaultTimeoutSeconds, emptyFaultPlan, maxFaultPlanBytes, maxFaultRules, parseFaultPlan, readFaultPlanFile } from "./fault_plan.ts";
import { SimulationError } from "./simulation_errors.ts";

const faultPlanTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-sim-plan-"));
after(() => {
  rmSync(faultPlanTemporaryRoot, { recursive: true, force: true });
});

// faultPlanSpecExample is the fault plan example of spec §4.4, word for word.
const faultPlanSpecExample = `{
  "schema_version": 1,
  "seed": 42,
  "faults": [
    { "kind": "429", "probability": 0.2, "connector": "x", "retry_after_seconds": 30 },
    { "kind": "timeout", "probability": 0.05, "timeout_seconds": 20 },
    { "kind": "429", "fire": 2, "call": 1, "connector": "anthropic", "operation": "messages.create" },
    { "kind": "kill", "fire": 3, "call": 2 }
  ],
  "approvals": { "approve_post": "approved", "review_reply": "rejected" }
}`;

// faultPlanAsJson turns a parsed plan into plain JSON, so absent fields and object prototypes do not matter.
function faultPlanAsJson(value: unknown): unknown {
  return JSON.parse(JSON.stringify(value));
}

// faultPlanText builds plan text with schema_version 1 and the given extra root fields.
function faultPlanText(extraFields: Record<string, unknown>): string {
  return JSON.stringify({ schema_version: 1, ...extraFields });
}

// faultPlanWithRules builds plan text whose faults are the given rules.
function faultPlanWithRules(rules: unknown[]): string {
  return faultPlanText({ faults: rules });
}

// faultPlanWriteFile writes plan content to a new file in the temp folder and returns its path.
function faultPlanWriteFile(name: string, content: string | Buffer): string {
  const path = join(faultPlanTemporaryRoot, name);
  writeFileSync(path, content);
  return path;
}

// faultPlanPaddedText returns valid plan JSON padded with spaces to exactly the given byte length.
function faultPlanPaddedText(byteLength: number): string {
  const core = faultPlanText({});
  return core + " ".repeat(byteLength - Buffer.byteLength(core, "utf8"));
}

// faultPlanExpectRefusal checks that the action throws invalid_fault_plan naming the JSON path (exit code 2).
function faultPlanExpectRefusal(action: () => unknown, path: string): void {
  assert.throws(action, (error: unknown) => {
    assert.ok(error instanceof SimulationError, `expected SimulationError, got ${String(error)}`);
    assert.equal(error.reason, "invalid_fault_plan");
    assert.equal(error.exitCode, 2);
    assert.ok(error.message.startsWith(`invalid fault plan: ${path}`), `message ${JSON.stringify(error.message)} does not name ${path}`);
    return true;
  });
}

// T06 · R06 · §4.4 example and defaults.
test("parseFaultPlan reads every rule field", () => {
  const exampleText = faultPlanSpecExample;

  const examplePlan = parseFaultPlan(exampleText);
  const minimalPlan = parseFaultPlan('{"schema_version":1}');
  const timeoutPlan = parseFaultPlan(faultPlanWithRules([{ kind: "timeout", probability: 0.5 }]));

  assert.deepEqual(faultPlanAsJson(examplePlan), {
    seed: 42,
    faults: [
      { kind: "429", probability: 0.2, connector: "x", retryAfterSeconds: 30 },
      { kind: "timeout", probability: 0.05, timeoutSeconds: 20 },
      { kind: "429", fire: 2, call: 1, connector: "anthropic", operation: "messages.create" },
      { kind: "kill", fire: 3, call: 2 },
    ],
    approvals: { approve_post: "approved", review_reply: "rejected" },
  });
  assert.equal(minimalPlan.seed, undefined);
  assert.deepEqual(faultPlanAsJson(minimalPlan), { faults: [], approvals: {} });
  assert.equal(timeoutPlan.faults[0].timeoutSeconds, 30);
  assert.equal(defaultTimeoutSeconds, 30);
  assert.equal(maxFaultRules, 100);
  assert.equal(maxFaultPlanBytes, 1024 * 1024);
  assert.deepEqual(faultPlanAsJson(emptyFaultPlan), { faults: [], approvals: {} });
});

// Feature 012, D34 c: from_fire is read on every kind of rule; a rule without it has none.
test("parseFaultPlan reads from_fire", () => {
  const plan = parseFaultPlan(faultPlanWithRules([{ kind: "429", probability: 0.5, from_fire: 2 }, { kind: "kill", fire: 3, call: 1, from_fire: 2 }, { kind: "timeout", probability: 0.5 }]));

  assert.equal(plan.faults[0].fromFire, 2);
  assert.equal(plan.faults[1].fromFire, 2);
  assert.equal("fromFire" in plan.faults[2], false);
});

// Feature 012, D41: skip_unsafe_writes is read on a kill rule; a rule without it has none.
test("parseFaultPlan reads skip_unsafe_writes", () => {
  const plan = parseFaultPlan(faultPlanWithRules([{ kind: "kill", fire: 1, call: 2, skip_unsafe_writes: true }, { kind: "kill", fire: 2, call: 1 }]));

  assert.equal(plan.faults[0].skipUnsafeWrites, true);
  assert.equal("skipUnsafeWrites" in plan.faults[1], false);
});

// T07 · R06 · E08: root and size problems name the JSON path.
describe("parseFaultPlan refuses root and size problems with the JSON path", () => {
  const tooManyRules: unknown[] = [];
  for (let index = 0; index < 101; index += 1) {
    tooManyRules.push({ kind: "timeout", probability: 0.5 });
  }
  const cases: Array<{ name: string; text: string; path: string }> = [
    { name: "schema_version 2", text: '{"schema_version":2}', path: "schema_version" },
    { name: "schema_version missing", text: '{"faults":[]}', path: "schema_version" },
    { name: "unknown key faultz", text: '{"schema_version":1,"faultz":[]}', path: "faultz" },
    { name: "101 rules", text: faultPlanWithRules(tooManyRules), path: "faults" },
    { name: "invalid JSON", text: "{", path: "json" },
  ];
  for (const testCase of cases) {
    test(testCase.name, () => {
      faultPlanExpectRefusal(() => parseFaultPlan(testCase.text), testCase.path);
    });
  }

  test("a file of 1 MiB + 1 byte", () => {
    const path = faultPlanWriteFile("too_big.json", faultPlanPaddedText(maxFaultPlanBytes + 1));

    faultPlanExpectRefusal(() => readFaultPlanFile(path), "file");
  });
});

// T08 · R06 · E09, E10, E14, E15, rows P05–P10: bad rules and approvals name faults[i].<field> or approvals.<key>.
describe("parseFaultPlan refuses bad rules and approvals", () => {
  const validRule = { kind: "timeout", probability: 0.5 };
  const longText = "c".repeat(101);
  const cases: Array<{ name: string; text: string; path: string }> = [
    { name: "probability 0", text: faultPlanWithRules([{ kind: "429", probability: 0 }]), path: "faults[0].probability" },
    { name: "probability 1.5", text: faultPlanWithRules([{ kind: "429", probability: 1.5 }]), path: "faults[0].probability" },
    { name: "probability and fire together", text: faultPlanWithRules([{ kind: "429", probability: 0.5, fire: 1, call: 1 }]), path: "faults[0]." },
    { name: "kill with probability", text: faultPlanWithRules([{ kind: "kill", probability: 0.5 }]), path: "faults[0]." },
    { name: "retry_after_seconds on a timeout rule", text: faultPlanWithRules([{ kind: "timeout", probability: 0.5, retry_after_seconds: 5 }]), path: "faults[0].retry_after_seconds" },
    { name: "timeout_seconds on a 429 rule", text: faultPlanWithRules([{ kind: "429", probability: 0.5, timeout_seconds: 5 }]), path: "faults[0].timeout_seconds" },
    { name: "call without fire", text: faultPlanWithRules([{ kind: "429", call: 1 }]), path: "faults[0]." },
    { name: "fire without call", text: faultPlanWithRules([{ kind: "429", fire: 1 }]), path: "faults[0]." },
    { name: "no targeting at all", text: faultPlanWithRules([{ kind: "429" }]), path: "faults[0]." },
    { name: "unknown kind 500", text: faultPlanWithRules([{ kind: "500", probability: 0.5 }]), path: "faults[0].kind" },
    { name: "missing kind", text: faultPlanWithRules([{ probability: 0.5 }]), path: "faults[0].kind" },
    { name: "unknown rule key", text: faultPlanWithRules([{ kind: "429", probability: 0.5, connectr: "x" }]), path: "faults[0].connectr" },
    { name: "fire 0", text: faultPlanWithRules([{ kind: "429", fire: 0, call: 1 }]), path: "faults[0].fire" },
    { name: "call 0", text: faultPlanWithRules([{ kind: "429", fire: 1, call: 0 }]), path: "faults[0].call" },
    { name: "from_fire 0", text: faultPlanWithRules([{ kind: "429", probability: 0.5, from_fire: 0 }]), path: "faults[0].from_fire" },
    { name: "from_fire not a number", text: faultPlanWithRules([{ kind: "429", probability: 0.5, from_fire: "2" }]), path: "faults[0].from_fire" },
    { name: "skip_unsafe_writes on a 429 rule", text: faultPlanWithRules([{ kind: "429", fire: 1, call: 1, skip_unsafe_writes: true }]), path: "faults[0].skip_unsafe_writes" },
    { name: "skip_unsafe_writes not a boolean", text: faultPlanWithRules([{ kind: "kill", fire: 1, call: 1, skip_unsafe_writes: "yes" }]), path: "faults[0].skip_unsafe_writes" },
    { name: "blank connector", text: faultPlanWithRules([{ kind: "429", probability: 0.5, connector: "" }]), path: "faults[0].connector" },
    { name: "white-space connector", text: faultPlanWithRules([{ kind: "429", probability: 0.5, connector: "   " }]), path: "faults[0].connector" },
    { name: "connector of 101 characters", text: faultPlanWithRules([{ kind: "429", probability: 0.5, connector: longText }]), path: "faults[0].connector" },
    { name: "operation of 101 characters", text: faultPlanWithRules([{ kind: "429", probability: 0.5, operation: longText }]), path: "faults[0].operation" },
    { name: "connector not a string", text: faultPlanWithRules([{ kind: "429", probability: 0.5, connector: 7 }]), path: "faults[0].connector" },
    { name: "retry_after_seconds 3601", text: faultPlanWithRules([{ kind: "429", probability: 0.5, retry_after_seconds: 3601 }]), path: "faults[0].retry_after_seconds" },
    { name: "retry_after_seconds -1", text: faultPlanWithRules([{ kind: "429", probability: 0.5, retry_after_seconds: -1 }]), path: "faults[0].retry_after_seconds" },
    { name: "retry_after_seconds 1.5", text: faultPlanWithRules([{ kind: "429", probability: 0.5, retry_after_seconds: 1.5 }]), path: "faults[0].retry_after_seconds" },
    { name: "timeout_seconds 0", text: faultPlanWithRules([{ kind: "timeout", probability: 0.5, timeout_seconds: 0 }]), path: "faults[0].timeout_seconds" },
    { name: "timeout_seconds 601", text: faultPlanWithRules([{ kind: "timeout", probability: 0.5, timeout_seconds: 601 }]), path: "faults[0].timeout_seconds" },
    { name: "the second rule is named by its index", text: faultPlanWithRules([validRule, { kind: "429", probability: 2 }]), path: "faults[1].probability" },
    { name: "faults not an array", text: faultPlanText({ faults: {} }), path: "faults" },
    { name: "a rule that is not an object", text: faultPlanWithRules([7]), path: "faults[0]" },
    { name: "approval value maybe", text: faultPlanText({ approvals: { approve_post: "maybe" } }), path: "approvals.approve_post" },
    { name: "approval key Bad-Node", text: faultPlanText({ approvals: { "Bad-Node": "approved" } }), path: "approvals.Bad-Node" },
    { name: "approvals not an object", text: faultPlanText({ approvals: ["approved"] }), path: "approvals" },
  ];
  for (const testCase of cases) {
    test(testCase.name, () => {
      faultPlanExpectRefusal(() => parseFaultPlan(testCase.text), testCase.path);
    });
  }
});

// T47 · R06 · E11: a plan file that cannot be read as UTF-8 JSON is refused, never a raw ENOENT.
describe("readFaultPlanFile refuses missing unreadable and badly encoded files", () => {
  test("a missing file names file", () => {
    const path = join(faultPlanTemporaryRoot, "no_such_plan.json");

    faultPlanExpectRefusal(() => readFaultPlanFile(path), "file");
  });

  test("a directory names file", () => {
    const path = join(faultPlanTemporaryRoot, "plan_folder.json");
    mkdirSync(path);

    faultPlanExpectRefusal(() => readFaultPlanFile(path), "file");
  });

  test("bytes that are not UTF-8 name file", () => {
    const valid = Buffer.from(faultPlanWithRules([{ kind: "429", probability: 0.5, connector: "xZ" }]), "utf8");
    const broken = Buffer.from(valid);
    broken[broken.indexOf(Buffer.from("Z"))] = 0xff;
    const path = faultPlanWriteFile("not_utf8.json", broken);

    faultPlanExpectRefusal(() => readFaultPlanFile(path), "file");
  });

  test("a byte order mark is refused", () => {
    const path = faultPlanWriteFile("bom.json", "﻿" + faultPlanText({}));

    assert.throws(
      () => readFaultPlanFile(path),
      (error: unknown) => error instanceof SimulationError && error.reason === "invalid_fault_plan",
    );
  });

  test("a good file is read", () => {
    const path = faultPlanWriteFile("good.json", faultPlanSpecExample);

    const plan = readFaultPlanFile(path);

    assert.equal(plan.seed, 42);
    assert.equal(plan.faults.length, 4);
  });
});

// T48 · R06 · E12, E14, E15: limits are inclusive, the root must be an object, and __proto__ cannot pollute approvals.
describe("parseFaultPlan accepts its limits and refuses a non-object root and __proto__", () => {
  test("a file of exactly 1 MiB is accepted", () => {
    const path = faultPlanWriteFile("exactly_one_mebibyte.json", faultPlanPaddedText(maxFaultPlanBytes));

    const plan = readFaultPlanFile(path);

    assert.deepEqual(faultPlanAsJson(plan), { faults: [], approvals: {} });
  });

  test("boundary values of every rule field are accepted", () => {
    const hundredRules: unknown[] = [];
    for (let index = 0; index < 100; index += 1) {
      hundredRules.push({ kind: "timeout", probability: 1 });
    }
    const boundaryRules = [
      { kind: "429", probability: 1, connector: "c".repeat(100), operation: "o".repeat(100), retry_after_seconds: 0 },
      { kind: "429", probability: 0.000001, retry_after_seconds: 3600 },
      { kind: "timeout", fire: 1, call: 1, timeout_seconds: 1 },
      { kind: "timeout", fire: 1, call: 2, timeout_seconds: 600 },
    ];

    const hundredPlan = parseFaultPlan(faultPlanWithRules(hundredRules));
    const boundaryPlan = parseFaultPlan(faultPlanText({ seed: 4294967295, faults: boundaryRules }));
    const zeroSeedPlan = parseFaultPlan(faultPlanText({ seed: 0 }));

    assert.equal(hundredPlan.faults.length, 100);
    assert.equal(boundaryPlan.seed, 4294967295);
    assert.equal(boundaryPlan.faults[0].retryAfterSeconds, 0);
    assert.equal(boundaryPlan.faults[1].retryAfterSeconds, 3600);
    assert.equal(boundaryPlan.faults[2].timeoutSeconds, 1);
    assert.equal(boundaryPlan.faults[3].timeoutSeconds, 600);
    assert.equal(zeroSeedPlan.seed, 0);
  });

  const rootCases: Array<{ name: string; text: string }> = [
    { name: "null", text: "null" },
    { name: "an array", text: "[]" },
    { name: "a number", text: "42" },
    { name: "a string", text: '"plan"' },
  ];
  for (const testCase of rootCases) {
    test(`a root that is ${testCase.name} names root`, () => {
      faultPlanExpectRefusal(() => parseFaultPlan(testCase.text), "root");
    });
  }

  test("an approvals key __proto__ is refused and nothing is polluted", () => {
    const text = '{"schema_version":1,"approvals":{"__proto__":"approved"}}';

    faultPlanExpectRefusal(() => parseFaultPlan(text), "approvals.__proto__");
    assert.equal(({} as Record<string, unknown>).approved, undefined);
  });
});

// T49 · R06 · E13: integers must be JSON integers in range, never strings or fractions.
describe("parseFaultPlan checks the shape of every number", () => {
  const cases: Array<{ name: string; text: string; path: string }> = [
    { name: "seed as a string", text: faultPlanText({ seed: "42" }), path: "seed" },
    { name: "seed 4.5", text: faultPlanText({ seed: 4.5 }), path: "seed" },
    { name: "seed -1", text: faultPlanText({ seed: -1 }), path: "seed" },
    { name: "seed 4294967296", text: faultPlanText({ seed: 4294967296 }), path: "seed" },
    { name: "seed above 2^53", text: '{"schema_version":1,"seed":9007199254740993}', path: "seed" },
    { name: "schema_version as a string", text: '{"schema_version":"1"}', path: "schema_version" },
    { name: "fire as a string", text: faultPlanWithRules([{ kind: "429", fire: "2", call: 1 }]), path: "faults[0].fire" },
    { name: "fire 1.5", text: faultPlanWithRules([{ kind: "429", fire: 1.5, call: 1 }]), path: "faults[0].fire" },
    { name: "fire above 2^53", text: '{"schema_version":1,"faults":[{"kind":"429","fire":9007199254740993,"call":1}]}', path: "faults[0].fire" },
    { name: "call -0", text: '{"schema_version":1,"faults":[{"kind":"429","fire":1,"call":-0}]}', path: "faults[0].call" },
    { name: "probability as a string", text: faultPlanWithRules([{ kind: "429", probability: "0.5" }]), path: "faults[0].probability" },
  ];
  for (const testCase of cases) {
    test(testCase.name, () => {
      faultPlanExpectRefusal(() => parseFaultPlan(testCase.text), testCase.path);
    });
  }

  test("exponent and decimal forms of whole numbers are accepted", () => {
    const text = '{"schema_version":1.0,"seed":1e3,"faults":[{"kind":"kill","fire":2.0,"call":1e0}]}';

    const plan = parseFaultPlan(text);

    assert.equal(plan.seed, 1000);
    assert.equal(plan.faults[0].fire, 2);
    assert.equal(plan.faults[0].call, 1);
  });
});
