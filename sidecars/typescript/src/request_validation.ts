// request_validation.ts checks the params of every request Forge sends, before the host acts on them.
// A failure is error -32602 "invalid params: <field> <reason>" with data {field} (spec §4.4, R10).
// Unknown params fields are dropped: the valid params are a new object with only the known fields.

import { isAbsolute } from "node:path";
import { errorCodeInvalidParams, isPlainObject } from "./json_rpc.ts";
import type { RpcError } from "./json_rpc.ts";
import type { AbortParams, AgentRunParams, ForkParams, HelloParams } from "./protocol_types.ts";

// supportedTools is the only tool set an agent.run may name (spec D06). Bash and Agent are never in it.
export const supportedTools = ["Read", "Write", "Edit", "NotebookEdit", "Glob", "Grep", "WebSearch", "WebFetch", "read_page", "search_web"];

// maxRunIdLength is the longest run_id the host accepts.
export const maxRunIdLength = 128;

// sessionIdPattern is the shape of a session id: no slashes, no "..", no leading dot or dash.
const sessionIdPattern = /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/;

// Validation is either the checked params or the -32602 error that refuses them.
export type Validation<Params> = { params: Params; error: null } | { params: null; error: RpcError };

// FieldProblem names the first bad field and why it is bad.
type FieldProblem = { field: string; reason: string };

// validateHelloParams checks forge_version (a string) and protocol_version (an integer).
export function validateHelloParams(params: Record<string, unknown>): Validation<HelloParams> {
  const problem = checkString("forge_version", params.forge_version) ?? checkInteger("protocol_version", params.protocol_version);
  if (problem !== null) {
    return refuse(problem);
  }
  return { params: { forge_version: params.forge_version as string, protocol_version: params.protocol_version as number }, error: null };
}

// validateAgentRunParams checks every agent.run field in the §4.4 order; the first bad field wins.
export function validateAgentRunParams(params: Record<string, unknown>): Validation<AgentRunParams> {
  const problem =
    checkRunId(params.run_id) ??
    checkNonBlankString("phase", params.phase) ??
    checkNonBlankString("profile_name", params.profile_name) ??
    checkNonBlankString("model", params.model) ??
    checkNonBlankString("prompt", params.prompt) ??
    checkOptionalString("system_prompt", params.system_prompt) ??
    checkAllowedTools(params.allowed_tools) ??
    checkOptionalStringArray("write_allowlist", params.write_allowlist) ??
    checkOptionalPositiveInteger("max_turns", params.max_turns) ??
    checkOptionalPositiveInteger("token_budget", params.token_budget) ??
    checkOutputSchema(params.output_schema_json) ??
    checkOptionalSessionId("resume_session_id", params.resume_session_id) ??
    checkOptionalAbsolutePath("working_directory", params.working_directory) ??
    checkOptionalThinkingLevel(params.thinking_level) ??
    checkOptionalPositiveInteger("thinking_token_limit", params.thinking_token_limit);
  if (problem !== null) {
    return refuse(problem);
  }
  return { params: toAgentRunParams(params), error: null };
}

// validateForkParams checks session_id (a session id) and the optional working_directory (an absolute path).
export function validateForkParams(params: Record<string, unknown>): Validation<ForkParams> {
  const problem = checkSessionId("session_id", params.session_id) ?? checkOptionalAbsolutePath("working_directory", params.working_directory);
  if (problem !== null) {
    return refuse(problem);
  }
  const forkParams: ForkParams = { session_id: params.session_id as string };
  if (typeof params.working_directory === "string" && params.working_directory !== "") {
    forkParams.working_directory = params.working_directory;
  }
  return { params: forkParams, error: null };
}

// validateAbortParams checks run_id with the same rule as agent.run.
export function validateAbortParams(params: Record<string, unknown>): Validation<AbortParams> {
  const problem = checkRunId(params.run_id);
  if (problem !== null) {
    return refuse(problem);
  }
  return { params: { run_id: params.run_id as string }, error: null };
}

// invalidParamsError builds the -32602 error for one field.
export function invalidParamsError(field: string, reason: string): RpcError {
  return { code: errorCodeInvalidParams, message: `invalid params: ${field} ${reason}`, data: { field } };
}

function refuse(problem: FieldProblem): { params: null; error: RpcError } {
  return { params: null, error: invalidParamsError(problem.field, problem.reason) };
}

