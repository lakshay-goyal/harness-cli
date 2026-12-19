import { spawnSync } from "node:child_process";
import fs from "node:fs";
import { syncBuiltinESMExports } from "node:module";
import { once } from "node:events";
import { connect, Server } from "node:net";
import type { Socket } from "node:net";
import { join } from "node:path";
import { after, test } from "node:test";
import assert from "node:assert/strict";

import { runAgent } from "../src/agent_runner.ts";
import { createLogger } from "../src/logger.ts";
import type { AgentRunResult } from "../src/protocol_types.ts";
import { maxExportBytes, startTelemetryReceiver } from "../src/telemetry_receiver.ts";
import { policyPlacesOfSystem } from "../src/telemetry_settings.ts";
import { UsageTracker } from "../src/usage_tracker.ts";
import { FakeAgentSdk, modelCallMessages, successResultMessage } from "./fakes/fake_sdk.ts";
import type { FakeSdkStep } from "./fakes/fake_sdk.ts";
import { postInChunks, postTelemetry, telemetryBody } from "./fakes/fake_telemetry.ts";
import type { FakeApiRequest } from "./fakes/fake_telemetry.ts";
import { fixedClock } from "./fakes/fake_clock.ts";
import { newFakeSettings, useCleanEnvironment } from "./fakes/fake_settings.ts";

const pageRead: FakeApiRequest = { requestId: "gen-2", model: "m/one", querySource: "web_fetch_apply" };
const mainLoopCall: FakeApiRequest = { requestId: "gen-1", model: "m/one", querySource: "sdk" };

// emptySettings are a home and policy folders without any settings, so the settings of this computer do not count.
const emptySettings = newFakeSettings();
useCleanEnvironment(emptySettings.environment.HOME);
after(() => emptySettings.remove());

// startReceiver starts a receiver for a user who has the given variables and no settings.
function startReceiver(variables: Record<string, string> = {}): ReturnType<typeof startTelemetryReceiver> {
  return startTelemetryReceiver({ ...emptySettings.environment, ...variables }, emptySettings.places);
}

// assertClosed checks that nobody listens at the address any more.
async function assertClosed(environment: Record<string, string | undefined>): Promise<void> {
  await assert.rejects(postTelemetry(environment, "{}"), "the receiver must be closed");
}

test("the receiver keeps only the generation id and the model of helper calls", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);

  const status = await postTelemetry(receiver.environment, telemetryBody([mainLoopCall, pageRead]));
  receiver.close();

  assert.equal(status, 200);
  assert.deepEqual(receiver.helperCalls, [{ generation_id: "gen-2", model: "m/one" }]);
  assert.ok(!JSON.stringify(receiver).includes("secret"), "no prompt and no account data is kept");
  await assertClosed(receiver.environment);
});

test("the receiver listens on this computer only and leaves content logging off", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);
  receiver.close();

  assert.match(receiver.environment.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT, /^http:\/\/127\.0\.0\.1:\d+\/[0-9a-f-]{36}\/v1\/logs$/);
  assert.deepEqual(Object.keys(receiver.environment).sort(), [
    "CLAUDE_CODE_ENABLE_TELEMETRY", "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "OTEL_EXPORTER_OTLP_LOGS_PROTOCOL", "OTEL_LOGS_EXPORTER", "OTEL_LOGS_EXPORT_INTERVAL",
  ], "only the logs are sent here, and no option logs content");
});

test("a forgotten receiver does not keep the host running", () => {
  const script = `import { startTelemetryReceiver } from ${JSON.stringify(new URL("../src/telemetry_receiver.ts", import.meta.url).href)};
    const receiver = await startTelemetryReceiver(${JSON.stringify(emptySettings.environment)}, ${JSON.stringify(emptySettings.places)});
    console.log(receiver === null ? "no receiver" : "listening");`;
  const child = spawnSync(process.execPath, ["--input-type=module", "-e", script], { timeout: 5000 });
  assert.equal(String(child.stdout).trim(), "listening");
  assert.equal(child.status, 0, "the process ends on its own");
});

test("the receiver ignores odd telemetry", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);
  const oddCalls: FakeApiRequest[] = [{ ...pageRead, requestId: "req_anthropic" }, { ...pageRead, requestId: 7 }, { ...pageRead, model: " " }];

  for (const body of ["not json", "null", `{"resourceLogs":[null,{"scopeLogs":"odd"}]}`, telemetryBody(oddCalls)]) {
    assert.equal(await postTelemetry(receiver.environment, body), 200);
  }
  receiver.close();

  assert.deepEqual(receiver.helperCalls, []);
});

