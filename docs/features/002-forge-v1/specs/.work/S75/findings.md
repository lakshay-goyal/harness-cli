# S75 findings (every fact path:line; specs are the contract for unbuilt code)

## Code that exists today (skeleton)
- internal/apperrors/project_errors.go:5-20 — typed error shape: struct, NewErr…, Error(), ExitCode(), ErrorCode().
- internal/apperrors/exit_codes.go:6-11 — exit code constants; :16-26 ExitCodeFor asks the error (ExitCoder), else 1.
- internal/requests/init_project_request.go:24 — Validate() shape every request copies.
- internal/validators/string_validators.go:19 RequireNotBlank, :27 RequireMaxLength, :35 RequireSimpleName.
- internal/cli/init_command.go:16-45 — command shape (RunE, Flags().StringVar).
- internal/cli/execute.go:48 — errors printed once on stderr; stdout stays machine output.

## S70 (A/B) — files S75 owns: bench_ab_request*, bench_ab_service*, bench_ab_command*
- specs/S70-ab-paired-runner.md:234 BenchABRequest; :248-253 Validate rules 1-5 (field names baseline/candidate/workers).
- :271 BenchABDependencies{BenchRunner, ScorecardService, ProcessRunner, ABResultRepository, RandomSource, Logger, CurrentTime}.
- :287-294 RunAB steps 1-7 (preflight → load → run id → pairs → RunBounded → verdict → save/return).
- :28 R05 arm options: Label `ab-baseline` / `ab-candidate`, Parallelism 1, one task per RunTasks call.
- :95-98 verdict constants (string field `Verdict`), :136 Reasons never nil, :130 Verdict string. models/ab_result.go NOT owned.
- :39 R21 RunTasks ErrInvalidInput → exit 2, no result saved.  :32 R15 save failure → ErrSavingABResult (1).
- :380 newBenchABCommand(service); :469-472 test fakes fakeBenchRunnerService etc. live in bench_ab_service_test.go.
- S71-wire-wave-9.md:66-67 builds BenchABDependencies with App.BenchRunnerService.

## S67 (runner) — file S75 owns: bench_runner_service*
- specs/S67-bench-runner.md:114-122 BenchRunOptions (models/bench_run.go, NOT owned), :121 Label.
- :19 R01 Label rule `^[a-z0-9][a-z0-9-]{0,39}$`; option guards write nothing.
- :32 R14 argv `[bin, "exec", "--json", "--persona", <p>, "--stop-after", "simulate", "--", <request>]`.
- :250 BuildBenchExecCommand in bench_isolation.go (NOT owned).
- :350-355 BenchRunnerService{LoadBenchTasks, RunBench, RunTasks}; :377 NewBenchRunnerService.
- :382-388 runOneBenchTask(ctx, run, task, options, binaryPath) in bench_runner_service.go; guards in bench_runner_service_guards.go.
- :152 BenchRun.Label is saved in run.json.  :285-291 exit 0,5,6,7,8,10 → completed; 1 → internal_error; 2,3,4 → harness_error.

## S72 (exec) — files S75 owns: exec_request*, exec_service*, exec_command*
- specs/S72-headless-exec.md:85-92 ExecRequest; :98-104 Validate rules 1-6.
- :243-254 ExecDependencies{PipelineService, PhaseService, EventLog, InputOpener, Redactor, RandomSource, Logger, CurrentTime}, NewExecService.
- :275-279 Exec steps (1)-(7). :24 R02 input failure → one failed result line, error unchanged. :25 R03 RunPipeline exactly once.
- :286 newExecCommand(execService). S73-wire-wave-10-closeout.md:61 builds ExecDependencies.

## S69 (pipeline) — S75 owns pipeline_steps* only (pipeline_service.go, models/pipeline.go NOT owned)
- specs/S69-pipeline-orchestrator.md:161-180 PipelineDependencies (:166 ResearchFacetService, :172 FixLoopService); :187 NewPipelineService(deps, settings).
- :28 R10 research step: StartPhase(research) → RunFacets → FindClaims → VerifyClaims (non-empty) → LoadOrAnalyzeGaps → DecideGaps.
- :30 R12 verify step: FixLoopService.VerifyUntilGreen(ctx, requests.VerifyRequest{}).
- :32-33 R14/R15 phase not passed after a step → paused (exit 5).  :47-50 D01 pipeline owns no phase rules.
- PipelineRequest (models/pipeline.go) has no field for an ablation; adding one is outside Owns.

