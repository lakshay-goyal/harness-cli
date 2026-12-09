import { after, test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { readLedger, RuntimeFileError, simulationLedgerPath } from "./ledger.ts";
import { IdempotencyError, IdempotencyStore, idempotencyStorePath, simulationIdempotencyStorePath } from "./idempotency_store.ts";
import { ConnectorCallError, createFixtureConnectorClient } from "./connector_client.ts";
import { EffectGate, EffectGateError } from "./effect_gate.ts";

const gateRunId = "run-20261201T180000-0a1b2c";
const gateSecondRunId = "run-20261201T190000-0a1b2d";
const gateFixedTime = "2026-12-01T18:00:00.000Z";

// gateFixedNow is the clock every gate in this file uses unless a test needs another.
function gateFixedNow(): Date {
  return new Date(gateFixedTime);
}

const gateTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-runtime-"));
after(() => {
  rmSync(gateTemporaryRoot, { recursive: true, force: true });
});

let gateFolderCounter = 0;

// gateNewStateFolder returns a fresh empty .forge-like folder for one test.
function gateNewStateFolder(): string {
  gateFolderCounter += 1;
  const folder = join(gateTemporaryRoot, `case-${gateFolderCounter}`);
  mkdirSync(folder, { recursive: true });
  return folder;
}

// gateRequest is the publish node's write, with any fields replaced.
function gateRequest(overrides: Record<string, unknown> = {}): any {
  return {
    run_id: gateRunId,
    node_id: "publish",
    connector: "x",
    operation: "create_post",
    effects: "external_write",
    payload: { text: "Shipping notes for week 49" },
    idempotency_key: "5f0c-e2",
    ...overrides,
  };
}

// GateTrapConnector is a connector that fails the test's expectations if it is ever called.
type GateTrapConnector = { name: string; callCount: number; call: (...parts: unknown[]) => Promise<unknown>; close: () => Promise<void> };

// gateTrapConnector returns a connector named x whose call counts and throws.
function gateTrapConnector(): GateTrapConnector {
  const connector: GateTrapConnector = {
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

// gateLiveConnector returns a fixture client for connector x that answers one create_post.
function gateLiveConnector() {
  return createFixtureConnectorClient({ schema_version: 1, connector: "x", calls: [{ operation: "create_post", result: { post_id: "p-1" } }] });
}

// gateIsGateError returns an assert matcher for an EffectGateError with the given reason.
function gateIsGateError(reason: string): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof EffectGateError, `expected EffectGateError, got ${String(error)}`);
    assert.equal(error.reason, reason);
    return true;
  };
}

// T28 · R14 · E17, E19 (plus non-string modes, finder EC27)
test("the effect gate refuses unknown modes and missing parts", async (t) => {
  const unknownModes = ["Live", "", "deploy", undefined, null, 42];
  for (const unknownMode of unknownModes) {
    await t.test(`mode ${JSON.stringify(unknownMode)} is unknown_mode`, () => {
      const options = { mode: unknownMode as string, now: gateFixedNow, connector: gateTrapConnector(), ledgerPath: join(gateNewStateFolder(), "ledger.jsonl") };

      assert.throws(() => new EffectGate(options as any), gateIsGateError("unknown_mode"));
    });
  }

  await t.test("live without a connector is missing_connector", () => {
    assert.throws(() => new EffectGate({ mode: "live", now: gateFixedNow }), gateIsGateError("missing_connector"));
  });

  await t.test("simulate without a ledger path is missing_ledger", () => {
    assert.throws(() => new EffectGate({ mode: "simulate", now: gateFixedNow, connector: gateTrapConnector() as any }), gateIsGateError("missing_ledger"));
  });

  await t.test("valid gates report their mode", () => {
    assert.equal(new EffectGate({ mode: "live", now: gateFixedNow, connector: gateLiveConnector() }).mode, "live");
    assert.equal(new EffectGate({ mode: "simulate", now: gateFixedNow, ledgerPath: join(gateNewStateFolder(), "ledger.jsonl") }).mode, "simulate");
  });
});

