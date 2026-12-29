package simulate_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/compile-target/definitions"
	typeScript "harness_cli/compile-target/typescript"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/storage"
)

// sheetLinkProduct compiles the sheet template for TypeScript with a real-looking Google Sheets link and returns the
// project folder and the spec.
func sheetLinkProduct(t *testing.T) (string, *designmodels.WorkflowSpec) {
	t.Helper()
	catalogue, err := definitions.DefaultTemplateCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	template, found := catalogue.Template("sheet-report-email")
	if !found {
		t.Fatal("sheet-report-email template is missing")
	}
	documentID := "1aB3dE6gH" + "9jK2mN5pQ8sT1vW4yZ7bC0dFhJ4kL8nPq2Z"
	for index := range template.Spec.Nodes {
		if template.Spec.Nodes[index].ID == "read_sheet" {
			template.Spec.Nodes[index].Settings["url"] = "https://docs.google.com/spreadsheets/d/" + documentID + "/export?format=csv"
		}
	}
	project := t.TempDir()
	target, err := typeScript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles,
		func(*designmodels.WorkflowSpec) (string, error) { return slice23SpecHash, nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.Compile(template.Spec, proofDemoIntent("typescript"), storage.NewLocalFileStore(project)); err != nil {
		t.Fatal(err)
	}
	return project, template.Spec
}

// checkSheetProductRules runs the product check and returns its level 1.
func checkSheetProductRules(t *testing.T, project string, spec *designmodels.WorkflowSpec) simulate.ProductCheckLevelResult {
	t.Helper()
	report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
		Framework: "typescript", Store: storage.NewLocalFileStore(project), Folder: ".",
		Spec: spec, SpecHash: slice23SpecHash, NodeRunner: newSlice23FakeRunner(slice23NodeCheckLine("typescript", nil)),
		ProjectDirectory: project, Intent: proofDemoIntent("typescript"), Timeout: time.Minute, SkipProof: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return report.Levels[0]
}

// SI-3 (feature 013): a workflow that reads a sheet by its link passes level 1 of the product check.
func TestProductCheckPassesForASheetLink(t *testing.T) {
	project, spec := sheetLinkProduct(t)

	level := checkSheetProductRules(t, project, spec)

	if level.Status != simulate.ProductCheckPassed {
		t.Errorf("a sheet link must pass level 1, got %+v", level)
	}
}

// SI-3 (feature 013): the message names the file, the line and the rule, and never the value.
func TestProductCheckNamesTheRuleAndTheLineOfASecret(t *testing.T) {
	slackToken := "xo" + "xb-1234567890-abcdef"
	testCases := []struct {
		name     string
		filePath string
		content  string
		want     string
	}{
		{name: "text file", filePath: "SETUP.md", content: "# Setup\n\nuse " + slackToken + " here\n",
			want: "SETUP.md holds a secret-like value (rule slack_token, line 3)"},
		{name: "JSON file, a value no scanner rule knows", filePath: "settings.json", content: "{\n  \"name\": \"demo\",\n  \"nested\": [\n    \"sk-short-value\"\n  ]\n}\n",
			want: "settings.json holds a secret-like value (rule known_key_text, line 4)"},
		{name: "broken JSON file", filePath: "settings.json", content: "{\n  sk-short-value\n",
			want: "settings.json holds a secret-like value (rule known_key_text, line 2)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			project, spec := sheetLinkProduct(t)
			if err := os.WriteFile(filepath.Join(project, testCase.filePath), []byte(testCase.content), 0o600); err != nil {
				t.Fatal(err)
			}

			level := checkSheetProductRules(t, project, spec)

			if level.Status != simulate.ProductCheckFailed || !strings.Contains(level.Detail, testCase.want) {
				t.Errorf("expected %q, got %+v", testCase.want, level)
			}
			if strings.Contains(level.Detail, slackToken) || strings.Contains(level.Detail, "sk-short-value") {
				t.Errorf("the message holds the value: %q", level.Detail)
			}
		})
	}
}

// SI-3 (feature 013): the n8n check names the file, the line and the rule too, and never the value.
func TestN8nCheckNamesTheRuleAndTheLineOfASecret(t *testing.T) {
	slackToken := "xo" + "xb-1234567890-abcdef"
	store := compileN8nSlice19Product(t)
	workflowText, err := store.ReadFile("exports/n8n/workflow.json")
	if err != nil {
		t.Fatal(err)
	}
	changedText := strings.Replace(string(workflowText), `"Daily news"`, `"`+slackToken+`"`, 1)
	if err := store.WriteFile("exports/n8n/workflow.json", []byte(changedText)); err != nil {
		t.Fatal(err)
	}

	report, _ := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", &fakeN8nContainer{available: true}, n8nSlice19TestHash)

	detail := report.Levels[0].Detail
	if !strings.Contains(detail, "workflow.json holds a secret-like value (rule slack_token, line ") {
		t.Errorf("expected the rule and the line, got %q", detail)
	}
	if strings.Contains(detail, slackToken) {
		t.Errorf("the message holds the value: %q", detail)
	}
}
