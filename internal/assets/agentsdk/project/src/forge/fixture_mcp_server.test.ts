import { test } from "node:test";
import assert from "node:assert/strict";

import { createFixtureAnswerer } from "./fixture_mcp_server.ts";

// fixtureTestFile wraps fixture calls in a version 1 fixture file for connector job-feed.
function fixtureTestFile(calls: unknown[]): any {
  return { schema_version: 1, connector: "job-feed", calls };
}

// fixtureTestFirstFailure builds an answerer and answers once; a bad file may be refused at either step.
function fixtureTestFirstFailure(fixtureFile: unknown): unknown {
  try {
    const answerer = createFixtureAnswerer(fixtureFile as any);
    answerer.answer("list_postings", {});
  } catch (thrown) {
    return thrown;
  }
  return undefined;
}

// T46 (R40, E54): fixtures are used in order and then run out as a tool error.
test("the fixture answerer returns the next unused fixture and then a tool error", () => {
  const answerer = createFixtureAnswerer(fixtureTestFile([{ operation: "list_postings", result: { jobs: ["a"] } }]));

  const first = answerer.answer("list_postings", {});
  const second = answerer.answer("list_postings", {});

  assert.equal(first.isError, false);
  assert.deepEqual(JSON.parse(first.text), { jobs: ["a"] });
  assert.equal(second.isError, true);
  assert.ok(second.text.includes("no fixture left"));
  assert.deepEqual(answerer.operations(), ["list_postings"]);
});

// T46 (R40): repeat fixtures are never used up.
test("a repeat fixture answers every call", () => {
  const answerer = createFixtureAnswerer(fixtureTestFile([{ operation: "list_postings", result: { n: 1 }, repeat: true }]));

  for (let call = 0; call < 50; call += 1) {
    assert.equal(answerer.answer("list_postings", {}).isError, false);
  }
});

// T46 (R40): an input that differs from the fixture's input is a tool error; the same input matches.
test("a fixture with an input answers only the same input", () => {
  const answerer = createFixtureAnswerer(fixtureTestFile([{ operation: "list_postings", input: { city: "Leeds" }, result: { ok: true } }]));

  const mismatch = answerer.answer("list_postings", { city: "York" });
  const match = answerer.answer("list_postings", { city: "Leeds" });

  assert.equal(mismatch.isError, true);
  assert.equal(match.isError, false);
});

// T46 (R40): a failure fixture is a tool error result, not a crash.
test("a failure fixture becomes a tool error result", () => {
  const answerer = createFixtureAnswerer(fixtureTestFile([{ operation: "list_postings", failure: { status: 429, retry_after_seconds: 2 } }]));

  const answer = answerer.answer("list_postings", {});

  assert.equal(answer.isError, true);
  assert.ok(answer.text.length > 0);
});

// T70 (R40, E48): an unknown operation has no fixture left.
test("an operation with no fixture is a tool error", () => {
  const answerer = createFixtureAnswerer(fixtureTestFile([{ operation: "list_postings", result: {} }]));

  const answer = answerer.answer("delete_postings", {});

  assert.equal(answer.isError, true);
  assert.ok(answer.text.includes("no fixture left"));
});

// T70 (R40, E48): a malformed fixture file is refused when built or at the first answer.
test("malformed fixture files are refused", () => {
  const wrongVersion = { schema_version: 2, connector: "job-feed", calls: [] };
  const callsNotList = { schema_version: 1, connector: "job-feed", calls: "nope" };
  const unknownFailure = fixtureTestFile([{ operation: "list_postings", failure: { boom: true } }]);

  for (const badFile of [wrongVersion, callsNotList, unknownFailure, null, "text"]) {
    assert.ok(fixtureTestFirstFailure(badFile) instanceof Error, JSON.stringify(badFile));
  }
});
