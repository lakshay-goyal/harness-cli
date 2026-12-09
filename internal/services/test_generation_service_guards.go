package services

import (
	"fmt"
	"io/fs"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
	"harness_cli/internal/storage"
)

// guardNodeTestInput refuses a missing spec or store, and a node id that would not be a safe file name (R01).
// Every node id becomes part of a path (tests/nodes/<id>.test.ts, tests/fixtures/<id>/…), so it must match
// S05's id rule before anything is rendered.
func guardNodeTestInput(spec *models.WorkflowSpec, out storage.FileStore) error {
	if spec == nil {
		return apperrors.NewErrInvalidInput("spec", "the workflow spec is missing")
	}
	if out == nil {
		return apperrors.NewErrInvalidInput("out", "the compiled project store is missing")
	}
	for _, node := range spec.Nodes {
		if !typeScriptNodeIDPattern.MatchString(node.ID) {
			return apperrors.NewErrInvalidInput("spec", fmt.Sprintf("node id %q must start with a-z and use only a-z, 0-9 and _", node.ID))
		}
	}
	return nil
}

// guardTemplateFilesGiven refuses a nil template file system, so the constructor never panics (R24).
func guardTemplateFilesGiven(templateFiles fs.FS) error {
	if templateFiles == nil {
		return apperrors.NewErrInvalidInput("templateFiles", "the node test templates are missing")
	}
	return nil
}

// specHasTriggerNode reports whether one of the spec's nodes is a trigger node.
func specHasTriggerNode(spec *models.WorkflowSpec) bool {
	for _, node := range spec.Nodes {
		if node.Kind == models.NodeKindTrigger {
			return true
		}
	}
	return false
}

// needsWorkflowTriggerPlan reports whether the workflow trigger gets tests/nodes/_trigger.test.ts: only a schedule
// or poll trigger, and only when no trigger node already tests it (R02).
func needsWorkflowTriggerPlan(spec *models.WorkflowSpec) bool {
	if specHasTriggerNode(spec) {
		return false
	}
	return isTimedTrigger(spec.Trigger.Type)
}

// isTimedTrigger reports whether a trigger type fires on a schedule (schedule or poll).
func isTimedTrigger(triggerType string) bool {
	return triggerType == models.SpecTriggerSchedule || triggerType == models.SpecTriggerPoll
}
