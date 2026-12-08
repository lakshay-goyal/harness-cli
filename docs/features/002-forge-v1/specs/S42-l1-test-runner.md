# S42 · L1 test runner

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 5 · **Depends on:** S21, S34
- **Requirements covered:** REQ-F07
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §10.2 says every node is verified on its own (L1) before edges (L2) and the simulation (L3) run, and PRD §10.6
shows the L1 part of the report as one result per node. S39 writes one test file per node,
`tests/nodes/<node-id>.test.ts` (06-contracts.md §7), but nothing runs those files or turns their output into the
report's `LayerResult` (06-contracts.md §5 S21). Today the repo has no services beyond `project`
(`internal/services/project_service.go:24`), no node runner and no report model (06-context.md). Without a runner,
`forge verify` (S54), `forge build` (S46, "run node tests, stop at first failure") and the fix loop (S62) have no L1 evidence.
A runner that reads test output loosely would also break the fail-closed rule (05-architecture.md §8.1): a test file that
crashed, timed out or defined no tests must never count as a pass.

This spec adds `L1RunnerService` (06-contracts.md §5 "Later services") and the shared `NodeTestFileRunner`, which runs
one TypeScript test file with `node --test` and its built-in JUnit reporter and turns the report into a
`models.NodeResult`. S43 (L2 edge tests) reuses `NodeTestFileRunner` through an interface of its own (§8).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `RunNodeTests(ctx, nodeIDs)` is called with an empty or nil `nodeIDs` THE SYSTEM SHALL run the L1 test file of every node of the spec at `settings.SpecPath` (`""` = `spec.yaml`), in spec order. |
| R02 | WHEN `nodeIDs` is not empty THE SYSTEM SHALL trim each id, run only those nodes, run a repeated id once, and return the node results in spec order (not in the order given). |
| R03 | IF an id in `nodeIDs` is blank after trimming THEN THE SYSTEM SHALL return `apperrors.ErrInvalidInput` (field `node`, reason `node id is blank`, exit 2) and run nothing. |
| R04 | IF an id in `nodeIDs` is not a node of the spec THEN THE SYSTEM SHALL return `apperrors.ErrInvalidInput` (field `node`, reason `unknown node "<id>"`, exit 2) naming the first unknown id in the given order, and run nothing. |
| R05 | IF `SpecService.GetSpec` returns an error THEN THE SYSTEM SHALL return that error unchanged (so `ErrSpecNotFound` keeps exit 3 and `ErrSpecMalformed` keeps its code) and run nothing. |
| R06 | WHEN nodes are selected THE SYSTEM SHALL call `NodeTestFileRunner.CheckVersion` once before any test runs, and IF it fails (and the context is not done) THEN THE SYSTEM SHALL run no test file, give every selected node status `error_infra` with one failure `{assertion: "node is available", message: "node is not available: <error>"}`, set the layer status to `error_infra`, and return no error. |
| R07 | WHEN `CheckVersion` succeeds THE SYSTEM SHALL run each selected node's file `tests/nodes/<node-id>.test.ts` through `services.RunBounded` with `settings.WorkerLimit` workers (a value below 1 means `DefaultL1WorkerLimit` = 4), and SHALL add the note `node <version>` and the note `ran <n> node test files` to the layer. |
| R08 | WHEN a node's result comes back THE SYSTEM SHALL set its `ID` and `Kind` from the spec node and set `NodeID` on each of its failures to the node id. |
| R09 | THE SYSTEM SHALL set the layer status to `services.CombineCheckStatuses` of the node statuses, so any `fail` gives `fail`, else any `error_infra` gives `error_infra`, else any `unknown` gives `unknown`; IF the spec has no nodes THEN THE SYSTEM SHALL return status `unknown` with the note `spec has no nodes`. |
| R10 | IF the context is done before or while the nodes run THEN THE SYSTEM SHALL return an empty `LayerResult` and the context's error (`context.Canceled` or `context.DeadlineExceeded`) unchanged. |
| R11 | WHEN `RunTestFile(ctx, testFilePath)` runs a file THE SYSTEM SHALL call `NodeRunner.Run` once with `Directory` = the project FileStore's `RootDirectory()`, `Arguments` = `--test`, `--test-reporter=junit`, `--test-reporter-destination=stdout`, `<testFilePath>` (in that order), `Environment` = nil and `Timeout` = `settings.Timeout` (a value ≤ 0 means `DefaultNodeTestFileTimeout` = 5 minutes). |
| R12 | IF the test file does not exist in the project FileStore THEN `RunTestFile` SHALL not start node and SHALL return status `unknown` with one failure `{assertion: "test file exists", message: "no test file at <path>"}`; IF `FileExists` returns an error THEN it SHALL return status `error_infra` with the failure message `cannot check test file <path>: <error>`. |
| R13 | IF `NodeRunner.Run` returns an error and the context is not done THEN `RunTestFile` SHALL return status `error_infra` with one failure `{assertion: "node --test runs", message: "node did not finish: <error>"}`; IF the context is done THEN it SHALL return the context's error. |
| R14 | IF node's stdout is longer than `settings.MaxReportBytes` (≤ 0 means 16 MiB) THEN `RunTestFile` SHALL return status `error_infra` with the failure message `test report is larger than <n> bytes`, without parsing it. |
| R15 | IF `ParseNodeTestReport` rejects node's stdout THEN `RunTestFile` SHALL return status `error_infra` with one failure `{assertion: "node --test report", message: "<parse error>"}`, adding ` (stderr: <first 300 characters of stderr>)` when stderr is not blank. |
| R16 | WHEN `ParseNodeTestReport` reads a JUnit report THE SYSTEM SHALL accept only a `<testsuites>` root, collect every `<testcase>` at any depth up to 32 nested `<testsuite>` levels, name each case by its suite names and its own name joined with ` > `, mark it skipped when it has a `<skipped>` child, mark it failed with the `<failure>` `type` and `message` when it has a `<failure>` child, and keep document order within each level (cases of a level first, then its suites). |
| R17 | IF the report is empty, has no root element, has a root other than `<testsuites>`, is not well-formed XML, or nests suites deeper than 32 levels THEN `ParseNodeTestReport` SHALL return a `*NodeTestReportError` whose message starts `node test report is malformed:`. |
| R18 | THE SYSTEM SHALL classify each case with `ClassifyNodeTestCase`: skipped → `skipped`; failed with a message that starts with `[forge-infra]` → `error_infra`; failed with type `testTimeoutFailure` or `cancelledByParent` → `error_infra`; any other failure → `fail`; else `pass`. |
| R19 | IF the report holds exactly one case, at the root, whose name equals the base name of the test file THEN `RunTestFile` SHALL treat it as a file-level result: failed → status `error_infra` with the message `test file stopped before reporting its tests: <message>`; passed → status `unknown` with the message `test file defines no tests`. |
| R20 | WHEN the cases are classified THE SYSTEM SHALL set the file status to `CombineCheckStatuses` of the case statuses (no cases or only skipped cases → `unknown`, with the failure message `report lists no tests` when there are no cases), add one `CheckFailure{Assertion: <case name>, Message: <failure message>}` per `fail` or `error_infra` case in report order, and set the metric `tests` to `<passed>/<ran>` (ran = cases not skipped) and, when at least one case was skipped, the metric `skipped` to that count. |
| R21 | IF node exits with a code other than 0 but no case is `fail` or `error_infra` THEN `RunTestFile` SHALL return status `error_infra` and add the failure `{assertion: "node --test exit code", message: "node exited with code <n> but reported no failing test"}`; WHEN node exits with 0 but a case failed THE SYSTEM SHALL keep status `fail` (the report wins). |
| R22 | THE SYSTEM SHALL cut every failure message to at most 2000 characters (runes), ending a cut message with `…`, and SHALL keep test output as data only: it is never logged and never used to choose a command. |
| R23 | WHEN a run finishes THE SYSTEM SHALL log one `info` record `l1 tests finished` with the layer status and node count, and one `warn` record per node with status `error_infra` naming the node id; logs carry ids and statuses only, never test output. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The machine-readable output is Node's built-in JUnit reporter written to stdout (`--test-reporter=junit --test-reporter-destination=stdout`). It is structured XML that Go reads with stdlib `encoding/xml`. TAP was rejected (indentation-based YAML diagnostics need a hand-written parser) and a custom JSON reporter was rejected (it would need an asset file this spec does not own). | .work/S42/research.md #1, #2; `.claude/rules/simple-code.md` (stdlib only) |
| D02 | One `node --test` process per node file, not one process for all files, so a crash or hang in one node's tests cannot hide another node's results, and results map to nodes without reading the `file` attribute (Node 22 does not write it). | .work/S42/research.md #1, #3; 05-architecture.md §6 ("per-node L1 runs" use RunBounded) |
| D03 | A file-level case (one root case named after the file) is never a pass: a failure means the file crashed or exited early (`error_infra`); a pass means the file defined no tests (`unknown`). A syntax error in generated code therefore shows as `error_infra`, not `fail`. | .work/S42/research.md #3 (experiments); 05-architecture.md §8.1; SPEC-NOTES S42 ("crash/timeout/missing → error_infra"); Q04 |
| D04 | A per-test timeout (`testTimeoutFailure`), a test cancelled by its parent (`cancelledByParent`), a process error and a malformed report are all `error_infra`; a missing test file is `unknown` (no evidence). | SPEC-NOTES S42; S21 §4 (`CheckStatusUnknown` "no evidence", `CheckStatusErrorInfra` "could not run"); 05-architecture.md §8.1 |
| D05 | A test can mark its own failure as infrastructure by starting the error message with `[forge-infra]` (for example "connector fixture file missing"). S39 and S43 templates may use it; nothing else changes. | 05-architecture.md §8.1 ("an infra error is error_infra, never pass or fail") |
| D06 | The report wins over the exit code when it shows failures; a non-zero exit with no failing case is `error_infra`. Fail closed both ways. | .work/S42/research.md #2 (exit code 1 when any test fails); 05-architecture.md §8.1 |
| D07 | Node and edge statuses are combined with S21's `CombineCheckStatuses` (fail > error_infra > unknown > warn > pass; skipped ignored; empty → unknown). No second precedence table. | S21 §4.3; AGENTS.md §5 ("no second way") |
| D08 | `RunNodeTests` returns a Go error only for bad input (`ErrInvalidInput`, exit 2), a spec load error (unchanged) and a done context (unchanged). Every test or infra problem is data inside the `LayerResult`. This spec owns no `apperrors` file. | 08-workflow.md row S42 (Owns); `internal/apperrors/validation_errors.go:6-21`; 06-contracts.md §5 S05 (`GetSpec` errors) |
| D09 | `NodeTestFileRunner` is a concrete exported struct in `services`, not an interface: the L1 service is its only caller here, and tests swap the `adapters.NodeRunner` under it. S43 declares its own small interface that this struct satisfies. | `.claude/rules/simple-code.md` (no one-implementation interfaces); 05-architecture.md §3.1 (no shared files in a wave) |
| D10 | Defaults: 4 workers, 5 minutes per test file, 16 MiB report cap, 2000-rune failure message, 32 suite levels. They are named constants; the wiring spec passes `DefaultL1RunnerSettings()` and `DefaultNodeTestFileRunnerSettings()`. | `.claude/rules/simple-code.md` (named constants); Q01, Q02 |
| D12 | `NodeTestFileRunner` calls only `FileExists` and `RootDirectory` on the project FileStore (no model is read or written, so there is no repository), and a storage error never leaves the service: it becomes `error_infra` data. Services already take a project FileStore in 06-contracts.md (`CompileTarget.Compile(…, out storage.FileStore)`). | `.claude/rules/go-layers.md:14` (no raw storage errors leak); 06-contracts.md §5 S34 |
| D11 | Node's `--test-timeout` flag is not passed; the whole-process `NodeRunRequest.Timeout` bounds each file. A test's own `timeout` option still yields `testTimeoutFailure` (D04). | .work/S42/research.md #2, #3 |

