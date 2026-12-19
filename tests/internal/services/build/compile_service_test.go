package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// compileTestCheckTimeout is the --check timeout the compile service tests pass in.
const compileTestCheckTimeout = 60 * time.Second

// compileTestMainFile is the file the fake target writes, so tests can see whether anything was written.
const compileTestMainFile = "src/main.ts"

// compileCheckLine returns the line `node src/main.ts --check` prints for a good project.
func compileCheckLine(nodeCount int, specHash string) string {
	encodedHash, _ := json.Marshal(specHash) //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this helper has no *testing.T
	return `{"ok":true,"nodes":` + strconv.Itoa(nodeCount) + `,"spec_hash":` + string(encodedHash) + `}`
}

// compileFakeTarget is a CompileTarget that writes src/main.ts and returns a fixed result.
type compileFakeTarget struct {
	name           string
	warnings       []designmodels.SpecValidationProblem // reported by CheckSpec, as a target does for an older spec
	err            error
	calls          int
	receivedStore  types.FileStore
	receivedSpec   *designmodels.WorkflowSpec
	receivedIntent *intakemodels.IntentContract
}

// Name returns the target's name.
func (target *compileFakeTarget) Name() string { return target.name }

// CheckSpec reports the refusal Compile is going to return, as every real target does.
func (target *compileFakeTarget) CheckSpec(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []designmodels.SpecValidationProblem {
	var unsupportedError *builderrors.ErrCompileSpecUnsupported
	if errors.As(target.err, &unsupportedError) {
		return []designmodels.SpecValidationProblem{{Path: unsupportedError.Field, Message: unsupportedError.Error()}}
	}
	return target.warnings
}

// Compile records what it got, writes src/main.ts and returns a result for the x_posting spec.
func (target *compileFakeTarget) Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out types.FileStore) (buildmodels.CompileResult, error) {
	target.calls++
	target.receivedStore = out
	target.receivedSpec = spec
	target.receivedIntent = intent
	if target.err != nil {
		return buildmodels.CompileResult{}, target.err
	}
	if err := out.WriteFile(compileTestMainFile, []byte("// main\n")); err != nil {
		return buildmodels.CompileResult{}, err
	}
	return buildmodels.CompileResult{
		Target:         target.name,
		OutDirectory:   out.RootDirectory(),
		Files:          []string{compileTestMainFile},
		TemplatedFiles: 1,
		LLMOwnedFiles:  []string{},
		KeptFiles:      []string{},
		SpecHash:       typeScriptTargetTestHash,
		SpecID:         spec.ID,
		NodeCount:      len(spec.Nodes),
	}, nil
}

// compileFakeNodeRunner is a NodeRunner with a canned version and a canned --check answer.
type compileFakeNodeRunner struct {
	version       string
	versionError  error
	versionCalls  int
	runResult     types.NodeRunResult
	runError      error
	runRequests   []types.NodeRunRequest
	runRequestCtx []context.Context
}

// Run records the request and returns the canned answer.
func (runner *compileFakeNodeRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.runRequests = append(runner.runRequests, request)
	runner.runRequestCtx = append(runner.runRequestCtx, ctx)
	return runner.runResult, runner.runError
}

// CheckVersion counts the call and returns the canned version.
func (runner *compileFakeNodeRunner) CheckVersion(ctx context.Context) (string, error) {
	runner.versionCalls++
	return runner.version, runner.versionError
}

// compileFakeSpecService returns a fixed spec, a load error or fixed problems. CheckSpec goes to realChecker
// when it is set. Other SpecService methods are not used by compile.
type compileFakeSpecService struct {
	types.SpecService
	spec         *designmodels.WorkflowSpec
	getError     error
	problems     []designmodels.SpecValidationProblem
	realChecker  types.SpecService
	getSpecPaths []string
}

// GetSpec records the path and returns the fixed spec or error.
func (service *compileFakeSpecService) GetSpec(path string) (*designmodels.WorkflowSpec, error) {
	service.getSpecPaths = append(service.getSpecPaths, path)
	return service.spec, service.getError
}

// CheckSpec returns the fixed problems, or asks the real spec service.
func (service *compileFakeSpecService) CheckSpec(spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	if service.realChecker != nil {
		return service.realChecker.CheckSpec(spec)
	}
	return service.problems
}

// compileFakeIntentService returns a fixed intent or error.
type compileFakeIntentService struct {
	types.IntentService
	intent   *intakemodels.IntentContract
	getError error
	calls    int
}

// GetIntent counts the call and returns the fixed intent or error.
func (service *compileFakeIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	service.calls++
	return service.intent, service.getError
}

// compileServiceFixture holds every fake one compile service test needs.
type compileServiceFixture struct {
	specService       *compileFakeSpecService
	intentService     *compileFakeIntentService
	targets           []types.CompileTarget
	typeScriptTarget  *compileFakeTarget
	nodeRunner        *compileFakeNodeRunner
	pythonCheck       types.PythonCheckSettings
	projectStore      *storage.MemoryFileStore
	openedDirectories []string
	outputStores      map[string]*storage.MemoryFileStore
	logOutput         *bytes.Buffer
}

