# S04 brief · intent-contract

Task row (08-workflow.md:27): S04 | intent-contract | REQ-F01, REQ-SAFE07 | depends S02 | wave 1 | deep |
Owns: internal/models/{intent_contract,validation_problem}.go, internal/repositories/intent_repository*,
internal/services/intent_*, internal/apperrors/intent_errors.go, internal/assets/schemas/intent.schema.json,
internal/assets/intent_schema_assets.go, internal/dtos/intent_dto.go, internal/mappers/intent_mapper*,
internal/cli/intent_command*, internal/testutil/intent_fakes.go

Cards (02-requirements.md):
- REQ-F01 (§7.1, §8 phase 0): intake ends in a valid, user-signed intent.yaml; every criterion testable. S04 part: intent model + schema + validation.
- REQ-SAFE07 (§14): autonomy L0–L3; L3 not allowed for irreversible financial actions in v1. S04 part: intent validation (S23 lint L0-04, S51 canary do the rest).

SPEC-NOTES S04: §7.1 job-search example round-trips; YAML repo; JSON Schema asset; semantic validation (known check type,
judge needs rubric, unique SC ids; autonomy L0–L3; L3 forbidden with irreversible financial outputs; canary_runs required
for L2); canonical content hash used for signing (signing is S29); `forge intent show|validate`.

Contracts: 06-contracts §1 `forge intent show [--json]` · `forge intent validate`; §2 `intent.yaml` YAML IntentContract;
§3 exit 3 ErrIntentNotFound; §5 S04 block (IntentContract, IntentTrigger, SuccessCriterion, Assumption, IntentSignature,
IntentRepository, IntentService, models.ValidationProblem{Path, Message}, assets.IntentSchemaJSON); §8 ids `SC1…`.
Decisions: D01 yaml.v3 only in repositories (S02 adds it to go.mod); D04 parallel safety; D05 command constructors take services.
Later readers: S24 (RegulatedDomain, Autonomy, CheckIntentAutonomy), S25 (§4.4 field table: Goal, OwnerTimezone,
Trigger.Type/Every/Cron, Autonomy, CanaryRuns, Constraints, Assumptions upsert by slot), S29 (sign: sets Signature with
the S04 hash), S22/S23/S47/S48/S51 read the intent.
