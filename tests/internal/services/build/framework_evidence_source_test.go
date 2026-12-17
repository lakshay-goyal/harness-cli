package build_test

import (
	"io/fs"
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/services/intake"
)

// fakeDeploymentRepository holds the deployment.json of one test, or none.
type fakeDeploymentRepository struct {
	deployment *deploymodels.Deployment
}

func (repository *fakeDeploymentRepository) SaveDeployment(deployment *deploymodels.Deployment) error {
	repository.deployment = deployment
	return nil
}

func (repository *fakeDeploymentRepository) FindDeployment() (*deploymodels.Deployment, error) {
	if repository.deployment == nil {
		return nil, fs.ErrNotExist
	}
	return repository.deployment, nil
}

func (repository *fakeDeploymentRepository) StorageLocation() string { return "deployment.json" }

// evidenceSourceFor builds the evidence source for a product of one framework: the contract is signed for that
// framework, the current spec hash is the one the product was compiled with, and deployed names the deployment.
func evidenceSourceFor(product *frameworkProduct, currentHash string, deployed *deploymodels.Deployment) intake.FrameworkEvidenceSource {
	return compiletarget.NewFrameworkEvidenceSource(compiletarget.FrameworkEvidenceDependencies{
		ProjectStore:         product.store,
		SignedFramework:      func() (string, error) { return product.framework, nil },
		SpecHash:             func() (string, error) { return currentHash, nil },
		DeploymentRepository: &fakeDeploymentRepository{deployment: deployed},
	})
}

// deployedFrom is the deployment.json of a product that was deployed with the hash it was compiled with. A
// TypeScript product is saved with "" as the framework, as deployment.json does.
func deployedFrom(product *frameworkProduct) *deploymodels.Deployment {
	framework := product.framework
	if framework == "typescript" {
		framework = ""
	}
	return &deploymodels.Deployment{Framework: framework, SpecHash: typeScriptTargetTestHash, Status: "live"}
}

// collect asks the source for the evidence of one stage and moment, and fails the test when it returns an error.
func collect(t *testing.T, source intake.FrameworkEvidenceSource, stage string, moment string) intake.FrameworkEvidenceBatch {
	t.Helper()
	batch, err := source.CollectFrameworkEvidence(stage, moment)
	if err != nil {
		t.Fatalf("collecting the evidence of %s %s failed: %v", stage, moment, err)
	}
	return batch
}

// requireEvidenceNames fails unless there is evidence and every piece names the framework.
func requireEvidenceNames(t *testing.T, batch intake.FrameworkEvidenceBatch, framework string) {
	t.Helper()
	if len(batch.Evidence) == 0 {
		t.Fatalf("no evidence, want evidence that names %s", framework)
	}
	for _, evidence := range batch.Evidence {
		if evidence.Framework != framework {
			t.Errorf("evidence %+v, want it to name %s", evidence, framework)
		}
	}
}

// requireNoProof fails unless some piece of evidence found nothing, or there is none: a stage cannot pass on it.
func requireNoProof(t *testing.T, batch intake.FrameworkEvidenceBatch, framework string) {
	t.Helper()
	if err := intake.CheckFrameworkMatch(signedIntentFor(framework), batch.Evidence); err == nil {
		t.Errorf("evidence %+v passed for %s, want a refusal", batch.Evidence, framework)
	}
	if len(batch.Warnings) != 0 {
		t.Errorf("warnings %q; this stage tolerates no missing evidence", batch.Warnings)
	}
}

// S01-008, S01-067: after the build, the evidence is the real product folder of the signed framework, found by its
// detector. All six real products give evidence that names their framework, and the validator accepts it.
func TestTheBuildEndEvidenceIsTheDetectedProductForEveryFramework(t *testing.T) {
	for _, framework := range everyFramework() {
		t.Run(framework, func(t *testing.T) {
			product := compileFrameworkProduct(t, framework)
			source := evidenceSourceFor(product, typeScriptTargetTestHash, nil)

			batch := collect(t, source, "build", intake.FrameworkCheckEnd)

			requireEvidenceNames(t, batch, framework)
			if err := intake.CheckFrameworkMatch(signedIntentFor(framework), batch.Evidence); err != nil {
				t.Errorf("the product was refused: %v", err)
			}
			if !strings.Contains(batch.Evidence[0].Source, strings.TrimPrefix(product.folder, ".")) {
				t.Errorf("source %q does not name the folder %q", batch.Evidence[0].Source, product.folder)
			}
		})
	}
}