// newCompileServiceFixture returns fakes for a compile that succeeds: x_posting spec, job-search intent, a
// "typescript" target, node v22.18.0 and a good --check line.
func newCompileServiceFixture() *compileServiceFixture {
	typeScriptTarget := &compileFakeTarget{name: buildmodels.CompileTargetTypeScript}
	return &compileServiceFixture{
		specService:      &compileFakeSpecService{spec: newXPostingCompileSpec()},
		intentService:    &compileFakeIntentService{intent: testutil.NewJobSearchIntent()},
		targets:          []types.CompileTarget{typeScriptTarget},
		typeScriptTarget: typeScriptTarget,
		nodeRunner: &compileFakeNodeRunner{
			version:   "v22.18.0",
			runResult: types.NodeRunResult{ExitCode: 0, Stdout: []byte(compileCheckLine(5, typeScriptTargetTestHash) + "\n")},
		},
		projectStore: storage.NewMemoryFileStore(),
		outputStores: map[string]*storage.MemoryFileStore{},
		logOutput:    &bytes.Buffer{},
	}
}

// openOutputStore records the folder and returns a fresh memory store for it.
func (fixture *compileServiceFixture) openOutputStore(directory string) types.FileStore {
	fixture.openedDirectories = append(fixture.openedDirectories, directory)
	outputStore := storage.NewMemoryFileStore()
	fixture.outputStores[directory] = outputStore
	return outputStore
}

// build makes the compile service from the fixture, failing the test on a constructor error.
func (fixture *compileServiceFixture) build(t *testing.T) types.CompileService {
	t.Helper()

	logger := slog.New(slog.NewJSONHandler(fixture.logOutput, &slog.HandlerOptions{Level: slog.LevelDebug}))
	compileService, err := compiletarget.NewCompileService(fixture.specService, fixture.intentService, fixture.targets, fixture.projectStore,
		fixture.openOutputStore, fixture.nodeRunner, fixture.pythonCheck, compileTestCheckTimeout, logger)
	if err != nil {
		t.Fatalf("could not build the compile service: %v", err)
	}
	return compileService
}

// compileExpectProjectStoreEmpty fails the test when the fake target wrote into the project store.
func compileExpectProjectStoreEmpty(t *testing.T, fixture *compileServiceFixture) {
	t.Helper()

	exists, err := fixture.projectStore.FileExists(compileTestMainFile)
	if err != nil || exists {
		t.Errorf("expected nothing written, got exists=%v err=%v", exists, err)
	}
	if fixture.typeScriptTarget.calls != 0 {
		t.Errorf("expected the target not to run, it ran %d times", fixture.typeScriptTarget.calls)
	}
}

// compileExpectExitCode fails the test unless err asks for that exit code.
func compileExpectExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()

	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// T05 (R04, E06, E07, E11, E12): v22.18.0 and newer is accepted (a pre-release suffix is ignored); older is
// ErrNodeTooOld; anything that is not vMAJOR.MINOR.PATCH is ErrNodeVersionUnreadable.
func TestGuardNodeVersionAcceptsAndRejectsVersions(t *testing.T) {
	testCases := []struct {
		versionText    string
		expectedResult string
	}{
		{versionText: "v22.18.0", expectedResult: "ok"},
		{versionText: "v22.18.1", expectedResult: "ok"},
		{versionText: "v24.0.0-nightly2026", expectedResult: "ok"},
		{versionText: "v23.6.0", expectedResult: "ok"},
		{versionText: "v22.18.0-rc.1", expectedResult: "ok"},
		{versionText: "v99999999999.0.0", expectedResult: "ok"},
		{versionText: "v22.17.9", expectedResult: "too old"},
		{versionText: "v20.11.1", expectedResult: "too old"},
		{versionText: "22.18.0", expectedResult: "unreadable"},
		{versionText: "garbage", expectedResult: "unreadable"},
		{versionText: "", expectedResult: "unreadable"},
		{versionText: "v22.18", expectedResult: "unreadable"},
		{versionText: "v22.18.0.1", expectedResult: "unreadable"},
		{versionText: "v99999999999999999999.0.0", expectedResult: "unreadable"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.versionText, func(t *testing.T) {
			err := compiletarget.GuardNodeVersion("node", testCase.versionText)

			compileExpectVersionResult(t, err, testCase.versionText, testCase.expectedResult)
		})
	}
	tooOldMessage := compiletarget.GuardNodeVersion("node", "v20.11.1")
	if tooOldMessage == nil || tooOldMessage.Error() != "node v20.11.1 is too old; Forge needs v22.18.0 or newer" {
		t.Errorf("unexpected too-old message: %v", tooOldMessage)
	}
	unreadableMessage := compiletarget.GuardNodeVersion("node", "garbage")
	if unreadableMessage == nil || unreadableMessage.Error() != `cannot read the node version from "garbage"` {
		t.Errorf("unexpected unreadable message: %v", unreadableMessage)
	}
}

// compileExpectVersionResult checks one GuardNodeVersion result: ok, too old or unreadable (exit 9 for both).
func compileExpectVersionResult(t *testing.T, err error, versionText string, expectedResult string) {
	t.Helper()

	if expectedResult == "ok" {
		if err != nil {
			t.Errorf("expected %q to be accepted, got %v", versionText, err)
		}
		return
	}
	compileExpectExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
	if expectedResult == "too old" {
		var tooOldError *builderrors.ErrNodeTooOld
		if !errors.As(err, &tooOldError) || tooOldError.Found != versionText {
			t.Errorf("expected ErrNodeTooOld found %q, got %v", versionText, err)
		}
		return
	}
	var unreadableError *builderrors.ErrNodeVersionUnreadable
	if !errors.As(err, &unreadableError) || unreadableError.Output != versionText {
		t.Errorf("expected ErrNodeVersionUnreadable with output %q, got %v", versionText, err)
	}
}