// T29 · R15 · E18
test("simulate mode captures the write in the ledger and never calls the connector", async (t) => {
  await t.test("without simulateResult", async () => {
    const ledgerPath = simulationLedgerPath(gateNewStateFolder(), gateRunId);
    const connector = gateTrapConnector();
    const gate = new EffectGate({ mode: "simulate", now: gateFixedNow, connector: connector as any, ledgerPath });

    const result = await gate.perform(gateRequest());

    const expectedEntry = { schema_version: 1, at: gateFixedTime, ...gateRequest() };
    assert.equal(result.mode, "simulate");
    assert.equal(result.status, "captured");
    assert.deepEqual(result.result, { simulated: true });
    assert.deepEqual(result.ledger_entry, expectedEntry);
    assert.deepEqual(readLedger(ledgerPath), [expectedEntry]);
    assert.equal(connector.callCount, 0);
  });

  await t.test("with simulateResult", async () => {
    const ledgerPath = simulationLedgerPath(gateNewStateFolder(), gateRunId);
    const seenRequests: unknown[] = [];
    const gate = new EffectGate({
      mode: "simulate",
      now: gateFixedNow,
      ledgerPath,
      simulateResult: (request) => {
        seenRequests.push(request);
        return { post_id: "sim-1" };
      },
    });

    const result = await gate.perform(gateRequest());

    assert.deepEqual(result.result, { post_id: "sim-1" });
    assert.deepEqual(seenRequests, [gateRequest()]);
    assert.equal(readLedger(ledgerPath).length, 1);
  });
});

// T30 · R16
test("live mode calls the connector once with the idempotency key", async () => {
  const stateFolder = gateNewStateFolder();
  const ledgerPath = simulationLedgerPath(stateFolder, gateRunId);
  const connector = gateLiveConnector();
  const gate = new EffectGate({ mode: "live", now: gateFixedNow, connector, ledgerPath });

  const result = await gate.perform(gateRequest());

  assert.equal(result.mode, "live");
  assert.equal(result.status, "performed");
  assert.deepEqual(result.result, { post_id: "p-1" });
  assert.equal(result.ledger_entry, undefined);
  assert.deepEqual(connector.calls, [{ operation: "create_post", input: { text: "Shipping notes for week 49" }, idempotencyKey: "5f0c-e2" }]);
  assert.equal(existsSync(ledgerPath), false, "a live gate never writes the ledger");
});

// T31 · R16 · E22
test("live mode rethrows connector errors unchanged", async () => {
  const stateFolder = gateNewStateFolder();
  const ledgerPath = simulationLedgerPath(stateFolder, gateRunId);
  const connectorFailure = new ConnectorCallError({ connector: "x", operation: "create_post", kind: "status", status: 500 });
  const connector = {
    name: "x",
    call: async () => {
      throw connectorFailure;
    },
    close: async () => {},
  };
  const gate = new EffectGate({ mode: "live", now: gateFixedNow, connector, ledgerPath });

  await assert.rejects(gate.perform(gateRequest()), (error: unknown) => {
    assert.equal(error, connectorFailure);
    return true;
  });

  assert.equal(existsSync(ledgerPath), false);
});