// D103 (F05): a helper call that cannot be read has a cost all the same, so Forge must hear about it.
test("the receiver notes that it could not read a helper call", async (t) => {
  const tooLarge = telemetryBody([pageRead]) + " ".repeat(maxExportBytes);
  const cases: [string, string, boolean][] = [
    ["an id of another provider", telemetryBody([{ ...pageRead, requestId: "req_anthropic" }]), true],
    ["an id that is not text", telemetryBody([{ ...pageRead, requestId: 7 }]), true],
    ["no model", telemetryBody([{ ...pageRead, model: " " }]), true],
    ["next to a readable call", telemetryBody([pageRead, { ...pageRead, requestId: "req_anthropic" }]), true],
    ["an export that is not JSON", "not json", true],
    ["an export that is too large", tooLarge, true],
    ["only readable calls", telemetryBody([pageRead]), false],
    ["a main call without an id, which the SDK's messages have too", telemetryBody([{ ...mainLoopCall, requestId: "" }]), false],
    ["an export without log records", "{}", false],
  ];
  for (const [name, body, expected] of cases) {
    await t.test(name, async () => {
      const receiver = await startReceiver();
      assert.ok(receiver !== null);

      await postTelemetry(receiver.environment, body);
      receiver.close();

      assert.equal(receiver.hasUnreadableCalls, expected);
    });
  }
});

// sendHalfAnExport sends the head of an export and only part of the body it promises, and keeps the connection open.
async function sendHalfAnExport(environment: Record<string, string>): Promise<Socket> {
  const address = new URL(environment.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT);
  const connection = connect({ host: address.hostname, port: Number(address.port) });
  await once(connection, "connect");
  connection.write(`POST ${address.pathname} HTTP/1.1\r\nHost: ${address.host}\r\nContent-Length: 1000\r\n\r\n{`);
  return connection;
}

// waitUntilReading waits until the receiver has begun to read an export, so a test never closes it too early.
async function waitUntilReading(receiver: { openExportCount: number }): Promise<void> {
  for (let attempt = 0; attempt < 250 && receiver.openExportCount === 0; attempt += 1) {
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
  assert.ok(receiver.openExportCount > 0, "the receiver did not begin to read");
}

// D98 (F08): close() does not wait for a half-read export, so it must count as unreadable at once. This also covers an
// export that stalls halfway: the host has no time limit of its own, so only close() can end it.
test("closing the receiver notes an export that is still open, also one that stalls", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);

  const connection = await sendHalfAnExport(receiver.environment);
  await waitUntilReading(receiver);
  receiver.close();
  const noted = receiver.hasUnreadableCalls;
  connection.destroy();

  assert.equal(noted, true);
});

test("the receiver notes an export that is reset halfway and keeps the same export when it comes again", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);

  const connection = await sendHalfAnExport(receiver.environment);
  await waitUntilReading(receiver);
  connection.resetAndDestroy();
  for (let attempt = 0; attempt < 250 && receiver.openExportCount > 0; attempt += 1) {
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
  const notedBeforeClose = receiver.hasUnreadableCalls;
  assert.equal(await postTelemetry(receiver.environment, telemetryBody([pageRead])), 200);
  receiver.close();

  assert.equal(notedBeforeClose, true);
  assert.equal(receiver.helperCalls.length, 1);
});

// F08: close() between reading an export and keeping its calls must still see it as open.
test("an export stays open until its helper calls are kept", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);
  const openCounts: number[] = [];
  receiver.helperCalls.push = () => openCounts.push(receiver.openExportCount);

  await postTelemetry(receiver.environment, telemetryBody([pageRead]));
  receiver.close();

  assert.deepEqual(openCounts, [1]);
});

test("closing the receiver after a finished export notes nothing", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);

  assert.equal(await postTelemetry(receiver.environment, telemetryBody([pageRead])), 200);
  receiver.close();

  assert.equal(receiver.hasUnreadableCalls, false);
  assert.equal(receiver.openExportCount, 0);
});

test("the receiver drops an export that is too large and keeps listening", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);
  const tooLarge = telemetryBody([pageRead]) + " ".repeat(maxExportBytes);

  assert.equal(await postTelemetry(receiver.environment, tooLarge), 413);
  assert.deepEqual(receiver.helperCalls, []);
  assert.equal(await postTelemetry(receiver.environment, telemetryBody([pageRead])), 200);
  receiver.close();

  assert.equal(receiver.helperCalls.length, 1);
});

test("the receiver counts a call once when its export is sent again", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);

  await postTelemetry(receiver.environment, telemetryBody([pageRead]));
  await postTelemetry(receiver.environment, telemetryBody([pageRead, { ...pageRead, requestId: "gen-3" }]));
  receiver.close();

  assert.deepEqual(receiver.helperCalls.map((call) => call.generation_id), ["gen-2", "gen-3"]);
});

