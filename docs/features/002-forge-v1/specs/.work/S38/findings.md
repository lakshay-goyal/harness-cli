# S38 findings (code today + dependency specs §4)
Code (current repo, before wave 1–4 merge):
- internal/cli/init_command.go:16-46 reference command: request → Validate → one service call → mapper → Fprintf(command.OutOrStdout()). S02 changes ctor to take services.ProjectService.
- internal/services/project_service.go:24-50 interface + unexported struct + New… ctor taking deps, logger, currentTime func() time.Time.
- internal/services/project_service_guards.go:6,19 guards as methods on the service.
- internal/apperrors/project_errors.go:6-73 typed errors: struct, NewErr…, Error, Unwrap (wrapping), ExitCode, ErrorCode.
- internal/apperrors/validation_errors.go:6-21 ErrInvalidInput{field, reason} exit 2.
- internal/repositories/project_repository.go:18-65 repo interface over storage.FileStore; JSON MarshalIndent; StorageLocation.
- internal/mappers/project_mapper.go:31 ToProjectStatusDTO(model) → DTO; internal/dtos/project_status_dto.go.
- internal/testutil/testutil.go:17 FixedClock, :22 DiscardLogger, :34-43 FailingFileStore (ErrDiskFull).
- internal/cli/execute.go:48 printErrorAndGetExitCode prints once, uses ExitCode().
Dependency names (from specs §4):
- S03 S03-phase-state-machine.md:89 PhaseDesign, :110 GateVariantPicked, :118 GateDecisionApproved, :183 AuditKindGateDecision; :290-292 ErrPhaseOutOfOrder/ErrGateNotApproved/ErrPhaseNotRunning exit 5; RecordGate needs phase running (R13).
- S05 S05-workflow-spec.md:198-201 SaveSpec/StorageLocation; :264-265 ValidateSpec, CheckSpec(spec) []SpecValidationProblem; SpecHash 64 hex (REFINEMENTS S05); schema is 2020-12 (:35 R18).
- S07 S07-core-adapter-contract.md:92-132 CoreAdapter Run/Fork, AgentRunRequest (OutputSchemaJSON json.RawMessage, ResumeSessionID), AgentRunResult (StructuredOutputJSON, Usage.CostUSD, StopReason); :85-89 StopReason consts; :430 ErrCoreUpstream exit 9; :34 scripted Fork returns <id>-fork-<n>; :444-455 testutil RecordingEventSink.
- S08 S08-agent-profiles-tool-gate.md:84 ProfileArchitect="architect"; :112-125 AgentProfile fields; :326-328 GetProfile, GetSystemPrompt; D05 architect write allowlist .forge/spec.yaml, .forge/variants/**.
- S12 S12-lint-engine-graph-rules.md:80-85 LintReport{SpecPath, Findings, RulesRun, Passed}; :103 Rule.Title(); :134-135 LintSpec(specPath); R02 report + ErrLintFailed(6); R04 path relative/no ".."; D09 callers errors.As.
- S19 S19-terminal-prompter.md:137 ErrPromptInputClosed(10); :206-210 NewTerminalPrompter(in,out); :275 adapters.NewAnswerFilePrompter(path). S29 S29-intake-interviewer.md:21 command picks prompter by --answers.
- S22 S22-cost-projection-pricing.md:105 CostProjection{RunsPerMonth,…}; :159-161 CostService; :226-236 ErrCostNotProjectable(2) for webhook/manual etc → cost unknown; ErrUnknownModelPrice(2).
- S32 S32-spec-reviewer-subagent.md:50-88 SpecReview{…Verdict pass|fix, Findings{ID,Severity block|major|minor,Node,Problem,Fix}, CostUSD}; :102 ReviewSpec(ctx, specPath).
- S33 S33-design-scoring.md:60-115 DesignScore{Total, Weights, Criteria[]{Criterion,Weight,Points,Score,WeightedScore,Measured,Notes}, CostKnown, MonthlyCostUSD, ApprovalsKnown, ApprovalsPerWeek, OneTimeApprovals,…}; :119-121 ScoreVariant(spec,intent,claims,*CostProjection) no error.
- S06 S06-research-artifacts.md:207-216 ResearchRepository FindClaims/FindReference/FindGaps; missing reference/gaps → fs.ErrNotExist, missing claims → empty.
- S04 S04-intent-contract.md:222 IntentRepository.FindIntent (fs.ErrNotExist when missing).
- 08-workflow.md:75 S52 owns int/models/spec_diff.go (wave 6) → S38 cannot use models.SpecDiff.
- 06-contracts.md:55 variants files; :355 DesignService methods.