## 4. Contracts
This section refines 06-contracts.md §5 ("Later services": `L1RunnerService`). All names are in package `services`.

### 4.1 Service (`internal/services/l1_runner_service.go`)
```go
// L1RunnerService runs the L1 test file of each workflow node and reports the L1 layer (PRD §10.2).
type L1RunnerService interface {
    // RunNodeTests runs the chosen nodes' test files (every node when nodeIDs is empty).
    // Errors: apperrors.ErrInvalidInput (field "node"), SpecService.GetSpec errors unchanged, ctx.Err() unchanged.
    RunNodeTests(ctx context.Context, nodeIDs []string) (models.LayerResult, error)
}

// DefaultL1WorkerLimit is how many node test files run at the same time.
const DefaultL1WorkerLimit = 4

// NodeTestDirectory is where S39 writes one test file per node, relative to the project root.
const NodeTestDirectory = "tests/nodes"

// L1RunnerSettings are the knobs of the L1 runner. Zero values mean the defaults.
type L1RunnerSettings struct {
    SpecPath    string // "" = models.DefaultSpecPath
    WorkerLimit int    // < 1 = DefaultL1WorkerLimit
}

// DefaultL1RunnerSettings returns the default L1 settings.
func DefaultL1RunnerSettings() L1RunnerSettings

// NodeTestFilePath returns "tests/nodes/<nodeID>.test.ts".
func NodeTestFilePath(nodeID string) string

// NewL1RunnerService builds the L1 runner.
func NewL1RunnerService(
    specService SpecService,
    testFileRunner *NodeTestFileRunner,
    settings L1RunnerSettings,
    logger *slog.Logger,
) L1RunnerService
```
`l1RunnerService` (unexported) holds the four values. Private helpers in the same file:
`selectNodesToRun(spec, nodeIDs) ([]models.SpecNode, error)`, `nodeUnavailableResults(nodes, versionError)`,
`buildL1Layer(results, version)`, `attachNodeIdentity(result, node)`.

