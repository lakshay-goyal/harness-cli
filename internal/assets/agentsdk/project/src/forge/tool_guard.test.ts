import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { createToolGuard } from "./tool_guard.ts";
import type { AgentDefinition } from "./agent_types.ts";
import type { ToolGuard, ToolGuardDecision } from "./tool_guard.ts";

// guardTestDefinition is a small agent: WebFetch, Read, Write, one MCP tool, step cap 2.
function guardTestDefinition(overrides: Partial<AgentDefinition> = {}): AgentDefinition {
  return {
    id: "find_jobs", spec_id: "s", spec_hash: "a".repeat(64), version: "spec-aaaaaaaaaaaa", prompt_file: "prompts/find_jobs.md",
    builtin_tools: ["WebFetch", "WebSearch", "Read", "Write"],
    allowed_tools: ["WebFetch", "WebSearch", "Read", "Write", "mcp__job-feed__list_postings"],
    spec_tools: [], mcp_connectors: ["job-feed"], step_cap: 2, max_turns: 3, effects: "write",
    inputs: {}, data_egress: [], secrets: [], covers: [], trigger: { type: "manual" },
    ...overrides,
  };
}

// guardTestRecord is a guard with recorded decisions and step cap notices.
function guardTestRecord(definition: AgentDefinition, workspaceDirectory?: string) {
  const decisions: Array<{ toolName: string; decision: ToolGuardDecision }> = [];
  const state = { capReached: 0 };
  const guard: ToolGuard = createToolGuard(
    definition,
    (toolName, decision) => decisions.push({ toolName, decision }),
    () => { state.capReached += 1; },
    workspaceDirectory,
  );
  return { guard, decisions, state };
}

// T26 (R21, E30, E32): outside the allowlist is denied; the same tool use id gets the same decision, counted once.
test("the guard denies tools outside the allowlist and caches by tool use id", async () => {
  const { guard, decisions } = guardTestRecord(guardTestDefinition());

  const bash = guard.decide("Bash", { command: "ls" }, "t1");
  const unlistedMcp = guard.decide("mcp__job-feed__delete_everything", {}, "t2");
  const allowed = guard.decide("Read", { file_path: "a.md" }, "t3");
  const allowedAgain = guard.decide("Read", { file_path: "a.md" }, "t3");

  assert.deepEqual(bash, { allow: false, reason: `tool "Bash" is not in this agent's allowlist` });
  assert.equal(unlistedMcp.allow, false);
  assert.equal(unlistedMcp.reason, `tool "mcp__job-feed__delete_everything" is not in this agent's allowlist`);
  assert.deepEqual(allowedAgain, allowed);
  assert.equal(guard.allowedCalls(), 1);
  assert.equal(guard.deniedCalls(), 2);
  assert.equal(decisions.length, 3, "a repeated tool use id must not notify twice");
  const hookOutput = await guard.preToolUseHook({ tool_name: "Bash", tool_input: {}, tool_use_id: "t9" });
  assert.deepEqual(hookOutput, { hookSpecificOutput: { hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: `tool "Bash" is not in this agent's allowlist` } });
  const allowOutput = await guard.preToolUseHook({ tool_name: "Read", tool_input: {}, tool_use_id: "t10" }) as any;
  assert.equal(allowOutput.hookSpecificOutput.permissionDecision, "allow");
});

// T57 (R21, E30): a missing or empty tool use id is still decided, and is never cached under one shared key.
test("the guard decides calls that have no tool use id without sharing a cache entry", () => {
  const { guard } = guardTestRecord(guardTestDefinition({ step_cap: 5 }));

  const first = guard.decide("Read", {}, "");
  const second = guard.decide("Read", {}, "");
  const third = guard.decide("Bash", {}, undefined as unknown as string);

  assert.equal(first.allow, true);
  assert.equal(second.allow, true);
  assert.equal(third.allow, false);
  assert.equal(guard.allowedCalls(), 2, "two calls without ids are two steps");
});

