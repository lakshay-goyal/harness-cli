# S54 findings (code + written specs)

## Code today (skeleton)
- internal/apperrors/error_interfaces.go:10 ExitCoder{ExitCode() int}; :16 ErrorCoder{ErrorCode() string}.
- internal/apperrors/exit_codes.go:16 ExitCodeFor(err) uses errors.As on ExitCoder, plain error → 1 (:26). Codes 5–10 added by S02.
- internal/apperrors/project_errors.go:5-20 error shape: struct + NewErrXxx + Error() + ExitCode() + ErrorCode().
- internal/apperrors/validation_errors.go:12 NewErrInvalidInput(field, reason) exit 2 (:20).
- internal/requests/init_project_request.go:18 request struct; :24 Validate() with validators.RequireNotBlank (:25).
- internal/validators/string_validators.go:19 RequireNotBlank, :27 RequireMaxLength, :35 RequireSimpleName.
- internal/services/project_service.go:39 NewProjectService; :52 InitProject; :60 logger.Error on failure; :64 logger.Info.
- internal/services/project_service_guards.go:6,:19 guards as private methods.
- internal/mappers/project_mapper.go:31 ToProjectStatusDTO(state) dtos.ProjectStatusDTO.
- internal/cli/init_command.go:16 constructor (S02 changes to take services); :23 RunE; :40 prints to command.OutOrStdout(); :45 flags.
- internal/cli/execute.go:48 printErrorAndGetExitCode — prints the error once, exits with ExitCodeFor.
- internal/testutil/testutil.go:17 FixedClock(); :22 DiscardLogger(); :34-43 FailingFileStore.

## Written specs this one calls (§4 names)
- S03 PhaseService{CurrentState, StartPhase, RecordGate, CompletePhase, BlockPhase, AddBuildCost, AppendAudit}; GateVerifyThresholds; ProjectState.BuildCostUSD (06-contracts §5 S03).
- S05 SpecService.GetSpec(path), SpecHash(spec); models.DefaultSpecPath; NodeKind*/NodeEffect* consts; SpecNode.In, Effects, Verify.Thresholds/K.
- S04 IntentRepository / IntentContract{IrreversibleActions, RegulatedDomain, SuccessCriteria}.
- S12 SpecLintService.LintSpec(path) (LintReport, error) — report + ErrLintFailed(6).
- S21 report model, CombineCheckStatuses, EffectiveLayerStatus, AggregateVerdict, ReportRepository.SaveReport/FindLatestReport.
- S22 CostService.ProjectMonthlyCost(spec, intent) (CostProjection{TotalUSDPerMonth}, error).
- S40 LLMEvalService.EvaluateNode(ctx, id, k); S41 TrajectoryEvalService.EvaluateAgentNode(ctx, id), AgentTrajectorySource, TrajectoryFromEvents.
- S42 L1RunnerService.RunNodeTests(ctx, ids); S43 EdgeTestService.RunEdgeTests(ctx).
- S44 SimulationService.Simulate(ctx, requests.SimulateRequest{Window, Faults, Seed}) (LayerResult, runID, error); errors: NotBuilt 5,
  Misconfigured 2, Cancelled 10, Preparing/Saving 1; run-time problems already error_infra inside the layer (S44 D02); L3 Criteria per
  simulated-clock criterion; verify's L3 run updates sim/latest.json (S44 R28). DefaultSimulationWindow "7d".
- S47 TraceabilityService.ScoreMatrix(ctx, TraceabilityEvidence{NodeTests, Simulation, Judge *LayerResult}) (TraceabilityOutcome{Matrix, GapChecks, Layer}, error).
- S48 (not written) HolisticJudgeService.JudgeWorkflow(ctx, simRunID) (LayerResult, error) — 06-contracts §5.
- S50 (not written) ReportRenderService.RenderHTML(report) ([]byte, error) — 06-contracts §5.
- S52 (not written) PlanReverify → models.ReverifyPlan (fields unknown) — S54 takes ScopedNodeIDs instead.
- S07 adapters.Event{At, RunID, Type, Data, SchemaVersion}; repositories.EventRepository.ListEvents().
