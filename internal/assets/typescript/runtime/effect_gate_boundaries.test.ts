import { after, test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, normalize } from "node:path";
import { fileURLToPath } from "node:url";

// boundaryRuntimeFolder is the folder this test file and the six S27 modules live in.
const boundaryRuntimeFolder = dirname(fileURLToPath(import.meta.url));
const boundaryEffectModules = ["ledger.ts", "idempotency_store.ts", "effect_gate.ts", "tracing.ts", "connector_client.ts", "approvals.ts"];
const boundaryCoreModules = ["clock.ts", "cron.ts", "retry.ts", "errors.ts", "llm_client.ts"];
const boundaryAllowedBuiltins = ["node:fs", "node:path", "node:crypto", "node:util", "node:os"];
const boundaryRunId = "run-20261201T180000-0a1b2c";
const boundaryMinimumNodeMajor = 22;
const boundaryMinimumNodeMinor = 18;

// boundaryScratchFolder receives any file a refused call might wrongly write; it is removed after the file runs.
const boundaryScratchFolder = mkdtempSync(join(tmpdir(), "forge-runtime-"));
after(() => {
  rmSync(boundaryScratchFolder, { recursive: true, force: true });
});

// boundaryReadModule returns the source text of one S27 module.
function boundaryReadModule(moduleName: string): string {
  return readFileSync(join(boundaryRuntimeFolder, moduleName), "utf8");
}

// boundaryStaticSpecifiers lists every specifier a module imports or re-exports with a static `from "…"` or `import "…"`.
function boundaryStaticSpecifiers(source: string): string[] {
  const specifiers: string[] = [];
  const fromPattern = /^\s*(?:import|export)\b[^;]*?\bfrom\s*["']([^"']+)["']/gm;
  const bareImportPattern = /^\s*import\s*["']([^"']+)["']/gm;
  for (const match of source.matchAll(fromPattern)) {
    specifiers.push(match[1]);
  }
  for (const match of source.matchAll(bareImportPattern)) {
    specifiers.push(match[1]);
  }
  return specifiers;
}

// boundaryNodeIsNewEnough reports whether this Node can strip types (22.18 or later).
function boundaryNodeIsNewEnough(): boolean {
  const [major, minor] = process.versions.node.split(".").map(Number);
  return major > boundaryMinimumNodeMajor || (major === boundaryMinimumNodeMajor && minor >= boundaryMinimumNodeMinor);
}

// T48 · R37
test("effect modules never import the core runtime modules or npm packages statically", async (t) => {
  for (const moduleName of boundaryEffectModules) {
    await t.test(moduleName, () => {
      const source = boundaryReadModule(moduleName);

      for (const coreModule of boundaryCoreModules) {
        assert.equal(source.includes(`./${coreModule}`), false, `${moduleName} must not import ./${coreModule}, statically or dynamically`);
      }
      for (const specifier of boundaryStaticSpecifiers(source)) {
        const isRelative = specifier.startsWith("./");
        const isBuiltin = specifier.startsWith("node:");
        assert.ok(isRelative || isBuiltin, `${moduleName} statically imports the package ${specifier}`);
      }
    });
  }
});

// T49 · R38
test("every effect module loads under type stripping", async (t) => {
  if (!boundaryNodeIsNewEnough()) {
    t.skip(`node ${process.versions.node} is older than 22.18`);
    return;
  }
  for (const moduleName of boundaryEffectModules) {
    await t.test(moduleName, async () => {
      const source = boundaryReadModule(moduleName);

      const loadedModule = await import(new URL(`./${moduleName}`, import.meta.url).href);

      assert.ok(Object.keys(loadedModule).length > 0, `${moduleName} exports nothing`);
      for (const specifier of boundaryStaticSpecifiers(source)) {
        if (specifier.startsWith("./")) {
          assert.ok(specifier.endsWith(".ts"), `${moduleName} imports ${specifier} without a .ts extension`);
          continue;
        }
        assert.ok(boundaryAllowedBuiltins.includes(specifier), `${moduleName} imports ${specifier}, which is not an allowed node: built-in`);
      }
    });
  }
});

// T58 · R19, R23, R24, R36, D10 · finder EC07: every path helper joins the state directory as given
test("every path helper joins the state directory as given and checks the run id", async (t) => {
  const ledgerModule = await import("./ledger.ts");
  const storeModule = await import("./idempotency_store.ts");
  const tracingModule = await import("./tracing.ts");
  const approvalsModule = await import("./approvals.ts");
  const stateDirectories = [".forge", "/tmp/my state/ünïcode .forge", "project/../.forge"];

  for (const stateDirectory of stateDirectories) {
    await t.test(JSON.stringify(stateDirectory), () => {
      const pathCases = [
        { actual: ledgerModule.simulationLedgerPath(stateDirectory, boundaryRunId), expected: join(stateDirectory, "sim", boundaryRunId, "ledger.jsonl") },
        { actual: storeModule.idempotencyStorePath(stateDirectory), expected: join(stateDirectory, "idempotency.jsonl") },
        { actual: storeModule.simulationIdempotencyStorePath(stateDirectory, boundaryRunId), expected: join(stateDirectory, "sim", boundaryRunId, "idempotency.jsonl") },
        { actual: tracingModule.runTracePath(stateDirectory, boundaryRunId), expected: join(stateDirectory, "runs", boundaryRunId, "trace.jsonl") },
        { actual: tracingModule.runRecordPath(stateDirectory, boundaryRunId), expected: join(stateDirectory, "runs", boundaryRunId, "run.json") },
        { actual: approvalsModule.approvalFilePath(stateDirectory, boundaryRunId), expected: join(stateDirectory, "approvals", `${boundaryRunId}.json`) },
      ];
      for (const pathCase of pathCases) {
        assert.equal(normalize(pathCase.actual), pathCase.expected);
      }
    });
  }

  await t.test("a bad run id is refused by every helper that takes one", () => {
    const helpers = [
      () => ledgerModule.simulationLedgerPath(".forge", "../x"),
      () => storeModule.simulationIdempotencyStorePath(".forge", "../x"),
      () => tracingModule.runTracePath(".forge", "../x"),
      () => tracingModule.runRecordPath(".forge", "../x"),
      () => approvalsModule.approvalFilePath(".forge", "../x"),
    ];
    for (const helper of helpers) {
      assert.throws(helper, (error: unknown) => {
        assert.ok(error instanceof ledgerModule.RuntimeFileError);
        assert.equal(error.reason, "invalid_run_id");
        return true;
      });
    }
  });
});

