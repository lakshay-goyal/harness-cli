# S24 brief · use-policy-classifier

## Task row (08-workflow.md)
| S24 | use-policy-classifier | REQ-SAFE01, REQ-SAFE02 | S04, S07 | 3 | deep | `int/models/policy.go`, `int/assets/policy/*`, `int/assets/policy_assets.go`, `int/services/use_policy_*`, `int/apperrors/policy_errors.go` |
Plus `docs/features/002-forge-v1/built/S24-use-policy-classifier.md`.

## Requirement cards (02-requirements.md)
- REQ-SAFE01 · PRD §14 use policy · Refuse spam, platform manipulation, and ToS-forbidden scraping; offer permitted alternatives · Use-policy classifier at intake (deterministic rules + LLM), ToS gaps are *must* · Refusal test per category; exit 8 · S24, S29
- REQ-SAFE02 · PRD §14 · Regulated domains (health, finance, legal) force autonomy L1 · Classifier flag + intent guard · Guard test · S24

## PRD (00-prd.md §14, §18 risks, §2 non-goals)
- "Refuse workflows whose purpose is spam: unsolicited bulk messaging without consent, purchased lists, or evading spam filters."
- "Refuse platform manipulation: fake engagement, sockpuppet networks, or evading rate limits and bans."
- "Refuse scraping that a platform's terms forbid. Offer permitted alternatives instead."
- "Flag regulated domains (health, finance, legal advice in outputs) and require L1 autonomy for them."
- §18 risk "Misuse for spam or manipulation | High | Use policy (§14); intent classification at intake; ToS gaps are must".
- §12 job-search example: LinkedIn terms prohibit scraping → prefer official APIs, RSS or email job alerts, ATS feeds.

## Answers / decisions
- decisions.md D07 (lazy live clients), D08 default models: helper calls (classification) `claude-haiku-5-5`.
- decisions.md D12 SDK names never guessed (not needed here: Go never imports SDK types).
- 05-architecture.md §4: helper model `claude-haiku-5-5` for classification. §8.1 fail closed; §8.2 untrusted text is data.
- 05-architecture.md §1: services call adapters through interfaces; adapters never log.

## Contracts I own / depend on (06-contracts.md)
- §3 exit code 8 `ExitCodePolicyRefused` → `ErrRequestRefused`; 9 `ExitCodeDependencyUnavailable`.
- §5 S24:
  `type PolicyVerdict struct { Decision string /*allow|refuse|allow_with_conditions*/; Category string; Reasons []string; Alternatives []string; ForcedAutonomy string; RegulatedDomain string }`
  `type UsePolicyService interface { ClassifyRequest(ctx context.Context, goal string) (models.PolicyVerdict, error) }`
- §5 S04: `IntentContract{… Autonomy AutonomyLevel /*L0..L3*/; RegulatedDomain string …}`.
- §5 S07: `CoreAdapter.Run(ctx, AgentRunRequest, EventSink) (AgentRunResult, error)`; `AgentRunRequest{RunID, ProfileName, SystemPrompt, Prompt, Model, AllowedTools, WriteAllowlist, MaxTurns, TokenBudget, OutputSchemaJSON, ResumeSessionID, WorkingDirectory}`; `AgentRunResult{SessionID, FinalText, StructuredOutputJSON, Usage, StopReason}`; `EventSink.Emit`.
- §4 env `FORGE_HELPER_MODEL` default `claude-haiku-5-5` (S07 owns config).
- §5 later services: S29 `IntakeService.RunIntake` is the caller.
