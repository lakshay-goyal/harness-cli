package build_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// agentSDKJobSearchPrompt holds every character that could break a template, a quote or a script tag (E19).
const agentSDKJobSearchPrompt = "Find \"remote\" jobs for <%.Owner%> and {{x}} today.\nNever print </script> or FORGE_INPUT_DATA>>> text.\nCafé ✓ 日本語"

// newAgentSDKJobSearchSpec returns the golden job_search_agent spec of S58 §4.3: trigger node daily, agent find_jobs.
func newAgentSDKJobSearchSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "job-search-agent",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * 1-5", Timezone: "Europe/London"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"JobShortlist": {Type: "object", Required: []string{"jobs"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"jobs": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "object", Required: []string{"title", "url"}, Properties: map[string]designmodels.JSONSchemaSubset{
					"title": {Type: "string"},
					"url":   {Type: "string", Format: "uri"},
				}}},
			}},
		},
		Secrets: []string{"JOB_FEED_TOKEN"},
		Nodes: []designmodels.SpecNode{
			{ID: "daily", Kind: designmodels.NodeKindTrigger},
			{
				ID:         "find_jobs",
				Kind:       designmodels.NodeKindAgent,
				Model:      "claude-sonnet-5-5",
				Prompt:     agentSDKJobSearchPrompt,
				Effects:    designmodels.NodeEffectRead,
				Tools:      []string{"WebSearch", "WebFetch", "mcp:job-feed/list_postings"},
				StepCap:    12,
				Timeout:    "10m",
				In:         map[string]string{"fired_at": "daily.out.fired_at"},
				Out:        designmodels.NodeOutput{Schema: "JobShortlist"},
				DataEgress: []string{"boards.greenhouse.io", "jobs.lever.co"},
				Covers:     []string{"SC1"},
			},
		},
		Edges: [][2]string{{"daily", "find_jobs"}},
	}
}

// newAgentSDKMinimalSpec returns the minimal_agent spec: manual trigger, agent read_notes, no schema, no model.
func newAgentSDKMinimalSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "notes-agent",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "read_notes", Kind: designmodels.NodeKindAgent, Prompt: "prompts/read_notes.md", Effects: designmodels.NodeEffectRead, Tools: []string{"Read", "Grep"}, StepCap: 1},
		},
	}
}

// agentSDKJobSearchIntent returns the job search intent with the Europe/London owner time zone of E17.
func agentSDKJobSearchIntent() *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.OwnerTimezone = "Europe/London"
	return intent
}

// agentSDKSmallTemplates returns a small template tree: agent.ts holding the definition, a prompt stub and verbatim files.
func agentSDKSmallTemplates() fstest.MapFS {
	return fstest.MapFS{
		"agentsdk/project/src/agent.ts.tmpl":            {Data: []byte("export const definition = <% .DefinitionJSON %>;\n")},
		"agentsdk/project/prompts/NODE_ID.md.stub.tmpl": {Data: []byte("<% .PromptStub %>")},
		"agentsdk/project/tsconfig.json":                {Data: []byte("{}\n")},
		"agentsdk/project/src/forge/tool_guard.ts":      {Data: []byte("export const guard = 1;\n")},
		"agentsdk/project/src/forge/tool_guard.test.ts": {Data: []byte("// a test\n")},
	}
}

// agentSDKSmallTemplatesWith returns the small tree plus one extra file.
func agentSDKSmallTemplatesWith(templatePath string, content string) fstest.MapFS {
	templateFiles := agentSDKSmallTemplates()
	templateFiles[templatePath] = &fstest.MapFile{Data: []byte(content)}
	return templateFiles
}

// newAgentSDKTargetForTest builds the agent-sdk target on given templates and the fixed hash.
func newAgentSDKTargetForTest(t *testing.T, templateFiles fs.FS) types.CompileTarget {
	t.Helper()

	target, err := agentsdk.NewTarget(templateFiles, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the agent-sdk target: %v", err)
	}
	return target
}

// newAgentSDKRealTargetForTest builds the agent-sdk target on the embedded templates.
func newAgentSDKRealTargetForTest(t *testing.T) types.CompileTarget {
	t.Helper()

	target, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the agent-sdk target on the embedded templates: %v", err)
	}
	return target
}