// T26 (R02, E01): an unknown target is ErrUnknownCompileTarget listing the known names in byte order; node is
// not run and nothing is written.
func TestCompileWithUnknownTargetListsKnownTargets(t *testing.T) {
	fixture := newCompileServiceFixture()
	fixture.targets = append(fixture.targets, &compileFakeTarget{name: "agent_sdk"})
	compileService := fixture.build(t)

	_, err := compileService.Compile(context.Background(), "n8n", "")

	var unknownTargetError *builderrors.ErrUnknownCompileTarget
	if !errors.As(err, &unknownTargetError) {
		t.Fatalf("expected ErrUnknownCompileTarget, got %v", err)
	}
	if !reflect.DeepEqual(unknownTargetError.Known, []string{"agent_sdk", "typescript"}) {
		t.Errorf("expected known targets in byte order, got %v", unknownTargetError.Known)
	}
	if err.Error() != `unknown compile target "n8n"; known targets: agent_sdk, typescript` {
		t.Errorf("unexpected message %q", err.Error())
	}
	compileExpectExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	if fixture.nodeRunner.versionCalls != 0 || len(fixture.nodeRunner.runRequests) != 0 {
		t.Error("expected node not to run for an unknown target")
	}
	compileExpectProjectStoreEmpty(t, fixture)
	if names := compileService.TargetNames(); !reflect.DeepEqual(names, []string{"agent_sdk", "typescript"}) {
		t.Errorf("expected TargetNames in byte order, got %v", names)
	}
}

// T51 (R02, §4.4, E06): an empty target name means typescript; other names must match exactly (no case folding,
// no trimming).
func TestCompileTargetNameMatchesExactly(t *testing.T) {
	testCases := []struct {
		name          string
		targetName    string
		expectUnknown bool
	}{
		{name: "empty means typescript", targetName: ""},
		{name: "exact name", targetName: "typescript"},
		{name: "other case", targetName: "TypeScript", expectUnknown: true},
		{name: "surrounding spaces", targetName: " typescript ", expectUnknown: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newCompileServiceFixture()
			compileService := fixture.build(t)

			result, err := compileService.Compile(context.Background(), testCase.targetName, "")

			if testCase.expectUnknown {
				var unknownTargetError *builderrors.ErrUnknownCompileTarget
				if !errors.As(err, &unknownTargetError) || unknownTargetError.Name != testCase.targetName {
					t.Fatalf("expected ErrUnknownCompileTarget naming %q, got %v", testCase.targetName, err)
				}
				return
			}
			if err != nil || result.Target != buildmodels.CompileTargetTypeScript {
				t.Errorf("expected the typescript target, got %+v and %v", result, err)
			}
		})
	}
}

// T27 (R03, E01, E02, E03): no --out writes into the project store; --out opens a store at that folder (spaces
// kept); a blank --out is ErrInvalidInput naming out, before node runs or anything is written.
func TestCompileUsesTheOutDirectoryStore(t *testing.T) {
	testCases := []struct {
		name         string
		outDirectory string
		expectBlank  bool
	}{
		{name: "no out", outDirectory: ""},
		{name: "out", outDirectory: "out"},
		{name: "out with a space", outDirectory: "my project"},
		{name: "spaces", outDirectory: "   ", expectBlank: true},
		{name: "tab", outDirectory: "\t", expectBlank: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newCompileServiceFixture()
			compileService := fixture.build(t)

			_, err := compileService.Compile(context.Background(), "typescript", testCase.outDirectory)

			if testCase.expectBlank {
				compileExpectBlankOut(t, fixture, err)
				return
			}
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			compileExpectOutputStore(t, fixture, testCase.outDirectory)
		})
	}
}

// compileExpectBlankOut checks the blank --out error and that nothing happened.
func compileExpectBlankOut(t *testing.T, fixture *compileServiceFixture, err error) {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) || invalidInputError.Field != "out" {
		t.Fatalf("expected ErrInvalidInput naming out, got %v", err)
	}
	if err.Error() != "invalid out: must not be blank" {
		t.Errorf("unexpected message %q", err.Error())
	}
	if len(fixture.openedDirectories) != 0 || fixture.nodeRunner.versionCalls != 0 {
		t.Error("expected no store opened and node not run")
	}
	compileExpectProjectStoreEmpty(t, fixture)
}

// compileExpectOutputStore checks that the target wrote into the right store.
func compileExpectOutputStore(t *testing.T, fixture *compileServiceFixture, outDirectory string) {
	t.Helper()

	if outDirectory == "" {
		if len(fixture.openedDirectories) != 0 || fixture.typeScriptTarget.receivedStore != types.FileStore(fixture.projectStore) {
			t.Errorf("expected the project store, opened %v", fixture.openedDirectories)
		}
		return
	}
	if !reflect.DeepEqual(fixture.openedDirectories, []string{outDirectory}) {
		t.Fatalf("expected one store opened at %q, got %v", outDirectory, fixture.openedDirectories)
	}
	if fixture.typeScriptTarget.receivedStore != types.FileStore(fixture.outputStores[outDirectory]) {
		t.Error("expected the target to write into the --out store")
	}
}

