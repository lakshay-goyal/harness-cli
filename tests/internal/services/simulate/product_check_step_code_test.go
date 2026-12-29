package simulate_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/compile-target/n8n"
	"harness_cli/compile-target/python"
	typeScript "harness_cli/compile-target/typescript"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// checkStepCodeRules compiles the demo workflow with one code.custom step and returns level 1 of the product check.
func checkStepCodeRules(t *testing.T, framework string, source string) simulate.ProductCheckLevelResult {
	t.Helper()
	language := map[string]string{"typescript": "typescript", "python": "python", "n8n": "javascript"}[framework]
	return checkStepRules(t, framework, "code.custom", map[string]any{"language": language, "source": source})
}

// checkStepRules compiles the demo workflow with one step of the block and returns level 1 of the product check.
func checkStepRules(t *testing.T, framework string, block string, settings map[string]any) simulate.ProductCheckLevelResult {
	t.Helper()
	spec := proofDemoSpec()
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == "new_items" {
			spec.Nodes[index].Block = block
			spec.Nodes[index].Settings = settings
		}
	}
	store := storage.NewMemoryFileStore()
	if _, err := stepCodeTarget(t, framework).Compile(spec, proofDemoIntent(framework), store); err != nil {
		t.Fatal(err)
	}
	folder := "."
	if framework == "n8n" {
		folder = "n8n"
	}
	// Without a process runner only level 1 can give a result; n8n also returns its failed level as an error.
	report, _ := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
		Framework: framework, Store: store, Folder: folder, Spec: spec, SpecHash: slice23SpecHash,
		Intent: proofDemoIntent(framework), SkipProof: true,
	})
	return report.Level(1)
}

// stepCodeTarget returns the compile target of the framework.
func stepCodeTarget(t *testing.T, framework string) types.CompileTarget {
	t.Helper()
	hash := func(*designmodels.WorkflowSpec) (string, error) { return slice23SpecHash, nil }
	var target types.CompileTarget
	var err error
	switch framework {
	case "typescript":
		target, err = typeScript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, hash)
	case "python":
		target, err = python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, hash)
	default:
		target, err = n8n.NewTarget(assets.N8nNodeTypesJSON, hash)
	}
	if err != nil {
		t.Fatal(err)
	}
	return target
}

// SI-4 (feature 013): code that reads a token by its name passes the product check, as it passes rule L0-05 of the
// design. Otherwise the user pays for the build and is stopped at the simulation for a value that is no secret.
func TestProductCheckAcceptsStepCodeThatReadsAToken(t *testing.T) {
	testCases := []struct{ name, framework, source string }{
		{"TypeScript input", "typescript", "function body(inputs: any) {\n  const token = inputs.fetch.token;\n  return { token };\n}"},
		{"TypeScript environment", "typescript", "function body() {\n  const apiKey = process.env.NEWS_API_KEY!;\n  return { ok: apiKey !== \"\" };\n}"},
		{"TypeScript call without a semicolon", "typescript", "function body(inputs: any) {\n  const token = read_token(inputs)\n  const nextToken = inputs.fetch.token\n  return { token, nextToken };\n}"},
		{"Python", "python", "def body(inputs, context):\n    page_token = inputs.next_page_token\n    return {\"page\": page_token}"},
		{"TypeScript call after a closed text", "typescript", "function body(inputs: any) {\n  return { next: \"page_token:\"+encodeURIComponent(inputs.page_token) };\n}"},
		{"n8n call after a closed text", "n8n", "return { next: 'page_token:'+encodeURIComponent(inputs.page_token) };"},
		{"n8n", "n8n", "const token = inputs.fetch.token;\nconst page_token = read_token(inputs)\nreturn { token };"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			level := checkStepCodeRules(t, testCase.framework, testCase.source)

			if level.Status != simulate.ProductCheckPassed {
				t.Errorf("code without a secret must pass level 1, got %+v", level)
			}
		})
	}
}

// SI-4 (feature 013): a key that is written in the code itself is still found, and the message never holds it.
func TestProductCheckFindsAKeyInStepCode(t *testing.T) {
	quotedKey := "SG" + ".hunter2hunter2.hunter2hunter2"
	webToken := "eyJ" + "hbGciOiJIUzI1" + ".eyJ" + "zdWIiOiIxMjM0" + ".c2lnbmF0dXJl"
	bracketPassword := "Kx9(mQ2" + "-vT7w"
	plainPassword := "Kx9(mQ2" + "vT7w"
	testCases := []struct{ name, framework, source, wantRule string }{
		{"quoted value with a round bracket in TypeScript", "typescript", "function body() {\n  const password = \"" + bracketPassword + "\";\n  return { password };\n}", "credential_assignment"},
		{"quoted value with a square bracket in TypeScript", "typescript", "function body() {\n  const password = \"Kx9[mQ2" + "_vT7w\";\n  return { password };\n}", "credential_assignment"},
		{"value with a bracket in backticks", "typescript", "function body() {\n  const password = `" + bracketPassword + "`;\n  return { password };\n}", "credential_assignment"},
		{"quoted value with a bracket in Python", "python", "def body(inputs, context):\n    password = \"" + bracketPassword + "\"\n    return {\"password\": password}", "credential_assignment"},
		{"quoted value with a bracket in n8n", "n8n", "const password = '" + bracketPassword + "';\nreturn { password };", "credential_assignment"},
		{"quoted value with only a bracket in n8n", "n8n", "const password = '" + plainPassword + "';\nreturn { password };", "credential_assignment"},
		{"quoted value in TypeScript", "typescript", "function body() {\n  const apiKey = \"" + quotedKey + "\";\n  return { ok: apiKey !== \"\" };\n}", "credential_assignment"},
		{"quoted value in Python", "python", "def body(inputs, context):\n    api_key = \"" + quotedKey + "\"\n    return {\"ok\": api_key != \"\"}", "credential_assignment"},
		{"known key in n8n", "n8n", "const token = read_token(`" + webToken + "`);\nreturn { token };", "credential_assignment"},
		{"known key without quotes", "typescript", "function body() {\n  // token = " + webToken + "\n  return {};\n}", "json_web_token"},
		{"known key inside a call", "typescript", "function body() {\n  const token = read_token(`" + webToken + "`);\n  return { token };\n}", "credential_assignment"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			level := checkStepCodeRules(t, testCase.framework, testCase.source)

			if level.Status != simulate.ProductCheckFailed || !strings.Contains(level.Detail, "holds a secret-like value (rule "+testCase.wantRule) {
				t.Errorf("expected rule %s, got %+v", testCase.wantRule, level)
			}
			for _, value := range []string{quotedKey, webToken, bracketPassword, plainPassword} {
				if strings.Contains(level.Detail, value) {
					t.Errorf("the message holds the value: %q", level.Detail)
				}
			}
		})
	}
}

// SI-4 (feature 013): forge_workflow.json repeats the plain settings of a step too. A password there is still found when
// it holds a bracket.
func TestProductCheckFindsAPasswordWithABracketInASetting(t *testing.T) {
	password := "Kx9(mQ2" + "-vT7w"

	level := checkStepRules(t, "typescript", "fields.set", map[string]any{"fields": map[string]any{"password": password}})

	if level.Status != simulate.ProductCheckFailed || !strings.Contains(level.Detail, "holds a secret-like value (rule credential_assignment") {
		t.Errorf("expected a finding for the password, got %+v", level)
	}
	if strings.Contains(level.Detail, password) {
		t.Errorf("the message holds the value: %q", level.Detail)
	}
}