// agentSDKCompileOrFail compiles a spec on the embedded templates into a fresh memory store.
func agentSDKCompileOrFail(t *testing.T, spec *designmodels.WorkflowSpec) (buildmodels.CompileResult, types.FileStore) {
	t.Helper()

	outputStore := storage.NewMemoryFileStore()
	result, err := newAgentSDKRealTargetForTest(t).Compile(spec, agentSDKJobSearchIntent(), outputStore)
	if err != nil {
		t.Fatalf("expected %s to compile, got %v", spec.ID, err)
	}
	return result, outputStore
}

// agentSDKDefinitionLinePrefix starts the line of src/agent.ts that holds the definition.
const agentSDKDefinitionLinePrefix = "export const definition: AgentDefinition = "

// agentSDKDefinitionOf reads the definition JSON out of the compiled src/agent.ts.
func agentSDKDefinitionOf(t *testing.T, outputStore types.FileStore) map[string]any {
	t.Helper()

	agentFile := typeScriptTargetReadFile(t, outputStore, "src/agent.ts")
	for _, line := range strings.Split(agentFile, "\n") {
		if !strings.HasPrefix(line, agentSDKDefinitionLinePrefix) {
			continue
		}
		definitionJSON := strings.TrimSuffix(strings.TrimPrefix(line, agentSDKDefinitionLinePrefix), ";")
		definition := map[string]any{}
		if err := json.Unmarshal([]byte(definitionJSON), &definition); err != nil {
			t.Fatalf("expected the definition line to be JSON, got %v in %s", err, definitionJSON)
		}
		return definition
	}
	t.Fatalf("expected src/agent.ts to hold the definition line, got:\n%s", agentFile)
	return nil
}

// agentSDKExpectedGoldenFiles is the exact 18-file list of S58 §4.3 plus its complete pinned package-lock.json and SETUP.md.
var agentSDKExpectedGoldenFiles = []string{
	"SETUP.md", "connectors.example.json", "package-lock.json", "package.json", "prompts/find_jobs.md", "src/agent.ts",
	"src/forge/agent_options.ts", "src/forge/agent_records.ts", "src/forge/agent_types.ts", "src/forge/check_agent.ts",
	"src/forge/connectors.ts", "src/forge/eval_mode.ts", "src/forge/fixture_mcp_server.ts", "src/forge/run_agent.ts",
	"src/forge/sdk_loader.ts", "src/forge/tool_guard.ts", "src/main.ts", "tsconfig.json",
}

// T01 (R01): the target is named agent-sdk.
func TestAgentSDKTargetIsNamedAgentSDK(t *testing.T) {
	target := newAgentSDKTargetForTest(t, agentSDKSmallTemplates())

	if target.Name() != "agent-sdk" || agentsdk.AgentSDKTargetName != "agent-sdk" {
		t.Errorf("expected the name agent-sdk, got %q and %q", target.Name(), agentsdk.AgentSDKTargetName)
	}
}

// T02 (R01): a template that does not parse stops the constructor with ErrRenderingTemplate naming its path.
func TestNewAgentSDKTargetRejectsATemplateThatDoesNotParse(t *testing.T) {
	templateFiles := agentSDKSmallTemplatesWith("agentsdk/project/src/broken.ts.tmpl", "<% if %>")

	_, err := agentsdk.NewTarget(templateFiles, typeScriptTargetFixedHash)

	var renderingError *builderrors.ErrRenderingTemplate
	if !errors.As(err, &renderingError) {
		t.Fatalf("expected ErrRenderingTemplate, got %v", err)
	}
	if renderingError.TemplatePath != "agentsdk/project/src/broken.ts.tmpl" {
		t.Errorf("expected the broken template path, got %q", renderingError.TemplatePath)
	}
}

