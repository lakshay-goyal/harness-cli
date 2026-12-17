package build_test

import (
	"encoding/json"
	"path"
	"strings"
	"testing"

	agentsdk "harness_cli/compile-target/agent-sdk"
	n8n "harness_cli/compile-target/n8n"
	python "harness_cli/compile-target/python"
	typescript "harness_cli/compile-target/typescript"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// frameworkProduct is one product of a framework, compiled by the real compile target into its own project folder.
type frameworkProduct struct {
	framework string
	folder    string // where the product is, relative to the project folder; "." for the TypeScript project
	store     *storage.MemoryFileStore
}

// frameworkProductFolders is where each framework's product lives (S01 step 2, table of detectors).
var frameworkProductFolders = map[string]string{
	"typescript": ".",
	"python":     "exports/python",
	"crewai":     "exports/crewai",
	"langgraph":  "exports/langgraph",
	"n8n":        "exports/n8n",
	"agent-sdk":  "exports/agent-sdk",
}

// prefixedFileStore writes into a sub folder of another store, as `forge build` does for exports/<framework>.
type prefixedFileStore struct {
	inner  types.FileStore
	prefix string
}

func (store prefixedFileStore) full(relativePath string) string {
	if store.prefix == "" || store.prefix == "." {
		return relativePath
	}
	return path.Join(store.prefix, relativePath)
}

func (store prefixedFileStore) ReadFile(relativePath string) ([]byte, error) {
	return store.inner.ReadFile(store.full(relativePath))
}

func (store prefixedFileStore) WriteFile(relativePath string, data []byte) error {
	return store.inner.WriteFile(store.full(relativePath), data)
}

func (store prefixedFileStore) FileExists(relativePath string) (bool, error) {
	return store.inner.FileExists(store.full(relativePath))
}

func (store prefixedFileStore) AppendFile(relativePath string, data []byte) error {
	return store.inner.AppendFile(store.full(relativePath), data)
}

func (store prefixedFileStore) DeleteFile(relativePath string) error {
	return store.inner.DeleteFile(store.full(relativePath))
}

func (store prefixedFileStore) RootDirectory() string { return store.inner.RootDirectory() }

func (store prefixedFileStore) ListFiles(relativeDirectory string) ([]string, error) {
	listed, err := store.inner.ListFiles(store.full(relativeDirectory))
	if err != nil || store.prefix == "" || store.prefix == "." {
		return listed, err
	}
	stripped := []string{}
	for _, file := range listed {
		stripped = append(stripped, strings.TrimPrefix(file, store.prefix+"/"))
	}
	return stripped, nil
}

// frameworkProductSpec is the spec each framework compiles: the agent spec for the Agent SDK (it needs exactly one
// agent node and n8n refuses agent nodes), the X posting spec with its model step for the rest.
func frameworkProductSpec(framework string) (*designmodels.WorkflowSpec, *intakemodels.IntentContract) {
	if framework == "agent-sdk" {
		return newAgentSDKJobSearchSpec(), agentSDKJobSearchIntent()
	}
	return newXPostingCompileSpec(), testutil.NewJobSearchIntent()
}

// newFrameworkTarget builds the real compile target of a framework on the embedded templates and the fixed hash.
func newFrameworkTarget(t *testing.T, framework string) types.CompileTarget {
	t.Helper()
	var target types.CompileTarget
	var err error
	switch framework {
	case "typescript":
		target, err = typescript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, typeScriptTargetFixedHash)
	case "n8n":
		target, err = n8n.NewTarget(assets.N8nNodeTypesJSON, typeScriptTargetFixedHash)
	case "agent-sdk":
		target, err = agentsdk.NewTarget(assets.AgentSDKTemplateFiles, typeScriptTargetFixedHash)
	default:
		target, err = python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
	}
	if err != nil {
		t.Fatalf("could not build the %s target: %v", framework, err)
	}
	return target
}

// compileFrameworkProduct compiles the product of one framework into a fresh project folder.
func compileFrameworkProduct(t *testing.T, framework string) *frameworkProduct {
	t.Helper()
	folder := frameworkProductFolders[framework]
	store := storage.NewMemoryFileStore()
	spec, intent := frameworkProductSpec(framework)
	if _, err := newFrameworkTarget(t, framework).Compile(spec, intent, prefixedFileStore{inner: store, prefix: folder}); err != nil {
		t.Fatalf("could not compile the %s product: %v", framework, err)
	}
	return &frameworkProduct{framework: framework, folder: folder, store: store}
}

// everyFramework lists the six frameworks in the order of the login question.
func everyFramework() []string {
	return intakemodels.FrameworkOptions()
}

// signedIntentFor is a contract signed for a framework; only its target matters to the validator.
func signedIntentFor(framework string) *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	return intent
}

// filePath is a path inside the product, relative to the project folder.
func (product *frameworkProduct) filePath(relativePath string) string {
	if product.folder == "." {
		return relativePath
	}
	return product.folder + "/" + relativePath
}

// n8nWorkflowFile finds workflow.json of an n8n product: today one level deeper, in exports/n8n/n8n/.
func (product *frameworkProduct) n8nWorkflowFile(t *testing.T) string {
	t.Helper()
	for _, candidate := range []string{"exports/n8n/n8n/workflow.json", "exports/n8n/workflow.json"} {
		exists, err := product.store.FileExists(candidate)
		if err == nil && exists {
			return candidate
		}
	}
	t.Fatal("the n8n product has no workflow.json")
	return ""
}

// editJSON reads a JSON file of the product, lets edit change it and writes it back.
func (product *frameworkProduct) editJSON(t *testing.T, filePath string, edit func(document map[string]any)) {
	t.Helper()
	text, err := product.store.ReadFile(filePath)
	if err != nil {
		t.Fatalf("could not read %s: %v", filePath, err)
	}
	document := map[string]any{}
	if err := json.Unmarshal(text, &document); err != nil {
		t.Fatalf("%s is not a JSON object: %v", filePath, err)
	}
	edit(document)
	changed, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := product.store.WriteFile(filePath, changed); err != nil {
		t.Fatal(err)
	}
}

// replaceInFile replaces text in a file of the product and fails when the text is not there, so a mutation never
// silently changes nothing.
func (product *frameworkProduct) replaceInFile(t *testing.T, filePath string, oldText string, newText string) {
	t.Helper()
	text, err := product.store.ReadFile(filePath)
	if err != nil {
		t.Fatalf("could not read %s: %v", filePath, err)
	}
	if !strings.Contains(string(text), oldText) {
		t.Fatalf("%s does not contain %q", filePath, oldText)
	}
	if err := product.store.WriteFile(filePath, []byte(strings.ReplaceAll(string(text), oldText, newText))); err != nil {
		t.Fatal(err)
	}
}
