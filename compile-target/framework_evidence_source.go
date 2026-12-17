package compiletarget

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The places the evidence comes from, as an error and a saved check name them.
const (
	evidenceDeploymentFile  = "deployment.json"
	evidencePackageFile     = "package.json"
	evidenceCompileTarget   = "the compile target"
	evidenceBuildCheck      = "the build check of spec.yaml"
	evidenceResearchPlan    = "research/facets.json"
	evidenceReference       = "research/reference.json"
	evidenceGaps            = "research/gaps.json"
	evidenceReasonSeparator = "; "
)

// Why a place is no proof, with what to do where the user can do something.
const (
	reasonNothingDeployed    = "nothing is deployed"
	reasonOtherDeployed      = "the deployed workflow runs on %s" // shown only when that is not the signed framework
	reasonNoCompileTarget    = "Forge has no compile target for %s"
	reasonRunBuild           = "run forge build to make the product again"
	reasonResearchMissing    = "the file is missing; start the research again from scratch"
	reasonResearchUnlabelled = "the file was saved before Forge recorded the framework; start the research again from scratch"
	warningOlderProduct      = "%s was deployed before Forge recorded all proof (%s); deploy it again to get the full check"
)

// FrameworkEvidenceDependencies is what the evidence source reads. A stage whose dependency is missing has no proof.
type FrameworkEvidenceDependencies struct {
	ProjectStore            types.FileStore               // the project folder: package.json, src/, exports/<framework>/
	SignedFramework         func() (string, error)        // the framework of the signed contract
	SpecHash                func() (string, error)        // the hash of the current spec.yaml
	DeploymentRepository    types.DeploymentRepository    // deployment.json; nothing deployed gives fs.ErrNotExist
	IntentRepository        types.IntentRepository        // the contract, for research and for the build check
	SpecRepository          types.SpecRepository          // the design, for the build check
	ResearchRepository      types.ResearchRepository      // the saved research result
	FacetProgressRepository types.FacetProgressRepository // the research plan
	CompileTargetNames      func() []string               // the compile targets Forge has
	SpecBuildChecker        func() types.SpecBuildChecker // the shared build check (lint rule L0-17 uses it too)
	BuildHasPassed          func() (bool, error)          // whether the report has a product to name
}

// frameworkEvidenceSource reads the evidence of each stage from the files and the product itself. It writes nothing.
type frameworkEvidenceSource struct {
	dependencies FrameworkEvidenceDependencies
}

// NewFrameworkEvidenceSource builds the source that reads the product itself.
func NewFrameworkEvidenceSource(dependencies FrameworkEvidenceDependencies) intake.FrameworkEvidenceSource {
	return &frameworkEvidenceSource{dependencies: dependencies}
}

// CollectFrameworkEvidence returns what the stage can show at this moment. The check itself adds config.json, the
// contract and spec.yaml, so they are not repeated here.
func (source *frameworkEvidenceSource) CollectFrameworkEvidence(stage string, moment string) (intake.FrameworkEvidenceBatch, error) {
	isEnd := moment == intake.FrameworkCheckEnd
	switch stage {
	case intake.FrameworkStageResearch, intake.FrameworkStageDesign, intake.FrameworkStageBuild:
		return source.evidenceBeforeTheTests(stage, isEnd)
	case intake.FrameworkStageVerify, intake.FrameworkStageSimulate, intake.FrameworkStageAcceptance:
		// Until slices 17 to 22 the tests of an export run on its TypeScript project; the folder named here is the
		// converted product the user gets, and the results say "converted, not tested".
		return source.productEvidence(stage)
	case intake.FrameworkStageDeploy:
		return source.deployEvidence(isEnd)
	case intake.FrameworkStageRun:
		return source.runEvidence()
	case intake.FrameworkStageReport:
		return source.reportEvidence()
	}
	// Signing has only the contract, which the check reads itself.
	return intake.FrameworkEvidenceBatch{}, nil
}

// evidenceBeforeTheTests is the evidence of research, design and build. Before the build ends there is no product.
func (source *frameworkEvidenceSource) evidenceBeforeTheTests(stage string, isEnd bool) (intake.FrameworkEvidenceBatch, error) {
	switch {
	case stage == intake.FrameworkStageBuild && isEnd:
		return source.productEvidence(stage)
	case stage == intake.FrameworkStageBuild:
		return source.compileTargetEvidence()
	case stage == intake.FrameworkStageResearch && isEnd:
		return source.researchEvidence(stage)
	case stage == intake.FrameworkStageDesign && isEnd:
		return source.designEvidence()
	}
	// Research and design start with only the contract, which the check reads itself.
	return intake.FrameworkEvidenceBatch{}, nil
}