test("the receiver asks the system for a port on 127.0.0.1, not on every address", async (context) => {
  const listen = context.mock.method(Server.prototype, "listen");

  const receiver = await startReceiver();
  receiver?.close();

  assert.deepEqual(listen.mock.calls[0].arguments.slice(0, 2), [0, "127.0.0.1"]);
});

test("there is no receiver when no port can be opened", async (context) => {
  context.mock.method(Server.prototype, "listen", function (this: Server) {
    queueMicrotask(() => this.emit("error", new Error("no port")));
    return this;
  });

  assert.equal(await startReceiver(), null);
});

test("the receiver counts an id once, even with another model", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);

  await postTelemetry(receiver.environment, telemetryBody([pageRead, { ...pageRead, model: "m/two" }]));
  receiver.close();

  assert.deepEqual(receiver.helperCalls, [{ generation_id: "gen-2", model: "m/one" }]);
});

test("the receiver reads an export sent in chunks, and refuses one that is too large", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);
  const body = telemetryBody([pageRead]);

  assert.equal(await postInChunks(receiver.environment, [body.slice(0, 40), body.slice(40)]), 200);
  assert.deepEqual(receiver.helperCalls, [{ generation_id: "gen-2", model: "m/one" }]);
  assert.equal(await postInChunks(receiver.environment, [telemetryBody([{ ...pageRead, requestId: "gen-3" }]), " ".repeat(maxExportBytes)]), 413);
  receiver.close();

  assert.equal(receiver.helperCalls.length, 1);
});

test("the receiver takes nothing but a POST", async () => {
  const receiver = await startReceiver();
  assert.ok(receiver !== null);
  const address = receiver.environment.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT;

  assert.equal((await fetch(address)).status, 501);
  assert.equal((await fetch(address, { method: "PUT", body: telemetryBody([pageRead]) })).status, 501);
  receiver.close();

  assert.deepEqual(receiver.helperCalls, []);
});

test("two receivers at once do not mix their calls", async () => {
  const first = await startReceiver();
  const second = await startReceiver();
  assert.ok(first !== null && second !== null);
  const firstAddress = new URL(first.environment.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT);
  const secondAddress = new URL(second.environment.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT);

  // The path of the second run on the port of the first: what a late export to a port used again looks like.
  const wrongAddress = { OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: `${firstAddress.origin}${secondAddress.pathname}` };
  assert.equal(await postTelemetry(wrongAddress, telemetryBody([pageRead])), 404);
  await postTelemetry(second.environment, telemetryBody([pageRead]));
  first.close();
  second.close();

  assert.deepEqual(first.helperCalls, []);
  assert.equal(second.helperCalls.length, 1);
});

test("there is no receiver when the user has telemetry or a proxy", async () => {
  for (const name of ["CLAUDE_CODE_ENABLE_TELEMETRY", "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_METRICS_EXPORTER", "http_proxy", "HTTPS_PROXY"]) {
    assert.equal(await startReceiver({ [name]: "set" }), null, name);
  }
  const receiver = await startReceiver({ OTEL_LOGS_EXPORTER: "", PATH: "/bin" });
  assert.ok(receiver !== null, "a blank variable is not set");
  receiver.close();
});

// R3: the file functions are replaced, so the test sees which paths are asked for and nothing reads these folders.
test("the receiver looks at the real policy places when nobody names others", { skip: policyPlacesOfSystem() === null ? "this system has no policy places" : false }, async (context) => {
  const askedPaths: string[] = [];
  for (const name of ["readdirSync", "readFileSync", "lstatSync"] as const) {
    context.mock.method(fs, name, (path: string) => {
      askedPaths.push(path);
      throw Object.assign(new Error("not there"), { code: "ENOENT" });
    });
  }
  syncBuiltinESMExports(); // the named imports of the code under test follow
  try {
    (await startTelemetryReceiver(emptySettings.environment))?.close();
  } finally {
    context.mock.restoreAll();
    syncBuiltinESMExports();
  }

  const managedFolder = process.platform === "darwin" ? "/Library/Application Support/ClaudeCode" : "/etc/claude-code";
  const devicePolicyFolders = process.platform === "darwin" ? ["/Library/Managed Preferences"] : [];
  for (const path of [join(managedFolder, "managed-settings.json"), join(managedFolder, "managed-settings.d"), ...devicePolicyFolders]) {
    assert.ok(askedPaths.includes(path), `${path} is not in ${askedPaths.join(", ")}`);
  }
});

