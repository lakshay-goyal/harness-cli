import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { loadAgentSdk } from "../src/sdk_loader.ts";
import { HostHarness, agentRunParams } from "./fakes/host_harness.ts";
import { FakeAgentSdk, successResultMessage } from "./fakes/fake_sdk.ts";

const dispatchAgentCapabilities = ["agent.run", "agent.fork", "agent.abort"];

// dispatchHostWithFakeSdk builds a host whose SDK loaded as the given fake.
function dispatchHostWithFakeSdk(sdk: FakeAgentSdk = new FakeAgentSdk([])): HostHarness {
  return new HostHarness({ sdkLoad: { sdk: sdk as never } });
}

// dispatchHostWithoutSdk builds a host whose SDK failed to load.
function dispatchHostWithoutSdk(code: "sdk_not_installed" | "sdk_incomplete" = "sdk_not_installed"): HostHarness {
  return new HostHarness({ sdkLoad: { sdk: null, reason: "Cannot find package '@anthropic-ai/claude-agent-sdk'", code } });
}

// T06 · R06, R07 (E05, E06)
test("host answers hello first and refuses other methods before it", { timeout: 5000 }, async () => {
  const sdk = new FakeAgentSdk([]);
  const harness = dispatchHostWithFakeSdk(sdk);
  const methodsBeforeHello = ["agent.run", "agent.fork", "agent.abort", "text.extract", "agent.dance", "test.not_a_capability"];

  for (let index = 0; index < methodsBeforeHello.length; index += 1) {
    harness.request(10 + index, methodsBeforeHello[index], methodsBeforeHello[index] === "agent.run" ? agentRunParams("run-1") : {});
  }
  harness.request(20, "sidecar.hello", { forge_version: "dev" });
  harness.request(21, "agent.run", agentRunParams("run-1"));
  harness.request(22, "sidecar.hello", { forge_version: "dev", protocol_version: 1 });

  for (let index = 0; index < methodsBeforeHello.length; index += 1) {
    assert.deepEqual(await harness.answerTo(10 + index), { jsonrpc: "2.0", id: 10 + index, error: { code: -32600, message: "sidecar.hello must be first" } }, `E05 ${methodsBeforeHello[index]}`);
  }
  const badHello = await harness.answerTo(20);
  assert.deepEqual(badHello, { jsonrpc: "2.0", id: 20, error: { code: -32602, message: "invalid params: protocol_version must be an integer", data: { field: "protocol_version" } } }, "E06");
  assert.deepEqual(await harness.answerTo(21), { jsonrpc: "2.0", id: 21, error: { code: -32600, message: "sidecar.hello must be first" } }, "a refused hello does not open the session");
  assert.deepEqual(await harness.answerTo(22), {
    jsonrpc: "2.0", id: 22, result: { protocol_version: 1, language: "typescript", sdk_version: "0.3.332", capabilities: dispatchAgentCapabilities },
  });
  assert.equal(sdk.queryCalls.length, 0, "no SDK run started");
});