// T28 (R04, E04, E05, E13): a missing node, an old node or a failing `node --version` stops the compile before
// anything is written; the runner's ErrNodeVersionUnreadable comes back unchanged.
func TestCompileStopsBeforeWritingWhenNodeIsMissingOrOld(t *testing.T) {
	startError := &exec.Error{Name: "node", Err: exec.ErrNotFound}
	pathStartError := &fs.PathError{Op: "fork/exec", Path: "/opt/node22/bin/node", Err: fs.ErrNotExist}
	plainStartError := errors.New("permission denied")
	unreadableError := builderrors.NewErrNodeVersionUnreadable("node", "bad option")
	testCases := []struct {
		name         string
		version      string
		versionError error
		checkError   func(t *testing.T, err error)
	}{
		{name: "start error", versionError: startError, checkError: func(t *testing.T, err error) {
			t.Helper()

			compileExpectNodeNotInstalled(t, err, startError, "node")
		}},
		{name: "start error naming a path", versionError: pathStartError, checkError: func(t *testing.T, err error) {
			t.Helper()

			compileExpectNodeNotInstalled(t, err, pathStartError, "/opt/node22/bin/node")
		}},
		{name: "start error naming no program", versionError: plainStartError, checkError: func(t *testing.T, err error) {
			t.Helper()

			compileExpectNodeNotInstalled(t, err, plainStartError, "node")
		}},
		{name: "too old", version: "v20.11.1", checkError: func(t *testing.T, err error) {
			t.Helper()

			var tooOldError *builderrors.ErrNodeTooOld
			if !errors.As(err, &tooOldError) {
				t.Errorf("expected ErrNodeTooOld, got %v", err)
			}
		}},
		{name: "version exits 1", versionError: unreadableError, checkError: func(t *testing.T, err error) {
			t.Helper()

			if !errors.Is(err, unreadableError) {
				t.Errorf("expected the runner's ErrNodeVersionUnreadable unchanged, got %v", err)
			}
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newCompileServiceFixture()
			fixture.nodeRunner.version = testCase.version
			fixture.nodeRunner.versionError = testCase.versionError
			compileService := fixture.build(t)

			_, err := compileService.Compile(context.Background(), "typescript", "")

			testCase.checkError(t, err)
			compileExpectExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
			compileExpectProjectStoreEmpty(t, fixture)
			if len(fixture.nodeRunner.runRequests) != 0 {
				t.Error("expected no --check run")
			}
		})
	}
}

// compileExpectNodeNotInstalled fails the test unless err is ErrNodeNotInstalled naming that program and keeping the cause.
func compileExpectNodeNotInstalled(t *testing.T, err error, cause error, expectedCommand string) {
	t.Helper()

	var notInstalledError *builderrors.ErrNodeNotInstalled
	if !errors.As(err, &notInstalledError) || !errors.Is(err, cause) {
		t.Fatalf("expected ErrNodeNotInstalled keeping the start error, got %v", err)
	}
	if notInstalledError.Command != expectedCommand {
		t.Errorf("expected the command %q, got %q", expectedCommand, notInstalledError.Command)
	}
}

// T59 (R04, §5, Q03, E35): node is checked before the spec is read, so a missing node hides a missing spec (exit 9).
func TestCompileChecksNodeBeforeReadingTheSpec(t *testing.T) {
	fixture := newCompileServiceFixture()
	fixture.nodeRunner.versionError = &exec.Error{Name: "node", Err: exec.ErrNotFound}
	fixture.specService.getError = designerrors.NewErrSpecNotFound(".forge/spec.yaml")
	compileService := fixture.build(t)

	_, err := compileService.Compile(context.Background(), "typescript", "")

	compileExpectExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
	if len(fixture.specService.getSpecPaths) != 0 {
		t.Errorf("expected the spec not to be read before the node check, read %v", fixture.specService.getSpecPaths)
	}
}

// T29 (R05, R06, E08, E09, E10): spec and intent load errors come back unchanged; spec problems are
// ErrCompileSpecInvalid with the count and the first problem; nothing is written in any case.
func TestCompilePassesSpecAndIntentErrorsThrough(t *testing.T) {
	specNotFound := designerrors.NewErrSpecNotFound(".forge/spec.yaml")
	intentNotFound := intakeerrors.NewErrIntentNotFound(".forge/intent.yaml")
	problems := []designmodels.SpecValidationProblem{
		{Path: "nodes[2].effects", Message: "must be one of none, read, write, external_write"},
		{Path: "nodes[3].id", Message: "node id must match [a-z][a-z0-9_]*"},
		{Path: "edges[0]", Message: "unknown node"},
	}
	testCases := []struct {
		name             string
		prepare          func(fixture *compileServiceFixture)
		expectedExitCode int
		checkError       func(t *testing.T, err error)
	}{
		{name: "spec missing", prepare: func(fixture *compileServiceFixture) { fixture.specService.getError = specNotFound }, expectedExitCode: sharederrors.ExitCodeNotFound, checkError: func(t *testing.T, err error) {
			t.Helper()

			if !errors.Is(err, specNotFound) {
				t.Errorf("expected ErrSpecNotFound unchanged, got %v", err)
			}
		}},
		{name: "spec invalid", prepare: func(fixture *compileServiceFixture) { fixture.specService.problems = problems }, expectedExitCode: sharederrors.ExitCodeInvalidInput, checkError: func(t *testing.T, err error) {
			t.Helper()

			var invalidError *builderrors.ErrCompileSpecInvalid
			if !errors.As(err, &invalidError) || invalidError.ProblemCount != 3 || invalidError.FirstPath != "nodes[2].effects" || invalidError.FirstMessage != problems[0].Message {
				t.Errorf("expected ErrCompileSpecInvalid with 3 problems and the first one, got %v", err)
			}
			expectedMessage := "spec.yaml has 3 problems; first: nodes[2].effects: must be one of none, read, write, external_write; ask Forge in the chat to fix the design"
			if err != nil && err.Error() != expectedMessage {
				t.Errorf("expected %q, got %q", expectedMessage, err.Error())
			}
		}},
		{name: "intent missing", prepare: func(fixture *compileServiceFixture) { fixture.intentService.getError = intentNotFound }, expectedExitCode: sharederrors.ExitCodeNotFound, checkError: func(t *testing.T, err error) {
			t.Helper()

			if !errors.Is(err, intentNotFound) {
				t.Errorf("expected ErrIntentNotFound unchanged, got %v", err)
			}
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newCompileServiceFixture()
			testCase.prepare(fixture)
			compileService := fixture.build(t)

			_, err := compileService.Compile(context.Background(), "typescript", "")

			testCase.checkError(t, err)
			compileExpectExitCode(t, err, testCase.expectedExitCode)
			compileExpectProjectStoreEmpty(t, fixture)
		})
	}
}

