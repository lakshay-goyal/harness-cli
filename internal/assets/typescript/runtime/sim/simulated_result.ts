// simulated_result.ts builds the fake result a simulated write returns (S27 §4 simulateResult: "S35 may return a fake
// post id"; S53 integration fix). A later node may read a field of a write's output (record binds publish.out.post_id),
// so a simulated write answers with one placeholder per field of the writing node's output schema.
import { createHash } from "node:crypto";
import { existsSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

import type { EffectRequest } from "../effect_gate.ts";
import type { OutputSchemas } from "./simulation_types.ts";

// simulatedIdPrefix starts every fake string value, so nobody mistakes it for a real id.
const simulatedIdPrefix = "sim-";
// simulatedIdHexLength is how many hex characters of the key's hash follow the prefix.
const simulatedIdHexLength = 12;

// NodeModuleEntry is the part of a generated src/workflow.ts node entry this file reads.
interface NodeModuleEntry {
  definition?: { output_schema?: unknown };
}

/** Returns one deterministic placeholder per field of the node's output schema plus simulated: true; a node
 * without an object schema with properties gets only { simulated: true }. */
export function buildSimulatedResult(request: EffectRequest, outputSchemas: OutputSchemas, now: Date): Record<string, unknown> {
  const properties = outputSchemas[request.node_id]?.properties;
  if (typeof properties !== "object" || properties === null) {
    return { simulated: true };
  }
  const result: Record<string, unknown> = {};
  for (const [fieldName, fieldSchema] of Object.entries(properties as Record<string, unknown>)) {
    result[fieldName] = placeholderFor(fieldSchema, request.idempotency_key, now);
  }
  result.simulated = true;
  return result;
}

// placeholderFor picks the fake value of one field from its JSON Schema type; an unknown type gets null.
function placeholderFor(fieldSchema: unknown, idempotencyKey: string, now: Date): unknown {
  const schema = (typeof fieldSchema === "object" && fieldSchema !== null ? fieldSchema : {}) as Record<string, unknown>;
  if (Array.isArray(schema.enum) && schema.enum.length > 0) {
    return schema.enum[0];
  }
  if (schema.type === "string" && schema.format === "date-time") {
    return now.toISOString();
  }
  if (schema.type === "string") {
    return simulatedIdPrefix + createHash("sha256").update(idempotencyKey, "utf8").digest("hex").slice(0, simulatedIdHexLength);
  }
  if (schema.type === "integer" || schema.type === "number") {
    return 0;
  }
  if (schema.type === "boolean") {
    return false;
  }
  if (schema.type === "array") {
    return [];
  }
  if (schema.type === "object") {
    return {};
  }
  return null;
}

/** Reads each node's output schema from the generated project's src/workflow.ts (node definitions) and
 * src/schemas.ts (schemas by name). A project without those two files has no output schemas. */
export async function loadOutputSchemas(projectDirectory: string): Promise<OutputSchemas> {
  const workflowFile = join(projectDirectory, "src", "workflow.ts");
  const schemasFile = join(projectDirectory, "src", "schemas.ts");
  if (!existsSync(workflowFile) || !existsSync(schemasFile)) {
    return {};
  }
  const workflowModule = await import(pathToFileURL(workflowFile).href);
  const schemasModule = await import(pathToFileURL(schemasFile).href);
  const nodes = (workflowModule.nodes ?? {}) as Record<string, NodeModuleEntry>;
  const schemasByName = (schemasModule.schemas ?? {}) as OutputSchemas;
  const outputSchemas: OutputSchemas = {};
  for (const [nodeId, node] of Object.entries(nodes)) {
    const schemaName = node.definition?.output_schema;
    if (typeof schemaName === "string" && schemasByName[schemaName] !== undefined) {
      outputSchemas[nodeId] = schemasByName[schemaName];
    }
  }
  return outputSchemas;
}
