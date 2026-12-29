// human_tests.ts is the L1 suite of a human node (spec S39 R17). In live mode against a temporary approvals folder
// it checks the four paths a person can take: the payload they are asked about, a rejection, a timeout with no
// answer, and an approval.

import assert from "node:assert/strict";
import { test } from "node:test";

import { approvalFilePath, checkApproval, decideApproval } from "../../../src/runtime/approvals.ts";
import { createTestContext, expectWorkflowError, testRunId } from "./node_test_kit.ts";
import type { NodeModule, NodeTestPlan, TestContext } from "./node_test_kit.ts";

// testDecider is who decides in a node test.
const testDecider = "node-test";

// describeHumanNode registers the one test of a human node.
export function describeHumanNode(plan: NodeTestPlan, nodeModule: NodeModule): void {
  test("human: payload, reject, timeout, approve", async () => {
    const timeoutMilliseconds = nodeModule.definition.human?.timeout_ms;
    if (typeof timeoutMilliseconds !== "number" || !(timeoutMilliseconds > 0)) {
      assert.fail(`human node ${plan.node_id} has no timeout; the timeout path must exist`);
    }
    await checkPayloadThenReject(nodeModule);
    await checkTimeout(nodeModule, timeoutMilliseconds);
    await checkApprove(nodeModule);
  });
}

// startWaitingRun runs the node once on a fresh live context: it must ask for approval and wait.
async function startWaitingRun(nodeModule: NodeModule): Promise<TestContext> {
  const testContext = createTestContext(nodeModule.definition, { mode: "live" });
  await expectWorkflowError(nodeModule.run(testContext.context, testContext.inputs), "awaiting_approval", "the first run");
  return testContext;
}

// approvalPath is the approvals file of the test run.
function approvalPath(testContext: TestContext): string {
  return approvalFilePath(testContext.stateDirectory, testRunId);
}

// decide records a person's decision for the node.
function decide(nodeModule: NodeModule, testContext: TestContext, decision: "approved" | "rejected"): void {
  decideApproval(approvalPath(testContext), nodeModule.definition.id, { run_id: testRunId, decision, decided_by: testDecider }, () => testContext.clock.now());
}

// checkPayloadThenReject checks the pending approval holds the resolved inputs, then that a rejection stops the node.
async function checkPayloadThenReject(nodeModule: NodeModule): Promise<void> {
  const testContext = await startWaitingRun(nodeModule);
  const entry = checkApproval(approvalPath(testContext), nodeModule.definition.id, () => testContext.clock.now());
  assert.equal(entry?.status, "pending", "the first run must leave a pending approval");
  assert.deepEqual(entry?.payload, testContext.inputs, "the approval payload must be the node's resolved inputs");

  decide(nodeModule, testContext, "rejected");

  await expectWorkflowError(nodeModule.run(testContext.context, testContext.inputs), "approval_rejected", "the run after a rejection");
}

// checkTimeout lets the virtual clock pass the timeout with no decision: the next run must stop.
async function checkTimeout(nodeModule: NodeModule, timeoutMilliseconds: number): Promise<void> {
  const testContext = await startWaitingRun(nodeModule);

  testContext.clock.advanceBy(timeoutMilliseconds);

  await expectWorkflowError(nodeModule.run(testContext.context, testContext.inputs), "approval_rejected", "the run after the timeout");
}

// checkApprove approves the request: the next run must pass the inputs on, or say who approved for an approval.ask block.
async function checkApprove(nodeModule: NodeModule): Promise<void> {
  const testContext = await startWaitingRun(nodeModule);

  decide(nodeModule, testContext, "approved");
  const output = await nodeModule.run(testContext.context, testContext.inputs);

  if (nodeModule.definition.block === "approval.ask") {
    assert.deepEqual(output, { approved: true, decided_by: testDecider }, "an approved block says that a person approved, and who");
    return;
  }
  assert.deepEqual(output, testContext.inputs, "an approved node passes its inputs on");
}
