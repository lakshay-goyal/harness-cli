// agent_sdk_proof.ts — the optional proof hook of the Agent SDK Node engine: it turns proof mode on and off for
// Agent SDK steps, runs the real guard probe and reports framework steps and guard facts to main.ts.
import { agentProofFacts, beginAgentProofRun, configureAgentProof, markAgentProofFailed, markAgentSdkMissing, recordAgentStep } from "./agent_proof.ts";
import type { AgentProofFacts } from "./agent_proof.ts";
import { loadAgentSdk } from "./sdk_loader.ts";
import { runProofGuardProbe } from "./run_agent.ts";

export interface ProofProbeContext {
  projectDirectory: string;
  stateDirectory: string;
  now: () => Date;
}

export interface AgentProofHook {
  beginRun(): void;
  finishRun(): AgentProofFacts;
  facts(): AgentProofFacts;
  failRun(): void;
  probe(context: ProofProbeContext): Promise<void>;
}

export function createProofAgentHook(proofCase: Record<string, unknown>): AgentProofHook {
  const answers = typeof proofCase.answers === "object" && proofCase.answers !== null ? proofCase.answers as Record<string, unknown> : {};
  configureAgentProof(answers, true);
  return {
    beginRun: () => beginAgentProofRun(),
    finishRun: () => agentProofFacts(),
    facts: () => agentProofFacts(),
    failRun: () => markAgentProofFailed(),
    probe: async (context) => {
      const before = agentProofFacts();
      if (before.sdkMissing || before.frameworkSteps <= 0 || before.failed) {
        return;
      }
      beginAgentProofRun();
      try {
        const result = await runProofGuardProbe({
          projectDirectory: context.projectDirectory,
          stateDirectory: context.stateDirectory,
          now: context.now,
          loadSdk: loadAgentSdk,
          runId: "proof-guard-probe",
        });
        const probeStoppedAtLimit = result.summary.abort_reason === "step_cap" && result.summary.tool_calls > 0;
        if (!probeStoppedAtLimit) {
          return;
        }
        recordAgentStep({ summary: result.summary }, ["read"], 1, {
          succeeded: true,
          outsideAllowlistDenials: result.outsideAllowlistDenials,
        });
      } catch (error) {
        if (error instanceof Error && error.message.includes("is not installed")) {
          markAgentSdkMissing();
        }
      }
    },
  };
}
