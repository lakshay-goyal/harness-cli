package build_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// n8nSlice19Spec is a block-based n8n workflow used by the direct build and mapping tests.
func n8nSlice19Spec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * *", Timezone: "Europe/London"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 7 * * *", "tz": "Europe/London"}},
			{ID: "read", Kind: designmodels.NodeKindAction, Block: "feed.read", Effects: designmodels.NodeEffectRead, Settings: map[string]any{"url": "https://news.example.com/rss"}},
			{ID: "fresh", Kind: designmodels.NodeKindTransform, Block: "list.new_only", Settings: map[string]any{"key": "link"}},
			{ID: "has_news", Kind: designmodels.NodeKindBranch, Block: "flow.condition", Settings: map[string]any{"field": "items", "not_equals": []any{}, "true_node": "summarize", "false_node": "nothing"}},
			{ID: "summarize", Kind: designmodels.NodeKindLLM, Block: "text.write", Settings: map[string]any{"prompt": "Summarise the news items.", "model": "tier:fast"}},
			{ID: "approve", Kind: designmodels.NodeKindHuman, Block: "approval.ask", Settings: map[string]any{"channel": "email:news@example.com", "message": "Approve the news email"}},
			{ID: "send", Kind: designmodels.NodeKindAction, Block: "email.send", Effects: designmodels.NodeEffectExternalWrite,
				Settings: map[string]any{"to": "news@example.com", "subject": "{{ summarize.out.text }}", "body": "Daily digest"}},
			{ID: "nothing", Kind: designmodels.NodeKindAction, Block: "log.write", Effects: designmodels.NodeEffectWrite,
				Settings: map[string]any{"message": "nothing new", "level": "info"}},
		},
		Edges: [][2]string{
			{"start", "read"}, {"read", "fresh"}, {"fresh", "has_news"}, {"has_news", "summarize"},
			{"has_news", "nothing"}, {"summarize", "approve"}, {"approve", "send"},
		},
	}
}

func n8nSlice19Intent(framework string) *intakemodels.IntentContract {
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingN8nSelfHosted}
	return intent
}

func newBuildStrategiesFromDependencies(fixture *buildServiceFixture, dependencies types.BuildDependencies) []types.BuildStrategy {
	return build.NewBuildStrategies(dependencies, fixture.settings, testutil.DiscardLogger(), fixture.clock)
}

// n8nRealCompileService compiles the fixture spec with the real n8n target into the fixture project store.
type n8nRealCompileService struct {
	t       *testing.T
	store   types.FileStore
	spec    *designmodels.WorkflowSpec
	intent  *intakemodels.IntentContract
	hash    string
	targets []string
	calls   int
}

func (service *n8nRealCompileService) Compile(ctx context.Context, targetName string, outDirectory string) (buildmodels.CompileResult, error) {
	service.calls++
	service.targets = append(service.targets, targetName)
	target, err := n8ntarget.NewTarget(assets.N8nNodeTypesJSON, func(*designmodels.WorkflowSpec) (string, error) { return service.hash, nil })
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	return target.Compile(service.spec, service.intent, service.store)
}

func (service *n8nRealCompileService) TargetNames() []string { return []string{"n8n"} }

