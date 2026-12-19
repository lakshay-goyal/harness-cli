//go:build e2e

package e2e

import (
	"path/filepath"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
)

// 012 slice 8 review 2, R05: signing gives the contract a target, so an adopted spec without one was refused by the first
// stage that works from the spec (CheckSpecTarget). Adopt now gives the contract and the spec the same target.
func TestAnAdoptedSpecHasTheTargetOfItsContractWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveEightInitProject(t, workingDirectory)
	fileName := waveEightCopyAdoptFixture(t, workingDirectory, "lead_reply.n8n.json")
	adoptOutput, adoptError, adoptExit := runForgeWithEnvironment(t, workingDirectory, environment, "adopt", fileName)
	if adoptExit != 0 && adoptExit != 6 { // 6: the L0 check of the fixture finds a problem, as in the other adopt test
		t.Fatalf("adopt: exit %d\n%s\n%s", adoptExit, adoptOutput, adoptError)
	}
	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	intentRepository := intakerepositories.NewIntentRepository(forgeFileStore)
	specRepository := designrepositories.NewSpecRepository(forgeFileStore)
	intent, err := intentRepository.FindIntent()
	if err != nil {
		t.Fatalf("could not read the contract: %v", err)
	}
	spec, err := specRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not read the spec: %v", err)
	}
	if intent.Target == nil || spec.Target == nil || *intent.Target != *spec.Target {
		t.Fatalf("expected the same target in both, got contract %+v and spec %+v", intent.Target, spec.Target)
	}
}