// T15 (R12, E26): no output ends in .test.ts, although the templates hold test files.
func TestAgentSDKTargetNeverCopiesTestFiles(t *testing.T) {
	smallStore := newTypeScriptTargetRecordingStore()
	smallResult, err := newAgentSDKTargetForTest(t, agentSDKSmallTemplates()).Compile(newAgentSDKMinimalSpec(), agentSDKJobSearchIntent(), smallStore)
	if err != nil {
		t.Fatalf("expected the small tree to compile, got %v", err)
	}
	realResult, _ := agentSDKCompileOrFail(t, newAgentSDKJobSearchSpec())

	if _, err := fs.Stat(assets.AgentSDKTemplateFiles, "agentsdk/project/src/forge/tool_guard.test.ts"); err != nil {
		t.Errorf("expected the embedded assets to hold tool_guard.test.ts, got %v", err)
	}
	for _, outputPath := range append(append([]string{}, smallResult.Files...), realResult.Files...) {
		if strings.HasSuffix(outputPath, ".test.ts") {
			t.Errorf("expected no test file in the outputs, got %s", outputPath)
		}
	}
	if !reflect.DeepEqual(smallStore.writtenPaths, smallResult.Files) {
		t.Errorf("expected writes in byte order %v, got %v", smallResult.Files, smallStore.writtenPaths)
	}
}

// T16 (R13, E21): a recompile keeps an edited prompt stub, lists it in KeptFiles and rewrites src/agent.ts.
func TestAgentSDKTargetKeepsAnEditedPromptOnRecompile(t *testing.T) {
	outputStore := storage.NewMemoryFileStore()
	firstTarget := newAgentSDKRealTargetForTest(t)
	if _, err := firstTarget.Compile(newAgentSDKJobSearchSpec(), agentSDKJobSearchIntent(), outputStore); err != nil {
		t.Fatalf("first compile failed: %v", err)
	}
	firstAgentFile := typeScriptTargetReadFile(t, outputStore, "src/agent.ts")
	if err := outputStore.WriteFile("prompts/find_jobs.md", []byte("my own edited prompt\n")); err != nil {
		t.Fatalf("could not edit the prompt: %v", err)
	}
	otherHash := func(spec *designmodels.WorkflowSpec) (string, error) { return strings.Repeat("ab", 32), nil }
	secondTarget, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, otherHash)
	if err != nil {
		t.Fatalf("could not build the second target: %v", err)
	}

	result, err := secondTarget.Compile(newAgentSDKJobSearchSpec(), agentSDKJobSearchIntent(), outputStore)

	if err != nil {
		t.Fatalf("expected the recompile to work, got %v", err)
	}
	if prompt := typeScriptTargetReadFile(t, outputStore, "prompts/find_jobs.md"); prompt != "my own edited prompt\n" {
		t.Errorf("expected the edited prompt kept byte for byte, got %q", prompt)
	}
	if !reflect.DeepEqual(result.KeptFiles, []string{"prompts/find_jobs.md"}) || !reflect.DeepEqual(result.LLMOwnedFiles, []string{"prompts/find_jobs.md"}) {
		t.Errorf("expected the prompt in KeptFiles and LLMOwnedFiles, got kept %v owned %v", result.KeptFiles, result.LLMOwnedFiles)
	}
	if typeScriptTargetReadFile(t, outputStore, "src/agent.ts") == firstAgentFile {
		t.Errorf("expected src/agent.ts to be rewritten with the new hash")
	}
}

// T17 (R14, E24, E25): two templates for one path, or a template with a missing key, give ErrRenderingTemplate and write nothing.
func TestAgentSDKTargetRefusesTwoTemplatesForOnePath(t *testing.T) {
	testCases := []struct {
		name          string
		templateFiles fstest.MapFS
	}{
		{name: "a file and a template for the same path", templateFiles: agentSDKSmallTemplatesWith("agentsdk/project/src/agent.ts", "// clash\n")},
		{name: "NODE_ID and the agent id for the same path", templateFiles: agentSDKSmallTemplatesWith("agentsdk/project/prompts/find_jobs.md.stub.tmpl", "clash")},
		{name: "a template with a missing key", templateFiles: agentSDKSmallTemplatesWith("agentsdk/project/src/missing.ts.tmpl", "<% .Missing %>")},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			target := newAgentSDKTargetForTest(t, testCase.templateFiles)
			outputStore := newTypeScriptTargetRecordingStore()

			_, err := target.Compile(newAgentSDKJobSearchSpec(), agentSDKJobSearchIntent(), outputStore)

			var renderingError *builderrors.ErrRenderingTemplate
			if !errors.As(err, &renderingError) {
				t.Fatalf("expected ErrRenderingTemplate, got %v", err)
			}
			if !strings.HasPrefix(renderingError.TemplatePath, "agentsdk/project/") {
				t.Errorf("expected the error to name a template path, got %q", renderingError.TemplatePath)
			}
			typeScriptTargetExpectNothingWritten(t, outputStore)
		})
	}
}

