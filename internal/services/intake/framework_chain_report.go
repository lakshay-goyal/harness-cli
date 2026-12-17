package intake

import (
	"encoding/json"
	"fmt"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The results of a saved framework check.
const (
	frameworkResultOK        = "ok"
	frameworkResultWarning   = "warning"
	frameworkResultMismatch  = "mismatch"
	frameworkResultNotProven = "not_proven"
)

// The words and the width of the chain, as the specification prints it.
const (
	frameworkChainTitleFormat = "Framework check: you asked for %s\n"
	frameworkChainMissing     = "missing"
	frameworkChainStopped     = "STOPPED"
	frameworkChainNotDone     = "Nothing was marked as done.\n"
	frameworkChainLabelWidth  = 17 // the label, one space and the dots
)

// FrameworkChainReport is the chain of checks: one line per stage, built from saved framework_check events.
type FrameworkChainReport struct {
	Text   string
	IsDone bool
}

// FrameworkChainSource builds the chain from the events this project saved.
type FrameworkChainSource interface {
	FrameworkChain() (FrameworkChainReport, error)
}

// FrameworkChain prints the chain of this project: the signed framework and the saved checks of every stage. The
// stages after the acceptance are optional, so they show only once they ran.
func (service *frameworkChangeService) FrameworkChain() (FrameworkChainReport, error) {
	// 1. The contract says which framework was asked for.
	intent, err := service.findSignedIntent()
	if err != nil {
		return FrameworkChainReport{}, err
	}
	framework, err := FrameworkOf(intent)
	if err != nil {
		return FrameworkChainReport{}, err
	}
	// 2. The saved events say how every stage ended.
	checks, err := service.loadSavedChecks()
	if err != nil {
		return FrameworkChainReport{}, err
	}
	// 3. A contract that a person signed again for another framework has no check of its own signing. Every stage
	//    compares the signature, so the contract is proven here as well.
	if !hasSavedCheck(checks, FrameworkStageSign, framework) && service.guardSignatureStillMatches(intent) == nil {
		checks = append(checks, types.FrameworkCheckData{Stage: FrameworkStageSign, Moment: FrameworkCheckEnd, Expected: framework,
			Found: framework, Source: frameworkSourceIntent, Result: frameworkResultOK})
	}
	return BuildFrameworkChain(framework, chainStagesOf(checks, framework), checks), nil
}

// loadSavedChecks returns every framework_check event of the project in the order it was saved.
func (service *frameworkChangeService) loadSavedChecks() ([]types.FrameworkCheckData, error) {
	checks := []types.FrameworkCheckData{}
	if service.intake.dependencies.EventRepository == nil {
		return checks, nil
	}
	events, err := service.intake.dependencies.EventRepository.ListReadableEvents()
	if err != nil {
		return nil, sharederrors.NewErrLoadingEvents(err)
	}
	for _, event := range events {
		var check types.FrameworkCheckData
		if event.Type != eventadapters.EventTypeFrameworkCheck || json.Unmarshal(event.Data, &check) != nil {
			continue // a check that cannot be read proves nothing, so its stage shows as missing
		}
		checks = append(checks, check)
	}
	return checks, nil
}

// chainStagesOf returns the stages the chain shows: all up to the acceptance, and a later one only when it ran.
func chainStagesOf(checks []types.FrameworkCheckData, framework string) []string {
	laterStages := []string{FrameworkStageDeploy, FrameworkStageRun, FrameworkStageReport}
	stages := []string{}
	for _, stage := range FrameworkStages() {
		if !shared.IsOneOf(stage, laterStages) || hasSavedCheck(checks, stage, framework) {
			stages = append(stages, stage)
		}
	}
	return stages
}

// hasSavedCheck reports whether a check of the stage was saved for the framework.
func hasSavedCheck(checks []types.FrameworkCheckData, stage string, framework string) bool {
	for _, check := range checks {
		if check.Stage == stage && check.Expected == framework {
			return true
		}
	}
	return false
}

// BuildFrameworkChain prints one line per stage. A stage whose newest check failed shows as stopped, and a stage that
// never had a good check at its end shows as missing. Only a chain without such a stage is done.
func BuildFrameworkChain(framework string, stages []string, checks []types.FrameworkCheckData) FrameworkChainReport {
	var text strings.Builder
	fmt.Fprintf(&text, frameworkChainTitleFormat, framework)
	isDone := len(stages) > 0
	for _, stage := range stages {
		words, isOK := frameworkChainWords(framework, stage, checks)
		text.WriteString(frameworkChainLabel(stage) + words + "\n")
		isDone = isDone && isOK
	}
	if !isDone {
		text.WriteString(frameworkChainNotDone)
	}
	return FrameworkChainReport{Text: text.String(), IsDone: isDone}
}

// frameworkChainWords is what the chain says about one stage, and whether the stage ended well. A check that was made
// for another framework, before the contract was signed again, does not count.
func frameworkChainWords(framework string, stage string, checks []types.FrameworkCheckData) (string, bool) {
	words, isOK := frameworkChainMissing, false
	for _, check := range checks {
		if check.Stage != stage || check.Expected != framework {
			continue
		}
		switch {
		case check.Result == frameworkResultMismatch:
			words, isOK = check.Found+"   "+frameworkChainStopped, false
		case check.Result == frameworkResultNotProven:
			words, isOK = "not proven   "+frameworkChainStopped, false
		case check.Moment == FrameworkCheckEnd:
			words, isOK = frameworkChainOKWords(framework, stage, check.Result), true
		}
	}
	return words, isOK
}

// frameworkChainOKWords is the text of a stage that ended well.
func frameworkChainOKWords(framework string, stage string, result string) string {
	words := framework + "   " + frameworkResultOK
	if stage == FrameworkStageSign {
		return words + " (signed)"
	}
	if result == frameworkResultWarning {
		return words + " (with a warning)"
	}
	return words
}

// frameworkChainLabel is the start of a stage's line: what was checked, padded with dots.
func frameworkChainLabel(stage string) string {
	name := stage
	if stage == FrameworkStageSign {
		name = "intent.yaml"
	}
	if stage == FrameworkStageBuild {
		name = "build folder"
	}
	return "  " + name + " " + strings.Repeat(".", max(1, frameworkChainLabelWidth-len(name)-1)) + " "
}
