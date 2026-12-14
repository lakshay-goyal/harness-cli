package build

import (
	"fmt"
	"io/fs"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
)

// guardNodeTestInput refuses a missing spec or store, and a node id that would not be a safe file name (R01).
// Every node id becomes part of a path (tests/nodes/<id>.test.ts, tests/fixtures/<id>/…), so it must match
// S05's id rule before anything is rendered.
func guardNodeTestInput(spec *designmodels.WorkflowSpec, out storage.FileStore) error {
	if spec == nil {
		return sharederrors.NewErrInvalidInput("spec", "the workflow spec is missing")
	}
	if out == nil {
		return sharederrors.NewErrInvalidInput("out", "the compiled project store is missing")
	}
	for _, node := range spec.Nodes {
		if !definitions.NodeIDPattern.MatchString(node.ID) {
			return sharederrors.NewErrInvalidInput("spec", fmt.Sprintf("node id %q must start with a-z and use only a-z, 0-9 and _", node.ID))
		}
	}
	return nil
}

// guardTemplateFilesGiven refuses a nil template file system, so the constructor never panics (R24).
func guardTemplateFilesGiven(templateFiles fs.FS) error {
	if templateFiles == nil {
		return sharederrors.NewErrInvalidInput("templateFiles", "the node test templates are missing")
	}
	return nil
}

// guardNodeTestTemplatesPresent refuses a template tree without a template for every kind of NodeKindsWithTestFiles,
// for the workflow trigger, or without any support module. A wrongly wired file system or a removed template would
// otherwise render no test for those nodes and let "all L1 tests generated" pass with nothing tested.
func guardNodeTestTemplatesPresent(templatePaths []string) error {
	requiredFolders := []string{}
	for _, kind := range NodeKindsWithTestFiles() {
		requiredFolders = append(requiredFolders, nodeTestKindsFolder+"/"+kind)
	}
	requiredFolders = append(requiredFolders, nodeTestWorkflowTriggerFolder, nodeTestSupportFolder)
	for _, requiredFolder := range requiredFolders {
		folderPath := assets.NodeTestTemplateDirectory + "/" + requiredFolder
		if !templateFolderHasFiles(templatePaths, folderPath) {
			return builderrors.NewErrRenderingTemplate(folderPath, fs.ErrNotExist)
		}
	}
	return nil
}

// templateFolderHasFiles reports whether at least one template path lies inside the folder.
func templateFolderHasFiles(templatePaths []string, folderPath string) bool {
	for _, templatePath := range templatePaths {
		if strings.HasPrefix(templatePath, folderPath+"/") {
			return true
		}
	}
	return false
}

// specHasTriggerNode reports whether one of the spec's nodes is a trigger node.
func specHasTriggerNode(spec *designmodels.WorkflowSpec) bool {
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindTrigger {
			return true
		}
	}
	return false
}

// needsWorkflowTriggerPlan reports whether the workflow trigger gets tests/nodes/_trigger.test.ts: only a schedule
// or poll trigger, and only when no trigger node already tests it (R02).
func needsWorkflowTriggerPlan(spec *designmodels.WorkflowSpec) bool {
	if specHasTriggerNode(spec) {
		return false
	}
	return isTimedTrigger(spec.Trigger.Type)
}

// isTimedTrigger reports whether a trigger type fires on a schedule (schedule or poll).
func isTimedTrigger(triggerType string) bool {
	return triggerType == designmodels.SpecTriggerSchedule || triggerType == designmodels.SpecTriggerPoll
}