// T55 (R06, E20, E21): S05's real CheckSpec stops a spec with no nodes or with a node id that would escape the
// output folder, before the target runs.
func TestCompileRejectsSpecsS05Refuses(t *testing.T) {
	realSpecService := design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
	testCases := []struct {
		name       string
		changeSpec func(spec *designmodels.WorkflowSpec)
	}{
		{name: "no nodes", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes = nil; spec.Edges = nil }},
		{name: "path traversal id", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[0].ID = "../evil"; spec.Edges[0][0] = "../evil" }},
		{name: "slash in id", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[0].ID = "a/b"; spec.Edges[0][0] = "a/b" }},
		{name: "uppercase id", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[0].ID = "NextPost"; spec.Edges[0][0] = "NextPost" }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newCompileServiceFixture()
			testCase.changeSpec(fixture.specService.spec)
			fixture.specService.realChecker = realSpecService
			compileService := fixture.build(t)

			_, err := compileService.Compile(context.Background(), "typescript", "")

			var invalidError *builderrors.ErrCompileSpecInvalid
			if !errors.As(err, &invalidError) || invalidError.ProblemCount < 1 {
				t.Fatalf("expected ErrCompileSpecInvalid, got %v", err)
			}
			compileExpectProjectStoreEmpty(t, fixture)
		})
	}
}

// T30 (R01, R26, D16): after the target writes, node runs `src/main.ts --check` in the output root with the
// 60 s timeout and Forge's environment; a good line sets Checked and NodeVersion. A target that is not
// typescript is neither version-checked nor checked.
func TestCompileCheckRunsMainWithCheckFlag(t *testing.T) {
	fixture := newCompileServiceFixture()
	compileService := fixture.build(t)
	otherFixture := newCompileServiceFixture()
	otherTarget := &compileFakeTarget{name: "agent_sdk"}
	otherFixture.targets = []types.CompileTarget{otherFixture.typeScriptTarget, otherTarget}
	otherService := otherFixture.build(t)

	result, err := compileService.Compile(context.Background(), "typescript", "")
	otherResult, otherError := otherService.Compile(context.Background(), "agent_sdk", "")

	if err != nil || otherError != nil {
		t.Fatalf("expected no errors, got %v and %v", err, otherError)
	}
	if len(fixture.nodeRunner.runRequests) != 1 {
		t.Fatalf("expected one node run, got %d", len(fixture.nodeRunner.runRequests))
	}
	request := fixture.nodeRunner.runRequests[0]
	if !reflect.DeepEqual(request.Arguments, []string{"src/main.ts", "--check"}) || request.Directory != fixture.projectStore.RootDirectory() {
		t.Errorf("expected src/main.ts --check in %q, got %+v", fixture.projectStore.RootDirectory(), request)
	}
	if request.Timeout != compileTestCheckTimeout || request.Environment != nil {
		t.Errorf("expected the 60s timeout and a nil environment, got %v and %q", request.Timeout, request.Environment)
	}
	if !result.Checked || result.NodeVersion != "v22.18.0" || result.SpecHash != typeScriptTargetTestHash {
		t.Errorf("expected a checked result with node v22.18.0, got %+v", result)
	}
	if otherFixture.nodeRunner.versionCalls != 0 || len(otherFixture.nodeRunner.runRequests) != 0 || otherResult.Checked {
		t.Errorf("expected no node for a target that is not typescript, got %+v", otherResult)
	}
}

