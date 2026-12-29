// output_shape.ts checks what a step gives against the JSON Schema its design names (output_schema), so a wrong
// answer stops the run at the step that gave it and not three steps later.

import { isJsonObject } from "../runtime/ledger.ts";
import { schemas } from "../schemas.ts";
import type { NodeContext, NodeDefinition } from "./node_context.ts";
import { WorkflowError } from "./workflow_errors.ts";

// JsonSchema is a schema of the workflow spec's JSON Schema subset.
type JsonSchema = Record<string, unknown>;

// maxReportedProblems keeps the error message short.
const maxReportedProblems = 5;

// writtenKinds are the kinds of a step without a block whose fields the design decides: a model or a written body
// gives them. A trigger, a service or the runtime gives the fields of the other kinds, and the runtime itself asks for
// the fields of a check and a branch.
const writtenKinds = ["llm", "agent", "transform"];

// modelBlocks are the blocks whose output a model writes.
const modelBlocks = ["text.write", "agent.task"];

// requireOutputShape throws bad_output_shape when a step's output does not match its schema. A field the schema does
// not name is refused only when the schema sets additionalProperties false and the design decides the fields of the
// step (see givesItsOwnFields). Pattern and date/date-time formats count.
export function requireOutputShape(definition: NodeDefinition, context: NodeContext, output: unknown): void {
  const schema = definition.output_schema === undefined ? undefined : schemas[definition.output_schema];
  if (!isJsonObject(schema) || isSimulatedWrite(definition, context)) {
    return;
  }
  const problems = findShapeProblems("out", output, schema, givesItsOwnFields(definition));
  if (problems.length > 0) {
    const problemText = problems.slice(0, maxReportedProblems).join("; ");
    throw new WorkflowError("bad_output_shape", definition.id, `node ${definition.id} gave an output that is not ${definition.output_schema}: ${problemText}`);
  }
}

// givesItsOwnFields reports whether a step may give fields the design did not name, such as a trigger, a service
// behind an action, or a block. A later step cannot bind to such a field by name, but it gets it inside a list item or
// an object that it binds to as a whole.
export function givesItsOwnFields(definition: Pick<NodeDefinition, "kind" | "block">): boolean {
  if (definition.block) {
    return !modelBlocks.includes(definition.block);
  }
  return !writtenKinds.includes(definition.kind);
}

// isSimulatedWrite reports whether the output is a made-up answer: a simulation never calls the connector of a write.
function isSimulatedWrite(definition: NodeDefinition, context: NodeContext): boolean {
  return context.mode === "simulate" && (definition.effects === "write" || definition.effects === "external_write");
}

// findShapeProblems lists what is wrong with one value; path names the field, such as out.items[2].title. With
// allowsMoreFields a field the schema does not name is never a problem.
export function findShapeProblems(path: string, value: unknown, schema: JsonSchema, allowsMoreFields = false): string[] {
  const typeName = schema.type;
  if (typeof typeName === "string" && !matchesType(value, typeName)) {
    return [`${path} must be ${typeName}`];
  }
  if (Array.isArray(schema.enum) && !schema.enum.includes(value)) {
    return [`${path} must be one of ${schema.enum.join(", ")}`];
  }
  if (typeof value === "string") {
    return findStringProblems(path, value, schema);
  }
  if (Array.isArray(value)) {
    return findItemProblems(path, value, schema, allowsMoreFields);
  }
  if (isJsonObject(value)) {
    return findFieldProblems(path, value, schema, allowsMoreFields);
  }
  return [];
}

// matchesType reports whether a JSON value has the schema's type.
function matchesType(value: unknown, typeName: string): boolean {
  if (typeName === "object") {
    return isJsonObject(value);
  }
  if (typeName === "array") {
    return Array.isArray(value);
  }
  if (typeName === "null") {
    return value === null;
  }
  if (typeName === "integer") {
    return Number.isInteger(value);
  }
  return typeof value === typeName;
}

// findStringProblems checks length, pattern and the date/date-time formats of one string.
function findStringProblems(path: string, text: string, schema: JsonSchema): string[] {
  const problems: string[] = [];
  const length = [...text].length;
  if (typeof schema.minLength === "number" && length < schema.minLength) {
    problems.push(`${path} must have at least ${schema.minLength} characters`);
  }
  if (typeof schema.maxLength === "number" && length > schema.maxLength) {
    problems.push(`${path} must have at most ${schema.maxLength} characters`);
  }
  if (typeof schema.pattern === "string") {
    try {
      if (!new RegExp(schema.pattern).test(text)) {
        problems.push(`${path} must match pattern ${JSON.stringify(schema.pattern)}`);
      }
    } catch {
      // An invalid pattern in the schema is not the step output's fault.
    }
  }
  if (schema.format === "date" && !isDateText(text)) {
    problems.push(`${path} must be a date`);
  }
  if (schema.format === "date-time" && !isDateTimeText(text)) {
    problems.push(`${path} must be a date-time`);
  }
  return problems;
}

// isDateText reports whether text is a real calendar date in YYYY-MM-DD form.
function isDateText(text: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(text)) {
    return false;
  }
  const parsed = new Date(`${text}T00:00:00Z`);
  return !Number.isNaN(parsed.getTime()) && parsed.toISOString().slice(0, 10) === text;
}

// isDateTimeText reports whether text is an RFC 3339 date and time.
function isDateTimeText(text: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(text)) {
    return false;
  }
  return !Number.isNaN(Date.parse(text));
}

// findItemProblems checks every item of a list.
function findItemProblems(path: string, list: unknown[], schema: JsonSchema, allowsMoreFields: boolean): string[] {
  if (!isJsonObject(schema.items)) {
    return [];
  }
  const problems: string[] = [];
  for (const [index, item] of list.entries()) {
    problems.push(...findShapeProblems(`${path}[${index}]`, item, schema.items, allowsMoreFields));
  }
  return problems;
}

// findFieldProblems checks that every required field is there and that every known field has the right shape.
function findFieldProblems(path: string, value: Record<string, unknown>, schema: JsonSchema, allowsMoreFields: boolean): string[] {
  const problems: string[] = [];
  const required = Array.isArray(schema.required) ? schema.required : [];
  for (const name of required) {
    if (!Object.hasOwn(value, name)) {
      problems.push(`${path}.${name} is required`);
    }
  }
  const properties = isJsonObject(schema.properties) ? schema.properties : {};
  for (const [name, fieldSchema] of Object.entries(properties)) {
    if (Object.hasOwn(value, name) && isJsonObject(fieldSchema)) {
      problems.push(...findShapeProblems(`${path}.${name}`, value[name], fieldSchema, allowsMoreFields));
    }
  }
  if (schema.additionalProperties === false && !allowsMoreFields) {
    for (const name of Object.keys(value)) {
      if (!Object.hasOwn(properties, name)) {
        problems.push(`${path}.${name} is not allowed`);
      }
    }
  }
  return problems;
}