func (service *n8nRealCompileService) CheckTargetCanCompile(targetName string, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error {
	target, err := n8ntarget.NewTarget(assets.N8nNodeTypesJSON, func(*designmodels.WorkflowSpec) (string, error) { return service.hash, nil })
	if err != nil {
		return err
	}
	if problems := target.CheckSpec(spec, intent); len(problems) > 0 {
		return errors.New(problems[0].Message)
	}
	return nil
}

// T1: direct n8n build writes four files directly into exports/n8n/ with the label and spec hash, never compiles
// TypeScript and never runs the builder; the strategy is registered and ErrN8nImportFailed is typed.
func TestN8nDirectBuildWritesFourFilesDirectlyWithNoTypeScriptBuild(t *testing.T) {
	spec := n8nSlice19Spec()
	fixture := newBuildServiceFixture(t, spec)
	fixture.intentService.intent = n8nSlice19Intent("n8n")
	realCompile := &n8nRealCompileService{t: t, store: fixture.projectStore, spec: spec, intent: fixture.intentService.intent, hash: nodeBodyTestSpecHash}
	strategies := buildNewStrategiesWithCompile(fixture, realCompile)
	dependencies := directBuildDependencies(fixture, strategies, nil)
	dependencies.CompileService = realCompile

	result, err := directBuildRun(fixture, dependencies)

	if err != nil {
		t.Fatalf("expected the direct n8n build to pass, got %v", err)
	}
	if realCompile.calls != 1 || !reflect.DeepEqual(realCompile.targets, []string{"n8n"}) {
		t.Errorf("expected one n8n compile and no TypeScript compile, got %d %v", realCompile.calls, realCompile.targets)
	}
	if len(fixture.coreAdapter.requests) != 0 {
		t.Errorf("n8n direct build must not call the builder, got %d calls", len(fixture.coreAdapter.requests))
	}
	if fixture.exportService.calls != 0 {
		t.Errorf("n8n direct build must not run the legacy framework export, got %d calls", fixture.exportService.calls)
	}
	for _, path := range []string{
		"exports/n8n/workflow.json", "exports/n8n/workflow.mock.json", "exports/n8n/forge_workflow.json", "exports/n8n/compile-report.json", "exports/n8n/SETUP.md",
	} {
		if exists, _ := fixture.projectStore.FileExists(path); !exists {
			t.Errorf("expected direct output %s", path)
		}
	}
	for _, legacy := range []string{"n8n/workflow.json", "src/main.ts", "exports/n8n/n8n/workflow.json", "SETUP.md"} {
		if exists, _ := fixture.projectStore.FileExists(legacy); exists {
			t.Errorf("n8n direct build must not write %s", legacy)
		}
	}
	labelText, _ := fixture.projectStore.ReadFile("exports/n8n/forge_workflow.json")
	var label struct {
		Framework string `json:"framework"`
		SpecHash  string `json:"spec_hash"`
	}
	if err := json.Unmarshal(labelText, &label); err != nil || label.Framework != "n8n" || label.SpecHash != nodeBodyTestSpecHash {
		t.Errorf("expected n8n label with spec hash, got %s (%v)", labelText, err)
	}
	if result.Export.Framework != "n8n" || !result.Export.Exported || result.Export.Directory != "exports/n8n" || result.Export.Files != 5 || result.Export.Checked || result.Export.TestStatus != "" || result.Export.TestedFolder != "" {
		t.Errorf("unexpected n8n export result %+v", result.Export)
	}
	if result.TestStatus != "" || result.TestedFolder != "" || !result.GateApproved {
		t.Errorf("unchecked n8n build must not claim tested status or folder, got %+v", result)
	}
	encodedResult, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encodedResult), `"test_status":"tested"`) || strings.Contains(string(encodedResult), `"tested_folder"`) {
		t.Errorf("unchecked n8n build JSON must omit tested status/folder, got %s", encodedResult)
	}
	// Strategy registration: all six frameworks have a strategy.
	all := buildNewStrategiesWithCompile(fixture, realCompile)
	if len(all) != 6 {
		t.Fatalf("expected six registered strategies, got %d", len(all))
	}

	var importError *builderrors.ErrN8nImportFailed
	err = builderrors.NewErrN8nImportFailed("node x is empty")
	if !errors.As(err, &importError) || importError.ErrorCode() != "n8n_import_failed" || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCheckFailed {
		t.Errorf("expected ErrN8nImportFailed with check-failed exit, got %v", err)
	}
}

func buildNewStrategiesWithCompile(fixture *buildServiceFixture, compile types.CompileService) []types.BuildStrategy {
	dependencies := directBuildDependencies(fixture, nil, nil)
	dependencies.CompileService = compile
	return newBuildStrategiesFromDependencies(fixture, dependencies)
}

