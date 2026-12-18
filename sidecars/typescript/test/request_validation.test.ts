import { test } from "node:test";
import assert from "node:assert/strict";

import { validateAgentRunParams } from "../src/request_validation.ts";

// requestValidationFullParams is the spec §4.4 example request.
function requestValidationFullParams(): Record<string, unknown> {
  return {
    run_id: "run-20261128T090000-a1b2c3", phase: "build", profile_name: "builder", system_prompt: "You build Forge workflows.",
    prompt: "Write src/nodes/draft_post/body.ts", model: "claude-opus-5-5", allowed_tools: ["Read", "Write"],
    write_allowlist: ["src/**"], max_turns: 60, token_budget: 300000, working_directory: "/home/a/project",
  };
}

// requestValidationParams returns the five required fields plus the overrides.
function requestValidationParams(overrides: Record<string, unknown>): Record<string, unknown> {
  return { run_id: "run-1", phase: "build", profile_name: "builder", prompt: "Say hello", model: "claude-opus-5-5", ...overrides };
}

// requestValidationWithout returns the five required fields minus one.
function requestValidationWithout(field: string): Record<string, unknown> {
  const params = requestValidationParams({});
  delete params[field];
  return params;
}

const runIdMessage = "invalid params: run_id must be a non-blank string of at most 128 characters";

// requestValidationAssertRejected checks the -32602 error shape of R10.
function requestValidationAssertRejected(params: Record<string, unknown>, field: string, message: string | RegExp): void {
  const validation = validateAgentRunParams(params);

  assert.equal(validation.params, null, "no params are returned when validation fails");
  assert.notEqual(validation.error, null);
  assert.equal(validation.error?.code, -32602);
  if (typeof message === "string") {
    assert.equal(validation.error?.message, message);
  } else {
    assert.match(validation.error?.message ?? "", message);
  }
  assert.deepEqual(validation.error?.data, { field });
}

// T09 · R10 (E14–E18, E47)
test("validateAgentRunParams rejects each bad field with its message", async (t) => {
  const badCases = [
    { name: "E14 blank run_id", params: requestValidationParams({ run_id: "  " }), field: "run_id", message: runIdMessage },
    { name: "run_id of 129 characters", params: requestValidationParams({ run_id: "a".repeat(129) }), field: "run_id", message: runIdMessage },
    { name: "run_id not a string", params: requestValidationParams({ run_id: 5 }), field: "run_id", message: runIdMessage },
    { name: "blank phase", params: requestValidationParams({ phase: "" }), field: "phase", message: "invalid params: phase must be a non-blank string" },
    { name: "missing profile_name", params: requestValidationWithout("profile_name"), field: "profile_name", message: "invalid params: profile_name must be a non-blank string" },
    { name: "missing model", params: requestValidationWithout("model"), field: "model", message: "invalid params: model must be a non-blank string" },
    { name: "missing prompt", params: requestValidationWithout("prompt"), field: "prompt", message: "invalid params: prompt must be a non-blank string" },
    { name: "system_prompt not a string", params: requestValidationParams({ system_prompt: 5 }), field: "system_prompt", message: "invalid params: system_prompt must be a string" },
    { name: "E15 Bash", params: requestValidationParams({ allowed_tools: ["Bash"] }), field: "allowed_tools", message: 'invalid params: allowed_tools has unsupported tool "Bash"' },
    { name: "E15 Agent", params: requestValidationParams({ allowed_tools: ["Read", "Agent"] }), field: "allowed_tools", message: 'invalid params: allowed_tools has unsupported tool "Agent"' },
    { name: "E15 duplicate Read", params: requestValidationParams({ allowed_tools: ["Read", "Read"] }), field: "allowed_tools", message: /^invalid params: allowed_tools / },
    { name: "write_allowlist not an array", params: requestValidationParams({ write_allowlist: "src/**" }), field: "write_allowlist", message: "invalid params: write_allowlist must be an array of strings" },
    { name: "E14 max_turns 0", params: requestValidationParams({ max_turns: 0 }), field: "max_turns", message: "invalid params: max_turns must be an integer greater than 0" },
    { name: "E14 max_turns 2.5", params: requestValidationParams({ max_turns: 2.5 }), field: "max_turns", message: "invalid params: max_turns must be an integer greater than 0" },
    { name: "E14 token_budget -1", params: requestValidationParams({ token_budget: -1 }), field: "token_budget", message: "invalid params: token_budget must be an integer greater than 0" },
    { name: "E16 output_schema_json string", params: requestValidationParams({ output_schema_json: "x" }), field: "output_schema_json", message: "invalid params: output_schema_json must be a JSON object" },
    { name: "E17 resume_session_id path", params: requestValidationParams({ resume_session_id: "../state" }), field: "resume_session_id", message: "invalid params: resume_session_id is not a valid session id" },
    { name: "E18 relative working_directory", params: requestValidationParams({ working_directory: "relative/dir" }), field: "working_directory", message: "invalid params: working_directory must be an absolute path" },
    { name: "E14 first bad field wins (§4.4 order)", params: requestValidationParams({ run_id: "", max_turns: 0, token_budget: -1 }), field: "run_id", message: runIdMessage },
  ];

  for (const badCase of badCases) {
    await t.test(badCase.name, () => {
      requestValidationAssertRejected(badCase.params, badCase.field, badCase.message);
    });
  }

  await t.test("the full §4.4 example request is valid and kept as given", () => {
    const params = requestValidationFullParams();

    const validation = validateAgentRunParams(params);

    assert.equal(validation.error, null);
    assert.deepEqual(JSON.parse(JSON.stringify(validation.params)), params);
  });

  await t.test("only the five required fields is valid, with the §4.4 defaults", () => {
    const validation = validateAgentRunParams(requestValidationParams({}));

    assert.equal(validation.error, null);
    assert.equal(validation.params?.system_prompt, "");
    assert.deepEqual(validation.params?.allowed_tools, []);
    assert.deepEqual(validation.params?.write_allowlist, []);
    assert.equal(validation.params?.max_turns, undefined);
    assert.equal(validation.params?.token_budget, undefined);
    assert.ok(!validation.params?.working_directory, "no working directory");
    assert.ok(!validation.params?.resume_session_id, "no resume session");
  });

  await t.test("E47 an unknown field is accepted and dropped", () => {
    const validation = validateAgentRunParams(requestValidationParams({ extra: "ignored" }));

    assert.equal(validation.error, null);
    assert.equal("extra" in (validation.params as object), false);
  });
});

