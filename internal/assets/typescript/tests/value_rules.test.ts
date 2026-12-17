import assert from "node:assert/strict";
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath, pathToFileURL } from "node:url";

// The kit imports the generated project's runtime modules at module load. This test copies the real kit and
// its shared value_rules.json into a temporary project with tiny runtime stubs, so the format behavior itself
// runs in node --test without a compiled project.

let kit: {
  sampleText(schema: Record<string, unknown>): string;
  randomText(schema: Record<string, unknown>, random: () => number): string;
  sampleFromSchema(schema: Record<string, unknown>): unknown;
  randomFromSchema(schema: Record<string, unknown>, random: () => number): unknown;
  validateAgainstSchema(value: unknown, schema: Record<string, unknown>): string[];
};
let temporaryDirectory = "";

function writeStub(projectDirectory: string, relativePath: string, content: string): void {
  const path = join(projectDirectory, relativePath);
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, content, "utf8");
}

before(async () => {
  temporaryDirectory = mkdtempSync(join(tmpdir(), "forge-value-rules-test-"));
  const here = dirname(fileURLToPath(import.meta.url));
  const assetSupportDirectory = join(here, "nodes", "support", "tests", "nodes", "support");
  const supportDirectory = join(temporaryDirectory, "tests", "nodes", "support");
  mkdirSync(supportDirectory, { recursive: true });
  copyFileSync(join(assetSupportDirectory, "node_test_kit.ts"), join(supportDirectory, "node_test_kit.ts"));
  copyFileSync(join(assetSupportDirectory, "value_rules.json"), join(supportDirectory, "value_rules.json"));
  writeStub(temporaryDirectory, "src/runtime/clock.ts", "export class VirtualClock { constructor(_start: Date) {} now(): Date { return new Date(); } }\n");
  writeStub(temporaryDirectory, "src/runtime/effect_gate.ts", "export class EffectGate { constructor(_options: unknown) {} }\n");
  writeStub(temporaryDirectory, "src/runtime/idempotency_store.ts", "export class IdempotencyStore { constructor(..._arguments: unknown[]) {} }\nexport function idempotencyStorePath(..._arguments: unknown[]): string { return \"\"; }\n");
  writeStub(temporaryDirectory, "src/runtime/ledger.ts", "export function isJsonObject(value: unknown): value is Record<string, unknown> { return typeof value === \"object\" && value !== null && !Array.isArray(value); }\nexport function simulationLedgerPath(..._arguments: unknown[]): string { return \"\"; }\n");
  writeStub(temporaryDirectory, "src/forge/node_context.ts", "export function createNodeContext(..._arguments: unknown[]): unknown { return {}; }\n");
  writeStub(temporaryDirectory, "src/forge/input_bindings.ts", "export function resolveInputs(..._arguments: unknown[]): Record<string, unknown> { return {}; }\n");
  writeStub(temporaryDirectory, "src/forge/workflow_errors.ts", "export class WorkflowError extends Error {}\n");
  kit = (await import(pathToFileURL(join(supportDirectory, "node_test_kit.ts")).href)) as typeof kit;
});

after(() => {
  if (temporaryDirectory !== "") {
    rmSync(temporaryDirectory, { recursive: true, force: true });
  }
});

const formats = ["date", "date-time", "uri", "email"];
const badValues = ["yesterday", "2026-13-45", "not a url", "not-an-email", "xk2q", "2026-01-15\n", "2026-01-15T09:30:00Z\n", "https://example.com/a\n", "person@example.com\n"];

function seededRandom(seed: number): () => number {
  let state = seed + 1;
  return () => {
    state = (state * 1103515245 + 12345) % 2147483648;
    return state / 2147483648;
  };
}

test("sampleText and sampleFromSchema respect date, date-time, uri and email", () => {
  for (const format of formats) {
    const schema = { type: "string", format };
    const sample = kit.sampleText(schema);
    assert.deepEqual(kit.validateAgainstSchema(sample, schema), [], `${format}: sample ${sample}`);
    assert.equal(kit.sampleFromSchema(schema), sample);
  }
});

test("randomText and randomFromSchema give valid values for every format and seed", () => {
  for (const format of formats) {
    const schema = { type: "string", format };
    for (let seed = 0; seed < 20; seed += 1) {
      const value = kit.randomText(schema, seededRandom(seed));
      assert.deepEqual(kit.validateAgainstSchema(value, schema), [], `${format} seed ${seed}: ${value}`);
      const fromSchema = kit.randomFromSchema(schema, seededRandom(seed));
      assert.deepEqual(kit.validateAgainstSchema(fromSchema, schema), [], `${format} schema seed ${seed}: ${fromSchema}`);
    }
  }
});

test("validateAgainstSchema rejects wrong formats and ignores unknown ones", () => {
  for (const format of formats) {
    const schema = { type: "string", format };
    for (const bad of badValues) {
      assert.notDeepEqual(kit.validateAgainstSchema(bad, schema), [], `${format} accepted ${bad}`);
    }
  }
  assert.deepEqual(kit.validateAgainstSchema("anything", { type: "string", format: "hostname" }), []);
});