// T27 (R22, E31): the call after the step cap is denied, the cap notice fires once, further calls stay denied.
test("the guard denies the call after the step cap and aborts", () => {
  const { guard, decisions, state } = guardTestRecord(guardTestDefinition());

  const first = guard.decide("Read", {}, "t1");
  const second = guard.decide("Read", {}, "t2");
  const third = guard.decide("Read", {}, "t3");
  const fourth = guard.decide("Read", {}, "t4");

  assert.equal(first.allow && second.allow, true);
  assert.deepEqual(third, { allow: false, reason: "step cap 2 reached" });
  assert.equal(fourth.allow, false);
  assert.equal(state.capReached, 1);
  assert.equal(guard.allowedCalls(), 2);
  assert.equal(decisions.some((entry) => entry.decision.reason === "step cap 2 reached"), true);
});

// T58 (R22, E31): a denied call does not use up a step.
test("denied calls do not count towards the step cap", () => {
  const { guard, state } = guardTestRecord(guardTestDefinition());

  guard.decide("Bash", {}, "d1");
  guard.decide("Bash", {}, "d2");
  guard.decide("Bash", {}, "d3");
  const first = guard.decide("Read", {}, "t1");
  const second = guard.decide("Read", {}, "t2");

  assert.equal(first.allow && second.allow, true);
  assert.equal(state.capReached, 0);
  assert.equal(guard.allowedCalls(), 2);
  assert.equal(guard.deniedCalls(), 3);
});

// T28 (R23, E33, E34): WebFetch only to data_egress hosts, when the list is not empty.
test("the guard allows WebFetch only to data_egress hosts", () => {
  const { guard } = guardTestRecord(guardTestDefinition({ data_egress: ["boards.greenhouse.io", "jobs.lever.co"], step_cap: 20 }));

  const listed = guard.decide("WebFetch", { url: "https://Boards.Greenhouse.io/acme/jobs" }, "t1");
  const unlisted = guard.decide("WebFetch", { url: "https://www.linkedin.com/jobs" }, "t2");
  const invalid = guard.decide("WebFetch", { url: "not a url" }, "t3");

  assert.equal(listed.allow, true);
  assert.deepEqual(unlisted, { allow: false, reason: `host "www.linkedin.com" is not in data_egress` });
  assert.deepEqual(invalid, { allow: false, reason: "WebFetch url is not a valid URL" });
});

// T28 (R23): an empty data_egress list allows every host.
test("an empty data_egress list allows WebFetch to any host", () => {
  const { guard } = guardTestRecord(guardTestDefinition({ data_egress: [] }));

  assert.equal(guard.decide("WebFetch", { url: "https://anything.example.com/x" }, "t1").allow, true);
});

// T59 (R23, E32, E33): userinfo tricks, non-string urls and www variants are denied; WebSearch is not subject to egress.
test("WebFetch egress checks use the real host and leave WebSearch alone", () => {
  const { guard } = guardTestRecord(guardTestDefinition({ data_egress: ["good.com"], step_cap: 20 }));

  const userinfo = guard.decide("WebFetch", { url: "https://good.com@evil.com/x" }, "t1");
  const notString = guard.decide("WebFetch", { url: 42 }, "t2");
  const missingUrl = guard.decide("WebFetch", {}, "t3");
  const wwwVariant = guard.decide("WebFetch", { url: "https://www.good.com/" }, "t4");
  const search = guard.decide("WebSearch", { query: "good.com jobs" }, "t5");
  const goodWithPath = guard.decide("WebFetch", { url: "https://GOOD.com/a?b=c" }, "t6");

  assert.deepEqual(userinfo, { allow: false, reason: `host "evil.com" is not in data_egress` });
  assert.deepEqual(notString, { allow: false, reason: "WebFetch url is not a valid URL" });
  assert.deepEqual(missingUrl, { allow: false, reason: "WebFetch url is not a valid URL" });
  assert.equal(wwwVariant.allow, false);
  assert.equal(search.allow, true);
  assert.equal(goodWithPath.allow, true);
});

