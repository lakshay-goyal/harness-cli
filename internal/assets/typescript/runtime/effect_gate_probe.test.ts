import { after, test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { readLedger, simulationLedgerPath } from "./ledger.ts";
import { createFixtureConnectorClient } from "./connector_client.ts";
import { EffectGate, EffectGateError } from "./effect_gate.ts";

// Spec S77 §4.1: the probe mode of the effect gate. A probe gate holds no connector and no ledger, and refuses every write.

const probeGateRunId = "run-20261209T100000-0a1b2c";
const probeGateFixedTime = "2026-12-09T10:00:00.000Z";
const probeGateRefusalPrefix = "probe mode refuses every write; nothing was sent to ";

// probeGateFixedNow is the clock every gate in this file uses.
function probeGateFixedNow(): Date {
  return new Date(probeGateFixedTime);
}

const probeGateTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-probe-gate-"));
after(() => {
  rmSync(probeGateTemporaryRoot, { recursive: true, force: true });
});

let probeGateFolderCounter = 0;

// probeGateNewFolder returns a fresh empty folder for one test.
function probeGateNewFolder(): string {
  probeGateFolderCounter += 1;
  const folder = join(probeGateTemporaryRoot, `case-${probeGateFolderCounter}`);
  mkdirSync(folder, { recursive: true });
  return folder;
}

// probeGateRequest is a valid publish write, with any fields replaced.
function probeGateRequest(overrides: Record<string, unknown> = {}): any {
  return {
    run_id: probeGateRunId,
    node_id: "publish",
    connector: "x",
    operation: "create_post",
    effects: "external_write",
    payload: { text: "PAYLOADMARKER Shipping notes for week 49" },
    idempotency_key: "5f0c-e2",
    ...overrides,
  };
}

// ProbeGateTrapConnector counts calls and fails when called.
type ProbeGateTrapConnector = { name: string; callCount: number; call: (...parts: unknown[]) => Promise<unknown>; close: () => Promise<void> };

// probeGateTrapConnector returns a connector named x whose call counts and throws.
function probeGateTrapConnector(): ProbeGateTrapConnector {
  const connector: ProbeGateTrapConnector = {
    name: "x",
    callCount: 0,
    call: async () => {
      connector.callCount += 1;
      throw new Error("the connector must not be called");
    },
    close: async () => {},
  };
  return connector;
}

// probeGateIsGateError returns an assert matcher for an EffectGateError with the given reason.
function probeGateIsGateError(reason: string): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof EffectGateError, `expected EffectGateError, got ${String(error)}`);
    assert.equal(error.reason, reason);
    return true;
  };
}

// probeGateRefusal returns an assert matcher for probe_refuses_writes naming exactly the given connector text.
function probeGateRefusal(namedConnector: string): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof EffectGateError, `expected EffectGateError, got ${String(error)}`);
    assert.equal(error.reason, "probe_refuses_writes");
    assert.equal(error.message, probeGateRefusalPrefix + namedConnector);
    assert.ok(!error.message.includes("PAYLOADMARKER"), "the refusal must never repeat the payload");
    return true;
  };
}

// probeGateCountingRequest wraps a request in a Proxy that records every property read.
function probeGateCountingRequest(request: Record<string, unknown>): { proxy: any; readKeys: string[] } {
  const readKeys: string[] = [];
  const proxy = new Proxy(request, {
    get(target, key, receiver) {
      readKeys.push(String(key));
      return Reflect.get(target, key, receiver);
    },
  });
  return { proxy, readKeys };
}

