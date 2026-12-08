# S54 brief · verify-ladder

## Task row (08-workflow.md:79)
| S54 | verify-ladder | REQ-C13, REQ-F07, REQ-F08 | deps S12, S21, S22, S23, S40–S44, S47, S48, S50, S52 | wave 7 | deep |
Owns: int/services/{verify_service,verify_ladder,verify_thresholds}*, int/requests/verify_request*, int/apperrors/verify_errors.go (also D16),
int/dtos/verify_dto.go, int/mappers/verify_mapper*, int/cli/verify_command*. Later: S62 (W8) adds --fix-budget to verify_command.go.

## SPEC-NOTES
Ladder L0 (S12+S22+S23) → L1 (S42+S40+S41) → L2 (S43) → L3 (S44) → L4 (S47+S48), each only after lower pass; thresholds with
sources; no unknown on mandatory; scoped re-verify from S52 plan; `forge verify [--layer] [--node] [--k] [--json]`; report (S21) +
HTML (S50); verify_thresholds gate; L0-only fast path for read-only low-blast workflows (PRD §18), defined precisely.
Also implement S41's AgentTrajectorySource (replacing NewNoTrajectorySource) from eval-run traces/events.

## REQ cards
- REQ-C13 (PRD §8 phase 4): ladder bottom-up; a layer starts only after the ones below pass.
- REQ-F07 (§10.2–10.3): L1 per node kind, L2 edges, L3 sim.
- REQ-F08 (§10.4): L4 traceability (unknown ≠ pass), holistic judge, acceptance sample.

## PRD facts
- 00-prd.md:401 "Layers run bottom-up, and a layer starts only after the ones before it pass." :404 runs L0–L4; fix loop (S62).
- :407 Verify gate "All thresholds met; no unknowns on mandatory checks". Out: reports/verify-*.json + HTML.
- :516 scoped re-verify: L1/L2 impacted nodes only; "L0, L3 and L4 always run in full".
- :594 L5 = production canary (not in verify). :596-601 §10.1 rules. :614 live read probe optional.
- :619 k default 5. :622 trajectory eval. :625 check mutation 100%. :634 unknown never pass. :646 pass|fail|error(infra), infra → retry, never fail/pass.
- :863 §18 risk: "Scale the ladder by risk: an L0-only fast path for read-only, low-blast workflows".

## Contracts (06-contracts)
- §1 :31 `forge verify [--layer L0..L4] [--node id] [--k n] [--json]` S54; gate verify_thresholds; exit 6 fail, 7 blocked.
- §2 :68 reports/verify-<UTC yyyy-mm-ddThh-mm>.json (S21 repo, S54 writes); :69 HTML by S50; :71 traceability.json S47; :75 evals/<node>/results.json.
- §3 exit codes 6 ErrVerificationFailed, 7 blocked, 9 dep, 10 cancelled.
- §5 S03 PhaseService StartPhase/RecordGate/CompletePhase/BlockPhase; GateRecord{Gate, Decision approved|rejected, DecidedBy user|verifier}.
- §5 S21 VerifyReport, LayerResult, AggregateVerdict(layers, mandatoryLayers); ReportRepository SaveReport/FindLatestReport.
- §5 later: VerifyService.Verify(ctx, models.VerifyRequest) (*models.VerifyReport, error) — S54 owns no models file → requests.VerifyRequest (like D15).
- S47 TraceabilityService.BuildMatrix(ctx); S48 HolisticJudgeService.JudgeWorkflow(ctx, simRunID) (LayerResult, error);
  S50 ReportRenderService.RenderHTML(report) ([]byte, error); S52 PlanReverify(diff, impact) models.ReverifyPlan;
  S44 Simulate(ctx, request) (LayerResult, runID, error); S42 RunNodeTests(ctx, nodeIDs); S43 RunEdgeTests(ctx);
  S40 EvaluateNode(ctx, nodeID, k); S41 EvaluateAgentNode(ctx, nodeID).
- S05 NodeVerify.Thresholds map[string]float64 (0..1), K int; node Effects none|read|write|external_write.