// T2: every n8n block gets real settings, exact verified versions, mapped status, no empty settings, and the
// approval/dedupe differences are shown in the report.
func TestN8nBlockSettingsVersionsConnectionsAndDifferences(t *testing.T) {
	spec := n8nSlice19Spec()
	output := n8nTestCompile(t, spec, n8nSlice19Intent("n8n"))
	if problems := n8ntarget.FindEmptySettings(output.Workflow); len(problems) != 0 {
		t.Errorf("n8n workflow has empty settings: %v", problems)
	}
	if problems := n8ntarget.FindPlaceholders(output.Workflow); len(problems) != 0 {
		t.Errorf("n8n workflow has placeholders: %v", problems)
	}
	if ids := n8ntarget.FindNeedsSetup(output.Report); len(ids) != 0 {
		t.Errorf("finished n8n product must have no needs_setup step, got %v", ids)
	}
	// Versions and required settings per block.
	node := n8nTestNode(t, output.Workflow, "start")
	if node.Type != "n8n-nodes-base.scheduleTrigger" || node.TypeVersion != 1.2 {
		t.Errorf("scheduleTrigger version/type = %v %s", node.TypeVersion, node.Type)
	}
	rule := node.Parameters["rule"].(map[string]any)["interval"].([]any)[0].(map[string]any)
	if rule["field"] != "cronExpression" || rule["expression"] != "0 7 * * *" {
		t.Errorf("scheduleTrigger rule = %+v", rule)
	}
	read := n8nTestNode(t, output.Workflow, "read")
	if read.Type != "n8n-nodes-base.rssFeedRead" || read.TypeVersion != 1.2 || read.Parameters["url"] != "https://news.example.com/rss" {
		t.Errorf("rssFeedRead = %+v", read)
	}
	fresh := n8nTestNode(t, output.Workflow, "fresh")
	if fresh.Type != "n8n-nodes-base.removeDuplicates" || fresh.TypeVersion != 2 ||
		fresh.Parameters["operation"] != "removeItemsSeenInPreviousExecutions" ||
		fresh.Parameters["logic"] != "removeItemsWithAlreadySeenKeyValues" {
		t.Errorf("removeDuplicates = %+v", fresh)
	}
	if !strings.Contains(fresh.Parameters["dedupeValue"].(string), "link") {
		t.Errorf("removeDuplicates dedupeValue = %v", fresh.Parameters["dedupeValue"])
	}
	if !strings.Contains(fresh.Notes, "before the email send") || !strings.Contains(fresh.Notes, "retry the send") || !strings.Contains(fresh.Notes, "titles and links") {
		t.Errorf("removeDuplicates difference note = %q", fresh.Notes)
	}
	hasNews := n8nTestNode(t, output.Workflow, "has_news")
	if hasNews.Type != "n8n-nodes-base.if" || hasNews.TypeVersion != 2.2 {
		t.Errorf("if node = %+v", hasNews)
	}
	condition := hasNews.Parameters["conditions"].(map[string]any)["conditions"].([]any)[0].(map[string]any)
	if condition["leftValue"] == nil || condition["operator"] == nil {
		t.Errorf("if conditions = %+v", condition)
	}
	mainOutputs := output.Workflow.Connections["has_news"]["main"]
	if len(mainOutputs) != 2 || len(mainOutputs[0]) != 1 || mainOutputs[0][0].Node != "summarize" || len(mainOutputs[1]) != 1 || mainOutputs[1][0].Node != "nothing" {
		t.Errorf("if node must have two outputs true then false, got %+v", mainOutputs)
	}
	summarize := n8nTestNode(t, output.Workflow, "summarize")
	if summarize.Type != "@n8n/n8n-nodes-langchain.chainLlm" || summarize.TypeVersion != 1.4 || summarize.Parameters["promptType"] != "define" || summarize.Parameters["text"] != "Summarise the news items." {
		t.Errorf("chainLlm = %+v", summarize)
	}
	model := n8nTestNode(t, output.Workflow, "summarize model")
	if model.Type != "@n8n/n8n-nodes-langchain.lmChatOpenRouter" || model.TypeVersion != 1 || model.Parameters["model"] != openRouterModelForTest {
		t.Errorf("lmChatOpenRouter = %+v", model)
	}
	if model.Credentials["openRouterApi"].Name == "" {
		t.Errorf("lmChatOpenRouter credential openRouterApi missing: %+v", model.Credentials)
	}
	approve := n8nTestNode(t, output.Workflow, "approve")
	if approve.Type != "n8n-nodes-base.gmail" || approve.TypeVersion != 2.2 || approve.Parameters["operation"] != "sendAndWait" ||
		approve.Parameters["responseType"] != "approval" || approve.Parameters["sendTo"] != "news@example.com" {
		t.Errorf("approval gmail = %+v", approve)
	}
	options, _ := approve.Parameters["options"].(map[string]any)
	if limitWait, _ := options["limitWaitTime"].(bool); !limitWait {
		t.Errorf("approval options.limitWaitTime missing: %+v", approve.Parameters)
	}
	if !strings.Contains(approve.Notes, "two emails") || !strings.Contains(approve.Notes, "only if the user agrees") {
		t.Errorf("approval double-email note = %q", approve.Notes)
	}
	send := n8nTestNode(t, output.Workflow, "send")
	if send.Type != "n8n-nodes-base.gmail" || send.TypeVersion != 2.2 || send.Parameters["operation"] != "send" ||
		send.Parameters["sendTo"] != "news@example.com" || send.Parameters["subject"] != "={{ $('summarize').item.json.text }}" ||
		send.Parameters["emailType"] != "text" || send.Parameters["message"] != "Daily digest" {
		t.Errorf("send gmail = %+v", send)
	}
	nothing := n8nTestNode(t, output.Workflow, "nothing")
	if nothing.Type != "n8n-nodes-base.dataTable" || nothing.TypeVersion != 1 ||
		nothing.Parameters["resource"] != "row" || nothing.Parameters["operation"] != "create" || nothing.Parameters["dataTableId"] != "forge_failures_log" {
		t.Errorf("dataTable = %+v", nothing)
	}
	reportNotes := strings.Join(output.Report.Notes, " | ")
	if !strings.Contains(reportNotes, "two emails") || !strings.Contains(reportNotes, "send directly instead only if the user agrees") {
		t.Errorf("report must show the approval difference, got %q", reportNotes)
	}
	if !strings.Contains(reportNotes, "marks items seen when it runs, before the email send") {
		t.Errorf("report must show the removeDuplicates difference, got %q", reportNotes)
	}
}