// ---------------------------------------------------------------------------------------------------
// Research and design
// ---------------------------------------------------------------------------------------------------

// savedResearch is one research file: where it is, the framework it names, and the error of loading it.
type savedResearch struct {
	file   string
	target *sharedmodels.ProductTarget
	err    error
}

// researchEvidence is the framework of the research plan and of the saved result. A missing plan is fine: research
// that was switched off for a comparison run has none. The result must always be there.
func (source *frameworkEvidenceSource) researchEvidence(stage string) (intake.FrameworkEvidenceBatch, error) {
	batch := intake.FrameworkEvidenceBatch{}
	if source.dependencies.IntentRepository == nil {
		return batchOf(intake.FrameworkEvidence{Stage: stage, Source: "research", Framework: "", Reason: "the intent repository is not wired"}), nil
	}
	intent, err := source.dependencies.IntentRepository.FindIntent()
	if err != nil {
		return batch, err
	}
	for _, saved := range []savedResearch{source.loadPlan(), source.loadReference(), source.loadGaps()} {
		isMissing := errors.Is(saved.err, fs.ErrNotExist)
		if isMissing && saved.file == evidenceResearchPlan {
			continue
		}
		if saved.err != nil && !isMissing {
			return batch, saved.err
		}
		evidence := intake.FrameworkEvidence{Stage: stage, Source: saved.file, Reason: reasonResearchMissing}
		if !isMissing {
			evidence, err = evidenceOfResearch(stage, saved, intent)
		}
		if err != nil {
			return batch, err
		}
		batch.Evidence = append(batch.Evidence, evidence)
	}
	return batch, nil
}

// evidenceOfResearch is the framework one research file names. A file from before the target existed names none; it
// counts only for a contract that has no target either.
func evidenceOfResearch(stage string, saved savedResearch, intent *intakemodels.IntentContract) (intake.FrameworkEvidence, error) {
	evidence := intake.FrameworkEvidence{Stage: stage, Source: saved.file}
	if saved.target != nil {
		evidence.Framework = saved.target.Framework
		return evidence, nil
	}
	if intent.Target != nil {
		evidence.Reason = reasonResearchUnlabelled
		return evidence, nil
	}
	signedFramework, err := intake.FrameworkOf(intent)
	evidence.Framework = signedFramework
	return evidence, err
}

// loadPlan loads the research plan.
func (source *frameworkEvidenceSource) loadPlan() savedResearch {
	plan, err := source.dependencies.FacetProgressRepository.FindFacetProgress()
	if err != nil {
		return savedResearch{file: evidenceResearchPlan, err: err}
	}
	return savedResearch{file: evidenceResearchPlan, target: plan.Target}
}

// loadReference loads the reference workflow that the research wrote.
func (source *frameworkEvidenceSource) loadReference() savedResearch {
	reference, err := source.dependencies.ResearchRepository.FindReference()
	if err != nil {
		return savedResearch{file: evidenceReference, err: err}
	}
	return savedResearch{file: evidenceReference, target: reference.Target}
}

// loadGaps loads the gap list that the research wrote.
func (source *frameworkEvidenceSource) loadGaps() savedResearch {
	gaps, err := source.dependencies.ResearchRepository.FindGaps()
	if err != nil {
		return savedResearch{file: evidenceGaps, err: err}
	}
	return savedResearch{file: evidenceGaps, target: gaps.Target}
}

// designEvidence asks the build whether it can make every step of the design with the signed framework. Lint rule
// L0-17 asks the same question while the design is drawn; here it is asked again about the spec that was saved.
func (source *frameworkEvidenceSource) designEvidence() (intake.FrameworkEvidenceBatch, error) {
	if source.dependencies.SpecBuildChecker == nil {
		return batchOf(intake.FrameworkEvidence{Stage: intake.FrameworkStageDesign, Source: evidenceBuildCheck, Framework: "",
			Reason: "the build check is not wired"}), nil
	}
	framework, err := source.dependencies.SignedFramework()
	if err != nil {
		return intake.FrameworkEvidenceBatch{}, err
	}
	intent, err := source.dependencies.IntentRepository.FindIntent()
	if err != nil {
		return intake.FrameworkEvidenceBatch{}, err
	}
	spec, err := source.dependencies.SpecRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return intake.FrameworkEvidenceBatch{}, err
	}
	problems, err := source.dependencies.SpecBuildChecker().CheckSpecForFramework(framework, spec, intent)
	if err != nil {
		return intake.FrameworkEvidenceBatch{}, err
	}
	evidence := intake.FrameworkEvidence{Stage: intake.FrameworkStageDesign, Source: evidenceBuildCheck, Framework: framework}
	if refusals := refusalTexts(problems); len(refusals) > 0 {
		evidence.Framework, evidence.Reason = "", strings.Join(refusals, evidenceReasonSeparator)
	}
	return batchOf(evidence), nil
}