## S54 / S62 / S30 / S37 / S66 / S07
- S54-verify-ladder.md:86-92 VerifyRequest{TopLayer, NodeID, K, Full, ScopedNodeIDs}; :28 R05 partial run touches no phase;
  :29 R06 layers L0..TopLayer in order; :59 D04 a partial run never approves verify_thresholds.
- S62-fix-loop.md:274-277 FixLoopService{VerifyUntilGreen, RunFixLoop}; :280-282 FixLoopRequest{Verify, MaxTries}.
- S30-research-facets.md:176-181 ResearchFacetService{RunFacets(ctx, intent) ([]Claim, error), ResetFacets() error}.
- S37-gap-analysis.md:22 R03 no verified claim → research blocked, ErrNoVerifiedClaims (7).
- S66-bench-scorecard.md:32 R11 verified needs verdict pass and L4 pass/warn; :57 D13 scoring writes no file; :83-92 Scorecard has no label.
- S07-core-adapter-contract.md:217-223 Event{At, RunID, Type, Data json.RawMessage, SchemaVersion}.
- S65-research-staleness.md:251 decorator precedent NewClaimCheckedDeployService(inner, recheck).

## Program docs
- 05-architecture.md:123 §8.1 fail closed.  06-contracts.md:96-109 §3 exit codes (2 input, 6 check incl. A/B ship rule, 1 bug).
- 06-contracts.md:42 `forge bench ab` exit 6 if it must not ship; :44 `forge exec` flags.

## Revision 2 facts
- S37-gap-analysis.md:76-83 GapService{AnalyzeGaps, LoadOrAnalyzeGaps(ctx, refresh) (GapAnalysis, error), DecideGaps(prompter)}; :86-91 GapAnalysis;
  :94-101 GapDependencies{PhaseService, IntentService, ResearchRepository, ProfileService, CoreAdapter, EventSink}; :110 NewGapService(deps, settings, logger, clock);
  :42 R23 zero gaps pass with note `no gaps`.
- S38-design-variants.md:21 R03 missing reference/gaps = none recorded; :36 R18 pickable = lint passed; :56 D08 lint error → not pickable;
  :296 DesignServiceDependencies.SpecLintService; :308 NewDesignService(deps); :318 loadDesignInputs in design_service_inputs.go.
- S12-lint-engine-graph-rules.md:90-105 LintInput (no ablation field) and Rule interface; :137-144 NewSpecLintService(…, rules, …).
- S23-lint-policy-rules.md:29 R12 L0-06 errors; :91-95 NewRateLimitClaimRule; :150-160 messages. S28-wire-wave-3.md:20,103 rule list passed at wiring.
- S54-verify-ladder.md:133-153 VerifyDependencies (LintService, TraceabilityService, EventRepository, PhaseService); :156 NewVerifyService (error);
  §4.3 :163-227 MandatoryVerifyLayers(topLayer, fastPath, dataEdges) in verify_thresholds.go, ladder order inside RunVerification in verify_service.go (not owned).
- S21-verification-report-model.md:32 R12 mandatory skipped → blocked; :111 VerifyReport.MandatoryLayers.
- S47-l4-traceability.md:28-32 R08–R12 gap checks, R12 note counted warn; :160-173 TraceabilityOutcome, NewTraceabilityService positional args.
- S66-bench-scorecard.md:83-92 Scorecard, :102-125 ScorecardTask, :128-145 ScorecardHeadline, :211-217 ScoreRunRequest; §4.2 IsForgeVerified, BuildScorecardHeadline.
- S62-fix-loop.md:293-299 FixLoopDependencies.VerifyService; :312 NewFixLoopService(deps, settings) (error).
- S07-core-adapter-contract.md:37 R16 unknown type refused; :213-214 EventTypes twelve; :540 T03 expects twelve, outcome_check last (test file not owned).
- S03 (06-contracts.md §5) GateRecord.DecidedBy user|verifier; S03-phase-state-machine.md:41 R20 AppendAudit any non-blank kind; :75 D22 other specs add kinds.
