package build_test

import (
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/services/intake"
)

// otherSpecHash is a valid hash that no fixture product carries.
const otherSpecHash = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"

// detect runs DetectFramework on a product with the hash the product was compiled with.
func (product *frameworkProduct) detect() compiletarget.FrameworkDetection {
	return compiletarget.DetectFramework(product.store, product.folder, typeScriptTargetTestHash)
}

// requireReasonNaming fails unless one of the reasons contains the words (case does not matter).
func requireReasonNaming(t *testing.T, detection compiletarget.FrameworkDetection, words ...string) {
	t.Helper()
	for _, reason := range detection.Reasons {
		lowered := strings.ToLower(reason)
		allFound := true
		for _, word := range words {
			allFound = allFound && strings.Contains(lowered, strings.ToLower(word))
		}
		if allFound {
			return
		}
	}
	t.Errorf("reasons = %q, want one naming %q", detection.Reasons, words)
}

// T1 (S01-122, S01-053): each really compiled product of the six frameworks is held against each of the six signed
// contracts. Exactly 6 of the 36 pairs pass, and they are the pairs of one framework.
func TestOnlyTheSixMatchingPairsOfCompiledProductsAndContractsPass(t *testing.T) {
	passingPairs := 0
	for _, productFramework := range everyFramework() {
		product := compileFrameworkProduct(t, productFramework)
		detection := product.detect()
		if detection.Framework != productFramework {
			t.Errorf("the compiled %s product was detected as %q (%q)", productFramework, detection.Framework, detection.Reasons)
		}
		evidence := []intake.FrameworkEvidence{{Stage: "build", Source: product.folder, Framework: detection.Framework}}
		for _, contractFramework := range everyFramework() {
			err := intake.CheckFrameworkMatch(signedIntentFor(contractFramework), evidence)
			if err == nil {
				passingPairs++
			}
			if (err == nil) != (productFramework == contractFramework) {
				t.Errorf("%s product against a %s contract: err = %v", productFramework, contractFramework, err)
			}
		}
	}
	if passingPairs != 6 {
		t.Errorf("%d of 36 pairs pass, want exactly 6", passingPairs)
	}
}