// refusalTexts lists the problems that stop a build. A warning does not.
func refusalTexts(problems []designmodels.SpecValidationProblem) []string {
	texts := []string{}
	for _, problem := range problems {
		if !problem.Warning {
			texts = append(texts, problem.Path+": "+problem.Message)
		}
	}
	return texts
}

// ---------------------------------------------------------------------------------------------------
// Build start
// ---------------------------------------------------------------------------------------------------

// compileTargetEvidence looks the compile target of the signed framework up by its exact name. A missing one is no
// proof; the TypeScript target never takes its place.
func (source *frameworkEvidenceSource) compileTargetEvidence() (intake.FrameworkEvidenceBatch, error) {
	framework, err := source.dependencies.SignedFramework()
	if err != nil {
		return intake.FrameworkEvidenceBatch{}, err
	}
	evidence := intake.FrameworkEvidence{Stage: intake.FrameworkStageBuild, Source: evidenceCompileTarget}
	if source.dependencies.CompileTargetNames != nil && shared.IsOneOf(framework, source.dependencies.CompileTargetNames()) {
		evidence.Framework = framework
		return batchOf(evidence), nil
	}
	evidence.Reason = fmt.Sprintf(reasonNoCompileTarget, framework)
	return batchOf(evidence), nil
}

// ---------------------------------------------------------------------------------------------------
// Build end, verify, simulate and acceptance: the product folder
// ---------------------------------------------------------------------------------------------------

// productEvidence detects the product of the signed framework and compares it with the current spec. Nothing may be
// missing here; the reason then also says how to make the product.
func (source *frameworkEvidenceSource) productEvidence(stage string) (intake.FrameworkEvidenceBatch, error) {
	framework, err := source.dependencies.SignedFramework()
	if err != nil {
		return intake.FrameworkEvidenceBatch{}, err
	}
	specHash, err := source.dependencies.SpecHash()
	if err != nil {
		return intake.FrameworkEvidenceBatch{}, err
	}
	detection := DetectFramework(source.dependencies.ProjectStore, productFolderOf(framework), specHash)
	evidence := evidenceOfProduct(stage, framework, detection)
	if evidence.Framework == "" {
		evidence.Reason += evidenceReasonSeparator + reasonRunBuild
	}
	return batchOf(evidence), nil
}

// evidenceOfProduct turns what the detector found into evidence. A label that names another framework is named in the
// evidence, so the user reads what is there instead of only "no proof".
func evidenceOfProduct(stage string, framework string, detection FrameworkDetection) intake.FrameworkEvidence {
	evidence := intake.FrameworkEvidence{Stage: stage, Source: productSourceOf(framework), Framework: detection.Framework}
	if detection.Framework != "" {
		return evidence
	}
	evidence.Reason = strings.Join(detection.Reasons, evidenceReasonSeparator)
	if detection.LabelledFramework != framework {
		evidence.Framework = detection.LabelledFramework
	}
	return evidence
}

// productFolderOf is the folder that holds the product of a framework, relative to the project.
func productFolderOf(framework string) string {
	if FrameworkNeedsExport(framework) {
		return ExportDirectoryOf(framework)
	}
	return projectRootFolder
}

// productSourceOf names the product for an error: its folder, or package.json for the TypeScript project itself.
func productSourceOf(framework string) string {
	if FrameworkNeedsExport(framework) {
		return ExportDirectoryOf(framework)
	}
	return evidencePackageFile
}

// ---------------------------------------------------------------------------------------------------
// Deploy and the live runs
// ---------------------------------------------------------------------------------------------------

// deployEvidence is the product that is deployed and, at the end, the deployment record. At the start the record is
// still the one of an earlier deploy.
func (source *frameworkEvidenceSource) deployEvidence(isEnd bool) (intake.FrameworkEvidenceBatch, error) {
	batch, err := source.productEvidence(intake.FrameworkStageDeploy)
	if err != nil || !isEnd {
		return batch, err
	}
	_, recordEvidence, err := source.deploymentEvidence(intake.FrameworkStageDeploy)
	batch.Evidence = append(batch.Evidence, recordEvidence)
	return batch, err
}

