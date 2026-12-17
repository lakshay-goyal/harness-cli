package intake_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"
)

// pinnedFrameworkVersion reads the version of a framework from the one list, versions.json; "" when it has no package.
func pinnedFrameworkVersion(t *testing.T, framework string) string {
	t.Helper()

	var versions types.FrameworkVersions
	requireNoError(t, json.Unmarshal(assets.FrameworkVersionsJSON, &versions), "reading versions.json")
	return versions.Frameworks[framework].Version
}

// S01-145, D37: signing writes the pinned version of the framework into the target. TypeScript and plain Python have no
// framework package, so theirs stays empty.
func TestSigningWritesThePinnedFrameworkVersion(t *testing.T) {
	hasPackage := map[string]bool{"n8n": true, "crewai": true, "langgraph": true, "agent-sdk": true}
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			harness := newFixedFrameworkHarness(t, framework)
			_, err := harness.runIntake(intakeTestRequest())
			requireNoError(t, err, "RunIntake")

			_, err = harness.signIntent()

			requireNoError(t, err, "SignIntent")
			target, wantVersion := harness.savedIntent(t).Target, pinnedFrameworkVersion(t, framework)
			if target == nil || target.Version != wantVersion || (wantVersion != "") != hasPackage[framework] {
				t.Errorf("target = %+v, want version %q", target, wantVersion)
			}
		})
	}
}

// Signing again for another framework writes the version of the new one.
func TestSigningAgainWritesTheVersionOfTheNewFramework(t *testing.T) {
	harness, _ := signedN8nProject(t)
	editFrameworkInConfig(t, harness, "crewai")

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerYes})

	requireNoError(t, err, "CheckFrameworkBeforeStage")
	if target := harness.savedIntent(t).Target; target == nil || target.Version != pinnedFrameworkVersion(t, "crewai") {
		t.Errorf("target = %+v, want the pinned crewai version", target)
	}
}

// D96: a contract signed before the version was written, or with the pin of an older Forge, stays signed as it is. No
// stage and no deployed run stops because of the version, also when the spec was designed under another pin.
func TestAContractWithAnotherVersionStaysValidEverywhere(t *testing.T) {
	for name, signedVersion := range map[string]string{"signed before versions": "", "signed with an older pin": "1.0.0"} {
		t.Run(name, func(t *testing.T) {
			harness, _ := signedN8nProject(t)
			intent := harness.savedIntent(t)
			intent.Target.Version = signedVersion
			harness.saveSignedIntent(t, intent)
			saveSpecForTarget(t, harness, &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted, Version: pinnedFrameworkVersion(t, "n8n")})
			contractBefore := harness.fileBytes(t, "intent.yaml")

			problems, err := harness.intentService.ValidateIntent()
			requireNoError(t, err, "ValidateIntent")
			if len(problems) != 0 {
				t.Errorf("problems = %v, want none", problems)
			}
			requireNoError(t, newSpecCheckingPhaseService(harness).StartPhase(sharedmodels.PhaseVerify), "starting a stage")
			requireNoError(t, newRunCheckService(harness).CheckFrameworkBeforeRun("n8n"), "checking a deployed run")
			requireNoError(t, intake.CheckFrameworkAndSpec(t.Context(), newRunCheckService(harness)), "checking a step without a phase")
			if !bytes.Equal(contractBefore, harness.fileBytes(t, "intent.yaml")) {
				t.Error("intent.yaml changed")
			}
		})
	}
}