// T33 · R10 · edge cases EC22–EC29, EC75 (decisions: integers must be safe integers; tool names match exactly;
// null output_schema_json means none; a missing directory is passed on to the SDK; a whitespace-only prompt is blank;
// any non-blank Unicode run_id of at most 128 characters is allowed)
test("validateAgentRunParams checks number limits, array items, schema shape, session ids and paths", async (t) => {
  const badCases = [
    { name: "max_turns 1e21", params: requestValidationParams({ max_turns: 1e21 }), field: "max_turns" },
    { name: "max_turns above 2^53", params: requestValidationParams({ max_turns: 2 ** 53 + 2 }), field: "max_turns" },
    { name: "max_turns Infinity (JSON 1e400)", params: requestValidationParams({ max_turns: JSON.parse("1e400") }), field: "max_turns" },
    { name: "token_budget as a string", params: requestValidationParams({ token_budget: "1000" }), field: "token_budget" },
    { name: "allowed_tools lower-case read", params: requestValidationParams({ allowed_tools: ["read"] }), field: "allowed_tools" },
    { name: "allowed_tools non-string item", params: requestValidationParams({ allowed_tools: [5] }), field: "allowed_tools" },
    { name: "allowed_tools not an array", params: requestValidationParams({ allowed_tools: "Read" }), field: "allowed_tools" },
    { name: "write_allowlist non-string item", params: requestValidationParams({ write_allowlist: ["src/**", 5] }), field: "write_allowlist" },
    { name: "output_schema_json array", params: requestValidationParams({ output_schema_json: [] }), field: "output_schema_json" },
    { name: "resume_session_id of 129 characters", params: requestValidationParams({ resume_session_id: "a".repeat(129) }), field: "resume_session_id" },
    { name: "resume_session_id Unicode lookalike", params: requestValidationParams({ resume_session_id: "\u0455ess-1" }), field: "resume_session_id" },
    { name: "resume_session_id starting with a dash", params: requestValidationParams({ resume_session_id: "-abc" }), field: "resume_session_id" },
    { name: "whitespace-only prompt", params: requestValidationParams({ prompt: " \n\t " }), field: "prompt" },
  ];
  if (process.platform !== "win32") {
    badCases.push({ name: "Windows path on a POSIX host", params: requestValidationParams({ working_directory: "C:\\x" }), field: "working_directory" });
  }

  for (const badCase of badCases) {
    await t.test(`rejects ${badCase.name}`, () => {
      requestValidationAssertRejected(badCase.params, badCase.field, new RegExp(`^invalid params: ${badCase.field} `));
    });
  }

  const goodCases = [
    { name: "token_budget 1e3", params: requestValidationParams({ token_budget: 1e3 }) },
    { name: "empty allowed_tools", params: requestValidationParams({ allowed_tools: [] }) },
    { name: "every supported tool", params: requestValidationParams({ allowed_tools: ["Read", "Write", "Edit", "NotebookEdit", "Glob", "Grep", "WebSearch", "WebFetch"] }) },
    { name: "Forge custom tools", params: requestValidationParams({ allowed_tools: ["read_page", "search_web"] }) },
    { name: "empty write_allowlist", params: requestValidationParams({ write_allowlist: [] }) },
    { name: "null output_schema_json", params: requestValidationParams({ output_schema_json: null }) },
    { name: "object output_schema_json", params: requestValidationParams({ output_schema_json: { type: "object" } }) },
    { name: "empty resume_session_id", params: requestValidationParams({ resume_session_id: "" }) },
    { name: "resume_session_id with dot, dash and underscore", params: requestValidationParams({ resume_session_id: "sess-1.a_b" }) },
    { name: "resume_session_id UUID", params: requestValidationParams({ resume_session_id: "0f8fad5b-d9cb-469f-a165-70867728950e" }) },
    { name: "empty working_directory", params: requestValidationParams({ working_directory: "" }) },
    { name: "working_directory with spaces", params: requestValidationParams({ working_directory: "/tmp/with spaces/project dir" }) },
    { name: "working_directory that does not exist", params: requestValidationParams({ working_directory: "/does/not/exist" }) },
    { name: "run_id of 128 characters", params: requestValidationParams({ run_id: "a".repeat(128) }) },
    { name: "Unicode run_id", params: requestValidationParams({ run_id: "run-\u00fc-\u2460" }) },
  ];

  for (const goodCase of goodCases) {
    await t.test(`accepts ${goodCase.name}`, () => {
      const validation = validateAgentRunParams(goodCase.params);

      assert.equal(validation.error, null);
      assert.notEqual(validation.params, null);
    });
  }
});

