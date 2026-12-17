package design

import (
	"strconv"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// Node field paths, in contract order (spec §4.3).
const (
	nodeFieldKind           = "kind"
	nodeFieldUses           = "uses"
	nodeFieldEffects        = "effects"
	nodeFieldModel          = "model"
	nodeFieldPrompt         = "prompt"
	nodeFieldIn             = "in"
	nodeFieldOut            = "out"
	nodeFieldRules          = "rules"
	nodeFieldOnFail         = "on_fail"
	nodeFieldHumanWhen      = "human.when"
	nodeFieldHumanChannel   = "human.channel"
	nodeFieldHumanTimeout   = "human.timeout"
	nodeFieldHumanPolicy    = "human.policy"
	nodeFieldHumanShows     = "human.shows"
	nodeFieldIdempotencyKey = "idempotency_key"
	nodeFieldReplay         = "replay"
	nodeFieldRetry          = "retry"
	nodeFieldRateLimit      = "rate_limit"
	nodeFieldTimeout        = "timeout"
	nodeFieldStepCap        = "step_cap"
	nodeFieldTools          = "tools"
	nodeFieldDataEgress     = "data_egress"
	nodeFieldCovers         = "covers"
	nodeFieldVerify         = "verify"
)

// Spec-level field paths, in contract order (spec §4.3); schemas follow as "schemas.<Name>".
const (
	specFieldVersion         = "version"
	specFieldID              = "id"
	specFieldIntent          = "intent"
	specFieldTriggerType     = "trigger.type"
	specFieldTriggerCron     = "trigger.cron"
	specFieldTriggerEvery    = "trigger.every"
	specFieldTriggerTimezone = "trigger.tz"
	specFieldSecrets         = "secrets"
	specFieldOnError         = "on_error"
)

// Version format rules for NextVersion (D11).
const (
	versionPrefix        = "v"
	versionPartCount     = 3
	maxVersionPart       = 999999
	maxVersionPartDigits = 6 // 999999 has six digits
)

// ClassifyNodeField gives the class of one changed node field (spec §4.3). Paths not named below
// (in, out, rules, on_fail, human.when, idempotency_key, replay, tools, data_egress, covers, and
// any path added later) are logic changes: the larger bump is the safe choice.
func ClassifyNodeField(path string, change designmodels.NodeChange) string {
	switch path {
	case nodeFieldKind, nodeFieldUses, nodeFieldEffects:
		return classifyEffectBearingField(path, change)
	case nodeFieldModel:
		return designmodels.ChangeClassModelSwap
	case nodeFieldPrompt:
		return designmodels.ChangeClassPrompt
	case nodeFieldRateLimit:
		return designmodels.ChangeClassStaleClaim
	case nodeFieldHumanChannel, nodeFieldHumanTimeout, nodeFieldHumanShows, nodeFieldRetry, nodeFieldTimeout, nodeFieldStepCap, nodeFieldVerify:
		return designmodels.ChangeClassConfigTuning
	default:
		return designmodels.ChangeClassLogic
	}
}

// classifyEffectBearingField gives the class of a changed kind, uses or effects field: the ones whose class
// depends on what the node does to the outside world.
func classifyEffectBearingField(path string, change designmodels.NodeChange) string {
	switch path {
	case nodeFieldKind:
		if change.OldKind == designmodels.NodeKindHuman {
			return designmodels.ChangeClassAutonomy // the human gate is gone (D07)
		}
		return designmodels.ChangeClassLogic
	case nodeFieldUses:
		if change.NewEffects == designmodels.NodeEffectExternalWrite {
			return designmodels.ChangeClassExternalEffect // a new outside write (D08)
		}
		return designmodels.ChangeClassConnector
	default:
		if change.NewEffects == designmodels.NodeEffectExternalWrite {
			return designmodels.ChangeClassExternalEffect
		}
		return designmodels.ChangeClassLogic
	}
}

// classifySpecField gives the class of one changed spec-level field (spec §4.3). Trigger timing,
// secrets and on_error are tuning; version, id, intent, trigger.type and schemas are logic.
func classifySpecField(path string) string {
	switch path {
	case specFieldTriggerCron, specFieldTriggerEvery, specFieldTriggerTimezone, specFieldSecrets, specFieldOnError:
		return designmodels.ChangeClassConfigTuning
	default:
		return designmodels.ChangeClassLogic
	}
}

// isTriggerTimingPath reports whether a path is a trigger timing field, which needs fake-clock tests.
func isTriggerTimingPath(path string) bool {
	return path == specFieldTriggerCron || path == specFieldTriggerEvery || path == specFieldTriggerTimezone
}

// classifyAddedNode: a new node with an external write is a new external effect (D08), else logic.
func classifyAddedNode(addedNode designmodels.NodeSummary) string {
	if addedNode.Effects == designmodels.NodeEffectExternalWrite {
		return designmodels.ChangeClassExternalEffect
	}
	return designmodels.ChangeClassLogic
}

// classifyRemovedNode: removing a human node removes a gate, so it is an autonomy change (D07), else logic.
func classifyRemovedNode(removedNode designmodels.NodeSummary) string {
	if removedNode.Kind == designmodels.NodeKindHuman {
		return designmodels.ChangeClassAutonomy
	}
	return designmodels.ChangeClassLogic
}

// changeClassRule is one row of the spec §4.4 table.
type changeClassRule struct {
	Bump           string
	Reaccept       string
	ExtraCheck     string // "" when the class adds no extra check of its own
	RunsEveryLayer bool   // every layer full, L1 with every node and L2 with every edge
	AddsModelNodes bool   // L1 also gets every llm and agent node
}

// changeClassRules is the spec §4.4 table: class → bump, re-accept rule and extra check.
// config_tuning's trigger_fake_clock_tests depends on the path, so isTriggerTimingPath adds it.
func changeClassRules() map[string]changeClassRule {
	return map[string]changeClassRule{
		designmodels.ChangeClassAutonomy:       {Bump: designmodels.VersionBumpMajor, Reaccept: designmodels.ReacceptAlways, RunsEveryLayer: true},
		designmodels.ChangeClassExternalEffect: {Bump: designmodels.VersionBumpMajor, Reaccept: designmodels.ReacceptAlways, RunsEveryLayer: true},
		designmodels.ChangeClassModelSwap:      {Bump: designmodels.VersionBumpMinor, Reaccept: designmodels.ReacceptAlways, AddsModelNodes: true},
		designmodels.ChangeClassPrompt:         {Bump: designmodels.VersionBumpMinor, Reaccept: designmodels.ReacceptIfOutputsChange, ExtraCheck: designmodels.ExtraCheckCompareWithPrevious},
		designmodels.ChangeClassConnector:      {Bump: designmodels.VersionBumpMinor, Reaccept: designmodels.ReacceptNever, ExtraCheck: designmodels.ExtraCheckLiveReadProbe},
		designmodels.ChangeClassStaleClaim:     {Bump: designmodels.VersionBumpMinor, Reaccept: designmodels.ReacceptIfLimitTightened, ExtraCheck: designmodels.ExtraCheckReResearchClaims},
		designmodels.ChangeClassLogic:          {Bump: designmodels.VersionBumpMinor, Reaccept: designmodels.ReacceptIfOutputsChange},
		designmodels.ChangeClassConfigTuning:   {Bump: designmodels.VersionBumpPatch, Reaccept: designmodels.ReacceptNever},
	}
}

// extraCheckOfClass returns the extra check a class asks for, or "".
func extraCheckOfClass(className string) string {
	return changeClassRules()[className].ExtraCheck
}

// anyClassRunsEveryLayer reports whether one of the classes makes every layer run in full.
func anyClassRunsEveryLayer(classes []string) bool {
	rules := changeClassRules()
	for _, className := range classes {
		if rules[className].RunsEveryLayer {
			return true
		}
	}
	return false
}

// anyClassAddsModelNodes reports whether one of the classes adds every llm and agent node to L1.
func anyClassAddsModelNodes(classes []string) bool {
	rules := changeClassRules()
	for _, className := range classes {
		if rules[className].AddsModelNodes {
			return true
		}
	}
	return false
}

// strongestBump returns the largest bump of the classes (major > minor > patch > none).
func strongestBump(classes []string) string {
	bumpOrder := []string{designmodels.VersionBumpNone, designmodels.VersionBumpPatch, designmodels.VersionBumpMinor, designmodels.VersionBumpMajor}
	rules := changeClassRules()
	strongest := designmodels.VersionBumpNone
	for _, className := range classes {
		if rankInOrder(bumpOrder, rules[className].Bump) > rankInOrder(bumpOrder, strongest) {
			strongest = rules[className].Bump
		}
	}
	return strongest
}

// strongestReaccept returns the strongest re-accept rule of the classes
// (always > if_limit_tightened > if_outputs_change > never).
func strongestReaccept(classes []string) string {
	reacceptOrder := []string{designmodels.ReacceptNever, designmodels.ReacceptIfOutputsChange, designmodels.ReacceptIfLimitTightened, designmodels.ReacceptAlways}
	rules := changeClassRules()
	strongest := designmodels.ReacceptNever
	for _, className := range classes {
		if rankInOrder(reacceptOrder, rules[className].Reaccept) > rankInOrder(reacceptOrder, strongest) {
			strongest = rules[className].Reaccept
		}
	}
	return strongest
}

// rankInOrder returns the position of value in order, or -1 when it is not there.
func rankInOrder(order []string, value string) int {
	for position, orderedValue := range order {
		if orderedValue == value {
			return position
		}
	}
	return -1
}

// claimIDFromRateLimit returns <id> for a rate limit "research://claims/<id>"; any other form cites no claim.
func claimIDFromRateLimit(rateLimit string) (string, bool) {
	if !strings.HasPrefix(rateLimit, ClaimReferencePrefix) {
		return "", false
	}
	claimID := strings.TrimPrefix(rateLimit, ClaimReferencePrefix)
	if claimID == "" || strings.Contains(claimID, "/") {
		return "", false
	}
	return claimID, true
}

// ParseVersionParts reads "vMAJOR.MINOR.PATCH": a lower-case v, three whole numbers without leading
// zeros, each at most 999999, and nothing else (no pre-release or build suffix).
func ParseVersionParts(currentVersion string) (types.SemanticVersionParts, error) {
	invalidVersion := sharederrors.NewErrInvalidInput("version", "must look like vMAJOR.MINOR.PATCH, for example v1.2.0")
	if !strings.HasPrefix(currentVersion, versionPrefix) {
		return types.SemanticVersionParts{}, invalidVersion
	}
	partTexts := strings.Split(strings.TrimPrefix(currentVersion, versionPrefix), ".")
	if len(partTexts) != versionPartCount {
		return types.SemanticVersionParts{}, invalidVersion
	}
	numbers := []int{}
	for _, partText := range partTexts {
		number, isValidPart := versionPartNumber(partText)
		if !isValidPart {
			return types.SemanticVersionParts{}, invalidVersion
		}
		numbers = append(numbers, number)
	}
	return types.SemanticVersionParts{Major: numbers[0], Minor: numbers[1], Patch: numbers[2]}, nil
}

// versionPartNumber reads one version part: digits only, no leading zero, at most six digits.
func versionPartNumber(partText string) (int, bool) {
	if !IsDigitsOnly(partText) || len(partText) > maxVersionPartDigits {
		return 0, false
	}
	if len(partText) > 1 && partText[0] == '0' {
		return 0, false
	}
	number, err := strconv.Atoi(partText)
	if err != nil {
		return 0, false
	}
	return number, true
}

// guardKnownBump refuses any bump other than none, patch, minor and major.
func guardKnownBump(bump string) error {
	switch bump {
	case designmodels.VersionBumpNone, designmodels.VersionBumpPatch, designmodels.VersionBumpMinor, designmodels.VersionBumpMajor:
		return nil
	default:
		return sharederrors.NewErrInvalidInput("bump", "must be none, patch, minor or major")
	}
}

// guardVersionPartsWithinLimit refuses a bumped version with a part over 999999.
func guardVersionPartsWithinLimit(versionParts types.SemanticVersionParts) error {
	if versionParts.Major > maxVersionPart || versionParts.Minor > maxVersionPart || versionParts.Patch > maxVersionPart {
		return sharederrors.NewErrInvalidInput("version", "the bump would take a part of the version past 999999")
	}
	return nil
}
