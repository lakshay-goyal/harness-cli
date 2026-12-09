// check_tests.ts is the L1 suite of a check node (spec S39 R16, D07): every known-good case must pass and every
// known-bad input (mutant) must be caught. A check that declares no mutants fails: a guard that catches nothing
// fails verification.

import assert from "node:assert/strict";
import { test } from "node:test";

import { isJsonObject } from "../../../src/runtime/ledger.ts";
import { createTestContext, expectAssertsHold, loadCaseFile, testProjectDirectory, unsupportedAssertMessages } from "./node_test_kit.ts";
import type { NodeModule, NodeTestPlan, PlanFixture } from "./node_test_kit.ts";

// noKnownGoodText is the diagnostic of a check without known-good cases (spec §9 Q04: a note, not a failure).
const noKnownGoodText = "no known-good cases; a guard that rejects everything would not be caught";

// CheckVerdict says whether a check caught its input or let it pass.
type CheckVerdict = "caught" | "passed";

// describeCheckNode registers every test of one check node.
export function describeCheckNode(plan: NodeTestPlan, nodeModule: NodeModule): void {
  for (const message of unsupportedAssertMessages(plan.asserts)) {
    test(`assert: ${message}`, () => {
      assert.fail(message);
    });
  }
  for (const fixture of plan.fixtures) {
    test(`known good: ${fixture.name} passes`, async () => {
      await checkKnownGood(plan, nodeModule, fixture);
    });
  }
  test("mutants: every known-bad input is caught", async (testContext) => {
    if (plan.mutants.length === 0) {
      assert.fail(`check node ${plan.node_id} declares no known-bad inputs (verify.mutants); a guard that catches nothing fails verification`);
    }
    let caughtCount = 0;
    for (const mutant of plan.mutants) {
      await testContext.test(`mutant: ${mutant.name} is caught`, async () => {
        const verdict = await runCheck(nodeModule, mutant);
        assert.equal(verdict, "caught", `known-bad input ${mutant.path} was not caught: the check passed it`);
        caughtCount += 1;
      });
    }
    testContext.diagnostic(`caught ${caughtCount}/${plan.mutants.length}`);
    if (plan.fixtures.length === 0) {
      testContext.diagnostic(noKnownGoodText);
    }
  });
}

// checkKnownGood runs one known-good case: the check must pass it, and the asserts must hold on its result.
async function checkKnownGood(plan: NodeTestPlan, nodeModule: NodeModule, fixture: PlanFixture): Promise<void> {
  const { inputs } = loadCaseFile(testProjectDirectory, fixture);
  const testContext = createTestContext(nodeModule.definition, { mode: "simulate" });
  let result: unknown;
  try {
    result = await nodeModule.run(testContext.context, inputs);
  } catch (error) {
    assert.fail(`the check rejected known-good input ${fixture.path}: ${error instanceof Error ? error.message : String(error)}`);
  }
  if (isJsonObject(result) && result.passed === false) {
    assert.fail(`the check rejected known-good input ${fixture.path}: ${JSON.stringify(result.failures)}`);
  }
  expectAssertsHold(plan.asserts, result, fixture.path);
}

// runCheck runs the check on one input file. It is caught when the result has passed: false (a routed check) or the
// run throws WorkflowError check_failed (a stopping check); any other error is a real failure and is thrown on.
async function runCheck(nodeModule: NodeModule, fixture: PlanFixture): Promise<CheckVerdict> {
  const { inputs } = loadCaseFile(testProjectDirectory, fixture);
  const testContext = createTestContext(nodeModule.definition, { mode: "simulate" });
  let result: unknown;
  try {
    result = await nodeModule.run(testContext.context, inputs);
  } catch (error) {
    if (error instanceof Error && error.name === "WorkflowError" && (error as { code?: string }).code === "check_failed") {
      return "caught";
    }
    throw error;
  }
  if (isJsonObject(result) && result.passed === false) {
    return "caught";
  }
  return "passed";
}