// T2: failure routes use the node error output with onError/retryOnFail names; if has two main outputs plus error.
func TestN8nFailureRouteUsesErrorOutputAndRetryOnFail(t *testing.T) {
	spec := n8nSlice19Spec()
	// give approve a retry policy and a failure route to log.write
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == "approve" {
			spec.Nodes[index].OnFail = "route(nothing)"
			spec.Nodes[index].Retry = &designmodels.RetryPolicy{On: []string{"429"}, Max: 3, Backoff: designmodels.RetryBackoffFixed}
		}
	}
	spec.Edges = append(spec.Edges, [2]string{"approve", "nothing"})
	output := n8nTestCompile(t, spec, n8nSlice19Intent("n8n"))
	approve := n8nTestNode(t, output.Workflow, "approve")
	if approve.OnError != "continueErrorOutput" || !approve.RetryOnFail || approve.MaxTries != 3 {
		t.Errorf("expected onError/retryOnFail on approve, got %+v", approve)
	}
	mainOutputs := output.Workflow.Connections["approve"]["main"]
	if len(mainOutputs) != 2 || len(mainOutputs[0]) != 2 || mainOutputs[0][0].Node != "send" || mainOutputs[0][1].Node != "nothing" ||
		len(mainOutputs[1]) != 1 || mainOutputs[1][0].Node != "nothing" {
		t.Errorf("expected normal output 0 for send and nothing, error output 1 for nothing, got %+v", mainOutputs)
	}
	for _, wanted := range []string{`"onError": "continueErrorOutput"`, `"retryOnFail": true`, `"maxTries": 3`} {
		if !strings.Contains(output.WorkflowText, wanted) {
			t.Errorf("workflow.json must contain %s", wanted)
		}
	}
	// The import side of adopt reads these exact names: guard against a rename.
	var raw struct {
		Nodes []map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(output.WorkflowText), &raw); err != nil {
		t.Fatal(err)
	}
	for _, node := range raw.Nodes {
		retryOnFail, retryIsBool := node["retryOnFail"].(bool)
		if node["name"] == "approve" && (node["onError"] != "continueErrorOutput" || !retryIsBool || !retryOnFail) {
			t.Errorf("JSON node fields = %+v", node)
		}
	}
}

// T2: gmail 2.1 (older) is accepted by the catalogue and importer, not wrong.
func TestN8nOlderGmailVersionIsAccepted(t *testing.T) {
	var catalog buildmodels.N8nNodeTypeCatalog
	if err := json.Unmarshal(assets.N8nNodeTypesJSON, &catalog); err != nil {
		t.Fatal(err)
	}
	gmail := catalog.Connectors["gmail"]
	if gmail.TypeVersion != 2.2 {
		t.Errorf("expected current gmail version 2.2, got %v", gmail.TypeVersion)
	}
	gmail.TypeVersion = 2.1
	catalogJSON, err := json.Marshal(map[string]any{"schema_version": 1, "nodes": catalog.Nodes, "connectors": map[string]any{"gmail": gmail}})
	if err != nil {
		t.Fatalf("could not marshal the older gmail catalogue: %v", err)
	}
	if _, err := n8ntarget.DecodeN8nCatalog(catalogJSON); err != nil {
		t.Errorf("catalogue must accept older gmail 2.1: %v", err)
	}
}

