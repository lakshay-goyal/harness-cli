import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";

import { HostHarness } from "./fakes/host_harness.ts";
import { fakeSdkFromCore } from "./fakes/fake_core_sdk.ts";
import { skipWithoutPackage } from "./fakes/npm_packages.ts";
import type { AgentSdkLoad } from "../src/sdk_loader.ts";

// conformanceFolder is found from this file, never from the working directory (edge case EC67).
const conformanceFolder = new URL("../../protocol/conformance/", import.meta.url);
const conformanceTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/;

type ConformanceTranscript = {
  name: string;
  requires_capabilities: string[];
  sdk_unavailable?: "sdk_not_installed" | "sdk_incomplete";
  fake_core: Record<string, unknown>;
  steps: { from: "forge" | "sidecar"; message?: Record<string, unknown>; raw?: string }[];
};

// conformanceTranscripts reads every transcript file in name order.
function conformanceTranscripts(): { fileName: string; transcript: ConformanceTranscript }[] {
  const transcripts: { fileName: string; transcript: ConformanceTranscript }[] = [];
  const fileNames = readdirSync(conformanceFolder).filter((fileName) => fileName.endsWith(".json")).sort();
  for (const fileName of fileNames) {
    const transcript = JSON.parse(readFileSync(new URL(fileName, conformanceFolder), "utf8")) as ConformanceTranscript;
    transcripts.push({ fileName, transcript });
  }
  return transcripts;
}

// conformanceMatch checks an actual value against a recorded one (README §4): placeholders match a kind of value,
// objects match when every recorded key matches, and extra keys are allowed except inside a sidecar `result`.
function conformanceMatch(actual: unknown, expected: unknown, path: string, exactKeys: boolean): void {
  if (typeof expected === "string" && expected.startsWith("$any_")) {
    conformanceMatchPlaceholder(actual, expected, path);
    return;
  }
  if (Array.isArray(expected)) {
    assert.ok(Array.isArray(actual), `${path} should be an array`);
    assert.equal((actual as unknown[]).length, expected.length, `${path} length`);
    for (let index = 0; index < expected.length; index += 1) {
      conformanceMatch((actual as unknown[])[index], expected[index], `${path}[${index}]`, exactKeys);
    }
    return;
  }
  if (expected !== null && typeof expected === "object") {
    assert.ok(actual !== null && typeof actual === "object" && !Array.isArray(actual), `${path} should be an object, got ${JSON.stringify(actual)}`);
    const actualObject = actual as Record<string, unknown>;
    for (const [key, expectedValue] of Object.entries(expected)) {
      assert.ok(key in actualObject, `${path}.${key} is missing`);
      conformanceMatch(actualObject[key], expectedValue, `${path}.${key}`, exactKeys || (path === "$" && key === "result"));
    }
    if (exactKeys) {
      assert.deepEqual(Object.keys(actualObject).sort(), Object.keys(expected).sort(), `${path} must have no extra keys`);
    }
    return;
  }
  assert.deepEqual(actual, expected, `${path} differs`);
}

function conformanceMatchPlaceholder(actual: unknown, placeholder: string, path: string): void {
  const checks: Record<string, (value: unknown) => boolean> = {
    $any_string: (value) => typeof value === "string",
    $any_timestamp: (value) => typeof value === "string" && conformanceTimestampPattern.test(value),
    $any_number: (value) => typeof value === "number",
    $any_array: (value) => Array.isArray(value),
    $any_object: (value) => value !== null && typeof value === "object" && !Array.isArray(value),
  };
  const check = checks[placeholder];
  assert.ok(check !== undefined, `${path}: unknown placeholder ${placeholder}`);
  assert.ok(check(actual), `${path}: ${JSON.stringify(actual)} is not ${placeholder}`);
}

// conformanceSkipWithoutZod is the reason to skip a transcript with custom tools, or false: the host describes a custom
// tool with the zod package, which `make setup` installs.
const conformanceSkipWithoutZod = skipWithoutPackage("zod");

// conformanceSkipReason says why a transcript cannot run here, or returns "" when it can.
function conformanceSkipReason(transcript: ConformanceTranscript, announced: string[]): string {
  const missing = transcript.requires_capabilities.filter((capability) => !announced.includes(capability));
  if (missing.length > 0) {
    return `skipped: ${transcript.name} requires ${missing.join(", ")}, which this host does not announce`;
  }
  if (transcript.fake_core.custom_tool_calls !== undefined && conformanceSkipWithoutZod !== false) {
    return `skipped: ${transcript.name}: ${conformanceSkipWithoutZod}`;
  }
  return "";
}