// T46 (R40, E55): in eval mode file tools stay inside workspace/.
test("the eval guard keeps file tools inside the workspace", () => {
  const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "guard-ws-"));
  const outside = fs.mkdtempSync(path.join(os.tmpdir(), "guard-out-"));
  fs.symlinkSync(outside, path.join(workspace, "link"));
  // Edit must be on the allowlist: the allowlist rule runs before the sandbox rule (R21).
  const editableDefinition = guardTestDefinition({ step_cap: 50, builtin_tools: ["Read", "Write", "Edit"], allowed_tools: ["Read", "Write", "Edit"], effects: "write" });
  const { guard } = guardTestRecord(editableDefinition, workspace);

  const inside = guard.decide("Write", { file_path: path.join(workspace, "notes", "a.md") }, "t1");
  const relativeInside = guard.decide("Edit", { file_path: "notes/a.md" }, "t2");
  const escape = guard.decide("Write", { file_path: "../escape.md" }, "t3");

  assert.equal(inside.allow, true);
  assert.equal(relativeInside.allow, true);
  assert.deepEqual(escape, { allow: false, reason: `path "../escape.md" is outside the eval sandbox` });
});

// T69 (R40, E47): absolute paths, symlinks out and a missing file_path are denied; reads are not restricted by this rule.
test("the eval guard denies absolute paths, symlink escapes and a missing file_path", () => {
  const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "guard-ws-"));
  const outside = fs.mkdtempSync(path.join(os.tmpdir(), "guard-out-"));
  fs.symlinkSync(outside, path.join(workspace, "link"));
  const { guard } = guardTestRecord(guardTestDefinition({ step_cap: 50 }), workspace);

  const absolute = guard.decide("Write", { file_path: "/etc/passwd" }, "t1");
  const throughLink = guard.decide("Write", { file_path: "link/x.md" }, "t2");
  const missingPath = guard.decide("NotebookEdit", {}, "t3");
  const notString = guard.decide("Write", { file_path: 7 }, "t4");
  const read = guard.decide("Read", { file_path: "/etc/hosts" }, "t5");

  assert.deepEqual(absolute, { allow: false, reason: `path "/etc/passwd" is outside the eval sandbox` });
  assert.equal(throughLink.allow, false);
  assert.equal(missingPath.allow, false);
  assert.equal(notString.allow, false);
  assert.equal(read.allow, true);
});

// T46 (R40): the sandbox rule runs after the allowlist and before the step count.
test("a denied sandbox write does not use a step", () => {
  const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "guard-ws-"));
  const { guard } = guardTestRecord(guardTestDefinition({ step_cap: 1 }), workspace);

  guard.decide("Write", { file_path: "../a.md" }, "t1");
  const allowed = guard.decide("Read", {}, "t2");

  assert.equal(allowed.allow, true);
  assert.equal(guard.allowedCalls(), 1);
});

// M3: the SDK's StructuredOutput tool is allowed without using a step when the agent has an output schema.
test("the guard allows the SDK StructuredOutput tool only when an output schema is set and does not count it", () => {
  const schema = { type: "object", properties: {} };
  const withSchema = guardTestRecord(guardTestDefinition({ step_cap: 1, output_schema: schema }));
  const withoutSchema = guardTestRecord(guardTestDefinition({ step_cap: 1 }));

  const output = withSchema.guard.decide("StructuredOutput", { text: "done" }, "t1");
  const read = withSchema.guard.decide("Read", { file_path: "a.md" }, "t2");
  const denied = withoutSchema.guard.decide("StructuredOutput", { text: "done" }, "t3");

  assert.equal(output.allow, true);
  assert.equal(read.allow, true, "StructuredOutput must not use the step cap");
  assert.equal(withSchema.guard.allowedCalls(), 1);
  assert.equal(denied.allow, false);
});