// T31 (R26, E15, E19, E32–E34): a failing check is ErrCompileCheckFailed (exit 6) with the exit code and a detail
// of at most 200 characters, and the written files stay; node that cannot start is ErrNodeNotInstalled (exit 9).
func TestCompileCheckFailuresReturnCheckFailed(t *testing.T) {
	goodLine := compileCheckLine(5, typeScriptTargetTestHash)
	testCases := []struct {
		name             string
		runResult        types.NodeRunResult
		runError         error
		expectedExitCode int
		expectedCheck    int
		expectedDetail   string
	}{
		{name: "exit 1", runResult: types.NodeRunResult{ExitCode: 1, Stderr: []byte("file:///x/src/main.ts:3\nSyntaxError: Unexpected token\n\n")}, expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedCheck: 1, expectedDetail: "SyntaxError: Unexpected token"},
		{name: "wrong count", runResult: types.NodeRunResult{Stdout: []byte(compileCheckLine(4, typeScriptTargetTestHash) + "\n")}, expectedExitCode: sharederrors.ExitCodeCheckFailed},
		{name: "wrong hash", runResult: types.NodeRunResult{Stdout: []byte(compileCheckLine(5, strings.Repeat("f", 64)) + "\n")}, expectedExitCode: sharederrors.ExitCodeCheckFailed},
		{name: "not JSON", runResult: types.NodeRunResult{Stdout: []byte("hello\n" + goodLine + "\n")}, expectedExitCode: sharederrors.ExitCodeCheckFailed},
		{name: "long stderr line", runResult: types.NodeRunResult{ExitCode: 1, Stderr: []byte(strings.Repeat("e", 300) + "\n")}, expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedCheck: 1, expectedDetail: strings.Repeat("e", 200)},
		{name: "killed by a signal", runResult: types.NodeRunResult{ExitCode: -1}, expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedCheck: -1},
		{name: "timeout", runError: context.DeadlineExceeded, expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedDetail: "timed out after 60s"},
		{name: "cannot start", runError: &exec.Error{Name: "node", Err: exec.ErrNotFound}, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newCompileServiceFixture()
			fixture.nodeRunner.runResult = testCase.runResult
			fixture.nodeRunner.runError = testCase.runError
			compileService := fixture.build(t)

			_, err := compileService.Compile(context.Background(), "typescript", "")

			compileExpectExitCode(t, err, testCase.expectedExitCode)
			if exists, _ := fixture.projectStore.FileExists(compileTestMainFile); !exists {
				t.Error("expected the written files to stay")
			}
			if testCase.expectedExitCode == sharederrors.ExitCodeDependencyUnavailable {
				var notInstalledError *builderrors.ErrNodeNotInstalled
				if !errors.As(err, &notInstalledError) {
					t.Errorf("expected ErrNodeNotInstalled, got %v", err)
				}
				return
			}
			compileExpectCheckFailed(t, err, testCase.runError == nil, testCase.expectedCheck, testCase.expectedDetail)
		})
	}
}

// compileExpectCheckFailed checks an ErrCompileCheckFailed: the exit code (when node ran), the detail (when given)
// and the 200-character limit.
func compileExpectCheckFailed(t *testing.T, err error, nodeRan bool, expectedCheckExitCode int, expectedDetail string) {
	t.Helper()

	var checkFailedError *builderrors.ErrCompileCheckFailed
	if !errors.As(err, &checkFailedError) {
		t.Fatalf("expected ErrCompileCheckFailed, got %v", err)
	}
	if nodeRan && checkFailedError.ExitCode != expectedCheckExitCode {
		t.Errorf("expected node exit code %d, got %d", expectedCheckExitCode, checkFailedError.ExitCode)
	}
	if expectedDetail != "" && checkFailedError.Detail != expectedDetail {
		t.Errorf("expected detail %q, got %q", expectedDetail, checkFailedError.Detail)
	}
	if utf8.RuneCountInString(checkFailedError.Detail) > 200 {
		t.Errorf("expected a detail of at most 200 characters, got %d", utf8.RuneCountInString(checkFailedError.Detail))
	}
}

// T52 (R26, E15, E40): a cancelled context during the check comes back as the context error, never as
// "node is not installed".
func TestCompileReturnsAContextCancelUnchanged(t *testing.T) {
	fixture := newCompileServiceFixture()
	fixture.nodeRunner.runError = context.Canceled
	compileService := fixture.build(t)

	_, err := compileService.Compile(context.Background(), "typescript", "")

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	var notInstalledError *builderrors.ErrNodeNotInstalled
	if errors.As(err, &notInstalledError) {
		t.Error("expected a cancel not to be reported as node not installed")
	}
}

// T53 (R26, E16, E17): only the first stdout line counts, and it must be exactly the check JSON; later lines and
// a CRLF ending are fine; another key order, spaces, a BOM or ok:false fail.
func TestEvaluateCompileCheckReadsOnlyTheFirstStdoutLine(t *testing.T) {
	goodLine := compileCheckLine(5, typeScriptTargetTestHash)
	testCases := []struct {
		name     string
		stdout   string
		expectOK bool
	}{
		{name: "exact line", stdout: goodLine + "\n", expectOK: true},
		{name: "exact line without a newline", stdout: goodLine, expectOK: true},
		{name: "later lines are ignored", stdout: goodLine + "\nwarning: something\n", expectOK: true},
		{name: "CRLF ending", stdout: goodLine + "\r\n", expectOK: true},
		{name: "leading space", stdout: " " + goodLine + "\n"},
		{name: "other key order", stdout: `{"nodes":5,"ok":true,"spec_hash":"` + typeScriptTargetTestHash + `"}` + "\n"},
		{name: "byte order mark", stdout: "\ufeff" + goodLine + "\n"},
		{name: "ok false", stdout: strings.Replace(goodLine, `"ok":true`, `"ok":false`, 1) + "\n"},
		{name: "empty", stdout: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := compiletarget.EvaluateCompileCheck(types.NodeRunResult{ExitCode: 0, Stdout: []byte(testCase.stdout)}, 5, typeScriptTargetTestHash, "typescript")

			if testCase.expectOK {
				if err != nil {
					t.Errorf("expected the check to pass, got %v", err)
				}
				return
			}
			var checkFailedError *builderrors.ErrCompileCheckFailed
			if !errors.As(err, &checkFailedError) || checkFailedError.ExitCode != 0 {
				t.Errorf("expected ErrCompileCheckFailed with node exit 0, got %v", err)
			}
		})
	}
}

