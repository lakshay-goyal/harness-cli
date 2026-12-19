// tool_gate.ts asks Forge's gate before every tool call (spec §4.8, R17, R18).
// A tool runs only when Forge answers a valid decision with allow true and capture false. Everything else
// denies it: an error answer, no answer within the timeout, a malformed answer, an abort, or a capture.
// Every decision emits one gate_decision event.

import { errorCodeInternal, isPlainObject } from "./json_rpc.ts";
import { abortReasonShutdown } from "./protocol_types.ts";
import type { ToolCallRequestParams } from "./protocol_types.ts";
import type { HookOutput, PermissionResult, PreToolUseHookInput } from "./sdk_types.ts";

// gateTimeoutMilliseconds is how long the host waits for Forge's gate answer (D19).
export const gateTimeoutMilliseconds = 5000;

// gateMethod is the request the host sends to Forge.
export const gateMethod = "gate.decide_tool_call";

// failClosedRule is the rule of every decision the host makes itself (without a valid Forge answer).
export const failClosedRule = "sidecar_fail_closed";

// GateDecision is Forge's answer to one tool call.
export type GateDecision = { allow: boolean; capture: boolean; rule: string; reason: string };

// AskForge sends a request to Forge and resolves with its result; it rejects on an error response.
export type AskForge = (method: string, params: object) => Promise<unknown>;

// GateRun names the run whose tool calls the gate decides.
export type GateRun = { runId: string; phase: string; profileName: string };

// ToolGate decides each tool call of one run, asking Forge at most once per tool_use_id.
export class ToolGate {
  private askForge: AskForge;
  private run: GateRun;
  private emitEvent: (type: string, data: object) => void;
  private abortSignal: AbortSignal;
  private timeoutMilliseconds: number;
  private decisionsByToolUseId = new Map<string, Promise<GateDecision>>();

  constructor(askForge: AskForge, run: GateRun, emitEvent: (type: string, data: object) => void, abortSignal: AbortSignal, timeoutMilliseconds: number = gateTimeoutMilliseconds) {
    this.askForge = askForge;
    this.run = run;
    this.emitEvent = emitEvent;
    this.abortSignal = abortSignal;
    this.timeoutMilliseconds = timeoutMilliseconds;
  }

  // decide returns the decision for one tool call. The hook and canUseTool may both ask about the same
  // tool_use_id, even at the same time; they share one decision. It never rejects.
  decide(toolName: string, input: unknown, toolUseId: string | undefined): Promise<GateDecision> {
    const canCache = typeof toolUseId === "string" && toolUseId !== "";
    if (canCache) {
      const knownDecision = this.decisionsByToolUseId.get(toolUseId);
      if (knownDecision !== undefined) {
        return knownDecision;
      }
    }
    const decision = this.decideAndRecord(toolName, input);
    if (canCache) {
      this.decisionsByToolUseId.set(toolUseId, decision);
    }
    return decision;
  }

  // preToolUseHook is the SDK PreToolUse hook: it allows or denies the call with the decision's reason.
  async preToolUseHook(input: PreToolUseHookInput, toolUseId: string | undefined, _options: { signal: AbortSignal }): Promise<HookOutput> {
    const toolName = typeof input.tool_name === "string" ? input.tool_name : "";
    const id = toolUseId ?? (typeof input.tool_use_id === "string" ? input.tool_use_id : undefined);
    const decision = await this.decide(toolName, input.tool_input, id);
    const allowed = isAllowed(decision);
    return {
      hookSpecificOutput: { hookEventName: "PreToolUse", permissionDecision: allowed ? "allow" : "deny", permissionDecisionReason: messageForModel(decision) },
    };
  }

  // canUseTool is the SDK permission callback, a back-stop for calls the hook did not settle.
  async canUseTool(toolName: string, input: Record<string, unknown>, options: { signal: AbortSignal; toolUseID: string }): Promise<PermissionResult> {
    const decision = await this.decide(toolName, input, options.toolUseID);
    if (isAllowed(decision)) {
      return { behavior: "allow", updatedInput: input };
    }
    return { behavior: "deny", message: messageForModel(decision) };
  }

  // decideAndRecord gets the decision and emits its gate_decision event.
  private async decideAndRecord(toolName: string, input: unknown): Promise<GateDecision> {
    const decision = await this.askForgeForDecision(toolName, input);
    this.emitEvent("gate_decision", { tool_name: toolName, decision: decisionName(decision), reason: decision.reason });
    return decision;
  }

