import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { LlmConfigurationError } from "./errors.ts";
import { notLoggedInMessage, readSavedOpenRouterApiKey, toOpenRouterModel } from "./openrouter.ts";

const openRouterTestKey = "sk-or-" + "v1-openrouter-test-key";

// ADR 0008: Forge model ids become OpenRouter ids, with the same rule as the Go side.
test("toOpenRouterModel turns Forge ids into OpenRouter ids", () => {
  const cases: Array<[string, string]> = [
    ["claude-opus-5-5", "anthropic/claude-opus-5.5"],
    ["claude-haiku-5-5", "anthropic/claude-haiku-5.5"],
    ["claude-sonnet-5", "anthropic/claude-sonnet-5"],
    ["claude-sonnet-4-5-20250929", "anthropic/claude-sonnet-4.5"],
    ["anthropic/claude-opus-5.5", "anthropic/claude-opus-5.5"],
    ["openai/gpt-5", "openai/gpt-5"],
    ["gpt-5", "gpt-5"],
    ["  claude-opus-5-5 ", "anthropic/claude-opus-5.5"],
    ["claude-opus", "anthropic/claude-opus"],
    ["", ""],
  ];
  for (const [model, expected] of cases) {
    assert.equal(toOpenRouterModel(model), expected, model);
  }
});

// ADR 0008: the default reader finds the key in a real credentials.json written like Forge writes it.
test("readSavedOpenRouterApiKey reads credentials.json from the forge folder", () => {
  const forgeDirectory = mkdtempSync(join(tmpdir(), "forge-credentials-"));
  writeFileSync(join(forgeDirectory, "credentials.json"), JSON.stringify({ schema_version: 1, openrouter_api_key: openRouterTestKey }, null, 2) + "\n");

  assert.equal(readSavedOpenRouterApiKey(forgeDirectory), openRouterTestKey);
});

// ADR 0008: a forge folder without credentials.json means "run forge login".
test("readSavedOpenRouterApiKey without a saved key says to run forge login", () => {
  const forgeDirectory = mkdtempSync(join(tmpdir(), "forge-no-credentials-"));

  assert.throws(
    () => readSavedOpenRouterApiKey(forgeDirectory),
    (error: unknown) => error instanceof LlmConfigurationError && error.reason === "missing_api_key" && error.message === notLoggedInMessage,
  );
});