// Review F12: a template set without agentsdk/project fails closed instead of compiling to zero files.
func TestAgentSDKTargetRefusesATemplateSetWithoutTheProjectFolder(t *testing.T) {
	_, err := agentsdk.NewTarget(fstest.MapFS{}, typeScriptTargetFixedHash)

	var renderingError *builderrors.ErrRenderingTemplate
	if !errors.As(err, &renderingError) {
		t.Fatalf("expected ErrRenderingTemplate, got %v", err)
	}
}

// T18 (R15, E23): when the third write fails, the error names that path and keeps the cause; the first two files stay.
func TestAgentSDKTargetReturnsWritingErrorWhenTheThirdWriteFails(t *testing.T) {
	fullResult, _ := agentSDKCompileOrFail(t, newAgentSDKJobSearchSpec())
	failingStore := &compileCountingFailingStore{FileStore: storage.NewMemoryFileStore(), failOnWrite: 3}

	_, err := newAgentSDKRealTargetForTest(t).Compile(newAgentSDKJobSearchSpec(), agentSDKJobSearchIntent(), failingStore)

	var writingError *builderrors.ErrWritingCompiledProject
	if !errors.As(err, &writingError) {
		t.Fatalf("expected ErrWritingCompiledProject, got %v", err)
	}
	if writingError.Path != fullResult.Files[2] {
		t.Errorf("expected the third path %q, got %q", fullResult.Files[2], writingError.Path)
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected the cause to stay reachable, got %v", err)
	}
	if !reflect.DeepEqual(failingStore.writtenPaths, fullResult.Files[:2]) {
		t.Errorf("expected the first two files to stay %v, got %v", fullResult.Files[:2], failingStore.writtenPaths)
	}
}

// T19 (R16, E27): when the spec cannot be hashed, that error comes back unchanged and nothing is written.
func TestAgentSDKTargetReturnsTheHashErrorAndWritesNothing(t *testing.T) {
	target, err := agentsdk.NewTarget(agentSDKSmallTemplates(), typeScriptTargetFailingHash)
	if err != nil {
		t.Fatalf("could not build the target: %v", err)
	}
	outputStore := newTypeScriptTargetRecordingStore()

	_, compileError := target.Compile(newAgentSDKJobSearchSpec(), agentSDKJobSearchIntent(), outputStore)

	if !errors.Is(compileError, errTypeScriptTargetHashError) {
		t.Errorf("expected the hash error unchanged, got %v", compileError)
	}
	typeScriptTargetExpectNothingWritten(t, outputStore)
}

// agentSDKTimestampPattern finds a date such as 2026-11-28, which no output may hold.
var agentSDKTimestampPattern = regexp.MustCompile(`\b20[0-9]{2}-[0-9]{2}-[0-9]{2}`)

// T20 (R17, E22, E24): compiling five times gives byte-equal outputs and equal results; no path, user name or date.
func TestAgentSDKTargetIsDeterministic(t *testing.T) {
	spec := newAgentSDKJobSearchSpec()
	spec.Secrets = []string{"B_TOKEN", "A_TOKEN", "JOB_FEED_TOKEN"}
	spec.Nodes[1].In = map[string]string{"zeta": "daily.out", "alpha": "daily.out.fired_at", "mid": "daily.out"}
	firstResult, firstStore := agentSDKCompileOrFail(t, spec)

	for round := 0; round < 4; round++ {
		result, outputStore := agentSDKCompileOrFail(t, spec)
		if !reflect.DeepEqual(result, firstResult) {
			t.Fatalf("expected an identical result, got %+v and %+v", firstResult, result)
		}
		for _, outputPath := range result.Files {
			if typeScriptTargetReadFile(t, outputStore, outputPath) != typeScriptTargetReadFile(t, firstStore, outputPath) {
				t.Errorf("expected %s to be byte-equal on round %d", outputPath, round)
			}
		}
	}
	for _, outputPath := range firstResult.Files {
		content := typeScriptTargetReadFile(t, firstStore, outputPath)
		for _, forbidden := range []string{"/Users/", "/home/", "/private/var/", "/tmp/"} {
			if strings.Contains(content, forbidden) {
				t.Errorf("expected no %q in %s", forbidden, outputPath)
			}
		}
		if agentSDKTimestampPattern.MatchString(content) {
			t.Errorf("expected no date in %s", outputPath)
		}
	}
}

