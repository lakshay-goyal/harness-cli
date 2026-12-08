# S84 · Lint test index (L0-07 checks real test ids after build)

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 12 · **Depends on:** S12, S23, S39, S40, S41, S43, S46, S47
- **Requirements covered:** REQ-F05
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §10.1 says "Every success criterion maps to at least one node and one test". S12 sets `LintInput.TestIndex` to an empty map forever
(S12 R08, `S12-lint-engine-graph-rules.md:29,97,396`). So S23's L0-07 only checks that a covering node has a `verify` block
(`S23-lint-policy-rules.md:34,54`), even after a build has generated real test files. S47 left the filling open
(`S47-l4-traceability.md:303`). This spec fills `TestIndex` from what the build really produced: the generated
test artifacts of a build that passed its gate (S46 R22): the S39 `tests/nodes/<node id>.test.ts` file, the S40 eval set of an `llm` node, the S41 trajectories of an `agent` node and the S43 edge tests of a `branch` node (PRD §10.2 tests each kind differently). The last three are made by verify's L2, which runs after L0 lint, so they are required only once verify has passed for this build (R07e). Before a build the index stays empty, so design-time lint does not change.
A missing or unreadable source never passes silently (D04 of this spec, research `.work/S84/research.md` item 1).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL provide `NewTestIndexedSpecLintService`, which returns a `SpecLintService` with the same interface and the same rule ids, report shape, sorting and typed errors as S12's `NewSpecLintService`. It SHALL not change any S12 or S23 file. |
| R02 | IF the rules are not valid (S12 `guardLintRulesConfigured`), the path is not valid (`guardLintSpecPath`), or the spec file does not exist THEN `LintSpec` SHALL return exactly what S12's service returns for that input (`ErrLintRulesMisconfigured`, `ErrInvalidInput`, `ErrLintSpecNotFound`), and SHALL read no project state and no test file. |
| R03 | IF the state reader, the project file store, the eval repository or the trajectory source given to the constructor is nil THEN `LintSpec` SHALL return `ErrLintRulesMisconfigured` (exit 1) naming the missing dependency, and SHALL never report a pass. |
| R04 | WHEN the inputs are valid THE SYSTEM SHALL read the project state with `CurrentState()` once. IF that fails THEN it SHALL log the failure and return an empty report with the typed error: an error that already has an exit code unchanged, any other error as `ErrLoadingLintInput` (exit 1, artifact `state.json`). It SHALL never lint as "before build" after a failed read. |
| R05 | THE SYSTEM SHALL treat the build as done only when `Phases[build].Status` is `passed` AND the newest `build_compiled` gate record has decision `approved`. In every other case (no state entry, `pending`, `running`, `blocked`, `stale`, no gate, a rejected newest gate) it SHALL lint exactly as S12's service does (`TestIndex` empty, no test file read). |
| R06 | WHEN the build is done THE SYSTEM SHALL load the spec with `SpecRepository.FindSpec(<cleaned path>)`. IF that fails THEN it SHALL log and return `classifyLintLoadError(path, err)` (S12 R06). IF it returns a nil spec THEN it SHALL return `ErrLoadingLintInput` (exit 1, "no data returned"). |
| R07 | WHEN the spec is loaded THE SYSTEM SHALL build the index: for each distinct success-criterion id found in any node's `covers`, the key is that id. The value holds `L1:<node id>` (S47 `NodeTestCoverPrefix` + node id, the id S47's matrix uses) for each covering node that has a non-empty `verify` block AND has test evidence for its kind (R07a-R07d). |
| R07a | Kinds in S39 `NodeKindsWithTestFiles()` (`action transform check human trigger store wait map`): the evidence is the file `tests/nodes/<node id>.test.ts` in the project file store. |
| R07b | Kind `llm`: the evidence is an eval set with at least one case. The path is the node's `verify.eval_set` when set, else `evals/<node id>/cases.jsonl` (S40 D01), read with `EvalRepository.FindEvalCases`. A missing file (`fs.ErrNotExist`) or zero cases is no evidence. IF the `verify.eval_set` path is absolute, has a `..` element or does not end in `.jsonl` THEN the result SHALL be `ErrInvalidInput{Field: "nodes.<id>.verify.eval_set"}` (exit 2, same as S40 R05). |
| R07c | Kind `agent`: the evidence is at least one trajectory with an empty `InfraReason` from `AgentTrajectorySource.CollectTrajectories` for this spec and node (S41 §4; S54's event-log source only returns runs of the current spec hash). No trajectory (for example `NewNoTrajectorySource()`) is no evidence. |
| R07d | Kind `branch`: the evidence is that the node has at least one outgoing edge in `spec.Edges` and the file `EdgeTestFilePath(from, to)` (S43, `tests/edges/<from>__<to>.test.ts`) exists in the project file store for every outgoing edge (path coverage, S39 D12). One missing edge test is no evidence for the node. Any other kind has no evidence. |
| R07e | WHILE `Phases[verify].Status` is not `passed` THE SYSTEM SHALL count an `llm`, `agent` or `branch` covering node with a non-empty `verify` block as tested (id `L1:<node id>`) without reading its L2 artifacts, because verify's L2 makes them (S40 R08 generates a missing eval set, S43 R13 writes the edge tests, S41 trajectories come from L2 runs) and the ladder runs L0 lint before L2 (S54 R07). WHEN `Phases[verify].Status` is `passed` THE SYSTEM SHALL apply R07b-R07d. R07a SHALL apply after every passed build. |
| R08 | A criterion that is covered by nodes but gets no test id SHALL still be a key, with an empty non-nil list, so the index is not empty and S23's requirement 17 reports it (NASA: an empty cell is a defect). Test ids in each list SHALL be unique and sorted in byte order. |
| R09 | IF reading any evidence fails other than as a plain "missing" (`FileExists`, `FindEvalCases` with an error that is not `fs.ErrNotExist`, including `*EvalDecodeError`, or `CollectTrajectories`) THEN THE SYSTEM SHALL log it and return an empty report with the error: one that already has an exit code unchanged, any other as `ErrLoadingLintInput` (exit 1, artifact = the file path, or `agent trajectories of <id>`, cause kept). A missing file or an empty result is not an error: it gives no test id (R08). |
| R10 | WHEN the index has at least one key THE SYSTEM SHALL run the rules with `LintInput.TestIndex` set to a copy of it, through rules wrapped by `withTestIndex`. A wrapper SHALL keep the inner rule's `ID()` and `Title()`, SHALL call `Check` with the index only when `input.TestIndex` is empty, and SHALL do no I/O. |
| R11 | WHEN the index has no key (no node covers any criterion) THE SYSTEM SHALL lint with the plain rules. L0-07 reports the uncovered criteria itself. |
| R12 | WHEN a covering node's test evidence is missing after a passed build THE SYSTEM SHALL end with L0-07 error `success criterion S has no test in the test index` and `ErrLintFailed` (exit 6). It SHALL never turn a missing test into a pass. |
| R13 | WHEN the index is built THE SYSTEM SHALL log one info line `lint test index loaded` with `criteria`, `tests` and `l2_pending` (nodes counted by R07e without an artifact read) counts. It SHALL not log file contents. The service SHALL be read-only: it writes nothing. |
| R14 | WHEN the same state, spec and files are linted twice THE SYSTEM SHALL return identical reports. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Do not add a field to `specLintService` (its struct is in `spec_lint_service.go`, not in this Owns cell). A second `SpecLintService` wraps the rules instead, and delegates to S12's service. | 08-workflow.md S84 row (Owns); decisions.md D28 |
| D02 | A test id is `L1:<node id>`, the same string as S47's `test` cover id. So the traceability matrix and the lint index name tests the same way. | S47 §4.3 (`NodeTestCoverPrefix`); S47 D04 |
| D03 | "The build is done" = phase `build` passed and its newest `build_compiled` gate approved. Both are written by S46 R22. A spec change marks later phases stale (S03), which returns lint to design-time behaviour. A separate spec hash is not stored: S46's `BuildResult` is printed, not saved. | S46 R22, S46:98; S03 `PhaseStatusStale`; research item 3 |
| D04 | Fail closed: unreadable state, spec or test file is an error (exit 1); a missing test file is a missing test id (an L0-07 error). | `05-architecture.md` §8; S21 fail-closed rule; research item 1 |
| D05 | Test files are found with `FileExists` on `tests/nodes/<id>.test.ts`, because `storage.FileStore` has no list method and S39 names the file by node id. A cross-check test keeps the path in step with S39. | `internal/storage/file_store.go:15`; S39 R03 |
| D06 | Every kind keeps the one id `L1:<node id>`, because S47's matrix names the test of any covering node with a verify block that way (S47 R02) and lint and matrix must agree. The evidence differs by kind: S39 test file; S40 eval set (`llm`); S41 trajectories (`agent`); S43 edge tests (`branch`). A new id format is not invented. | S47 R02, §4.3; S39 D12; S40 D01; S41 D01; S43 §4.1; PRD §10.2 |
| D10 | The evidence of an `llm`, `agent` or `branch` node is only "the artifact exists and is not empty", like a node test file. Whether it passed is S40/S41/S43 and S47 `ScoreMatrix`. | S47 `ScoreMatrix`; research item 2 |
| D11 | A `branch` node is tested only when every outgoing edge has its S43 test file; one missing edge is a missing path. | PRD §10.2 "branch: path coverage" (S39 D12); fail closed (D04) |
| D12 | L2 artifacts (eval sets, trajectories, edge tests) are checked only after verify has passed for the current build. Checking them right after build would make L0-07 fail at the start of the first `forge verify` (L0 runs before the L2 layer that creates them), so verify could never reach L2: a deadlock for every spec with an llm-, agent- or branch-only criterion (the x-posting `draft`). A rebuild marks verify `stale` (S03 R09), so the rule follows the current build. S39 node test files are written by the build and stay checked right after it. | S40 R08 (`specs/S40-llm-node-evals.md:26`); S43 R13; S41 §4 (`AgentTrajectorySource`); S54 R05, R07 (`specs/S54-verify-ladder.md:28,30`); S03 R09; review 2026-12-09 |
| D07 | A criterion covered by a node gets a key even with no id, so a build with tests for other criteria cannot make an uncovered-by-tests criterion pass by being absent. | S23 requirement 17 and E34 |
| D08 | Typed errors are S12's `ErrLoadingLintInput` and `ErrLintRulesMisconfigured`. No new error type. | S12 §4 error table |
| D09 | The state reader is a one-method interface that `PhaseService` already satisfies, so tests swap it without a mock library. | S03 `PhaseService.CurrentState`; `.claude/rules/simple-code.md` (interfaces at layer seams) |

## 4. Contracts
```go
// internal/services/lint_test_index.go

// LintBuildStateReader reads the project state. PhaseService (S03) satisfies it.
type LintBuildStateReader interface {
    CurrentState() (*models.ProjectState, error)
}

const (
    lintNodeTestDirectory = "tests/nodes/"
    lintNodeTestSuffix    = ".test.ts"
)

func lintNodeTestFilePath(nodeID string) string                                   // "tests/nodes/draft.test.ts"
func lintEvalSetPath(node models.SpecNode) (string, error)                        // R07b: verify.eval_set or evals/<id>/cases.jsonl; ErrInvalidInput on a bad path
func isBuildDone(state *models.ProjectState) bool                                 // R05
func isVerifyPassed(state *models.ProjectState) bool                              // R07e: Phases[verify].Status == passed
func lintNodeHasVerifyBlock(verify models.NodeVerify) bool                        // any of Fixtures, Assert, Evals, Rubric, ContractTests, Mutants non-empty
// lintTestEvidence holds the readers the index needs. It is built once by the constructor.
type lintTestEvidence struct {
    projectFileStore storage.FileStore
    evalRepository   repositories.EvalRepository // S40
    trajectorySource AgentTrajectorySource       // S41 (S54 supplies the real one)
}
func buildLintTestIndex(spec *models.WorkflowSpec, evidence lintTestEvidence, checkLayerTwoArtifacts bool) (map[string][]string, int, error) // R07-R09, R07e; int = l2_pending count
func (evidence lintTestEvidence) nodeHasTestEvidence(spec *models.WorkflowSpec, node models.SpecNode) (bool, error) // dispatch by kind
func (evidence lintTestEvidence) hasNodeTestFile(node models.SpecNode) (bool, error)             // R07a
func (evidence lintTestEvidence) hasEvalCases(node models.SpecNode) (bool, error)                // R07b
func (evidence lintTestEvidence) hasAgentTrajectory(spec *models.WorkflowSpec, node models.SpecNode) (bool, error) // R07c, context.Background()
func (evidence lintTestEvidence) hasEdgeTests(spec *models.WorkflowSpec, node models.SpecNode) (bool, error)       // R07d

// internal/services/spec_lint_service_inputs_testindex.go

// withTestIndex returns each rule wrapped so it sees the index. It returns the rules unchanged when index is empty.
func withTestIndex(rules []lintrules.Rule, index map[string][]string) []lintrules.Rule
type testIndexRule struct { inner lintrules.Rule; index map[string][]string }
func (rule testIndexRule) ID() string
func (rule testIndexRule) Title() string
func (rule testIndexRule) Check(input lintrules.LintInput) []models.LintFinding

// internal/services/lint_test_index_service.go

// NewTestIndexedSpecLintService lints like NewSpecLintService, and after a passed build also gives L0-07 the real test ids.
func NewTestIndexedSpecLintService(
    specRepository repositories.SpecRepository,
    intentRepository repositories.IntentRepository,
    researchRepository repositories.ResearchRepository,
    rules []lintrules.Rule,
    clock func() time.Time,
    logger *slog.Logger,
    buildStateReader LintBuildStateReader,
    projectFileStore storage.FileStore, // root = FORGE_PROJECT_DIR (the compiled project)
    evalRepository repositories.EvalRepository, // S40, on the project and forge stores
    trajectorySource AgentTrajectorySource,    // S41 port; NewNoTrajectorySource() gives agent nodes no evidence
) SpecLintService

// private helpers, one job each
func (service *testIndexedSpecLintService) LintSpec(specPath string) (models.LintReport, error)
func (service *testIndexedSpecLintService) loadIndexInputs(specPath string) (*models.WorkflowSpec, error)
func emptyLintReport(specPath string) models.LintReport // SpecPath set, Findings [] (never nil), Passed false
```
`LintSpec` steps (each returns early on error):
1. Create `plainService` = `NewSpecLintService(..., rules, ...)` once in the constructor.
2. Dependencies nil → `ErrLintRulesMisconfigured` (R03). Then `guardLintRulesConfigured`, `guardLintSpecPath`, `SpecExists`: any failure or `false` → `return plainService.LintSpec(specPath)` (R02).
3. `CurrentState()`; error → R04.
4. `isBuildDone` false → `plainService.LintSpec(cleanPath)` (R05).
5. `FindSpec` (R06), `buildLintTestIndex(spec, evidence, isVerifyPassed(state))` (R07-R09, R07e, reads only through the project file store, `EvalRepository` and `AgentTrajectorySource`), log (R13).
6. Index empty → plain; else `NewSpecLintService(..., withTestIndex(rules, index), ...).LintSpec(cleanPath)` (R10, R11).

Test ids are built with S47's `NodeTestCoverPrefix` (same `services` package), never a second literal. Index example, after a passed build and a passed verify of the x-posting spec where `guard` (check, has mutants, test file exists) covers SC1, `draft` (llm, `evals/draft/cases.jsonl` has 12 cases) covers SC2, and `publish` (action, has fixtures, test file missing) covers SC1 and SC3:
```json
{ "SC1": ["L1:guard"], "SC2": ["L1:draft"], "SC3": [] }
```
SC3 gets L0-07 error `success criterion S has no test in the test index` (S23 §4.6).

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| none | | | S84 adds no command or flag. `forge lint` and the verify ladder use the service S85 wires. | 0, 1, 2, 3, 6 (S12's) |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/services/lint_test_index.go | new | service | `LintBuildStateReader`, `lintTestEvidence`, path helpers, `isBuildDone`, `buildLintTestIndex` and the four evidence checks (R05, R07-R09) | internal/services/project_service_guards.go |
| 2 | internal/services/spec_lint_service_inputs_testindex.go | new | service | `withTestIndex`, `testIndexRule` (R10) | internal/services/spec_lint_service_report.go (S12) |
| 3 | internal/services/lint_test_index_service.go | new | service | constructor, `LintSpec`, logging (R01-R04, R06, R11, R13) | internal/services/project_service.go |
| 4 | internal/services/lint_test_index_test.go | new | test | index and build-state tests | internal/services/project_service_test.go |
| 5 | internal/services/spec_lint_service_inputs_testindex_test.go | new | test | wrapper tests | internal/services/project_service_test.go |
| 6 | internal/services/lint_test_index_service_test.go | new | test | service tests, fakes in the file | internal/services/project_service_test.go |
| 7 | docs/features/002-forge-v1/built/S84-lint-test-index.md | new | docs | build note | other `built/` notes |

No change to `spec_lint_service.go`, `spec_lint_service_inputs.go` or any rule file. `spec_lint_service_inputs.go` stays as S12 wrote it; `classifyLintLoadError` is only called.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | no build yet (phase `build` pending) | plain S12 result; project file store never touched |
| E02 | build passed, all covering nodes have test files | index lists `L1:<node>` per criterion; L0-07 passes the test check |
| E03 | build passed, `publish` test file deleted | SC covered only by `publish` has `[]`; L0-07 error; `ErrLintFailed` exit 6 (R12) |
| E04 | build `stale` after a spec change | design-time lint; index empty |
| E05 | newest `build_compiled` gate is `rejected` after an older `approved` | not done (R05); design-time lint |
| E06 | `CurrentState` fails with a plain error | empty report, `ErrLoadingLintInput` exit 1, artifact `state.json`; never a pass |
| E07 | `CurrentState` returns an error with its own exit code (project not initialised) | returned unchanged |
| E08 | `FileExists` errors for one test file | `ErrLoadingLintInput` exit 1 naming that path, cause kept |
| E09 | spec malformed at second read | `ErrLintInputMalformed` exit 2 via `classifyLintLoadError` |
| E10 | repository returns nil spec, nil error | `ErrLoadingLintInput` "no data returned" |
| E11 | node covers `SC1` twice | one id for it; no duplicates |
| E12 | a node of kind `trigger` has a verify block and a file | counts as a test (kind is in `NodeKindsWithTestFiles`) |
| E13 | node covers an id that is not in the intent | key exists; S23 requirement 15 reports it; index adds nothing else |
| E14 | no node covers anything | index empty; plain lint (R11) |
| E15 | node id contains `/` or `..` | the path is built as text; S05 id rules reject it earlier; the file check returns not found, so no id and no escape (the store rejects paths outside its root) |
| E16 | state reader, project file store, eval repository or trajectory source nil | `ErrLintRulesMisconfigured` exit 1 |
| E17 | rules empty or duplicate | S12's `ErrLintRulesMisconfigured`, before any state read |
| E18 | path `../x.yaml` | S12's `ErrInvalidInput` exit 2, before any state read |
| E19 | spec file missing | S12's `ErrLintSpecNotFound` exit 3 |
| E20 | lint twice | identical reports (R14) |
| E22 | `llm` node, `evals/draft/cases.jsonl` has cases | `L1:draft` in the list |
| E23 | `llm` node, eval file missing, or present with zero cases | no id; key kept with `[]` |
| E24 | `llm` node, eval file has a bad line (`*EvalDecodeError`) | `ErrLoadingLintInput` exit 1, artifact = the path, cause kept |
| E25 | `llm` node, `verify.eval_set: ../x.jsonl` | `ErrInvalidInput` exit 2, field `nodes.draft.verify.eval_set` |
| E26 | `agent` node, source returns one good trajectory | `L1:<node>` in the list |
| E27 | `agent` node with `NewNoTrajectorySource()`, or only trajectories with `InfraReason` set | no id |
| E28 | `agent` node, source returns an error | `ErrLoadingLintInput` exit 1, artifact `agent trajectories of <id>` |
| E29 | `branch` node with two outgoing edges, both edge test files exist | `L1:<node>` in the list |
| E30 | `branch` node, one of two edge test files missing | no id for the node |
| E31 | `branch` node with no outgoing edge | no id for the node |
| E32 | stale `tests/edges/<a>__<b>.test.ts` for an edge no longer in the spec | ignored (only current edges are checked) |
| E33 | `llm` node covers SC2 with an empty `verify` block | no id (the node has no verify block) |
| E34 | build passed, verify `pending` (first `forge verify` about to run L0), `draft` (llm) covers SC2 and `evals/draft/cases.jsonl` does not exist yet | `L1:draft` listed for SC2 (R07e, `l2_pending` 1); L0-07 passes so L2 can generate the set |
| E35 | verify `passed`, then `evals/draft/cases.jsonl` deleted; `forge lint` | SC2 `[]` if no other evidence; L0-07 error, exit 6 |
| E36 | verify `running` (a re-verify's L0) | R07e lenient path; L2 of the same run regenerates and checks the artifacts |
| E21 | wrapper given an input whose `TestIndex` is already non-empty | wrapper keeps that input's index |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R05 | unit | TestIsBuildDoneNeedsAPassedBuildPhaseAndAnApprovedNewestGate | internal/services/lint_test_index_test.go | table: passed+approved true; pending, running, blocked, stale, no gate, rejected newest (E05), nil Phases all false |
| T02 | R07, R08 | unit | TestBuildLintTestIndexListsRealTestFilesPerCriterion | internal/services/lint_test_index_test.go | E02, E03, E11, E12; sorted unique ids; empty non-nil list for no test |
| T03 | R07 | unit | TestBuildLintTestIndexIgnoresNodesWithoutAVerifyBlockAndUnknownKinds | internal/services/lint_test_index_test.go | E33; a kind outside the S39 list, `llm`, `agent`, `branch` gives no id |
| T03a | R07b | unit | TestBuildLintTestIndexCountsAnLLMNodeWithEvalCases | internal/services/lint_test_index_test.go | E22, E23, default and custom `verify.eval_set` path; memory stores through the real `EvalRepository` |
| T03b | R07b, R09 | unit | TestBuildLintTestIndexRejectsABadEvalSetPathAndACorruptEvalSet | internal/services/lint_test_index_test.go | E24, E25: exit 2 and exit 1 |
| T03c | R07c, R09 | unit | TestBuildLintTestIndexCountsAnAgentNodeWithATrajectory | internal/services/lint_test_index_test.go | E26, E27, E28 with a fake `AgentTrajectorySource` in the test file |
| T03d | R07d | unit | TestBuildLintTestIndexCountsABranchNodeOnlyWhenEveryEdgeHasATestFile | internal/services/lint_test_index_test.go | E29, E30, E31, E32; paths built with `EdgeTestFilePath` |
| T03e | R07e | unit | TestBuildLintTestIndexChecksLayerTwoArtifactsOnlyAfterVerifyPassed | internal/services/lint_test_index_test.go | table on the same store with no eval set, no trajectory, no edge test: verify `pending`, `running`, `stale`, `blocked` → `L1:<node>` for llm, agent, branch with `l2_pending` 3 and no read of `evals/` or edges (counting fake); verify `passed` → no ids (E34, E35, E36); a deleted `tests/nodes/<id>.test.ts` fails in both cases |
| T04 | R09 | unit | TestBuildLintTestIndexReturnsLoadingErrorWhenAFileCheckFails | internal/services/lint_test_index_test.go | E08: exit 1, path in artifact, `errors.Unwrap` keeps cause |
| T05 | R07 | unit | TestLintNodeTestFilePathMatchesTheFilesTheTestGeneratorWrites | internal/services/lint_test_index_test.go | D05: run S39 `GenerateNodeTests` on a memory store; the path exists for every kind in `NodeKindsWithTestFiles()` |
| T06 | R10 | unit | TestWithTestIndexWrapsRulesAndFillsOnlyAnEmptyIndex | internal/services/spec_lint_service_inputs_testindex_test.go | ID/Title kept; capturing rule sees the copy; E21; empty index returns rules unchanged |
| T07 | R10 | unit | TestWithTestIndexDoesNotShareTheMapWithTheRule | internal/services/spec_lint_service_inputs_testindex_test.go | a rule that edits its input does not change the stored index |
| T08 | R02, R03 | unit | TestTestIndexedLintDelegatesInvalidInputToThePlainService | internal/services/lint_test_index_service_test.go | E16-E19 (each of the four dependencies nil): same typed errors and exit codes; the fake state reader was called 0 times |
| T09 | R04 | unit | TestTestIndexedLintFailsClosedWhenTheStateCannotBeRead | internal/services/lint_test_index_service_test.go | E06, E07: no pass; empty report with `Findings` non-nil |
| T10 | R05 | unit | TestTestIndexedLintBeforeABuildLintsLikeThePlainService | internal/services/lint_test_index_service_test.go | E01, E04: report equals the plain service's; project store untouched (counting fake) |
| T11 | R06 | unit | TestTestIndexedLintClassifiesSpecLoadFailuresAfterABuild | internal/services/lint_test_index_service_test.go | E09, E10 |
| T12 | R10, R12 | unit | TestTestIndexedLintAfterABuildReportsACriterionWithoutATestFile | internal/services/lint_test_index_service_test.go | E03 with the real L0-07 rule: finding text, `ErrLintFailed` exit 6 |
| T13 | R10 | unit | TestTestIndexedLintAfterABuildWithAllTestFilesPasses | internal/services/lint_test_index_service_test.go | E02, E22, E26, E29: state with build and verify passed; with an llm, an agent and a branch node covering criteria, no L0-07 test error; `RulesRun` equals the rule count |
| T14 | R11 | unit | TestTestIndexedLintWithNoCoveringNodesUsesThePlainRules | internal/services/lint_test_index_service_test.go | E14, E13 |
| T15 | R13 | unit | TestTestIndexedLintLogsTheIndexCountsAndWritesNothing | internal/services/lint_test_index_service_test.go | info line with `criteria`, `tests`, `l2_pending`; memory stores have no new files |
| T16 | R14 | unit | TestTestIndexedLintTwiceGivesIdenticalReports | internal/services/lint_test_index_service_test.go | E20 |
| T17 | R01 | unit | TestTestIndexedLintOnTheXPostingExamplesKeepsTheM0Results | internal/services/lint_test_index_service_test.go | before a build, the S12 fixture table (passing and failing x-posting specs) gives identical reports through both services |
| T18 | R04, R07e, R12 | e2e (handed to wire-wave-12) | forge lint after forge build catches a deleted generated test | tests/e2e/wave_12_e2e_test.go | real binary: build the x-posting fixture with the scripted core, `forge lint` passes (the `draft` eval set does not exist yet, R07e); delete `tests/nodes/guard.test.ts` from the project folder; `forge lint` exits 6 with `has no test in the test index`; before the build `forge lint` on the same spec is unchanged |

## 8. Out of scope
- The workflow trigger test (`tests/nodes/_trigger.test.ts`) and edge tests as separate ids (Q01). Running any test or judging results.
- Running the tests or judging results: S42 (L1 runner), S47 `ScoreMatrix`, S54 verify. The index says a test exists, not that it passed.
- Changing S12's constructor, S23's L0-07 rule or S47's matrix.
- Wiring (S85, wave 13): build `services.NewTestIndexedSpecLintService(specRepository, intentRepository, researchRepository, lintRules, clock, logger, phaseService, projectFileStore)` with the same `lintRules` slice as today (`phaseService` is S03's service, `projectFileStore` is `App.ProjectFileStore`, then the S40 `repositories.EvalRepository` and the same `AgentTrajectorySource` that wire-wave-5 gave S41's service: `NewNoTrajectorySource()` until S54's `NewEventLogTrajectorySource(eventRepository, specService)` is wired by its wave, then that one, so agent evidence is real). Give it to every consumer that now receives `NewSpecLintService` (the lint command, S54's verify ladder). Add T18 to `tests/e2e/wave_12_e2e_test.go`. No command is registered by this spec.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should the edge tests of a `branch` node also be listed as their own ids (`L2:edge:<from>-><to>`)? | No. S47's matrix has no edge ids, so a `branch` node gets the one id `L1:<node>` when every outgoing edge has its S43 test file (D06, D11). |
| Q05 | S40 builds the eval-set path (`verify.eval_set` else `evals/<id>/cases.jsonl`) inside its own service and exports no function. | `lintEvalSetPath` repeats the rule (S40 D01, R05). A test pins it to S40's default. S40 should export a path function; until then both must change together. |
| Q06 | S41 has no stored artifact for an agent node; trajectories come only through `AgentTrajectorySource` (S41 D01, S54 D14). | Use the port. With `NewNoTrajectorySource()` an agent-only criterion has no evidence (fail closed). S54 should keep the event-log source loading-only (no agent run is started by lint). |
| Q07 | The workflow row of S84 lists `S12, S23, S39, S46, S47` as dependencies, but R07b-R07d use S40, S41 and S43 (all wave 5). | The header lists S40, S41 and S43 too. `08-workflow.md` needs the same update. |
| Q08 | After verify has passed, an agent-only criterion needs real trajectories. | Fail closed: with `NewNoTrajectorySource()` such a criterion fails L0-07 on a later `forge lint`; S85 must give the S54 event-log source when it is wired (CROSS-SPEC S84 → S85). |
| Q02 | S23 requirement 17 says "holds no test id". Does S23's rule treat a key with an empty list the same as an absent key? | Yes (it counts ids per criterion). T12 proves it with the real rule; if the rule differs, S23 needs a fix, not this spec. |
| Q03 | The check for "build is done" uses S03 phase and gate records. If S03 does not mark `build` stale on a spec change, old tests could be matched to a new spec. | Accept (D03). A later spec may store the spec hash at build time. |
| Q04 | `projectFileStore` root: S46 writes tests into the store rooted at `FORGE_PROJECT_DIR`. | Use `App.ProjectFileStore` (06-contracts.md, `app.go` block). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/services/... -run 'TestIsBuildDone|TestBuildLintTestIndex|TestLintNodeTestFilePath|TestWithTestIndex|TestTestIndexedLint'
make verify
```
No `make test-sidecars` or `make test-runtime`: this spec touches no TypeScript or Python.

## 11. Research notes
- Keep every covered criterion in the index even with no test, as the matrix does (`.work/S84/research.md` item 2).
- An empty requirement-to-test cell is a defect, so it is an error (item 1).
- Staleness is read from S03's phase status instead of a new hash (item 3).