// T32 · R17 · E20, E21, blank key, BigInt payload (plus invalid ids, blank connector and operation)
test("the gate refuses reads and invalid requests", async (t) => {
  for (const effects of ["read", "none", "WRITE"]) {
    await t.test(`effects ${JSON.stringify(effects)} is not_a_write`, async () => {
      const ledgerPath = simulationLedgerPath(gateNewStateFolder(), gateRunId);
      const connector = gateTrapConnector();
      const gate = new EffectGate({ mode: "simulate", now: gateFixedNow, connector: connector as any, ledgerPath });

      await assert.rejects(gate.perform(gateRequest({ effects })), gateIsGateError("not_a_write"));

      assert.equal(existsSync(ledgerPath), false);
      assert.equal(connector.callCount, 0);
    });
  }

  await t.test("effects write is accepted like external_write", async () => {
    const ledgerPath = simulationLedgerPath(gateNewStateFolder(), gateRunId);
    const gate = new EffectGate({ mode: "simulate", now: gateFixedNow, ledgerPath });

    const result = await gate.perform(gateRequest({ effects: "write" }));

    assert.equal(result.status, "captured");
  });

  await t.test("a live request for another connector is connector_mismatch", async () => {
    const connector = gateTrapConnector();
    const gate = new EffectGate({ mode: "live", now: gateFixedNow, connector: connector as any });

    await assert.rejects(gate.perform(gateRequest({ connector: "slack" })), gateIsGateError("connector_mismatch"));

    assert.equal(connector.callCount, 0);
  });

  const invalidRequests = [
    { name: "an empty idempotency key", overrides: { idempotency_key: "" } },
    { name: "a blank idempotency key", overrides: { idempotency_key: "   " } },
    { name: "a BigInt payload", overrides: { payload: { n: 1n } } },
    { name: "a traversal run id", overrides: { run_id: "../../etc" } },
    { name: "an upper-case node id", overrides: { node_id: "Publish" } },
    { name: "a blank connector", overrides: { connector: " " } },
    { name: "a blank operation", overrides: { operation: "" } },
  ];
  for (const invalidRequest of invalidRequests) {
    await t.test(`${invalidRequest.name} is invalid_request`, async () => {
      const ledgerPath = simulationLedgerPath(gateNewStateFolder(), gateRunId);
      const connector = gateTrapConnector();
      const gate = new EffectGate({ mode: "simulate", now: gateFixedNow, connector: connector as any, ledgerPath });

      await assert.rejects(gate.perform(gateRequest(invalidRequest.overrides)), gateIsGateError("invalid_request"));

      assert.equal(existsSync(ledgerPath), false);
      assert.equal(connector.callCount, 0);
    });
  }
});

// T33 · R15, R12 · PRD §10.3: a fault injected after the effect leaves exactly one ledger entry
test("a simulated double run with a fault after the effect leaves one ledger entry", async (t) => {
  await t.test("fault after capture and before commit", async () => {
    const stateFolder = gateNewStateFolder();
    const ledgerPath = simulationLedgerPath(stateFolder, gateRunId);
    const storePath = simulationIdempotencyStorePath(stateFolder, gateRunId);
    const gate = new EffectGate({ mode: "simulate", now: gateFixedNow, ledgerPath });
    const injectedFault = new Error("fault injected after the effect");
    const request = { key: "5f0c-e2", replay: "unsafe" as const, run_id: gateRunId, node_id: "publish" };

    await assert.rejects(
      new IdempotencyStore(storePath, gateFixedNow).performOnce(request, async () => {
        await gate.perform(gateRequest());
        throw injectedFault;
      }),
      (error: unknown) => error === injectedFault,
    );
    await assert.rejects(new IdempotencyStore(storePath, gateFixedNow).performOnce(request, () => gate.perform(gateRequest())), (error: unknown) => {
      assert.ok(error instanceof IdempotencyError);
      assert.equal(error.reason, "unresolved");
      return true;
    });

    assert.equal(readLedger(ledgerPath).length, 1);
  });

  await t.test("fault after commit", async () => {
    const stateFolder = gateNewStateFolder();
    const ledgerPath = simulationLedgerPath(stateFolder, gateRunId);
    const storePath = simulationIdempotencyStorePath(stateFolder, gateRunId);
    const gate = new EffectGate({ mode: "simulate", now: gateFixedNow, ledgerPath });
    const request = { key: "5f0c-e2", replay: "unsafe" as const, run_id: gateRunId, node_id: "publish" };

    const firstRun = await new IdempotencyStore(storePath, gateFixedNow).performOnce(request, () => gate.perform(gateRequest()));
    const secondRun = await new IdempotencyStore(storePath, gateFixedNow).performOnce(request, () => gate.perform(gateRequest()));

    assert.equal(firstRun.status, "performed");
    assert.equal(secondRun.status, "skipped");
    assert.equal(readLedger(ledgerPath).length, 1);
  });
});