// T21 (R18, E19): src/agent.ts holds spec text only as JSON; the prompt stub holds the prompt as it is.
func TestAgentSDKTargetWritesSpecTextOnlyAsJSON(t *testing.T) {
	_, outputStore := agentSDKCompileOrFail(t, newAgentSDKJobSearchSpec())

	agentFile := typeScriptTargetReadFile(t, outputStore, "src/agent.ts")
	for _, line := range strings.Split(strings.TrimSpace(agentFile), "\n") {
		if !strings.HasPrefix(line, "export const ") {
			continue
		}
		_, jsonText, found := strings.Cut(line, " = ")
		if !found || !strings.HasSuffix(jsonText, ";") || !json.Valid([]byte(strings.TrimSuffix(jsonText, ";"))) {
			t.Errorf("expected an `export const … = <JSON>;` line, got %q", line)
		}
	}
	promptStub := typeScriptTargetReadFile(t, outputStore, "prompts/find_jobs.md")
	if promptStub != agentSDKJobSearchPrompt && promptStub != agentSDKJobSearchPrompt+"\n" {
		t.Errorf("expected the prompt stub to hold the raw prompt, got %q", promptStub)
	}
	if strings.Contains(agentFile, "Never print") {
		t.Errorf("expected the prompt text to stay out of src/agent.ts")
	}
}

// T21b (R18, D19): the spec hash and version reach agent.ts and package.json only as JSON strings.
func TestAgentSDKTargetEscapesTheSpecHashAndVersion(t *testing.T) {
	target, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, typeScriptTargetQuotingHash)
	if err != nil {
		t.Fatalf("could not build the target: %v", err)
	}
	outputStore := storage.NewMemoryFileStore()

	if _, err := target.Compile(newAgentSDKJobSearchSpec(), agentSDKJobSearchIntent(), outputStore); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	agentFile := typeScriptTargetReadFile(t, outputStore, "src/agent.ts")
	for _, expectedLine := range []string{`export const specHash: string = "ab\"c\\d";`, `export const version: string = "spec-ab\"c\\d";`} {
		if !strings.Contains(agentFile, expectedLine) {
			t.Errorf("expected agent.ts to hold %s, got:\n%s", expectedLine, agentFile)
		}
	}
	var packageFile struct {
		Forge struct {
			SpecHash string `json:"spec_hash"`
		} `json:"forge"`
	}
	if err := json.Unmarshal([]byte(typeScriptTargetReadFile(t, outputStore, "package.json")), &packageFile); err != nil {
		t.Fatalf("expected package.json to be valid JSON, got %v", err)
	}
	if packageFile.Forge.SpecHash != typeScriptTargetQuotedHash {
		t.Errorf("expected forge.spec_hash %q, got %q", typeScriptTargetQuotedHash, packageFile.Forge.SpecHash)
	}
}

// agentSDKRelativeImportPattern finds `from "./x"` and `import("../x")` style specifiers.
var agentSDKRelativeImportPattern = regexp.MustCompile(`(?:from\s+|import\s*\(\s*)"(\.{1,2}/[^"]*)"`)

// agentSDKDecoratorPattern finds a decorator at the start of a line.
var agentSDKDecoratorPattern = regexp.MustCompile(`(?m)^\s*@[A-Za-z_]+`)