// S01-008, T5 and the example of Part A: a python project in the folder of a CrewAI build is the evidence "python".
// The stage stops and the error names the folder.
func TestABuildFolderWithAnotherFrameworkIsEvidenceForThatFramework(t *testing.T) {
	product := compileFrameworkProduct(t, "python")
	crewaiFolder := &frameworkProduct{framework: "crewai", folder: "exports/crewai", store: product.store}
	copyProduct(t, product, "exports/crewai")
	source := evidenceSourceFor(crewaiFolder, typeScriptTargetTestHash, nil)

	batch := collect(t, source, "build", intake.FrameworkCheckEnd)

	requireEvidenceNames(t, batch, "python")
	err := intake.CheckFrameworkMatch(signedIntentFor("crewai"), batch.Evidence)
	if errorCodeOf(err) != "framework_mismatch" || !strings.Contains(err.Error(), "exports/crewai") {
		t.Errorf("err = %v, want framework_mismatch that names exports/crewai", err)
	}
}

// copyProduct copies the files of a python-family product into another folder of the same store.
func copyProduct(t *testing.T, from *frameworkProduct, toFolder string) {
	t.Helper()
	for _, directory := range []string{".", "nodes", "prompts"} {
		files, err := from.store.ListFiles(from.folder + "/" + directory)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			content, err := from.store.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			target := toFolder + "/" + strings.TrimPrefix(file, from.folder+"/")
			if err := from.store.WriteFile(target, content); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// S01-060, S01-067, D104: after a build, a product with a missing condition, with no hash, or with the hash of an
// earlier build is no proof. New builds, new deploys and every stage need full evidence; nothing is tolerated.
func TestANewBuildAndANewDeployNeedFullEvidence(t *testing.T) {
	for _, stage := range []string{"build", "deploy"} {
		for _, moment := range []string{intake.FrameworkCheckStart, intake.FrameworkCheckEnd} {
			t.Run(stage+" "+moment+" other hash", func(t *testing.T) {
				product := compileFrameworkProduct(t, "crewai")
				source := evidenceSourceFor(product, otherSpecHash, deployedFrom(product))

				requireNoProof(t, collect(t, source, stage, moment), "crewai")
			})
			t.Run(stage+" "+moment+" no hash in the product", func(t *testing.T) {
				product := compileFrameworkProduct(t, "crewai")
				product.editJSON(t, product.filePath("forge_workflow.json"), func(d map[string]any) { delete(d, "spec_hash") })
				source := evidenceSourceFor(product, typeScriptTargetTestHash, deployedFrom(product))

				requireNoProof(t, collect(t, source, stage, moment), "crewai")
			})
			t.Run(stage+" "+moment+" requirements without crewai", func(t *testing.T) {
				product := compileFrameworkProduct(t, "crewai")
				if err := product.store.WriteFile(product.filePath("requirements.txt"), []byte("# crewai\nmcp>=1.0\n")); err != nil {
					t.Fatal(err)
				}
				source := evidenceSourceFor(product, typeScriptTargetTestHash, deployedFrom(product))

				requireNoProof(t, collect(t, source, stage, moment), "crewai")
			})
		}
	}
}

// S01-068, D1 of rule 6: until slices 17 to 22 verify and simulate test the project of the TypeScript contract at the
// root, and for the five export frameworks only the converted product. Their evidence is that converted folder, so
// the stage names the product the user receives, and the result says "converted, not tested" instead of failing.
func TestVerifyAndSimulateReportTheTestedFolderAsEvidence(t *testing.T) {
	for _, framework := range everyFramework() {
		for _, stage := range []string{"verify", "simulate"} {
			for _, moment := range []string{intake.FrameworkCheckStart, intake.FrameworkCheckEnd} {
				t.Run(framework+" "+stage+" "+moment, func(t *testing.T) {
					product := compileFrameworkProduct(t, framework)
					source := evidenceSourceFor(product, typeScriptTargetTestHash, nil)

					batch := collect(t, source, stage, moment)

					requireEvidenceNames(t, batch, framework)
					if framework != "typescript" && !strings.Contains(batch.Evidence[0].Source, product.folder) {
						t.Errorf("source %q, want the converted folder %q", batch.Evidence[0].Source, product.folder)
					}
				})
			}
		}
	}
}

// T7 (S01-069, S01-009): a product folder that was changed after the tests is seen by the next run. The label of
// another framework, a missing entry file and another hash all make the evidence refuse the run.
func TestARunSeesAProductFolderThatWasChangedAfterTheTests(t *testing.T) {
	changes := map[string]func(t *testing.T, product *frameworkProduct){
		"another label": func(t *testing.T, product *frameworkProduct) {
			t.Helper()
			product.editJSON(t, "package.json", func(d map[string]any) { d["forge"].(map[string]any)["target"] = "python" })
		},
		"no entry file": func(t *testing.T, product *frameworkProduct) {
			t.Helper()
			if err := product.store.DeleteFile("src/main.ts"); err != nil {
				t.Fatal(err)
			}
		},
		"another hash": func(t *testing.T, product *frameworkProduct) {
			t.Helper()
			product.editJSON(t, "package.json", func(d map[string]any) { d["forge"].(map[string]any)["spec_hash"] = otherSpecHash })
		},
	}
	for name, change := range changes {
		for _, moment := range []string{intake.FrameworkCheckStart, intake.FrameworkCheckEnd} {
			t.Run(name+" "+moment, func(t *testing.T) {
				product := compileFrameworkProduct(t, "typescript")
				source := evidenceSourceFor(product, typeScriptTargetTestHash, deployedFrom(product))
				requireEvidenceNames(t, collect(t, source, "run", moment), "typescript")

				change(t, product)

				requireNoProof(t, collect(t, source, "run", moment), "typescript")
			})
		}
	}
}

// D104, S01-069: a product deployed before slice 5 has no label or no spec hash. A run of it goes on with a warning:
// the evidence names the deployed framework, one warning says what is missing, and the validator accepts it.
func TestARunOfAnOldDeployedProductContinuesWithAWarning(t *testing.T) {
	removals := map[string]struct {
		framework string
		remove    func(t *testing.T, product *frameworkProduct)
	}{
		"python without a hash": {"python", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("forge_workflow.json"), func(d map[string]any) { delete(d, "spec_hash") })
		}},
		"crewai without a label": {"crewai", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, p.filePath("forge_workflow.json"), func(d map[string]any) { delete(d, "framework") })
		}},
		"typescript without a hash": {"typescript", func(t *testing.T, p *frameworkProduct) {
			t.Helper()
			p.editJSON(t, "package.json", func(d map[string]any) { delete(d["forge"].(map[string]any), "spec_hash") })
		}},
		"n8n as Forge wrote it before slice 5": {"n8n", removeN8nEvidence},
	}
	for name, testCase := range removals {
		t.Run(name, func(t *testing.T) {
			product := compileFrameworkProduct(t, testCase.framework)
			testCase.remove(t, product)
			source := evidenceSourceFor(product, typeScriptTargetTestHash, deployedFrom(product))

			batch := collect(t, source, "run", intake.FrameworkCheckStart)

			requireEvidenceNames(t, batch, testCase.framework)
			if err := intake.CheckFrameworkMatch(signedIntentFor(testCase.framework), batch.Evidence); err != nil {
				t.Errorf("the old product was refused: %v", err)
			}
			if len(batch.Warnings) == 0 {
				t.Error("no warning for the missing evidence")
			}
		})
	}
}

