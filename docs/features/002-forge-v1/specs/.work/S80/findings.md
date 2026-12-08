# S80 findings (code facts; code is spec-only so facts are from specs)
- SpecNode fields In/Uses/Effects/Model/DataEgress/Kind: specs/S05-workflow-spec.md:108-135 (kinds :80-82).
- L0-09: S23 R18/R19 (:35-36), D13 :55, D14 :56, egressReason :109 order llm, agent, external write, connector; host-only entries S23 Q02 :327.
- S38 DesignService interface specs/S38-design-variants.md:277-283; pick question 4.7 :374-383 (Question/QuestionOption); R18-R21 :36-39 (pick order gate, spec.yaml, complete); D08 lint-fail blocks pick; D13 pick order; R24 one service call; commands 4.9 :405+; DTOs; mapper; wiring S45 :656-662.
- Prompter port: S19 `Ask(question models.Question) (models.Answer, error)` (S19:124-126); Question/Answer :98-114.
- SpecRepository FindSpec(path) S05:197-203; SpecService.SpecHash S05:267.
- VariantRepository.VariantSpecPath S38 4.4; hash check at pick S38 R20.
- Decorator shape: S65 NewClaimCheckedDeployService (GAP-BRIEF).
- Exit codes 2,3,4,6,1: 06-contracts.md:99-107. NewErrInvalidInput(field, reason): internal/apperrors/validation_errors.go:12.
- 06-contracts.md:33: local-cron is the deploy target; compile targets typescript|n8n|agent-sdk (:27) are chosen after design.