// T84 · §4 closing note · finder EC42: every error class has a fixed code and messages carry no payload
test("every runtime error class has a fixed code and messages do not leak payloads", async (t) => {
  const ledgerModule = await import("./ledger.ts");
  const storeModule = await import("./idempotency_store.ts");
  const gateModule = await import("./effect_gate.ts");
  const tracingModule = await import("./tracing.ts");
  const connectorModule = await import("./connector_client.ts");
  const approvalsModule = await import("./approvals.ts");

  await t.test("fixed codes", () => {
    const fileCause = new Error("EACCES");
    const errorCases = [
      { error: new ledgerModule.RuntimeFileError({ path: "trace.jsonl", reason: "corrupt_line", line: 7, cause: fileCause }), code: "runtime_file_error" },
      { error: new storeModule.IdempotencyError({ key: "k1", reason: "unresolved", earlierRunId: boundaryRunId, earlierNodeId: "publish" }), code: "idempotency_error" },
      { error: new gateModule.EffectGateError("not_a_write", "the gate only takes writes"), code: "effect_gate_refused" },
      { error: new tracingModule.TraceError("cost_usd", "negative"), code: "trace_error" },
      { error: new connectorModule.ConnectorCallError({ connector: "x", operation: "create_post", kind: "status", status: 429, retryAfterSeconds: 2 }), code: "connector_call_failed" },
      { error: new connectorModule.ConnectorConfigurationError("not_live", "not live"), code: "connector_not_configured" },
      { error: new connectorModule.ConnectorFixtureError({ connector: "x", operation: "create_post", reason: "exhausted" }), code: "connector_fixture_error" },
      { error: new approvalsModule.ApprovalError("approve", "not_found", "no entry"), code: "approval_error" },
    ];
    for (const errorCase of errorCases) {
      assert.ok(errorCase.error instanceof Error);
      assert.equal((errorCase.error as unknown as { code: string }).code, errorCase.code);
    }

    const fileError = errorCases[0].error as InstanceType<typeof ledgerModule.RuntimeFileError>;
    assert.equal(fileError.cause, fileCause);
    assert.ok(fileError.message.includes("trace.jsonl"));
    assert.ok(fileError.message.includes("line 7"));
  });

  await t.test("messages", () => {
    const callError = new connectorModule.ConnectorCallError({ connector: "x", operation: "create_post", kind: "status", status: 429 });
    const unresolvedError = new storeModule.IdempotencyError({ key: "k1", reason: "unresolved", earlierRunId: boundaryRunId, earlierNodeId: "publish" });

    assert.equal(callError.message, "x.create_post failed: status 429");
    assert.ok(unresolvedError.message.includes('"k1"'));
    assert.ok(unresolvedError.message.includes("publish"));
    assert.ok(unresolvedError.message.includes(boundaryRunId));
  });

  await t.test("refusals do not repeat the payload", async () => {
    const secretPayloadText = "top-secret-payload-text";
    const gate = new gateModule.EffectGate({ mode: "simulate", now: () => new Date("2026-12-01T18:00:00.000Z"), ledgerPath: join(boundaryScratchFolder, "never-written", "ledger.jsonl") });
    const request = {
      run_id: boundaryRunId, node_id: "Publish", connector: "x", operation: "create_post", effects: "external_write",
      payload: { text: secretPayloadText }, idempotency_key: "k1",
    };

    await assert.rejects(gate.perform(request), (error: unknown) => {
      assert.ok(error instanceof gateModule.EffectGateError);
      assert.equal(error.message.includes(secretPayloadText), false);
      return true;
    });
    assert.throws(
      () => approvalsModule.requestApproval(join(boundaryScratchFolder, "never-written", "approvals.json"), {
        run_id: boundaryRunId, node_id: "approve", channel: "cli", summary: " ", payload: { text: secretPayloadText }, timeoutMilliseconds: 1000,
      }, () => new Date("2026-12-01T18:00:00.000Z")),
      (error: unknown) => {
        assert.ok(error instanceof approvalsModule.ApprovalError);
        assert.equal(error.message.includes(secretPayloadText), false);
        return true;
      },
    );
  });
});
