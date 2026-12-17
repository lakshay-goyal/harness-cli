// agent_sdk_proof.ts — the optional proof hook of the Agent SDK Node engine: it turns proof mode on and off for
// Agent SDK steps and reports framework steps and guard facts to main.ts.
import { agentProofFacts, beginAgentProofRun, configureAgentProof } from "./agent_proof.ts";

export interface AgentProofHook {
  beginRun(): void;
  finishRun(): { frameworkSteps: number; sdkMissing: boolean; toolCalls: number; deniedToolCalls: number; stoppedAtLimit: boolean; allowedOnly: boolean };
  facts(): { frameworkSteps: number; sdkMissing: boolean; toolCalls: number; deniedToolCalls: number; stoppedAtLimit: boolean; allowedOnly: boolean };
}

export function createProofAgentHook(proofCase: Record<string, unknown>): AgentProofHook {
  const answers = typeof proofCase.answers === "object" && proofCase.answers !== null ? proofCase.answers as Record<string, unknown> : {};
  configureAgentProof(answers, true);
  return {
    beginRun: () => beginAgentProofRun(),
    finishRun: () => agentProofFacts(),
    facts: () => agentProofFacts(),
  };
}
