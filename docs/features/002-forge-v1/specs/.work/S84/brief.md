# S84 brief
Row: S84 · lint-test-index · REQ-F05 · depends S12,S23,S39,S46,S47 · wave 12 · standard · Owns `int/services/{spec_lint_service_inputs,lint_test_index}*`.
REQ-F05 (02-requirements.md:21): "after build, L0-07 checks real test ids, not only verify blocks". PRD §10.1 :604.
GAP-BRIEF S84: fill TestIndex after build from S39/S46/S47; before build stays empty; missing/unreadable source must not silently pass.
Decisions: D27 (coverage audit), D28 (may change earlier files only if Owns lists them; extend, never rename).
Depends facts: S12 §4 (LintInput.TestIndex, NewSpecLintService, guards, classifyLintLoadError, ErrLoadingLintInput); S23 R17/D12/Q06; S47 NodeTestCoverPrefix "L1:" and D04; S39 tests/nodes/<id>.test.ts + NodeKindsWithTestFiles; S46 R22 gate build_compiled; S03 ProjectState/PhaseService.CurrentState.
