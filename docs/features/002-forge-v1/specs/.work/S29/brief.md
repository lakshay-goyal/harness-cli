# S29 brief · intake-interviewer

## Task row (08-workflow.md)
| S29 | intake-interviewer | REQ-F01, REQ-SAFE01 | depends on S03, S04, S07, S08, S14, S19, S24, S25 | wave 4 | deep |
Owns: `int/services/intake_*`, `int/requests/intake_request*`, `int/assets/schemas/{intake_questions,criterion_rewrite}.schema.json`,
`int/assets/intake_schema_assets.go`, `int/apperrors/intake_errors.go`, `int/dtos/intake_dto.go`, `int/mappers/intake_mapper*`,
`int/cli/{intake,intent_sign}_command*`, plus `docs/features/002-forge-v1/built/S29-intake-interviewer.md`.

## Assignment (from orchestrator)
IntakeService: policy check first (S24, refusal exit 8), recipe match (S14), slot engine (S25) loop: interviewer profile (S08)
proposes typed questions as strict structured output (schema asset), Prompter (S19) asks, answers fill slots, criteria tightened by an
LLM rewrite until testable, stop at ambiguity 0, budget, or "use defaults"; writes intent.yaml (S04);
`forge intake "<goal>" [--answers file] [--use-defaults]`; `forge intent sign` records content hash signature and gate intent_signed
through PhaseService (S03); refuses to sign while any criterion is untestable or any required slot is open (exit 5).
Question budget and stop rules from PRD §8 phase 0. All LLM calls through CoreAdapter (tests use a scripted/fake adapter).

## Requirement cards
- REQ-F01 (§7.1, §8 phase 0): interactive intake ends in a valid, user-signed intent.yaml in which every success criterion is testable.
  Build: intent model + schema; slot checklist + ambiguity score; typed interview; criterion tightening; sign gate. Keep: scripted-core interview tests.
- REQ-SAFE01 (§14): refuse spam, platform manipulation, ToS-forbidden scraping; offer permitted alternatives. Classifier at intake; exit 8.

## Related answers / decisions
- Q01 / D01: YAML only in repositories (intent.yaml via S04 repository).
- D04/D05: parallel safety; command constructors receive service interfaces.
- D06: no goroutines here. D08: interviewer model claude-opus-5-5. D11 research. D12 SDK names from docs.

## Contracts I own or depend on (06-contracts.md)
- §1: `forge intake "<goal>" [--answers file] [--use-defaults]` (S29, ends at intent draft); `forge intent sign` (S29, gate intent_signed).
- §2: `intent.yaml` YAML IntentContract, S04 repo, S29 writes via intake.
- §3: exit codes 0–10 (5 gate, 8 policy refused, 9 dependency, 10 cancelled).
- §5 S03 PhaseService (CurrentState, StartPhase, RecordGate, CompletePhase, BlockPhase, AppendAudit), GateRecord, gate per phase intake→intent_signed.
- §5 S04 IntentContract, SuccessCriterion{ID, Text, Check, Rubric}, Assumption{Slot, Value, Assumed}, IntentSignature{SignedBy, SignedAt, ContentHash sha256 of canonical intent without Signature}, IntentRepository, IntentService{GetIntent, ValidateIntent}.
- §5 S07 CoreAdapter.Run(ctx, AgentRunRequest, EventSink), AgentRunRequest fields, AgentRunResult{StructuredOutputJSON, StopReason}, Event types question|answer, EventSink.
- §5 S08 AgentProfile, ProfileRepository.FindProfile(name).
- §5 S14 Recipe, RecipeSlot, RecipeRepository.FindRecipe, RecipeService.MatchRecipe(goal) (*RecipeSummary, error), PinRecipe(id, version).
- §5 S19 Question, Answer, Prompter.Ask; cli.NewTerminalPrompter(in, out); adapters.NewAnswerFilePrompter(path).
- §5 S24 PolicyVerdict, UsePolicyService.ClassifyRequest(ctx, goal).
- §5 S25 SlotState, SlotEngine{OpenSlots, AmbiguityScore, NextQuestions, ApplyAnswer, UntestableCriteria}.
- §5 later services: `IntakeService` key methods `RunIntake(ctx, request, prompter) (*models.IntentContract, error)`; `SignIntent() error`.
- 05 §3.3/§3.4: wiring by wire-wave-4 (S36); commands take service interfaces. 05 §8: fail closed, untrusted text is data.
