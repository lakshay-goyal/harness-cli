# S42 self-review (spec-reviewer list + 05/06/08)
- Contradictions: none found. Uses 06-contracts names unchanged (L1RunnerService.RunNodeTests, NodeRunner/NodeRunRequest/NodeRunResult, LayerResult/NodeResult/CheckFailure, RunBounded, SpecService.GetSpec). Concurrency only via RunBounded (05 §6).
- Invented decisions: worker limit, timeout, caps → named defaults with Q01/Q02; syntax error = error_infra → Q04; cancel error → Q03. Infra marker sourced to 05 §8.1.
- EARS/testable: R01–R23 each have a row; error paths T03, T06–T12, T14, T18–T20, T24.
- Repo rules: no apperrors owned → only existing ErrInvalidInput + pass-through (D08). FileStore use in services justified (D12, fixed in this pass). No sync in fakes (read-only fake for parallel test). Files all match Owns `l1_runner_service*` / `node_test_report_parser*`.
- Parallel safety: S43 (same wave) gets no compile dependency on S42; it declares its own interface; wiring S45 connects them.
- Fixed: added D12 (major: service touching storage without justification). Re-ran check: ok.
- Risk: S34 not yet written; NodeRunner timeout semantics assumed (Q05). Node 22 JUnit lacks `file`; design never uses it.