// T54 (R26, §4.2, E18): the detail is the last non-blank stderr line, cut to 200 characters by rune so it stays
// valid UTF-8; no non-blank line gives an empty detail; control characters print as ?.
func TestEvaluateCompileCheckDetailIsTheLastStderrLineCutByRune(t *testing.T) {
	testCases := []struct {
		name           string
		stderr         string
		expectedDetail string
	}{
		{name: "only blank lines", stderr: "  \n\t\n\n", expectedDetail: ""},
		{name: "unicode cut by rune", stderr: "first\n" + strings.Repeat("é", 300) + "\n\n", expectedDetail: strings.Repeat("é", 200)},
		{name: "last non-blank line", stderr: "one\ntwo\n   \n", expectedDetail: "two"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := compiletarget.EvaluateCompileCheck(types.NodeRunResult{ExitCode: 1, Stderr: []byte(testCase.stderr)}, 5, typeScriptTargetTestHash, "typescript")

			var checkFailedError *builderrors.ErrCompileCheckFailed
			if !errors.As(err, &checkFailedError) {
				t.Fatalf("expected ErrCompileCheckFailed, got %v", err)
			}
			if checkFailedError.Detail != testCase.expectedDetail || !utf8.ValidString(err.Error()) {
				t.Errorf("expected detail %q and a valid UTF-8 message, got %q", testCase.expectedDetail, checkFailedError.Detail)
			}
		})
	}
	controlError := compiletarget.EvaluateCompileCheck(types.NodeRunResult{ExitCode: 1, Stderr: []byte("bad\x1b[31mline\n")}, 5, typeScriptTargetTestHash, "typescript")
	if controlError == nil || strings.Contains(controlError.Error(), "\x1b") || !strings.Contains(controlError.Error(), "bad?[31mline") {
		t.Errorf("expected control characters printed as ?, got %q", controlError)
	}
	if controlError != nil && !strings.HasPrefix(controlError.Error(), "the compiled project does not load (node exit 1): ") {
		t.Errorf("unexpected message %q", controlError.Error())
	}
}

// D1669: node ends every uncaught error with its version, so the detail is node's error line, never the
// "Node.js v…" footer.
func TestEvaluateCompileCheckDetailIsNodesErrorLineNotItsVersionFooter(t *testing.T) {
	syntaxErrorStderr := "file:///project/src/nodes/compose/body.ts:153\n    .replace(/[\n             ^\n\n" +
		"SyntaxError: Invalid regular expression: missing /\n    at compileSourceTextModule (node:internal/modules/esm/utils:319:16)\n\n" +
		"Node.js v24.22.0\n"
	moduleErrorStderr := "node:internal/modules/esm/resolve:873\n  throw new ERR_MODULE_NOT_FOUND(packageName);\n        ^\n\n" +
		"Error [ERR_MODULE_NOT_FOUND]: Cannot find package 'zod' imported from /project/src/main.ts\n    at packageResolve (node:internal)\n\n" +
		"Node.js v24.22.0\n"
	testCases := []struct {
		name           string
		stderr         string
		expectedDetail string
	}{
		{name: "syntax error under its code excerpt", stderr: syntaxErrorStderr,
			expectedDetail: "SyntaxError: Invalid regular expression: missing /"},
		{name: "error with a code", stderr: moduleErrorStderr,
			expectedDetail: "Error [ERR_MODULE_NOT_FOUND]: Cannot find package 'zod' imported from /project/src/main.ts"},
		{name: "no error line skips the version footer", stderr: "the check refused to start\n\nNode.js v24.22.0\n",
			expectedDetail: "the check refused to start"},
		{name: "only the version footer", stderr: "Node.js v24.22.0\n", expectedDetail: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := compiletarget.EvaluateCompileCheck(types.NodeRunResult{ExitCode: 1, Stderr: []byte(testCase.stderr)}, 5, typeScriptTargetTestHash, "typescript")

			var checkFailedError *builderrors.ErrCompileCheckFailed
			if !errors.As(err, &checkFailedError) {
				t.Fatalf("expected ErrCompileCheckFailed, got %v", err)
			}
			if checkFailedError.Detail != testCase.expectedDetail {
				t.Errorf("expected detail %q, got %q", testCase.expectedDetail, checkFailedError.Detail)
			}
		})
	}
}