// T01 · R01, R02 · E01, E02 (finder E02 non-object requests, finder E03 safe connector names)
test("the probe gate refuses every write and holds no write path", async (t) => {
  await t.test("a probe gate needs no connector and no ledger path", () => {
    const gate = new EffectGate({ mode: "probe", now: probeGateFixedNow });

    assert.equal(gate.mode, "probe");
  });

  await t.test("E01 a probe gate with a connector is invalid_probe_gate", () => {
    assert.throws(() => new EffectGate({ mode: "probe", now: probeGateFixedNow, connector: probeGateTrapConnector() as any }), probeGateIsGateError("invalid_probe_gate"));
  });

  await t.test("E01 a probe gate with a ledger path is invalid_probe_gate", () => {
    const ledgerPath = join(probeGateNewFolder(), "ledger.jsonl");

    assert.throws(() => new EffectGate({ mode: "probe", now: probeGateFixedNow, ledgerPath }), probeGateIsGateError("invalid_probe_gate"));
  });

  await t.test("E01 a probe gate with both is invalid_probe_gate", () => {
    const ledgerPath = join(probeGateNewFolder(), "ledger.jsonl");

    assert.throws(
      () => new EffectGate({ mode: "probe", now: probeGateFixedNow, connector: probeGateTrapConnector() as any, ledgerPath }),
      probeGateIsGateError("invalid_probe_gate"),
    );
  });

  const refusedRequests: Array<{ name: string; request: any }> = [
    { name: "E02 a valid external_write", request: probeGateRequest() },
    { name: "E02 a read", request: probeGateRequest({ effects: "read", operation: "list_mentions" }) },
    { name: "E02 a blank run id", request: probeGateRequest({ run_id: "  " }) },
    { name: "a write with a payload that is not JSON", request: probeGateRequest({ payload: 10n }) },
  ];
  for (const refusedRequest of refusedRequests) {
    await t.test(`${refusedRequest.name} is probe_refuses_writes naming x`, async () => {
      const stateFolder = probeGateNewFolder();
      const connector = probeGateTrapConnector();
      const gate = new EffectGate({ mode: "probe", now: probeGateFixedNow });

      await assert.rejects(gate.perform(refusedRequest.request), probeGateRefusal("x"));

      assert.equal(connector.callCount, 0);
      assert.deepEqual(readdirSync(stateFolder), [], "a probe gate writes no ledger and no file at all");
    });
  }

  await t.test("the refusal comes before any validation: only the connector name is read", async () => {
    const gate = new EffectGate({ mode: "probe", now: probeGateFixedNow });
    const counting = probeGateCountingRequest(probeGateRequest());

    await assert.rejects(gate.perform(counting.proxy), probeGateRefusal("x"));

    const otherKeys = counting.readKeys.filter((key) => key !== "connector");
    assert.deepEqual(otherKeys, [], `expected only the connector to be read, got ${JSON.stringify(counting.readKeys)}`);
  });

  const notObjects: Array<{ name: string; request: unknown }> = [
    { name: "null", request: null },
    { name: "undefined", request: undefined },
    { name: "a number", request: 42 },
    { name: "a string", request: "create_post" },
  ];
  for (const notObject of notObjects) {
    await t.test(`finder E02 a request that is ${notObject.name} is refused naming "the connector"`, async () => {
      const gate = new EffectGate({ mode: "probe", now: probeGateFixedNow });

      await assert.rejects(gate.perform(notObject.request as any), probeGateRefusal("the connector"));
    });
  }

  const connectorNames: Array<{ name: string; connector: unknown; named: string }> = [
    { name: "a plain name", connector: "google-sheets", named: "google-sheets" },
    { name: "dots, dashes and underscores", connector: "x.v2_api-1", named: "x.v2_api-1" },
    { name: "64 characters", connector: "a".repeat(64), named: "a".repeat(64) },
    { name: "65 characters", connector: "a".repeat(65), named: "the connector" },
    { name: "a newline", connector: "x\nforged log line", named: "the connector" },
    { name: "unicode", connector: "café", named: "the connector" },
    { name: "a space", connector: "x y", named: "the connector" },
    { name: "an empty string", connector: "", named: "the connector" },
    { name: "a number", connector: 5, named: "the connector" },
    { name: "an object", connector: { toString: () => "x" }, named: "the connector" },
  ];
  for (const connectorName of connectorNames) {
    await t.test(`finder E03 connector ${connectorName.name} is named as ${JSON.stringify(connectorName.named).slice(0, 20)}`, async () => {
      const gate = new EffectGate({ mode: "probe", now: probeGateFixedNow });

      await assert.rejects(gate.perform(probeGateRequest({ connector: connectorName.connector })), probeGateRefusal(connectorName.named));
    });
  }
});

// T02 · R03 · E03
test("live and simulate gates behave as before and near-miss modes stay unknown", async (t) => {
  for (const nearMissMode of ["Probe", "PROBE", " probe", "probe ", "deploy", ""]) {
    await t.test(`mode ${JSON.stringify(nearMissMode)} is unknown_mode`, () => {
      assert.throws(() => new EffectGate({ mode: nearMissMode, now: probeGateFixedNow }), probeGateIsGateError("unknown_mode"));
    });
  }

  await t.test("a simulate perform still captures the write in the ledger", async () => {
    const ledgerPath = simulationLedgerPath(probeGateNewFolder(), probeGateRunId);
    const gate = new EffectGate({ mode: "simulate", now: probeGateFixedNow, ledgerPath });

    const result = await gate.perform(probeGateRequest());

    assert.equal(result.mode, "simulate");
    assert.equal(result.status, "captured");
    assert.deepEqual(result.result, { simulated: true });
    assert.equal(readLedger(ledgerPath).length, 1);
  });

  await t.test("a live perform still calls the connector once", async () => {
    const stateFolder = probeGateNewFolder();
    const connector = createFixtureConnectorClient({ schema_version: 1, connector: "x", calls: [{ operation: "create_post", result: { post_id: "p-1" } }] });
    const gate = new EffectGate({ mode: "live", now: probeGateFixedNow, connector });

    const result = await gate.perform(probeGateRequest());

    assert.equal(result.mode, "live");
    assert.equal(result.status, "performed");
    assert.deepEqual(result.result, { post_id: "p-1" });
    assert.equal(connector.calls.length, 1);
    assert.equal(existsSync(simulationLedgerPath(stateFolder, probeGateRunId)), false);
  });

  await t.test("live still needs a connector and simulate still needs a ledger", () => {
    assert.throws(() => new EffectGate({ mode: "live", now: probeGateFixedNow }), probeGateIsGateError("missing_connector"));
    assert.throws(() => new EffectGate({ mode: "simulate", now: probeGateFixedNow }), probeGateIsGateError("missing_ledger"));
  });

  await t.test("a live gate still refuses a read with not_a_write", async () => {
    const connector = probeGateTrapConnector();
    const gate = new EffectGate({ mode: "live", now: probeGateFixedNow, connector: connector as any });

    await assert.rejects(gate.perform(probeGateRequest({ effects: "read" })), probeGateIsGateError("not_a_write"));

    assert.equal(connector.callCount, 0);
  });
});