// T22 (R19): every embedded and rendered .ts file is strippable TypeScript; only sdk_loader.ts names the SDK, inside import().
func TestAgentSDKProjectUsesOnlyStrippableTypeScript(t *testing.T) {
	_, outputStore := agentSDKCompileOrFail(t, newAgentSDKJobSearchSpec())
	typeScriptSources := map[string]string{}
	walkError := fs.WalkDir(assets.AgentSDKTemplateFiles, assets.AgentSDKProjectTemplateDirectory, func(templatePath string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(templatePath, ".ts") || strings.HasSuffix(templatePath, ".test.ts") {
			return err
		}
		content, readError := fs.ReadFile(assets.AgentSDKTemplateFiles, templatePath)
		typeScriptSources["embedded "+templatePath] = string(content)
		return readError
	})
	if walkError != nil {
		t.Fatalf("could not walk the embedded templates: %v", walkError)
	}
	typeScriptSources["rendered src/agent.ts"] = typeScriptTargetReadFile(t, outputStore, "src/agent.ts")
	if len(typeScriptSources) < 12 {
		t.Fatalf("expected at least 12 TypeScript sources, got %d", len(typeScriptSources))
	}

	sourceNames := []string{}
	for sourceName := range typeScriptSources {
		sourceNames = append(sourceNames, sourceName)
	}
	sort.Strings(sourceNames)
	for _, sourceName := range sourceNames {
		agentSDKCheckStrippable(t, sourceName, typeScriptSources[sourceName])
	}
}

// agentSDKCheckStrippable fails the test for TypeScript that Node type stripping cannot run.
func agentSDKCheckStrippable(t *testing.T, sourceName string, source string) {
	t.Helper()

	for _, forbidden := range []string{"enum ", "namespace "} {
		if strings.Contains(source, "\n"+forbidden) || strings.HasPrefix(source, forbidden) || strings.Contains(source, "export "+forbidden) {
			t.Errorf("%s uses %q, which type stripping cannot run", sourceName, forbidden)
		}
	}
	if agentSDKDecoratorPattern.MatchString(source) {
		t.Errorf("%s uses a decorator", sourceName)
	}
	for _, match := range agentSDKRelativeImportPattern.FindAllStringSubmatch(source, -1) {
		if path.Ext(match[1]) != ".ts" {
			t.Errorf("%s imports %q without the .ts ending", sourceName, match[1])
		}
	}
	namesSDK := strings.Contains(source, "@anthropic-ai/claude-agent-sdk")
	isLoader := strings.HasSuffix(sourceName, "src/forge/sdk_loader.ts")
	if namesSDK && !isLoader {
		t.Errorf("%s names the SDK package, only sdk_loader.ts may", sourceName)
	}
	if isLoader && !regexp.MustCompile(`import\(`).MatchString(source) {
		t.Errorf("sdk_loader.ts must load the SDK with import()")
	}
	if strings.Contains(source, "from \"@anthropic-ai/claude-agent-sdk\"") || strings.Contains(source, "from '@anthropic-ai/claude-agent-sdk'") {
		t.Errorf("%s imports the SDK statically", sourceName)
	}
}

// T47 (R05, E05, E06, E07): tool names that are blank, padded, look-alikes or break the mcp grammar are refused.
func TestMapAgentToolsRefusesBlankPaddedAndLookalikeNames(t *testing.T) {
	notAllowed := func(name string) string {
		return `tool "` + name + `" is not allowed; use Glob, Grep, Read, WebFetch, WebSearch or mcp:<connector>/<operation>`
	}
	const grammarReason = `mcp tool must look like mcp:<connector>/<operation> with connector [a-z0-9][a-z0-9-]* and operation [A-Za-z0-9][A-Za-z0-9_-]*, without "__"`
	testCases := []struct {
		name           string
		tools          []string
		expectedReason string
	}{
		{name: "blank", tools: []string{""}, expectedReason: notAllowed("")},
		{name: "padded with a space", tools: []string{"Read "}, expectedReason: notAllowed("Read ")},
		{name: "cyrillic look-alike", tools: []string{"Rеad"}, expectedReason: notAllowed("Rеad")},
		{name: "upper-case connector", tools: []string{"mcp:Jobs/list"}, expectedReason: grammarReason},
		{name: "operation starting with an underscore", tools: []string{"mcp:jobs/_list"}, expectedReason: grammarReason},
		{name: "empty connector", tools: []string{"mcp:/list"}, expectedReason: grammarReason},
		{name: "missing operation", tools: []string{"mcp:jobs/"}, expectedReason: grammarReason},
		{name: "the same mcp tool twice", tools: []string{"mcp:a/b", "mcp:a/b"}, expectedReason: `tool "mcp:a/b" is listed twice`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			node := designmodels.SpecNode{ID: "find_jobs", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectRead, Tools: testCase.tools}

			_, err := agentsdk.MapAgentTools(node)

			typeScriptTargetExpectUnsupported(t, err, "find_jobs", "tools", testCase.expectedReason)
		})
	}
}

