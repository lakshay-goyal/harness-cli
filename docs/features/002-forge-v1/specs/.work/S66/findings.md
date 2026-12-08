# S66 findings
## Code today
- internal/repositories/project_repository.go:18 interface; :46 FindProjectState; :60 ProjectStateExists.
- internal/services/project_service.go:24/:39/:52 service shape; internal/cli/init_command.go:16 command shape.
- internal/apperrors/validation_errors.go:12 NewErrInvalidInput(field, reason) exit 2; :17 message `invalid <field>: <reason>`.
- internal/cli/execute.go:48 single error print; bare Cobra arg errors → ExitCodeFor → 1, so arg checks return ErrInvalidInput.
- internal/models/project_state.go:10 schema-version const pattern; internal/testutil/testutil.go:14 FixedTime, :22 DiscardLogger.
## Dependency contracts
- S59 §4.1: BenchTask{ID, Request, Category, Difficulty, Feasibility, MustCatchGaps []BenchGap{ID, Text, Keywords}, StateOracle{Window, Checks []{ID, Description, Connector, Operation, Rule}}, Persona *Persona}; Persona.HiddenRequirements []{ID, Text, …, Recall{Fields, ContainsAny}}; PersonaRecallFields; recall = lower-cased canonical JSON of a listed intent field contains a listed phrase; BenchGap keywords any case. §4.3 BenchTaskRepository{ListTaskIDs, FindTask (missing → fs.ErrNotExist), FindPersona}; NewBenchTaskRepository(fs.FS, root); BenchTaskFileError. §4.2 assets.BenchTaskFiles, BenchTaskDirectory.
- S21: VerifyReport{Verdict pass|pass_with_warnings|fail|blocked|error, Layers map L0..L5 LayerResult{Status}}; FindLatestReport → fs.ErrNotExist when none.
- S44 §4.3/4.5: SimulationRepository.FindLatestRun() (none → fs.ErrNotExist), FindOutputs(runID) → SimulationOutputs{Ledger []LedgerEntry{At, Connector, Operation…}}; SimulationRun{Window, Start, End, TimeZone, Layer}; ParseLedgerRules(text) ([]LedgerRule, bool); EvaluateLedgerRules(rules, entries, SimulationWindow{Start, End, Location}) LedgerRuleOutcome{Status, Observed, Message}.
- S07: EventRepository.ListEvents() file order, missing → empty; Event{At, RunID, Type, Data}; EventTypeQuestion; ErrLoadingEvents.
- S38: VariantRecord{Letter, Attempts (1, or 2 after repair)}, VariantLint{Passed}; VariantRepository.FindVariantRecord/FindVariantLint(letter).
- S06: FindGaps → fs.ErrNotExist when missing; Gap{ID, Severity, RequestSays, PracticeSays}; FindClaims (missing → empty), ClaimStatusVerified.
- S04: IntentRepository.FindIntent() fs.ErrNotExist when missing. S03: ProjectState{Phases map[phase]PhaseRecord{Status}, BuildCostUSD}; PhaseStatusRunning.
- S31: QuoteVerifierService.CheckClaim(ctx, claim) (ClaimCheck{Sources []SourceCheck{Outcome}}, error); SourceOutcomeSupported.
