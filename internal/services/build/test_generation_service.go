package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/cron"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Plan and fixture numbers of spec S39 §4.1.
const (
	nodeTestPlanSchemaVersion = 1
	propertyRunCount          = 50
	triggerReferenceYear      = 2027
	triggerWindowHalfWidth    = 36 * time.Hour
	maximumExpectedInstants   = 50
	maximumFixtureNameLength  = 64
	workflowTriggerTestPath   = "tests/nodes/_trigger.test.ts"
	fixtureRoot               = "tests/fixtures/"
	CompiledWorkflowPath      = "src/workflow.ts"
)

// Template folders inside assets.NodeTestTemplateDirectory: one folder per kind, the workflow trigger, and the
// verbatim support modules.
const (
	nodeTestKindsFolder           = "kinds"
	nodeTestWorkflowTriggerFolder = "workflow_trigger"
	nodeTestSupportFolder         = "support"
	nodeTestSupportTestSuffix     = ".test.ts"
)

// Fixture folders under tests/fixtures/<node>/ (§4.4): cases and mutants are stubbed, recordings never are.
const (
	fixtureCasesFolder     = "cases"
	fixtureMutantsFolder   = "mutants"
	fixtureRecordedFolder  = "recorded"
	fixtureFileSuffix      = ".json"
	ledgerAssertPrefix     = "ledger:"
	workflowTriggerPlanID  = "_trigger"
	unsupportedAssertText  = "assertion is not supported: use out.<field> == <value> or !="
	BlankTriggerZoneText   = "the trigger has no time zone (tz); a schedule or poll trigger needs one to be tested"
	fixtureEntryProblemFmt = "fixture \"%s\" must be a name ([a-z0-9_-], up to %d) or a path under tests/fixtures/ ending in .json"
)

