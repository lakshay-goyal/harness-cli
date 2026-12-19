import { test } from "node:test";
import assert from "node:assert/strict";

import { agentStepOutputSchema } from "./blocks.ts";
import type { NodeDefinition } from "./node_context.ts";

const schemaTable = {
  Summary: { type: "object", properties: { text: { type: "string" } }, required: ["text"] },
};

test("agentStepOutputSchema resolves the node's named output schema for the SDK", () => {
  const definition = { id: "write", kind: "llm", output_schema: "Summary" } as unknown as NodeDefinition;

  assert.deepEqual(agentStepOutputSchema(definition, schemaTable), schemaTable.Summary);
});

test("agentStepOutputSchema leaves out a blank or unknown schema name", () => {
  const blank = { id: "write", kind: "llm" } as unknown as NodeDefinition;
  const padded = { id: "write", kind: "llm", output_schema: "  Summary  " } as unknown as NodeDefinition;
  const unknown = { id: "write", kind: "llm", output_schema: "Missing" } as unknown as NodeDefinition;

  assert.equal(agentStepOutputSchema(blank, schemaTable), undefined);
  assert.deepEqual(agentStepOutputSchema(padded, schemaTable), schemaTable.Summary);
  assert.equal(agentStepOutputSchema(unknown, schemaTable), undefined);
});
