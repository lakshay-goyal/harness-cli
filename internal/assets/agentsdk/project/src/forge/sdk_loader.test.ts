import { test } from "node:test";
import assert from "node:assert/strict";

import { AgentSetupError } from "./agent_types.ts";
import { notLoggedInMessage, pointSdkAtOpenRouter, readSavedOpenRouterApiKey, toOpenRouterModel } from "./sdk_loader.ts";

const openRouterTestKey = "sk-or-" + "v1-agent-test-key";

// ADR 0008: the saved key is read from <forge folder>/credentials.json.
test("readSavedOpenRouterApiKey reads the key forge login saved", () => {
  const readTextFile = (path: string): string => {
    assert.equal(path, "/work/demo/.forge/credentials.json");
    return JSON.stringify({ schema_version: 1, openrouter_api_key: openRouterTestKey });
  };

  assert.equal(readSavedOpenRouterApiKey("/work/demo/.forge", readTextFile), openRouterTestKey);
});

// ADR 0008: no file, a bad file or a blank key is a setup error that says to run forge login, without the content.
test("readSavedOpenRouterApiKey without a usable key says to run forge login", () => {
  const badFiles: Array<string | undefined> = [undefined, "SECRET-CONTENT", "null", JSON.stringify({ schema_version: 1, openrouter_api_key: " " }), JSON.stringify({ schema_version: 9, openrouter_api_key: openRouterTestKey })];
  for (const fileText of badFiles) {
    const readTextFile = (): string => {
      if (fileText === undefined) {
        throw new Error("ENOENT");
      }
      return fileText;
    };

    assert.throws(
      () => readSavedOpenRouterApiKey("/work/demo/.forge", readTextFile),
      (error: unknown) => error instanceof AgentSetupError && error.message === notLoggedInMessage && !error.message.includes("SECRET"),
    );
  }
});

// ADR 0008: the SDK's environment points at OpenRouter with the key, and a shell ANTHROPIC_API_KEY is blanked.
test("pointSdkAtOpenRouter sets the OpenRouter variables and blanks ANTHROPIC_API_KEY", () => {
  const environment: Record<string, string | undefined> = { ANTHROPIC_API_KEY: "a-key-from-the-shell", CLAUDE_CODE_USE_BEDROCK: "1", PATH: "/usr/bin" };

  pointSdkAtOpenRouter(environment, openRouterTestKey);

  assert.deepEqual(environment, {
    ANTHROPIC_API_KEY: "",
    ANTHROPIC_AUTH_TOKEN: openRouterTestKey,
    ANTHROPIC_BASE_URL: "https://openrouter.ai/api",
    CLAUDE_CODE_DISABLE_TERMINAL_TITLE: "1",
    CLAUDE_CODE_USE_BEDROCK: "",
    CLAUDE_CODE_USE_VERTEX: "",
    PATH: "/usr/bin",
  });
});

// ADR 0008: model ids follow the same rule as Forge's Go side.
test("toOpenRouterModel turns Forge ids into OpenRouter ids", () => {
  assert.equal(toOpenRouterModel("claude-sonnet-5-5"), "anthropic/claude-sonnet-5.5");
  assert.equal(toOpenRouterModel("claude-sonnet-4-5-20250929"), "anthropic/claude-sonnet-4.5");
  assert.equal(toOpenRouterModel("anthropic/claude-opus-5.5"), "anthropic/claude-opus-5.5");
  assert.equal(toOpenRouterModel("gpt-5"), "gpt-5");
  assert.equal(toOpenRouterModel(""), "");
});
