package shared

import (
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// These functions turn check results into one verdict. They fail closed: a status Forge does not
// know is "unknown", an infra error is never a pass or a fail, and a required layer without
// evidence blocks the verdict (PRD §10.4, §10.5). They are plain functions with no logging and no
// dependencies, so every service that needs a verdict (verify, report, fix loop) calls the same code.

// knownCheckStatuses are the six statuses Forge understands. Anything else is unknown.
var knownCheckStatuses = []sharedmodels.CheckStatus{
	sharedmodels.CheckStatusPass,
	sharedmodels.CheckStatusFail,
	sharedmodels.CheckStatusWarn,
	sharedmodels.CheckStatusErrorInfra,
	sharedmodels.CheckStatusUnknown,
	sharedmodels.CheckStatusSkipped,
}

// checkStatusesStrongestFirst is the order used when combining: a real failure outranks an
// infra error, which outranks missing evidence, which outranks a warning, which outranks a pass.
var checkStatusesStrongestFirst = []sharedmodels.CheckStatus{
	sharedmodels.CheckStatusFail,
	sharedmodels.CheckStatusErrorInfra,
	sharedmodels.CheckStatusUnknown,
	sharedmodels.CheckStatusWarn,
	sharedmodels.CheckStatusPass,
}

// NormalizeCheckStatus returns the status when Forge knows it, else unknown.
func NormalizeCheckStatus(status sharedmodels.CheckStatus) sharedmodels.CheckStatus {
	for _, knownStatus := range knownCheckStatuses {
		if status == knownStatus {
			return status
		}
	}
	return sharedmodels.CheckStatusUnknown
}

// CombineCheckStatuses returns the strongest status: fail > error_infra > unknown > warn > pass; skipped is ignored.
// When nothing is left after ignoring skipped statuses, the result is unknown.
func CombineCheckStatuses(statuses []sharedmodels.CheckStatus) sharedmodels.CheckStatus {
	countedStatuses := []sharedmodels.CheckStatus{}
	for _, status := range statuses {
		normalizedStatus := NormalizeCheckStatus(status)
		if normalizedStatus != sharedmodels.CheckStatusSkipped {
			countedStatuses = append(countedStatuses, normalizedStatus)
		}
	}

	for _, strongStatus := range checkStatusesStrongestFirst {
		if HasCheckStatus(countedStatuses, strongStatus) {
			return strongStatus
		}
	}
	return sharedmodels.CheckStatusUnknown
}

// EffectiveLayerStatus combines a layer's own status with its nodes, edges and criteria.
// A layer skipped on purpose stays skipped; a layer with no status of its own is unknown.
func EffectiveLayerStatus(layer verifymodels.LayerResult) sharedmodels.CheckStatus {
	if NormalizeCheckStatus(layer.Status) == sharedmodels.CheckStatusSkipped {
		return sharedmodels.CheckStatusSkipped
	}

	statuses := []sharedmodels.CheckStatus{layer.Status}
	for _, node := range layer.Nodes {
		statuses = append(statuses, node.Status)
	}
	for _, edge := range layer.Edges {
		statuses = append(statuses, edge.Status)
	}
	for _, criterion := range layer.Criteria {
		statuses = append(statuses, criterion.Status)
	}
	return CombineCheckStatuses(statuses)
}

// AggregateCriterionStatus is the status of one criterion from its test and judge covers.
// Node covers only prove that a node exists, so a criterion with no test or judge cover is unknown.
func AggregateCriterionStatus(criterion designmodels.TracedCriterion) sharedmodels.CheckStatus {
	evidenceStatuses := []sharedmodels.CheckStatus{}
	for _, cover := range criterion.Covers {
		if cover.Kind == designmodels.CoverKindTest || cover.Kind == designmodels.CoverKindJudge {
			evidenceStatuses = append(evidenceStatuses, cover.Status)
		}
	}
	return CombineCheckStatuses(evidenceStatuses)
}

// AggregateVerdict turns layer results into the report verdict, failing closed.
// The first matching rule wins (S21 spec §4.3):
//  1. no mandatory layer                                      → blocked
//  2. any layer fails                                         → fail
//  3. a mandatory layer hit an infra error                    → error
//  4. a mandatory layer is unknown, skipped or missing        → blocked
//  5. a mandatory warn, or an optional warn/unknown/infra     → pass_with_warnings
//  6. otherwise                                               → pass
func AggregateVerdict(layers map[string]verifymodels.LayerResult, mandatoryLayers []string) string {
	mandatoryNames := cleanMandatoryLayerNames(mandatoryLayers)
	if len(mandatoryNames) == 0 {
		return verifymodels.VerdictBlocked
	}

	mandatoryStatuses, optionalStatuses := collectLayerStatuses(layers, mandatoryNames)

	if HasCheckStatus(mandatoryStatuses, sharedmodels.CheckStatusFail) || HasCheckStatus(optionalStatuses, sharedmodels.CheckStatusFail) {
		return verifymodels.VerdictFail
	}
	if HasCheckStatus(mandatoryStatuses, sharedmodels.CheckStatusErrorInfra) {
		return verifymodels.VerdictError
	}
	if HasCheckStatus(mandatoryStatuses, sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusSkipped) {
		return verifymodels.VerdictBlocked
	}
	if HasCheckStatus(mandatoryStatuses, sharedmodels.CheckStatusWarn) ||
		HasCheckStatus(optionalStatuses, sharedmodels.CheckStatusWarn, sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusErrorInfra) {
		return verifymodels.VerdictPassWithWarnings
	}
	return verifymodels.VerdictPass
}

// cleanMandatoryLayerNames trims every name, drops blank ones and keeps each name once.
// It builds a new list, so the caller's list is never changed.
func cleanMandatoryLayerNames(mandatoryLayers []string) []string {
	cleanNames := []string{}
	for _, layerName := range mandatoryLayers {
		trimmedName := strings.TrimSpace(layerName)
		if trimmedName == "" || ContainsLayerName(cleanNames, trimmedName) {
			continue
		}
		cleanNames = append(cleanNames, trimmedName)
	}
	return cleanNames
}

// collectLayerStatuses returns the effective status of every mandatory layer (a missing one is
// unknown) and of every other layer in the map, which counts as optional.
func collectLayerStatuses(layers map[string]verifymodels.LayerResult, mandatoryNames []string) ([]sharedmodels.CheckStatus, []sharedmodels.CheckStatus) {
	mandatoryStatuses := []sharedmodels.CheckStatus{}
	for _, layerName := range mandatoryNames {
		layer, found := layers[layerName]
		if !found {
			mandatoryStatuses = append(mandatoryStatuses, sharedmodels.CheckStatusUnknown)
			continue
		}
		mandatoryStatuses = append(mandatoryStatuses, EffectiveLayerStatus(layer))
	}

	optionalStatuses := []sharedmodels.CheckStatus{}
	for layerName, layer := range layers {
		if !ContainsLayerName(mandatoryNames, layerName) {
			optionalStatuses = append(optionalStatuses, EffectiveLayerStatus(layer))
		}
	}
	return mandatoryStatuses, optionalStatuses
}

// HasCheckStatus reports whether any of the statuses is one of the wanted ones.
func HasCheckStatus(statuses []sharedmodels.CheckStatus, wantedStatuses ...sharedmodels.CheckStatus) bool {
	for _, status := range statuses {
		for _, wantedStatus := range wantedStatuses {
			if status == wantedStatus {
				return true
			}
		}
	}
	return false
}

// ContainsLayerName reports whether the list already holds the layer name.
func ContainsLayerName(layerNames []string, wantedName string) bool {
	for _, layerName := range layerNames {
		if layerName == wantedName {
			return true
		}
	}
	return false
}