// T3 (S01-054 to S01-059): one condition of one detector is changed or removed at a time in a really compiled
// product. The detector fails and names that condition.
func TestEachDetectorFailsAndNamesTheConditionThatIsChanged(t *testing.T) {
	type mutation struct {
		name      string
		framework string
		change    func(t *testing.T, product *frameworkProduct)
		words     []string // what one reason must name
	}
	mutations := []mutation{
		{"typescript: another forge.target", "typescript", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, "package.json", func(d map[string]any) { d["forge"].(map[string]any)["target"] = "python" })
		}, []string{"forge.target"}},
		{"typescript: no src/main.ts", "typescript", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			if err := p.store.DeleteFile("src/main.ts"); err != nil {
				t.Fatal(err)
			}
		}, []string{"src/main.ts"}},
		{"typescript: the Agent SDK dependency", "typescript", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, "package.json", func(d map[string]any) {
				d["dependencies"].(map[string]any)["@anthropic-ai/claude-agent-sdk"] = "0.3.332"
			})
		}, []string{"agent"}},
		{"python: another label in forge_workflow.json", "python", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("forge_workflow.json"), func(d map[string]any) { d["framework"] = "crewai" })
		}, []string{"forge_workflow.json"}},
		{"python: another FRAMEWORK in orchestrator.py", "python", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.replaceInFile(t, p.filePath("orchestrator.py"), `FRAMEWORK = "python"`, `FRAMEWORK = "crewai"`)
		}, []string{"orchestrator.py"}},
		{"python: requirements name crewai", "python", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.replaceInFile(t, p.filePath("requirements.txt"), "mcp==", "crewai>=0.80\nmcp==")
		}, []string{"requirements"}},
		{"crewai: requirements without crewai, comment stays", "crewai", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			if err := p.store.WriteFile(p.filePath("requirements.txt"), []byte("# crewai\nmcp>=1.0\n")); err != nil {
				t.Fatal(err)
			}
		}, []string{"requirements", "crewai"}},
		{"crewai: another label in forge_workflow.json", "crewai", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("forge_workflow.json"), func(d map[string]any) { d["framework"] = "python" })
		}, []string{"forge_workflow.json"}},
		{"crewai: another FRAMEWORK in orchestrator.py", "crewai", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.replaceInFile(t, p.filePath("orchestrator.py"), `FRAMEWORK = "crewai"`, `FRAMEWORK = "python"`)
		}, []string{"orchestrator.py"}},
		{"crewai: no AI step", "crewai", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("forge_workflow.json"), func(d map[string]any) {
				kept := []any{}
				for _, node := range d["nodes"].([]any) {
					kind := node.(map[string]any)["kind"]
					if kind != "llm" && kind != "agent" {
						kept = append(kept, node)
					}
				}
				d["nodes"] = kept
			})
		}, []string{"ai step"}},
		{"langgraph: requirements without langgraph", "langgraph", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			if err := p.store.WriteFile(p.filePath("requirements.txt"), []byte("# langgraph\nmcp>=1.0\n")); err != nil {
				t.Fatal(err)
			}
		}, []string{"requirements", "langgraph"}},
		{"langgraph: another label in forge_workflow.json", "langgraph", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("forge_workflow.json"), func(d map[string]any) { d["framework"] = "crewai" })
		}, []string{"forge_workflow.json"}},
		{"langgraph: the design's edges are gone", "langgraph", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("forge_workflow.json"), func(d map[string]any) { delete(d, "edges") })
		}, []string{"edges"}},
		{"n8n: no nodes", "n8n", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.n8nWorkflowFile(t), func(d map[string]any) { delete(d, "nodes") })
		}, []string{"nodes"}},
		{"n8n: no connections", "n8n", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.n8nWorkflowFile(t), func(d map[string]any) { delete(d, "connections") })
		}, []string{"connections"}},
		{"n8n: a node type that is not in the catalogue", "n8n", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.n8nWorkflowFile(t), func(d map[string]any) {
				d["nodes"].([]any)[0].(map[string]any)["type"] = "n8n-nodes-base.doesNotExist"
			})
		}, []string{"catalog", "n8n-nodes-base.doesNotExist"}},
		{"langgraph: empty edges list", "langgraph", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("forge_workflow.json"), func(d map[string]any) { d["edges"] = []any{} })
		}, []string{"edges"}},
		{"n8n: empty connections object", "n8n", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.n8nWorkflowFile(t), func(d map[string]any) { d["connections"] = map[string]any{} })
		}, []string{"connections"}},
		{"agent-sdk: comment-only step file", "agent-sdk", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			if err := p.store.WriteFile(p.filePath("src/agent.ts"), []byte("// only a comment\n")); err != nil {
				t.Fatal(err)
			}
		}, []string{"step", "agent.ts"}},
		{"python: missing requirements", "python", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			if err := p.store.DeleteFile(p.filePath("requirements.txt")); err != nil {
				t.Fatal(err)
			}
		}, []string{"requirements", "missing"}},
		{"python: requirements name langgraph", "python", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			if err := p.store.WriteFile(p.filePath("requirements.txt"), []byte("langgraph>=0.2\nmcp>=1.0\n")); err != nil {
				t.Fatal(err)
			}
		}, []string{"requirements", "langgraph"}},
		{"n8n: a src folder", "n8n", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			if err := p.store.WriteFile("exports/n8n/src/main.ts", []byte("console.log(1)\n")); err != nil {
				t.Fatal(err)
			}
		}, []string{"src"}},
		{"agent-sdk: code without an agent definition", "agent-sdk", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			if err := p.store.WriteFile(p.filePath("src/agent.ts"), []byte("export const helper = 1;\n")); err != nil {
				t.Fatal(err)
			}
		}, []string{"step", "agent.ts", "definition"}},
		{"agent-sdk: main no longer runs the agent", "agent-sdk", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.replaceInFile(t, p.filePath("src/main.ts"), "const summary = await runAgentOnce(options);", "const summary = options;")
		}, []string{"step", "main.ts"}},
		{"agent-sdk: loader no longer loads the SDK", "agent-sdk", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			if err := p.store.WriteFile(p.filePath("src/forge/sdk_loader.ts"), []byte("export const helper = 1;\n")); err != nil {
				t.Fatal(err)
			}
		}, []string{"step", "sdk_loader.ts"}},
		{"agent-sdk: another forge.target", "agent-sdk", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("package.json"), func(d map[string]any) { d["forge"].(map[string]any)["target"] = "typescript" })
		}, []string{"forge.target"}},
		{"agent-sdk: no SDK dependency", "agent-sdk", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("package.json"), func(d map[string]any) {
				delete(d["dependencies"].(map[string]any), "@anthropic-ai/claude-agent-sdk")
			})
		}, []string{"dependenc"}},
		{"agent-sdk: no step uses the SDK", "agent-sdk", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			if err := p.store.DeleteFile(p.filePath("src/agent.ts")); err != nil {
				t.Fatal(err)
			}
		}, []string{"step"}},
	}
	for _, testCase := range mutations {
		t.Run(testCase.name, func(t *testing.T) {
			product := compileFrameworkProduct(t, testCase.framework)
			if detection := product.detect(); detection.Framework != testCase.framework {
				t.Fatalf("the unchanged %s product was detected as %q (%q)", testCase.framework, detection.Framework, detection.Reasons)
			}

			testCase.change(t, product)
			detection := product.detect()

			if detection.Framework != "" {
				t.Errorf("the changed product was still detected as %q", detection.Framework)
			}
			requireReasonNaming(t, detection, testCase.words...)
		})
	}
}

