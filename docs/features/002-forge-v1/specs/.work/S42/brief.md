# S42 brief
Row (08-workflow.md:65): S42 | l1-test-runner | REQ-F07 | depends S21, S34 | wave 5 | standard | Owns `int/services/{l1_runner_service,node_test_report_parser}*`
REQ-F07 (02-requirements.md:21): §10.2–10.3 L1 tests per node kind, L2, L3. Test: generated-test golden files, ledger, faults.
SPEC-NOTES: node --test with a justified machine-readable reporter, parse per node into LayerResult/NodeResult, crash/timeout/missing → error_infra, RunBounded per node.
Contracts used:
- 06-contracts §5 later services: `L1RunnerService` S42 `RunNodeTests(ctx, nodeIDs) (models.LayerResult, error)`.
- §5 S21: LayerResult/NodeResult/CheckFailure/CheckStatus; S21 §4.3 CombineCheckStatuses (empty/all-skipped → unknown).
- §5 S34: adapters.NodeRunner{Run, CheckVersion}, NodeRunRequest{Directory, Arguments, Environment, Timeout}, NodeRunResult{ExitCode, Stdout, Stderr, Duration}.
- §5 S02: RunBounded(ctx, tasks, workerLimit) []error; App.ProjectFileStore (root FORGE_PROJECT_DIR).
- §5 S05: SpecService.GetSpec(path) ("" → spec.yaml); SpecNode{ID, Kind}.
- §7: tests/nodes/<node-id>.test.ts (S39).
- 05 §6: RunBounded for per-node L1 runs. 05 §8.1 fail closed; infra = error_infra.
- No apperrors file owned → reuse apperrors.NewErrInvalidInput; spec errors pass through.
