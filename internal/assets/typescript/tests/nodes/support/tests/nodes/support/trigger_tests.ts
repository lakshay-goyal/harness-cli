// trigger_tests.ts is the L1 suite of a trigger (spec S39 R18, R19, D10): src/workflow.ts must carry the schedule
// the plan was made from, and S26's cron.ts must fire exactly when Go's internal/cron says, in every window around
// the zone's offset changes and the month and year boundaries of 2027.

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { VirtualClock } from "../../../src/runtime/clock.ts";
import { nextFireTimes, parseSchedule } from "../../../src/runtime/cron.ts";
import type { WorkflowTrigger } from "../../../src/forge/run_workflow.ts";
import { createTestContext, testStartInstant, validateAgainstSchema } from "./node_test_kit.ts";
import type { NodeModule, NodeTestPlan, PlanTrigger, PlanWindow } from "./node_test_kit.ts";

// triggerOutputSchema reads the published TriggerOutput schema copied into the compiled project's runtime.
function triggerOutputSchema(): Record<string, unknown> {
  const path = fileURLToPath(new URL("../../../src/runtime/trigger_output.schema.json", import.meta.url));
  return JSON.parse(readFileSync(path, "utf8"));
}

// describeTriggerNode registers the schedule tests and the TriggerOutput schema test of a trigger node.
export function describeTriggerNode(plan: NodeTestPlan, nodeModule: NodeModule, workflowTrigger: WorkflowTrigger): void {
  describeScheduleTests(plan, workflowTrigger);
  test("trigger: run matches the TriggerOutput schema", async () => {
    const clock = new VirtualClock(new Date(firstExpectedInstant(plan.trigger) ?? testStartInstant));
    const testContext = createTestContext(nodeModule.definition, { mode: "simulate", clock });
    const schema = triggerOutputSchema();

    const output = await nodeModule.run(testContext.context, testContext.inputs);

    const problems = validateAgainstSchema(output, schema);
    assert.deepEqual(problems, [], `trigger output does not match the published TriggerOutput schema: ${problems.join("; ")}`);
    const schemaFields = Object.keys((schema.properties ?? {}) as Record<string, unknown>).sort();
    assert.deepEqual(Object.keys(output as Record<string, unknown>).sort(), schemaFields);
    assert.equal((output as Record<string, unknown>).fired_at, clock.now().toISOString());
  });
}

// describeWorkflowTrigger registers the schedule tests of a workflow without a trigger node.
export function describeWorkflowTrigger(plan: NodeTestPlan, workflowTrigger: WorkflowTrigger): void {
  describeScheduleTests(plan, workflowTrigger);
}

// describeScheduleTests checks src/workflow.ts against the plan, then each window. A plan problem fails at once.
function describeScheduleTests(plan: NodeTestPlan, workflowTrigger: WorkflowTrigger): void {
  const trigger = plan.trigger;
  if (trigger === null) {
    test("trigger: plan", () => {
      assert.fail(`the plan of ${plan.node_id} has no trigger`);
    });
    return;
  }
  if (trigger.problem !== "") {
    test("trigger: schedule", () => {
      assert.fail(trigger.problem);
    });
    return;
  }
  test("trigger: src/workflow.ts matches the spec", () => {
    checkWorkflowTrigger(trigger, workflowTrigger);
  });
  for (const window of trigger.windows) {
    test(`trigger: ${window.label}`, () => {
      checkWindow(trigger, window);
    });
  }
}

// checkWorkflowTrigger fails naming both values when src/workflow.ts was compiled from another schedule.
function checkWorkflowTrigger(trigger: PlanTrigger, workflowTrigger: WorkflowTrigger): void {
  const expression = workflowTrigger.cron ?? workflowTrigger.every ?? "";
  const timeZone = workflowTrigger.time_zone ?? "";
  const matches = workflowTrigger.type === trigger.type && expression === trigger.expression && timeZone === trigger.time_zone;
  assert.ok(matches,
    `src/workflow.ts has trigger ${workflowTrigger.type} ${JSON.stringify(expression)} in ${JSON.stringify(timeZone)}, ` +
      `but the tests were generated for ${trigger.type} ${JSON.stringify(trigger.expression)} in ${JSON.stringify(trigger.time_zone)}; ` +
      "compile the spec and generate the node tests again");
}

// checkWindow compares cron.ts with the count and first instants Go computed for one window.
function checkWindow(trigger: PlanTrigger, window: PlanWindow): void {
  const fireTimes = nextFireTimes(parseSchedule(trigger.expression), trigger.time_zone, new Date(window.from), new Date(window.until));

  assert.equal(fireTimes.length, window.expected_count, `${window.label}: cron.ts fires ${fireTimes.length} times, Go expects ${window.expected_count}`);
  for (let index = 1; index < fireTimes.length; index += 1) {
    assert.ok(fireTimes[index].getTime() > fireTimes[index - 1].getTime(), `${window.label}: fire times must be strictly increasing`);
  }
  const firstInstants = fireTimes.slice(0, window.expected_first.length).map(formatInstant);
  assert.deepEqual(firstInstants, window.expected_first, `${window.label}: the first fire times differ from Go`);
}

// formatInstant writes an instant like Go's RFC 3339 in UTC (no milliseconds; fires are on whole minutes).
function formatInstant(instant: Date): string {
  return instant.toISOString().replace(".000Z", "Z");
}

// firstExpectedInstant returns the first instant any window expects, or undefined when none fires.
function firstExpectedInstant(trigger: PlanTrigger | null): string | undefined {
  for (const window of trigger?.windows ?? []) {
    if (window.expected_first.length > 0) {
      return window.expected_first[0];
    }
  }
  return undefined;
}
