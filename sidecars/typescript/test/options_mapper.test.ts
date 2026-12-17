import { test } from "node:test";
import assert from "node:assert/strict";

import { toQueryOptions } from "../src/options_mapper.ts";
import { createLogger } from "../src/logger.ts";
import type { AgentRunParams } from "../src/protocol_types.ts";

// optionsMapperFullRequest is a validated request with every optional field set.
function optionsMapperFullRequest(): AgentRunParams {
  return {
    run_id: "run-1", phase: "build", profile_name: "builder", system_prompt: "You build Forge workflows.",
    prompt: "Write the body", model: "claude-opus-5-5", allowed_tools: ["Read", "Write"], write_allowlist: ["src/**"],
    max_turns: 60, token_budget: 300000, output_schema_json: { type: "object" }, resume_session_id: "sess-0",
    working_directory: "/home/a/project",
  };
}

// optionsMapperMinimalRequest is a validated request with only the required fields and the §4.4 defaults.
function optionsMapperMinimalRequest(): AgentRunParams {
  return {
    run_id: "run-1", phase: "build", profile_name: "builder", system_prompt: "", prompt: "Say hello",
    model: "claude-opus-5-5", allowed_tools: [], write_allowlist: [],
  };
}

// optionsMapperGate is a fake gate that records how the SDK callbacks reach it.
function optionsMapperGate(): { calls: string[]; gate: { preToolUseHook: (...values: unknown[]) => Promise<unknown>; canUseTool: (...values: unknown[]) => Promise<unknown> } } {
  const calls: string[] = [];
  const gate = {
    preToolUseHook: async (...values: unknown[]): Promise<unknown> => {
      calls.push(`hook ${String(values[1])}`);
      return { hookSpecificOutput: { hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: "from fake" } };
    },
    canUseTool: async (...values: unknown[]): Promise<unknown> => {
      calls.push(`canUseTool ${String(values[0])}`);
      return { behavior: "deny", message: "from fake" };
    },
  };
  return { calls, gate };
}

// T10 · R12
test("toQueryOptions maps a request to SDK options and never pre-approves tools", async (t) => {
  await t.test("every §4.5 row for a full request", async () => {
    const logLines: string[] = [];
    const logger = createLogger("debug", (line: string) => {
      logLines.push(line);
    });
    const abortController = new AbortController();
    const fakeGate = optionsMapperGate();

    const options = toQueryOptions(optionsMapperFullRequest(), fakeGate.gate as never, abortController, logger) as unknown as Record<string, unknown>;

    assert.equal(options.systemPrompt, "You build Forge workflows.");
    assert.equal(options.model, "claude-opus-5-5");
    assert.deepEqual(options.tools, ["Read", "Write"]);
    assert.equal("allowedTools" in options, false, "allowedTools would auto-approve tools (D04)");
    assert.equal(options.maxTurns, 60);
    assert.deepEqual(options.outputFormat, { type: "json_schema", schema: { type: "object" } });
    assert.equal(options.resume, "sess-0");
    assert.equal(options.cwd, "/home/a/project");
    assert.equal(options.abortController, abortController);
    assert.equal(options.permissionMode, "default");
    assert.deepEqual(options.settingSources, []);
    assert.equal(options.persistSession, true);

    const hookMatchers = (options.hooks as Record<string, unknown[]>).PreToolUse as Record<string, unknown>[];
    assert.equal(Object.keys(options.hooks as object).length, 1, "only the PreToolUse hook is set");
    assert.equal(hookMatchers.length, 1);
    assert.equal("matcher" in hookMatchers[0], false, "no matcher means every tool");
    assert.equal(hookMatchers[0].timeout, 10);
    assert.equal(hookMatchers[0].onFailure, "block");
    const hooks = hookMatchers[0].hooks as ((...values: unknown[]) => Promise<unknown>)[];
    assert.equal(hooks.length, 1);
    const hookOutput = await hooks[0]({ tool_name: "Read" }, "toolu_01", { signal: abortController.signal });
    const permission = await (options.canUseTool as (...values: unknown[]) => Promise<unknown>)("Write", {}, { signal: abortController.signal, toolUseID: "toolu_02" });
    assert.deepEqual(fakeGate.calls, ["hook toolu_01", "canUseTool Write"]);
    assert.equal((hookOutput as { hookSpecificOutput: { permissionDecision: string } }).hookSpecificOutput.permissionDecision, "deny");
    assert.deepEqual(permission, { behavior: "deny", message: "from fake" });

    (options.stderr as (data: string) => void)("secret sdk stderr text");
    assert.deepEqual(logLines, ['level=debug msg="sdk stderr" bytes=22'], "only the byte count of SDK stderr is logged (R26)");
  });

  await t.test("optional SDK options are left out when the request has none", () => {
    const logger = createLogger("error", () => {});
    const fakeGate = optionsMapperGate();

    const options = toQueryOptions(optionsMapperMinimalRequest(), fakeGate.gate as never, new AbortController(), logger) as unknown as Record<string, unknown>;

    for (const absentKey of ["systemPrompt", "maxTurns", "outputFormat", "resume", "cwd", "allowedTools"]) {
      assert.equal(absentKey in options, false, `${absentKey} must not be set`);
    }
    assert.deepEqual(options.tools, [], "an empty available set, not every tool");
    assert.equal(options.permissionMode, "default");
    assert.deepEqual(options.settingSources, []);
  });

  await t.test("null output schema and empty resume and directory set nothing", () => {
    const logger = createLogger("error", () => {});
    const fakeGate = optionsMapperGate();
    const request = { ...optionsMapperMinimalRequest(), output_schema_json: null, resume_session_id: "", working_directory: "" };

    const options = toQueryOptions(request, fakeGate.gate as never, new AbortController(), logger) as unknown as Record<string, unknown>;

    assert.equal("outputFormat" in options, false);
    assert.equal("resume" in options, false);
    assert.equal("cwd" in options, false);
  });

  await t.test("the output schema's $schema dialect is dropped and the rest is kept", () => {
    const logger = createLogger("error", () => {});
    const fakeGate = optionsMapperGate();
    const outputSchema = {
      $schema: "https://json-schema.org/draft/2020-12/schema", $id: "urn:forge:schema:verdict:1",
      type: "object", required: ["verdict"], properties: { verdict: { type: "string", $schema: "kept-when-nested" } },
    };
    const request = { ...optionsMapperMinimalRequest(), output_schema_json: outputSchema };

    const options = toQueryOptions(request, fakeGate.gate as never, new AbortController(), logger);

    // Claude Code's --json-schema check knows no 2020-12 meta-schema, so a declared dialect fails the whole run.
    assert.deepEqual(options.outputFormat, {
      type: "json_schema",
      schema: { $id: "urn:forge:schema:verdict:1", type: "object", required: ["verdict"], properties: { verdict: { type: "string", $schema: "kept-when-nested" } } },
    });
    assert.equal(outputSchema.$schema, "https://json-schema.org/draft/2020-12/schema", "the request is not changed");
  });
});

