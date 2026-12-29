package build

import (
	"context"
	"errors"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
)

// The error codes a block gives when a web answer is not the JSON it needs.
const (
	invalidJSONCode  = "invalid_json"
	missingInputCode = "missing_input"
)

// undefinedNameText ends the error of JavaScript and of Python code that uses a name nothing defines.
const undefinedNameText = "is not defined"

// responseAsText is the response setting of an http.read_each step that keeps each answer as a text.
const responseAsText = "text"

// webBodyField is the field of a web answer that holds its text.
const webBodyField = "body"

// runSampleAfterStep runs the whole workflow with the finished step in place. Forge does not know what a real web address
// answers, so it makes the answer up. A step that stops only because of that answer gets a warning and gives its sample
// output from then on, and the build goes on. Any other failure is returned.
func (service *buildService) runSampleAfterStep(ctx context.Context, run *buildRun, result *buildmodels.BuildResult, framework string,
	finished map[string]bool, node designmodels.SpecNode) error {
	finished[node.ID] = true
	for {
		sampleError := service.runWholeWorkflowSample(ctx, run, framework, afterStepStagePrefix+node.ID, stubNodesNotFinished(run.spec, finished))
		var workflowFailed *builderrors.ErrBuildPreflightFailed
		if !errors.As(sampleError, &workflowFailed) || !stepStoppedOnMadeUpWebData(run.spec, workflowFailed) {
			return sampleError
		}
		stoppedStepID := workflowFailed.Step.NodeID
		if !finished[stoppedStepID] {
			return sampleError // it already gave its sample output, so the web answer is not the cause
		}
		finished[stoppedStepID] = false
		service.logger.Warn("a step cannot run with sample web data", "node_id", stoppedStepID, "error_code", workflowFailed.Step.ErrorCode)
		result.Warnings = append(result.Warnings, madeUpWebDataWarning(workflowFailed))
	}
}

// stepStoppedOnMadeUpWebData reports whether a sample run stopped on made-up web data. A step that does not load, lacks a
// package, never ends or uses a name that does not exist fails with every data.
func stepStoppedOnMadeUpWebData(spec *designmodels.WorkflowSpec, workflowFailed *builderrors.ErrBuildPreflightFailed) bool {
	step := workflowFailed.Step
	if step.DoesNotLoad || step.NeedsInstall || step.TimedOut || strings.HasSuffix(sampleFailureReason(workflowFailed), undefinedNameText) {
		return false
	}
	return StoppedOnMadeUpWebData(spec, step.NodeID, step.ErrorCode)
}

// sampleFailureReason is the first readable line about the step a sample run stopped at.
func sampleFailureReason(workflowFailed *builderrors.ErrBuildPreflightFailed) string {
	return firstReadableLine(FailureInput{Text: failedStepText(workflowFailed.Step.NodeID, workflowFailed.Detail)})
}

// StoppedOnMadeUpWebData reports whether a run with sample data stopped at a block that reads the made-up answer of a
// web address in a form only the real address can give. The proof runs use this part of the
// rule; the build has already refused the mistakes stepStoppedOnMadeUpWebData names.
func StoppedOnMadeUpWebData(spec *designmodels.WorkflowSpec, nodeID string, errorCode string) bool {
	node, found := findSpecNode(spec, nodeID)
	if !found {
		return false
	}
	switch node.Block {
	case "code.custom":
		return readsWebText(spec, node)
	case "http.read_each":
		return errorCode == invalidJSONCode || (errorCode == missingInputCode && readsWebText(spec, node))
	case "text.format":
		return errorCode == missingInputCode && readsWebText(spec, node)
	}
	return false
}

// readsWebText reports whether an input of the step is the text a web address answered: the body of an http.read step, or
// the texts an http.read_each step read.
func readsWebText(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) bool {
	for _, bindingText := range node.In {
		match := definitions.BindingPattern.FindStringSubmatch(bindingText)
		if match == nil {
			continue
		}
		source, found := findSpecNode(spec, match[1])
		if !found {
			continue
		}
		takesPage := source.Block == "http.read" && (match[2] == "" || match[2] == webBodyField)
		takesTexts := source.Block == "http.read_each" && source.Settings["response"] == responseAsText
		if takesPage || takesTexts {
			return true
		}
	}
	return false
}

// madeUpWebDataWarning tells the person which step was not tested and why.
func madeUpWebDataWarning(workflowFailed *builderrors.ErrBuildPreflightFailed) string {
	stepID := workflowFailed.Step.NodeID
	return "step " + stepID + " is not tested: Forge does not know what its web address really answers, and the step stopped on made-up data (" +
		cutFailureMessage(sampleFailureReason(workflowFailed)) + "). The other steps were tested with a sample output of it. Check this step in the first run with the real address"
}
