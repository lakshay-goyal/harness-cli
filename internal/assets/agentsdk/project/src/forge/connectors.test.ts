import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { loadAgentConnectors } from "./connectors.ts";
import { loadAgentSdk } from "./sdk_loader.ts";
import { AgentSetupError } from "./agent_types.ts";

// connectorsTestProject makes a project folder, with a connectors.json when text is given.
function connectorsTestProject(connectorsText?: string): string {
  const folder = fs.mkdtempSync(path.join(os.tmpdir(), "agent-connectors-"));
  if (connectorsText !== undefined) {
    fs.writeFileSync(path.join(folder, "connectors.json"), connectorsText);
  }
  return folder;
}

// connectorsTestMessage returns the AgentSetupError message of a failing call.
function connectorsTestMessage(call: () => unknown): string {
  try {
    call();
  } catch (thrown) {
    assert.ok(thrown instanceof AgentSetupError, `expected AgentSetupError, got ${String(thrown)}`);
    return thrown.message;
  }
  assert.fail("expected an AgentSetupError");
}

// T30 (R25, E29): the names list decides what is read and checked.
test("connectors load the used servers, and an empty names list reads nothing", () => {
  const goodFile = JSON.stringify({ schema_version: 1, connectors: { "job-feed": { command: "node", args: ["feed.js"] }, other: { command: "x" } } });
  const folder = connectorsTestProject(goodFile);

  const servers = loadAgentConnectors(folder, ["job-feed"]);
  const noneNeeded = loadAgentConnectors(connectorsTestProject(), []);

  assert.deepEqual(servers, { "job-feed": { type: "stdio", command: "node", args: ["feed.js"] } });
  assert.deepEqual(noneNeeded, {});
});

// T30 (R25, E29): every setup failure has the §4.6 message.
test("connector problems are setup errors with the documented messages", () => {
  const missing = connectorsTestProject();
  const noEntry = connectorsTestProject(JSON.stringify({ schema_version: 1, connectors: {} }));
  const blankCommand = connectorsTestProject(JSON.stringify({ schema_version: 1, connectors: { "job-feed": { command: "  ", args: [] } } }));

  assert.equal(connectorsTestMessage(() => loadAgentConnectors(missing, ["job-feed"])), "connectors.json is missing; copy connectors.example.json and fill in each command");
  assert.equal(connectorsTestMessage(() => loadAgentConnectors(noEntry, ["job-feed"])), 'connectors.json has no connector "job-feed"');
  assert.equal(connectorsTestMessage(() => loadAgentConnectors(blankCommand, ["job-feed"])), 'connector "job-feed" needs a command');
});

// T56 (R25, E28): invalid JSON and a wrong schema_version have their own messages.
test("connectors.json that is not JSON or has the wrong version is refused", () => {
  const notJson = connectorsTestProject("{ nope");
  const wrongVersion = connectorsTestProject(JSON.stringify({ schema_version: 2, connectors: {} }));

  assert.equal(connectorsTestMessage(() => loadAgentConnectors(notJson, ["a"])), "connectors.json is not valid JSON");
  assert.equal(connectorsTestMessage(() => loadAgentConnectors(wrongVersion, ["a"])), "connectors.json schema_version must be 1");
});

// T30 (R25, E28): a package that cannot be loaded is a setup error with the install hint.
test("loadAgentSdk turns a missing package into the install hint", async () => {
  await assert.rejects(
    () => loadAgentSdk("@forge-test/package-that-does-not-exist"),
    (thrown: unknown) => thrown instanceof AgentSetupError && thrown.message === "@anthropic-ai/claude-agent-sdk is not installed; run npm install",
  );
});
