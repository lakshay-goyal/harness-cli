// tool_guard.ts — decides every tool call of the agent: allowlist, egress, sandbox, step cap (spec S58 R21 to R23, R40).
import { realpathSync } from "node:fs";
import { basename, dirname, isAbsolute, join, relative, resolve, sep } from "node:path";

import type { AgentDefinition } from "./agent_types.ts";

// ToolGuardDecision is the answer for one tool call.
export interface ToolGuardDecision { allow: boolean; reason: string }

// ToolGuard decides tool calls and counts them.
export interface ToolGuard {
  decide(toolName: string, input: unknown, toolUseId: string): ToolGuardDecision;
  preToolUseHook(input: { tool_name: string; tool_input: unknown; tool_use_id: string }): Promise<Record<string, unknown>>;
  allowedCalls(): number;
  deniedCalls(): number;
}

// Tools that change files; in eval mode they may only touch the workspace.
const fileChangingTools = ["Write", "Edit", "NotebookEdit"];

// createToolGuard builds the guard of one run. workspaceDirectory is set only in eval mode.
export function createToolGuard(
  definition: AgentDefinition,
  onDecision: (toolName: string, decision: ToolGuardDecision) => void,
  onStepCapReached: () => void,
  workspaceDirectory?: string,
): ToolGuard {
  const decisionsByToolUseId = new Map<string, ToolGuardDecision>();
  let allowedCount = 0;
  let deniedCount = 0;
  let stepCapAnnounced = false;

  // decideFresh runs the checks in order: allowlist, egress, sandbox, step cap. The first that denies wins.
  function decideFresh(toolName: string, input: unknown): ToolGuardDecision {
    if (!definition.allowed_tools.includes(toolName)) {
      return deny(`tool "${toolName}" is not in this agent's allowlist`);
    }
    const egressDenial = checkWebFetchEgress(definition.data_egress, toolName, input);
    if (egressDenial !== undefined) {
      return egressDenial;
    }
    const sandboxDenial = checkEvalSandbox(workspaceDirectory, toolName, input);
    if (sandboxDenial !== undefined) {
      return sandboxDenial;
    }
    if (allowedCount >= definition.step_cap) {
      if (!stepCapAnnounced) {
        stepCapAnnounced = true;
        onStepCapReached();
      }
      return deny(`step cap ${definition.step_cap} reached`);
    }
    return { allow: true, reason: "" };
  }

  // decide answers one call; the same tool use id gets the same answer and is counted once. The SDK's internal
  // StructuredOutput tool is the requested structured answer, not a tool step, so it is allowed and not counted.
  function decide(toolName: string, input: unknown, toolUseId: string): ToolGuardDecision {
    const hasToolUseId = typeof toolUseId === "string" && toolUseId !== "";
    const earlierDecision = hasToolUseId ? decisionsByToolUseId.get(toolUseId) : undefined;
    if (earlierDecision !== undefined) {
      return earlierDecision;
    }
    const isStructuredAnswer = toolName === "StructuredOutput" && definition.output_schema !== undefined;
    const decision = isStructuredAnswer ? { allow: true, reason: "" } : decideFresh(toolName, input);
    if (decision.allow) {
      if (!isStructuredAnswer) {
        allowedCount += 1;
      }
    } else {
      deniedCount += 1;
    }
    if (hasToolUseId) {
      decisionsByToolUseId.set(toolUseId, decision);
    }
    onDecision(toolName, decision);
    return decision;
  }

  return {
    decide,
    preToolUseHook: async (input) => hookOutputFor(decide(input.tool_name, input.tool_input, input.tool_use_id)),
    allowedCalls: () => allowedCount,
    deniedCalls: () => deniedCount,
  };
}

// deny builds a denial.
function deny(reason: string): ToolGuardDecision {
  return { allow: false, reason };
}

// hookOutputFor turns a decision into the PreToolUse hook answer of the SDK.
function hookOutputFor(decision: ToolGuardDecision): Record<string, unknown> {
  return {
    hookSpecificOutput: {
      hookEventName: "PreToolUse",
      permissionDecision: decision.allow ? "allow" : "deny",
      permissionDecisionReason: decision.reason,
    },
  };
}

// checkWebFetchEgress denies a WebFetch to a host that is not in data_egress. An empty list allows every host.
function checkWebFetchEgress(dataEgress: string[], toolName: string, input: unknown): ToolGuardDecision | undefined {
  if (toolName !== "WebFetch" || dataEgress.length === 0) {
    return undefined;
  }
  const urlText = readStringField(input, "url");
  let hostName: string;
  try {
    hostName = new URL(urlText ?? "").hostname.toLowerCase();
  } catch {
    return deny("WebFetch url is not a valid URL");
  }
  if (!dataEgress.map((entry) => entry.toLowerCase()).includes(hostName)) {
    return deny(`host "${hostName}" is not in data_egress`);
  }
  return undefined;
}

// checkEvalSandbox denies a file-changing tool whose path leaves the workspace. It does nothing outside eval mode.
function checkEvalSandbox(workspaceDirectory: string | undefined, toolName: string, input: unknown): ToolGuardDecision | undefined {
  if (workspaceDirectory === undefined || !fileChangingTools.includes(toolName)) {
    return undefined;
  }
  const filePath = readStringField(input, "file_path") ?? readStringField(input, "notebook_path");
  if (filePath === undefined) {
    return deny(`${toolName} needs a file_path inside the eval sandbox`);
  }
  if (!isInsideDirectory(workspaceDirectory, filePath)) {
    return deny(`path "${filePath}" is outside the eval sandbox`);
  }
  return undefined;
}

// readStringField returns input[field] when it is a string.
function readStringField(input: unknown, field: string): string | undefined {
  if (typeof input !== "object" || input === null) {
    return undefined;
  }
  const value = (input as Record<string, unknown>)[field];
  return typeof value === "string" ? value : undefined;
}

// isInsideDirectory reports whether a path (relative to the directory, or absolute) stays inside it, links included.
function isInsideDirectory(directory: string, filePath: string): boolean {
  const realDirectory = realpathSync(directory);
  const realTarget = resolveThroughLinks(resolve(realDirectory, filePath));
  const relativePath = relative(realDirectory, realTarget);
  if (relativePath === "") {
    return true;
  }
  return relativePath !== ".." && !relativePath.startsWith(`..${sep}`) && !isAbsolute(relativePath);
}

// resolveThroughLinks follows links of the deepest part of the path that exists and puts the rest back.
function resolveThroughLinks(targetPath: string): string {
  const missingParts: string[] = [];
  let existingPath = targetPath;
  while (true) {
    try {
      return join(realpathSync(existingPath), ...missingParts);
    } catch {
      const parentPath = dirname(existingPath);
      if (parentPath === existingPath) {
        return targetPath;
      }
      missingParts.unshift(basename(existingPath));
      existingPath = parentPath;
    }
  }
}
