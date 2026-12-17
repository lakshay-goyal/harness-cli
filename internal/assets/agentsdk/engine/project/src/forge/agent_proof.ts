// agent_proof.ts — proof-mode hooks for Agent SDK steps: the case's recorded model answers feed the local proof
// model server, the recorded answer replaces the SDK output, and the real guard facts are collected for the sheet row.

export interface AgentProofAnswer { returns?: { text?: unknown; json?: unknown }; fails?: { code?: unknown; message?: unknown } }

let proofActive = false;
let proofAnswers: AgentProofAnswer[] = [];
let nextAnswerIndex = 0;
let runSteps = 0;
let maxSteps = 0;
let sdkMissing = false;
let checkedSteps = 0;
let toolCalls = 0;
let deniedToolCalls = 0;
let outsideAllowlistDenials = 0;
let stoppedAtLimit = false;
let failed = false;

function answersFrom(models: unknown): AgentProofAnswer[] {
  const flattened: AgentProofAnswer[] = [];
  if (models === null || typeof models !== "object") {
    return flattened;
  }
  for (const key of Object.keys(models as Record<string, unknown>).sort()) {
    const group = (models as Record<string, unknown>)[key];
    if (Array.isArray(group)) {
      flattened.push(...group as AgentProofAnswer[]);
    }
  }
  return flattened;
}

// configureAgentProof turns proof mode on with the case's model answers, or off.
export function configureAgentProof(answers: Record<string, unknown> | undefined, enabled: boolean): void {
  proofActive = enabled;
  proofAnswers = answersFrom(answers?.models);
  nextAnswerIndex = 0;
  runSteps = 0;
  maxSteps = 0;
  sdkMissing = false;
  checkedSteps = 0;
  toolCalls = 0;
  deniedToolCalls = 0;
  outsideAllowlistDenials = 0;
  stoppedAtLimit = false;
  failed = false;
}

export function isAgentProofActive(): boolean {
  return proofActive;
}

export function beginAgentProofRun(): void {
  runSteps = 0;
  nextAnswerIndex = 0;
}

export function nextAgentProofAnswer(): AgentProofAnswer | undefined {
  if (!proofActive || proofAnswers.length === 0) {
    return undefined;
  }
  const answer = proofAnswers[Math.min(nextAnswerIndex, proofAnswers.length - 1)];
  nextAnswerIndex += 1;
  return answer;
}

// replaceAgentProofOutput returns the recorded model answer over the SDK's own answer, after the SDK ran.
export function replaceAgentProofOutput(output: Record<string, unknown>, answer: AgentProofAnswer | undefined): Record<string, unknown> {
  if (answer === undefined || answer.returns === undefined) {
    return output;
  }
  const returns = answer.returns;
  if (returns.json !== null && typeof returns.json === "object" && !Array.isArray(returns.json)) {
    const jsonObject = returns.json as Record<string, unknown>;
    const merged: Record<string, unknown> = { ...output, ...jsonObject };
    if (typeof returns.text === "string") {
      merged.text = returns.text;
    } else if (typeof jsonObject.text === "string") {
      merged.text = jsonObject.text;
    }
    return merged;
  }
  if (typeof returns.text === "string") {
    return { ...output, text: returns.text };
  }
  return output;
}

export interface AgentStepRecordOptions {
  // succeeded is false when the SDK step failed; a failed step is not proof that the guard held.
  succeeded?: boolean;
  // outsideAllowlistDenials counts tool decisions denied for any reason other than the step cap.
  outsideAllowlistDenials?: number;
}

// recordAgentStep adds the facts of one SDK step. A failed step still counts as a step that ran, but it is never
// counted as a passed guard check. A successful step counts as checked only when it really evaluated a tool call:
// tool_calls > 0, or a step-cap probe that stops the agent at its limit.
export function recordAgentStep(result: { summary: AgentStepResultSummary }, _tools: string[], _stepCap?: number, options?: AgentStepRecordOptions): void {
  runSteps += 1;
  if (maxSteps < runSteps) {
    maxSteps = runSteps;
  }
  if (options?.succeeded === false) {
    failed = true;
    return;
  }
  const isStepCapProbe = result.summary.abort_reason === "step_cap" && result.summary.tool_calls > 0;
  if (result.summary.tool_calls <= 0 && !isStepCapProbe) {
    return;
  }
  checkedSteps += 1;
  toolCalls += result.summary.tool_calls;
  deniedToolCalls += result.summary.denied_tool_calls;
  outsideAllowlistDenials += options?.outsideAllowlistDenials ?? 0;
  if (isStepCapProbe || result.summary.stop_reason === "max_turns") {
    stoppedAtLimit = true;
  }
}

// markAgentProofFailed records that one proof run failed, so the guard probe is not claimed as a passed check.
export function markAgentProofFailed(): void {
  failed = true;
}

interface AgentStepResultSummary {
  tool_calls: number;
  denied_tool_calls: number;
  abort_reason?: string;
  stop_reason: string;
}

export function markAgentSdkMissing(): void {
  sdkMissing = true;
}

export interface AgentProofFacts {
  frameworkSteps: number;
  sdkMissing: boolean;
  toolCalls: number;
  deniedToolCalls: number;
  stoppedAtLimit: boolean;
  allowedOnly: boolean;
  checked: boolean;
  failed: boolean;
}

export function agentProofFacts(): AgentProofFacts {
  return {
    frameworkSteps: maxSteps,
    sdkMissing,
    toolCalls,
    deniedToolCalls,
    stoppedAtLimit,
    allowedOnly: toolCalls > 0 && outsideAllowlistDenials === 0,
    checked: checkedSteps > 0,
    failed,
  };
}