// T07 · R07, R08, R25 (E07, E10; edge case EC17: agent.fork and agent.abort are refused too)
test("host without an SDK announces no agent capabilities and refuses agent methods", { timeout: 5000 }, async (t) => {
  await t.test("hello and agent methods", async () => {
    const harness = dispatchHostWithoutSdk();

    const hello = await harness.hello();
    const methods = ["agent.run", "agent.fork", "agent.abort", "text.extract"];
    const params: Record<string, object> = { "agent.run": agentRunParams("run-1"), "agent.fork": { session_id: "sess-1" }, "agent.abort": { run_id: "run-1" }, "text.extract": { html: "<p>x</p>", url: "https://example.com" } };
    for (let index = 0; index < methods.length; index += 1) {
      harness.request(2 + index, methods[index], params[methods[index]]);
    }

    assert.deepEqual(hello.result, { protocol_version: 1, language: "typescript", sdk_version: "", capabilities: [], unavailable: { code: "sdk_not_installed" } });
    assert.ok(harness.logLines.some((line) => line.startsWith("level=warn")), "the load failure is logged at warn");
    for (let index = 0; index < methods.length; index += 1) {
      assert.deepEqual(await harness.answerTo(2 + index), { jsonrpc: "2.0", id: 2 + index, error: { code: -32001, message: `capability not supported: ${methods[index]}` } });
    }
  });

  await t.test("an incomplete SDK also says why in hello", async () => {
    const harness = dispatchHostWithoutSdk("sdk_incomplete");

    const hello = await harness.hello();

    assert.deepEqual(hello.result, { protocol_version: 1, language: "typescript", sdk_version: "", capabilities: [], unavailable: { code: "sdk_incomplete" } });
  });

  await t.test("loadAgentSdk on an empty folder returns no SDK and a reason", async () => {
    const emptyPackageRoot = mkdtempSync(join(tmpdir(), "forge-sidecar-empty-"));
    try {
      const load = await loadAgentSdk(emptyPackageRoot);

      assert.equal(load.sdk, null);
      assert.equal(typeof (load as { reason: string }).reason, "string");
      assert.notEqual((load as { reason: string }).reason, "");
      assert.equal((load as { code: string }).code, "sdk_not_installed");
    } finally {
      rmSync(emptyPackageRoot, { recursive: true, force: true });
    }
  });
});

// T08 · R08, R09 (E08, E09)
test("host answers unknown methods, ignores notifications and reports handler crashes", { timeout: 5000 }, async (t) => {
  await t.test("E08 unknown method and E09 notification", async () => {
    const sdk = new FakeAgentSdk([]);
    const harness = dispatchHostWithFakeSdk(sdk);
    await harness.hello();

    harness.send({ jsonrpc: "2.0", method: "agent.run", params: {} });
    harness.send({ jsonrpc: "2.0", method: "agent.run", params: agentRunParams("run-1") });
    harness.request(2, "agent.dance", {});
    const unknownMethod = await harness.answerTo(2);
    await harness.settle();

    assert.deepEqual(unknownMethod, { jsonrpc: "2.0", id: 2, error: { code: -32601, message: "method not found: agent.dance" } });
    assert.equal(harness.frames().length, 2, "the notification got no answer");
    assert.equal(sdk.queryCalls.length, 0, "the notification started no run");
  });

  await t.test("a handler that throws gets -32603 without a stack, and the host keeps serving", async () => {
    const crashingSdk = new FakeAgentSdk([]);
    Object.defineProperty(crashingSdk, "version", {
      get(): string {
        throw new TypeError("version getter exploded");
      },
    });
    const harness = dispatchHostWithFakeSdk(crashingSdk);

    harness.request(1, "sidecar.hello", { forge_version: "dev", protocol_version: 1 });
    const crashAnswer = await harness.answerTo(1);
    harness.request(2, "agent.dance", {});
    const nextAnswer = await harness.answerTo(2);

    assert.deepEqual(crashAnswer, { jsonrpc: "2.0", id: 1, error: { code: -32603, message: "internal error" } });
    assert.ok(!harness.stdout.text.includes("exploded"), "no error text on stdout");
    assert.ok(!harness.stdout.text.includes("    at "), "no stack trace on stdout");
    assert.ok(harness.logLines.some((line) => line.startsWith("level=error")), "the crash is logged on stderr");
    assert.equal((nextAnswer.error as Record<string, unknown>).code, -32600, "the next request is served");
  });
});