### 4.2 Test file runner (`internal/services/l1_runner_service_test_file_runner.go`)
```go
// DefaultNodeTestFileTimeout bounds one `node --test` process.
const DefaultNodeTestFileTimeout = 5 * time.Minute
// DefaultMaxNodeTestReportBytes is the largest stdout report that is parsed (16 MiB).
const DefaultMaxNodeTestReportBytes = 16 << 20
// MaxFailureMessageRunes is the longest failure message kept in a report.
const MaxFailureMessageRunes = 2000

// NodeTestFileRunnerSettings are the knobs of one test file run. Zero values mean the defaults.
type NodeTestFileRunnerSettings struct {
    Timeout        time.Duration // <= 0 = DefaultNodeTestFileTimeout
    MaxReportBytes int           // <= 0 = DefaultMaxNodeTestReportBytes
}

// DefaultNodeTestFileRunnerSettings returns the default settings.
func DefaultNodeTestFileRunnerSettings() NodeTestFileRunnerSettings

// NodeTestFileRunner runs one TypeScript test file with `node --test` and reads its JUnit report.
type NodeTestFileRunner struct { /* nodeRunner adapters.NodeRunner; projectFileStore storage.FileStore; settings NodeTestFileRunnerSettings */ }

// NewNodeTestFileRunner builds a runner that starts node in projectFileStore.RootDirectory().
func NewNodeTestFileRunner(nodeRunner adapters.NodeRunner, projectFileStore storage.FileStore, settings NodeTestFileRunnerSettings) *NodeTestFileRunner

// CheckVersion returns node's version text (S34 NodeRunner.CheckVersion, unchanged).
func (runner *NodeTestFileRunner) CheckVersion(ctx context.Context) (string, error)

// RunTestFile runs one test file (path relative to the project root) and returns its result.
// The result's ID and Kind are empty; callers fill them. The error is non-nil only when ctx is done.
func (runner *NodeTestFileRunner) RunTestFile(ctx context.Context, testFilePath string) (models.NodeResult, error)

// NodeTestArguments returns the node arguments for one test file (R11).
func NodeTestArguments(testFilePath string) []string
```
`RunTestFile` steps, in order (first match returns): R12 file check → ctx check → R13 run error → R14 size cap →
R15 parse → R19 file-level case → R18/R20 classification → R21 exit-code check → R22 message cut.

