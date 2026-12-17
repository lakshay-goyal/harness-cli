// blocks.test.ts runs every internal/assets/blocks/<block>/cases.json against the shared Node block runtime.
import { describe, test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

import { BlockError, runBlock } from "./blocks.ts";

const blocksRoot = fileURLToPath(new URL("../../blocks", import.meta.url));

function canonical(value: unknown): string {
  if (Array.isArray(value)) {
    return `[${value.map(canonical).join(",")}]`;
  }
  if (value !== null && typeof value === "object") {
    const entries = Object.keys(value as Record<string, unknown>).sort().map((key) => `${JSON.stringify(key)}:${canonical((value as Record<string, unknown>)[key])}`);
    return `{${entries.join(",")}}`;
  }
  return JSON.stringify(value);
}

function makeContext(stateDirectory: string, caseContext: any, shared: { outputs: Map<string, unknown> }) {
  const nowText = typeof caseContext.now === "string" ? caseContext.now : "2026-12-17T07:00:00.000Z";
  const now = new Date(nowText);
  const nodeId = typeof caseContext.node_id === "string" ? caseContext.node_id : "block";
  if (Array.isArray(caseContext.seen)) {
    const folder = join(stateDirectory, "blocks");
    mkdirSync(folder, { recursive: true });
    writeFileSync(join(folder, `${nodeId}.seen.json`), `${JSON.stringify({ schema_version: 1, keys: caseContext.seen })}\n`, "utf8");
  }
  if (caseContext.outputs !== undefined) {
    for (const [key, value] of Object.entries(caseContext.outputs)) {
      shared.outputs.set(key, value);
    }
  }
  const context: any = {
    runId: typeof caseContext.run_id === "string" ? caseContext.run_id : "run-20261217T070000-abcdef",
    nodeId,
    stateDirectory,
    clock: { now: () => new Date(now.getTime()), sleep: async () => {} },
    outputs: shared.outputs,
    environment: {},
  };
  if (caseContext.llm !== undefined) {
    context.llm = {
      complete: async () => {
        if (caseContext.llm.error) {
          throw new Error(caseContext.llm.error);
        }
        return { text: caseContext.llm.text ?? "model answer" };
      },
    };
  }
  if (caseContext.connector !== undefined) {
    context.writeEmail = async () => {
      if (caseContext.connector?.error) {
        throw new BlockError("send_failed", nodeId, `gmail send failed: ${caseContext.connector.error}`);
      }
      return caseContext.connector?.result ?? { message_id: "m-1" };
    };
  }
  context.askApproval = async () => {
    if (caseContext.approval === "approved") {
      return { approved: true, decided_by: "person" };
    }
    if (caseContext.approval === "rejected" || caseContext.approval === "timed_out") {
      throw new BlockError("approval_rejected", nodeId, `node ${nodeId} was not approved (${caseContext.approval})`);
    }
    throw new BlockError("awaiting_approval", nodeId, `node ${nodeId} is waiting for approval`);
  };
  if (typeof caseContext.approval === "string" && caseContext.approval !== "pending") {
    context.decideApproval = async () => caseContext.approval;
  }
  if (Array.isArray(caseContext.fetch)) {
    const responses = [...caseContext.fetch];
    context.fetchText = async () => {
      if (responses.length === 0) {
        throw new Error("no mocked response left");
      }
      return responses.shift();
    };
  } else if (caseContext.fetch !== undefined) {
    context.fetchText = async () => {
      if (caseContext.fetch.hang) {
        return await new Promise(() => {});
      }
      if (caseContext.fetch.error) {
        throw new Error(caseContext.fetch.error);
      }
      return caseContext.fetch;
    };
  }
  if (Array.isArray(caseContext.resolve)) {
    context.resolveHost = async () => caseContext.resolve;
  }
  return context;
}

for (const blockName of readdirSync(blocksRoot).sort()) {
  const folder = join(blocksRoot, blockName);
  let document: any;
  try {
    document = JSON.parse(readFileSync(join(folder, "cases.json"), "utf8"));
  } catch {
    continue;
  }
  describe(`block ${blockName}`, () => {
    for (const blockCase of document.cases ?? []) {
      if (blockCase.runtime === false) {
        continue;
      }
      test(blockCase.name, async () => {
        const stateDirectory = mkdtempSync(join(tmpdir(), "forge-block-case-"));
        const shared = { outputs: new Map<string, unknown>() };
        try {
          const steps = Array.isArray(blockCase.steps) ? blockCase.steps : [blockCase];
          if (Array.isArray(blockCase.context?.seen)) {
            const context = makeContext(stateDirectory, blockCase.context, shared);
            void context;
          }
          for (const step of steps) {
            const stepContext = { ...(blockCase.context ?? {}), ...(step.context ?? {}) };
            const context = makeContext(stateDirectory, stepContext, shared);
            const stepBlock = typeof step.block === "string" ? step.block : blockName;
            const settings = step.settings ?? blockCase.settings ?? {};
            const inputs = step.inputs ?? blockCase.inputs ?? {};
            if (step.expect_error !== undefined || blockCase.expect_error !== undefined) {
              const expectedCode = step.expect_error ?? blockCase.expect_error;
              await assert.rejects(async () => await runBlock(stepBlock, settings, inputs, context), (error: any) => {
                assert.equal(error.code, expectedCode, `expected error code ${expectedCode}, got ${error.code}: ${error.message}`);
                return true;
              });
              continue;
            }
            const actual = await runBlock(stepBlock, settings, inputs, context);
            const expected = step.expect ?? blockCase.expect;
            assert.equal(canonical(actual), canonical(expected), `expected ${canonical(expected)}, got ${canonical(actual)}`);
          }
        } finally {
          rmSync(stateDirectory, { recursive: true, force: true });
        }
      });
    }
  });
}
