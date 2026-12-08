# S84 findings
- S12 §4: LintInput.TestIndex map[string][]string, empty before build (S12:29,97,396). NewSpecLintService(specRepository,intentRepository,researchRepository,rules,clock,logger) (S12:~134). guardLintSpecPath, guardLintRulesConfigured, classifyLintLoadError(artifact, err) (S12:146-153). ErrLoadingLintInput{Artifact,Cause} exit 1 (S12:178). R08 sets TestIndex empty non-nil.
- Struct fields live in spec_lint_service.go (not owned) => no new field; use a wrapper service + wrapped rules.
- lintrules.Rule: ID() Title() Check(LintInput) (S12:101-105); Check must be pure.
- S23 R17 (S23:34): index "not empty" and no id for a criterion => one L0-07 error. E34 (S23:282): empty TestIndex => no test check. D12 (S23:54).
- S47: NodeTestCoverPrefix = "L1:" (S47:130); test cover only for covering nodes with non-empty verify (S47 R02, D04); llm/agent/branch have no L1 (S46 R07). S47 §8 (S47:303) defers TestIndex.
- S39: GenerateNodeTests writes tests/nodes/<node id>.test.ts into the project store; NodeKindsWithTestFiles() = action transform check human trigger store wait map (S39:81).
- S46: BuildResult printed, not stored (S46:98); R22 records gate build_compiled approved then CompletePhase(build).
- S03: PhaseService.CurrentState() (*ProjectState, error); ProjectState.Gates []GateRecord, Phases map[ProjectPhase]PhaseRecord; PhaseStatusPassed/Stale; GateBuildCompiled, GateDecisionApproved.
- S05: SpecRepository.FindSpec(path) (fs.ErrNotExist when missing); WorkflowSpec.Nodes; SpecNode.ID, Kind, Covers, Verify.
- storage.FileStore: ReadFile WriteFile FileExists RootDirectory (internal/storage/file_store.go:15). No list method => check each expected path.
- testutil: FixedClock, DiscardLogger, FailingFileStore (all ops fail incl ReadFile); storage.NewMemoryFileStore.
## Revision 1 (coordinator: close Q01)
- S40: visible eval set = verify.eval_set else evals/<id>/cases.jsonl (project store) (S40 D01, R05, R06); EvalRepository.FindEvalCases / EvalCasesExist, *EvalDecodeError (S40 §4.1 ~184-200).
- S41: AgentTrajectorySource.CollectTrajectories(ctx, spec, node) []AgentTrajectory (InfraReason) (S41 §4 ~108); NewNoTrajectorySource() (S41 R20); S54 D14 NewEventLogTrajectorySource, current spec hash only.
- S43: EdgeTestFilePath(from,to) = tests/edges/<from>__<to>.test.ts (S43 §4.1 ~103); stale edge files ignored (S43 E28).
- S47 R02: matrix test cover id is L1:<node id> for any covering node with verify, so S84 keeps that id for all kinds (no new id format).