test("toQueryOptions sends the fixed thinking level and absent leaves today's options", () => {
  const logger = createLogger("error", () => {});
  const fakeGate = optionsMapperGate();

  for (const [level, expectedThinking, expectedEffort] of [
    ["off", { type: "disabled" }, undefined],
    ["low", { type: "adaptive" }, "low"],
    ["medium", { type: "adaptive" }, "medium"],
    ["high", { type: "adaptive" }, "high"],
  ] as const) {
    const request = { ...optionsMapperMinimalRequest(), thinking_level: level };
    const options = toQueryOptions(request, fakeGate.gate as never, new AbortController(), logger) as unknown as Record<string, unknown>;
    assert.deepEqual(options.thinking, expectedThinking);
    assert.equal(options.effort, expectedEffort);
  }

  const absent = toQueryOptions(optionsMapperMinimalRequest(), fakeGate.gate as never, new AbortController(), logger) as unknown as Record<string, unknown>;
  assert.equal("thinking" in absent, false);
  assert.equal("effort" in absent, false);
});

// Feature 012 slice 27 fix: thinking_token_limit reaches the SDK thinking budget and leaves answer room.
test("toQueryOptions maps thinking_token_limit to a bounded thinking budget with answer room", () => {
  const logger = createLogger("error", () => {});
  const fakeGate = optionsMapperGate();
  for (const limit of [1000, 4000, 8000, 16000]) {
    const request = { ...optionsMapperMinimalRequest(), thinking_level: "high", thinking_token_limit: limit };
    const options = toQueryOptions(request, fakeGate.gate as never, new AbortController(), logger) as unknown as Record<string, unknown>;
    assert.deepEqual(options.thinking, { type: "enabled", budgetTokens: limit });
    // The pinned SDK has no maxTokens option; send only SDK-declared keys.
    assert.equal("maxTokens" in options, false);
    for (const key of Object.keys(options)) {
      assert.ok(["model","tools","abortController","permissionMode","settingSources","persistSession","includePartialMessages","hooks","canUseTool","stderr","thinking"].includes(key), `unexpected SDK option ${key}`);
    }
  }
  const off = toQueryOptions({ ...optionsMapperMinimalRequest(), thinking_level: "off", thinking_token_limit: 1000 }, fakeGate.gate as never, new AbortController(), logger) as unknown as Record<string, unknown>;
  assert.deepEqual(off.thinking, { type: "disabled" });
  assert.equal("maxTokens" in off, false);
});