// removeN8nEvidence turns a compiled n8n product into one that Forge wrote before slice 5: no label and no spec hash
// in the product. Wherever the slice puts them (a meta field of workflow.json or a side file), they are gone.
func removeN8nEvidence(t *testing.T, product *frameworkProduct) {
	t.Helper()
	product.editJSON(t, product.n8nWorkflowFile(t), func(d map[string]any) { delete(d, "meta") })
	for _, sideFile := range []string{"exports/n8n/forge_workflow.json", "exports/n8n/n8n/forge_workflow.json"} {
		if exists, _ := product.store.FileExists(sideFile); exists {
			if err := product.store.DeleteFile(sideFile); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// D104: a run of an old product stops when the evidence shows another framework: a deployed crewai product whose
// folder holds a python project. The missing hash of the old product does not hide that.
func TestARunOfAnOldDeployedProductStopsWhenTheFolderIsAnotherFramework(t *testing.T) {
	python := compileFrameworkProduct(t, "python")
	python.editJSON(t, python.filePath("forge_workflow.json"), func(d map[string]any) { delete(d, "spec_hash") })
	copyProduct(t, python, "exports/crewai")
	crewai := &frameworkProduct{framework: "crewai", folder: "exports/crewai", store: python.store}
	source := evidenceSourceFor(crewai, typeScriptTargetTestHash, deployedFrom(crewai))

	batch := collect(t, source, "run", intake.FrameworkCheckStart)

	err := intake.CheckFrameworkMatch(signedIntentFor("crewai"), batch.Evidence)
	if errorCodeOf(err) != "framework_mismatch" {
		t.Errorf("err = %v, want framework_mismatch", err)
	}
}

// D104: a run of an old product whose deployment record says another framework than the contract stops too.
func TestARunStopsWhenTheDeploymentRecordNamesAnotherFramework(t *testing.T) {
	product := compileFrameworkProduct(t, "crewai")
	deployed := deployedFrom(product)
	deployed.Framework = "langgraph"
	source := evidenceSourceFor(product, typeScriptTargetTestHash, deployed)

	batch := collect(t, source, "run", intake.FrameworkCheckStart)

	err := intake.CheckFrameworkMatch(signedIntentFor("crewai"), batch.Evidence)
	if errorCodeOf(err) != "framework_mismatch" || !strings.Contains(err.Error(), "deployment.json") {
		t.Errorf("err = %v, want framework_mismatch that names deployment.json", err)
	}
}

// errorCodeOf returns the code of a typed error, or "".
func errorCodeOf(err error) string {
	coder, isCoder := err.(interface{ ErrorCode() string })
	if !isCoder {
		return ""
	}
	return coder.ErrorCode()
}