// conformanceAnnouncedCapabilities asks a fresh host for its hello capabilities.
async function conformanceAnnouncedCapabilities(sdkLoad: AgentSdkLoad): Promise<string[]> {
  const probe = new HostHarness({ sdkLoad });
  const hello = await probe.hello();
  return (hello.result as Record<string, unknown>).capabilities as string[];
}

// conformanceReplay plays the forge steps into a fresh host and checks every sidecar step, in wire order.
async function conformanceReplay(transcript: ConformanceTranscript, sdkLoad: AgentSdkLoad): Promise<void> {
  const harness = new HostHarness({ sdkLoad });
  for (let index = 0; index < transcript.steps.length; index += 1) {
    const step = transcript.steps[index];
    if (step.from === "forge" && step.raw !== undefined) {
      harness.sendRaw(step.raw);
      continue;
    }
    if (step.from === "forge") {
      harness.send(step.message as object);
      continue;
    }
    const frame = await harness.nextFrame();
    conformanceMatch(frame, step.message, "$", false);
  }
  await harness.settle();
  assert.equal(harness.frames().length, harness.readCursor, `no frames beyond the transcript; extra: ${JSON.stringify(harness.frames().slice(harness.readCursor))}`);
}

// conformanceReplayAll registers one subtest per transcript, skipping (by name) those that cannot run here.
async function conformanceReplayAll(t: { test: (name: string, body: (subtest: { skip: (message: string) => void }) => Promise<void>) => Promise<void> }, sdkLoadFor: (transcript: ConformanceTranscript) => AgentSdkLoad, announced: string[]): Promise<string[]> {
  const skipped: string[] = [];
  for (const entry of conformanceTranscripts()) {
    const skipReason = conformanceSkipReason(entry.transcript, announced);
    if (skipReason !== "") {
      skipped.push(entry.transcript.name);
    }
    await t.test(`${entry.fileName} (${entry.transcript.name})`, async (subtest) => {
      if (skipReason !== "") {
        subtest.skip(skipReason);
        return;
      }
      await conformanceReplay(entry.transcript, sdkLoadFor(entry.transcript));
    });
  }
  return skipped;
}

// T24 · R27 (E69, E70, E71)
test("every S09 transcript the host supports replays exactly", { timeout: 20000 }, async (t) => {
  const fileNames = conformanceTranscripts().map((entry) => entry.fileName);
  assert.ok(fileNames.length >= 8, `expected the eight S09 transcripts, found ${fileNames.join(", ")}`);

  await t.test("with the fake SDK loaded, all transcripts run", async (withSdk) => {
    const sdkLoadFor = (transcript: ConformanceTranscript): AgentSdkLoad => {
      if (transcript.sdk_unavailable !== undefined) {
        return { sdk: null, reason: transcript.sdk_unavailable, code: transcript.sdk_unavailable };
      }
      return { sdk: fakeSdkFromCore(transcript.fake_core) as never };
    };
    const announced = await conformanceAnnouncedCapabilities(sdkLoadFor(conformanceTranscripts()[0].transcript));

    const skipped = await conformanceReplayAll(withSdk as never, sdkLoadFor, announced);

    const expectedSkipped = conformanceSkipWithoutZod === false ? [] : ["tool_call"];
    assert.deepEqual(skipped, expectedSkipped, "with the SDK and the npm packages every transcript must run");
  });

  await t.test("without an SDK, agent transcripts are skipped by name", async (withoutSdk) => {
    const missingSdk: AgentSdkLoad = { sdk: null, reason: "not installed", code: "sdk_not_installed" };
    const sdkLoadFor = (transcript: ConformanceTranscript): AgentSdkLoad => {
      if (transcript.sdk_unavailable !== undefined) {
        return { sdk: null, reason: transcript.sdk_unavailable, code: transcript.sdk_unavailable };
      }
      if (transcript.requires_capabilities.length > 0) {
        return missingSdk;
      }
      return { sdk: fakeSdkFromCore(transcript.fake_core) as never };
    };
    const announced = await conformanceAnnouncedCapabilities(missingSdk);

    const skipped = await conformanceReplayAll(withoutSdk as never, sdkLoadFor, announced);

    assert.deepEqual(skipped, ["agent_run_with_events", "gate_deny", "gate_error_denies", "agent_abort", "agent_run_session_models", "agent_abort_usage", "agent_run_reported_cost", "agent_run_thinking_level", "tool_call"]);
  });
});