// T32 · R06, R07 · edge cases EC11, EC12, EC13, EC15 (decisions: a second hello is answered again; the host
// always answers protocol_version 1 and leaves a version mismatch to the Go client (S09 R05); a blank
// forge_version is accepted; sidecar.shutdown before hello is refused like any other method, as R06 says)
test("host answers hello variants and refuses shutdown before hello", { timeout: 5000 }, async (t) => {
  await t.test("a second hello gets the same answer", async () => {
    const harness = dispatchHostWithFakeSdk();
    const first = await harness.hello();

    harness.request(2, "sidecar.hello", { forge_version: "dev", protocol_version: 1 });
    const second = await harness.answerTo(2);

    assert.deepEqual(second.result, first.result);
  });

  await t.test("protocol_version 2 is answered with protocol_version 1", async () => {
    const harness = dispatchHostWithFakeSdk();

    harness.request(1, "sidecar.hello", { forge_version: "dev", protocol_version: 2 });
    const answer = await harness.answerTo(1);

    assert.equal((answer.result as Record<string, unknown>).protocol_version, 1);
  });

  const badHellos = [
    { name: "protocol_version 1.5", params: { forge_version: "dev", protocol_version: 1.5 }, field: "protocol_version" },
    { name: "protocol_version as a string", params: { forge_version: "dev", protocol_version: "1" }, field: "protocol_version" },
    { name: "forge_version missing", params: { protocol_version: 1 }, field: "forge_version" },
    { name: "forge_version not a string", params: { forge_version: 5, protocol_version: 1 }, field: "forge_version" },
  ];
  for (const badHello of badHellos) {
    await t.test(badHello.name, async () => {
      const harness = dispatchHostWithFakeSdk();

      harness.request(1, "sidecar.hello", badHello.params);
      const answer = await harness.answerTo(1);

      const error = answer.error as Record<string, unknown>;
      assert.equal(error.code, -32602);
      assert.match(String(error.message), new RegExp(`^invalid params: ${badHello.field} `));
      assert.deepEqual(error.data, { field: badHello.field });
    });
  }

  await t.test("a blank forge_version is accepted", async () => {
    const harness = dispatchHostWithFakeSdk();

    harness.request(1, "sidecar.hello", { forge_version: "", protocol_version: 1 });
    const answer = await harness.answerTo(1);

    assert.equal((answer.result as Record<string, unknown>).language, "typescript");
  });

  await t.test("shutdown before hello is refused and the host keeps running", async () => {
    const harness = dispatchHostWithFakeSdk();

    harness.request(1, "sidecar.shutdown", {});
    const answer = await harness.answerTo(1);
    await harness.settle();

    assert.deepEqual(answer, { jsonrpc: "2.0", id: 1, error: { code: -32600, message: "sidecar.hello must be first" } });
    assert.equal(harness.stopReadingCalls, 0);
    assert.deepEqual(harness.exitCodes, []);
  });
});

// T34 · R09 · edge case EC19 (decision: when a run's answer cannot be encoded as JSON the host answers that id
// with -32603 instead of leaving Forge waiting)
test("host answers internal error when a run result cannot be encoded", { timeout: 5000 }, async () => {
  const unencodableResult = { ...successResultMessage("sess-1", "Done", 1, 1, 0), structured_output: { big: 10n } };
  const harness = dispatchHostWithFakeSdk(new FakeAgentSdk([[{ kind: "message", message: unencodableResult }]]));
  await harness.hello();

  harness.request(2, "agent.run", agentRunParams("run-1"));
  const runAnswer = await harness.answerTo(2);
  harness.request(3, "agent.dance", {});
  const nextAnswer = await harness.answerTo(3);

  assert.deepEqual(runAnswer, { jsonrpc: "2.0", id: 2, error: { code: -32603, message: "internal error" } });
  assert.equal((nextAnswer.error as Record<string, unknown>).code, -32601, "the host keeps serving");
});

// T02 · R04 (E11: the host answers a line the reader skipped as too long, then keeps serving)
test("host answers a too-long line with -32700 and then serves hello", { timeout: 5000 }, async () => {
  const harness = dispatchHostWithFakeSdk();

  harness.host.handleLineTooLong();
  const hello = await harness.hello();

  assert.deepEqual(harness.frames()[0], { jsonrpc: "2.0", id: null, error: { code: -32700, message: "line too long" } });
  assert.equal(harness.frames().length, 2, "one error frame, then the hello answer");
  assert.equal((hello.result as Record<string, unknown>).language, "typescript", "the host keeps serving");
});