// compileLogRecords parses the JSON log lines of a fixture.
func compileLogRecords(t *testing.T, logOutput *bytes.Buffer) []map[string]any {
	t.Helper()

	records := []map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(logOutput.String()), "\n") {
		if line == "" {
			continue
		}
		record := map[string]any{}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("could not parse log line %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

// compileRecordsAtLevel returns the records of one level.
func compileRecordsAtLevel(records []map[string]any, level string) []map[string]any {
	matching := []map[string]any{}
	for _, record := range records {
		if record["level"] == level {
			matching = append(matching, record)
		}
	}
	return matching
}

// compileRecordHasValue reports whether any attribute of a record has that value.
func compileRecordHasValue(record map[string]any, value any) bool {
	for key, attributeValue := range record {
		if key != "msg" && attributeValue == value {
			return true
		}
	}
	return false
}

// T32 (R34, E39): a failed compile logs once at error level with the target and the error code; a good compile
// logs at info level with the target and the file counts and logs no error.
func TestCompileLogsFailureOnceAndSuccessAtInfo(t *testing.T) {
	failingFixture := newCompileServiceFixture()
	failingFixture.specService.problems = []designmodels.SpecValidationProblem{{Path: "nodes[0].id", Message: "bad"}}
	failingService := failingFixture.build(t)
	goodFixture := newCompileServiceFixture()
	goodService := goodFixture.build(t)

	_, failingError := failingService.Compile(context.Background(), "typescript", "")
	_, goodError := goodService.Compile(context.Background(), "typescript", "")

	if failingError == nil || goodError != nil {
		t.Fatalf("expected one failure and one success, got %v and %v", failingError, goodError)
	}
	errorRecords := compileRecordsAtLevel(compileLogRecords(t, failingFixture.logOutput), "ERROR")
	if len(errorRecords) != 1 {
		t.Fatalf("expected exactly one error record, got %d: %s", len(errorRecords), failingFixture.logOutput.String())
	}
	if !compileRecordHasValue(errorRecords[0], "typescript") || !compileRecordHasValue(errorRecords[0], "compile_spec_invalid") {
		t.Errorf("expected the error record to hold the target and the error code, got %v", errorRecords[0])
	}
	goodRecords := compileLogRecords(t, goodFixture.logOutput)
	if len(compileRecordsAtLevel(goodRecords, "ERROR")) != 0 {
		t.Errorf("expected no error records on success, got %s", goodFixture.logOutput.String())
	}
	infoRecords := compileRecordsAtLevel(goodRecords, "INFO")
	if len(infoRecords) == 0 || !compileRecordHasValue(infoRecords[len(infoRecords)-1], "typescript") || !compileRecordHasValue(infoRecords[len(infoRecords)-1], float64(1)) {
		t.Errorf("expected an info record with the target and the file count, got %s", goodFixture.logOutput.String())
	}
}

// T32 (R34, F03): an error from the target comes back unchanged (exit 2 for an unsupported spec), is logged once
// at error level with the target and its code, and no --check runs.
func TestCompileReturnsTheTargetErrorUnchangedAndLogsItOnce(t *testing.T) {
	fixture := newCompileServiceFixture()
	targetError := builderrors.NewErrCompileSpecUnsupported("publish", "uses", "uses must look like mcp:<connector>/<operation>")
	fixture.typeScriptTarget.err = targetError
	compileService := fixture.build(t)

	result, err := compileService.Compile(context.Background(), "typescript", "")

	if !errors.Is(err, targetError) {
		t.Fatalf("expected the target's error unchanged, got %v", err)
	}
	compileExpectExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	if !reflect.DeepEqual(result, buildmodels.CompileResult{}) {
		t.Errorf("expected an empty result, got %+v", result)
	}
	if len(fixture.nodeRunner.runRequests) != 0 {
		t.Error("expected no --check run after a failed target")
	}
	errorRecords := compileRecordsAtLevel(compileLogRecords(t, fixture.logOutput), "ERROR")
	if len(errorRecords) != 1 {
		t.Fatalf("expected exactly one error record, got %d: %s", len(errorRecords), fixture.logOutput.String())
	}
	if !compileRecordHasValue(errorRecords[0], "typescript") || !compileRecordHasValue(errorRecords[0], "compile_spec_unsupported") {
		t.Errorf("expected the error record to hold the target and the error code, got %v", errorRecords[0])
	}
}

// T33 (R01): two targets with one name, or a target with a blank name, is ErrInvalidInput naming targets.
func TestNewCompileServiceRejectsDuplicateTargets(t *testing.T) {
	testCases := []struct {
		name           string
		targets        []types.CompileTarget
		expectedReason string
	}{
		{name: "duplicate", targets: []types.CompileTarget{&compileFakeTarget{name: "typescript"}, &compileFakeTarget{name: "typescript"}}, expectedReason: "duplicate target typescript"},
		{name: "blank name", targets: []types.CompileTarget{&compileFakeTarget{name: "typescript"}, &compileFakeTarget{name: "  "}}, expectedReason: "a target has a blank name"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newCompileServiceFixture()

			_, err := compiletarget.NewCompileService(fixture.specService, fixture.intentService, testCase.targets, fixture.projectStore,
				fixture.openOutputStore, fixture.nodeRunner, types.PythonCheckSettings{}, compileTestCheckTimeout, testutil.DiscardLogger())

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != "targets" || invalidInputError.Reason != testCase.expectedReason {
				t.Errorf("expected ErrInvalidInput targets %q, got %v", testCase.expectedReason, err)
			}
		})
	}
}

// 012 slice 8 review 2, R02: Compile hands the warnings of the build check back in the result, one line each, and only
// the warnings: a project that builds is not refused because of them.
func TestCompileReturnsTheWarningsOfTheBuildCheck(t *testing.T) {
	fixture := newCompileServiceFixture()
	fixture.typeScriptTarget.warnings = []designmodels.SpecValidationProblem{{Path: "nodes[1].on_fail", Message: "on_fail will be ignored", Warning: true}}

	result, err := fixture.build(t).Compile(context.Background(), "typescript", "")

	if err != nil {
		t.Fatalf("expected the compile to succeed, got %v", err)
	}
	if !reflect.DeepEqual(result.Warnings, []string{"nodes[1].on_fail: on_fail will be ignored"}) {
		t.Errorf("expected the warning in the result, got %v", result.Warnings)
	}
}