// T34 · R15 · D10
test("a simulation and a live run keep separate idempotency logs", async () => {
  const stateFolder = gateNewStateFolder();
  const simulationStorePath = simulationIdempotencyStorePath(stateFolder, gateRunId);
  const liveStorePath = idempotencyStorePath(stateFolder);
  const request = { key: "5f0c-e2", replay: "unsafe" as const, run_id: gateRunId, node_id: "publish" };
  const simulateGate = new EffectGate({ mode: "simulate", now: gateFixedNow, ledgerPath: simulationLedgerPath(stateFolder, gateRunId) });
  const liveConnector = gateLiveConnector();
  const liveGate = new EffectGate({ mode: "live", now: gateFixedNow, connector: liveConnector });

  await new IdempotencyStore(simulationStorePath, gateFixedNow).performOnce(request, () => simulateGate.perform(gateRequest()));
  const liveStore = new IdempotencyStore(liveStorePath, gateFixedNow);
  const liveStateBefore = liveStore.lookup("5f0c-e2").state;
  const liveRun = await liveStore.performOnce(request, () => liveGate.perform(gateRequest()));

  assert.notEqual(simulationStorePath, liveStorePath);
  assert.equal(simulationStorePath, join(stateFolder, "sim", gateRunId, "idempotency.jsonl"));
  assert.equal(liveStorePath, join(stateFolder, "idempotency.jsonl"));
  assert.equal(liveStateBefore, "absent", "a simulated commit never marks a live key as done");
  assert.equal(liveRun.status, "performed");
  assert.equal(liveConnector.calls.length, 1);
});

// T64 · R05 · finder EC12: an invalid now in the gate
test("an invalid now stops the simulate gate before the ledger is written", async () => {
  const ledgerPath = simulationLedgerPath(gateNewStateFolder(), gateRunId);
  const gate = new EffectGate({ mode: "simulate", now: () => new Date("x"), ledgerPath });

  await assert.rejects(gate.perform(gateRequest()), RangeError);

  assert.equal(existsSync(ledgerPath), false);
});

// T74 · R17 · finder EC28: an undefined payload and a unicode payload
test("an undefined payload is refused and a unicode payload round-trips into the ledger", async (t) => {
  await t.test("undefined payload", async () => {
    const ledgerPath = simulationLedgerPath(gateNewStateFolder(), gateRunId);
    const gate = new EffectGate({ mode: "simulate", now: gateFixedNow, ledgerPath });

    await assert.rejects(gate.perform(gateRequest({ payload: undefined })), gateIsGateError("invalid_request"));

    assert.equal(existsSync(ledgerPath), false);
  });

  await t.test("unicode payload", async () => {
    const ledgerPath = simulationLedgerPath(gateNewStateFolder(), gateSecondRunId);
    const gate = new EffectGate({ mode: "simulate", now: gateFixedNow, ledgerPath });
    const payload = { text: "Grüße 🚀 — 東京   line" };

    await gate.perform(gateRequest({ run_id: gateSecondRunId, payload }));

    assert.deepEqual(readLedger(ledgerPath)[0].payload, payload);
  });
});

// T75 · R15 · finder EC29: the ledger append fails in simulate mode
test("a ledger write failure in simulate mode throws and captures nothing", async () => {
  const stateFolder = gateNewStateFolder();
  writeFileSync(join(stateFolder, "blocker"), "I am a file");
  const ledgerPath = join(stateFolder, "blocker", "ledger.jsonl");
  const connector = gateTrapConnector();
  const gate = new EffectGate({ mode: "simulate", now: gateFixedNow, connector: connector as any, ledgerPath });

  await assert.rejects(gate.perform(gateRequest()), (error: unknown) => {
    assert.ok(error instanceof RuntimeFileError, `expected RuntimeFileError, got ${String(error)}`);
    assert.equal(error.reason, "write_failed");
    return true;
  });

  assert.equal(connector.callCount, 0);
});

// T76 · R15, §4.3 · finder EC30: simulateResult throws
test("a throwing simulateResult rethrows its error and writes no ledger line", async () => {
  const ledgerPath = simulationLedgerPath(gateNewStateFolder(), gateRunId);
  const simulateFailure = new Error("simulateResult failed");
  const gate = new EffectGate({
    mode: "simulate",
    now: gateFixedNow,
    ledgerPath,
    simulateResult: () => {
      throw simulateFailure;
    },
  });

  await assert.rejects(gate.perform(gateRequest()), (error: unknown) => error === simulateFailure);

  assert.equal(existsSync(ledgerPath), false);
});