test("validateAgentRunParams accepts thinking levels off to high and refuses another value", async () => {
  const { validateAgentRunParams } = await import("../src/request_validation.ts");
  for (const level of ["off", "low", "medium", "high"]) {
    const validated = validateAgentRunParams({ run_id: "run-1", phase: "build", profile_name: "builder", prompt: "hi", model: "m", thinking_level: level });
    assert.equal(validated.error, null);
    assert.equal(validated.params?.thinking_level, level);
  }
  const refused = validateAgentRunParams({ run_id: "run-1", phase: "build", profile_name: "builder", prompt: "hi", model: "m", thinking_level: "max" });
  assert.equal(refused.error?.code, -32602);
});

// Feature 012 slice 27 fix: thinking_token_limit is validated as an optional positive integer.
test("validateAgentRunParams accepts thinking_token_limit and refuses bad values", async () => {
  const { validateAgentRunParams } = await import("../src/request_validation.ts");
  for (const limit of [1000, 4000, 8000, 16000]) {
    const validated = validateAgentRunParams({ run_id: "run-1", phase: "build", profile_name: "builder", prompt: "hi", model: "m", thinking_level: "high", thinking_token_limit: limit });
    assert.equal(validated.error, null);
    assert.equal(validated.params?.thinking_token_limit, limit);
  }
  for (const badLimit of [0, -1, 1.5, "1000"]) {
    const refused = validateAgentRunParams({ run_id: "run-1", phase: "build", profile_name: "builder", prompt: "hi", model: "m", thinking_token_limit: badLimit });
    assert.notEqual(refused.error, null);
    assert.match(refused.error?.message ?? "", /^invalid params: thinking_token_limit /);
  }
});