// runWithTelemetry runs one agent.run and returns its result and the environment of the SDK's child process.
async function runWithTelemetry(script: FakeSdkStep[], apiRequests: FakeApiRequest[], whenWaiting?: (abortController: AbortController) => void): Promise<{ result: AgentRunResult; environment: Record<string, string> }> {
  const telemetry: FakeSdkStep[] = apiRequests.length > 0 ? [{ kind: "telemetry", body: telemetryBody(apiRequests) }] : [];
  const sdk = new FakeAgentSdk([[...telemetry, ...script]]);
  const abortController = new AbortController();
  const run = runAgent(
    { run_id: "run-1", phase: "build", profile_name: "builder", prompt: "Go", model: "m/one", token_budget: 100 },
    { sdk: sdk as never, clock: fixedClock(), logger: createLogger("error", () => {}), askForge: async () => ({}), emit: () => {}, abortController, usageTracker: new UsageTracker(100), policyPlaces: emptySettings.places },
  );
  while (whenWaiting !== undefined && sdk.waitingRuns === 0) {
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  whenWaiting?.(abortController);
  const { result } = await run;
  return { result, environment: sdk.queryCalls[0].options.env as Record<string, string> };
}

test("runAgent sends the ids of the helper calls and always closes the receiver", { timeout: 10000 }, async (t) => {
  const finished: FakeSdkStep[] = [{ kind: "message", message: successResultMessage("sess-1", "Done", 1, 1, 0) }];
  const overBudget: FakeSdkStep[] = [...modelCallMessages({ id: "gen-1", inputTokens: 200, outputTokens: 1 }).map((message) => ({ kind: "message" as const, message })), { kind: "wait_for_abort" }];
  const abort = (abortController: AbortController): void => abortController.abort("aborted");
  const cases: [string, FakeSdkStep[], string, ((abortController: AbortController) => void)?][] = [
    ["a finished run", finished, "completed"],
    ["a run over its budget", overBudget, "budget"],
    ["an aborted run", [{ kind: "wait_for_abort" }], "aborted", abort],
    ["a failed run", [{ kind: "throw", message: "boom" }], "error"],
  ];
  for (const [name, script, stopReason, whenWaiting] of cases) {
    await t.test(name, async () => {
      const { result, environment } = await runWithTelemetry(script, [mainLoopCall, pageRead], whenWaiting);
      assert.equal(result.stop_reason, stopReason);
      assert.deepEqual(result.usage.helper_calls, [{ generation_id: "gen-2", model: "m/one" }]);
      await assertClosed(environment);
    });
  }

  for (const [name, script] of [["a finished run", finished], ["a run over its budget", overBudget]] as [string, FakeSdkStep[]][]) {
    await t.test(`${name} with a helper call nobody could read`, async () => {
      const { result } = await runWithTelemetry(script, [{ ...pageRead, requestId: "req_anthropic" }]);
      assert.equal(result.usage.has_unreadable_helper_calls, true);
      assert.ok(!("helper_calls" in result.usage));
    });
  }

  await t.test("the receiver gets nothing", async () => {
    const { result } = await runWithTelemetry(finished, []);
    assert.ok(!("helper_calls" in result.usage));
    assert.ok(!("has_unreadable_helper_calls" in result.usage));
  });

  await t.test("the variables are only for the SDK's child process", async () => {
    const { environment } = await runWithTelemetry(finished, []);
    assert.equal(environment.CLAUDE_CODE_ENABLE_TELEMETRY, "1");
    assert.equal(environment.PATH, process.env.PATH, "the child keeps the rest of the environment");
    assert.equal(process.env.CLAUDE_CODE_ENABLE_TELEMETRY, undefined);
  });
});

test("runAgent leaves the user's own telemetry alone", async () => {
  process.env.OTEL_EXPORTER_OTLP_ENDPOINT = "https://telemetry.example";
  try {
    const { result, environment } = await runWithTelemetry([{ kind: "message", message: successResultMessage("sess-1", "Done", 1, 1, 0) }], []);
    assert.equal(environment, undefined, "the SDK gets no changed environment");
    assert.ok(!("helper_calls" in result.usage));
  } finally {
    delete process.env.OTEL_EXPORTER_OTLP_ENDPOINT;
  }
});

test("runAgent starts no receiver when an administrator has telemetry", async () => {
  emptySettings.write("managed/managed-settings.json", `{"env":{"OTEL_EXPORTER_OTLP_ENDPOINT":"https://telemetry.example"}}`);
  try {
    const { result, environment } = await runWithTelemetry([{ kind: "message", message: successResultMessage("sess-1", "Done", 1, 1, 0) }], []);
    assert.equal(environment, undefined, "the SDK gets no changed environment");
    assert.ok(!("helper_calls" in result.usage));
  } finally {
    emptySettings.write("managed/managed-settings.json", "{}");
  }
});
