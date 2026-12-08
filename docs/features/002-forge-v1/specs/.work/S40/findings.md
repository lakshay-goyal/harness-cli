# S40 findings (existing code + written dependency specs)
## Code today
- internal/apperrors/validation_errors.go:6-21 — ErrInvalidInput{Field, Reason}, exit 2, code invalid_input (reused for k).
- internal/apperrors/project_errors.go:40-55 — wrapped error shape (Err field, Unwrap, ExitCode, ErrorCode) copied by eval errors.
- internal/apperrors/error_interfaces.go:10,16 — ExitCoder / ErrorCoder; exit_codes.go:16 ExitCodeFor uses them (errors outside apperrors still work).
- internal/repositories/project_repository.go:36-57 — JSON MarshalIndent + WriteFile; FindX returns raw fs.ErrNotExist; copied by eval_repository.
- internal/services/project_service.go:31-50 — struct of deps + New<Thing> factory with logger and currentTime; copied.
- internal/storage/file_store.go:15-21 — FileStore ReadFile/WriteFile/FileExists/RootDirectory (S02 adds AppendFile, ListFiles, DeleteFile).
## Dependency specs (§4 names)
- S05 §4: SpecNode{ID, Kind, Prompt, In, Out{Schema}, Covers, Verify}; NodeVerify{Evals `eval_set`, Rubric, Thresholds, K};
  JSONSchemaSubset{Type, Properties, Required, Items, Enum, Format, MinLength, MaxLength}; SpecService.GetSpec("") → ErrSpecNotFound(3)/ErrLoadingSpec(1); DefaultSpecPath.
- S05 testdata x_posting_valid.yaml:40-52 — draft llm node, thresholds schema_valid 1.0 / rubric_pass 0.9 / consistency_k5 0.8, k 5, eval_set tests/evals/draft.jsonl.
- S06 §4: Claim.AppliesTo holds node ids (S06 example line 238-239 `"applies_to":["draft"]`); Status verified; ResearchRepository.FindClaims (missing file → empty).
- S04 §4: IntentContract{Goal, Constraints, SuccessCriteria{ID, Text, Check, Rubric}}; IntentRepository.FindIntent (fs.ErrNotExist when missing).
- S07 §4.1-4.3: CoreAdapter.Run(ctx, AgentRunRequest, sink); AgentRunResult{StructuredOutputJSON, StopReason, Usage}; JudgeAdapter, JudgeRequest{RunID, RubricText, MaterialsJSON, OutputSchemaJSON, Model}, JudgeResult{VerdictJSON, ModelFamily, FellBack, Usage}; ErrCoreUpstream.
- S18 §4: judge RunID pattern ^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$; ErrJudgeUnavailable, ErrNoJudgeAvailable, ErrJudgeFailed, ErrJudgeTimedOut, ErrJudgeVerdictInvalid (all exit 9), ErrPreparingJudge (1); fallback FellBack=true.
- S08 §4.4: ProfileVerifier claude-sonnet-5-5 readonly; builder read_denylist includes `evals/**`, `.forge/judge/**`.
- S21 §4: NodeResult{ID, Kind, Status, Metrics map[string]string, Failures []CheckFailure{Assertion, Message, NodeID}}; CheckStatus consts; services.CombineCheckStatuses (fail > error_infra > unknown > warn > pass).
- S21 report example: draft metrics consistency_k5 "0.86", rubric_pass "0.92", schema_valid "1.0".
- S26 (REFINEMENTS): TS errors LlmConfigurationError, LlmRequestError, LlmOutputError; fixture LLM client.
- 06-contracts §5 S34: NodeRunner{Run, CheckVersion}; NodeRunRequest{Directory, Arguments, Environment, Timeout}; NodeRunResult{ExitCode, Stdout, Stderr, Duration}. §7: `src/main.ts --eval-node <id> --case <file>`. S34 spec not yet written.
- S02 (REFINEMENTS): DeleteFile, AppendFile, ListFiles; Config.ProjectDirectory; RunBounded.
