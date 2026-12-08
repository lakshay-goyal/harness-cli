# S64 brief
Row (08-workflow.md:89): S64 · adopt-existing · REQ-F15 · depends S05, S07, S54, S57 · wave 8 · standard ·
Owns `int/services/{adopt_service,n8n_importer,script_inference}*`, `int/cli/adopt_command*`, `int/apperrors/adopt_errors.go`, `int/services/testdata/adopt/**`.
REQ-F15 (02-requirements.md:29, PRD §13 command table 00-prd.md:793, F15 Could :832): `forge adopt ./existing-workflow` imports an n8n JSON file or a script, infers a spec and verifies it.
SPEC-NOTES S64: n8n JSON import (reverse of S57 mapping) or script → LLM-inferred spec (strict schema), inferred fields marked assumed, then L0 + verify ladder; report unmapped parts.
Contracts: §1 `forge adopt <path>` S64; S05 SpecRepository/SpecService.CheckSpec; S04 IntentRepository, IntentService.CheckIntent, Assumption{Slot, Value, Assumed}; S54 VerifyService.RunVerification(VerifyRequest{TopLayer}); S57 N8nWorkflow/N8nNode/N8nConnection, N8nNodeTypeCatalog, assets.N8nNodeTypesJSON, mapping table §4.4 ("S64 reuses this asset and the §4.4 table for the reverse mapping"); S07 CoreAdapter; S08 ProfileService; S13 RedactText; S03 PhaseService.