Example. For `tests/nodes/publish.test.ts` with 6 cases of which one fails, the result is:
```json
{"id":"", "kind":"", "status":"fail",
 "metrics":{"tests":"5/6"},
 "failures":[{"assertion":"publish > 429 honours Retry-After","message":"expected 1 retry after 2 s, got 0"}]}
```
After `RunNodeTests` fills identity, `id` is `publish`, `kind` is `action` and the failure has `"node_id":"publish"`.

### 4.3 Report parser (`internal/services/node_test_report_parser.go`)
```go
// NodeTestInfraMarker starts a failure message that means "infrastructure, not behaviour" (D05).
const NodeTestInfraMarker = "[forge-infra]"
// NodeTestNameSeparator joins suite names and the test name.
const NodeTestNameSeparator = " > "
// MaxNodeTestSuiteDepth is the deepest suite nesting the parser accepts.
const MaxNodeTestSuiteDepth = 32

// NodeTestCase is one <testcase> of a JUnit report.
type NodeTestCase struct {
    Name           string // suite names and test name joined with " > "
    AtRoot         bool   // directly under <testsuites>
    Skipped        bool
    Failed         bool
    FailureType    string // <failure type>, e.g. testCodeFailure, testTimeoutFailure
    FailureMessage string // <failure message>
}

// NodeTestReport is every case of one report, in document order per level.
type NodeTestReport struct { Cases []NodeTestCase }

// NodeTestReportError means node's stdout is not a JUnit report Forge can read.
type NodeTestReportError struct { Reason string }
func (reportError *NodeTestReportError) Error() string // "node test report is malformed: <reason>"

// ParseNodeTestReport reads the JUnit XML that `node --test --test-reporter=junit` prints.
func ParseNodeTestReport(reportXML []byte) (NodeTestReport, error)

// ClassifyNodeTestCase returns the check status of one case (R18).
func ClassifyNodeTestCase(testCase NodeTestCase) models.CheckStatus
```
Unexported decode structs: `junitSuites{XMLName xml.Name "testsuites"; Cases []junitCase "testcase"; Suites []junitSuite "testsuite"}`,
`junitSuite{Name "name,attr"; Cases; Suites}`, `junitCase{Name "name,attr"; Failure *junitFailure "failure"; Skipped *junitSkipped "skipped"}`,
`junitFailure{Type "type,attr"; Message "message,attr"}`. XML comments (`<!-- tests 5 -->`) and text before the root are ignored.

