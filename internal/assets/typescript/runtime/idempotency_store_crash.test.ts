import { after, test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { readLedger, simulationLedgerPath } from "./ledger.ts";
import { IdempotencyError, IdempotencyStore, simulationIdempotencyStorePath } from "./idempotency_store.ts";
import { EffectGate } from "./effect_gate.ts";

const crashRunId = "run-20261201T180000-0a1b2c";
const crashFixedTime = "2026-12-01T18:00:00.000Z";
// crashKilledExitCode is the exit code the child uses to stand in for a kill (128 + SIGKILL).
const crashKilledExitCode = 137;
const crashChildTimeoutMilliseconds = 20000;

const crashTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-runtime-"));
after(() => {
  rmSync(crashTemporaryRoot, { recursive: true, force: true });
});

// crashFixedNow is the clock shared by the parent and the child.
function crashFixedNow(): Date {
  return new Date(crashFixedTime);
}

// crashEffectRequest is the write the publish node sends through the simulate gate.
function crashEffectRequest() {
  return {
    run_id: crashRunId,
    node_id: "publish",
    connector: "x",
    operation: "create_post",
    effects: "external_write",
    payload: { text: "Shipping notes for week 49" },
    idempotency_key: "5f0c-e2",
  };
}

// crashChildScript is a workflow node that performs the effect through the gate and is killed before commit.
function crashChildScript(stateFolder: string): string {
  const storeModule = new URL("./idempotency_store.ts", import.meta.url).href;
  const gateModule = new URL("./effect_gate.ts", import.meta.url).href;
  const ledgerModule = new URL("./ledger.ts", import.meta.url).href;
  return `
import { IdempotencyStore, simulationIdempotencyStorePath } from ${JSON.stringify(storeModule)};
import { EffectGate } from ${JSON.stringify(gateModule)};
import { simulationLedgerPath } from ${JSON.stringify(ledgerModule)};

const stateFolder = ${JSON.stringify(stateFolder)};
const runId = ${JSON.stringify(crashRunId)};
const now = () => new Date(${JSON.stringify(crashFixedTime)});
const store = new IdempotencyStore(simulationIdempotencyStorePath(stateFolder, runId), now);
const gate = new EffectGate({ mode: "simulate", now, ledgerPath: simulationLedgerPath(stateFolder, runId) });
const request = ${JSON.stringify(crashEffectRequest())};

await store.performOnce({ key: request.idempotency_key, replay: "unsafe", run_id: runId, node_id: "publish" }, async () => {
  const result = await gate.perform(request);
  process.exit(${crashKilledExitCode});
  return result;
});
process.exit(0);
`;
}

// T19 · R11, R15 · E40
test("a process killed after the effect leaves one ledger entry and replays only when safe", async () => {
  const stateFolder = join(crashTemporaryRoot, "state");
  const scriptPath = join(crashTemporaryRoot, "killed_node.mjs");
  writeFileSync(scriptPath, crashChildScript(stateFolder));
  const ledgerPath = simulationLedgerPath(stateFolder, crashRunId);
  const storePath = simulationIdempotencyStorePath(stateFolder, crashRunId);

  const child = spawnSync(process.execPath, [scriptPath], { encoding: "utf8", timeout: crashChildTimeoutMilliseconds });

  assert.equal(child.status, crashKilledExitCode, `child stderr: ${child.stderr}`);
  assert.equal(readLedger(ledgerPath).length, 1, "the effect ran exactly once before the kill");
  const restartedStore = new IdempotencyStore(storePath, crashFixedNow);
  assert.equal(restartedStore.lookup("5f0c-e2").state, "begun");

  const gate = new EffectGate({ mode: "simulate", now: crashFixedNow, ledgerPath });
  const performThroughGate = () => gate.perform(crashEffectRequest());

  await assert.rejects(
    restartedStore.performOnce({ key: "5f0c-e2", replay: "unsafe", run_id: crashRunId, node_id: "publish" }, performThroughGate),
    (error: unknown) => {
      assert.ok(error instanceof IdempotencyError);
      assert.equal(error.reason, "unresolved");
      return true;
    },
  );
  assert.equal(readLedger(ledgerPath).length, 1, "an unsafe node never posts twice");

  const replay = await restartedStore.performOnce({ key: "5f0c-e2", replay: "safe", run_id: crashRunId, node_id: "publish" }, performThroughGate);

  assert.equal(replay.status, "replayed");
  assert.equal(readLedger(ledgerPath).length, 2, "a safe node runs the effect once more");
  assert.equal(new IdempotencyStore(storePath, crashFixedNow).lookup("5f0c-e2").state, "committed");
});