// runEvidence is the deployment record and the product it starts. The product is compared with the spec it was
// deployed from, because an edit of the spec does not change the live product. An older product may lack its label or
// hash: the run goes on with a warning (D104).
func (source *frameworkEvidenceSource) runEvidence() (intake.FrameworkEvidenceBatch, error) {
	stage := intake.FrameworkStageRun
	deployment, recordEvidence, err := source.deploymentEvidence(stage)
	if err != nil || deployment == nil {
		return batchOf(recordEvidence), err
	}
	framework := recordEvidence.Framework
	detection := DetectFramework(source.dependencies.ProjectStore, productFolderOf(framework), deployment.SpecHash)
	evidence := evidenceOfProduct(stage, framework, detection)
	batch := batchOf(recordEvidence)
	if evidence.Framework == "" && detection.EvidenceMissing {
		evidence.Framework = framework
		batch.Warnings = append(batch.Warnings, fmt.Sprintf(warningOlderProduct, evidence.Source, evidence.Reason))
	}
	batch.Evidence = append(batch.Evidence, evidence)
	return batch, nil
}

// deploymentEvidence loads deployment.json and says which framework it names; nil when nothing was ever deployed.
func (source *frameworkEvidenceSource) deploymentEvidence(stage string) (*deploymodels.Deployment, intake.FrameworkEvidence, error) {
	evidence := intake.FrameworkEvidence{Stage: stage, Source: evidenceDeploymentFile}
	deployment, err := source.dependencies.DeploymentRepository.FindDeployment()
	if errors.Is(err, fs.ErrNotExist) {
		evidence.Reason = reasonNothingDeployed
		return nil, evidence, nil
	}
	if err != nil {
		return nil, evidence, err
	}
	evidence.Framework = deployment.Framework
	if evidence.Framework == "" {
		evidence.Framework = intakemodels.FrameworkTypeScript // deployment.json leaves the default out (D1671)
	}
	evidence.Reason = fmt.Sprintf(reasonOtherDeployed, evidence.Framework)
	return deployment, evidence, nil
}

// batchOf is a batch without warnings.
func batchOf(evidence ...intake.FrameworkEvidence) intake.FrameworkEvidenceBatch {
	return intake.FrameworkEvidenceBatch{Evidence: evidence}
}

// ---------------------------------------------------------------------------------------------------
// The report
// ---------------------------------------------------------------------------------------------------

// reportEvidence is everything the report speaks about and that exists: the research, the product once the build has
// passed, and the deployment when it runs the current design. An older live version is another product.
func (source *frameworkEvidenceSource) reportEvidence() (intake.FrameworkEvidenceBatch, error) {
	stage := intake.FrameworkStageReport
	batch, err := source.researchEvidence(stage)
	if err != nil {
		return batch, err
	}
	batch.Evidence = withoutMissingFiles(batch.Evidence)
	batch, err = source.withDesignAndBuildEvidence(batch)
	if err != nil {
		return batch, err
	}
	hasProduct, err := source.hasBuiltProduct()
	if err != nil || !hasProduct {
		return batch, err
	}
	productBatch, err := source.productEvidence(stage)
	if err != nil {
		return batch, err
	}
	batch.Evidence = append(batch.Evidence, productBatch.Evidence...)
	specHash, err := source.dependencies.SpecHash()
	if err != nil {
		return batch, err
	}
	deployment, recordEvidence, err := source.deploymentEvidence(stage)
	if err == nil && deployment != nil && deployment.SpecHash == specHash {
		batch.Evidence = append(batch.Evidence, recordEvidence)
	}
	return batch, err
}

// withDesignAndBuildEvidence adds the saved design's build check and the compile target name to a report's evidence.
func (source *frameworkEvidenceSource) withDesignAndBuildEvidence(batch intake.FrameworkEvidenceBatch) (intake.FrameworkEvidenceBatch, error) {
	designBatch, err := source.designEvidence()
	if err != nil {
		return batch, err
	}
	batch.Evidence = append(batch.Evidence, designBatch.Evidence...)
	buildBatch, err := source.compileTargetEvidence()
	if err != nil {
		return batch, err
	}
	batch.Evidence = append(batch.Evidence, buildBatch.Evidence...)
	return batch, nil
}

// hasBuiltProduct reports whether the build has passed. Without a way to know, a product is expected.
func (source *frameworkEvidenceSource) hasBuiltProduct() (bool, error) {
	if source.dependencies.BuildHasPassed == nil {
		return true, nil
	}
	return source.dependencies.BuildHasPassed()
}

// withoutMissingFiles leaves out the research files that do not exist: a report may come before the research, and an
// adopted project has none.
func withoutMissingFiles(evidence []intake.FrameworkEvidence) []intake.FrameworkEvidence {
	existing := []intake.FrameworkEvidence{}
	for _, piece := range evidence {
		if piece.Reason != reasonResearchMissing {
			existing = append(existing, piece)
		}
	}
	return existing
}