The input format, as Node 22.18+ prints it (Node 24 adds a `file` attribute that is ignored):
```xml
<?xml version="1.0" encoding="utf-8"?>
<testsuites>
	<testcase name="passes" time="0.000484" classname="test"/>
	<testcase name="fails" time="0.000342" classname="test" failure="n should be 2">
		<failure type="testCodeFailure" message="n should be 2&#10;&#10;1 !== 2">[Error [ERR_TEST_FAILURE]: …]</failure>
	</testcase>
	<testcase name="skipped one" time="0.000035" classname="test"><skipped type="skipped" message="true"/></testcase>
	<testsuite name="group" time="0.000121" disabled="0" errors="0" tests="1" failures="0" skipped="0">
		<testcase name="inner" time="0.000041" classname="group"/>
	</testsuite>
	<!-- tests 4 -->
</testsuites>
```
Parsed: `passes` (pass), `fails` (fail, message `n should be 2\n\n1 !== 2`), `skipped one` (skipped), `group > inner` (pass).
A file that crashed prints one root case `<testcase name="publish.test.ts" …><failure type="testCodeFailure" message="test failed">`.

### 4.4 Exit codes
No new exit codes. `RunNodeTests` errors: 2 (`ErrInvalidInput`), the spec error's own code (3, 2 or 1), and the
context error (the caller, S54/S46, maps it, for example to exit 10). No command in this spec.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/services/node_test_report_parser.go (+ `_test.go`) | new | service (pure) | §4.3 parser, classification, decode structs | — |
| 2 | internal/services/l1_runner_service_test_file_runner.go (+ `_test.go`) | new | service | §4.2 runner, arguments, settings, message cut | internal/services/project_service.go (constructor shape) |
| 3 | internal/services/l1_runner_service.go (+ `_test.go`) | new | service | §4.1 interface, constructor, selection, RunBounded fan-out, layer building, logging | internal/services/project_service.go |
| 4 | docs/features/002-forge-v1/built/S42-l1-test-runner.md | new | docs | what was built, checks run and not run | — |

