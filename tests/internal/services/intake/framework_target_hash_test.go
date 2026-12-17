package intake_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
)

// pinnedIntentHashWithoutTarget is the hash intakeSignableIntent had before intent.target existed (slice 4, T1).
const pinnedIntentHashWithoutTarget = "73086854ef4d569438d3238deaff51f695d940ae0d6136689daca080e60da360"

// T1 (S01-003): an old intent has no target, keeps its hash, and a signature made before still checks out.
func TestIntentWithoutTargetKeepsItsHashAndItsSignature(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	intent := intakeSignableIntent()

	hash, err := harness.intentService.IntentHash(intent)
	harness.saveSignedIntent(t, intent)
	problems, validateErr := harness.intentService.ValidateIntent()

	requireNoError(t, err, "IntentHash")
	requireNoError(t, validateErr, "ValidateIntent")
	if hash != pinnedIntentHashWithoutTarget {
		t.Errorf("hash = %s, want the unchanged %s", hash, pinnedIntentHashWithoutTarget)
	}
	if len(problems) != 0 {
		t.Errorf("an old signed intent now has problems: %v", problems)
	}
}

// T1 (S01-003): a target changes the hash, and editing the target of a signed intent is caught by the signature
// check before anything else.
func TestEditingTheTargetOfASignedIntentFailsTheSignatureCheckFirst(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	intent := intakeSignableIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: "n8n_self_hosted"}
	signedHash := harness.saveSignedIntent(t, intent)
	if signedHash == pinnedIntentHashWithoutTarget {
		t.Fatalf("a target did not change the hash")
	}
	edited := harness.savedIntent(t)
	edited.Target.Framework = "crewai"
	harness.saveIntent(t, edited)

	problems, err := harness.intentService.ValidateIntent()

	if err == nil || len(problems) == 0 {
		t.Fatalf("problems = %v, err = %v; want the edited target refused", problems, err)
	}
	if problems[0].Path != "signature.content_hash" || !strings.Contains(problems[0].Message, "changed after it was signed") {
		t.Errorf("first problem = %+v, want the signature check", problems[0])
	}
}