// T5: the framework detector reads the direct exports/n8n layout: workflow.json nodes/connections, catalogue types,
// no src folder, and forge_workflow.json label + spec hash.
func TestN8nDirectProductDetectorUsesLabelAndSpecHash(t *testing.T) {
	spec := n8nSlice19Spec()
	fixture := newBuildServiceFixture(t, spec)
	fixture.intentService.intent = n8nSlice19Intent("n8n")
	realCompile := &n8nRealCompileService{t: t, store: fixture.projectStore, spec: spec, intent: fixture.intentService.intent, hash: nodeBodyTestSpecHash}
	dependencies := directBuildDependencies(fixture, buildNewStrategiesWithCompile(fixture, realCompile), nil)
	dependencies.CompileService = realCompile
	if _, err := directBuildRun(fixture, dependencies); err != nil {
		t.Fatalf("direct build: %v", err)
	}
	detection := compiletarget.DetectFramework(fixture.projectStore, "exports/n8n", nodeBodyTestSpecHash)
	if detection.Framework != "n8n" {
		t.Fatalf("expected detector n8n on exports/n8n, got %+v", detection)
	}
	stale := compiletarget.DetectFramework(fixture.projectStore, "exports/n8n", strings.Repeat("c", 64))
	if stale.Framework != "" || !strings.Contains(strings.Join(stale.Reasons, " "), "another build") {
		t.Errorf("expected old spec hash detected as another build, got %+v", stale)
	}
}

// T6: the demo block design passes CheckSpec and compiles for n8n; a route on a non-check step is wired with no
// warning; the glossary names the n8n check levels and pinned container.
func TestN8nDemoDesignCheckSpecCompilesAndDocsUpdated(t *testing.T) {
	spec := n8nSlice19Spec()
	target := n8nTestNewTarget(t)
	if problems := target.CheckSpec(spec, n8nSlice19Intent("n8n")); len(problems) != 0 {
		t.Fatalf("n8n CheckSpec refused the demo block design: %+v", problems)
	}
	if _, err := target.Compile(spec, n8nSlice19Intent("n8n"), storage.NewMemoryFileStore()); err != nil {
		t.Fatalf("n8n demo design compile: %v", err)
	}
	routeSpec := n8nSlice19Spec()
	for index := range routeSpec.Nodes {
		if routeSpec.Nodes[index].ID == "approve" {
			routeSpec.Nodes[index].OnFail = "route(nothing)"
		}
	}
	routeSpec.Edges = append(routeSpec.Edges, [2]string{"approve", "nothing"})
	if problems := target.CheckSpec(routeSpec, n8nSlice19Intent("n8n")); len(problems) != 0 {
		t.Errorf("n8n route on a non-check step must not warn or fail, got %+v", problems)
	}
	if _, err := target.Compile(routeSpec, n8nSlice19Intent("n8n"), storage.NewMemoryFileStore()); err != nil {
		t.Errorf("n8n route spec must compile: %v", err)
	}
	glossary, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "glossary.md"))
	if err != nil {
		t.Fatalf("docs/glossary.md: %v", err)
	}
	for _, wanted := range []string{"n8n check levels", "pinned n8n container", "workflow.mock.json"} {
		if !strings.Contains(string(glossary), wanted) {
			t.Errorf("docs/glossary.md must define %q", wanted)
		}
	}
}

// n8nLegacyExistsFailingStore fails FileExists for the old one-level-deeper n8n product paths.
type n8nLegacyExistsFailingStore struct {
	types.FileStore
}

func (store n8nLegacyExistsFailingStore) FileExists(relativePath string) (bool, error) {
	if strings.HasPrefix(relativePath, "exports/n8n/n8n/") {
		return false, testutil.ErrDiskFull
	}
	return store.FileStore.FileExists(relativePath)
}

// F7 (slice 19 review): a FileExists error while cleaning old n8n files is a typed writing error, never swallowed.
func TestN8nDirectBuildReturnsTypedErrorWhenLegacyFileCheckFails(t *testing.T) {
	spec := n8nSlice19Spec()
	fixture := newBuildServiceFixture(t, spec)
	fixture.intentService.intent = n8nSlice19Intent("n8n")
	fixture.projectStore = n8nLegacyExistsFailingStore{FileStore: fixture.projectStore}
	realCompile := &n8nRealCompileService{t: t, store: fixture.projectStore, spec: spec, intent: fixture.intentService.intent, hash: nodeBodyTestSpecHash}
	dependencies := directBuildDependencies(fixture, buildNewStrategiesWithCompile(fixture, realCompile), nil)
	dependencies.CompileService = realCompile

	_, err := directBuildRun(fixture, dependencies)

	var writingError *builderrors.ErrWritingCompiledProject
	if !errors.As(err, &writingError) {
		t.Fatalf("expected ErrWritingCompiledProject when FileExists fails, got %v", err)
	}
	if !strings.Contains(err.Error(), "exports/n8n/n8n/") {
		t.Errorf("expected the error to name the legacy path, got %v", err)
	}
}
