# S39 self-review (spec-reviewer list + 05/06/08)
- Contracts: GenerateNodeTests(spec, out) ([]string, error) unchanged; NewTestGenerationService(templateFiles, logger) (…, error) new; assets.NodeTestTemplateFiles/NodeTestTemplateDirectory new; fixture layout tests/fixtures/<node>/{cases,mutants,recorded}/ (fills the S27 open point).
- Ownership: no apperrors/models owned → reuses S34 ErrRenderingTemplate/ErrWritingCompiledProject + ErrInvalidInput (D03). Goldens in an owned prefix dir (Q03).
- Sources: every D cites PRD lines, S26/S27/S34 R-ids or research R1–R3. Assert grammar and non-JSON fixture handling are Q01/Q02 (fail closed).
- Testability: TS behaviour is proven by real-node Go tests (T23–T30) that SKIP without node → NOT RUN; Go generator logic by unit + golden tests.
- Safety: live loaders never imported (R21, T22); fixture-only registry (D05); plan JSON via json.Marshal (E34).
- Risks: depends on S34 runtime behaviour details (runActionNode returns connector result; runHumanNode timed_out after timeout_ms via S27 checkApproval; store/wait/map rules in S34 §4.6). If S34's build differs, the generated tests fail loudly. That is the intended L1 signal, but it may need reconciling in S45/S46.