// T4 (S01-060, S01-125): an old export carries another spec hash than the current one, so every detector fails and
// names the hash. This is the folder of an earlier build.
func TestAProductWithAnotherSpecHashFailsForEveryFramework(t *testing.T) {
	for _, framework := range everyFramework() {
		t.Run(framework, func(t *testing.T) {
			product := compileFrameworkProduct(t, framework)

			detection := compiletarget.DetectFramework(product.store, product.folder, otherSpecHash)

			if detection.Framework != "" {
				t.Errorf("an old %s export was detected as %q", framework, detection.Framework)
			}
			requireReasonNaming(t, detection, "hash")
		})
	}
}

// D104 (S01-060): a product that carries no spec hash, or no label, fails the detector, and says that the evidence is
// missing, not that it is another framework. The run of an old deployed product can tell the two apart.
func TestAMissingLabelOrHashIsReportedAsMissingEvidence(t *testing.T) {
	removals := map[string]func(t *testing.T, product *frameworkProduct){
		"typescript hash": func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, "package.json", func(d map[string]any) { delete(d["forge"].(map[string]any), "spec_hash") })
		},
		"agent-sdk hash": func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("package.json"), func(d map[string]any) { delete(d["forge"].(map[string]any), "spec_hash") })
		},
		"crewai hash": func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("forge_workflow.json"), func(d map[string]any) { delete(d, "spec_hash") })
		},
		"python label": func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("forge_workflow.json"), func(d map[string]any) { delete(d, "framework") })
		},
	}
	productOf := map[string]string{"typescript hash": "typescript", "agent-sdk hash": "agent-sdk", "crewai hash": "crewai", "python label": "python"}
	for name, remove := range removals {
		t.Run(name, func(t *testing.T) {
			product := compileFrameworkProduct(t, productOf[name])

			remove(t, product)
			detection := product.detect()

			if detection.Framework != "" || !detection.EvidenceMissing {
				t.Errorf("framework = %q, evidence missing = %v; want no framework and missing evidence (%q)",
					detection.Framework, detection.EvidenceMissing, detection.Reasons)
			}
		})
	}
}

// D104: a product whose label names another framework is not "missing evidence": it is another product.
func TestAnotherLabelIsNotMissingEvidence(t *testing.T) {
	product := compileFrameworkProduct(t, "crewai")
	product.editJSON(t, product.filePath("forge_workflow.json"), func(d map[string]any) { d["framework"] = "python" })

	detection := product.detect()

	if detection.EvidenceMissing || detection.Framework == "crewai" {
		t.Errorf("framework = %q, evidence missing = %v; want a product that is not crewai and not an old one", detection.Framework, detection.EvidenceMissing)
	}
}