## Dependency names found (grep of written specs)
- S12: SpecLintService.LintSpec(specPath) (models.LintReport, error); returns report AND ErrLintFailed(6) on error findings; ErrLintRulesMisconfigured(1), ErrLintSpecNotFound(3), ErrInvalidInput(2).
- S21: models.CheckStatus*, Verdict*, LayerL0..L5, VerifyReport{SchemaVersion, Workflow, SpecHash, Verdict, MandatoryLayers, Layers, Cost ReportCost{BuildUSD, ProjectedRunUSDMonth}, CreatedAt, JudgeFellBack}; LayerResult{Status, Rules, Nodes, Edges, Simulation, Criteria, Notes, JudgeHumanAgreement}; NodeResult{ID, Kind, Status, Metrics, Failures}; CheckFailure{Assertion, Message, NodeID}; CurrentVerifyReportSchemaVersion=1. services CombineCheckStatuses, EffectiveLayerStatus, AggregateVerdict (table: none mandatory→blocked; any fail→fail; mand infra→error; mand unknown/skipped/missing→blocked; warn→pass_with_warnings). ReportRepository SaveReport(report) (path, err), FindLatestReport, FindReport(rel); ErrReportNotFound(3), ErrSavingReport(1). S21 D07: S54 chooses mandatory set.
- S05: SpecService.GetSpec(path), SpecHash(spec) (64 hex); NodeVerify.Thresholds, K; Effects consts; NodeKind consts; DefaultSpecPath "spec.yaml".
- S40: LLMEvalService.EvaluateNode(ctx, nodeID, k) applies thresholds itself (defaults schema_valid 1.0, rubric_pass 0.9, consistency_k<k> 0.8); metric "judge_fell_back" "true"/"false" in results.
- S41: TrajectoryEvalService.EvaluateAgentNode(ctx, nodeID); applies thresholds; AgentTrajectorySource{CollectTrajectories(ctx, spec *models.WorkflowSpec, node models.SpecNode) ([]AgentTrajectory, error)}; TrajectoryFromEvents(runID, caseID, events []adapters.Event) (AgentTrajectory, error); AgentTrajectory{RunID, CaseID, Steps, StopReason, FinalText, Outcome TrajectoryOutcome{Checked, Checks []OutcomeCheck{Assertion, Passed, Message}}, InfraReason}; NewTrajectoryEvalService(specService, intentRepository, source, judge, logger).
- S07: adapters.Event{At, RunID, Type, Data json.RawMessage, SchemaVersion}; repositories.EventRepository{AppendEvent, ListEvents() ([]adapters.Event, error)}.
- S42: RunNodeTests(ctx, nodeIDs) (LayerResult, error); S43: RunEdgeTests(ctx) (LayerResult, error), control-only → unknown; S43 §8 leaves "is L2 mandatory with no data edges" to S54.
- S47 (not written; .work cases): build matrix (all unknown) + score from L1/L3/judge evidence → L4 layer; only BuildMatrix(ctx) in contracts.
- S48 (not written): JudgeWorkflow(ctx, simRunID) (LayerResult, error). S50 (not written): RenderHTML(report) ([]byte, error); S50 writes HTML itself in `forge report`.
- S52 (not written): PlanReverify(diff, impact) models.ReverifyPlan (fields unknown).

## Design choices (to carry to cases/spec)
1. requests.VerifyRequest (not models.*; S54 owns no models; same move as D15).
2. --layer Lx = run ladder up to Lx; verdict scope = mandatory layers ≤ Lx; gate verify_thresholds only on a full, unfiltered run.
3. Mandatory: full = L0,L1,L2(only if data edges),L3,L4. No data edges → L2 skipped (S43 not called). Fast path → [L0], L1–L4 skipped.
4. Fast path precise: every node effects none|read; no agent node; no human node? ; intent has no irreversible actions; data_egress empty; trigger not webhook?
5. Progression: next layer runs only when every lower mandatory layer effective status pass|warn; else remaining layers absent (missing ⇒ blocked) with a note "not run: Lx is <status>".
6. Scoped: VerifyRequest.ScopedNodeIDs (S63 maps ReverifyPlan); L1 only those + carry-over from latest report (only pass/warn results carried; else re-run); L0/L2/L3/L4 full.
7. Trajectory source: NewEventLogTrajectorySource(eventRepository, specService): run ids `agent-eval-<12 hex spec hash>-<node>-<case>`; outcome from `outcome_check` events.
8. HTML via port VerifyHTMLWriter; failure → exit 1, gate not recorded, JSON kept.
9. Thresholds: S40/S41 own per-node threshold maths; S54 cross-checks every declared spec threshold has a metric (missing → unknown, "threshold_unmeasured") and value ≥ threshold (else fail), and every spec node has an L1 result (missing → unknown).