The fakes live in the test files: `fakeL1NodeRunner` (canned `NodeRunResult` per test file path, a version or a
version error, an optional run error; records calls only when the worker limit is 1, so no lock is needed) and
`existsErrorFileStore` (FileExists returns an error; `testutil.FailingFileStore.FileExists` returns `false, nil`,
`internal/testutil/testutil.go:43`, so it cannot be used for R12's error branch). The JUnit samples are Go string
constants in `node_test_report_parser_test.go`, copied from the research experiments (.work/S42/research.md #3).

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `nodeIDs` = `[" draft ", "draft"]` | one run for `draft`; one node result |
| E02 | `nodeIDs` = `["publish", "draft"]`, spec order draft, publish | results in order draft, publish |
| E03 | `nodeIDs` = `["draft", "  "]` | `ErrInvalidInput` field `node`, reason `node id is blank`, exit 2, no runs |
| E04 | `nodeIDs` = `["nope"]` | `ErrInvalidInput` reason `unknown node "nope"`, exit 2, no runs, no CheckVersion call |
| E05 | spec file missing | S05 `ErrSpecNotFound` returned unchanged (exit 3) |
| E06 | spec has zero nodes | status `unknown`, note `spec has no nodes`, no CheckVersion call, no error |
| E07 | node not installed (CheckVersion error) | every node `error_infra` with message `node is not available: …`; zero Run calls; layer `error_infra` |
| E08 | test file missing for one of three nodes | that node `unknown` with `no test file at tests/nodes/<id>.test.ts`; the others run; layer `unknown` if no fail/infra elsewhere |
| E09 | stdout `Could not find 'x.test.ts'`, exit 1 | parse error → `error_infra`, message names "malformed" |
| E10 | stdout empty, exit 0 | parse error → `error_infra` |
| E11 | stdout root `<testsuite>` (not `<testsuites>`) | parse error → `error_infra` |
| E12 | 33 nested suites | parse error `… deeper than 32 levels` → `error_infra` |
| E13 | file with a syntax error (one root case named `<id>.test.ts`, message `test failed`) | `error_infra`, message `test file stopped before reporting its tests: test failed` |
| E14 | file with zero tests (one passing root case named after the file) | `unknown`, message `test file defines no tests`; never `pass` |
| E15 | only skipped and todo cases | `unknown`; metrics `tests` `0/0`, `skipped` `<n>` |
| E16 | a case fails with `testTimeoutFailure` | that case `error_infra`; node `error_infra` unless another case is `fail` |
| E17 | a case fails with message `[forge-infra] fixture missing` | `error_infra` |
| E18 | exit 0 but one case failed | `fail` (report wins) |
| E19 | exit 1, all cases pass | `error_infra` with the exit-code failure |
| E20 | `NodeRunner.Run` returns an error (timeout, killed, not found) with ctx alive | `error_infra`, message `node did not finish: <error>` |
| E21 | ctx cancelled before `RunNodeTests` | empty layer, `context.Canceled`, zero Run calls |
| E22 | ctx cancelled while workers run | empty layer, `context.Canceled` (unstarted tasks get ctx.Err() from RunBounded) |
| E23 | stdout larger than `MaxReportBytes` | `error_infra`, not parsed |
| E24 | failure message of 10 000 characters, or with newlines and `<script>` | cut to 2000 runes ending `…`; kept as data (JSON escapes it); not logged |
| E25 | multi-byte characters at the cut point | cut on a rune boundary (valid UTF-8) |
| E26 | test named exactly like its file inside a suite (`group > publish.test.ts`) | not file-level (not at root); normal classification |
| E27 | `FileExists` returns an error | `error_infra`, message `cannot check test file …`, node not started |
| E28 | `WorkerLimit` 0 or negative | 4 workers used |
| E29 | report text before the root element (for example a warning line) | ignored; the report parses |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R16 | unit | TestParseNodeTestReportReadsCasesSuitesSkipsAndFailures | internal/services/node_test_report_parser_test.go | §4.3 sample → 4 cases with names, skipped flag, failure type and message; Node 24 sample with `file` gives the same |
| T02 | R16 | unit | TestParseNodeTestReportJoinsNestedSuiteNames | internal/services/node_test_report_parser_test.go | `a > b > c`; cases before suites per level; `AtRoot` only for root cases (E26) |
| T03 | R17 | unit | TestParseNodeTestReportRejectsMalformedReports | internal/services/node_test_report_parser_test.go | table: empty, `Could not find …`, root `<testsuite>`, broken XML, 33 levels → `*NodeTestReportError`, message prefix (E09–E12); E29 text before root parses |
| T04 | R18 | unit | TestClassifyNodeTestCaseMapsEachOutcome | internal/services/node_test_report_parser_test.go | table: skipped, todo, pass, testCodeFailure, hookFailure, testTimeoutFailure, cancelledByParent, `[forge-infra]` marker (E16, E17) |
| T05 | R11 | unit | TestRunTestFileStartsNodeWithTheJUnitReporterInTheProjectRoot | internal/services/l1_runner_service_test_file_runner_test.go | Directory, the 4 arguments in order, nil environment, 5-minute default timeout, custom timeout kept |
| T06 | R12 | unit | TestRunTestFileWithoutTheFileReturnsUnknownAndStartsNothing | internal/services/l1_runner_service_test_file_runner_test.go | E08 message; zero Run calls |
| T07 | R12 | unit | TestRunTestFileReturnsErrorInfraWhenFileCheckFails | internal/services/l1_runner_service_test_file_runner_test.go | E27 via `existsErrorFileStore` |
| T08 | R13 | unit | TestRunTestFileReturnsErrorInfraWhenNodeDoesNotFinish | internal/services/l1_runner_service_test_file_runner_test.go | E20 |
| T09 | R13, R10 | unit | TestRunTestFileReturnsTheContextErrorWhenCancelled | internal/services/l1_runner_service_test_file_runner_test.go | cancelled ctx before run and Run error with done ctx → `context.Canceled`, empty result |
| T10 | R14 | unit | TestRunTestFileRefusesAnOversizedReport | internal/services/l1_runner_service_test_file_runner_test.go | E23 with `MaxReportBytes` 64 |
| T11 | R15 | unit | TestRunTestFileReturnsErrorInfraForAnUnreadableReport | internal/services/l1_runner_service_test_file_runner_test.go | E09, E10; stderr snippet appended, cut to 300 characters |
| T12 | R19 | unit | TestRunTestFileTreatsAFileLevelCaseAsCrashOrNoTests | internal/services/l1_runner_service_test_file_runner_test.go | E13 → `error_infra`; E14 → `unknown`; never `pass` |
| T13 | R20 | unit | TestRunTestFileCombinesCasesIntoStatusFailuresAndMetrics | internal/services/l1_runner_service_test_file_runner_test.go | table: all pass → `pass` `6/6`; one fail → `fail` `5/6` + one failure; only skipped → `unknown` `0/0` `skipped` 2 (E15); `<testsuites/>` → `unknown` `report lists no tests` |
| T14 | R21 | unit | TestRunTestFileChecksTheExitCodeAgainstTheReport | internal/services/l1_runner_service_test_file_runner_test.go | E18 → `fail`; E19 → `error_infra` + exit-code failure |
| T15 | R22 | unit | TestRunTestFileCutsLongFailureMessagesOnARuneBoundary | internal/services/l1_runner_service_test_file_runner_test.go | E24, E25: 2000 runes, `…`, valid UTF-8 |
| T16 | R01, R08 | unit | TestRunNodeTestsRunsEveryNodeInSpecOrder | internal/services/l1_runner_service_test.go | 3-node spec on a memory store through S05 `NewSpecRepository`/`NewSpecService`; ids, kinds, failure node ids |
| T17 | R02 | unit | TestRunNodeTestsRunsOnlyTheChosenNodesOnce | internal/services/l1_runner_service_test.go | E01, E02: trimmed, deduplicated, spec order, Run calls only for those files |
| T18 | R03, R04 | unit | TestRunNodeTestsRejectsBlankAndUnknownNodeIDs | internal/services/l1_runner_service_test.go | table E03, E04 → `*apperrors.ErrInvalidInput` field `node`, exit 2; zero CheckVersion and Run calls |
| T19 | R05 | unit | TestRunNodeTestsReturnsTheSpecErrorUnchanged | internal/services/l1_runner_service_test.go | E05: `errors.As` finds S05's `ErrSpecNotFound`, exit 3 |
| T20 | R06 | unit | TestRunNodeTestsMarksEveryNodeErrorInfraWhenNodeIsMissing | internal/services/l1_runner_service_test.go | E07: zero Run calls; every node `error_infra`; layer `error_infra`; nil error |
| T21 | R07, R09 | unit | TestRunNodeTestsCombinesNodeStatusesIntoTheLayer | internal/services/l1_runner_service_test.go | table: all pass → `pass`; pass+fail+infra → `fail`; pass+infra → `error_infra`; pass+unknown → `unknown`; notes `node v22.18.0`, `ran 3 node test files` |
| T22 | R09 | unit | TestRunNodeTestsOnASpecWithoutNodesReturnsUnknown | internal/services/l1_runner_service_test.go | E06 |
| T23 | R07 | unit | TestRunNodeTestsRunsNodesInParallelWithTheWorkerLimit | internal/services/l1_runner_service_test.go | 8 nodes, limit 4 and limit 0 (E28) with a read-only fake; every result present and correct; passes under `go test -race` |
| T24 | R10 | unit | TestRunNodeTestsReturnsTheContextErrorWhenCancelled | internal/services/l1_runner_service_test.go | E21 and E22 (fake cancels the ctx during the first Run) → empty layer, `context.Canceled` |
| T25 | R23, R22 | unit | TestRunNodeTestsLogsStatusesButNotTestOutput | internal/services/l1_runner_service_test.go | `logger.NewWithWriter` buffer: `l1 tests finished`, one warn per `error_infra` node, no failure message text in the log |
| T26 | R01, R20 | e2e (handed to wire-wave-5, S45) | TestVerifyLayerL1ReportsEachNodeOfACompiledProject | tests/e2e/wave_05_e2e_test.go | with Node ≥ 22.18 on PATH (else NOT RUN): compile the x-posting example, run L1 through the wired service, the report has one node result per node and none is `pass` without tests |

## 8. Out of scope
- Generating the node test files (S39) and LLM-node evals / trajectory evals (S40, S41); S54 merges their `NodeResult`s with this layer.
- The `forge verify` command, thresholds and the ladder order (S54); `forge build`'s stop-at-first-failure loop (S46).
- Starting node itself (S34's `NodeRunner`), the Node version rule (S34) and installing npm packages.
- Choosing nodes from a spec diff (S52 plans the ids; this spec only accepts them).
- **Wiring (S45, wire-wave-5) must:** build `services.NewNodeTestFileRunner(nodeRunner, app.ProjectFileStore, services.DefaultNodeTestFileRunnerSettings())`
  with S34's `adapters.NodeRunner`, then `services.NewL1RunnerService(specService, nodeTestFileRunner, services.DefaultL1RunnerSettings(), logger)`,
  pass the same `*NodeTestFileRunner` to S43's `NewEdgeTestService` as its `EdgeTestFileRunner`, and add T26.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | How many node test files run at once? | 4 (`DefaultL1WorkerLimit`); the wiring spec may read a setting later. |
| Q02 | How long may one test file run? | 5 minutes per file (`DefaultNodeTestFileTimeout`). |
| Q03 | Should a cancelled run return a typed cancel error (exit 10)? | No error type here: `ctx.Err()` is returned unchanged and S54/S46 map it (D16 would allow an apperrors file, but one cancel error per caller is enough). |
| Q04 | Is a syntax error in generated code `fail` (fix loop) or `error_infra` (retry)? | `error_infra` (file-level crash, D03). S54/S62 may treat a repeated `error_infra` on one node as a fix-loop target. |
| Q05 | How does S34's `NodeRunner.Run` report a timeout? | Any returned error is `error_infra` (R13); a non-zero exit without an error is handled by R19–R21. |
| Q06 | Which environment do test files get? | `Environment` nil, so S34's runner decides what is inherited; tests use fixtures and the simulate effect gate (S39, S27). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/services/... -run 'NodeTestReport|ClassifyNodeTestCase|RunTestFile|RunNodeTests'
go test -race ./internal/services/...
gofmt -l internal/ | (! grep .)
make verify
```

## 11. Research notes
- The JUnit reporter's exact XML (root, suites only when a node has children, `failure type/message`, `skipped`, stdout ignored) — `.work/S42/research.md` #1 (D01, R16).
- One reporter to stdout and exit code 1 on any failure — `.work/S42/research.md` #2 (R11, R21).
- Local experiments found the two false-pass traps: a file with no tests and a crashed file both appear as one root case named after the file — `.work/S42/research.md` #3 (R19, D03).