  // askForgeForDecision sends gate.decide_tool_call with the full tool input and waits for the first of:
  // Forge's answer, the timeout, or the run's abort.
  private async askForgeForDecision(toolName: string, input: unknown): Promise<GateDecision> {
    if (!isPlainObject(input)) {
      return failClosed("tool input is not an object");
    }
    if (this.abortSignal.aborted) {
      return failClosed(abortDenyReason(this.abortSignal.reason));
    }
    const params: ToolCallRequestParams = { run_id: this.run.runId, phase: this.run.phase, profile_name: this.run.profileName, tool_name: toolName, input_json: input };
    let answer: Promise<unknown>;
    try {
      answer = Promise.resolve(this.askForge(gateMethod, params));
    } catch {
      return failClosed("gate request could not be sent");
    }
    const timer = startGateTimer(this.timeoutMilliseconds);
    const abortWatch = watchForAbort(this.abortSignal);
    const decision = await Promise.race([decisionFromAnswer(answer), timer.decision, abortWatch.decision]);
    timer.cancel();
    abortWatch.cancel();
    return decision;
  }
}

// readGateDecision reads Forge's answer strictly: allow is a boolean, capture is a boolean or absent (false),
// rule and reason are strings, and allow and capture are not both true. Anything else is null (malformed).
export function readGateDecision(answer: unknown): GateDecision | null {
  if (!isPlainObject(answer)) {
    return null;
  }
  const capture = answer.capture === undefined ? false : answer.capture;
  if (typeof answer.allow !== "boolean" || typeof capture !== "boolean") {
    return null;
  }
  if (typeof answer.rule !== "string" || typeof answer.reason !== "string") {
    return null;
  }
  if (answer.allow && capture) {
    return null;
  }
  return { allow: answer.allow, capture, rule: answer.rule, reason: answer.reason };
}

// decisionFromAnswer turns Forge's answer (or its error response) into a decision.
async function decisionFromAnswer(answer: Promise<unknown>): Promise<GateDecision> {
  try {
    const decision = readGateDecision(await answer);
    return decision ?? failClosed("gate answer malformed");
  } catch (error) {
    return failClosed(gateErrorReason(error));
  }
}

// PendingDecision is a decision that may still arrive, and a way to stop waiting for it.
type PendingDecision = { decision: Promise<GateDecision>; cancel: () => void };

// startGateTimer denies the call when Forge has not answered in time. cancel clears the timer.
function startGateTimer(timeoutMilliseconds: number): PendingDecision {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const decision = new Promise<GateDecision>((resolve) => {
    timer = setTimeout(() => resolve(failClosed(`gate timeout after ${timeoutMilliseconds / 1000}s`)), timeoutMilliseconds);
  });
  return { decision, cancel: () => clearTimeout(timer) };
}

// watchForAbort denies the call when the run is aborted while it waits. cancel removes the listener.
function watchForAbort(abortSignal: AbortSignal): PendingDecision {
  let onAbort = (): void => {};
  const decision = new Promise<GateDecision>((resolve) => {
    onAbort = () => resolve(failClosed(abortDenyReason(abortSignal.reason)));
    abortSignal.addEventListener("abort", onAbort, { once: true });
  });
  return { decision, cancel: () => abortSignal.removeEventListener("abort", onAbort) };
}

// failClosed is a deny decision the host makes itself.
function failClosed(reason: string): GateDecision {
  return { allow: false, capture: false, rule: failClosedRule, reason };
}

// abortDenyReason explains a deny caused by an abort: shutdown has its own reason, any other abort is "run aborted".
function abortDenyReason(abortReason: unknown): string {
  return abortReason === abortReasonShutdown ? "sidecar shutting down" : "run aborted";
}

// gateErrorReason explains a deny caused by an error response ("gate error <code>: <message>").
function gateErrorReason(error: unknown): string {
  const message = error instanceof Error ? error.message : String(error);
  if (message.startsWith("gate timeout after ")) {
    return message;
  }
  const code = isPlainObject(error) && typeof error.code === "number" ? error.code : errorCodeInternal;
  return `gate error ${code}: ${message}`;
}

function isAllowed(decision: GateDecision): boolean {
  return decision.allow && !decision.capture;
}

function decisionName(decision: GateDecision): string {
  if (decision.capture) {
    return "capture";
  }
  return decision.allow ? "allow" : "deny";
}

// messageForModel is what the model is told: the reason, or for a captured call the capture stub (D09).
function messageForModel(decision: GateDecision): string {
  if (decision.capture) {
    return `Forge captured this call instead of running it (${decision.reason}). The effect is recorded for review; continue without it.`;
  }
  return decision.reason;
}
