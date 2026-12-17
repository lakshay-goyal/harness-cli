// runtime_cases.test.ts runs every shared runtime case (internal/assets/conformance/runtime_cases) against the real
// TypeScript runtime files, in a small copy of a product (case_tree.ts). The Python runtime runs the same files in
// internal/assets/python/tests/test_runtime_cases.py (spec S06 part 1, slice 14a, row T1).
import { after, describe, test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { casesDirectory, checkCase, readCase, readIndex } from "./case_format.ts";
import { assertRunnerKnowsTheWholeFormat, runCase } from "./case_runner.ts";

const temporaryRoot = mkdtempSync(join(tmpdir(), "forge-runtime-cases-"));
after(() => {
  rmSync(temporaryRoot, { recursive: true, force: true });
});

// caseFileNames lists the case files in the folder: every .json except the index and the format.
function caseFileNames(): string[] {
  return readdirSync(casesDirectory).filter((name) => name.endsWith(".json") && name !== "index.json" && name !== "format.json").sort();
}

// T1: the folder, the index and the count agree, so both runtimes count the same files.
test("the index lists exactly the case files of the folder and counts them", () => {
  const index = readIndex();

  assert.deepEqual(caseFileNames(), [...index.cases].sort());
  assert.equal(index.count, index.cases.length);
  assert.ok(index.count >= 40, `expected a full set of cases, got ${index.count}`);
});

// T1: the runner knows every operation and every expectation of format.json.
test("the runner implements exactly the fields of format.json", () => {
  assertRunnerKnowsTheWholeFormat();
});

// T1: a field the format does not list makes the reader fail, at every level.
test("a case with a field the format does not list is refused", () => {
  const good = JSON.parse(readFileSync(join(casesDirectory, "route-success-never-runs-the-failure-step.json"), "utf8"));
  const mutations: [string, (data: any) => void][] = [
    ["top level", (data) => { data.surprise = 1; }],
    ["workflow", (data) => { data.workflow.surprise = 1; }],
    ["node", (data) => { data.workflow.nodes[1].surprise = 1; }],
    ["binding", (data) => { data.workflow.nodes[2].inputs.seen.surprise = 1; }],
    ["answer", (data) => { data.answers.steps.after[0].surprise = 1; }],
    ["run", (data) => { data.runs[0].surprise = 1; }],
    ["expect", (data) => { data.runs[0].expect.surprise = 1; }],
    ["call", (data) => { data.runs[0].expect.calls[0].surprise = 1; }],
  ];
  for (const [label, mutate] of mutations) {
    const changed = structuredClone(good);

    mutate(changed);

    assert.throws(() => checkCase(changed, label), /format\.json does not list/, label);
  }
});

// T1: every case file is read and run, with the real runtime files.
describe("case", { concurrency: 8 }, () => {
  for (const fileName of caseFileNames()) {
    test(fileName.replace(/\.json$/, ""), async () => {
      const caseFile = join(casesDirectory, fileName);
      assert.equal(readCase(caseFile).id, fileName.replace(/\.json$/, ""));
      const workDirectory = join(temporaryRoot, fileName.replace(/\.json$/, ""));
      mkdirSync(workDirectory, { recursive: true });

      await runCase(caseFile, workDirectory);
    });
  }
});