// Patterns of the §4.4 fixture names and the §4.5 assert grammar.
var (
	fixtureNamePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	planAssertPattern    = regexp.MustCompile(`^out((?:\.[A-Za-z_][A-Za-z0-9_]*)*) +(==|!=) +(.+)$`)
	assertTextPattern    = regexp.MustCompile(`^'[^']*'$`)
	assertNumberPattern  = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?$`)
	assertKeywordLiteral = map[string]bool{"true": true, "false": true, shared.ApprovalNullPayload: true}
	// compiledTriggerPattern finds the trigger JSON in the line S34's workflow.ts.tmpl writes.
	compiledTriggerPattern = regexp.MustCompile(`(?m)^export const trigger: WorkflowTrigger = (\{.*\});$`)
)

// nodeTestTemplateData is what every node test template may use.
type nodeTestTemplateData struct {
	NodeID   string
	PlanJSON string
}

// testGenerationService renders the node test templates with S34's template renderer.
type testGenerationService struct {
	renderer      *compiletarget.TemplateRenderer
	generators    []types.NodeTestGenerator
	checkExamples types.CheckExampleSettings
	logger        *slog.Logger
}

// NewTestGenerationService parses the embedded templates once, so a broken template fails at startup (R24).
func NewTestGenerationService(templateFiles fs.FS, logger *slog.Logger) (types.TestGenerationService, error) {
	return NewTestGenerationServiceWithExamples(templateFiles, types.CheckExampleSettings{}, logger)
}

// NewTestGenerationServiceWithExamples is NewTestGenerationService with the optional check-example runtime and model.
func NewTestGenerationServiceWithExamples(templateFiles fs.FS, checkExamples types.CheckExampleSettings, logger *slog.Logger) (types.TestGenerationService, error) {
	if err := guardTemplateFilesGiven(templateFiles); err != nil {
		return nil, err
	}
	renderer, err := compiletarget.NewTemplateRendererForFolders(templateFiles, assets.NodeTestTemplateDirectory)
	if err != nil {
		return nil, err
	}
	if err := guardNodeTestTemplatesPresent(renderer.TemplatePaths()); err != nil {
		return nil, err
	}
	return &testGenerationService{renderer: renderer, generators: NewNodeTestGenerators(), checkExamples: checkExamples, logger: logger}, nil
}

// NodeKindsWithTestFiles returns the node kinds that get a tests/nodes/<id>.test.ts file, in this fixed order:
// action transform check human trigger store wait map (R02, R25). It returns a new slice on every call.
func NodeKindsWithTestFiles() []string {
	return []string{
		designmodels.NodeKindAction, designmodels.NodeKindTransform, designmodels.NodeKindCheck, designmodels.NodeKindHuman,
		designmodels.NodeKindTrigger, designmodels.NodeKindStore, designmodels.NodeKindWait, designmodels.NodeKindMap,
	}
}

// NewNodeTestGenerators returns one generator per kind of NodeKindsWithTestFiles, in the same order.
func NewNodeTestGenerators() []types.NodeTestGenerator {
	return []types.NodeTestGenerator{
		actionTestGenerator{},
		transformTestGenerator{},
		checkTestGenerator{},
		humanTestGenerator{},
		triggerTestGenerator{},
		controlTestGenerator{kind: designmodels.NodeKindStore},
		controlTestGenerator{kind: designmodels.NodeKindWait},
		controlTestGenerator{kind: designmodels.NodeKindMap},
	}
}

// GenerateNodeTests writes the L1 node tests of a spec into the compiled project and lists every path they use.
func (service *testGenerationService) GenerateNodeTests(spec *designmodels.WorkflowSpec, out types.FileStore) ([]string, error) {
	return service.generateNodeTests(spec, out, true)
}

// GenerateBuildNodeTests writes the first build's tests without the check model call; the check refresh makes it once.
func (service *testGenerationService) GenerateBuildNodeTests(spec *designmodels.WorkflowSpec, out types.FileStore) ([]string, error) {
	return service.generateNodeTests(spec, out, false)
}

// generateNodeTests writes every node test file and fixture stub, optionally including the check model call.
func (service *testGenerationService) generateNodeTests(spec *designmodels.WorkflowSpec, out types.FileStore, allowCheckModel bool) ([]string, error) {
	// 1. Check the input: a spec, a store, and node ids that are safe file names.
	if err := guardNodeTestInput(spec, out); err != nil {
		return nil, err
	}
	// 2. A schedule or poll trigger without tz is tested in the zone S34 compiled into src/workflow.ts.
	spec, err := specWithCompiledTriggerZone(spec, out)
	if err != nil {
		return nil, service.logWriteFailure(err)
	}
	// 3. Build one plan per node that has a generator, the workflow trigger plan, and the fixture stubs.
	nodePlans, stubs := service.buildNodePlans(context.Background(), spec, allowCheckModel)
	// 4. Render every test file and copy the support modules, all in memory.
	renderedFiles, err := service.renderNodeTestFiles(nodePlans, spec)
	if err != nil {
		return nil, err
	}
	// 5. Two outputs on one path is an error; nothing has been written yet.
	if err := compiletarget.GuardOneSourcePerOutputPath(renderedFiles); err != nil {
		return nil, err
	}
	// 6. An existing person-edited fixture is kept; a generated check example may be refreshed when its input changed.
	fixturePlan, err := prepareFixtureWrites(stubs, out)
	if err != nil {
		return nil, service.logWriteFailure(err)
	}
	// 7. Write every test file, support file and chosen fixture, in byte order of path.
	if err := writeNodeTestFiles(renderedFiles, fixturePlan.writes, out); err != nil {
		return nil, service.logWriteFailure(err)
	}
	// 8. List every path the suite uses and log the counts and kept paths.
	paths := listNodeTestPaths(renderedFiles, stubs)
	service.logger.Info("node tests generated", "nodes", len(nodePlans), "files", len(paths),
		"kept", len(fixturePlan.keptPaths), "kept_paths", sortedStrings(fixturePlan.keptPaths),
		"kept_person_edited", len(fixturePlan.personEditedPaths), "kept_person_edited_paths", sortedStrings(fixturePlan.personEditedPaths),
		"kept_old_stubs", len(fixturePlan.oldStubPaths), "kept_old_stub_paths", sortedStrings(fixturePlan.oldStubPaths))
	return paths, nil
}

// RefreshCheckExamples regenerates one check node's test file and examples after earlier step bodies exist.
func (service *testGenerationService) RefreshCheckExamples(ctx context.Context, spec *designmodels.WorkflowSpec, out types.FileStore, nodeID string) error {
	if err := guardNodeTestInput(spec, out); err != nil {
		return err
	}
	if ctx != nil && ctx.Err() != nil {
		return builderrors.NewErrBuildCancelled(ctx.Err())
	}
	for _, node := range spec.Nodes {
		if node.ID != nodeID || node.Kind != designmodels.NodeKindCheck {
			continue
		}
		return service.refreshCheckNodeExamples(ctx, node, spec, out)
	}
	return nil
}

// refreshCheckNodeExamples rebuilds and writes one check node's test file and fixture files.
func (service *testGenerationService) refreshCheckNodeExamples(ctx context.Context, node designmodels.SpecNode,
	spec *designmodels.WorkflowSpec, out types.FileStore) error {
	options := service.checkExampleOptions()
	plan, stubs := buildCheckPlan(ctx, node, spec, options)
	if ctx != nil && ctx.Err() != nil {
		return builderrors.NewErrBuildCancelled(ctx.Err())
	}
	renderedFiles, err := service.renderCheckPlan(plan)
	if err != nil {
		return err
	}
	if err := compiletarget.GuardOneSourcePerOutputPath(renderedFiles); err != nil {
		return err
	}
	fixturePlan, err := prepareFixtureWrites(stubs, out)
	if err != nil {
		return service.logWriteFailure(err)
	}
	if err := writeNodeTestFiles(renderedFiles, fixturePlan.writes, out); err != nil {
		return service.logWriteFailure(err)
	}
	return nil
}

// renderCheckPlan renders one check plan with its kind's template.
func (service *testGenerationService) renderCheckPlan(plan types.NodeTestPlan) ([]types.RenderedFile, error) {
	templateRoot := assets.NodeTestTemplateDirectory + "/" + nodeTestKindsFolder + "/" + plan.Kind
	return service.renderPlan(templateRoot, plan.NodeID, plan)
}

// sortedStrings returns a sorted copy of texts.
func sortedStrings(texts []string) []string {
	copied := append([]string{}, texts...)
	sort.Strings(copied)
	return copied
}

// specWithCompiledTriggerZone returns the spec with the time zone S34 compiled for a schedule or poll trigger that has
// no tz. S34 falls back to the intent's owner_timezone (S34 R22), which this service is not given, so it reads the
// zone from src/workflow.ts. A trigger with tz, a webhook or manual trigger, or a project without a compiled trigger
// zone is returned unchanged; a blank zone then stays the plan's problem (R18). The caller's spec is never changed.
func specWithCompiledTriggerZone(spec *designmodels.WorkflowSpec, out types.FileStore) (*designmodels.WorkflowSpec, error) {
	if !isTimedTrigger(spec.Trigger.Type) || strings.TrimSpace(spec.Trigger.Timezone) != "" {
		return spec, nil
	}
	compiledZone, err := readCompiledTriggerZone(out)
	if err != nil {
		return nil, err
	}
	if compiledZone == "" {
		return spec, nil
	}
	specWithZone := *spec
	specWithZone.Trigger.Timezone = compiledZone
	return &specWithZone, nil
}

// readCompiledTriggerZone returns the time_zone of the trigger line S34 writes into src/workflow.ts, or "" when the
// file or the line is missing. A file that cannot be read, or a trigger line that is not JSON, is an error that
// names the file.
func readCompiledTriggerZone(out types.FileStore) (string, error) {
	content, err := out.ReadFile(CompiledWorkflowPath)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", builderrors.NewErrWritingCompiledProject(CompiledWorkflowPath, err)
	}
	match := compiledTriggerPattern.FindSubmatch(content)
	if match == nil {
		return "", nil
	}
	var compiledTrigger struct {
		TimeZone string `json:"time_zone"`
	}
	if err := json.Unmarshal(match[1], &compiledTrigger); err != nil {
		return "", builderrors.NewErrWritingCompiledProject(CompiledWorkflowPath, err)
	}
	return strings.TrimSpace(compiledTrigger.TimeZone), nil
}

// buildNodePlans runs the generator of every node kind that has one, in spec node order, and collects the stubs.
// Nodes without a generator (llm, agent, branch, unknown kinds) get nothing (R02, §8).
func (service *testGenerationService) buildNodePlans(ctx context.Context, spec *designmodels.WorkflowSpec, allowCheckModel bool) ([]types.NodeTestPlan, []types.FixtureStub) {
	plans := []types.NodeTestPlan{}
	stubs := []types.FixtureStub{}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindCheck {
			options := service.checkExampleOptions()
			if !allowCheckModel {
				options.core = nil
			}
			plan, nodeStubs := buildCheckPlan(ctx, node, spec, options)
			plans = append(plans, plan)
			stubs = append(stubs, nodeStubs...)
			continue
		}
		generator := service.generatorFor(node.Kind)
		if generator == nil {
			continue
		}
		plan, nodeStubs := generator.BuildPlan(node, spec)
		plans = append(plans, plan)
		stubs = append(stubs, nodeStubs...)
	}
	return plans, uniqueStubs(stubs)
}

// checkExampleOptions returns the optional runtime and model settings of this service.
func (service *testGenerationService) checkExampleOptions() checkExampleOptions {
	return checkExampleOptions{
		runner:           service.checkExamples.Runner,
		core:             service.checkExamples.CoreAdapter,
		model:            shared.CurrentHelperModel(service.checkExamples.Model),
		workingDirectory: service.checkExamples.WorkingDirectory,
	}
}

// generatorFor returns the generator of a kind, or nil when the kind has none.
func (service *testGenerationService) generatorFor(kind string) types.NodeTestGenerator {
	for _, generator := range service.generators {
		if generator.Kind() == kind {
			return generator
		}
	}
	return nil
}

// uniqueStubs keeps the first stub of every path, so a name listed twice is written once (R05).
func uniqueStubs(stubs []types.FixtureStub) []types.FixtureStub {
	seenPaths := map[string]bool{}
	unique := []types.FixtureStub{}
	for _, stub := range stubs {
		if seenPaths[stub.Path] {
			continue
		}
		seenPaths[stub.Path] = true
		unique = append(unique, stub)
	}
	return unique
}

// renderNodeTestFiles renders each node plan with its kind's template, the workflow trigger template when needed,
// and copies every support module (R03).
func (service *testGenerationService) renderNodeTestFiles(nodePlans []types.NodeTestPlan, spec *designmodels.WorkflowSpec) ([]types.RenderedFile, error) {
	renderedFiles := []types.RenderedFile{}
	for _, plan := range nodePlans {
		kindRoot := assets.NodeTestTemplateDirectory + "/" + nodeTestKindsFolder + "/" + plan.Kind
		planFiles, err := service.renderPlan(kindRoot, plan.NodeID, plan)
		if err != nil {
			return nil, err
		}
		renderedFiles = append(renderedFiles, planFiles...)
	}
	if needsWorkflowTriggerPlan(spec) {
		triggerRoot := assets.NodeTestTemplateDirectory + "/" + nodeTestWorkflowTriggerFolder
		triggerFiles, err := service.renderPlan(triggerRoot, "", buildWorkflowTriggerPlan(spec))
		if err != nil {
			return nil, err
		}
		renderedFiles = append(renderedFiles, triggerFiles...)
	}
	supportFiles, err := service.copySupportFiles()
	if err != nil {
		return nil, err
	}
	return append(renderedFiles, supportFiles...), nil
}

// renderPlan renders every template under one root with the plan as JSON. json.Marshal escapes <, > and &,
// and U+2028/U+2029, so no spec text can break out of the inlined JSON (E34).
func (service *testGenerationService) renderPlan(templateRoot string, nodeIdentifier string, plan types.NodeTestPlan) ([]types.RenderedFile, error) {
	planJSON, err := json.Marshal(plan)
	if err != nil {
		return nil, builderrors.NewErrRenderingTemplate(templateRoot, err)
	}
	return service.renderer.RenderFolder(templateRoot, nodeIdentifier, nodeTestTemplateData{NodeID: plan.NodeID, PlanJSON: string(planJSON)})
}

// copySupportFiles copies every support module to its path, skipping any *.test.ts file (§4.3).
func (service *testGenerationService) copySupportFiles() ([]types.RenderedFile, error) {
	supportRoot := assets.NodeTestTemplateDirectory + "/" + nodeTestSupportFolder
	supportFiles, err := service.renderer.RenderFolder(supportRoot, "", nodeTestTemplateData{})
	if err != nil {
		return nil, err
	}
	copiedFiles := []types.RenderedFile{}
	for _, file := range supportFiles {
		if strings.HasSuffix(file.Path, nodeTestSupportTestSuffix) {
			continue
		}
		copiedFiles = append(copiedFiles, file)
	}
	return copiedFiles, nil
}

// fixtureWritePlan is what prepareFixtureWrites decided: fixture writes and kept paths by kind.
type fixtureWritePlan struct {
	writes            map[string][]byte
	keptPaths         []string
	personEditedPaths []string
	oldStubPaths      []string
}

// prepareFixtureWrites decides which fixture files to write, which existing paths to keep, and which kept files
// a person edited or are old non-example stubs. When the store cannot say, generation stops (R05, R23).
func prepareFixtureWrites(stubs []types.FixtureStub, out types.FileStore) (fixtureWritePlan, error) {
	plan := fixtureWritePlan{writes: map[string][]byte{}}
	seenKept := map[string]bool{}
	for _, stub := range stubs {
		if err := planFixtureWrite(&plan, seenKept, stub, out); err != nil {
			return fixtureWritePlan{}, err
		}
	}
	return plan, nil
}

// planFixtureWrite decides one fixture stub: write it, or keep the existing file and note its kind.
func planFixtureWrite(plan *fixtureWritePlan, seenKept map[string]bool, stub types.FixtureStub, out types.FileStore) error {
	exists, err := out.FileExists(stub.Path)
	if err != nil {
		return builderrors.NewErrWritingCompiledProject(stub.Path, err)
	}
	if !exists {
		plan.writes[stub.Path] = stub.Content
		return nil
	}
	existing, err := out.ReadFile(stub.Path)
	if err != nil {
		return builderrors.NewErrWritingCompiledProject(stub.Path, err)
	}
	if shouldRegenerateFixture(stub, existing) {
		plan.writes[stub.Path] = stub.Content
		return nil
	}
	if !seenKept[stub.Path] {
		seenKept[stub.Path] = true
		plan.keptPaths = append(plan.keptPaths, stub.Path)
	}
	recordKeptFixture(plan, stub, existing)
	return nil
}

// recordKeptFixture notes whether a kept fixture is an old stub or a person-edited generated example.
func recordKeptFixture(plan *fixtureWritePlan, stub types.FixtureStub, existing []byte) {
	if !stub.Generated || isLegacyFixtureStub(existing) {
		plan.oldStubPaths = append(plan.oldStubPaths, stub.Path)
		return
	}
	if !isGeneratedFixture(existing) {
		plan.personEditedPaths = append(plan.personEditedPaths, stub.Path)
	}
}

// isLegacyFixtureStub reports whether existing bytes are an old stub with null inputs and no origin.
func isLegacyFixtureStub(content []byte) bool {
	var file struct {
		Origin string          `json:"origin"`
		Inputs json.RawMessage `json:"inputs"`
	}
	if json.Unmarshal(content, &file) != nil || file.Origin != "" {
		return false
	}
	inputs := bytes.TrimSpace(file.Inputs)
	return len(inputs) == 0 || bytes.Equal(inputs, []byte("null"))
}

// shouldRegenerateFixture reports whether an existing generated check example has a different generated input.
func shouldRegenerateFixture(stub types.FixtureStub, existing []byte) bool {
	if !stub.Generated || !isGeneratedFixture(existing) {
		return false
	}
	return !bytes.Equal(existing, stub.Content)
}

// isGeneratedFixture reports whether fixture bytes are valid JSON marked origin generated.
func isGeneratedFixture(content []byte) bool {
	var header struct {
		Origin string `json:"origin"`
	}
	return json.Unmarshal(content, &header) == nil && header.Origin == fixtureOriginGeneratedValue
}

// writeNodeTestFiles writes every rendered file and chosen fixture in byte order of path.
// Test and support files are always overwritten: they are generated, never edited by hand (R04).
func writeNodeTestFiles(renderedFiles []types.RenderedFile, fixtureWrites map[string][]byte, out types.FileStore) error {
	contentByPath := map[string][]byte{}
	for _, file := range renderedFiles {
		contentByPath[file.Path] = file.Content
	}
	for outputPath, content := range fixtureWrites {
		contentByPath[outputPath] = content
	}
	paths := []string{}
	for outputPath := range contentByPath {
		paths = append(paths, outputPath)
	}
	sort.Strings(paths)
	for _, outputPath := range paths {
		if err := out.WriteFile(outputPath, contentByPath[outputPath]); err != nil {
			return builderrors.NewErrWritingCompiledProject(outputPath, err)
		}
	}
	return nil
}

// listNodeTestPaths returns every rendered and stub path once, sorted in byte order (R06).
func listNodeTestPaths(renderedFiles []types.RenderedFile, stubs []types.FixtureStub) []string {
	paths := []string{}
	for _, file := range renderedFiles {
		paths = append(paths, file.Path)
	}
	for _, stub := range stubs {
		paths = append(paths, stub.Path)
	}
	sort.Strings(paths)
	return paths
}

// logWriteFailure logs a store failure with its path and error code only, never the error text (R23, D14).
func (service *testGenerationService) logWriteFailure(err error) error {
	var writingError *builderrors.ErrWritingCompiledProject
	if errors.As(err, &writingError) {
		service.logger.Error("node test generation failed", "path", writingError.Path, "error_code", writingError.ErrorCode())
	}
	return err
}

// ---------------------------------------------------------------------------
// Plans: shared pieces every generator uses
// ---------------------------------------------------------------------------

// newNodeTestPlan returns the empty plan of one node: every list is [] and every map is {} in JSON (R22).
func newNodeTestPlan(node designmodels.SpecNode) types.NodeTestPlan {
	return types.NodeTestPlan{
		SchemaVersion: nodeTestPlanSchemaVersion,
		NodeID:        node.ID,
		Kind:          node.Kind,
		Asserts:       []types.PlanAssert{},
		Fixtures:      []types.PlanFixture{},
		Mutants:       []types.PlanFixture{},
		InputSchemas:  map[string]json.RawMessage{},
	}
}

// ResolveFixtureEntry turns one verify.fixtures or verify.mutants entry into a plan fixture (R07, §4.4).
// A bare name maps to tests/fixtures/<node>/<folder>/<name>.json; a safe path is used as given; anything else
// carries the §4.4 problem and no path, so its test fails with that text.
func ResolveFixtureEntry(nodeID string, folder string, entry string) types.PlanFixture {
	if fixtureNamePattern.MatchString(entry) {
		return types.PlanFixture{Name: entry, Path: fixtureRoot + nodeID + "/" + folder + "/" + entry + fixtureFileSuffix}
	}
	if isSafeFixturePath(entry) {
		return types.PlanFixture{Name: strings.TrimSuffix(path.Base(entry), fixtureFileSuffix), Path: entry}
	}
	return types.PlanFixture{Name: entry, Problem: fmt.Sprintf(fixtureEntryProblemFmt, entry, maximumFixtureNameLength)}
}

// isSafeFixturePath reports whether a path is relative and clean, starts with tests/fixtures/, ends in .json and
// has no backslash or .. segment.
func isSafeFixturePath(entry string) bool {
	if !strings.HasPrefix(entry, fixtureRoot) || !strings.HasSuffix(entry, fixtureFileSuffix) {
		return false
	}
	if strings.Contains(entry, `\`) || path.Clean(entry) != entry {
		return false
	}
	for _, segment := range strings.Split(entry, "/") {
		if segment == ".." {
			return false
		}
	}
	return true
}

// resolveFixtureEntries resolves every entry in order and builds a stub for every bare name, using stubFor.
func resolveFixtureEntries(nodeID string, folder string, entries []string, stubFor func(string, string) types.FixtureStub) ([]types.PlanFixture, []types.FixtureStub) {
	fixtures := []types.PlanFixture{}
	stubs := []types.FixtureStub{}
	for _, entry := range entries {
		fixture := ResolveFixtureEntry(nodeID, folder, entry)
		fixtures = append(fixtures, fixture)
		if stubFor != nil && fixtureNamePattern.MatchString(entry) {
			stub := stubFor(nodeID, entry)
			stub.Path = fixture.Path
			stubs = append(stubs, stub)
		}
	}
	return fixtures, stubs
}

// caseFixtureStubFile is the §4.4 case stub: transform stubs keep inputs and expected null until filled.
// Generated check cases carry origin "generated" and filled inputs.
type caseFixtureStubFile struct {
	SchemaVersion int    `json:"schema_version"`
	NodeID        string `json:"node_id"`
	Name          string `json:"name"`
	Origin        string `json:"origin,omitempty"`
	Inputs        any    `json:"inputs"`
	Expected      any    `json:"expected"`
}

// mutantFixtureStubFile is the §4.4 mutant stub: generated check mutants carry origin and filled inputs.
type mutantFixtureStubFile struct {
	SchemaVersion int    `json:"schema_version"`
	NodeID        string `json:"node_id"`
	Name          string `json:"name"`
	Origin        string `json:"origin,omitempty"`
	Inputs        any    `json:"inputs"`
}

// caseFixtureStub returns the case stub of one node and name (its path is set by the caller).
func caseFixtureStub(nodeID string, name string) types.FixtureStub {
	return types.FixtureStub{Content: IndentedStubJSON(caseFixtureStubFile{SchemaVersion: nodeTestPlanSchemaVersion, NodeID: nodeID, Name: name})}
}

// mutantFixtureStub returns the mutant stub of one node and name (its path is set by the caller).
func mutantFixtureStub(nodeID string, name string) types.FixtureStub {
	return types.FixtureStub{Content: IndentedStubJSON(mutantFixtureStubFile{SchemaVersion: nodeTestPlanSchemaVersion, NodeID: nodeID, Name: name})}
}

// IndentedStubJSON writes a stub as two-space JSON with a trailing newline. A stub holds only ids, names and
// nulls, which always encode. If encoding ever failed, the stub would be "null": the case or mutant test then fails
// naming the file because inputs is not a JSON object (R14, R16), so the failure stays visible in L1 (fail closed).
func IndentedStubJSON(stub any) []byte {
	encoded, err := json.MarshalIndent(stub, "", "  ")
	if err != nil {
		return []byte("null\n")
	}
	return append(encoded, '\n')
}

// buildPlanAsserts parses every verify.assert entry except the ledger: ones, which S44 checks at L3 (R08).
func buildPlanAsserts(texts []string) []types.PlanAssert {
	asserts := []types.PlanAssert{}
	for _, text := range texts {
		if strings.HasPrefix(text, ledgerAssertPrefix) {
			continue
		}
		asserts = append(asserts, ParsePlanAssert(text))
	}
	return asserts
}

// ParsePlanAssert parses `out[.field]* (==|!=) <literal>` (§4.5). Text outside the grammar keeps its text and
// gets the R08 problem, so its test fails instead of being skipped.
func ParsePlanAssert(text string) types.PlanAssert {
	unsupported := types.PlanAssert{Text: text, Path: []string{}, Problem: unsupportedAssertText}
	match := planAssertPattern.FindStringSubmatch(text)
	if match == nil {
		return unsupported
	}
	value, isLiteral := assertLiteralJSON(match[3])
	if !isLiteral {
		return unsupported
	}
	return types.PlanAssert{Text: text, Path: assertPathSegments(match[1]), Operator: match[2], Value: value}
}

// assertPathSegments turns ".a.b" into ["a", "b"], and "" into [].
func assertPathSegments(dottedPath string) []string {
	if dottedPath == "" {
		return []string{}
	}
	return strings.Split(strings.TrimPrefix(dottedPath, "."), ".")
}

// assertLiteralJSON returns a §4.5 literal as JSON: 'text' becomes a JSON string; numbers, true, false and null
// are already JSON. Anything else is not a literal.
func assertLiteralJSON(literal string) (json.RawMessage, bool) {
	if assertTextPattern.MatchString(literal) {
		encoded, err := json.Marshal(strings.TrimSuffix(strings.TrimPrefix(literal, "'"), "'"))
		return encoded, err == nil
	}
	if assertNumberPattern.MatchString(literal) || assertKeywordLiteral[literal] {
		return json.RawMessage(literal), true
	}
	return nil, false
}

// unknownSchemaJSON stands for an input whose shape nothing in the design names.
const unknownSchemaJSON = "null"

// BoundInputSchemas returns, for every input of a node, the JSON of the schema its binding points to: the upstream
// node's out.schema for node.out, or one property of it for node.out.field; JSON null when either is unknown (R15).
func BoundInputSchemas(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) map[string]json.RawMessage {
	inputSchemas := map[string]json.RawMessage{}
	for inputName, bindingText := range node.In {
		inputSchemas[inputName] = boundSchemaJSON(bindingText, spec)
	}
	return inputSchemas
}

// fillInputSchemasFromBlocks gives an input the design says nothing about the shape its block gives, so a step test does
// not feed a random text to a step that reads the list of another block.
func fillInputSchemasFromBlocks(inputSchemas map[string]json.RawMessage, node designmodels.SpecNode, spec *designmodels.WorkflowSpec) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return // the compile already reports a broken catalogue
	}
	for inputName, bindingText := range node.In {
		match := definitions.BindingPattern.FindStringSubmatch(strings.TrimSpace(bindingText))
		if match == nil || string(inputSchemas[inputName]) != unknownSchemaJSON {
			continue
		}
		source, _ := findSpecNode(spec, match[1])
		block, isBlock := catalogue.Definition(source.Block)
		if !isBlock {
			continue
		}
		var shape any = block.Out
		if match[2] != "" {
			fields, _ := block.Out["properties"].(map[string]any)
			shape = fields[match[2]] // stays unknown (null) when the block has no such field
		}
		if encoded, err := json.Marshal(shape); err == nil {
			inputSchemas[inputName] = encoded
		}
	}
}

// boundSchemaJSON returns the schema JSON of one binding, or JSON null.
func boundSchemaJSON(bindingText string, spec *designmodels.WorkflowSpec) json.RawMessage {
	unknownSchema := json.RawMessage(unknownSchemaJSON)
	match := definitions.BindingPattern.FindStringSubmatch(strings.TrimSpace(bindingText))
	if match == nil {
		return unknownSchema
	}
	schema, found := outputSchemaOfNode(match[1], spec)
	if !found {
		return unknownSchema
	}
	if match[2] != "" {
		property, hasProperty := schema.Properties[match[2]]
		if !hasProperty {
			return unknownSchema
		}
		schema = property
	}
	encoded, err := json.Marshal(schema)
	if err != nil {
		return unknownSchema
	}
	return encoded
}

// outputSchemaOfNode returns the schema named by a node's out.schema, when the node and the schema both exist.
func outputSchemaOfNode(nodeID string, spec *designmodels.WorkflowSpec) (designmodels.JSONSchemaSubset, bool) {
	for _, node := range spec.Nodes {
		if node.ID != nodeID || node.Out.Schema == "" {
			continue
		}
		schema, found := spec.Schemas[node.Out.Schema]
		return schema, found
	}
	return designmodels.JSONSchemaSubset{}, false
}

// ---------------------------------------------------------------------------
// Generators: one per node kind
// ---------------------------------------------------------------------------

// actionTestGenerator plans contract, error-path and idempotency tests; recordings are never stubbed (R09–R13).
type actionTestGenerator struct{}

// Kind returns "action".
func (generator actionTestGenerator) Kind() string { return designmodels.NodeKindAction }

// BuildPlan keeps the out. asserts and resolves recordings to tests/fixtures/<node>/recorded/.
func (generator actionTestGenerator) BuildPlan(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) (types.NodeTestPlan, []types.FixtureStub) {
	plan := newNodeTestPlan(node)
	plan.Asserts = buildPlanAsserts(node.Verify.Assert)
	plan.Fixtures, _ = resolveFixtureEntries(node.ID, fixtureRecordedFolder, node.Verify.Fixtures, nil)
	return plan, []types.FixtureStub{}
}

// transformTestGenerator plans case tests and 50 seeded property runs (R14, R15).
type transformTestGenerator struct{}

// Kind returns "transform".
func (generator transformTestGenerator) Kind() string { return designmodels.NodeKindTransform }

// BuildPlan resolves the cases (with stubs), keeps the out. asserts and binds the input schemas.
func (generator transformTestGenerator) BuildPlan(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) (types.NodeTestPlan, []types.FixtureStub) {
	plan := newNodeTestPlan(node)
	plan.Asserts = buildPlanAsserts(node.Verify.Assert)
	caseFixtures, caseStubs := resolveFixtureEntries(node.ID, fixtureCasesFolder, node.Verify.Fixtures, caseFixtureStub)
	plan.Fixtures = caseFixtures
	plan.InputSchemas = BoundInputSchemas(node, spec)
	fillInputSchemasFromBlocks(plan.InputSchemas, node, spec)
	plan.PropertyRuns = propertyRunCount
	return plan, caseStubs
}

// checkTestGenerator plans known-good cases and known-bad mutants with generated examples (R16, S06 part 4).
type checkTestGenerator struct{}

// Kind returns "check".
func (generator checkTestGenerator) Kind() string { return designmodels.NodeKindCheck }

// BuildPlan resolves cases and mutants and fills their generated examples from the Go sampler.
func (generator checkTestGenerator) BuildPlan(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) (types.NodeTestPlan, []types.FixtureStub) {
	return buildCheckPlan(context.Background(), node, spec, checkExampleOptions{})
}

// humanTestGenerator plans the payload, reject, timeout and approve test; the timeout check runs in TypeScript (R17).
type humanTestGenerator struct{}

// Kind returns "human".
func (generator humanTestGenerator) Kind() string { return designmodels.NodeKindHuman }

// BuildPlan returns the plain plan of the node.
func (generator humanTestGenerator) BuildPlan(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) (types.NodeTestPlan, []types.FixtureStub) {
	return newNodeTestPlan(node), []types.FixtureStub{}
}

// controlTestGenerator plans the store, wait and map tests, whose checks need nothing from the spec (R20).
type controlTestGenerator struct {
	kind string
}

// Kind returns the control kind this generator plans: store, wait or map.
func (generator controlTestGenerator) Kind() string { return generator.kind }

// BuildPlan returns the plain plan of the node.
func (generator controlTestGenerator) BuildPlan(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) (types.NodeTestPlan, []types.FixtureStub) {
	return newNodeTestPlan(node), []types.FixtureStub{}
}

// triggerTestGenerator plans the schedule test of a trigger node (R18, R19).
type triggerTestGenerator struct{}

// Kind returns "trigger".
func (generator triggerTestGenerator) Kind() string { return designmodels.NodeKindTrigger }

// BuildPlan adds the workflow trigger with the fire times Go expects.
func (generator triggerTestGenerator) BuildPlan(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) (types.NodeTestPlan, []types.FixtureStub) {
	plan := newNodeTestPlan(node)
	plan.Trigger = buildTriggerPlan(spec.Trigger)
	return plan, []types.FixtureStub{}
}

// buildWorkflowTriggerPlan returns the plan of tests/nodes/_trigger.test.ts, for a spec without a trigger node.
func buildWorkflowTriggerPlan(spec *designmodels.WorkflowSpec) types.NodeTestPlan {
	plan := newNodeTestPlan(designmodels.SpecNode{ID: workflowTriggerPlanID, Kind: designmodels.NodeKindTrigger})
	plan.Trigger = buildTriggerPlan(spec.Trigger)
	return plan
}

// buildTriggerPlan computes the expected fire times of a schedule or poll trigger in 2027 (R18). A webhook or
// manual trigger has nothing to compute; a blank zone or a schedule or zone Go refuses becomes the plan's problem.
func buildTriggerPlan(trigger designmodels.SpecTrigger) *types.PlanTrigger {
	expression := trigger.Cron
	if expression == "" {
		expression = trigger.Every
	}
	plan := &types.PlanTrigger{Type: trigger.Type, Expression: expression, TimeZone: strings.TrimSpace(trigger.Timezone), Windows: []types.PlanWindow{}}
	if !isTimedTrigger(trigger.Type) {
		return plan
	}
	if plan.TimeZone == "" {
		plan.Problem = BlankTriggerZoneText
		return plan
	}
	schedule, err := cron.Parse(expression)
	if err != nil {
		plan.Problem = err.Error()
		return plan
	}
	location, err := cron.LoadZone(plan.TimeZone)
	if err != nil {
		plan.Problem = err.Error()
		return plan
	}
	plan.Windows = buildTriggerWindows(schedule, location)
	return plan
}

// triggerCalendarWindow is one calendar window: a label word, its first local day and how many days it spans.
type triggerCalendarWindow struct {
	labelWord string
	month     time.Month
	day       int
	dayCount  int
}

// triggerCalendarWindows are the month and year boundaries of §R18, from local midnight to local midnight.
func triggerCalendarWindows() []triggerCalendarWindow {
	return []triggerCalendarWindow{
		{labelWord: "month", month: time.January, day: 31, dayCount: 2},
		{labelWord: "month", month: time.February, day: 27, dayCount: 3},
		{labelWord: "year", month: time.December, day: 31, dayCount: 2},
	}
}

// buildTriggerWindows returns one window around each UTC-offset change of the zone in 2027 (36 hours either side),
// then the three calendar windows, each with its fire count and first 50 fire times from internal/cron (D10).
func buildTriggerWindows(schedule types.Schedule, location *time.Location) []types.PlanWindow {
	windows := []types.PlanWindow{}
	for _, change := range FindZoneOffsetChanges(location, triggerReferenceYear) {
		label := "offset change " + formatTriggerInstant(change)
		windows = append(windows, buildTriggerWindow(schedule, location, label, change.Add(-triggerWindowHalfWidth), change.Add(triggerWindowHalfWidth)))
	}
	for _, calendarWindow := range triggerCalendarWindows() {
		from := time.Date(triggerReferenceYear, calendarWindow.month, calendarWindow.day, 0, 0, 0, 0, location)
		until := from.AddDate(0, 0, calendarWindow.dayCount)
		label := calendarWindow.labelWord + " " + from.Format(time.DateOnly)
		windows = append(windows, buildTriggerWindow(schedule, location, label, from, until))
	}
	return windows
}

// buildTriggerWindow counts the fires in (from, until] and keeps the first 50 as RFC 3339 UTC text.
func buildTriggerWindow(schedule types.Schedule, location *time.Location, label string, from time.Time, until time.Time) types.PlanWindow {
	fireTimes := cron.NextFireTimes(schedule, location, from, until)
	expectedFirst := []string{}
	for _, fireTime := range fireTimes {
		if len(expectedFirst) == maximumExpectedInstants {
			break
		}
		expectedFirst = append(expectedFirst, formatTriggerInstant(fireTime))
	}
	return types.PlanWindow{
		Label:         label,
		From:          formatTriggerInstant(from),
		Until:         formatTriggerInstant(until),
		ExpectedCount: len(fireTimes),
		ExpectedFirst: expectedFirst,
	}
}

// formatTriggerInstant writes an instant as RFC 3339 in UTC.
func formatTriggerInstant(instant time.Time) string {
	return instant.UTC().Format(time.RFC3339)
}

// FindZoneOffsetChanges returns every instant in the given (UTC) year at which the zone's UTC offset changes,
// in time order. It walks the zone's periods with ZoneBounds and skips a boundary where only the name changes.
func FindZoneOffsetChanges(location *time.Location, year int) []time.Time {
	changes := []time.Time{}
	yearEnd := time.Date(year+1, time.January, 1, 0, 0, 0, 0, time.UTC)
	current := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC).In(location)
	for current.Before(yearEnd) {
		_, periodEnd := current.ZoneBounds()
		if periodEnd.IsZero() || !periodEnd.Before(yearEnd) {
			break
		}
		if offsetChangesAt(periodEnd, location) {
			changes = append(changes, periodEnd.UTC())
		}
		current = periodEnd.In(location)
	}
	return changes
}

// offsetChangesAt reports whether the zone's UTC offset just before an instant differs from the offset at it.
func offsetChangesAt(instant time.Time, location *time.Location) bool {
	_, offsetBefore := instant.Add(-time.Second).In(location).Zone()
	_, offsetAfter := instant.In(location).Zone()
	return offsetBefore != offsetAfter
}
