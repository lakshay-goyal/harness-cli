// case_format.ts reads the shared runtime cases (internal/assets/conformance/runtime_cases) and refuses any field
// that format.json does not list. The Python runner does the same, so a case only one side can read fails.

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

// casesDirectory is the folder of the shared case files.
export const casesDirectory = fileURLToPath(new URL("../../../conformance/runtime_cases/", import.meta.url));

// CaseData is a parsed case file. The runner trusts its shape once readCase has checked every field.
export type CaseData = any;

// formatFile is the list of known fields: objects (name to field names) and ops (name to field names).
const formatFile = JSON.parse(readFileSync(join(casesDirectory, "format.json"), "utf8"));

// knownFields returns the field names of one kind of object.
function knownFields(objectName: string): string[] {
  return formatFile.objects[objectName];
}

// operationNames lists every operation a "before" list may hold.
export function operationNames(): string[] {
  return Object.keys(formatFile.ops).sort();
}

// formatObjectNames lists every kind of object in format.json.
export function formatObjectNames(): string[] {
  return Object.keys(formatFile.objects).sort();
}

// expectFieldNames lists every field of an "expect" object.
export function expectFieldNames(): string[] {
  return [...knownFields("expect")].sort();
}

// requireKnownFields throws when a value is not an object or holds a field the format does not list.
function requireKnownFields(value: unknown, allowed: string[], where: string): void {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw new Error(`${where} must be an object`);
  }
  for (const field of Object.keys(value)) {
    if (!allowed.includes(field)) {
      throw new Error(`${where} has the field "${field}", which format.json does not list`);
    }
  }
}

// checkBindings checks a map of input bindings.
function checkBindings(inputs: unknown, objectName: string, where: string): void {
  requireKnownFields(inputs, Object.keys(inputs as object), where);
  for (const [inputName, binding] of Object.entries(inputs as object)) {
    requireKnownFields(binding, knownFields(objectName), `${where}.${inputName}`);
  }
}

// checkNode checks one node of the workflow.
function checkNode(node: any, where: string): void {
  requireKnownFields(node, knownFields("node"), where);
  checkBindings(node.inputs ?? {}, "binding", `${where}.inputs`);
  for (const [index, part] of (node.idempotency_key ?? []).entries()) {
    requireKnownFields(part, knownFields("key_part"), `${where}.idempotency_key[${index}]`);
  }
  if (node.human !== undefined) {
    requireKnownFields(node.human, knownFields("human"), `${where}.human`);
  }
}

// checkAnswers checks the three groups of fake answers.
function checkAnswers(answers: any, where: string): void {
  requireKnownFields(answers, knownFields("answers"), where);
  for (const [group, byTarget] of Object.entries(answers)) {
    for (const [target, list] of Object.entries(byTarget as object)) {
      for (const [index, answer] of (list as unknown[]).entries()) {
        requireKnownFields(answer, knownFields("answer"), `${where}.${group}.${target}[${index}]`);
        const fails = (answer as any).fails;
        if (fails !== undefined) {
          requireKnownFields(fails, knownFields("fails"), `${where}.${group}.${target}[${index}].fails`);
        }
      }
    }
  }
}

// checkOperation checks one entry of a run's "before" list.
function checkOperation(operation: any, where: string): void {
  const names = Object.keys(formatFile.ops);
  if (!names.includes(operation.op)) {
    throw new Error(`${where} has the operation "${operation.op}", which format.json does not list`);
  }
  requireKnownFields(operation, ["op", ...formatFile.ops[operation.op]], where);
}

// checkExpect checks the expectations of one run.
function checkExpect(expect: any, where: string): void {
  requireKnownFields(expect, knownFields("expect"), where);
  if (expect.throws !== undefined) {
    requireKnownFields(expect.throws, knownFields("throws"), `${where}.throws`);
  }
  for (const [index, call] of (expect.calls ?? []).entries()) {
    requireKnownFields(call, knownFields("call"), `${where}.calls[${index}]`);
  }
  for (const [path, file] of Object.entries(expect.files ?? {})) {
    requireKnownFields(file, knownFields("file"), `${where}.files.${path}`);
  }
}

// checkCase checks a whole case and throws on the first field it does not know.
export function checkCase(data: CaseData, where: string): void {
  requireKnownFields(data, knownFields("case"), where);
  requireKnownFields(data.workflow, knownFields("workflow"), `${where}.workflow`);
  if (data.workflow.trigger !== undefined) {
    requireKnownFields(data.workflow.trigger, knownFields("trigger"), `${where}.workflow.trigger`);
  }
  for (const [index, node] of data.workflow.nodes.entries()) {
    checkNode(node, `${where}.workflow.nodes[${index}]`);
  }
  checkAnswers(data.answers ?? {}, `${where}.answers`);
  for (const [index, run] of data.runs.entries()) {
    requireKnownFields(run, knownFields("run"), `${where}.runs[${index}]`);
    for (const [operationIndex, operation] of (run.before ?? []).entries()) {
      checkOperation(operation, `${where}.runs[${index}].before[${operationIndex}]`);
    }
    checkExpect(run.expect, `${where}.runs[${index}].expect`);
  }
}

// readCase reads one case file, checks every field and returns it.
export function readCase(path: string): CaseData {
  const data = JSON.parse(readFileSync(path, "utf8"));
  checkCase(data, path);
  return data;
}

// readIndex returns the index of the case files: { count, cases }.
export function readIndex(): { count: number; cases: string[] } {
  return JSON.parse(readFileSync(join(casesDirectory, "index.json"), "utf8"));
}