// T48 (R05, E08): an agent with no tools maps to empty, never nil, lists and `builtin_tools: []` in the definition.
func TestAgentSDKTargetCompilesAnAgentWithNoTools(t *testing.T) {
	spec := newAgentSDKMinimalSpec()
	spec.Nodes[0].Tools = nil

	toolSet, err := agentsdk.MapAgentTools(spec.Nodes[0])
	_, outputStore := agentSDKCompileOrFail(t, spec)

	if err != nil || toolSet.BuiltinTools == nil || toolSet.AllowedTools == nil || toolSet.MCPConnectors == nil {
		t.Fatalf("expected empty non-nil lists, got %+v and %v", toolSet, err)
	}
	definition := agentSDKDefinitionOf(t, outputStore)
	for _, key := range []string{"builtin_tools", "allowed_tools", "spec_tools", "mcp_connectors"} {
		list, isList := definition[key].([]any)
		if !isList || len(list) != 0 {
			t.Errorf("expected %s to be an empty JSON list, got %v", key, definition[key])
		}
	}
}

// T52 (§4.1, E16): only a lower-case .md ending makes the stub line; `.MD` and plain text stay as the prompt.
func TestAgentSDKTargetStubLineDependsOnTheMdEnding(t *testing.T) {
	testCases := []struct {
		prompt       string
		expectedStub string
	}{
		{prompt: "", expectedStub: "Write the prompt for read_notes here."},
		{prompt: "prompts/read_notes.md", expectedStub: "Write the prompt for read_notes here."},
		{prompt: "docs/my prompt.md", expectedStub: "Write the prompt for read_notes here."},
		{prompt: "NOTES.MD", expectedStub: "NOTES.MD"},
		{prompt: "Read ../notes and summarise", expectedStub: "Read ../notes and summarise"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.prompt, func(t *testing.T) {
			spec := newAgentSDKMinimalSpec()
			spec.Nodes[0].Prompt = testCase.prompt

			_, outputStore := agentSDKCompileOrFail(t, spec)

			stub := strings.TrimSuffix(typeScriptTargetReadFile(t, outputStore, "prompts/read_notes.md"), "\n")
			if stub != testCase.expectedStub {
				t.Errorf("expected the stub %q, got %q", testCase.expectedStub, stub)
			}
		})
	}
}

// T53 (R17, E19): compiling again into a populated store leaves the same bytes and the stub is in KeptFiles.
func TestAgentSDKTargetRecompileIntoAPopulatedStoreChangesNothing(t *testing.T) {
	target := newAgentSDKRealTargetForTest(t)
	outputStore := storage.NewMemoryFileStore()
	firstResult, err := target.Compile(newAgentSDKJobSearchSpec(), agentSDKJobSearchIntent(), outputStore)
	if err != nil {
		t.Fatalf("first compile failed: %v", err)
	}
	firstBytes := map[string]string{}
	for _, outputPath := range firstResult.Files {
		firstBytes[outputPath] = typeScriptTargetReadFile(t, outputStore, outputPath)
	}

	secondResult, err := target.Compile(newAgentSDKJobSearchSpec(), agentSDKJobSearchIntent(), outputStore)

	if err != nil {
		t.Fatalf("second compile failed: %v", err)
	}
	for outputPath, content := range firstBytes {
		if typeScriptTargetReadFile(t, outputStore, outputPath) != content {
			t.Errorf("expected %s to keep its bytes", outputPath)
		}
	}
	if !reflect.DeepEqual(secondResult.Files, firstResult.Files) || !reflect.DeepEqual(secondResult.KeptFiles, []string{"prompts/find_jobs.md"}) {
		t.Errorf("expected equal Files and the stub kept, got %v and %v", secondResult.Files, secondResult.KeptFiles)
	}
	if len(firstResult.KeptFiles) != 0 || firstResult.KeptFiles == nil {
		t.Errorf("expected an empty, non-nil KeptFiles on a first compile, got %#v", firstResult.KeptFiles)
	}
}