// toAgentRunParams copies the known fields, with the §4.4 defaults for system_prompt, allowed_tools and
// write_allowlist. Optional fields that were not sent stay absent.
function toAgentRunParams(params: Record<string, unknown>): AgentRunParams {
  const runParams: AgentRunParams = {
    run_id: params.run_id as string,
    phase: params.phase as string,
    profile_name: params.profile_name as string,
    prompt: params.prompt as string,
    model: params.model as string,
    system_prompt: (params.system_prompt as string | undefined) ?? "",
    allowed_tools: [...((params.allowed_tools as string[] | undefined) ?? [])],
    write_allowlist: [...((params.write_allowlist as string[] | undefined) ?? [])],
  };
  if (params.max_turns !== undefined) {
    runParams.max_turns = params.max_turns as number;
  }
  if (params.token_budget !== undefined) {
    runParams.token_budget = params.token_budget as number;
  }
  if (params.output_schema_json !== undefined) {
    runParams.output_schema_json = params.output_schema_json as Record<string, unknown> | null;
  }
  if (params.resume_session_id !== undefined) {
    runParams.resume_session_id = params.resume_session_id as string;
  }
  if (params.working_directory !== undefined) {
    runParams.working_directory = params.working_directory as string;
  }
  if (params.thinking_level !== undefined) {
    runParams.thinking_level = params.thinking_level as AgentRunParams["thinking_level"];
  }
  if (params.thinking_token_limit !== undefined) {
    runParams.thinking_token_limit = params.thinking_token_limit as number;
  }
  return runParams;
}

// Each check below returns null when the value is fine, or the problem with it.

function checkRunId(value: unknown): FieldProblem | null {
  if (typeof value === "string" && value.trim() !== "" && value.length <= maxRunIdLength) {
    return null;
  }
  return { field: "run_id", reason: `must be a non-blank string of at most ${maxRunIdLength} characters` };
}

function checkNonBlankString(field: string, value: unknown): FieldProblem | null {
  if (typeof value === "string" && value.trim() !== "") {
    return null;
  }
  return { field, reason: "must be a non-blank string" };
}

function checkString(field: string, value: unknown): FieldProblem | null {
  if (typeof value === "string") {
    return null;
  }
  return { field, reason: "must be a string" };
}

function checkOptionalString(field: string, value: unknown): FieldProblem | null {
  if (value === undefined) {
    return null;
  }
  return checkString(field, value);
}

function checkInteger(field: string, value: unknown): FieldProblem | null {
  if (Number.isSafeInteger(value)) {
    return null;
  }
  return { field, reason: "must be an integer" };
}

function checkOptionalPositiveInteger(field: string, value: unknown): FieldProblem | null {
  if (value === undefined || (Number.isSafeInteger(value) && (value as number) > 0)) {
    return null;
  }
  return { field, reason: "must be an integer greater than 0" };
}

function checkOptionalStringArray(field: string, value: unknown): FieldProblem | null {
  if (value === undefined || isStringArray(value)) {
    return null;
  }
  return { field, reason: "must be an array of strings" };
}

// checkAllowedTools accepts only names from supportedTools, each at most once.
function checkAllowedTools(value: unknown): FieldProblem | null {
  if (value === undefined) {
    return null;
  }
  if (!isStringArray(value)) {
    return { field: "allowed_tools", reason: "must be an array of strings" };
  }
  const seen = new Set<string>();
  for (const toolName of value) {
    if (!supportedTools.includes(toolName)) {
      return { field: "allowed_tools", reason: `has unsupported tool ${JSON.stringify(toolName)}` };
    }
    if (seen.has(toolName)) {
      return { field: "allowed_tools", reason: `has duplicate tool ${JSON.stringify(toolName)}` };
    }
    seen.add(toolName);
  }
  return null;
}

function checkOutputSchema(value: unknown): FieldProblem | null {
  if (value === undefined || value === null || isPlainObject(value)) {
    return null;
  }
  return { field: "output_schema_json", reason: "must be a JSON object" };
}

function checkSessionId(field: string, value: unknown): FieldProblem | null {
  if (typeof value === "string" && sessionIdPattern.test(value)) {
    return null;
  }
  return { field, reason: "is not a valid session id" };
}

function checkOptionalSessionId(field: string, value: unknown): FieldProblem | null {
  if (value === undefined || value === "") {
    return null;
  }
  return checkSessionId(field, value);
}

// checkOptionalAbsolutePath accepts an absolute path for this host's OS; whether it exists is the SDK's business.
function checkOptionalAbsolutePath(field: string, value: unknown): FieldProblem | null {
  if (value === undefined || value === "" || (typeof value === "string" && isAbsolute(value))) {
    return null;
  }
  return { field, reason: "must be an absolute path" };
}

function isStringArray(value: unknown): value is string[] {
  if (!Array.isArray(value)) {
    return false;
  }
  for (const item of value) {
    if (typeof item !== "string") {
      return false;
    }
  }
  return true;
}

// checkOptionalThinkingLevel accepts only off, low, medium or high when the field is present.
function checkOptionalThinkingLevel(value: unknown): FieldProblem | null {
  if (value === undefined) {
    return null;
  }
  if (value === "off" || value === "low" || value === "medium" || value === "high") {
    return null;
  }
  return { field: "thinking_level", reason: "must be one of off, low, medium or high" };
}
